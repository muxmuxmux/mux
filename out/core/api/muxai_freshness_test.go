package api

import (
	"slices"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/store"
)

func TestMuxAIFreshnessUsesLocalScopedEvidence(t *testing.T) {
	clock := newTestClock(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	c, _ := newBareCoreWith(t, clock.Now, time.UTC)
	profile := store.GlobalProfile
	ctx := c.ctx
	const account = "telegram:older-matter-fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	const native = "fictional-lamp-thread"
	chat, _, err := c.Store.EnsureConversation(ctx, native, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	currentSource := store.InboxFollowupSource{ConversationID: chat, AccountID: account, ChatNativeID: native}
	now := clock.Now().UnixMilli()
	saveMatter := func(title, status string, src store.InboxFollowupSource, ts int64) store.InboxFollowup {
		t.Helper()
		f := store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{Title: title, Status: status, Sources: []store.InboxFollowupSource{src}}}
		if status == "done" || status == "dismissed" {
			f.ClosedTS = ts
		}
		got, err := c.Store.SaveInboxFollowup(ctx, profile, f, ts, "Fixture")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	old := saveMatter("Lamp collected", "done", currentSource, now)
	saveMatter("Active delivery", "waiting", currentSource, now)
	saveMatter("Legacy source", "done", store.InboxFollowupSource{ConversationID: chat}, now)
	fadedSource := currentSource
	fadedSource.ChatNativeID = "other-thread"
	saveMatter("Unbound source", "done", fadedSource, now)
	withTrigger := saveMatter("Reminder still enabled", "done", currentSource, now)
	if _, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_followup_trigger
		(followup_id,revision,enabled,kind,account_id,conversation_id,alarm_at,config)
		VALUES (?,1,1,'time','',0,0,'{"enabled":true}')`, withTrigger.ID); err != nil {
		t.Fatal(err)
	}
	recentTimeline := saveMatter("Recent timeline", "done", currentSource, now)

	addInstruction := func(text, source, contains string) store.PersonalInstruction {
		t.Helper()
		row, err := c.Store.EditPersonalInstruction(ctx, profile, store.PersonalInstructionEdit{
			Text: &text, Source: &source, Contains: &contains,
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	stale := addInstruction("Use a receipt checklist.", "chat", "receipt")
	addInstruction("Show the renewal date.", "chat", "renewal")
	addInstruction("Record the delivery date.", "email", "delivery")
	addInstruction("Use short paragraphs.", "", "")
	observe := func(source, text string) {
		t.Helper()
		turn := &muxai.Turn{Principal: muxai.Principal{Profile: profile, TurnID: "freshness-fixture"}}
		c.bindPersonalInstructions(turn, []instructionInput{{source: source, text: text}})
		if _, err := turn.ContextItems(ctx); err != nil {
			t.Fatal(err)
		}
	}
	observe("chat", "The light is bright.")
	clock.Advance(93 * 24 * time.Hour)
	observe("chat", "The renewal is scheduled.")
	now = clock.Now().UnixMilli()
	saveMatter("Recently closed", "dismissed", currentSource, now)
	if _, err := c.Store.AppendInboxFollowupTimeline(ctx, profile, recentTimeline.ID, store.InboxFollowupEntry{
		Revision: recentTimeline.Revision, TS: now, Kind: "user", Operation: "fixture:recent", Text: "Check the label again.",
	}); err != nil {
		t.Fatal(err)
	}
	read := func() muxAIFreshnessReview {
		t.Helper()
		r, err := callInboxFollowupFixture(t, c, "muxai.freshness", map[string]any{"profile_id": profile})
		if err != nil {
			t.Fatal(err)
		}
		return r.(muxAIFreshnessReview)
	}
	got := read()
	if len(got.Matters) != 1 || got.Matters[0].ID != old.ID ||
		!slices.Equal(got.Instructions, []muxAIFreshnessInstruction{{ID: stale.ID, Revision: stale.Revision}}) {
		t.Fatalf("freshness review = %+v", got)
	}

	changed := "Use a detailed receipt checklist."
	if _, err := c.Store.EditPersonalInstruction(ctx, profile, store.PersonalInstructionEdit{
		ID: stale.ID, Revision: stale.Revision, Text: &changed,
	}, false); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got.Instructions) != 0 {
		t.Fatalf("edit retained stale observation: %+v", got.Instructions)
	}
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": true})
	if _, err := callInboxFollowupFixture(t, c, "muxai.freshness", map[string]any{"profile_id": profile}); err == nil {
		t.Fatal("Incognito revealed review candidates")
	}
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": false})
	if err := c.Store.SetPref(ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	if _, err := callInboxFollowupFixture(t, c, "muxai.freshness", map[string]any{"profile_id": profile}); err == nil {
		t.Fatal("inactive profile revealed review candidates")
	}
}
