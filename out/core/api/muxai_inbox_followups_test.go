package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/store"
	"most/core/toolbroker"
)

func TestMuxAIInboxFollowupConfirmedToolReceipt(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIFollowupTools()
	profile := store.GlobalProfile
	created, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{"title": "Check the lamp"})
	if err != nil {
		t.Fatal(err)
	}
	f := created.(inboxFollowupView)
	b := c.muxAIBroker()
	scopes := []toolbroker.Scope{"followups.update"}
	p, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: "fixture-receipt", Grant: toolbroker.Grant{
		Profiles: []string{profile}, AllAccounts: true, Scopes: scopes,
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(p)
	if err := b.SetIntent(p, scopes); err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(fmt.Sprintf(`{"profile_id":%q,"id":%d,"expected_revision":%d,"next_action":"Test the lamp"}`, profile, f.ID, f.Revision))
	proposed := b.Propose(c.ctx, p, "mux.update_followup", args)
	if proposed.Error != nil || proposed.Proposal == nil || len(proposed.ReceiptSources) != 0 {
		t.Fatalf("a proposed edit must not have a confirmed receipt: %+v", proposed)
	}
	ref, err := b.Approve(proposed.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := b.ExecuteApproved(c.ctx, ref)
	if result.Error != nil || len(result.ReceiptSources) != 1 {
		t.Fatalf("saved edit did not have a local receipt: %+v", result)
	}
	link := result.ReceiptSources[0].LocalLink
	raw, err := json.Marshal(result)
	if err != nil || link == "" || strings.Contains(string(raw), link) {
		t.Fatal("local receipt missing or exposed in the model result")
	}
	open := func(targetProfile string) (any, error) {
		t.Helper()
		params, _ := json.Marshal(map[string]string{"link": link, "profile_id": targetProfile})
		return c.resolveMuxAILink(c.ctx, params)
	}
	if target, err := open(profile); err != nil || target.(muxAILinkDestination).FollowupID != f.ID {
		t.Fatalf("receipt did not open the saved Follow-up: %v, %v", target, err)
	}
	if _, err := open("other"); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("receipt crossed profiles: %v", err)
	}
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": true})
	if _, err := open(profile); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("receipt opened in Incognito: %v", err)
	}
}

