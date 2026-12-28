package api

import (
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/store"
)

func TestProfilesAPI(t *testing.T) {
	c, events := newBareCore(t)
	conv := groupConversation(t, c, "!g:most.local", "Fords")

	var list profileList
	_ = json.Unmarshal(call(t, c, "profiles.list", nil), &list)
	if len(list.Profiles) != 1 || list.Profiles[0].ID != store.GlobalProfile || list.Profiles[0].UnreadThreads != 1 || list.EverythingUnread != 1 {
		t.Fatalf("initial list = %+v", list)
	}

	var work store.Profile
	_ = json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work", "icon": "briefcase", "color": "blue"}), &work)
	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": "whatsapp:1", "member": true})
	var hub []store.Thread
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{"profile_id": work.ID}), &hub)
	if len(hub) != 1 {
		t.Fatalf("work hub = %+v", hub)
	}
	_ = json.Unmarshal(call(t, c, "hub.threads", map[string]any{"profile_id": store.GlobalProfile}), &hub)
	if len(hub) != 0 {
		t.Fatalf("global hub = %+v", hub)
	}

	// Assign the group to Global by its conversation, then back to automatic.
	call(t, c, "profiles.assign", map[string]any{"conversation_id": conv, "profile_id": store.GlobalProfile})
	var tp store.ThreadProfiles
	_ = json.Unmarshal(call(t, c, "profiles.of_thread", map[string]any{"conversation_id": conv}), &tp)
	if tp.Assigned != store.GlobalProfile || len(tp.Claims) != 1 {
		t.Fatalf("of_thread = %+v", tp)
	}
	call(t, c, "profiles.assign", map[string]any{"conversation_id": conv, "profile_id": ""})

	// Search is scoped: the group's message is in Work, not in Global.
	if got := string(call(t, c, "search", map[string]any{"query": "hi", "profile_id": store.GlobalProfile})); strings.Contains(got, `"item"`) {
		t.Fatalf("global search = %s", got)
	}

	// Silent: the event carries the delivery and the owning profile.
	silent := "silent"
	call(t, c, "profiles.update", map[string]any{"id": work.ID, "notify": silent})
	it := &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message", NativeID: "!g/2", TS: time.Now().UnixMilli(), Summary: "ping"}
	(*sink)(c).ItemAdded(c.ctx, it, true)
	evt := lastEvent(events(), "item.added")
	if evt["notify"] != true || evt["delivery"] != "silent" || evt["profile_id"] != work.ID || evt["profile_name"] != "Work" {
		t.Fatalf("silent event = %v", evt)
	}
	off := "off"
	call(t, c, "profiles.update", map[string]any{"id": work.ID, "notify": off})
	(*sink)(c).ItemAdded(c.ctx, it, true)
	if evt = lastEvent(events(), "item.added"); evt["notify"] != false || evt["delivery"] != "none" {
		t.Fatalf("off event = %v", evt)
	}

	// Quiet hours validate their mode.
	raw, _ := json.Marshal(map[string]any{"method": "profiles.set_quiet", "params": map[string]any{"mode": "loud"}})
	if !strings.Contains(string(c.Call(raw)), "error") {
		t.Fatal("bad quiet mode accepted")
	}
	call(t, c, "profiles.set_quiet", map[string]any{"mode": "silent",
		"windows": []map[string]any{{"days": []int{1, 2, 3, 4, 5, 6, 7}, "start": "22:00", "end": "07:00"}}})
	_ = json.Unmarshal(call(t, c, "profiles.list", nil), &list)
	if len(list.Quiet.Windows) != 1 || list.Quiet.Mode != "silent" {
		t.Fatalf("quiet = %+v", list.Quiet)
	}
	call(t, c, "device.timezone", map[string]any{"zone": "Europe/Bratislava"})
	if c.location().String() != "Europe/Bratislava" {
		t.Fatalf("zone = %v", c.location())
	}

	call(t, c, "profiles.delete", map[string]any{"id": work.ID})
	_ = json.Unmarshal(call(t, c, "profiles.list", nil), &list)
	if len(list.Profiles) != 1 {
		t.Fatalf("after delete = %+v", list.Profiles)
	}
}

