package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

func TestMatterNoticeIsScopedOneUseAndLeavesTimelineUntouched(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	c, events := newBareCoreWith(t, func() time.Time { return now }, time.UTC)
	c.registerMuxAIFollowupTools()
	ctx := c.ctx
	const profile = store.GlobalProfile
	const text = "One-off fixture: bring a jacket today."
	matter := store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{Title: "Fixture Matter", Status: "open"}}
	matter, err := c.Store.SaveInboxFollowup(ctx, profile, matter, now.UnixMilli(), "Created Matter")
	if err != nil {
		t.Fatal(err)
	}
	broker := c.muxAIBroker()
	scope := toolbroker.ScopeMatterWrite
	principal, err := broker.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: "notice-fixture",
		Grant: toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: []toolbroker.Scope{scope}}})
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close(principal)
	if err := broker.SetIntent(principal, []toolbroker.Scope{scope}); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(matterNoticeArgs{Profile: profile, ID: matter.ID, Revision: matter.Revision,
		Reason: "action_needed", Content: text})
	approve := func() *toolbroker.Result {
		t.Helper()
		proposed := broker.Propose(ctx, principal, muxai.NotifyMatterTool, args)
		if proposed.Error != nil || proposed.Proposal == nil {
			t.Fatal("the required local notice review was unavailable")
		}
		review, found := broker.Proposal(proposed.Proposal.ID)
		if !found || strings.Contains(string(review.Review.Detail), text) || !strings.Contains(string(review.Args), text) {
			t.Fatal("the required review did not bind a content-free durable summary")
		}
		ref, err := broker.Approve(proposed.Proposal.ID)
		if err != nil {
			t.Fatal(err)
		}
		result := broker.ExecuteApproved(ctx, ref)
		_ = broker.ExecuteApproved(ctx, ref)
		return result
	}
	if r := approve(); r.Error != nil || !strings.Contains(string(r.Data), "handed_to_local_app") {
		t.Fatalf("notice was not handed off: %+v", r)
	}
	var notices []map[string]any
	for _, event := range events() {
		if event["type"] == "matter.notification" {
			notices = append(notices, event)
		}
	}
	if len(notices) != 1 {
		t.Fatalf("expected exactly one local notification event, got %d", len(notices))
	}
	raw, _ := json.Marshal(notices[0])
	if strings.Contains(string(raw), text) || strings.Contains(string(raw), "Fixture Matter") {
		t.Fatal("notice exposed its body or title in the general event")
	}
	token, _ := notices[0]["token"].(string)
	if preview, found := c.takeMatterNotice(ctx, token); !found || preview == nil ||
		preview.Title != matter.Title || preview.Body != text {
		t.Fatal("the current scoped one-off body was unavailable")
	}
	if preview, found := c.takeMatterNotice(ctx, token); found || preview != nil {
		t.Fatal("claimed body was replayable")
	}
	link, _ := notices[0]["link"].(string)
	resolve := func(profileID string) (any, error) {
		raw, _ := json.Marshal(map[string]string{"profile_id": profileID, "link": link})
		return c.resolveMuxAILink(ctx, raw)
	}
	if result, err := resolve(profile); err != nil || result.(muxAILinkDestination).FollowupID != matter.ID {
		t.Fatal("tap did not resolve the actual Matter")
	}
	next, err := c.Store.InboxFollowup(ctx, profile, matter.ID)
	if err != nil || next.ActivityTS != matter.ActivityTS || next.Revision != matter.Revision {
		t.Fatal("notification changed the Matter")
	}
	_, timeline, err := c.Store.InboxFollowupTimeline(ctx, profile, matter.ID, matter.Revision, 10)
	if err != nil || len(timeline) != 1 || strings.Contains(timeline[0].Text, text) {
		t.Fatal("one-off notification text reached the Matter timeline")
	}
	prefs, err := c.Store.Prefs(ctx, "muxai.local")
	if err != nil || strings.Contains(prefs["matter_notification_receipts"], text) {
		t.Fatal("a durable receipt retained the notice body")
	}
	if r := approve(); r.Error != nil || !strings.Contains(string(r.Data), "handed_to_local_app") {
		t.Fatal("a separate explicit approval was suppressed")
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", "other-fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(profile); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatal("tap opened across a profile switch")
	}
}

