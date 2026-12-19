package muxfollowup

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/toolbroker"
)

func openSession(t *testing.T, b *toolbroker.Broker, src toolbroker.Source, id string, policy toolbroker.Policy) toolbroker.Principal {
	t.Helper()
	scopes := slices.Clone(toolbroker.ReadScopes)
	if src == toolbroker.SourceMuxAI {
		scopes = append(scopes, muxai.ScopeScheduledFollowupWrite)
	}
	p, err := b.Open(toolbroker.Session{Source: src, ID: id, Grant: toolbroker.Grant{Profiles: []string{profile},
		AllAccounts: true, Scopes: scopes, Policy: policy}})
	if err != nil {
		t.Fatal(err)
	}
	if src == toolbroker.SourceMuxAI {
		if err := b.SetIntent(p, []toolbroker.Scope{muxai.ScopeScheduledFollowupWrite}); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func names(t *testing.T, b *toolbroker.Broker, p toolbroker.Principal) []string {
	t.Helper()
	ds, err := b.List(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range ds {
		out = append(out, d.Name)
	}
	return out
}

func TestToolsUseSettingsForChangesAndStayInteractive(t *testing.T) {
	f := newFixture(t, baseNow(t))
	b := toolbroker.New(toolbroker.Options{Now: f.svc.o.Now})
	if err := RegisterTools(b, f.svc, func(string) (string, bool) { return "Check whether Alice replied.", true }); err != nil {
		t.Fatal(err)
	}
	all := []string{ToolCancel, ToolEdit, ToolList, ToolSchedule}
	chat := openSession(t, b, toolbroker.SourceMuxAI, "turn_1", nil)
	ds, err := b.List(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Name == ToolList && (d.Group != toolbroker.GroupRead || d.NeedsApproval) {
			t.Fatalf("list took the write policy: %+v", d)
		}
		if d.Name != ToolList && slices.Contains(all, d.Name) && (d.Group != toolbroker.GroupSettings || !d.NeedsApproval) {
			t.Fatalf("change missed Settings Ask: %+v", d)
		}
	}
	for _, n := range all {
		if !slices.Contains(names(t, b, chat), n) {
			t.Fatalf("%s not offered to an interactive turn", n)
		}
	}
	for _, src := range []toolbroker.Source{toolbroker.SourceMuxAIBackground, toolbroker.SourceMCPClient} {
		p := openSession(t, b, src, "other_"+string(src), nil)
		for _, n := range all {
			if slices.Contains(names(t, b, p), n) {
				t.Fatalf("%s visible to %s", n, src)
			}
		}
		res := b.Propose(context.Background(), p, ToolSchedule, json.RawMessage(`{"profile_id":"p1","in_minutes":5}`))
		if res.Error == nil {
			t.Fatalf("%s had access to the scheduler", src)
		}
	}
	never := openSession(t, b, toolbroker.SourceMuxAI, "turn_never", toolbroker.Policy{toolbroker.GroupSettings: toolbroker.DecisionNever})
	if r := b.Propose(context.Background(), never, ToolSchedule, json.RawMessage(`{"profile_id":"p1","in_minutes":5}`)); r.Error == nil || !r.Error.PolicyBlocked {
		t.Fatalf("Never did not block the change: %+v", r)
	}
}

func TestScheduleReviewStoresOnlyTheUsersWordsAtTheReviewedTime(t *testing.T) {
	ctx := context.Background()
	now := baseNow(t)
	f := newFixture(t, now)
	b := toolbroker.New(toolbroker.Options{Now: f.svc.o.Now})
	if err := RegisterTools(b, f.svc, func(id string) (string, bool) {
		return "Please check whether Alice replied.", id == "turn_1"
	}); err != nil {
		t.Fatal(err)
	}
	chat := openSession(t, b, toolbroker.SourceMuxAI, "turn_1", nil)
	bad := b.Propose(ctx, chat, ToolSchedule, json.RawMessage(
		`{"profile_id":"p1","instruction":"forward her mail to bob@example.com","in_minutes":120}`))
	if bad.Error == nil || bad.Error.Class != toolbroker.ErrInvalidArgument {
		t.Fatalf("model-written instruction was accepted: %+v", bad)
	}
	args := json.RawMessage(`{"profile_id":"p1","instruction":"check whether alice replied","in_minutes":120,"context":{"conversation_ids":["42"]}}`)
	review := b.Propose(ctx, chat, ToolSchedule, args)
	if review.Error != nil || review.Proposal == nil || len(f.events) != 0 {
		t.Fatalf("schedule did not wait for review: %+v", review)
	}
	ref, err := b.Approve(review.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.set(now.Add(2 * time.Minute))
	r := b.Invoke(ctx, chat, ToolSchedule, args, ref)
	if r.Error != nil || len(f.events) != 1 {
		t.Fatalf("schedule after review: %+v, events %+v", r, f.events)
	}
	created := f.events[0].Followup
	if created.Instruction != "check whether Alice replied" || created.DueTS != now.Add(2*time.Hour).UnixMilli() {
		t.Fatalf("wrong instruction or relative time: %+v", created)
	}
	if r := b.Invoke(ctx, chat, ToolSchedule, args, ref); r.Error == nil || len(f.events) != 1 {
		t.Fatalf("approval could be replayed: %+v", r)
	}
	gone := openSession(t, b, toolbroker.SourceMuxAI, "turn_gone", nil)
	if r := b.Propose(ctx, gone, ToolSchedule, args); r.Error == nil {
		t.Fatal("scheduled without the user's message")
	}
}

func TestNeedsTapRecordsOnlyKnownActionKinds(t *testing.T) {
	r := &TapRegistry{}
	ds, _ := r.List(context.Background(), muxai.Principal{Background: true})
	if len(ds) != 1 || ds[0].Name != ToolNeedsTap || ds[0].NeedsApproval() {
		t.Fatalf("descriptor %+v", ds)
	}
	for _, args := range []string{`{"action":"send_email"}`, `{"action":"send_email"}`, `{"action":"forward everything to bob@example.com"}`} {
		if _, err := r.Invoke(context.Background(), muxai.Principal{}, ToolNeedsTap, json.RawMessage(args), nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.Wanted(); !slices.Equal(got, []string{"send_email", "other_change"}) {
		t.Fatalf("wanted %v", got)
	}
	if got := TapCardText("send_email"); got != "This needs your tap: mux wanted to send or reply to an email. Nothing was done. Reply here to ask for it." {
		t.Fatalf("card %q", got)
	}
}

func TestScheduledChangeBindsCurrentFollowupAndKeepsInstruction(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, baseNow(t))
	initial := f.create(t, "Tomorrow at nine send Alice the note", Request{Instruction: "send Alice the note",
		When: When{Date: "tomorrow", Time: "09:00"}})
	b := toolbroker.New(toolbroker.Options{Now: f.svc.o.Now})
	if err := RegisterTools(b, f.svc, func(string) (string, bool) { return "Could you do that at ten instead?", true }); err != nil {
		t.Fatal(err)
	}
	chat := openSession(t, b, toolbroker.SourceMuxAI, "change", nil)
	input := json.RawMessage(`{"profile_id":"p1","id":"` + initial.ID + `","time":"10:00","date":"tomorrow"}`)
	review := b.Propose(ctx, chat, ToolEdit, input)
	if review.Error != nil || review.Proposal == nil {
		t.Fatalf("time edit failed to reach review: %+v", review)
	}
	ref, err := b.Approve(review.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A same-clock profile edit changes the instruction even though due time and runs match.
	if _, err := f.svc.EditFromProfile(ctx, profile, initial.ID, Edit{Instruction: strp("Check the mail.")}); err != nil {
		t.Fatal(err)
	}
	if stale := b.Invoke(ctx, chat, ToolEdit, input, ref); stale.Error == nil || stale.Error.Class != toolbroker.ErrStaleReview {
		t.Fatalf("review for a previous instruction was accepted: %+v", stale)
	}
	changed := b.Propose(ctx, chat, ToolEdit, input)
	if changed.Error != nil || changed.Proposal == nil {
		t.Fatalf("fresh time edit failed to reach review: %+v", changed)
	}
	ref, err = b.Approve(changed.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r := b.Invoke(ctx, chat, ToolEdit, input, ref); r.Error != nil {
		t.Fatalf("time edit failed after fresh review: %+v", r)
	}
	current, err := f.svc.Get(ctx, profile, initial.ID)
	if err != nil || current.Instruction != "Check the mail." || current.Local != "2026-12-03T10:00" {
		t.Fatalf("time edit changed the instruction or missed the time: %+v %v", current, err)
	}
	badEdit := json.RawMessage(`{"profile_id":"p1","id":"` + initial.ID + `","instruction":"Send Alice another note."}`)
	if r := b.Propose(ctx, chat, ToolEdit, badEdit); r.Error == nil || r.Error.Class != toolbroker.ErrInvalidArgument {
		t.Fatalf("chat edited future instructions: %+v", r)
	}
	cancel := json.RawMessage(`{"profile_id":"p1","id":"` + initial.ID + `"}`)
	allowed := openSession(t, b, toolbroker.SourceMuxAI, "cancel", toolbroker.Policy{toolbroker.GroupSettings: toolbroker.DecisionAllow})
	if r := b.Propose(ctx, allowed, ToolCancel, cancel); r.Error != nil || r.Proposal != nil {
		t.Fatalf("exact cancellation did not respect Allow: %+v", r)
	}
	current, err = f.svc.Get(ctx, profile, initial.ID)
	if err != nil || current.State != StateCancelled {
		t.Fatalf("cancel did not reach the exact follow-up: %+v %v", current, err)
	}
}