func TestProfileSummary(t *testing.T) {
	c, events := newBareCore(t)
	conv := groupConversation(t, c, "!g:most.local", "Fords")
	// The core's own goroutines read the location too (the shared timer), so set it under its lock.
	c.profiles.mu.Lock()
	c.profiles.loc = time.UTC
	c.profiles.mu.Unlock()
	var work store.Profile
	_ = json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &work)
	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": "whatsapp:1", "member": true})
	// A window three days away, so now is outside it and messages are held.
	day := (int(time.Now().UTC().Weekday())+3)%7 + 1
	call(t, c, "profiles.update", map[string]any{"id": work.ID, "outside": "summary",
		"schedule": []map[string]any{{"days": []int{day}, "start": "10:00", "end": "11:00"}}})
	it := &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message", NativeID: "!g/2", TS: time.Now().UnixMilli(), Summary: "ping"}
	(*sink)(c).ItemAdded(c.ctx, it, true)
	if evt := lastEvent(events(), "item.added"); evt["notify"] != false || evt["delivery"] != "held" {
		t.Fatalf("held event = %v", evt)
	}
	if c.nextProfileEdge() == 0 {
		t.Fatal("no summary edge")
	}
	p, _ := c.Store.GetProfile(c.ctx, work.ID)
	c.announceSummary(c.ctx, p, false, time.Now().Add(-2*time.Hour).UnixMilli(), time.Now().UnixMilli())
	evt := lastEvent(events(), "profiles.summary")
	if evt == nil || evt["profile_id"] != work.ID || evt["total"] != float64(1) {
		t.Fatalf("summary = %v", evt)
	}
	// Read meanwhile: nothing to announce.
	_ = c.Store.MarkConversationRead(c.ctx, conv)
	n := len(events())
	c.announceSummary(c.ctx, p, false, time.Now().Add(-2*time.Hour).UnixMilli(), time.Now().UnixMilli())
	for _, e := range events()[n:] {
		if e["type"] == "profiles.summary" {
			t.Fatalf("summary after read: %v", e)
		}
	}
}

func TestGlobalIsRenamedAndNamesItsNotifications(t *testing.T) {
	c, events := newBareCore(t)
	conv := groupConversation(t, c, "!g:most.local", "Fords")
	var g store.Profile
	_ = json.Unmarshal(call(t, c, "profiles.update", map[string]any{"id": store.GlobalProfile, "name": "Personal", "icon": "home", "color": "green"}), &g)
	if g.Name != "Personal" || g.Icon != "home" || g.Color != "green" {
		t.Fatalf("global = %+v", g)
	}
	it := &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message", NativeID: "!g/2", TS: time.Now().UnixMilli(), Summary: "ping"}
	// Without a custom profile Global stays unnamed in notifications.
	(*sink)(c).ItemAdded(c.ctx, it, true)
	if evt := lastEvent(events(), "item.added"); evt["profile_name"] != nil {
		t.Fatalf("event without custom profiles = %v", evt)
	}
	call(t, c, "profiles.create", map[string]any{"name": "Work"})
	(*sink)(c).ItemAdded(c.ctx, it, true)
	if evt := lastEvent(events(), "item.added"); evt["profile_name"] != "Personal" || evt["profile_color"] != "green" || evt["profile_id"] != nil {
		t.Fatalf("global event = %v", evt)
	}
}

func lastEvent(evts []map[string]any, typ string) map[string]any {
	for i := len(evts) - 1; i >= 0; i-- {
		if evts[i]["type"] == typ {
			return evts[i]
		}
	}
	return nil
}