func TestMatterNoticeBackgroundRequiresCurrentLinkedAuthority(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "signal:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "signal", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(ctx, "!matter-fixture", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{AccountID: account, ConversationID: chat, Kind: "message", NativeID: "$notice-fixture",
		Summary: "Bring a jacket today.", TS: c.now().Add(-time.Minute).UnixMilli()}
	if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	ref := store.AnalyzerRef{ItemID: item.ID, ConversationID: chat, Fingerprint: analyzerFingerprint(item)}
	ctx = withMatterBackground(ctx, store.GlobalProfile, []store.AnalyzerRef{ref}, func(context.Context) error { return nil })
	captured := false
	ctx = context.WithValue(ctx, matterNoticeAuthorityKey{}, matterNoticeAuthority{runID: 91, validate: func(context.Context, *store.Store) error {
		if !captured {
			return errors.New("incoming authority was lost")
		}
		return nil
	}})
	call := &toolbroker.Call{Source: toolbroker.SourceMuxAIBackground, Profile: store.GlobalProfile}
	p := matterNoticeArgs{Reason: "action_needed", ItemID: item.ID, ConversationID: chat}
	matter := store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{NextAction: "Bring a jacket",
		Sources: []store.InboxFollowupSource{{ItemID: item.ID, ConversationID: chat}}}}
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err == nil {
		t.Fatal("unowned incoming turn authorized a notification")
	}
	captured = true
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err != nil {
		t.Fatal(err)
	}
	matter.NextAction = ""
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err == nil {
		t.Fatal("an action notice was allowed without a saved next action")
	}
	p.Reason = "time_sensitive"
	matter.DueTS = c.now().Add(25 * time.Hour).UnixMilli()
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err == nil {
		t.Fatal("a deadline outside the attention window was allowed")
	}
	matter.DueTS = c.now().Add(3 * time.Hour).UnixMilli()
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err != nil {
		t.Fatal(err)
	}
	matter.Sources = nil
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, matter); err == nil {
		t.Fatal("unrelated incoming evidence authorized a notification")
	}
}

