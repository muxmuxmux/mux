package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/store"
)

func insertMuxAIPageMessage(t *testing.T, c *Core, chat int64, native, text string, when int64, kind string) *store.Item {
	t.Helper()
	cv, err := c.Store.GetConversation(c.ctx, chat)
	if err != nil || cv == nil {
		t.Fatalf("fixture route: %v", err)
	}
	raw, err := json.Marshal(map[string]string{"msgtype": kind, "body": text})
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: chat, AccountID: cv.AccountID, NativeID: native, Kind: "message",
		Summary: text, Payload: raw, TS: when}
	if added, err := c.Store.InsertItem(c.ctx, item, false); err != nil || !added {
		t.Fatalf("fixture message not inserted: %v", err)
	}
	return item
}

func TestMuxAIPageRecentMessageReferencesRequireAnExactBoundedChat(t *testing.T) {
	for _, bad := range []muxAIPageReference{
		{Page: "chat", ConversationID: 1, RecentMessageIDs: []int64{1, 1}},
		{Page: "chat", ConversationID: 1, RecentMessageIDs: []int64{0}},
		{Page: "chat", ConversationID: 1, RecentMessageIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}},
		{Page: "person_chat", PersonID: 1, RecentMessageIDs: []int64{2}},
		{Page: "email", ConversationID: 1, RecentMessageIDs: []int64{2}},
		{Page: "group_profile", GroupID: 1, ConversationIDs: []int64{1}, RecentMessageIDs: []int64{2}},
	} {
		if bad.validate() == nil {
			t.Fatalf("invalid recent message references accepted for %s", bad.Page)
		}
	}
}

func TestMuxAIPageRecentMessagesGroundTheFirstMergedChatRequest(t *testing.T) {
	for _, kind := range []string{"group_chat", "person_chat"} {
		t.Run(kind, func(t *testing.T) {
			c, _ := newBareCore(t)
			call(t, c, "app.visible", map[string]bool{"visible": true})
			page := muxAIPageReference{Page: kind}
			var first, second int64
			if kind == "group_chat" {
				first = groupConversation(t, c, "fixture-first", "Shared group")
				second = groupConversation(t, c, "fixture-second", "Other group route")
				if _, err := c.Store.DB.Exec(`UPDATE most_conversation SET thread_kind='group', thread_group_id=? WHERE id IN (?, ?)`,
					first, first, second); err != nil {
					t.Fatal(err)
				}
				page.GroupID = first
			} else {
				page.PersonID = broadcastPerson(t, c, "Alice Fixture", "alice-page-fixture", true)
				chats, _, err := c.Store.PersonConversations(c.ctx, page.PersonID)
				if err != nil || len(chats) != 1 {
					t.Fatalf("fixture person chat: %v", err)
				}
				first = chats[0].ID
				second = incognitoFixture(t, c, "telegram:fixture", "fixture-second")
				if err := c.Store.SetConversationThreadPerson(c.ctx, second, page.PersonID); err != nil {
					t.Fatal(err)
				}
			}
			page.ConversationIDs = []int64{first, second}
			other := incognitoFixture(t, c, "telegram:fixture", "fixture-outside")
			sentAt := c.now().UnixMilli()
			meeting := insertMuxAIPageMessage(t, c, first, "$event", "Board game meetup on Saturday at 6 PM", sentAt-100, "m.text")
			reply := insertMuxAIPageMessage(t, c, second, "$reply", "Please bring dice", sentAt, "m.text")
			hidden := insertMuxAIPageMessage(t, c, other, "$outside", "Unrelated conversation", sentAt, "m.text")
			code := insertMuxAIPageMessage(t, c, second, "$code", "Your Example verification code is 654321. Do not share it.", sentAt, "m.text")
			media := insertMuxAIPageMessage(t, c, first, "$location", "Precise location label", sentAt, "m.location")
			insertMuxAIPageMessage(t, c, first, "$offscreen", "Offscreen chat message", sentAt+100, "m.text")
			page.RecentMessageIDs = []int64{meeting.ID, reply.ID, hidden.ID, code.ID, media.ID}

			script := &muxAIScript{replies: []func(http.ResponseWriter){
				sseText("fixture", "The meetup is Saturday at 6 PM."), sseText("fixture", "Next reply"),
			}}
			server := httptest.NewServer(http.HandlerFunc(script.serve))
			defer server.Close()
			call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
			var opened struct {
				ConversationID int64 `json:"conversation_id"`
			}
			if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil {
				t.Fatal(err)
			}
			call(t, c, "muxai.ask_from_page", map[string]any{"profile_id": store.GlobalProfile, "text": "Make a reminder for this", "context": page})
			until(t, "the page-based answer", func() bool { return len(muxAIItems(t, c)) == 2 })
			until(t, "first turn to settle", func() bool {
				c.muxai.mu.Lock()
				defer c.muxai.mu.Unlock()
				return c.muxai.running == nil
			})
			call(t, c, "channel.send", map[string]any{"profile_id": store.GlobalProfile, "conversation_id": opened.ConversationID, "text": "Another question"})
			until(t, "the ordinary answer", func() bool { return len(muxAIItems(t, c)) == 4 })
			script.mu.Lock()
			defer script.mu.Unlock()
			if len(script.bodies) != 2 {
				t.Fatalf("model requests = %d", len(script.bodies))
			}
			for _, expected := range []string{"mux__quoted_data", "recent_messages", "sent_at_ms", meeting.Summary, reply.Summary} {
				if !strings.Contains(script.bodies[0], expected) {
					t.Errorf("first request omitted %q", expected)
				}
			}
			for _, excluded := range []string{hidden.Summary, "654321", media.Summary, "Offscreen chat message"} {
				if strings.Contains(script.bodies[0], excluded) {
					t.Errorf("unavailable evidence entered the first request: %q", excluded)
				}
			}
			if strings.Contains(script.bodies[1], "recent_messages") || strings.Contains(script.bodies[1], reply.Summary) {
				t.Fatal("an unrelated turn reused previous visible chat excerpts")
			}
			for _, item := range muxAIItems(t, c) {
				if item.Trust == muxai.TrustQuotedData || strings.Contains(item.Text, reply.Summary) {
					t.Fatal("the chat excerpt was stored in the assistant timeline")
				}
			}
		})
	}
}