func TestMuxAIMatterPublicBrowserTurnKeepsResearchOutOfLaterContext(t *testing.T) {
	c, events := newBareCore(t)
	profile := store.GlobalProfile
	call(t, c, "app.visible", map[string]bool{"visible": true})
	const detail = "Private Matter context fixture"
	const ask = "Search the web for fictional public guidance"
	const answer = "Public research response fixture"
	created, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{
		"title": "Review the guidance", "content": detail,
	})
	if err != nil {
		t.Fatal(err)
	}
	matter := created.(inboxFollowupView)
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseCall("fixture", "unbound", "mux__browser", fmt.Sprintf(`{"profile_id":%q,"action":"follow_web","element_ref":"web_unknown","tab_id":"","address":""}`, profile)),
		sseText("fixture", answer),
		sseText("fixture", "Ordinary Matter response fixture"),
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
	turn := func(text string) string {
		t.Helper()
		var started struct {
			ID string `json:"turn_id"`
		}
		if err := json.Unmarshal(call(t, c, "followups.turn", map[string]any{
			"profile_id": profile, "id": matter.ID, "text": text,
		}), &started); err != nil || started.ID == "" {
			t.Fatalf("start Matter turn: %+v %v", started, err)
		}
		until(t, "Matter turn completion", func() bool {
			for _, event := range events() {
				if event["type"] == "followups.turn.stage" && event["turn_id"] == started.ID && event["state"] == "completed" {
					return true
				}
			}
			return false
		})
		return started.ID
	}
	webTurn := turn(ask)
	for _, event := range events() {
		if event["type"] == "muxai.browser_public_page" && event["turn_id"] == webTurn {
			t.Fatal("an unbound model link reached Browser")
		}
	}
	row, err := c.getScopedFollowup(c.ctx, profile, matter.ID)
	if err != nil || row.Revision != matter.Revision {
		t.Fatalf("research changed the Matter: %+v %v", row, err)
	}
	_, visible, err := c.Store.InboxFollowupTimeline(c.ctx, profile, row.ID, row.Revision, 20)
	if err != nil {
		t.Fatal(err)
	}
	var saved bool
	for _, entry := range visible {
		if entry.Kind == "assistant" && strings.HasPrefix(entry.Operation, matterPublicBrowserOperation) && entry.Text == answer {
			saved = true
		}
	}
	if !saved {
		t.Fatal("browser answer was not displayed in the selected Matter")
	}
	members, err := c.reads.LoadMembership(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	history, err := c.matterContextHistory(c.ctx, members, &toolbroker.Call{Profile: profile}, row)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range history {
		if entry.Text == answer || entry.Text == ask {
			t.Fatal("public research escaped into the Matter context tool")
		}
	}
	turn("Tell me about this Matter")
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 3 {
		t.Fatalf("expected three model calls, got %d", len(script.bodies))
	}
	for _, body := range script.bodies[:2] {
		var input struct {
			Tools []struct {
				Function struct{ Name string } `json:"function"`
			} `json:"tools"`
		}
		if err := json.Unmarshal([]byte(body), &input); err != nil || len(input.Tools) != 1 ||
			input.Tools[0].Function.Name != "mux__browser" || !strings.Contains(body, ask) || strings.Contains(body, detail) {
			t.Fatalf("public turn received extra tools or private context: %+v %v", input.Tools, err)
		}
	}
	if strings.Contains(script.bodies[2], ask) || strings.Contains(script.bodies[2], answer) || !strings.Contains(script.bodies[2], detail) {
		t.Fatal("later Matter turn replayed research or lost its scoped context")
	}
	if !strings.Contains(script.bodies[2], "When a missing public fact materially affects this Matter") {
		t.Fatal("current Matter chat did not receive public verification guidance")
	}
}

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
	updateRequest := fmt.Sprintf("Update this follow-up with the confirmed bulb size, set the next action to Find an E27 bulb, and link chat #%d.", linkChat)
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseText("m", "I found the active entries."),
		sseCall("m", "change", "mux__update_matter", fmt.Sprintf(
			`{"id":%d,"expected_revision":%d,"next_action":"Find an E27 bulb","add_links":[{"kind":"chat","id":%d}],"reason":%q}`,
			selected.ID, selected.Revision, linkChat, reason)),
		sseText("m", "The next action was updated."),
		sseText("m", "We need an E27 bulb for the lamp."),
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
		"profile_id": profile, "id": selected.ID, "text": updateRequest,
	}), &turn); err != nil || turn.ID == "" {
		t.Fatalf("turn = %+v, %v", turn, err)
	}
	until(t, "targeted answer", func() bool {
		for _, event := range events() {
			if event["type"] == "followups.turn.stage" && event["turn_id"] == turn.ID && event["state"] == "completed" {
				return true
			}
		}
		return false
	})
	for _, event := range events() {
		if event["type"] == "followups.turn.stage" && event["turn_id"] == turn.ID && event["state"] == "approval" {
			t.Fatal("a scoped local update unexpectedly required approval")
		}
	}
	row, err := c.getScopedFollowup(c.ctx, profile, selected.ID)
	if err != nil || row.NextAction != "Find an E27 bulb" || len(row.Sources) != 1 ||
		row.Sources[0].ConversationID != linkChat || row.Revision != selected.Revision+1 {
		t.Fatalf("direct update missing: %+v, %v", row, err)
	}
	promptParams := map[string]any{"profile_id": profile, "id": selected.ID, "turn_id": turn.ID}
	prompt := string(call(t, c, "followups.turn_prompt", promptParams))
	if !strings.Contains(prompt, `"available":true`) ||
		!strings.Contains(prompt, "Matter context:") ||
		strings.Contains(prompt, "Selected detail fixture") || strings.Contains(prompt, "Check lining") {
		t.Fatalf("unexpected prompt projection: %s", prompt)
	}

	const guardTurnID = "fixture-targeted-matter"
	c.muxai.mu.Lock()
	c.muxai.followupTargets[guardTurnID] = selected.ID
	c.muxai.mu.Unlock()
	for _, candidate := range []struct {
		ID, Revision int64
		Class        toolbroker.ErrorClass
	}{
		{other.ID, other.Revision, toolbroker.ErrNotFound},
		{selected.ID, selected.Revision, toolbroker.ErrStaleReview},
	} {
		_, _, err := c.muxFollowupEdit(c.ctx, &toolbroker.Call{
			SessionID: guardTurnID, Profile: profile,
			Args: json.RawMessage(fmt.Sprintf(`{"id":%d,"expected_revision":%d,"next_action":"Fixture"}`, candidate.ID, candidate.Revision)),
		})
		if err == nil || toolbroker.AsError(err).Class != candidate.Class {
			t.Fatalf("guard = %v, want %s", err, candidate.Class)
		}
	}
	for _, args := range []string{
		fmt.Sprintf(`{"id":%d,"expected_revision":%d,"content":"missing next action"}`, row.ID, row.Revision),
		fmt.Sprintf(`{"id":%d,"expected_revision":%d,"next_action":"Fixture","add_links":[{"kind":"chat","id":999999}]}`, row.ID, row.Revision),
	} {
		_, _, err := c.muxFollowupEdit(c.ctx, &toolbroker.Call{
			Profile: profile, SessionID: guardTurnID, Args: json.RawMessage(args),
		})
		if err == nil {
			t.Fatalf("invalid update prepared: %s", args)
		}
	}
	_, entries, err := c.Store.InboxFollowupTimeline(c.ctx, profile, selected.ID, row.Revision, 100)
	if err != nil {
		t.Fatal(err)
	}
	var keptReason, keptOutcome bool
	for _, entry := range entries {
		keptReason = keptReason || entry.Kind == "tool" && entry.Reason == reason
		keptOutcome = keptOutcome || entry.Kind == "outcome" && entry.Status == "completed" && entry.ApprovalID == ""
	}
	if !keptReason || !keptOutcome {
		t.Fatalf("timeline lost reason or direct outcome: reason=%t outcome=%t", keptReason, keptOutcome)
	}
	if len(muxAIItems(t, c)) != 2 {
		t.Fatal("targeted chat entered the ordinary Mux AI conversation")
	}
	// The next turn advances the Matter's activity time.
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

	firstTurn := turn.ID
	if err := json.Unmarshal(call(t, c, "followups.turn", map[string]any{
		"profile_id": profile, "id": selected.ID, "text": "What did we decide?",
	}), &turn); err != nil || turn.ID == "" || turn.ID == firstTurn {
		t.Fatalf("second Matter turn = %+v, %v", turn, err)
	}
	until(t, "second Matter answer", func() bool {
		for _, event := range events() {
			if event["type"] == "followups.turn.stage" && event["turn_id"] == turn.ID && event["state"] == "completed" {
				return true
			}
		}
		return false
	})
	script.mu.Lock()
	bodies := append([]string(nil), script.bodies...)
	script.mu.Unlock()
	if len(bodies) != 4 ||
		!strings.Contains(bodies[0], "Check bulb size") || !strings.Contains(bodies[0], "Check lining") ||
		strings.Contains(bodies[0], "Selected detail fixture") ||
		!strings.Contains(bodies[1], "Selected detail fixture") || strings.Contains(bodies[1], "Unselected private fixture") ||
		strings.Contains(bodies[2], reason) ||
		!strings.Contains(bodies[3], "The next action was updated.") ||
		!strings.Contains(bodies[3], updateRequest) ||
		!strings.Contains(bodies[3], "quoted_data") ||
		strings.Contains(bodies[3], "Unselected private fixture") || strings.Contains(bodies[3], reason) {
		t.Fatalf("unexpected scoped wire inputs (%d requests)", len(bodies))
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

func TestMuxAINaturalMatterReplySavesLocalEditWithoutReview(t *testing.T) {
	c, events := newBareCore(t)
	profile := store.GlobalProfile
	created, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{
		"title": "Check a class fee", "content": "Original note", "next_action": "Check the receipt",
	})
	if err != nil {
		t.Fatal(err)
	}
	matter := created.(inboxFollowupView)
	if err := c.setAssistantApprovalPolicy(toolbroker.Policy{toolbroker.GroupRead: toolbroker.DecisionAllow,
		toolbroker.GroupLocal: toolbroker.DecisionAsk, toolbroker.GroupSend: toolbroker.DecisionAsk}); err != nil {
		t.Fatal(err)
	}
	const title = "Seasonal class fee"
	const content = "The class fee recurs each season."
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseCall("m", "local", "mux__update_matter", fmt.Sprintf(
			`{"id":%d,"expected_revision":%d,"title":%q,"content":%q,"status":"done","next_action":""}`, matter.ID, matter.Revision, title, content)),
		sseText("m", "Saved that confirmation and completed the Matter."),
		sseCall("m", "external", "mux__send_message", `{"conversation_id":42,"body":"Class check"}`),
		sseText("m", "Open Mux AI to review that message."),
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"base_url": server.URL + "/v1", "model": "m", "key": "sk-test"})
	run := func(text string) {
		t.Helper()
		var turn struct {
			ID string `json:"turn_id"`
		}
		if err := json.Unmarshal(call(t, c, "followups.turn", map[string]any{
			"profile_id": profile, "id": matter.ID, "text": text,
		}), &turn); err != nil || turn.ID == "" {
			t.Fatalf("could not start Matter turn: %v", err)
		}
		until(t, "review-free reply", func() bool {
			for _, event := range events() {
				if event["type"] != "followups.turn.stage" || event["turn_id"] != turn.ID {
					continue
				}
				if event["state"] == "approval" {
					t.Fatal("Matter chat opened an approval")
				}
				if event["state"] == "completed" {
					return true
				}
			}
			return false
		})
	}
	run("That class fee repeats every season. Call this Seasonal class fee, set the note to The class fee recurs each season, clear the next action, and close it now that we know.")
	after, err := c.Store.InboxFollowup(c.ctx, profile, matter.ID)
	if err != nil || after.Revision != matter.Revision+1 || after.Status != "done" || after.Title != title ||
		after.Content != content || after.NextAction != "" || len(after.Links) != 0 {
		t.Fatalf("unexpected saved local edit: revision=%d status=%q, %v", after.Revision, after.Status, err)
	}
	run("Send the club a message about the class.")
	_, entries, err := c.Store.InboxFollowupTimeline(c.ctx, profile, matter.ID, after.Revision, 30)
	if err != nil {
		t.Fatal(err)
	}
	var refused, completed bool
	for _, entry := range entries {
		refused = refused || entry.Kind == "outcome" && entry.Status == string(toolbroker.ErrReviewOutsideMatter) &&
			entry.ApprovalID == "" && entry.Text == toolbroker.MatterReviewElsewhereMessage
		completed = completed || entry.Kind == "update" && entry.Status == "matter_resolved"
		if entry.ApprovalID != "" || entry.Status == "completed" && strings.Contains(entry.Text, "mux.send_message") {
			t.Fatal("the Matter kept an approval or claimed a reviewed external action ran")
		}
	}
	if !refused || !completed {
		t.Fatalf("missing truthful outcome: refused=%t completed=%t", refused, completed)
	}
	c.muxai.mu.Lock()
	pending := len(c.muxai.pending)
	c.muxai.mu.Unlock()
	if pending != 0 || string(call(t, c, "followups.pending_review", map[string]any{"profile_id": profile, "id": matter.ID})) != "null" {
		t.Fatal("Matter chat retained a pending approval")
	}
}