func TestIncomingMaterialNoticeRequiresANewlySavedDevelopmentWithTheExactEvidence(t *testing.T) {
	c, events := newBareCore(t)
	c.registerMuxAIFollowupTools()
	const profile = store.GlobalProfile
	const account = "signal:fixture"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Network: "signal", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(c.ctx, "!matter-workshop", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	newRef := func(native, summary string) store.AnalyzerRef {
		t.Helper()
		item := &store.Item{AccountID: account, ConversationID: chat, Kind: "message", NativeID: native,
			Summary: summary, TS: c.now().Add(-time.Minute).UnixMilli()}
		if _, err := c.Store.InsertItem(c.ctx, item, false); err != nil {
			t.Fatal(err)
		}
		return store.AnalyzerRef{ItemID: item.ID, ConversationID: chat, Fingerprint: analyzerFingerprint(item)}
	}
	booking := newRef("$booking", "The workshop date is Saturday.")
	clearance := newRef("$clearance", "The tools arrived with the safety inspection completed.")
	turn := func(id int64) context.Context {
		ctx := withMatterBackground(c.ctx, profile, []store.AnalyzerRef{booking, clearance}, func(context.Context) error { return nil })
		return context.WithValue(ctx, matterNoticeAuthorityKey{}, matterNoticeAuthority{
			runID: id, writes: make(map[int64]matterNoticeWrite), validate: func(context.Context, *store.Store) error { return nil },
		})
	}
	broker := c.muxAIBroker()
	grant := toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true,
		Scopes:        []toolbroker.Scope{toolbroker.ScopeMatterBackground, toolbroker.ScopeMatterWrite},
		Conversations: []string{idStr(chat)}, Policy: toolbroker.Policy{toolbroker.GroupLocal: toolbroker.DecisionAsk}}
	principal, err := broker.Open(toolbroker.Session{Source: toolbroker.SourceMuxAIBackground, ID: "material-matter-fixture", Grant: grant})
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close(principal)
	invoke := func(ctx context.Context, tool string, args any) *toolbroker.Result {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return broker.Propose(ctx, principal, tool, raw)
	}
	link := func(ref store.AnalyzerRef) modelFollowupLink {
		return modelFollowupLink{Kind: "message", ID: ref.ItemID, ConversationID: ref.ConversationID}
	}
	type revisionRef struct {
		ID       int64 `json:"id"`
		Revision int64 `json:"revision"`
	}
	save := func(ctx context.Context, tool string, args matterEdit) revisionRef {
		t.Helper()
		r := invoke(ctx, tool, args)
		if r.Error != nil || r.Proposal != nil || len(r.ReceiptSources) != 1 {
			t.Fatalf("expected local Matter save: %+v", r)
		}
		var saved revisionRef
		if err := json.Unmarshal(r.Data, &saved); err != nil || saved.ID <= 0 || saved.Revision <= 0 {
			t.Fatalf("invalid saved Matter: %s (%v)", r.Data, err)
		}
		return saved
	}
	const alert = "Saturday's workshop can go ahead: the tools passed their inspection."
	notice := func(ctx context.Context, saved revisionRef, ref store.AnalyzerRef) *toolbroker.Result {
		t.Helper()
		return invoke(ctx, muxai.NotifyMatterTool, matterNoticeArgs{Profile: profile, ID: saved.ID, Revision: saved.Revision,
			Reason: "material_update", Content: alert, ItemID: ref.ItemID, ConversationID: ref.ConversationID})
	}
	denied := func(result *toolbroker.Result) {
		t.Helper()
		if result.Error == nil || result.Error.Class != toolbroker.ErrDenied || result.Proposal != nil {
			t.Fatalf("expected grounded-update denial, got %+v", result)
		}
	}
	first := turn(21)
	title := "Hold the woodwork workshop"
	created := save(first, "mux.create_matter", matterEdit{Profile: profile, Title: &title, AddLinks: []modelFollowupLink{link(booking)}})
	denied(notice(first, created, booking)) // title and a link do not constitute a material development
	linked := save(first, "mux.update_matter", matterEdit{Profile: profile, ID: created.ID, Revision: created.Revision,
		AddLinks: []modelFollowupLink{link(clearance)}})
	denied(notice(first, linked, clearance)) // attaching a second source alone is insufficient

	saved := save(first, "mux.update_matter", matterEdit{Profile: profile, ID: linked.ID, Revision: linked.Revision,
		AppendNote: alert, AddLinks: []modelFollowupLink{link(clearance)}})
	denied(notice(first, saved, booking)) // linked and in this batch, but not evidence for the saved development
	if r := notice(first, saved, clearance); r.Error != nil || !strings.Contains(string(r.Data), "handed_to_local_app") {
		t.Fatalf("the saved material development was not handed off: %+v", r)
	}

	retry := turn(22)
	principal, err = broker.Open(toolbroker.Session{Source: toolbroker.SourceMuxAIBackground, ID: "material-matter-retry", Grant: grant})
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close(principal)
	repeated := save(retry, "mux.update_matter", matterEdit{Profile: profile, ID: saved.ID, Revision: saved.Revision,
		AppendNote: alert, AddLinks: []modelFollowupLink{link(clearance)}})
	if repeated != saved {
		t.Fatal("a repeated progress note advanced the Matter revision")
	}
	denied(notice(retry, repeated, clearance)) // an idempotent save cannot authorize an alert in a new run
	resaved := save(retry, "mux.update_matter", matterEdit{Profile: profile, ID: saved.ID, Revision: saved.Revision,
		AppendNote: "The inspection clears the workshop for Saturday.", AddLinks: []modelFollowupLink{link(clearance)}})
	if r := notice(retry, resaved, clearance); r.Error != nil || !strings.Contains(string(r.Data), "incoming_notice_already_used") {
		t.Fatalf("the same evidence delivered a second notice after a revision change: %+v", r)
	}
	var announced int
	for _, event := range events() {
		if event["type"] == "matter.notification" {
			announced++
		}
	}
	if announced != 1 {
		t.Fatalf("announced %d changes, want one", announced)
	}
}

