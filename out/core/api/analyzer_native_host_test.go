package api

import (
	"context"
	"encoding/json"
	"errors"
	"most/core/store"
	"testing"
	"time"
)

func TestAnalyzerNativeHostForegroundAndBackgroundAreDistinct(t *testing.T) {
	f := newMCPFixture(t)
	host := f.c.NativeAnalyzerHost()
	if _, err := host.engineFor(AnalyzerForeground); !errors.Is(err, errAnalyzerNativeUnavailable) {
		t.Fatalf("unregistered runtime: %v", err)
	}
	var calls []string
	dispatch := func(raw []byte) bool {
		var req analyzerNativeRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, req.Operation)
		result := analyzerNativeResult{ID: req.ID}
		switch req.Operation {
		case "count":
			result.InputTokens, result.ContextTokens = 64, 4096
		case "generate":
			if req.OutputTokens != 1024 {
				t.Fatal("native generation missing cap")
			}
			result.Output = `[{"ref":7,"decision":"review","title":"Fixture"}]`
		case "generate_trigger":
			result.Output = `{"decision":"false_positive","reason":"Fictional evidence"}`
		default:
			t.Fatal("unexpected private request")
		}
		wire, _ := json.Marshal(result)
		if !host.Complete(wire) {
			t.Fatal("native completion not accepted")
		}
		if host.Complete(wire) {
			t.Fatal("completion replay accepted")
		}
		return true
	}
	host.Register(dispatch, false)
	if _, err := host.engineFor(AnalyzerBackground); !errors.Is(err, errAnalyzerNativeUnavailable) {
		t.Fatalf("foreground-only runtime accepted automatic work: %v", err)
	}
	foreground, err := host.engineFor(AnalyzerForeground)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := foreground.Propose(t.Context(), []analyzerCandidate{{Ref: 7, Excerpt: "Fixture evidence"}}); err != nil || len(out) != 1 || len(calls) != 2 {
		t.Fatalf("native result: %v %v calls=%v", out, err, calls)
	}
	host.RegisterModel(dispatch, true, AnalyzerModelGranite33)
	background, err := host.engineFor(AnalyzerBackground)
	if err != nil {
		t.Fatal(err)
	}
	if background.activityModel("model_started") != string(AnalyzerModelGranite33) ||
		background.activityModel("failed") != "" || foreground.activityModel("model_started") != "" {
		t.Fatal("model identity was not scoped to the verified registration and dispatch phase")
	}
	trigger := analyzerTriggerContext{FollowupID: 1, FollowupRevision: 2, TriggerID: 3, TriggerRevision: 4}
	if out, err := background.proposeFollowupTrigger(t.Context(), trigger); err != nil || out.Decision != "false_positive" || calls[len(calls)-1] != "generate_trigger" {
		t.Fatalf("targeted native result: %v %v calls=%v", out, err, calls)
	}
	if _, err := foreground.Propose(t.Context(), []analyzerCandidate{{Ref: 7, Excerpt: "Fixture evidence"}}); !errors.Is(err, errAnalyzerNativeUnavailable) {
		t.Fatalf("existing engine inherited replacement registration: %v", err)
	}
	host.close()
	if host.Register(dispatch, true) {
		t.Fatal("runtime re-registered after shutdown")
	}

}

func TestAnalyzerNativeHostAllowlistedGenerationFailure(t *testing.T) {
	for _, tc := range []struct{ failure, want string }{
		{"context_limit", "context_limit"},
		{"generation_setup_failed", "generation_setup_failed"},
		{"generation_decode_failed", "generation_decode_failed"},
		{"generation_output_limit", "generation_output_limit"},
		{"fixture worker detail", "generation_failed"},
		{"", "generation_failed"},
	} {
		var host AnalyzerNativeHost
		host.Register(func(raw []byte) bool {
			var req analyzerNativeRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatal(err)
			}
			result := analyzerNativeResult{ID: req.ID}
			if req.Operation == "count" {
				result.InputTokens, result.ContextTokens = 64, 4096
			} else {
				result.Failed, result.Failure = true, tc.failure
			}
			wire, _ := json.Marshal(result)
			return host.Complete(wire)
		}, true)
		engine, err := host.engineFor(AnalyzerBackground)
		if err != nil {
			t.Fatal(err)
		}
		_, err = engine.Propose(t.Context(), []analyzerCandidate{{Ref: 7, Excerpt: "Fixture"}})
		if err == nil || analyzerFailureReason(err) != tc.want {
			t.Fatalf("failure %q: expected %q, got %v", tc.failure, tc.want, err)
		}
	}
}

