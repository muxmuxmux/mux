package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"most/core/store"
)

func TestMuxAIConversationInstructionsAreScopedAndClearable(t *testing.T) {
	c, _ := newBareCore(t)
	first := incognitoFixture(t, c, "telegram:fixture", "first-room")
	const preference = "Prefer a brief reply in this chat"
	p := map[string]any{"profile_id": store.GlobalProfile, "conversation_id": first}
	var previous struct {
		Text, Revision string
	}
	if err := json.Unmarshal(call(t, c, "muxai.conversation_instructions.get", p), &previous); err != nil || previous.Revision == "" {
		t.Fatalf("could not load editor: %v", err)
	}
	p["text"], p["expected_revision"] = preference, previous.Revision
	if err := json.Unmarshal(call(t, c, "muxai.conversation_instructions.set", p), &previous); err != nil ||
		previous.Text != preference || previous.Revision == p["expected_revision"] {
		t.Fatalf("could not save instruction: %v", err)
	}
	data, _ := json.Marshal(p)
	if _, err := c.handleMuxAIConversationInstruction(c.ctx, "muxai.conversation_instructions.set", data); err == nil {
		t.Fatal("a stale editor overwrote the current preference")
	}
	script := &muxAIScript{replies: []func(http.ResponseWriter){sseText("fixture", "First"), sseText("fixture", "Second")}}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	defer srv.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": srv.URL + "/v1", "model": "fixture", "key": "sk-test"})
	ask := func(want string) {
		call(t, c, "muxai.ask_from_page", map[string]any{
			"profile_id": store.GlobalProfile, "text": "How should I reply?",
			"context": muxAIPageReference{Page: "chat", ConversationID: first},
		})
		until(t, "the quoted context turn", func() bool {
			c.muxai.mu.Lock()
			finished := c.muxai.running == nil
			c.muxai.mu.Unlock()
			if !finished {
				return false
			}
			items := muxAIItems(t, c)
			return len(items) > 0 && items[len(items)-1].Text == want
		})
	}
	ask("First")
	p["text"], p["expected_revision"] = "", previous.Revision
	call(t, c, "muxai.conversation_instructions.set", p)
	ask("Second")
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 2 || !strings.Contains(script.bodies[0], preference) ||
		!strings.Contains(script.bodies[0], "mux__quoted_data") || strings.Contains(script.bodies[1], preference) {
		t.Fatal("conversation instructions were not transient quoted context")
	}
}

func TestMuxAIConversationInstructionsMatchOnlyRecordedGroupAndInput(t *testing.T) {
	c, _ := newBareCore(t)
	anchor := groupConversation(t, c, "fixture-anchor", "Visible route")
	second := groupConversation(t, c, "fixture-other", "Second route")
	unrelated := groupConversation(t, c, "fixture-unrelated", "Unrelated route")
	if _, err := c.Store.DB.Exec(`UPDATE most_conversation SET thread_kind='group', thread_group_id=? WHERE id IN (?,?)`,
		anchor, anchor, second); err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"profile_id": store.GlobalProfile, "group_id": anchor}
	var previous struct{ Revision string }
	if err := json.Unmarshal(call(t, c, "muxai.conversation_instructions.get", p), &previous); err != nil {
		t.Fatal(err)
	}
	p["text"], p["expected_revision"] = "Prefer short group recaps", previous.Revision
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	call(t, c, "muxai.conversation_instructions.set", p)

	current := func(ids ...int64) []muxAIConversationInstructionContext {
		t.Helper()
		result, err := c.muxAIConversationInstructionContext(c.ctx, store.GlobalProfile, ids, muxAIConversationInstructionTarget{}, true)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	got := current(second, unrelated)
	if len(got) != 1 || !reflect.DeepEqual(got[0].ConversationIDs, []string{idStr(second)}) || got[0].GroupID != idStr(anchor) {
		t.Fatalf("group preference escaped its exact evidence: %+v", got)
	}
	if _, err := c.Store.DB.Exec(`UPDATE most_conversation SET thread_group_id=? WHERE id=?`, anchor, unrelated); err != nil {
		t.Fatal(err)
	}
	if got := current(second, unrelated); len(got) != 0 {
		t.Fatalf("a preference followed changed membership: %+v", got)
	}
	if _, err := c.handleMuxAIConversationInstruction(c.ctx, "muxai.conversation_instructions.set", data); err == nil {
		t.Fatal("an editor opened for the old group saved instructions for new membership")
	}
}
