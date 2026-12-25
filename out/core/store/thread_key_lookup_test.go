package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// A pin on a chat that later joined a merged group pins the group's thread, and unpinning or
// reordering the group's thread reaches that pin.
func TestPinOfAMergedGroupMemberNamesTheGroup(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, native := range []string{"!anchor:most.local", "!member:most.local", "!other:most.local"} {
		id, _, err := s.EnsureConversation(ctx, native, "whatsapp:1", "group")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.InsertItem(ctx, &Item{AccountID: "whatsapp:1", ConversationID: id, Kind: "message",
			NativeID: native + "/1", TS: 1000 + id, Summary: "hello"}, true); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	group, other := ConversationThreadID(ids[0]), ConversationThreadID(ids[2])
	for _, tid := range []string{ConversationThreadID(ids[1]), other} {
		if err := s.PinThread(ctx, tid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.Exec(`UPDATE most_conversation SET thread_group_id = ? WHERE id IN (?, ?)`, ids[0], ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListThreads(ctx, HubFilter{})
	if err != nil || len(rows) != 2 || rows[0].ID != group || !rows[0].Pinned || !rows[1].Pinned {
		t.Fatalf("hub after the merge = %+v, %v", rows, err)
	}
	if err = s.ReorderPins(ctx, []string{other, group}); err != nil {
		t.Fatal(err)
	}
	if pins, err := s.PinnedThreads(ctx); err != nil || len(pins) != 2 || pins[other] != 0 || pins[group] != 1 {
		t.Fatalf("pins after the reorder = %v, %v", pins, err)
	}
	if err = s.UnpinThread(ctx, group); err != nil {
		t.Fatal(err)
	}
	if pins, err := s.PinnedThreads(ctx); err != nil || len(pins) != 1 || pins[other] != 0 {
		t.Fatalf("pins after the unpin = %v, %v", pins, err)
	}
}

// Reading the pins and the profile members takes the same few statements however many there are:
// the hub, a person page and every profile check read them.
func TestPinsAndMembersResolveTogether(t *testing.T) {
	ctx := context.Background()
	rec := &planRecorder{dsn: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(rec)
	t.Cleanup(func() { db.Close() })
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAccount(ctx, &Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	profile, err := s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	add := func(i int) {
		t.Helper()
		person := int64(100 + i)
		native := fmt.Sprintf("16135550%d", person)
		identity, _, err := s.EnsureIdentity(ctx, "whatsapp", native, "")
		if err != nil {
			t.Fatal(err)
		}
		group, _, err := s.EnsureConversation(ctx, fmt.Sprintf("!group%d:most.local", i), "whatsapp:1", "group")
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO most_person (id, display_name) VALUES (%d, 'Alice')`, person),
			fmt.Sprintf(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (%d, %d, 'auto')`, person, identity),
		} {
			if _, err := s.DB.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SetPersonMember(ctx, profile.ID, person, true); err != nil {
			t.Fatal(err)
		}
		for _, tid := range []string{PersonThreadID(person), ConversationThreadID(group)} {
			if err := s.PinThread(ctx, tid); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func(want int) int {
		t.Helper()
		rec.take()
		pins, err := s.PinnedThreads(ctx)
		if err != nil || len(pins) != 2*want {
			t.Fatalf("pins = %v, %v", pins, err)
		}
		got, err := s.GetProfile(ctx, profile.ID)
		if err != nil || len(got.Members) != want {
			t.Fatalf("members = %+v, %v", got, err)
		}
		for i, m := range got.Members {
			if m.PersonID != int64(100+i) {
				t.Fatalf("member %d names person %d", i, m.PersonID)
			}
		}
		return len(rec.take())
	}
	add(0)
	one := read(1)
	for i := 1; i < 6; i++ {
		add(i)
	}
	if six := read(6); six != one {
		t.Fatalf("%d statements for 6 pinned people and groups, %d for 1", six, one)
	}
}
