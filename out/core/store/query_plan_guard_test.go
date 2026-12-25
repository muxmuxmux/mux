package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"
)

// planRecorder opens SQLite connections that note every statement they are given.
type planRecorder struct {
	dsn string
	mu  sync.Mutex
	sql []string
}

func (r *planRecorder) Connect(context.Context) (driver.Conn, error) {
	c, err := (&sqlite3.SQLiteDriver{}).Open(r.dsn)
	if err != nil {
		return nil, err
	}
	return &planRecorderConn{Conn: c, to: r}, nil
}

func (r *planRecorder) Driver() driver.Driver { return &sqlite3.SQLiteDriver{} }

func (r *planRecorder) note(query string) {
	r.mu.Lock()
	r.sql = append(r.sql, query)
	r.mu.Unlock()
}

func (r *planRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.sql
	r.sql = nil
	return out
}

type planRecorderConn struct {
	driver.Conn
	to *planRecorder
}

func (c *planRecorderConn) Prepare(query string) (driver.Stmt, error) {
	c.to.note(query)
	return c.Conn.Prepare(query)
}

func (c *planRecorderConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	c.to.note(query)
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

func (c *planRecorderConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.to.note(query)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *planRecorderConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.to.note(query)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *planRecorderConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

// planOf returns the steps of SQLite's plan for a query, with its parameters unbound.
func planOf(t *testing.T, conn *sql.Conn, query string) []string {
	t.Helper()
	ctx := context.Background()
	inputs := 0
	if err := conn.Raw(func(c any) error {
		stmt, err := c.(driver.Conn).Prepare("EXPLAIN QUERY PLAN " + query)
		if err != nil {
			return err
		}
		inputs = stmt.NumInput()
		return stmt.Close()
	}); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	rows, err := conn.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, make([]any, inputs)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	defer rows.Close()
	var steps []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return steps
}

var itemAlias = regexp.MustCompile(`most_item\s+(?:AS\s+)?([a-z_]+)`)

// Opening a chat, its reactions, an email thread's participants, the sticker picker and the hub,
// and storing an incoming reaction, reach the item table through an index of the rows they want.
// None reads every item, or every item of an account or of a sender, to find the few of one
// message or one conversation: the store keeps no table statistics, so SQLite picks between
// equally ranked indexes by their order alone.
func TestItemLookupsFindItemsByIndex(t *testing.T) {
	ctx := context.Background()
	rec := &planRecorder{dsn: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(rec)
	t.Cleanup(func() { db.Close() })
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*Account{{ID: "wa:1", Kind: "chat", Network: "whatsapp"}, {ID: "gmail:1", Kind: "email", Network: "gmail"}} {
		if err := s.UpsertAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	alice, _, err := s.EnsureIdentity(ctx, "gmail", "alice@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := s.EnsureIdentity(ctx, "whatsapp", "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	chat, _, err := s.EnsureConversation(ctx, "!chat:most.local", "wa:1", "group")
	if err != nil {
		t.Fatal(err)
	}
	mail, _, err := s.EnsureConversation(ctx, "<thread@example.com>", "gmail:1", "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	quoted := &Item{AccountID: "wa:1", ConversationID: chat, Kind: "message", NativeID: "$quoted", TS: 1000, Summary: "lunch?"}
	for _, it := range []*Item{quoted,
		{AccountID: "wa:1", ConversationID: chat, Kind: "message", NativeID: "$reaction", TS: 1100, Summary: "👍", RelatesTo: "$quoted",
			RelationType: "reaction", FromMe: true},
		{AccountID: "wa:1", ConversationID: chat, Kind: "message", NativeID: "$reply", TS: 1200, Summary: "sure", FromMe: true,
			Payload: []byte(`{"msgtype":"m.text","body":"sure","m.relates_to":{"m.in_reply_to":{"event_id":"$quoted"}}}`)},
		{AccountID: "wa:1", ConversationID: chat, Kind: "message", NativeID: "$sticker", TS: 1300, EventType: "m.sticker", BlobRef: "aa"},
		{AccountID: "gmail:1", ConversationID: mail, Kind: "email", NativeID: "<1@example.com>", TS: 1400, Summary: "Hello",
			SenderIdentityID: &alice},
	} {
		if _, err := s.InsertItem(ctx, it, true); err != nil {
			t.Fatal(err)
		}
	}
	conv, err := s.GetConversation(ctx, chat)
	if err != nil || conv == nil {
		t.Fatal(conv, err)
	}
	rec.take()

	if items, err := s.ListItems(ctx, chat, 0, 20); err != nil || len(items) != 3 || items[1].Reply == nil || !items[1].Reply.Found {
		t.Fatalf("chat page: %d items, %v", len(items), err)
	}
	if roster, err := s.MessageReactions(ctx, conv, []int64{quoted.ID}); err != nil || len(roster) != 1 {
		t.Fatalf("reactions = %+v, %v", roster, err)
	}
	if members, err := s.ThreadParticipants(ctx, mail, GlobalProfile); err != nil || len(members) != 1 {
		t.Fatalf("participants = %+v, %v", members, err)
	}
	if stickers, err := s.RecentStickerItems(ctx, 10, 0); err != nil || len(stickers) != 1 {
		t.Fatalf("stickers = %+v, %v", stickers, err)
	}
	if hub, err := s.ListThreads(ctx, HubFilter{}); err != nil || len(hub) != 2 {
		t.Fatalf("hub = %+v, %v", hub, err)
	}
	if inserted, line, err := s.InsertLiveReaction(ctx, &Item{AccountID: "wa:1", ConversationID: chat, Kind: "message", NativeID: "$theirs",
		TS: 1500, Summary: "👍", RelatesTo: "$reply", RelationType: "reaction", SenderIdentityID: &bob, Payload: []byte(`{}`)}); err != nil ||
		!inserted || line == "" {
		t.Fatalf("incoming reaction: %v, %q, %v", inserted, line, err)
	}

	raw, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	checked := 0
	for _, query := range rec.take() {
		aliases := map[string]bool{"most_item": true}
		for _, m := range itemAlias.FindAllStringSubmatch(query, -1) {
			aliases[m[1]] = true
		}
		if !strings.Contains(query, "most_item") {
			continue
		}
		for _, detail := range planOf(t, raw, query) {
			table, scans := strings.CutPrefix(detail, "SCAN ")
			if scans && aliases[table] || strings.Contains(detail, "most_item_account_idx") || strings.Contains(detail, "most_item_sender_idx") {
				t.Errorf("%q in the plan of\n%s", detail, strings.Join(strings.Fields(query), " "))
			}
		}
		checked++
	}
	if checked < 5 {
		t.Fatalf("only %d statements over the item table were checked", checked)
	}
}

// The rarer reads and writes of the item table keep to the rows they are about: moving an email
// between threads, deleting a message, the oldest email of a person, a page of a chat for an agent
// and a person's voice clips. So do the pages of a chat, a person and a group, with or without an
// account chosen, and a person's activity in one profile. Each entry names the index the item rows must come from.
func TestRareItemLookupsFindItemsByIndex(t *testing.T) {
	ctx := context.Background()
	rec := &planRecorder{dsn: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(rec)
	t.Cleanup(func() { db.Close() })
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	timelineNever := []string{"SCAN it", "most_item_account_idx"}
	for _, c := range []struct {
		name string
		run  func() error
		// find picks the statement among those the call ran, index is what must find the items,
		// and never lists steps the plan must not hold.
		find, index string
		never       []string
	}{
		{"move an email", func() error { return s.MoveItem(ctx, 1, 2) }, "UPDATE most_item", "most_item_relates_idx", []string{"SCAN most_item"}},
		{"delete a message", func() error { return s.DeleteItemForMe(ctx, "$a") }, "DELETE FROM most_item", "most_item_relates_idx",
			[]string{"SCAN most_item"}},
		{"oldest email of a person", func() error {
			_, err := s.OldestPersonMailHistory(ctx, 7, GlobalProfile, "gmail:1")
			return err
		}, "kind='email'", "most_item_conversation_ts_idx", []string{"SCAN most_item", "most_item_account_idx"}},
		{"a later page of a chat", func() error {
			_, err := s.ItemsKeyset(ctx, ItemPage{ConversationID: 1, BeforeTS: 1000, BeforeID: 9})
			return err
		}, "ORDER BY it.ts DESC", "most_item_conversation_ts_idx (conversation_id=? AND ts<?)", []string{"SCAN it"}},
		{"callers left out of discovery", func() error {
			_, err := s.DiscoveryCandidates(ctx, time.UnixMilli(5000))
			return err
		}, "most_discovery_always_show", "SEARCH ii USING INDEX most_item_identity_identity_idx (identity_id=?)",
			[]string{"ii USING AUTOMATIC", "SCAN ii", "SCAN origin", "SCAN it"}},
		{"voice clips of a person", func() error {
			_, err := s.PersonVoiceClips(ctx, 7, false, 0)
			return err
		}, "fi.mau.gif", "most_item_sender_idx", []string{"SCAN it", "most_item_ts_idx"}},
		{"a chat's timeline", func() error {
			_, err := s.ChannelTimeline(ctx, 1, TimelineQuery{ArchiveProfile: GlobalProfile})
			return err
		}, "AS activity_ts", "most_item_conversation_ts_idx (conversation_id=?)", timelineNever},
		{"a person's timeline", func() error {
			_, err := s.PersonTimeline(ctx, 7, TimelineQuery{})
			return err
		}, "AS activity_ts", "most_item_conversation_ts_idx (conversation_id=?)", timelineNever},
		{"a person's timeline on one account", func() error {
			_, err := s.PersonTimeline(ctx, 7, TimelineQuery{AccountIDs: []string{"wa:1"}})
			return err
		}, "AS activity_ts", "most_item_conversation_ts_idx (conversation_id=?)", timelineNever},
		{"a group's timeline", func() error {
			_, err := s.GroupTimeline(ctx, 1, TimelineQuery{BeforeTS: 1000, BeforeID: 9})
			return err
		}, "AS activity_ts", "most_item_conversation_ts_idx (conversation_id=?)", timelineNever},
		{"a person's activity in a profile", func() error {
			_, err := s.ScopedPersonActivity(ctx, 7, GlobalProfile, TimelineQuery{AccountIDs: []string{"wa:1"}})
			return err
		}, "AS activity_ts", "most_item_sender_idx", timelineNever},
		{"the networks of a person's activity in a profile", func() error {
			_, err := s.ScopedPersonActivityNetworks(ctx, 7, GlobalProfile)
			return err
		}, "SELECT DISTINCT a.network", "most_item_sender_idx", timelineNever},
	} {
		rec.take()
		if err := c.run(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		checked := 0
		for _, query := range rec.take() {
			if !strings.Contains(query, c.find) {
				continue
			}
			checked++
			plan := strings.Join(planOf(t, raw, query), "\n")
			if !strings.Contains(plan, c.index) {
				t.Errorf("%s: no %q in\n%s", c.name, c.index, plan)
			}
			for _, never := range c.never {
				if strings.Contains(plan, never) {
					t.Errorf("%s: %q in\n%s", c.name, never, plan)
				}
			}
		}
		if checked != 1 {
			t.Errorf("%s: %d statements matched, want 1", c.name, checked)
		}
	}
}