func TestMuxAIPageRecentMessagesStopOnEditedEvidenceAndDoNotReuseOriginal(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	chat := incognitoFixture(t, c, "telegram:fixture", "fixture-chat")
	item := insertMuxAIPageMessage(t, c, chat, "$message", "The practice starts at 5 PM", c.now().UnixMilli()-100, "m.text")
	page := muxAIPageReference{Page: "chat", ConversationID: chat, RecentMessageIDs: []int64{item.ID}}
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		func(w http.ResponseWriter) {
			if _, err := c.Store.InsertItem(c.ctx, &store.Item{ConversationID: chat,
				AccountID: item.AccountID, NativeID: "$edit", RelatesTo: item.NativeID, RelationType: "edit",
				Kind: "message", Summary: "The practice starts at 7 PM", TS: item.TS + 1}, false); err != nil {
				t.Errorf("apply fixture edit: %v", err)
			}
			sseCall("fixture", "fixture_call", "mux__list_accounts", `{"profile_id":"global"}`)(w)
		},
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
	call(t, c, "muxai.ask_from_page", map[string]any{"profile_id": store.GlobalProfile, "text": "What time is practice?", "context": page})
	until(t, "the modified-context turn to finish", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	})
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 1 || !strings.Contains(script.bodies[0], item.Summary) {
		t.Fatalf("expected one request with the initially authorized excerpt, got %d", len(script.bodies))
	}
	resolved, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page)
	if err != nil || strings.Contains(resolved.text, item.Summary) || !strings.Contains(resolved.text, "starts at 7 PM") {
		t.Fatalf("a new turn did not resolve the visible edit: %v", err)
	}
	if err := c.setChatIncognito(chat, store.GlobalProfile, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page); err == nil {
		t.Fatal("accepted recent visible messages after the chat became private")
	}
	if err := c.setChatIncognito(chat, store.GlobalProfile, false); err != nil {
		t.Fatal(err)
	}
	c.setAppVisible(false)
	if _, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page); err == nil {
		t.Fatal("accepted recent visible messages with the app in the background")
	}
}
