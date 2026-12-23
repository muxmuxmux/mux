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
		})
	}
}
