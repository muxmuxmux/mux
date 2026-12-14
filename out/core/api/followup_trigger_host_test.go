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

func TestFollowupTriggerArrivalAndManualQueueExactSources(t *testing.T) {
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
	for n := 0; n < 2; n++ {
		result, err := c.handleRunFollowupTrigger(ctx, payload)
		if err != nil || result.(map[string]bool)["queued"] != (n == 0) {
			t.Fatalf("manual replay %d: %v %v", n, result, err)
		}
	}
	runs, err := f.s.ClaimInboxFollowupRuns(ctx, profile, "fixture-claim", now, now+60000, 8)
	if err != nil || len(runs) != 2 {
		t.Fatalf("claim count=%d err=%v", len(runs), err)
	}
	for _, r := range runs {
		switch r.TriggerID {
		case arrival.ID:
			if r.SourceItemID != matched.ID || r.SourceConversationID != cv.ID {
				t.Fatal("arrival lost exact source")
			}
		case manual.ID:
			if r.SourceItemID != 0 || r.SourceKey != "manual:fixture-manual" {
				t.Fatal("manual occurrence lost its identity")
			}
		default:
			t.Fatal("unexpected trigger")
		}
	}
	queue, err := f.s.AnalyzerQueue(ctx, profile)
	if err != nil || len(queue.Refs) != 2 || queue.Refs[0].ItemID != matched.ID || queue.Refs[1].ItemID != unbound.ID {
		t.Fatalf("arrival rule suppressed ordinary intake: %+v %v", queue, err)
	}
}
