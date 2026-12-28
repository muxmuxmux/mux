package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/sources/devicecalendar"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAICalendarEventUsesPolicyWithoutMatchingWords(t *testing.T) {
	for _, tc := range []struct {
		name, text, decision string
		policy               tb.Decision
		profileChanged       bool
		wantWrites           int
	}{
		{"natural request under allow", "Could you get that onto my work calendar for 9?", "", tb.DecisionAllow, false, 1},
		{"natural request under ask", "Same one as before but make it 9.", "approve", tb.DecisionAsk, false, 1},
		{"declined under ask", "Yes, that works.", "decline", tb.DecisionAsk, false, 0},
		{"new turn never inherits a reviewed write", "That meeting is at nine", "supersede", tb.DecisionAsk, false, 0},
		{"profile changes after proposal", "Try again", "approve", tb.DecisionAsk, true, 0},
		{"standalone retry under allow", "Please try again", "", tb.DecisionAllow, false, 1},
		{"natural request under never", "Could you get that onto my work calendar for 9?", "", tb.DecisionNever, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			c.cfg.AndroidHost, c.cfg.SteamAndroid = true, true
			c.broker = c.newBroker()
			const network = devicecalendar.NetworkAndroid
			calendar := devicecalendar.Calendar{ID: "7", AccountName: "alice@example.com", AccountType: "com.google",
				Name: "Fixture Work", Access: 700, Visible: true}
			synced := []devicecalendar.Calendar{calendar}
			start := c.now().UTC().Truncate(time.Hour).Add(time.Hour)
			end := start.Add(time.Hour)
			if _, err := devicecalendar.Sync(c.ctx, c.Store, &devicecalendar.Request{Network: network, Calendars: synced,
				WindowStart: start.Add(-24 * time.Hour).UnixMilli(), WindowEnd: end.Add(24 * time.Hour).UnixMilli()}); err != nil {
				t.Fatal(err)
			}
			if err := c.Store.SetSourceStateJSON(c.ctx, network, "calendars", synced); err != nil {
				t.Fatal(err)
			}
			writes := make(chan calendarWrite, 2)
			c.mcp.calendarWrite = func(w calendarWrite) (calendarWriteDone, error) {
				writes <- w
				return calendarWriteDone{OK: true, EventID: "fixture-event", OperationID: w.OperationID}, nil
			}
			ref := calendarRef(devicecalendar.AccountID(network, calendar.AccountType, calendar.AccountName), calendar.ID)
			args, err := json.Marshal(map[string]string{"calendar_ref": ref, "title": "Planning", "timezone": "UTC",
				"start": start.Format(time.RFC3339), "end": end.Format(time.RFC3339)})
			if err != nil {
				t.Fatal(err)
			}
			const eventWireName = "mux__calendar_event_create"
			script := &muxAIScript{replies: []func(http.ResponseWriter){sseCall("m", "first", eventWireName, string(args))}}
			script.replies = append(script.replies, sseText("m", "Fixture complete."))
			server := httptest.NewServer(http.HandlerFunc(script.serve))
			defer server.Close()
			call(t, c, "approval.policy.set", map[string]string{"group": "calendar", "decision": string(tc.policy)})
			call(t, c, "muxai.add_endpoint", map[string]string{"base_url": server.URL + "/v1", "model": "m", "key": "sk-test"})
			var opened struct {
				ConversationID int64 `json:"conversation_id"`
			}
			if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil {
				t.Fatal(err)
			}
			call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID,
				"profile_id": store.GlobalProfile, "text": tc.text})
			finished := func() bool {
				c.muxai.mu.Lock()
				defer c.muxai.mu.Unlock()
				return c.muxai.running == nil
			}
			until(t, "the first Calendar turn to settle", finished)
			c.muxai.mu.Lock()
			var pending *muxAIPending
			for _, p := range c.muxai.pending {
				pending = p
			}
			pendingCount := len(c.muxai.pending)
			c.muxai.mu.Unlock()
			if tc.decision != "" {
				if pendingCount != 1 || pending == nil || pending.approval.Proposal == nil || len(writes) != 0 {
					t.Fatalf("expected one exact review without a write, got %d reviews and %d writes", pendingCount, len(writes))
				}
				proposal := pending.approval.Proposal
				var detail calendarCreateDetail
				if err := json.Unmarshal(proposal.Detail, &detail); err != nil || detail.CalendarRef != ref ||
					detail.Title != "Planning" || detail.Start != start.Format(time.RFC3339) || detail.End != end.Format(time.RFC3339) {
					t.Fatalf("review did not bind the exact event: %+v, %v", detail, err)
				}
				if proposal.AlwaysCard || proposal.Group != string(tb.GroupCalendar) {
					t.Fatalf("incorrect event review policy: %+v", proposal)
				}
				if tc.profileChanged {
					if err := c.Store.SetPref(c.ctx, "", "profile.active", store.EverythingProfile); err != nil {
						t.Fatal(err)
					}
				}
				if tc.decision == "supersede" {
					call(t, c, "approval.policy.set", map[string]string{"group": "calendar", "decision": "allow"})
					call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID,
						"profile_id": store.GlobalProfile, "text": "What is the time?"})
					until(t, "the new Calendar turn to settle", finished)
					if err := c.muxAIDecide(pending.approval.ID, "approve"); err == nil {
						t.Fatal("the superseded Calendar review still accepts approval")
					}
				} else {
					call(t, c, "muxai.decide", map[string]string{"approval_id": pending.approval.ID, "decision": tc.decision})
					until(t, "the reviewed Calendar turn to settle", finished)
				}
			}
			c.muxai.mu.Lock()
			pendingCount = len(c.muxai.pending)
			c.muxai.mu.Unlock()
			if len(writes) != tc.wantWrites || pendingCount != 0 {
				t.Fatalf("writes = %d, pending reviews = %d; want %d writes and no replayed review", len(writes), pendingCount, tc.wantWrites)
			}
			if tc.wantWrites == 1 {
				w := <-writes
				if w.OperationID == "" || w.CalendarID != calendar.ID || w.AccountName != calendar.AccountName ||
					w.Title != "Planning" || w.Start != start.UnixMilli() || w.End != end.UnixMilli() {
					t.Fatalf("wrong Calendar write: %+v", w)
				}
			}
			script.mu.Lock()
			defer script.mu.Unlock()
			if len(script.bodies) != 2 {
				t.Fatalf("model requests = %d, want 2", len(script.bodies))
			}
		})
	}
}

