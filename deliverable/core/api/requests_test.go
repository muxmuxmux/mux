package api

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

func reqCall(t *testing.T, c *Core, method string, params any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(params)
	req, _ := json.Marshal(map[string]any{"method": method, "params": json.RawMessage(raw)})
	var resp struct {
		OK     bool           `json:"ok"`
		Result map[string]any `json:"result"`
		Error  string         `json:"error"`
	}
	if err := json.Unmarshal(c.Call(req), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		resp.Result = map[string]any{"error": resp.Error}
	}
	return resp.Result
}

// TestMessageRequestNotifiesOnceQuietly checks requests.md "Notifications": a message request's
// messages never notify as messages; its first one announces the request once, and the switch
// turns the announcement's notification off.
func TestMessageRequestNotifiesOnceQuietly(t *testing.T) {
	ctx := context.Background()
	c, events := newBareCore(t)
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "signal:1", Kind: "chat", Network: "signal"})
	req, _, _ := st.EnsureConversation(ctx, "!req:most.local", "signal:1", "dm")
	second, _, _ := st.EnsureConversation(ctx, "!req2:most.local", "signal:1", "dm")
	_, _ = st.SetConversationRequest(ctx, req, true)
	_, _ = st.SetConversationRequest(ctx, second, true)
	add := func(conv int64, native string) {
		it := &store.Item{AccountID: "signal:1", ConversationID: conv, Kind: "message", NativeID: native, TS: time.Now().UnixMilli(), Summary: "hello there"}
		_, _ = st.InsertItem(ctx, it, true)
		(*sink)(c).ItemAdded(ctx, it, true)
	}
	add(req, "$1")
	add(req, "$2")
	if res := reqCall(t, c, "requests.set_notify", map[string]any{"on": false}); res["notify"] != false {
		t.Fatalf("set_notify = %v", res)
	}
	add(second, "$3")
	var announced []map[string]any
	for _, evt := range events() {
		switch evt["type"] {
		case "item.added":
			if evt["notify"] == true {
				t.Fatalf("a message request's message notified: %v", evt)
			}
		case "request.new":
			announced = append(announced, evt)
		}
	}
	if len(announced) != 2 {
		t.Fatalf("request.new events = %d, want one per request", len(announced))
	}
	first := announced[0]["request"].(map[string]any)
	if announced[0]["notify"] != true || first["kind"] != "message" || first["preview"] != "hello there" || first["accept"] != "Accept" || first["decline"] != "Delete" {
		t.Fatalf("first announcement = %v", announced[0])
	}
	if announced[1]["notify"] != false {
		t.Fatalf("announcement with the switch off = %v", announced[1])
	}
}

// TestRequestsListAndActions checks the list's rows and actions (requests.md "Requests view").
func TestRequestsListAndActions(t *testing.T) {
	ctx := context.Background()
	c, _ := newBareCore(t)
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "messenger:1", Kind: "chat", Network: "messenger"})
	_ = st.UpsertAccount(ctx, &store.Account{ID: "github:matus", Kind: "code", Network: "github"})
	room := localmx.RoomIDFor("messenger", networkid.PortalKey{ID: "100000000000001", Receiver: "100000000000009"})
	conv, _, _ := st.EnsureConversation(ctx, string(room), "messenger:1", "dm")
	peer, _, _ := st.EnsureIdentity(ctx, "messenger", "100000000000001", "")
	_ = st.AddConversationIdentity(ctx, conv, peer)
	_, _ = st.InsertItem(ctx, &store.Item{AccountID: "messenger:1", ConversationID: conv, Kind: "message", NativeID: "$fb", TS: 5000, Summary: "hi, we met at the fair"}, true)
	_, _ = st.SetConversationRequest(ctx, conv, true)
	if _, _, err := st.ReplaceRequests(ctx, "github:matus", []string{store.RequestRepoInvite},
		[]*store.StoredRequest{{Kind: store.RequestRepoInvite, NativeID: "41", Name: "nadja", Context: "Invited you to initech/api (write)", TS: 4000}}, true); err != nil {
		t.Fatal(err)
	}
	res := reqCall(t, c, "requests.list", map[string]any{})
	if res["count"] != float64(2) {
		t.Fatalf("list = %v", res)
	}
	rows := res["requests"].([]any)
	fb, gh := rows[0].(map[string]any), rows[1].(map[string]any)
	if fb["network"] != "messenger" || fb["accept"] != "Accept" || fb["decline"] != "Delete" || fb["open_url"] != "https://www.messenger.com/t/100000000000001" ||
		fb["open_chat"] != true || fb["preview"] != "hi, we met at the fair" {
		t.Fatalf("messenger row = %v", fb)
	}
	if gh["network"] != "github" || gh["accept"] != "Accept" || gh["decline"] != "Decline" || !strings.HasPrefix(gh["id"].(string), "req:") {
		t.Fatalf("github row = %v", gh)
	}
	// Messenger is not running in this core: the tap reports it and the request stays.
	if out := reqCall(t, c, "requests.accept", map[string]any{"id": "conv:" + strconv.FormatInt(conv, 10)}); out["error"] == nil {
		t.Fatalf("accepting without Messenger running = %v", out)
	}
	if again, _ := st.GetConversation(ctx, conv); !again.Request {
		t.Fatal("a failed accept cleared the request")
	}
	// GitHub is not running in this core: the tap reports it and keeps the request.
	if out := reqCall(t, c, "requests.accept", map[string]any{"id": gh["id"]}); out["error"] == nil {
		t.Fatalf("accepting without GitHub running = %v", out)
	}
	if res = reqCall(t, c, "requests.count", map[string]any{}); res["count"] != float64(2) {
		t.Fatalf("count = %v", res)
	}
	if out := reqCall(t, c, "requests.dismiss", map[string]any{"id": gh["id"]}); out["error"] == nil {
		t.Fatal("a stored request was dismissed; only Not in contacts chats can be")
	}
}

// TestReadingARequestSendsNoReceipt checks requests.md "Requests view": opening a message request
// marks it read here only.
func TestReadingARequestSendsNoReceipt(t *testing.T) {
	c, _ := newBareCore(t)
	if m := c.chatMode(&store.Conversation{ID: 1, Network: "signal", Request: true}); m != ModeNever {
		t.Fatalf("mode of a message request = %s, want never", m)
	}
	if m := c.chatMode(&store.Conversation{ID: 1, Network: "signal"}); m != ModeNormal {
		t.Fatalf("mode of an accepted chat = %s, want normal", m)
	}
}