// A summary pass reads the quiet hours, announces, then writes the whole setting back with its
// mark. A save in between would be undone by that write, so it waits for the pass.
func TestQuietHoursSaveWaitsForSummaryPass(t *testing.T) {
	c, _ := newBareCore(t)
	req, _ := json.Marshal(map[string]any{"method": "profiles.set_quiet", "params": map[string]any{"mode": "summary",
		"windows": []map[string]any{{"days": []int{1, 2, 3, 4, 5, 6, 7}, "start": "22:00", "end": "07:00"}}}})
	c.summaryMu.Lock()
	saved := make(chan []byte, 1)
	go func() { saved <- c.Call(req) }()
	select {
	case <-saved:
		c.summaryMu.Unlock()
		t.Fatal("quiet hours were saved while a summary pass held them")
	case <-time.After(200 * time.Millisecond):
	}
	c.summaryMu.Unlock()
	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(<-saved, &resp); err != nil || !resp.OK {
		t.Fatalf("save after the pass: %v %s", err, resp.Error)
	}
	if q, err := c.quiet(c.ctx); err != nil || q.Mode != "summary" || len(q.Windows) != 1 {
		t.Fatalf("quiet hours = %+v, %v", q, err)
	}
}

// quietSummaryCore is a core whose quiet hours, 22:00 to 07:00 UTC, hold messages for a summary.
// The clock starts at 21:00; morning moves it to 08:00, after the quiet hours.
func quietSummaryCore(t *testing.T) (c *Core, summaries func() []map[string]any, morning func(), night time.Time) {
	t.Helper()
	evening := time.Date(2026, time.March, 3, 21, 0, 0, 0, time.UTC)
	var elapsed atomic.Int64
	c, events := newBareCoreWith(t, func() time.Time { return evening.Add(time.Duration(elapsed.Load())) }, time.UTC)
	call(t, c, "profiles.set_quiet", map[string]any{"mode": "summary",
		"windows": []map[string]any{{"days": []int{1, 2, 3, 4, 5, 6, 7}, "start": "22:00", "end": "07:00"}}})
	summaries = func() []map[string]any {
		var out []map[string]any
		for _, e := range events() {
			if e["type"] == "profiles.summary" {
				out = append(out, e)
			}
		}
		return out
	}
	return c, summaries, func() { elapsed.Store(int64(11 * time.Hour)) }, evening.Add(2 * time.Hour)
}

// A summary whose reads fail is announced by a later pass (chat-networks.md "Profiles and
// notifications": nothing held is left out).
func TestHeldSummarySurvivesAFailedPass(t *testing.T) {
	c, summaries, morning, night := quietSummaryCore(t)
	conv := groupConversation(t, c, "!g:most.local", "Fords")
	if _, err := c.Store.InsertItem(c.ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message",
		NativeID: "$night", TS: night.UnixMilli(), Summary: "Good night"}, true); err != nil {
		t.Fatal(err)
	}
	before, err := c.quiet(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A setting that cannot be read fails the pass.
	if err = c.Store.SetPref(c.ctx, noticeScope, noticeChat, "{"); err != nil {
		t.Fatal(err)
	}
	morning()
	c.fireProfileSummaries()
	if q, err := c.quiet(c.ctx); err != nil || q.SummaryTS != before.SummaryTS || len(summaries()) != 0 {
		t.Fatalf("a failed pass counted as announced: %+v, %v, %v", q, err, summaries())
	}
	if err = c.Store.SetPref(c.ctx, noticeScope, noticeChat, ""); err != nil {
		t.Fatal(err)
	}
	c.fireProfileSummaries()
	c.fireProfileSummaries()
	if got := summaries(); len(got) != 1 || got[0]["quiet"] != true || got[0]["total"] != float64(1) {
		t.Fatalf("summaries after the failed pass = %v", got)
	}
}

