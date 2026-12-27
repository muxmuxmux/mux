package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

func TestFollowupTriggerUsesAuthorizedHostAndOneBatch(t *testing.T) {
	f := newMCPFixture(t)
	c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
	now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	c.cfg.Now = func() time.Time { return now }
	c.cfg.Location = time.UTC
	c.cfg.analyzerConditions = func() analyzerHostConditions {
		return analyzerHostConditions{Known: true, Awake: true, Idle: true, BatteryOkay: true, ThermalOkay: true, ObservedAt: now}
	}
	followup, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
		Title: "Collect a fictional computer", Content: "Keep exact pickup instructions", Summary: "Arrange collection", Status: "open",
	}}, now.UnixMilli(), "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil || cv == nil {
		t.Fatalf("fixture chat: %v", err)
	}
	calls := 0
	var dispatchedPrompt string
	runtime := analyzerRuntimeEngine{runtime: analyzerTextFixture{
		count: func(context.Context, string) (int, int, error) { return 220, 3072, nil },
		generate: func(_ context.Context, prompt string, _ int) (string, error) {
			calls++
			dispatchedPrompt = prompt
			if !strings.HasPrefix(prompt, strings.SplitN(analyzerInstructionFixture(t, analyzerTriggerTemplate), "\n", 2)[0]) ||
				!strings.Contains(prompt, followup.Content) || !strings.Contains(prompt, followup.Summary) {
				t.Fatal("target or summaries absent")
			}
			return `{"decision":"false_positive","reason":"Pickup time did not change"}`, nil
		},
	}}
	c.cfg.analyzerEngine = runtime
	due := now.Add(time.Minute).UnixMilli()
	trigger, err := f.s.SaveInboxFollowupTrigger(ctx, profile, followup.ID, followup.Revision, now.UnixMilli(), store.InboxFollowupTrigger{
		Kind: "alarm", Enabled: true, AlarmAt: due,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	followup, err = f.s.InboxFollowup(ctx, profile, followup.ID)
	if err != nil {
		t.Fatal(err)
	}
	setAnalyzerEnabledForTest(t, ctx, c.Store, profile, false)
	if c.nextInboxFollowupAlarm() != 0 {
		t.Fatal("paused profile scheduled a wake")
	}
	setAnalyzerEnabledForTest(t, ctx, f.s, profile, true)
	if c.nextInboxFollowupAlarm() != due {
		t.Fatal("authorized future alarm did not use shared timer")
	}
	if used, err := c.runTargetedFollowupOpportunity(ctx, profile, runtime); used || err != nil {
		t.Fatalf("early alarm: %t %v", used, err)
	}
	now = now.Add(time.Minute)
	if used, err := c.runTargetedFollowupOpportunity(ctx, profile, runtime); !used || err != nil || calls != 1 {
		t.Fatalf("due alarm: %t %d %v", used, calls, err)
	}
	if used, err := c.runTargetedFollowupOpportunity(ctx, profile, runtime); used || err != nil || calls != 1 {
		t.Fatalf("duplicate alarm: %t %d %v", used, calls, err)
	}
	current, err := f.s.InboxFollowup(ctx, profile, followup.ID)
	if err != nil || current.Content != followup.Content || current.Revision != followup.Revision {
		t.Fatalf("unreviewed trigger changed the Follow-up: %v", err)
	}
	_, timeline, err := f.s.InboxFollowupTimeline(ctx, profile, followup.ID, current.Revision, 20)
	if err != nil || len(timeline) == 0 || timeline[0].Kind != "trigger" || timeline[0].Result != "false_positive" {
		t.Fatalf("no durable trigger outcome: %+v %v", timeline, err)
	}
	activity, err := c.readAnalyzerActivity(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range activity.Entries {
		if event.PromptAvailable {
			prompt, err := c.readAnalyzerPrompt(ctx, profile, event.ID)
			if err != nil || !prompt.Available || prompt.Template != analyzerInstructionFixture(t, analyzerTriggerTemplate) || prompt.FollowupID != followup.ID || strings.Contains(prompt.Template, followup.Content) ||
				prompt.RenderedSummaries == "" || !strings.Contains(dispatchedPrompt, prompt.RenderedSummaries) ||
				len(prompt.Summaries) != 1 || prompt.Summaries[0].ID != followup.ID || prompt.Summaries[0].Summary != followup.Summary {
				t.Fatalf("targeted inspection: %+v %v", prompt, err)
			}
			return
		}
	}
	t.Fatalf("trigger %d dispatch absent from Activity", trigger.ID)
}

func TestFollowupTriggerReviewAppliesExactNextActionOnce(t *testing.T) {
	f := newMCPFixture(t)
	c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
	now := time.Now().UnixMilli()
	target, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
		Title: "Fixture", Content: "Grounded content", NextAction: "Wait", Status: "open",
	}}, now, "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	trigger, err := f.s.SaveInboxFollowupTrigger(ctx, profile, target.ID, target.Revision, now, store.InboxFollowupTrigger{Kind: "manual", Enabled: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	target, err = f.s.InboxFollowup(ctx, profile, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil || cv == nil {
		t.Fatalf("fixture chat: %v", err)
	}
	setAnalyzerEnabledForTest(t, ctx, f.s, profile, true)
	scope, err := f.s.AnalyzerScope(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(analyzerTriggerReview{TriggerID: trigger.ID, TriggerRevision: trigger.Revision, ScopeGeneration: scope.Generation, Result: analyzerTriggerResult{
		Decision: "update", NextAction: "Collect at 4", Reason: "Pickup confirmed",
	}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := f.s.AppendInboxFollowupTimeline(ctx, profile, target.ID, store.InboxFollowupEntry{
		Revision: target.Revision, TS: now, Kind: "trigger", Operation: "fixture-trigger-review", Text: "Next action: Collect at 4", Result: string(payload), Status: "review",
	})
	if err != nil {
		t.Fatal(err)
	}
	setAnalyzerEnabledForTest(t, ctx, f.s, profile, false)
	params := map[string]any{"profile_id": profile, "id": target.ID, "sequence": seq, "expected_revision": target.Revision}
	raw, _ := json.Marshal(params)
	if _, err := c.resolveFollowupTrigger(ctx, raw); err != nil {
		t.Fatal(err)
	}
	saved, err := f.s.InboxFollowup(ctx, profile, target.ID)
	if err != nil || saved.NextAction != "Collect at 4" || saved.Content != target.Content || saved.Revision <= target.Revision {
		t.Fatalf("unexpected result %+v %v", saved, err)
	}
	if _, err := c.resolveFollowupTrigger(ctx, raw); !errors.Is(err, store.ErrInboxFollowupRevision) {
		t.Fatalf("replay was not rejected: %v", err)
	}
}

func TestFollowupTriggerActivityRecordsCommittedReview(t *testing.T) {
	for _, kind := range []string{"arrival", "alarm"} {
		t.Run(kind, func(t *testing.T) {
			f := newMCPFixture(t)
			c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
			now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
			c.cfg.Now = func() time.Time { return now }
			c.cfg.Location = time.UTC
			c.cfg.analyzerConditions = func() analyzerHostConditions {
				return analyzerHostConditions{Known: true, Awake: true, Idle: true, BatteryOkay: true, ThermalOkay: true, ObservedAt: now}
			}
			setAnalyzerEnabledForTest(t, ctx, f.s, profile, true)
			followup, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
				Title: "Fictional pickup", NextAction: "Wait", Status: "open",
			}}, now.UnixMilli(), "Fixture")
			if err != nil {
				t.Fatal(err)
			}
			cv, err := f.s.GetConversation(ctx, f.signal)
			if err != nil || cv == nil {
				t.Fatalf("fixture chat: %v", err)
			}
			rule := store.InboxFollowupTrigger{Kind: kind, Enabled: true}
			if kind == "arrival" {
				rule.AccountID, rule.ConversationID, rule.ConversationNative = cv.AccountID, cv.ID, cv.NativeID
				rule.Body = &store.InboxFollowupPattern{Kind: "literal", Value: "ready for pickup"}
			} else {
				rule.AlarmAt = now.Add(time.Minute).UnixMilli()
			}
			trigger, err := f.s.SaveInboxFollowupTrigger(ctx, profile, followup.ID, followup.Revision, now.UnixMilli(), rule, false)
			if err != nil {
				t.Fatal(err)
			}
			followup, err = f.s.InboxFollowup(ctx, profile, followup.ID)
			if err != nil {
				t.Fatal(err)
			}
			var itemID int64
			if kind == "arrival" {
				item := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, Kind: "message", NativeID: "$pickup", Summary: "Ready for pickup at four", TS: now.UnixMilli()}
				if _, err := f.s.InsertItem(ctx, item, false); err != nil {
					t.Fatal(err)
				}
				if err := c.enqueueAnalyzerItem(ctx, item, cv, false); err != nil {
					t.Fatal(err)
				}
				ref := store.AnalyzerRef{ItemID: item.ID, ConversationID: cv.ID, Fingerprint: analyzerFingerprint(item)}
				if queued, err := c.enqueueFollowupArrival(ctx, profile, cv, item, ref); err != nil || !queued {
					t.Fatalf("seed historical targeted occurrence: %t, %v", queued, err)
				}
				itemID = item.ID
			} else {
				now = now.Add(time.Minute)
			}
			newAlarm := now.Add(time.Hour).UnixMilli()
			response, outcome := `{"decision":"update","reason":"Pickup confirmed","next_action":"Collect at four"}`, "followup_updated"
			if kind == "alarm" {
				response, outcome = `{"decision":"adjust_trigger","reason":"Check later","alarm_at":`+idStr(newAlarm)+`}`, "followup_trigger_updated"
			}
			runtime := analyzerRuntimeEngine{runtime: analyzerTextFixture{
				count:    func(context.Context, string) (int, int, error) { return 220, 3072, nil },
				generate: func(context.Context, string, int) (string, error) { return response, nil },
			}}
			c.cfg.analyzerEngine = runtime
			if used, err := c.runTargetedFollowupOpportunity(ctx, profile, runtime); !used || err != nil {
				t.Fatalf("targeted run: %t, %v", used, err)
			}
			activity, err := c.readAnalyzerActivityWithPreview(ctx, profile, true)
			if err != nil || len(activity.Entries) < 2 || activity.Entries[0].Phase != "proposal" || activity.Entries[1].Phase != "model_started" {
				t.Fatalf("expected a proposal without a committed change: %+v, %v", activity, err)
			}
			dispatch := activity.Entries[1]
			if dispatch.RunID == 0 || dispatch.RunID != activity.Entries[0].RunID {
				t.Fatal("proposal was not bound to the exact Analyzer dispatch")
			}
			if kind == "arrival" && (!dispatch.AuditedInput || len(dispatch.Evidence) != 1 || dispatch.Evidence[0].ItemID != itemID || dispatch.Evidence[0].Preview != "Ready for pickup at four") ||
				kind == "alarm" && (!dispatch.NoSourceInput || len(dispatch.Evidence) != 0) {
				t.Fatalf("incorrect dispatch inputs: %+v", dispatch)
			}
			_, entries, err := f.s.InboxFollowupTimeline(ctx, profile, followup.ID, followup.Revision, 20)
			if err != nil || len(entries) == 0 || entries[0].Status != "review" {
				t.Fatalf("review missing: %+v, %v", entries, err)
			}
			raw, _ := json.Marshal(map[string]any{"profile_id": profile, "id": followup.ID, "expected_revision": followup.Revision, "sequence": entries[0].Sequence})
			if _, err := c.resolveFollowupTrigger(ctx, raw); err != nil {
				t.Fatal(err)
			}
			if _, err := c.resolveFollowupTrigger(ctx, raw); !errors.Is(err, store.ErrInboxFollowupRevision) {
				t.Fatalf("review replay: %v", err)
			}
			current, err := f.s.InboxFollowup(ctx, profile, followup.ID)
			if err != nil || current.Revision != followup.Revision+1 || (kind == "arrival" && current.NextAction != "Collect at four") {
				t.Fatalf("unexpected saved result: %+v, %v", current, err)
			}
			if kind == "alarm" {
				currentTrigger, err := f.s.InboxFollowupTrigger(ctx, profile, followup.ID, trigger.ID)
				if err != nil || currentTrigger.AlarmAt != newAlarm || currentTrigger.Revision != trigger.Revision+1 {
					t.Fatalf("unexpected saved trigger: %+v, %v", currentTrigger, err)
				}
			}
			activity, err = c.readAnalyzerActivity(ctx, profile)
			if err != nil || len(activity.Entries) == 0 {
				t.Fatalf("committed activity: %v", err)
			}
			result := activity.Entries[0]
			if result.Phase != "applied" || result.Reason != outcome || result.RunID != dispatch.RunID || result.FollowupID != followup.ID {
				t.Fatalf("committed result was not recorded in its exact turn: %+v", result)
			}
		})
	}
}