func TestMatterNoticeApprovalPersistsNoContent(t *testing.T) {
	const content = "Fictional distinct one-off notification"
	args, _ := json.Marshal(map[string]string{"content": content})
	detail := json.RawMessage(`{"id":41,"revision":3,"reason":"action_needed"}`)
	argsHash := muxai.ArgsHash(args)
	approval := muxai.Approval{Tool: muxai.NotifyMatterTool, Args: args, ArgsHash: argsHash,
		Proposal: &muxai.Proposal{Detail: detail}}
	if data := string(renderMuxAIApprovalData("pending", &approval)); strings.Contains(data, content) ||
		strings.Contains(data, argsHash) || !strings.Contains(data, string(detail)) {
		t.Fatal("pending notice persisted the one-off content")
	}
	if data := renderMuxAIApprovalData("approved", approval); strings.Contains(string(data), content) {
		t.Fatal("finished notice persisted the one-off content")
	}
	if !strings.Contains(string(approval.Args), content) || approval.ArgsHash != argsHash {
		t.Fatal("persisting the receipt invalidated the live approval")
	}
}

func TestMatterUpdateLiftsByMeaningfulActivityAndDoesNotMoveBackward(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const profile = store.GlobalProfile
	save := func(row store.InboxFollowup, at int64) store.InboxFollowup {
		t.Helper()
		result, wrote, err := c.Store.SaveMuxAIMatter(ctx, profile, row, at, "Updated Matter", nil, func(*store.Store) error { return nil })
		if err != nil || !wrote {
			t.Fatalf("Matter save = %t, %v", wrote, err)
		}
		return result
	}
	first := save(store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{Title: "First", Status: "open"}}, 100)
	second := save(store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{Title: "Second", Status: "open"}}, 200)
	first.Progress = "Meaningful progress"
	first = save(first, 300)
	first.Content = "More progress after a wall-clock correction"
	first = save(first, 150)
	rows, err := c.Store.InboxFollowups(ctx, profile, false, "", 0, 0, 2)
	if err != nil || len(rows) != 2 || rows[0].ID != first.ID || rows[0].ActivityTS != 300 || rows[1].ID != second.ID {
		t.Fatal("meaningful Matter activity did not retain its position in Inbox")
	}
}

func TestMatterNoticeIncomingTurnAndRevisionDedup(t *testing.T) {
	c, _ := newBareCore(t)
	const profile = store.GlobalProfile
	now := c.now()
	newMatter := func(title string) store.InboxFollowup {
		t.Helper()
		row, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
			InboxFollowupState: store.InboxFollowupState{Title: title, Status: "open"},
		}, now.UnixMilli(), "Created Matter")
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	claim := func(row store.InboxFollowup, runID int64, evidence string, want bool) {
		t.Helper()
		origin := store.MatterNotificationOrigin{RunID: runID, SourceVersion: evidence}
		got, err := c.Store.ClaimMatterNotification(c.ctx, profile, row.ID, row.Revision, origin, now,
			func(*store.Store, store.InboxFollowup) error { return nil })
		if err != nil || got != want {
			t.Fatalf("notice claim = %t, %v; want %t", got, err, want)
		}
	}
	first, second := newMatter("First"), newMatter("Second")
	claim(first, 1001, "first-version", true)
	claim(second, 1001, "different-item", false)
	claim(first, 1002, "different-item", false)
	claim(second, 1002, "first-version", true) // the same item can support a different Matter
	first.Summary = "New confirmed details"
	first, err := c.Store.SaveInboxFollowup(c.ctx, profile, first, now.UnixMilli(), "Updated Matter")
	if err != nil {
		t.Fatal(err)
	}
	claim(first, 1003, "first-version", false)
	claim(first, 1003, "updated-source-version", true)
	claim(first, 0, "", true)
	claim(first, 0, "", true)
	now = now.Add(25 * time.Hour)
	claim(first, 1004, "first-version", true) // the receipt does not suppress later use indefinitely
}

