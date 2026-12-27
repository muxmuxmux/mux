package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"most/core/store"
	"most/core/toolbroker"
)

func TestMuxAIMatterBrokerRequiresExactEvidence(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	profile := store.GlobalProfile
	const acct = "telegram:synthetic-matters"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: acct, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(c.ctx, "fixture-matter-chat", acct, "dm")
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: chat, AccountID: acct, Kind: "message", NativeID: "fixture-purchase",
		Summary: "The desk is on its way.", TS: c.now().UnixMilli()}
	if _, err := c.Store.InsertItem(c.ctx, item, false); err != nil {
		t.Fatal(err)
	}
	current := true
	ctx := withMatterBackground(c.ctx, profile, []store.AnalyzerRef{{ItemID: item.ID, ConversationID: chat,
		Fingerprint: analyzerFingerprint(item)}}, func(context.Context) error {
		if !current {
			return errors.New("approval changed")
		}
		return nil
	})
	b := c.muxAIBroker()
	scopes := []toolbroker.Scope{toolbroker.ScopeMatterBackground, toolbroker.ScopeMatterWrite}
	grant := toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: scopes,
		Conversations: []string{idStr(chat)}, Policy: toolbroker.Policy{toolbroker.GroupLocal: toolbroker.DecisionAsk}}
	p, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAIBackground, ID: "matter-fixture", Grant: grant})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(p)
	descriptors, err := b.List(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range descriptors {
		if d.Name == "mux.create_matter" {
			found = !d.NeedsApproval
		}
	}
	if !found {
		t.Fatal("exact background grant did not expose the local change")
	}
	invoke := func(ctx context.Context, p toolbroker.Principal, name string, args map[string]any) *toolbroker.Result {
		t.Helper()
		args["profile_id"] = profile
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return b.Propose(ctx, p, name, raw)
	}
	link := func(id int64) []modelFollowupLink {
		return []modelFollowupLink{{Kind: "message", ID: id, ConversationID: chat}}
	}
	create := map[string]any{"title": "Buy a desk", "content": "Ordered a desk.", "add_links": link(item.ID)}
	for _, wrong := range []context.Context{c.ctx, withMatterBackground(c.ctx, "another-profile", nil, nil)} {
		if r := invoke(wrong, p, "mux.create_matter", create); r.Error == nil || r.Error.Class != toolbroker.ErrDenied {
			t.Fatalf("missing evidence grant: %+v", r)
		}
	}
	if r := invoke(ctx, p, "mux.create_matter", map[string]any{"title": "Wrong evidence", "add_links": link(item.ID + 1)}); r.Error == nil || r.Error.Class != toolbroker.ErrDenied {
		t.Fatalf("unattached evidence was accepted: %+v", r)
	}
	checkSaved := func(r *toolbroker.Result) int64 {
		t.Helper()
		if r.Error != nil || r.Proposal != nil || len(r.ReceiptSources) != 1 {
			t.Fatalf("expected an exact local receipt: %+v", r)
		}
		var receipt struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(r.Data, &receipt); err != nil || receipt.ID < 1 {
			t.Fatalf("invalid Matter receipt %s: %v", r.Data, err)
		}
		return receipt.ID
	}
	id := checkSaved(invoke(ctx, p, "mux.create_matter", create))
	if r := invoke(ctx, p, "mux.update_matter", map[string]any{"id": id, "expected_revision": 1,
		"status": "dismissed", "append_note": "This doesn't matter.", "add_links": link(item.ID)}); r.Error == nil || r.Error.Class != toolbroker.ErrDenied {
		t.Fatalf("incoming text supplied authority to dismiss: %+v", r)
	}
	if repeated := checkSaved(invoke(ctx, p, "mux.create_matter", create)); repeated != id {
		t.Fatalf("retry created a second Matter %d", repeated)
	}
	other := checkSaved(invoke(ctx, p, "mux.create_matter", map[string]any{"title": "Set up the office", "add_links": link(item.ID)}))
	if other == id {
		t.Fatal("one source could not connect to two distinct Matters")
	}
	if r := invoke(ctx, p, "mux.update_matter", map[string]any{"id": id, "expected_revision": 1,
		"content": "Contradicted established text.", "add_links": link(item.ID)}); r.Error == nil || r.Error.Class != toolbroker.ErrDenied {
		t.Fatalf("incoming evidence replaced established text: %+v", r)
	}
	update := map[string]any{"id": id, "expected_revision": 1, "append_note": "Carrier confirmed shipment.", "add_links": link(item.ID)}
	checkSaved(invoke(ctx, p, "mux.update_matter", update))
	update["expected_revision"] = 2
	checkSaved(invoke(ctx, p, "mux.update_matter", update))
	row, err := c.reads.InboxFollowup(c.ctx, profile, id)
	if err != nil || row.Revision != 2 || len(row.Sources) != 1 || strings.Count(row.Content, "Carrier confirmed shipment.") != 1 {
		t.Fatalf("revision and links were not preserved %+v: %v", row, err)
	}
	current = false
	if r := invoke(ctx, p, "mux.get_matters", map[string]any{"ids": []int64{id}}); r.Error == nil || r.Error.Class != toolbroker.ErrDenied {
		t.Fatalf("Matter data after incoming grant revocation: %+v", r)
	}
}

