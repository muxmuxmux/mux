package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/secrets"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestAnalyzerProviderRequiresExplicitProfileApproval(t *testing.T) {
	f := newMCPFixture(t)
	c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
	account := muxAIProvider{ID: "muxai:fixture", Kind: "endpoint", Label: "Fictional",
		BaseURL: "http://127.0.0.1:1/v1", Model: "fictional-model", Ready: true}
	if err := c.Store.SetMeta(ctx, muxAIProvidersMeta, encodeMuxAIProviders([]muxAIProvider{account})); err != nil {
		t.Fatal(err)
	}
	turnAccount, _, turnModel, err := c.muxAISelected()
	if err != nil || turnAccount.ID != account.ID || turnModel != account.Model {
		t.Fatal("existing Mux AI compatibility selection changed")
	}
	status, err := c.analyzerStatus(ctx, profile)
	if err != nil || status.Enabled || status.Reason != "provider_unselected" || status.ProviderApproval != "" {
		t.Fatalf("implicit Mux AI selection authorized Analyzer: %+v, %v", status, err)
	}
	if reason, err := c.runAnalyzerNow(ctx, profile); err != nil || reason != "provider_unselected" {
		t.Fatalf("manual dispatch reached an implicitly selected provider: %s, %v", reason, err)
	}
	writeAnalyzerFixtureSelection(t, c, account.ID, "exact-route-one")
	status, err = c.analyzerStatus(ctx, profile)
	if err != nil || status.Enabled || status.Reason != "provider_approval_required" || status.ProviderApproval == "" {
		t.Fatalf("old on-device permission became provider approval: %+v, %v", status, err)
	}
	on := true
	params := analyzerReadbackParams{Profile: profile, Generation: &status.Generation, Enabled: &on, Approval: status.ProviderApproval}
	writeAnalyzerFixtureSelection(t, c, account.ID, "exact-route-two")
	if err := c.setAnalyzerEnabled(ctx, profile, params); !errors.Is(err, analyzerStop("provider_approval_required")) {
		t.Fatalf("saved a stale approval: %v", err)
	}
	status, err = c.analyzerStatus(ctx, profile)
	if err != nil || status.ProviderApproval == params.Approval {
		t.Fatal("provider selection revision did not invalidate the approval")
	}
	params.Approval = status.ProviderApproval
	if err := c.setAnalyzerEnabled(ctx, profile, params); err != nil {
		t.Fatal(err)
	}
	if _, reason := c.analyzerProviderReason(ctx, profile); reason != "eligible" {
		t.Fatalf("approved provider unavailable: %s", reason)
	}
	if err := c.setAssistantApprovalPolicy(tb.Policy{tb.GroupRead: tb.DecisionAsk}); err != nil {
		t.Fatal(err)
	}
	if _, reason := c.analyzerProviderReason(ctx, profile); reason != "provider_read_blocked" {
		t.Fatalf("Analyzer bypassed Mux AI read policy: %s", reason)
	}
	current, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil || !current.Enabled || current.Approval == "" {
		t.Fatalf("approval not recorded: %v", err)
	}
	off := false
	params.Enabled, params.Generation = &off, &current.Generation
	if err := c.setAnalyzerEnabled(ctx, profile, params); err != nil {
		t.Fatal(err)
	}
	writeAnalyzerFixtureSelection(t, c, account.ID, "exact-route-three")
	current, err = c.reads.AnalyzerScope(ctx, profile)
	if err != nil || current.Enabled || current.Approval != "" || c.backgroundAnalyzerEngine() != nil {
		t.Fatal("a provider change re-enabled the paused profile")
	}
	if reason, err := c.runAnalyzerNow(ctx, profile); err != nil || reason != "disabled" {
		t.Fatalf("manual dispatch reached a provider while disabled: %s, %v", reason, err)
	}
}

