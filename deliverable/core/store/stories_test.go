package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradePreservesOnlyExactWhatsAppStatusFeed(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE most_version (version INTEGER NOT NULL); INSERT INTO most_version VALUES (34)`); err != nil {
		t.Fatal(err)
	}
	fill := strings.NewReplacer("{{FTS}}", ftsFour, "{{IDFTS}}", idFTSFour)
	for i, q := range upgrades[:34] {
		if _, err = db.Exec(fill.Replace(q)); err != nil {
			t.Fatalf("seed v%d: %v", i+1, err)
		}
	}
	s := New(db)
	encode := base64.RawURLEncoding.EncodeToString
	canonical := "!whatsapp." + encode([]byte("status@broadcast")) + "." + encode([]byte("alice")) + ":most.local"
	similar := "!whatsapp." + encode([]byte("former-status@broadcast")) + "." + encode([]byte("alice")) + ":most.local"
	const account = "whatsapp:alice"
	if err = s.UpsertAccount(ctx, &Account{ID: account, Network: "whatsapp", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{canonical, similar} {
		convID, _, err := s.EnsureConversation(ctx, room, account, "group")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.InsertItem(ctx, &Item{AccountID: account, ConversationID: convID, Kind: "message",
			NativeID: "$" + room, Summary: "Fictional sunset", TS: 300}, true); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := s.ItemByNativeID(ctx, "$"+canonical)
	ordinary, normalErr := s.ItemByNativeID(ctx, "$"+similar)
	if err != nil || normalErr != nil || status.Kind != KindStory || ordinary.Kind != "message" {
		t.Fatalf("wrong item reclassification: %v %v", err, normalErr)
	}
	if conv, err := s.GetConversation(ctx, status.ConversationID); err != nil || conv.Kind != KindStoryFeed ||
		conv.ThreadKind != KindStoryFeed || conv.UnreadCount != 0 || conv.LastActivityTS != 0 {
		t.Fatalf("wrong status conversation state: %v", err)
	}
	hits, err := s.SearchItems(ctx, ItemSearch{Query: "sunset", Best: 10, Newest: 10})
	if err != nil || len(hits) != 1 || hits[0].ItemID != ordinary.ID {
		t.Fatalf("a chat was hidden or the status was still searchable: %v", err)
	}
}

func TestProfileAboutMatchesKnownIdentityAndReceivingAccount(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	if err = s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"whatsapp:alice", "whatsapp:bob"} {
		if err = s.UpsertAccount(ctx, &Account{ID: account, Network: "whatsapp", Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
	}
	identity, _, err := s.EnsureIdentity(ctx, "whatsapp", "carol", "")
	if err != nil {
		t.Fatal(err)
	}
	person, err := s.DB.ExecContext(ctx, `INSERT INTO most_person (display_name, tier) VALUES ('Carol', 'engaged')`)
	if err != nil {
		t.Fatal(err)
	}
	personID, err := person.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, personID, identity); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "dm-fixture", "whatsapp:alice", "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddConversationIdentity(ctx, conv, identity); err != nil {
		t.Fatal(err)
	}
	record := func(account, remote, body string, ts int64, want bool) {
		t.Helper()
		if changed, err := s.RecordProfileAbout(ctx, account, "whatsapp", []string{remote}, body, ts, 0); err != nil || changed != want {
			t.Fatalf("profile update changed=%v, error=%v", changed, err)
		}
	}
	read := func(at int64, want string, remaining int64) {
		t.Helper()
		if actual, err := s.ProfileAbout(ctx, 0, conv, at); err != nil || actual.Text != want || actual.RemainingMS != remaining {
			t.Fatalf("profile status did not match its receiving account: %v", err)
		}
	}
	record("whatsapp:alice", "not-known", "Unverified", 200, false)
	record("whatsapp:bob", "carol", "Shared with the other account", 300, true)
	read(331, "", 0)
	record("whatsapp:alice", "carol", "Out riding", 310, true)
	read(311, "Out riding", whatsappAboutFreshness.Milliseconds()-1)
	if about, err := s.ProfileAboutInAccounts(ctx, 0, conv, 311, map[string]bool{"whatsapp:bob": true}); err != nil || about.Text != "" {
		t.Fatalf("profile outside the direct channel got About: %v", err)
	}
	if about, err := s.ProfileAboutInAccounts(ctx, 0, conv, 311, map[string]bool{"whatsapp:alice": true}); err != nil || about.Text != "Out riding" {
		t.Fatalf("active receiving account lost About: %v", err)
	}
	expiry := int64(310) + whatsappAboutFreshness.Milliseconds()
	read(expiry-1, "Out riding", 1)
	read(expiry, "", 0)
	record("whatsapp:alice", "carol", "", 330, true)
	record("whatsapp:alice", "carol", "Old", 320, false)
	read(331, "", 0)
	if about, err := s.ProfileAbout(ctx, personID, 0, 331); err != nil || about.Text != "" {
		t.Fatalf("canonical person recovered older About after a clear: %v", err)
	}
	if about, err := s.ProfileAboutInAccounts(ctx, personID, 0, 331, map[string]bool{"whatsapp:bob": true}); err != nil || about.Text != "Shared with the other account" {
		t.Fatalf("canonical profile did not use its exact receiving account: %v", err)
	}
}
