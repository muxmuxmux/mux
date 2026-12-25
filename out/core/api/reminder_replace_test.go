package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"most/core/store"
	"most/core/toolbroker"
)

// TestFailedReminderKeepsTheOldOne: a new reminder replaces a thread's old one in one write, from the
// app and from an assistant's tool, so a write that fails leaves the old one in place.
func TestFailedReminderKeepsTheOldOne(t *testing.T) {
	c, _ := newBareCore(t)
	conv := groupConversation(t, c, "!reminder-replace:most.local", "Fords")
	thread := fmt.Sprintf("c:%d", conv)
	first := time.Now().Add(time.Hour).Truncate(time.Second)
	second := first.Add(time.Hour)
	call(t, c, "reminder.set", map[string]any{"thread_id": thread, "due_ts": first.UnixMilli()})
	due := func() int64 {
		t.Helper()
		r, err := c.Store.ReminderOfConversation(c.ctx, conv)
		if err != nil {
			t.Fatal(err)
		}
		if r == nil {
			t.Fatal("the thread lost its reminder")
		}
		return r.DueTS
	}
	args, _ := json.Marshal(map[string]any{"profile_id": store.EverythingProfile, "chat_id": fmt.Sprint(conv), "action": "remind",
		"remind_at": second.Format(time.RFC3339)})
	remind := func() error {
		_, err := c.executeChatAction(c.ctx, &toolbroker.Call{Approved: true, Profile: store.EverythingProfile, Args: args,
			Grant: toolbroker.Grant{Profiles: []string{store.EverythingProfile}, AllAccounts: true,
				Scopes: []toolbroker.Scope{toolbroker.ScopeChats, toolbroker.ScopeChatReminder}}}, nil)
		return err
	}

	if _, err := c.Store.DB.ExecContext(c.ctx, `CREATE TRIGGER test_reminder_refused BEFORE INSERT ON most_reminder
		BEGIN SELECT RAISE(ABORT, 'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if callErr(c, "reminder.set", map[string]any{"thread_id": thread, "due_ts": second.UnixMilli()}) == "" {
		t.Fatal("a reminder that was not saved reported success")
	}
	if got := due(); got != first.UnixMilli() {
		t.Fatalf("after a failed set the reminder is due at %d, want %d", got, first.UnixMilli())
	}
	if remind() == nil {
		t.Fatal("a tool's reminder that was not saved reported success")
	}
	if got := due(); got != first.UnixMilli() {
		t.Fatalf("after a tool's failed set the reminder is due at %d, want %d", got, first.UnixMilli())
	}

	if _, err := c.Store.DB.ExecContext(c.ctx, `DROP TRIGGER test_reminder_refused`); err != nil {
		t.Fatal(err)
	}
	if err := remind(); err != nil {
		t.Fatal(err)
	}
	if got := due(); got != second.UnixMilli() {
		t.Fatalf("the replaced reminder is due at %d, want %d", got, second.UnixMilli())
	}
}
