package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/store"
	"most/core/toolbroker"
)

func TestMuxAIInboxFollowupTurns(t *testing.T) {
	c, events := newBareCore(t)
	profile := store.GlobalProfile
	makeFollowup := func(title, summary, content string) inboxFollowupView {
		t.Helper()
		raw, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{
			"title": title, "summary": summary, "content": content,
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw.(inboxFollowupView)
	}
	selected := makeFollowup("Check the lamp", "Check bulb size", "Selected detail fixture")
	other := makeFollowup("Check the coat", "Check lining", "Unselected private fixture")
	reason := "Record the confirmed bulb size"
	const account = "telegram:synthetic-followup"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	linkChat, _, err := c.Store.EnsureConversation(c.ctx, "fixture-lamp-source", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseText("m", "I found the active entries."),
		sseCall("m", "change", "mux__update_followup", fmt.Sprintf(
			`{"id":%d,"expected_revision":%d,"next_action":"Find an E27 bulb","add_links":[{"kind":"chat","id":%d}],"reason":%q}`,
			selected.ID, selected.Revision, linkChat, reason)),
		sseText("m", "The next action was updated."),
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{
		"base_url": server.URL + "/v1", "model": "m", "key": "sk-test",
	})
	var chat struct {
		ID int64 `json:"conversation_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.open", nil), &chat); err != nil {
		t.Fatal(err)
	}
	call(t, c, "channel.send", map[string]any{
		"conversation_id": chat.ID, "text": "Which follow-ups are active?",
	})
	until(t, "ordinary answer", func() bool {
		for _, event := range events() {
			if event["type"] == "muxai.turn" && event["status"] == "completed" {
				return true
			}
		}
		return false
	})

	var turn struct {
		ID string `json:"turn_id"`
	}
	if err := json.Unmarshal(call(t, c, "followups.turn", map[string]any{
		"profile_id": profile, "id": selected.ID, "text": "Update this follow-up with the confirmed bulb size.",
	}), &turn); err != nil || turn.ID == "" {
		t.Fatalf("turn = %+v, %v", turn, err)
	}
	var approvalID string
	until(t, "targeted approval", func() bool {
		for _, event := range events() {
			if event["type"] == "followups.turn.stage" && event["turn_id"] == turn.ID && event["state"] == "approval" {
				approvalID, _ = event["approval_id"].(string)
				return approvalID != "" && event["approval"] != nil
			}
		}
		return false
	})
	row, err := c.getScopedFollowup(c.ctx, profile, selected.ID)
	if err != nil || row.NextAction != "" || len(row.Sources) != 0 {
		t.Fatalf("updated before approval: %+v, %v", row, err)
	}
	promptParams := map[string]any{"profile_id": profile, "id": selected.ID, "turn_id": turn.ID}
	prompt := string(call(t, c, "followups.turn_prompt", promptParams))
	if !strings.Contains(prompt, `"available":true`) ||
		!strings.Contains(prompt, "Follow-up context v1") ||
		strings.Contains(prompt, "Selected detail fixture") || strings.Contains(prompt, "Check lining") {
		t.Fatalf("unexpected prompt projection: %s", prompt)
	}

	for _, candidate := range []struct {
		ID, Revision int64
		Class        toolbroker.ErrorClass
	}{
		{other.ID, other.Revision, toolbroker.ErrNotFound},
		{selected.ID, selected.Revision + 1, toolbroker.ErrStaleReview},
	} {
		_, _, err := c.muxFollowupEdit(c.ctx, &toolbroker.Call{
			SessionID: turn.ID, Profile: profile,
			Args: json.RawMessage(fmt.Sprintf(`{"id":%d,"expected_revision":%d,"next_action":"Fixture"}`, candidate.ID, candidate.Revision)),
		})
		if err == nil || toolbroker.AsError(err).Class != candidate.Class {
			t.Fatalf("guard = %v, want %s", err, candidate.Class)
		}
	}
	for _, args := range []string{
		fmt.Sprintf(`{"id":%d,"expected_revision":%d,"content":"missing next action"}`, selected.ID, selected.Revision),
		fmt.Sprintf(`{"id":%d,"expected_revision":%d,"next_action":"Fixture","add_links":[{"kind":"chat","id":999999}]}`, selected.ID, selected.Revision),
	} {
		_, _, err := c.muxFollowupEdit(c.ctx, &toolbroker.Call{
			Profile: profile, SessionID: turn.ID, Args: json.RawMessage(args),
		})
		if err == nil {
			t.Fatalf("invalid update prepared: %s", args)
		}
	}
	call(t, c, "muxai.decide", map[string]string{"approval_id": approvalID, "decision": "approve"})
	until(t, "targeted answer", func() bool {
		for _, event := range events() {
			if event["type"] == "followups.turn.stage" && event["turn_id"] == turn.ID && event["state"] == "completed" {
				return true
			}
		}
		return false
	})
	row, err = c.getScopedFollowup(c.ctx, profile, selected.ID)
	if err != nil || row.NextAction != "Find an E27 bulb" || len(row.Sources) != 1 ||
		row.Sources[0].ConversationID != linkChat || row.Revision != selected.Revision+1 {
		t.Fatalf("approved update missing: %+v, %v", row, err)
	}
	_, entries, err := c.Store.InboxFollowupTimeline(c.ctx, profile, selected.ID, row.Revision, 100)
	if err != nil {
		t.Fatal(err)
	}
	var keptReason bool
	for _, entry := range entries {
		keptReason = keptReason || entry.Kind == "tool" && entry.Reason == reason
	}
	if !keptReason {
		t.Fatalf("timeline lost reason: %+v", entries)
	}
	if len(muxAIItems(t, c)) != 2 {
		t.Fatal("targeted chat entered the ordinary Mux AI conversation")
	}
	script.mu.Lock()
	bodies := append([]string(nil), script.bodies...)
	script.mu.Unlock()
	if len(bodies) != 3 ||
		!strings.Contains(bodies[0], "Check bulb size") || !strings.Contains(bodies[0], "Check lining") ||
		strings.Contains(bodies[0], "Selected detail fixture") ||
		!strings.Contains(bodies[1], "Selected detail fixture") || strings.Contains(bodies[1], "Unselected private fixture") ||
		strings.Contains(bodies[2], reason) {
		t.Fatalf("unexpected scoped wire inputs (%d requests)", len(bodies))
	}
	updatedAt := row.ActivityTS
	for _, fixture := range []struct {
		From, To int64
		Want     bool
	}{{updatedAt, updatedAt + 1, true}, {0, updatedAt, false}} {
		result, err := c.muxSearchFollowups(c.ctx, &toolbroker.Call{
			Profile: profile,
			Args:    json.RawMessage(fmt.Sprintf(`{"query":"lamp","from_ts":%d,"to_ts":%d}`, fixture.From, fixture.To)),
		})
		if err != nil || strings.Contains(string(result.Data), "Check bulb size") != fixture.Want ||
			strings.Contains(string(result.Data), "Selected detail fixture") {
			t.Fatalf("scoped date search = %+v, %v", result, err)
		}
	}
	if err := c.setAssistantApprovalPolicy(toolbroker.Policy{toolbroker.GroupRead: toolbroker.DecisionNever}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"profile_id": profile, "id": selected.ID, "text": "Read this Follow-up"})
	if _, err := c.handleFollowupTurn(c.ctx, raw); err != errMuxFollowupReadPolicy {
		t.Fatalf("blocked reads opened targeted chat: %v", err)
	}
	if err := c.setAssistantApprovalPolicy(toolbroker.Policy{}); err != nil {
		t.Fatal(err)
	}
	promptParams["id"] = other.ID
	if got := string(call(t, c, "followups.turn_prompt", promptParams)); !strings.Contains(got, `"available":false`) {
		t.Fatal("different Follow-up opened retained prompt")
	}
	if err := c.Store.SetPref(c.ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	promptParams["id"] = selected.ID
	if got := string(call(t, c, "followups.turn_prompt", promptParams)); !strings.Contains(got, `"available":false`) {
		t.Fatal("inactive profile opened retained prompt")
	}
}

func TestMuxAIInboxFollowupToolsStayOutOfExternalMCP(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	b := c.muxAIBroker()
	for _, source := range []toolbroker.Source{toolbroker.SourceMCPClient, toolbroker.SourceMuxAIBackground} {
		p, err := b.Open(toolbroker.Session{Source: source, ID: string(source), Grant: toolbroker.Grant{
			Profiles: []string{store.GlobalProfile},
		}})
		if err != nil {
			t.Fatal(err)
		}
		list, err := b.List(c.ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range list {
			if strings.Contains(d.Name, "followup") {
				t.Fatalf("%s saw interactive tool %s", source, d.Name)
			}
		}
		b.Close(p)
	}
}

func TestMuxAIInboxFollowupApprovalRejectsReboundLink(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	profile := store.GlobalProfile
	created, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{"title": "Check the lamp"})
	if err != nil {
		t.Fatal(err)
	}
	f := created.(inboxFollowupView)
	const account = "telegram:synthetic-followup"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(c.ctx, "first-fixture", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	b := c.muxAIBroker()
	scopes := []toolbroker.Scope{"followups.update"}
	p, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: "fixture-update", Grant: toolbroker.Grant{
		Profiles: []string{profile}, AllAccounts: true, Scopes: scopes,
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(p)
	if err := b.SetIntent(p, scopes); err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(fmt.Sprintf(`{"profile_id":%q,"id":%d,"expected_revision":%d,"next_action":"Test the lamp","add_links":[{"kind":"chat","id":%d}]}`,
		profile, f.ID, f.Revision, chat))
	proposal := b.Propose(c.ctx, p, "mux.update_followup", args)
	if proposal.Error != nil || proposal.Proposal == nil {
		t.Fatalf("proposal = %+v", proposal)
	}
	review, err := b.Operation(p, proposal.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(review.Review)
	if err != nil || !strings.Contains(string(public), "add_links") || strings.Contains(string(public), "first-fixture") || strings.Contains(string(public), "binding") {
		t.Fatalf("unusable or unsafe public review: %s (%v)", public, err)
	}
	if _, err := c.Store.DB.ExecContext(c.ctx, "UPDATE most_conversation SET native_id=? WHERE id=?", "second-fixture", chat); err != nil {
		t.Fatal(err)
	}
	ref, err := b.Approve(proposal.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := b.ExecuteApproved(c.ctx, ref)
	if result.Error == nil || result.Error.Class != toolbroker.ErrStaleReview {
		t.Fatalf("rebound link result = %+v", result)
	}
	got, err := c.getScopedFollowup(c.ctx, profile, f.ID)
	if err != nil || got.Revision != f.Revision || got.NextAction != "" || len(got.Sources) != 0 {
		t.Fatalf("stale approval changed the row: %+v, %v", got, err)
	}
}