func TestMuxAIMatterVisibilityAndInteractiveReview(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	b := c.muxAIBroker()
	scope := toolbroker.ScopeMatterWrite
	grant := toolbroker.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []toolbroker.Scope{scope}}
	args, _ := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "title": "Plan a birthday"})
	for _, source := range []toolbroker.Source{toolbroker.SourceMCPClient, toolbroker.SourceMuxAIBackground, toolbroker.SourceMuxAI} {
		p, err := b.Open(toolbroker.Session{Source: source, ID: string(source), Grant: grant})
		if err != nil {
			t.Fatal(err)
		}
		if err := b.SetIntent(p, []toolbroker.Scope{scope}); err != nil {
			t.Fatal(err)
		}
		res := b.Propose(c.ctx, p, "mux.create_matter", args)
		if source != toolbroker.SourceMuxAI {
			if res.Error == nil || res.Error.Class != toolbroker.ErrNotFound {
				t.Fatalf("%s gained the Matter catalog: %+v", source, res)
			}
		} else {
			if res.Proposal == nil || res.Error != nil || len(res.ReceiptSources) != 0 {
				t.Fatalf("interactive Matter write bypassed review: %+v", res)
			}
			ref, err := b.Approve(res.Proposal.ID)
			if err != nil {
				t.Fatal(err)
			}
			if saved := b.ExecuteApproved(c.ctx, ref); saved.Error != nil || len(saved.ReceiptSources) != 1 {
				t.Fatalf("approved Matter write did not return a verified receipt: %+v", saved)
			}
		}
		b.Close(p)
	}
}