func TestMatterNoticeDirectComposerUsesOnlyBoundTrustedAuthority(t *testing.T) {
	c, events := newBareCore(t)
	c.registerMuxAIFollowupTools()
	const profile = store.GlobalProfile
	create := func(title string) store.InboxFollowup {
		t.Helper()
		row, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
			InboxFollowupState: store.InboxFollowupState{Title: title, Status: "open"},
		}, c.now().UnixMilli(), "Created Matter")
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	target, other := create("Fixture target"), create("Other fixture")
	broker := c.muxAIBroker()
	scopes := []toolbroker.Scope{toolbroker.ScopeMatterWrite}
	for _, tc := range []struct {
		name, text, want string
		bound, readOnly  bool
		target           store.InboxFollowup
		policy           toolbroker.Decision
		sourceItem       bool
	}{
		{name: "explicit", text: "Please notify me now!", want: "direct", bound: true, target: target},
		{name: "new explicit turn", text: "Notify me now", want: "direct", bound: true, target: target},
		{name: "no trusted composer text", want: "review", bound: true, target: target},
		{name: "quoted incoming text", text: "The email says “notify me now”.", want: "review", bound: true, target: target},
		{name: "conditional language", text: "Notify me now?", want: "review", bound: true, target: target},
		{name: "ordinary assistant chat", text: "Notify me now", want: "review", target: target},
		{name: "unexpected source parameter", text: "Notify me now", want: "review", bound: true, target: target, sourceItem: true},
		{name: "wrong Matter", text: "Notify me now", want: "blocked", bound: true, target: other},
		{name: "read only", text: "Notify me now", want: "blocked", bound: true, target: target, readOnly: true},
		{name: "local actions disabled", text: "Notify me now", want: "blocked", bound: true, target: target, policy: toolbroker.DecisionNever},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "direct-notice-" + tc.name
			if tc.bound {
				c.muxai.mu.Lock()
				if c.muxai.followupTargets == nil {
					c.muxai.followupTargets = make(map[string]int64)
				}
				c.muxai.followupTargets[id] = target.ID
				c.muxai.mu.Unlock()
			}
			if tc.text != "" && !tc.readOnly {
				c.setMuxAITurnText(id, tc.text)
			}
			principal, err := broker.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: id, ReadOnly: tc.readOnly,
				Grant: toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: scopes}})
			if err != nil {
				t.Fatal(err)
			}
			defer c.endMuxAISession(id, principal)
			policy := tc.policy
			if policy == "" {
				policy = toolbroker.DecisionAsk
			}
			if err := broker.SetPolicy(principal, toolbroker.Policy{toolbroker.GroupLocal: policy}); err != nil {
				t.Fatal(err)
			}
			if err := broker.SetIntent(principal, scopes); err != nil {
				t.Fatal(err)
			}
			wirePrincipal := muxai.Principal{Profile: profile, TurnID: id, ReadOnly: tc.readOnly,
				Intent: muxai.IntentScope{Actions: map[string]bool{string(toolbroker.ScopeMatterWrite): true}}}
			wire := &muxai.BrokerRegistry{Broker: broker, Principal: principal, Profile: profile, Intent: scopes}
			if _, err := wire.List(c.ctx, wirePrincipal); err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{"id": tc.target.ID, "expected_revision": tc.target.Revision,
				"reason": "action_needed", "content": "Check the fixture today."}
			if tc.sourceItem {
				fields["source_item_id"], fields["conversation_id"] = 19, 21
			}
			invoke := func() muxai.ToolResult {
				t.Helper()
				args, _ := json.Marshal(fields)
				result, err := wire.Invoke(c.ctx, wirePrincipal, muxai.NotifyMatterTool, args, nil)
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			result := invoke()
			switch tc.want {
			case "direct":
				if result.Pending != nil || result.ErrorClass != "" || !strings.Contains(string(result.Data), "handed_to_local_app") {
					t.Fatalf("explicit local notice was not dispatched: %+v", result)
				}
				fields["content"] = "Different wording for the same one-off alert."
				if repeat := invoke(); repeat.Pending != nil || repeat.ErrorClass != "" ||
					!strings.Contains(string(repeat.Data), "direct_notice_already_used") {
					t.Fatalf("the same composer turn could dispatch again: %+v", repeat)
				}
			case "review":
				if result.Pending == nil || result.ErrorClass != "" {
					t.Fatalf("notice without exact direct authorization skipped review: %+v", result)
				}
			case "blocked":
				if result.Pending != nil || result.ErrorClass == "" {
					t.Fatalf("ineligible notice request was admitted: %+v", result)
				}
			}
		})
	}
	var dispatched int
	for _, event := range events() {
		if event["type"] == "matter.notification" {
			dispatched++
		}
	}
	if dispatched != 2 {
		t.Fatalf("dispatched %d notices, want one for each of the two explicit composer turns", dispatched)
	}
}