func TestAnalyzerNativeHostCancellationBlocksUntilAcknowledged(t *testing.T) {
	var host AnalyzerNativeHost
	requests := make(chan analyzerNativeRequest, 3)
	host.Register(func(raw []byte) bool {
		var req analyzerNativeRequest
		if json.Unmarshal(raw, &req) != nil {
			return false
		}
		requests <- req
		return true
	}, false)
	engine, err := host.engineFor(AnalyzerForeground)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := engine.Propose(ctx, []analyzerCandidate{{Ref: 7, Excerpt: "Fixture evidence"}})
		done <- err
	}()
	first := <-requests
	if first.Operation != "count" || first.Prompt == "" {
		t.Fatal("missing private request")
	}
	cancel()
	stopped := <-requests
	if stopped.Operation != "cancel" || stopped.ID != first.ID || stopped.Prompt != "" {
		t.Fatal("invalid cancellation envelope")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if _, err := engine.Propose(t.Context(), []analyzerCandidate{{Ref: 7, Excerpt: "Fixture evidence"}}); !errors.Is(err, errAnalyzerNativeUnavailable) {
		t.Fatalf("second native request escaped admission while cancelling: %v", err)
	}
	for _, id := range []string{"wrong-ticket", first.ID} {
		wire, _ := json.Marshal(analyzerNativeResult{ID: id, InputTokens: 50, ContextTokens: 4096})
		if host.Complete(wire) {
			t.Fatal("accepted late or unrelated output")
		}
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if host.pending != nil {
		t.Fatal("late acknowledgement did not release admission")
	}
}

func TestAnalyzerNativeHostABIIsNotAControlRPCRoute(t *testing.T) {
	f := newMCPFixture(t)
	for _, method := range []string{"analyzer.host.register", "analyzer.host.complete", "analyzer.run_now"} {
		if _, err := f.c.handle(method, nil); err == nil {
			t.Fatalf("public route exposed: %s", method)
		}
	}
}

func TestAnalyzerNativeBackgroundUsesExistingOpportunity(t *testing.T) {
	f := newMCPFixture(t)
	c := f.c
	ctx := c.ctx
	clock := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	c.cfg.Now = func() time.Time { return clock }
	c.cfg.Location = time.UTC
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil {
		t.Fatal(err)
	}
	setAnalyzerEnabledForTest(t, ctx, c.Store, store.GlobalProfile, true)
	it := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, NativeID: "native-worker-fixture",
		Kind: "message", Summary: "Fixture reminder", TS: clock.UnixMilli()}
	if _, err := c.Store.InsertItem(ctx, it, false); err != nil {
		t.Fatal(err)
	}
	if err := c.enqueueAnalyzerItem(ctx, it, cv, false); err != nil {
		t.Fatal(err)
	}
	host := c.NativeAnalyzerHost()
	calls := 0
	dispatch := func(raw []byte) bool {
		var req analyzerNativeRequest
		if json.Unmarshal(raw, &req) != nil {
			return false
		}
		calls++
		reply := analyzerNativeResult{ID: req.ID}
		switch req.Operation {
		case "count":
			reply.InputTokens, reply.ContextTokens = 64, 3072
		case "generate":
			reply.Output = `[{"ref":` + idStr(it.ID) + `,"decision":"review","title":"Fixture review"}]`
		default:
			return false
		}
		wire, _ := json.Marshal(reply)
		return host.Complete(wire)
	}
	clock = clock.Add(30 * time.Second)
	host.Register(dispatch, false)
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	if calls != 0 {
		t.Fatal("foreground-only host was used automatically")
	}
	host.Register(dispatch, true)
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	c.NativeAnalyzerSample(31)
	c.sourcesWG.Wait()
	if calls != 0 || c.analyzerHostReason() != "provider_unselected" {
		t.Fatal("registered model became a fallback without an explicitly selected provider")
	}
	engine, err := host.engineFor(AnalyzerBackground)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the private native boundary under the synthetic host guard.
	c.cfg.analyzerEngine = engine
	c.NativeAnalyzerSample(16 | 1 | 2 | 8) // Low power.
	c.sourcesWG.Wait()
	if calls != 0 || c.analyzerHostReason() != "device_power" {
		t.Fatal("low-power sample admitted work")
	}
	c.NativeAnalyzerSample(31)
	c.sourcesWG.Wait()
	rows, err := c.readAnalyzerReviews(ctx, store.GlobalProfile)
	if err != nil || calls != 2 || len(rows) != 1 || rows[0].ItemID != it.ID {
		t.Fatalf("native opportunity did not stage the exact review: calls=%d rows=%d err=%v", calls, len(rows), err)
	}
	clock = clock.Add(61 * time.Second)
	if c.analyzerHostReason() != "host_conditions_unknown" {
		t.Fatal("stale sample admitted work")
	}

}