func TestAnalyzerSelectedProviderDrivesBoundedAutomaticAndManualBatches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		manual     bool
		failRound  int64
		httpStatus int
		wantReason string
		param      string
		wantStatus int
	}{
		{name: "automatic"},
		{name: "manual", manual: true},
		{name: "failed before any activity", failRound: 1, httpStatus: http.StatusUnauthorized, wantReason: "provider_auth"},
		{name: "failed after a real tool result", manual: true, failRound: 2, httpStatus: http.StatusTooManyRequests, wantReason: "provider_usage_limit"},
		{name: "provider rejects tool definitions", failRound: 1, httpStatus: http.StatusUnprocessableEntity,
			wantReason: "provider_rejected_tools", param: "tools[0].Fictional private field", wantStatus: http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMCPFixture(t)
			c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
			c.secrets = secrets.NewMemory()
			base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
			var offset atomic.Int64
			c.cfg.Now = func() time.Time { return base.Add(time.Duration(offset.Load())) }
			c.cfg.Location = time.UTC
			cv, err := c.Store.GetConversation(ctx, f.signal)
			if err != nil {
				t.Fatal(err)
			}
			var requests atomic.Int64
			var evidenceIDs [2]atomic.Int64
			const firstEvidence = "Fictional request to prepare a draft by Friday"
			const secondEvidence = "Fictional confirmation of the meeting date"
			const privateProviderDetail = "Fictional provider diagnostic including request details"
			rejectRound := func(w http.ResponseWriter) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.httpStatus)
				fmt.Fprintf(w, `{"error":{"message":%q,"param":%q}}`, privateProviderDetail, tc.param)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				callNum := requests.Add(1)
				reject := func(check string) {
					t.Errorf("incoming loopback request failed %s", check)
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
				}
				var req struct {
					Model     string `json:"model"`
					MaxTokens int    `json:"max_tokens"`
					Tools     []struct {
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"tools"`
					Messages []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					reject("JSON decoding")
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || req.Model != "fictional-exact-model" || req.MaxTokens != 1024 {
					reject("exact endpoint, model, or output cap")
					return
				}
				seenTools := map[string]bool{}
				for _, tool := range req.Tools {
					seenTools[strings.ReplaceAll(tool.Function.Name, "__", ".")] = true
				}
				if len(seenTools) != len(incomingMatterTools)+1 || !seenTools[incomingReplyTool] {
					reject("incoming-only tool count or reply tool")
					return
				}
				for _, tool := range incomingMatterTools {
					if !seenTools[tool] {
						reject("exclusive Matter tool name")
						return
					}
				}
				if len(req.Messages) < 4 || req.Messages[0].Role != "system" ||
					req.Messages[1].Role != "assistant" || req.Messages[2].Role != "tool" || req.Messages[3].Role != "user" ||
					!strings.Contains(string(req.Messages[2].Content), "Active Matter overview") ||
					!strings.Contains(string(req.Messages[2].Content), "quoted_data") ||
					strings.Contains(string(req.Messages[2].Content), firstEvidence) {
					reject("instructions, quoted Matter overview, and incoming evidence roles")
					return
				}
				var data string
				var quoted struct {
					Trust muxai.Trust           `json:"trust"`
					Kind  string                `json:"kind"`
					Data  []muxAIIncomingSource `json:"data"`
				}
				if json.Unmarshal(req.Messages[3].Content, &data) != nil || json.Unmarshal([]byte(data), &quoted) != nil ||
					quoted.Trust != muxai.TrustUntrustedData || quoted.Kind != "incoming_evidence" || len(quoted.Data) != 2 ||
					quoted.Data[0].ItemID != evidenceIDs[0].Load() || quoted.Data[0].Excerpt != firstEvidence ||
					quoted.Data[1].ItemID != evidenceIDs[1].Load() || quoted.Data[1].Excerpt != secondEvidence {
					reject("exact bounded untrusted evidence")
					return
				}
				switch callNum {
				case 1:
					if len(req.Messages) != 4 {
						reject("unexpected foreground history")
						return
					}
					if tc.failRound == callNum {
						rejectRound(w)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					args, _ := json.Marshal(map[string]any{"title": "Fictional draft", "add_links": []map[string]any{{
						"kind": "message", "id": evidenceIDs[0].Load(), "conversation_id": cv.ID,
					}}})
					chunk, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"finish_reason": "tool_calls", "delta": map[string]any{
						"tool_calls": []map[string]any{{"index": 0, "id": "fixture-create", "function": map[string]any{"name": "mux__create_matter", "arguments": string(args)}}},
					}}}})
					fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
				case 2:
					if len(req.Messages) != 6 || req.Messages[4].Role != "assistant" || req.Messages[5].Role != "tool" ||
						!strings.Contains(string(req.Messages[2].Content), "Fictional draft") ||
						!strings.Contains(string(req.Messages[5].Content), "revision") {
						reject("missing real shared-loop Matter result")
						return
					}
					if tc.failRound == callNum {
						rejectRound(w)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Recorded the fictional Matter.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				default:
					reject("unexpected provider round")
				}
			}))
			defer server.Close()
			account := muxAIProvider{ID: "muxai:selected", Kind: "endpoint", Label: "Chosen fixture", BaseURL: server.URL + "/v1", Model: "fictional-exact-model", Ready: true}
			fallback := muxAIProvider{ID: "muxai:other", Kind: "endpoint", Label: "Unselected fixture", BaseURL: "http://127.0.0.1:1/v1", Model: "fictional-other", Ready: true}
			if err := c.saveMuxAIProviders([]muxAIProvider{fallback, account}); err != nil {
				t.Fatal(err)
			}
			writeAnalyzerFixtureSelection(t, c, account.ID, "selected-route")
			status, err := c.analyzerStatus(ctx, profile)
			if err != nil || status.Enabled || status.ProviderApproval == "" {
				t.Fatalf("unexpected initial provider approval: %+v, %v", status, err)
			}
			on := true
			if err := c.setAnalyzerEnabled(ctx, profile, analyzerReadbackParams{Profile: profile, Generation: &status.Generation, Enabled: &on, Approval: status.ProviderApproval}); err != nil {
				t.Fatal(err)
			}
			for i, text := range []string{firstEvidence, secondEvidence} {
				item := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, NativeID: fmt.Sprintf("provider-test-%d", i), Kind: "message", Summary: text, TS: base.UnixMilli()}
				if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
					t.Fatal(err)
				}
				if err := c.enqueueAnalyzerItem(ctx, item, cv, false); err != nil {
					t.Fatal(err)
				}
				evidenceIDs[i].Store(item.ID)
			}
			offset.Store(int64(time.Second))
			// Hosted turns don't require the on-device model's memory or thermal readiness.
			flags := uint32(16 | 1 | 4 | 32 | 64)
			if !tc.manual {
				flags |= 2
			}
			c.NativeAnalyzerSample(flags)
			if tc.manual {
				if reason, err := c.runAnalyzerNow(ctx, profile); err != nil || reason != "started" {
					t.Fatalf("Run now: %s, %v", reason, err)
				}
			}
			c.sourcesWG.Wait()
			matters, err := c.Store.InboxFollowups(ctx, profile, false, "", 0, 0, 10)
			wantRequests, wantMatters := int64(2), 1
			if tc.failRound == 1 {
				wantRequests, wantMatters = 1, 0
			}
			if err != nil || requests.Load() != wantRequests || len(matters) != wantMatters ||
				(wantMatters != 0 && matters[0].Title != "Fictional draft") {
				t.Fatalf("incoming shared turn did not create the intended Matter: requests=%d matters=%d err=%v", requests.Load(), len(matters), err)
			}
			calls, err := c.Store.AnalyzerCalls(ctx, profile, base.Format(time.DateOnly))
			if err != nil || calls != 1 {
				t.Fatalf("one shared multi-round turn should charge once: %d, %v", calls, err)
			}
			if legacy, err := c.Store.LegacyAnalyzerCalls(ctx, profile, base.Format(time.DateOnly)); err != nil || legacy != 0 {
				t.Fatalf("managed turns consumed the historical Analyzer budget: %d, %v", legacy, err)
			}
			history, err := c.muxAIHistory()
			if err != nil {
				t.Fatal(err)
			}
			timeline, err := history.Items(ctx)
			if err != nil || len(timeline) != 1 || timeline[0].Kind != muxai.KindCard || !timeline[0].Hidden ||
				len(timeline[0].ReceiptSources) != wantMatters || strings.Contains(string(timeline[0].Result), firstEvidence) ||
				strings.Contains(string(timeline[0].Result)+timeline[0].Text, privateProviderDetail) ||
				(tc.param != "" && strings.Contains(string(timeline[0].Result), tc.param)) {
				t.Fatalf("expected one ordinary timeline receipt with a local Matter link: count=%d err=%v", len(timeline), err)
			}
			var receipt muxAIIncomingResult
			wantStatus := muxai.StatusCompleted
			if tc.failRound != 0 {
				wantStatus = muxai.StatusFailed
			}
			if err := json.Unmarshal(timeline[0].Result, &receipt); err != nil || receipt.Status != wantStatus ||
				receipt.Reason != tc.wantReason || receipt.ProviderStatus != tc.wantStatus {
				t.Fatalf("terminal receipt: got status=%q reason=%q HTTP=%d, want %q/%q/%d, decode err=%v",
					receipt.Status, receipt.Reason, receipt.ProviderStatus, wantStatus, tc.wantReason, tc.wantStatus, err)
			}
			readback, err := c.muxAIIncomingInput(ctx, profile, timeline[0].ID)
			if err != nil || !readback.Available || len(readback.Evidence) != 2 || readback.Evidence[0].Preview != firstEvidence ||
				readback.Evidence[1].Preview != secondEvidence {
				t.Fatalf("authorized audit readback missing: available=%t count=%d err=%v", readback.Available, len(readback.Evidence), err)
			}
			var wantActivity []store.IncomingActivityItem
			if tc.failRound != 1 {
				wantActivity = append(wantActivity,
					store.IncomingActivityItem{Kind: "tool_call", Tool: "mux.create_matter"},
					store.IncomingActivityItem{Kind: "tool_result", Tool: "mux.create_matter"})
			}
			if tc.failRound == 0 {
				wantActivity = append(wantActivity, store.IncomingActivityItem{Kind: "assistant", Text: "Recorded the fictional Matter."})
			}
			if !slices.Equal(readback.Activity, wantActivity) {
				t.Fatalf("authorized activity differs: got %d rows, want %d", len(readback.Activity), len(wantActivity))
			}
			if tc.name == "automatic" {
				// The diagnostic ring rotates independently of the saved chat receipt.
				if err := c.Store.SetPref(ctx, "analyzer.activity", profile, "[]"); err != nil {
					t.Fatal(err)
				}
				retained, err := c.muxAIIncomingInput(ctx, profile, timeline[0].ID)
				if err != nil || !retained.Available || retained.InputCount != 2 || len(retained.Evidence) != 2 ||
					retained.Evidence[0].Preview != firstEvidence || retained.Evidence[1].Preview != secondEvidence || len(retained.Activity) != 0 {
					t.Fatalf("saved input lost with diagnostic ring: available=%t count=%d err=%v", retained.Available, len(retained.Evidence), err)
				}

				if err := c.Store.DeleteItemForMe(ctx, "provider-test-0"); err != nil {
					t.Fatal(err)
				}
				partial, err := c.muxAIIncomingInput(ctx, profile, timeline[0].ID)
				if err != nil || partial.Available || partial.InputCount != 2 || partial.Reason != "partial_sources" ||
					len(partial.Activity) != 0 || len(partial.Evidence) != 1 || partial.Evidence[0].Preview != secondEvidence ||
					partial.Evidence[0].Link == "" {
					t.Fatalf("partial readback disclosed or discarded evidence: available=%t count=%d reason=%q err=%v",
						partial.Available, len(partial.Evidence), partial.Reason, err)
				}
				if err := c.Store.DeleteItemForMe(ctx, muxai.ConversationNativeID+"/"+timeline[0].ID); err != nil {
					t.Fatal(err)
				}
				gone, err := c.muxAIIncomingInput(ctx, profile, timeline[0].ID)
				if err != nil || gone.Available || gone.InputCount != 0 || gone.Reason != "run_unavailable" || len(gone.Evidence) != 0 {
					t.Fatalf("deleted receipt retained access: count=%d reason=%q err=%v", len(gone.Evidence), gone.Reason, err)
				}
			}
		})
	}
}

func TestIncomingTurnStopReasonSafelyClassifiesFailures(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "inference_deadline"},
		{analyzerStop("provider_changed"), "provider_changed"},
		{&muxai.ProviderError{Class: muxai.ErrContextLength}, "context_limit"},
		{&muxai.ProviderError{Class: muxai.ErrNotEligible}, "provider_not_eligible"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest}, "provider_rejected_request"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest, Status: http.StatusOK}, "provider_rejected_stream"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest, Status: http.StatusBadRequest, Param: "parallel_tool_calls"}, "provider_rejected_option"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest, Status: http.StatusNotFound, Code: "model_not_found"}, "provider_model_unavailable"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest, Code: "incomplete"}, "provider_incomplete_response"},
		{&muxai.ProviderError{Class: muxai.ErrBadRequest, Code: "incoming_output_limit"}, "output_limit"},
		{&muxai.ProviderError{Class: muxai.ErrUnavailable}, "provider_unavailable"},
		{errors.New("unsupported private failure"), "provider_or_scope_stopped"},
	} {
		if got := incomingTurnStopReason(tc.err); got != tc.want {
			t.Fatalf("failure reason = %q, want %q", got, tc.want)
		}
	}
}

func TestAnalyzerProviderRejectsToolAndNonterminalOutput(t *testing.T) {
	for _, kind := range []muxai.EventType{muxai.EventToolCall, muxai.EventTextDelta} {
		t.Run(string(kind), func(t *testing.T) {
			engine := analyzerProviderEngine{route: analyzerProviderRoute{account: muxAIProvider{Model: "fictional-model"}},
				backend: analyzerEvalFake{run: func(req muxai.Request, emit func(muxai.Event)) {
					if req.Model != "fictional-model" || len(req.Tools) != 0 || len(req.Items) != 0 || !strings.Contains(req.StandaloneEvidence, "Fictional data") {
						t.Fatal("unexpected provider request shape")
					}
					emit(muxai.Event{Type: kind, Text: `[{"ref":1,"decision":"noop"}]`})
				}}}
			if _, err := engine.Propose(context.Background(), []analyzerCandidate{{Ref: 1, Excerpt: "Fictional data"}}); !errors.Is(err, errAnalyzerInvalidOutput) {
				t.Fatalf("accepted an untrusted response: %v", err)
			}
		})
	}
}

func writeAnalyzerFixtureSelection(t *testing.T, c *Core, id, revision string) {
	t.Helper()
	selection, err := json.Marshal(muxAISelection{ProviderID: id, Revision: revision})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetMeta(c.ctx, muxAISelectedMeta, string(selection)); err != nil {
		t.Fatal(err)
	}
}