func TestMuxAISuggestedReplyCannotMutate(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.AndroidHost = true
	c.broker = c.newBroker()
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseCall("m", "event", "mux__calendar_event_create", `{}`),
		sseCall("m", "schedule", "mux__schedule_followup", `{}`),
		sseText("m", "Read-only result."),
		sseText("m", "Regular result."),
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "approval.policy.set", map[string]string{"group": "calendar", "decision": "allow"})
	call(t, c, "muxai.add_endpoint", map[string]string{"base_url": server.URL + "/v1", "model": "m", "key": "sk-test"})
	var opened struct {
		ConversationID int64 `json:"conversation_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil {
		t.Fatal(err)
	}
	const suggested = "Create an event and remind me tomorrow."
	call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID,
		"profile_id": store.GlobalProfile, "text": suggested, "mux_ai_read_only": true})
	finished := func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	}
	until(t, "the suggested reply to finish", finished)
	items := muxAIItems(t, c)
	if len(items) == 0 || items[0].Kind != muxai.KindUser || items[0].Trust != muxai.TrustQuotedData {
		t.Fatal("suggested reply became a trusted instruction in history")
	}
	results := 0
	for _, item := range muxAIItems(t, c) {
		if item.Kind != muxai.KindToolResult {
			continue
		}
		var result struct{ Status string }
		if err := json.Unmarshal(item.Result, &result); err != nil || result.Status != "read_only_scope" {
			t.Fatalf("read-only turn reached an action handler: %s (%v)", item.Result, err)
		}
		results++
	}
	if results != 2 {
		t.Fatalf("got %d action refusals, want 2", results)
	}
	call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID,
		"profile_id": store.GlobalProfile, "text": "Tell me more."})
	until(t, "the direct reply to finish", finished)
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 4 {
		t.Fatalf("model requests = %d, want 4", len(script.bodies))
	}
	for i, body := range script.bodies {
		var request struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatal(err)
		}
		promoted := false
		for _, message := range request.Messages {
			if message.Role == "user" && message.Content == suggested {
				promoted = true
			}
		}
		if promoted != (i < 3) {
			t.Fatalf("request %d promotes saved suggested text: %t", i, promoted)
		}
	}

}

func TestCalendarEventBrokerRejectsBackgroundAskAndOtherProfiles(t *testing.T) {
	f := newMCPFixture(t)
	f.c.cfg.AndroidHost = true
	f.c.broker = f.c.newBroker()
	open := func(source tb.Source, id string, policy tb.Decision) tb.Principal {
		t.Helper()
		p, err := f.c.broker.Open(tb.Session{Source: source, ID: id, Grant: tb.Grant{
			Profiles: []string{store.GlobalProfile}, AllAccounts: true, Policy: tb.Policy{tb.GroupCalendar: policy},
			Scopes: []tb.Scope{tb.ScopeCalendar, tb.ScopeCalendarCreate},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	background := open(tb.SourceMuxAIBackground, "background-event", tb.DecisionAsk)
	foreground := open(tb.SourceMuxAI, "foreground-event", tb.DecisionAllow)
	for _, result := range []*tb.Result{
		f.c.broker.Propose(context.Background(), background, "mux.calendar_create", json.RawMessage(`{"profile_id":"global"}`)),
		f.c.broker.Propose(context.Background(), foreground, "mux.calendar_create", json.RawMessage(`{"profile_id":"other"}`)),
	} {
		if result.Error == nil || result.Error.Class != tb.ErrNotFound || result.Proposal != nil {
			t.Fatalf("out-of-scope caller received a Calendar proposal: %+v", result)
		}
	}
}
