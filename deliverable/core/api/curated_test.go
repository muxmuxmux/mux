package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"most/core/store"
)

// newBareCore starts a core with no networks, for API tests that need only the store.
func newBareCore(t *testing.T) (*Core, func() []map[string]any) {
	t.Helper()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	c, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var events []map[string]any
	ready := make(chan struct{}, 1)
	c.SetEventHandler(func(data []byte) {
		var evt map[string]any
		_ = json.Unmarshal(data, &evt)
		mu.Lock()
		events = append(events, evt)
		mu.Unlock()
		if evt["type"] == "core.ready" {
			ready <- struct{}{}
		}
	})
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("core did not become ready")
	}
	t.Cleanup(c.Shutdown)
	return c, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), events...)
	}
}

func call(t *testing.T, c *Core, method string, params any) json.RawMessage {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"method": method, "params": params})
	var resp struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(c.Call(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatalf("%s: %s", method, resp.Error)
	}
	return resp.Result
}

func groupConversation(t *testing.T, c *Core, native, title string) int64 {
	t.Helper()
	ctx := context.Background()
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	id, _, err := c.Store.EnsureConversation(ctx, native, "whatsapp:1", "group")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Store.SetConversationTitle(ctx, id, title)
	if _, err = c.Store.InsertItem(ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: id, Kind: "message",
		NativeID: native + "/1", TS: time.Now().Add(-time.Hour).UnixMilli(), Summary: "hi"}, true); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDraftsAreDebouncedAndSurviveRestart(t *testing.T) {
	c, _ := newBareCore(t)
	conv := groupConversation(t, c, "!g:most.local", "Fords")
	for _, text := range []string{"h", "he", "hello"} {
		call(t, c, "draft.set", map[string]any{"conversation_id": conv, "text": text})
	}
	// Unwritten text is already readable, but not yet in the database.
	if got := string(call(t, c, "draft.get", map[string]any{"conversation_id": conv})); got != `{"text":"hello"}` {
		t.Fatalf("draft.get = %s", got)
	}
	if d, _ := c.Store.Draft(c.ctx, "conv:!g:most.local"); d != "" {
		t.Fatalf("draft written before typing paused: %q", d)
	}
	time.Sleep(draftDelay + 400*time.Millisecond)
	if d, _ := c.Store.Draft(c.ctx, "conv:!g:most.local"); d != "hello" {
		t.Fatalf("stored draft = %q", d)
	}
	// The group thread's composer shares the conversation's draft, and the hub previews it.
	if got := string(call(t, c, "draft.get", map[string]any{"thread_id": fmt.Sprintf("c:%d", conv)})); got != `{"text":"hello"}` {
		t.Fatalf("thread draft.get = %s", got)
	}
	if hub := string(call(t, c, "hub.threads", map[string]any{})); !strings.Contains(hub, `"draft":"hello"`) {
		t.Fatalf("hub has no draft preview: %s", hub)
	}
	// A pending draft is written at shutdown.
	call(t, c, "draft.set", map[string]any{"conversation_id": conv, "text": "hello there"})
	c.flushDrafts()
	if d, _ := c.Store.Draft(c.ctx, "conv:!g:most.local"); d != "hello there" {
		t.Fatalf("flushed draft = %q", d)
	}
	// Clearing deletes at once.
	call(t, c, "draft.set", map[string]any{"conversation_id": conv, "text": ""})
	if d, _ := c.Store.Draft(c.ctx, "conv:!g:most.local"); d != "" {
		t.Fatalf("draft not cleared: %q", d)
	}
}