func TestMuxAIMatterWriteNeedsTheLiveExactComposer(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	profile := store.GlobalProfile
	created, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{"title": "Check the lamp"})
	if err != nil {
		t.Fatal(err)
	}
	matter := created.(inboxFollowupView)
	b := c.muxAIBroker()
	intents := []toolbroker.Scope{toolbroker.ScopeMatterWrite}
	grant := toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: intents}
	args := func(id, revision int64, status, extra string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"profile_id":%q,"id":%d,"expected_revision":%d,"status":%q%s}`,
			profile, id, revision, status, extra))
	}
	for _, tc := range []struct {
		label, text, status, extra, title string
		target, readOnly, otherTarget     bool
		policy                            toolbroker.Decision
		wantReview, wantBlocked           bool
		wantOutside                       bool
	}{
		{label: "no trusted composer", status: "done", target: true, wantOutside: true},
		{label: "different Matter", text: "Close this one.", status: "done", target: true, otherTarget: true, wantOutside: true},
		{label: "ordinary chat", text: "Close it.", status: "done", wantReview: true},
		{label: "read only", text: "Close this one.", status: "done", target: true, readOnly: true, wantBlocked: true},
		{label: "read question", text: "What's the current status of this Matter?", status: "done", target: true, wantOutside: true},
		{label: "read question with local Allow", text: "What does this Matter mean?", status: "done", target: true,
			policy: toolbroker.DecisionAllow, wantOutside: true},
		{label: "quoted edit", text: `"Close this one."`, status: "done", target: true, wantOutside: true},
		{label: "reported edit", text: "The message said, close this one.", status: "done", target: true, wantOutside: true},
		{label: "unrelated assertion", text: "The lamp still flickers.", status: "done", target: true, wantOutside: true},
		{label: "different lifecycle", text: "Dismiss this one.", status: "done", target: true, wantOutside: true},
		{label: "extra inferred title", text: "Close this one.", status: "done", target: true, wantOutside: true,
			extra: `,"title":"Lamp fixed"`},
		{label: "unrelated value echoed on wrong field", text: "Call this Lamp fixed and we're done.", status: "done", target: true, wantOutside: true,
			extra: `,"title":"Lamp fixed","next_action":"Lamp fixed"`},
		{label: "polite direct request", text: "Could you mark this as done?", status: "done", target: true},
		{label: "local actions disabled", text: "Close this one.", status: "done", target: true,
			policy: toolbroker.DecisionNever, wantBlocked: true},
		{label: "direct natural mixed edit", text: "The lamp works now, call this Lamp fixed and we're done.",
			status: "done", extra: `,"title":"Lamp fixed"`, title: "Lamp fixed", target: true},
		{label: "direct dismissal", text: "This doesn’t matter.", status: "dismissed", target: true},
		{label: "direct reopen", text: "Let's return to this after all.", status: "open", target: true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			id := tc.label
			if tc.target {
				c.muxai.mu.Lock()
				if c.muxai.followupTargets == nil {
					c.muxai.followupTargets = map[string]int64{}
				}
				c.muxai.followupTargets[id] = matter.ID
				c.muxai.mu.Unlock()
			}
			if !tc.readOnly && tc.text != "" {
				c.setMuxAITurnText(id, tc.text)
				defer c.clearMuxAITurnText(id)
			}
			p, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: id, Grant: grant, ReadOnly: tc.readOnly, MatterThread: tc.target})
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close(p)
			if err := b.SetIntent(p, intents); err != nil {
				t.Fatal(err)
			}
			policy := tc.policy
			if policy == "" {
				policy = toolbroker.DecisionAsk
			}
			if err := b.SetPolicy(p, toolbroker.Policy{toolbroker.GroupLocal: policy}); err != nil {
				t.Fatal(err)
			}
			before, err := c.Store.InboxFollowup(c.ctx, profile, matter.ID)
			if err != nil {
				t.Fatal(err)
			}
			targetID := matter.ID
			if tc.otherTarget {
				targetID++
			}
			result := b.Propose(c.ctx, p, "mux.update_matter", args(targetID, before.Revision, tc.status, tc.extra))
			if tc.wantOutside {
				if result.Error == nil || result.Error.Class != toolbroker.ErrReviewOutsideMatter || result.Proposal != nil {
					t.Fatalf("turn without exact Matter authority did not fail closed: %+v", result)
				}
			} else if tc.wantBlocked {
				if result.Error == nil || result.Proposal != nil {
					t.Fatalf("blocked operation: %+v", result)
				}
			} else if tc.wantReview {
				if result.Error != nil || result.Proposal == nil {
					t.Fatalf("review required: %+v", result)
				}
			} else if result.Error != nil || result.Proposal != nil || len(result.ReceiptSources) != 1 {
				t.Fatalf("exact instruction needs a committed receipt without a card: %+v", result)
			}
			after, err := c.Store.InboxFollowup(c.ctx, profile, matter.ID)
			if err != nil {
				t.Fatal(err)
			}
			want, title := before.Status, before.Title
			if !tc.wantBlocked && !tc.wantReview && !tc.wantOutside {
				want = tc.status
				if tc.title != "" {
					title = tc.title
				}
			}
			if after.Status != want || after.Title != title || (after.ClosedTS != 0) != (want == "dismissed" || want == "done") {
				t.Fatalf("unexpected Matter state: %+v", after)
			}
			if (tc.wantBlocked || tc.wantReview || tc.wantOutside) && after.Revision != before.Revision {
				t.Fatal("a refused edit changed the Matter revision")
			}
		})
	}
}

func TestMuxAIMatterDirectCreateAndNamedRevision(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	b := c.muxAIBroker()
	profile := store.GlobalProfile
	intents := []toolbroker.Scope{toolbroker.ScopeMatterWrite}
	invoke := func(id, text, tool string, policy toolbroker.Decision, fields map[string]any) *toolbroker.Result {
		t.Helper()
		p, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: id,
			Grant: toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: intents}})
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close(p)
		if err := b.SetIntent(p, intents); err != nil {
			t.Fatal(err)
		}
		if err := b.SetPolicy(p, toolbroker.Policy{toolbroker.GroupLocal: policy}); err != nil {
			t.Fatal(err)
		}
		c.setMuxAITurnText(id, text)
		defer c.clearMuxAITurnText(id)
		fields["profile_id"] = profile
		args, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return b.Propose(c.ctx, p, tool, args)
	}
	create := func(title string) map[string]any { return map[string]any{"title": title} }
	created := invoke("direct-create", "Can you create a Matter called Repair the lamp?", "mux.create_matter", toolbroker.DecisionAsk, create("Repair the lamp"))
	if created.Error != nil || created.Proposal != nil || len(created.ReceiptSources) != 1 {
		t.Fatalf("direct create did not return a committed receipt: %+v", created)
	}
	var row struct{ ID, Revision int64 }
	if err := json.Unmarshal(created.Data, &row); err != nil || row.ID <= 0 || row.Revision <= 0 {
		t.Fatalf("direct create did not return the saved Matter and revision: %s, %v", created.Data, err)
	}
	for _, tc := range []struct{ id, text, title string }{
		{"quoted", `"Create a Matter called Repair the lamp"`, "Repair the lamp"},
		{"different", "Create a Matter called Repair the lamp.", "Different project"},
		{"question", "Should I create a Matter called Repair the lamp?", "Repair the lamp"},
	} {
		got := invoke(tc.id, tc.text, "mux.create_matter", toolbroker.DecisionAsk, create(tc.title))
		if got.Error != nil || got.Proposal == nil || len(got.ReceiptSources) != 0 {
			t.Fatalf("%s granted direct creation: %+v", tc.id, got)
		}
	}
	blocked := invoke("blocked", "Create a Matter called Repair the lamp.", "mux.create_matter", toolbroker.DecisionNever, create("Repair the lamp"))
	if blocked.Error == nil || blocked.Proposal != nil || len(blocked.ReceiptSources) != 0 {
		t.Fatalf("Never did not block direct creation: %+v", blocked)
	}
	update := func(revision int64) map[string]any {
		return map[string]any{"id": row.ID, "expected_revision": revision, "status": "done"}
	}
	wrong := invoke("other-id", fmt.Sprintf("Complete Matter #%d.", row.ID+1), "mux.update_matter", toolbroker.DecisionAsk, update(row.Revision))
	if wrong.Error != nil || wrong.Proposal == nil || len(wrong.ReceiptSources) != 0 {
		t.Fatalf("different Matter ID granted a direct edit: %+v", wrong)
	}
	completed := invoke("complete", fmt.Sprintf("Please complete Matter #%d.", row.ID), "mux.update_matter", toolbroker.DecisionAsk, update(row.Revision))
	if completed.Error != nil || completed.Proposal != nil || len(completed.ReceiptSources) != 1 {
		t.Fatalf("exact edit did not return a committed receipt: %+v", completed)
	}
	after, err := c.Store.InboxFollowup(c.ctx, profile, row.ID)
	if err != nil || after.Status != "done" || after.Revision <= row.Revision || after.Title != "Repair the lamp" {
		t.Fatalf("unexpected saved Matter: %+v, %v", after, err)
	}
	stale := invoke("stale", fmt.Sprintf("Complete Matter #%d.", row.ID), "mux.update_matter", toolbroker.DecisionAsk, update(row.Revision))
	if stale.Error == nil || stale.Error.Class != toolbroker.ErrStaleReview || stale.Proposal != nil {
		t.Fatalf("stale exact edit was not rejected: %+v", stale)
	}
}