// A summary counts only messages that would have notified: not a blocked person's in a group, a
// pending request's, a muted account's, a muted sender's or an archived email thread's
// (chat-networks.md "Notifications").
func TestHeldSummaryCountsOnlyWhatNotifies(t *testing.T) {
	c, summaries, morning, night := quietSummaryCore(t)
	ctx := c.ctx
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	identity := func(network, native string) *int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(ctx, network, native, "")
		must(err)
		return &id
	}
	receive := func(account, native, kind, item string, sender *int64) int64 {
		t.Helper()
		network, _, _ := strings.Cut(account, ":")
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: network}))
		conv, _, err := c.Store.EnsureConversation(ctx, native, account, kind)
		must(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{AccountID: account, ConversationID: conv, Kind: item, SenderIdentityID: sender,
			NativeID: native + "/" + strings.Repeat("n", int(*sender)), TS: night.UnixMilli(), Summary: "Fixture"}, true)
		must(err)
		return conv
	}
	bob := presencePerson(t, c, "Bob Example", "whatsapp", "16135550102")
	must(c.Store.MarkPerson(ctx, bob, store.MarkBlocked))
	must(c.Store.SetUnsubscribed(ctx, "news@example.com", "gmail:1", "mailto", night.UnixMilli(), true))

	group := receive("whatsapp:1", "!group:most.local", "group", "message", identity("whatsapp", "16135550101"))
	receive("whatsapp:1", "!group:most.local", "group", "message", identity("whatsapp", "16135550102"))
	request := receive("whatsapp:1", "!request:most.local", "dm", "message", identity("whatsapp", "16135550103"))
	if _, err := c.Store.SetConversationRequest(ctx, request, true); err != nil {
		t.Fatal(err)
	}
	receive("signal:1", "!muted:most.local", "group", "message", identity("signal", "fixture-carol"))
	call(t, c, "account.set_prefs", map[string]any{"account_id": "signal:1", "muted": true})
	receive("gmail:1", "fixture-news", "email_thread", "email", identity("gmail", "news@example.com"))
	archived := receive("gmail:1", "fixture-archived", "email_thread", "email", identity("gmail", "carol@example.com"))
	if _, err := c.Store.DB.ExecContext(ctx, `UPDATE most_conversation SET archived = 1 WHERE id = ?`, archived); err != nil {
		t.Fatal(err)
	}

	morning()
	c.fireProfileSummaries()
	got := summaries()
	if len(got) != 1 || got[0]["total"] != float64(1) {
		t.Fatalf("summaries = %v", got)
	}
	lines, _ := got[0]["conversations"].([]any)
	if len(lines) != 1 || lines[0].(map[string]any)["conversation_id"] != float64(group) {
		t.Fatalf("summary lines = %v", lines)
	}
}

// A summary lists its chats latest first, since the notification shows only the first few lines
// (apps.md "Android notifications").
func TestHeldSummaryListsLatestChatsFirst(t *testing.T) {
	c, summaries, morning, night := quietSummaryCore(t)
	const chats = 12
	var want []any
	for i := range chats {
		native := "!g" + strings.Repeat("g", i) + ":most.local"
		conv := groupConversation(t, c, native, "Group "+strings.Repeat("g", i+1))
		if _, err := c.Store.InsertItem(c.ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message",
			NativeID: native + "/night", TS: night.Add(time.Duration(i) * time.Minute).UnixMilli(), Summary: "Good night"}, true); err != nil {
			t.Fatal(err)
		}
		want = append([]any{float64(conv)}, want...)
	}
	morning()
	c.fireProfileSummaries()
	got := summaries()
	if len(got) != 1 {
		t.Fatalf("summaries = %v", got)
	}
	var order []any
	for _, line := range got[0]["conversations"].([]any) {
		order = append(order, line.(map[string]any)["conversation_id"])
	}
	if !slices.Equal(order, want) {
		t.Fatalf("summary lists %v, want %v", order, want)
	}
}

// The zone the app reported still holds after a restart, before the app reports again: a summary
// pass that runs first must not read quiet hours in UTC (chat-networks.md "Profiles and
// notifications").
func TestReportedZoneHoldsAfterRestart(t *testing.T) {
	dir := t.TempDir()
	c, _ := newBareCoreAt(t, dir, nil, nil)
	if c.location() != time.Local {
		t.Fatalf("zone before any report = %v", c.location())
	}
	call(t, c, "device.timezone", map[string]any{"zone": "Asia/Kathmandu"})
	c.Shutdown()

	c, _ = newBareCoreAt(t, dir, nil, nil)
	if got := c.location().String(); got != "Asia/Kathmandu" {
		t.Fatalf("zone after a restart = %s", got)
	}
	call(t, c, "device.timezone", map[string]any{"zone": "America/Toronto"})
	c.Shutdown()

	c, _ = newBareCoreAt(t, dir, nil, nil)
	if got := c.location().String(); got != "America/Toronto" {
		t.Fatalf("zone after it changed = %s", got)
	}
}
