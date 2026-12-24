package store

import (
	"context"
	"strings"
	"testing"
)

// A lookup of items by native ID that stops partway reports its error, so the caller does not take
// the items it missed for ones the store does not hold.
func TestItemsByNativeIDsReportsInterruptedRead(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "wa:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	dm, _, err := s.EnsureConversation(ctx, "!dm:most.local", "wa:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	for i, native := range []string{"$a", "$b"} {
		if _, err = s.InsertItem(ctx, &Item{AccountID: "wa:1", ConversationID: dm, Kind: "message", NativeID: native, TS: int64(1000 + i),
			Summary: "hello"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if items, err := s.ItemsByNativeIDs(ctx, []string{"$a", "$b"}); err != nil || len(items) != 2 {
		t.Fatalf("intact lookup: %d items, %v", len(items), err)
	}
	// The second item's read fails as it is stepped, after the first was returned: its ts cannot
	// be computed. Every other column reads as stored.
	if _, err = s.DB.Exec(`CREATE TABLE item_rows AS SELECT * FROM most_item ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	names, err := s.DB.Query(`SELECT name FROM pragma_table_info('item_rows')`)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for names.Next() {
		var name string
		if err = names.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name == "ts" {
			name = `CASE WHEN native_id = '$b' THEN abs(-9223372036854775807 - 1) ELSE ts END AS ts`
		}
		cols = append(cols, name)
	}
	if err = names.Close(); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE most_item`, `CREATE VIEW most_item AS SELECT ` + strings.Join(cols, ", ") + ` FROM item_rows`} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if items, err := s.ItemsByNativeIDs(ctx, []string{"$a", "$b"}); err == nil {
		t.Fatalf("a read that stopped early answered %d items with no error", len(items))
	}
}

// A lookup of identities by native ID that stops partway reports its error, so the caller does not
// take the identities it missed for unknown ones.
func TestIdentityIDsByNativeReportsInterruptedRead(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	for _, native := range []string{"alice", "bob"} {
		if _, _, err := s.EnsureIdentity(ctx, "telegram", native, ""); err != nil {
			t.Fatal(err)
		}
	}
	if ids, err := s.IdentityIDsByNative(ctx, "telegram", []string{"alice", "bob"}); err != nil || len(ids) != 2 {
		t.Fatalf("intact lookup = %v, %v", ids, err)
	}
	// The second row's read fails as it is stepped, after the first was returned.
	for _, q := range []string{
		`CREATE TABLE identity_rows AS SELECT id, network, native_id FROM most_identity ORDER BY native_id = 'bob'`,
		`DROP TABLE most_identity`,
		`CREATE VIEW most_identity AS SELECT CASE WHEN native_id = 'bob' THEN abs(-9223372036854775807 - 1) ELSE id END AS id,
			network, native_id FROM identity_rows`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if ids, err := s.IdentityIDsByNative(ctx, "telegram", []string{"alice", "bob"}); err == nil {
		t.Fatalf("a read that stopped early answered %v with no error", ids)
	}
}

// A read of the Marketplace chats that stops partway reports its error, so a hub list is not built
// with some of them missing their type.
func TestTrackingTypesReportInterruptedMarketplaceRead(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "messenger:1", Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	for _, native := range []string{"!listing-a:most.local", "!listing-b:most.local"} {
		id, _, err := s.EnsureConversation(ctx, native, "messenger:1", "dm")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.DB.Exec(`UPDATE most_conversation SET thread_kind = 'marketplace' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	if types, err := s.TrackingTypesByConversation(ctx); err != nil || len(types) != 2 {
		t.Fatalf("intact read = %v, %v", types, err)
	}
	// The second chat's read fails as it is stepped, after the first was returned.
	for _, q := range []string{
		`CREATE TABLE conversation_rows AS SELECT id, native_id, thread_kind FROM most_conversation ORDER BY id`,
		`DROP TABLE most_conversation`,
		`CREATE VIEW most_conversation AS SELECT CASE WHEN native_id = '!listing-b:most.local' THEN abs(-9223372036854775807 - 1)
			ELSE id END AS id, thread_kind FROM conversation_rows`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if types, err := s.TrackingTypesByConversation(ctx); err == nil {
		t.Fatalf("a read that stopped early answered %v with no error", types)
	}
}