func TestFollowupTriggerDefinitionsAreRetainedWithoutIndependentDispatch(t *testing.T) {
	f := newMCPFixture(t)
	c, ctx, profile := f.c, f.c.ctx, store.GlobalProfile
	now := c.now().UnixMilli()
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil || cv == nil {
		t.Fatalf("fixture chat: %v", err)
	}
	setAnalyzerEnabledForTest(t, ctx, f.s, profile, true)
	c.cfg.analyzerEngine = analyzerRuntimeEngine{}
	target, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
		Title: "Collect a computer", Status: "open",
	}}, now, "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	arrival, err := f.s.SaveInboxFollowupTrigger(ctx, profile, target.ID, target.Revision, now, store.InboxFollowupTrigger{
		Kind: "arrival", Enabled: true, AccountID: cv.AccountID, ConversationID: cv.ID, ConversationNative: cv.NativeID,
		Body: &store.InboxFollowupPattern{Kind: "literal", Value: "ready for pickup"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	target, err = f.s.InboxFollowup(ctx, profile, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	manual, err := f.s.SaveInboxFollowupTrigger(ctx, profile, target.ID, target.Revision, now, store.InboxFollowupTrigger{Kind: "manual", Enabled: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	target, err = f.s.InboxFollowup(ctx, profile, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	add := func(native, summary string) *store.Item {
		t.Helper()
		i := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, Kind: "message", NativeID: native, TS: now, Summary: summary}
		if _, err := f.s.InsertItem(ctx, i, false); err != nil {
			t.Fatal(err)
		}
		if err := c.enqueueAnalyzerItem(ctx, i, cv, false); err != nil {
			t.Fatal(err)
		}
		return i
	}
	matched := add("$match", "Ready for pickup today")
	unbound := add("$unbound", "Have a good evening")
	payload, _ := json.Marshal(map[string]any{"profile_id": profile, "id": target.ID, "trigger_id": manual.ID, "expected_revision": target.Revision, "operation_id": "fixture-manual"})
	for _, method := range []string{"followups.run_trigger", "followups.resolve_trigger", "followups.set_trigger", "followups.remove_trigger"} {
		if _, err := c.handle(method, payload); err == nil || !strings.Contains(err.Error(), "retained for reference") {
			t.Fatalf("independent trigger mutation %s remained callable: %v", method, err)
		}
	}
	runs, err := f.s.ClaimInboxFollowupRuns(ctx, profile, "fixture-claim", now, now+60000, 8)
	if err != nil || len(runs) != 0 {
		t.Fatalf("independent targeted occurrences remained scheduled: count=%d err=%v", len(runs), err)
	}
	for _, saved := range []store.InboxFollowupTrigger{arrival, manual} {
		current, err := f.s.InboxFollowupTrigger(ctx, profile, target.ID, saved.ID)
		if err != nil || current.Kind != saved.Kind || current.Revision != saved.Revision {
			t.Fatalf("historical %s trigger changed: %v", saved.Kind, err)
		}
	}
	queue, err := f.s.AnalyzerQueue(ctx, profile)
	if err != nil || len(queue.Refs) != 2 || queue.Refs[0].ItemID != matched.ID || queue.Refs[1].ItemID != unbound.ID {
		t.Fatalf("arrival rule suppressed ordinary intake: %+v %v", queue, err)
	}
}