// TestSnoozeNewMessage covers a new message during a snooze (views.md "Reminders and snooze"): the
// chat comes back early still marked; if the user does not open it, the snooze still notifies at
// its time; opening it after the new message ends the snooze.
func TestSnoozeNewMessage(t *testing.T) {
	c, events := newBareCore(t)
	g1 := groupConversation(t, c, "!g1:most.local", "Fords")
	g2 := groupConversation(t, c, "!g2:most.local", "Climbing")
	t1, t2 := fmt.Sprintf("c:%d", g1), fmt.Sprintf("c:%d", g2)

	due := time.Now().Add(400 * time.Millisecond).UnixMilli()
	// An older client's notify=false is ignored: every snooze notifies and hides.
	call(t, c, "reminder.set", map[string]any{"thread_id": t1, "due_ts": due, "notify": false})
	call(t, c, "reminder.set", map[string]any{"thread_id": t2, "due_ts": due})
	var hub []store.Thread
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{}), &hub)
	if len(hub) != 0 {
		t.Fatalf("snoozed threads in the hub: %+v", hub)
	}

	time.Sleep(20 * time.Millisecond)
	for i, conv := range []int64{g1, g2} {
		if _, err := c.Store.InsertItem(c.ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message",
			NativeID: fmt.Sprintf("$new%d", i), TS: time.Now().UnixMilli(), Summary: "are you there?"}, true); err != nil {
			t.Fatal(err)
		}
	}
	hub = nil
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{}), &hub)
	if len(hub) != 2 {
		t.Fatalf("new messages did not bring the threads back: %+v", hub)
	}
	for _, th := range hub {
		if th.Reminder == nil || th.Reminder.FiredTS != 0 || !th.Reminder.Notify {
			t.Fatalf("thread %s lost its pending snooze: %+v", th.ID, th.Reminder)
		}
	}

	// Opening t1 after its new message ends its snooze; t2 stays pending.
	call(t, c, "channel.mark_read", map[string]any{"conversation_id": g1})
	var st threadState
	_ = json.Unmarshal(call(t, c, "thread.state", map[string]any{"thread_id": t1}), &st)
	if st.Reminder != nil {
		t.Fatalf("t1 snooze after opening = %+v", st.Reminder)
	}
	var next struct {
		DueTS int64 `json:"due_ts"`
	}
	_ = json.Unmarshal(call(t, c, "timers.next", nil), &next)
	if next.DueTS != due {
		t.Fatalf("timers.next = %d, want %d", next.DueTS, due)
	}

	time.Sleep(time.Until(time.UnixMilli(due)) + 100*time.Millisecond)
	call(t, c, "timers.tick", nil)
	fired := map[any]int{}
	for _, e := range events() {
		if e["type"] == "reminder.fired" {
			fired[e["thread_id"]]++
		}
	}
	if fired[t1] != 0 || fired[t2] != 1 {
		t.Fatalf("fired = %v, want only %s once", fired, t2)
	}
	_ = json.Unmarshal(call(t, c, "thread.state", map[string]any{"thread_id": t2}), &st)
	if st.Reminder == nil || st.Reminder.FiredTS == 0 || st.Archived {
		t.Fatalf("t2 after firing = %+v", st)
	}
}

func TestReminderFiresAndSnoozeHides(t *testing.T) {
	c, events := newBareCore(t)
	g1 := groupConversation(t, c, "!g1:most.local", "Fords")
	g2 := groupConversation(t, c, "!g2:most.local", "Climbing")
	t1, t2 := fmt.Sprintf("c:%d", g1), fmt.Sprintf("c:%d", g2)

	// Past times are refused.
	raw, _ := json.Marshal(map[string]any{"method": "reminder.set", "params": map[string]any{"thread_id": t1, "due_ts": 1, "notify": true}})
	if !strings.Contains(string(c.Call(raw)), "past") {
		t.Fatal("a past reminder was accepted")
	}

	due := time.Now().Add(300 * time.Millisecond).UnixMilli()
	call(t, c, "reminder.set", map[string]any{"thread_id": t1, "due_ts": due, "notify": true, "archive": true})
	call(t, c, "reminder.set", map[string]any{"thread_id": t2, "due_ts": time.Now().Add(time.Hour).UnixMilli(), "notify": false})

	var hub []store.Thread
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{}), &hub)
	if len(hub) != 0 {
		t.Fatalf("hidden threads still in the hub: %+v", hub)
	}
	var archived []store.Thread
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{"archived_only": true}), &archived)
	if len(archived) != 2 {
		t.Fatalf("archived view = %+v", archived)
	}
	var next struct {
		DueTS int64 `json:"due_ts"`
	}
	_ = json.Unmarshal(call(t, c, "timers.next", nil), &next)
	if next.DueTS != due {
		t.Fatalf("timers.next = %d, want %d", next.DueTS, due)
	}

	// The alarm's tick fires it (the loop would too); the thread returns marked, on top.
	time.Sleep(400 * time.Millisecond)
	call(t, c, "timers.tick", nil)
	hub = nil
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{}), &hub)
	if len(hub) != 1 || hub[0].ID != t1 || hub[0].Reminder == nil || hub[0].Reminder.FiredTS == 0 {
		t.Fatalf("hub after firing = %+v", hub)
	}
	fired := 0
	for _, e := range events() {
		if e["type"] == "reminder.fired" && e["thread_id"] == t1 && e["title"] == "Fords" {
			fired++
		}
	}
	if fired != 1 {
		t.Fatalf("reminder.fired events = %d", fired)
	}
	// Reading the thread clears the mark.
	call(t, c, "channel.mark_read", map[string]any{"conversation_id": g1})
	var st threadState
	_ = json.Unmarshal(call(t, c, "thread.state", map[string]any{"thread_id": t1}), &st)
	if st.Reminder != nil || st.Archived {
		t.Fatalf("state after read = %+v", st)
	}

	// Clearing a snooze before it fires brings the thread back.
	call(t, c, "reminder.clear", map[string]any{"thread_id": t2})
	hub = nil
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{}), &hub)
	if len(hub) != 2 {
		t.Fatalf("hub after clearing the snooze = %+v", hub)
	}
}
