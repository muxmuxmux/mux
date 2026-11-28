package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderSourceLinkedInArchive(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const work, personal = "linkedin:work", "linkedin:personal"
	for _, owner := range []string{work, personal} {
		if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "linkedin", Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetAccountMember(ctx, profile.ID, work, true); err != nil {
		t.Fatal(err)
	}
	connections := []DirectoryEntry{
		{Network: "linkedin", NativeID: "owner/13:linkedin:work/alice", Name: "Alice Example", Relation: "connection",
			Extra: map[string]string{"export_position": "Designer"}, Keys: [][2]string{{"email", "alice@example.com"}}},
		{Network: "linkedin", NativeID: "owner/13:linkedin:work/bob", Name: "Bob Fixture", Relation: "connection"},
	}
	history := map[string][]LinkedInArchiveEntry{
		LinkedInArchiveMessage: {{Timestamp: 1000, Conversation: "thread-a", Text: "Archive text is kept in its original row."}},
	}
	first := LinkedInArchiveReceipt{ContentHash: strings.Repeat("a", 64)}
	if _, changed, err := s.ReplaceLinkedInArchive(ctx, work, connections, history, nil, first); err != nil || !changed {
		t.Fatalf("first import: changed=%v err=%v", changed, err)
	}
	personalEntry := DirectoryEntry{Network: "linkedin", NativeID: "owner/17:linkedin:personal/alice", Name: "Alice Example", Relation: "connection"}
	if _, err = s.ReplaceFileImport(ctx, personal, []DirectoryEntry{personalEntry}); err != nil {
		t.Fatal(err)
	}
	coverage, err := s.ProviderSourceCoverage(ctx, profile.ID, "")
	if err != nil || len(coverage) != 2 || coverage[0].AccountID != work || coverage[0].Records != 2 || coverage[0].Identities != 2 {
		t.Fatalf("work coverage: %+v %v", coverage, err)
	}
	page, err := s.ProviderSourceRecords(ctx, profile.ID, work, LinkedInConnectionCollection, "", "", 1)
	if err != nil || len(page.Records) != 1 || page.Next == "" || page.Revision != 1 {
		t.Fatalf("first page: %+v %v", page, err)
	}
	if !hasProviderFact(page.Records[0], "contact.email", "email", "alice@example.com") ||
		!hasProviderFact(page.Records[0], "employment.title", "text", "Designer") {
		t.Fatalf("typed facts: %+v", page.Records[0])
	}
	next, err := s.ProviderSourceRecords(ctx, profile.ID, work, LinkedInConnectionCollection, "", page.Next, 1)
	if err != nil || len(next.Records) != 1 || next.Next != "" || next.Records[0].NativeKey != connections[1].NativeID {
		t.Fatalf("second page: %+v %v", next, err)
	}
	if scoped, err := s.ProviderSourceRecords(ctx, profile.ID, personal, LinkedInConnectionCollection, "", "", 1); err != nil || len(scoped.Records) != 0 {
		t.Fatalf("personal account appeared in Work: %+v %v", scoped, err)
	}
	if _, changed, err := s.ReplaceLinkedInArchive(ctx, work, connections, history, nil, first); err != nil || changed {
		t.Fatalf("same receipt replayed: changed=%v err=%v", changed, err)
	}
	invites := map[string][]LinkedInArchiveEntry{LinkedInArchiveInvitation: {{Timestamp: 2000, Direction: "INCOMING"}}}
	if _, _, err = s.ReplaceLinkedInArchive(ctx, work, nil, invites, nil, LinkedInArchiveReceipt{ContentHash: strings.Repeat("b", 64)}); err != nil {
		t.Fatal(err)
	}
	message, err := s.ProviderSourceRecords(ctx, profile.ID, work, LinkedInMessageCollection, "", "", 1)
	if err != nil || message.Revision != 1 || len(message.Records) != 1 || *message.Records[0].ArchiveOrdinal != 0 ||
		!hasProviderFact(message.Records[0], "message.conversation", "source_key", "thread-a") {
		t.Fatalf("uncovered message section changed: %+v %v", message, err)
	}
	invitation, err := s.ProviderSourceRecords(ctx, profile.ID, work, LinkedInInvitationCollection, "", "", 1)
	if err != nil || len(invitation.Records) != 1 || !hasProviderFact(invitation.Records[0], "request.actionability", "text", "historical") {
		t.Fatalf("historical invitation: %+v %v", invitation, err)
	}
	if _, err = s.ReplaceFileImport(ctx, work, connections[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ProviderSourceRecords(ctx, profile.ID, work, LinkedInConnectionCollection, "", page.Next, 1); err == nil {
		t.Fatal("a cursor survived snapshot replacement")
	}
	if _, err = s.ReplaceFileImport(ctx, work, nil); err != nil {
		t.Fatal(err)
	}
	remaining, err := s.ProviderSourceCoverage(ctx, EverythingProfile, "")
	if err != nil || len(remaining) != 1 || remaining[0].AccountID != personal {
		t.Fatalf("forget deleted the wrong coverage: %+v %v", remaining, err)
	}
}

func TestProviderSourceBatchKeepsPriorSnapshotOnPartialAndRollback(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const owner, collection = "telegram:fixture", "telegram.contacts"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "telegram", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	commit := func(coverage, cursor string, records []ProviderRecord) error {
		t.Helper()
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err = applyProviderBatch(ctx, tx, providerBatch{accountID: owner, collection: collection, coverage: coverage,
			schemaVersion: 1, cursor: cursor, records: records}); err != nil {
			return err
		}
		return tx.Commit()
	}
	first := ProviderRecord{NativeKey: "telegram-a", Kind: "identity"}
	first.addFact("contact.name", "Alice Fixture")
	second := ProviderRecord{NativeKey: "telegram-b", Kind: "identity"}
	second.addFact("contact.name", "Bob Fixture")
	if err := commit(providerSnapshot, "first", []ProviderRecord{first, second}); err != nil {
		t.Fatal(err)
	}
	first.Facts[0].Value = "Alice Updated"
	if err := commit(providerPartial, "page", []ProviderRecord{first}); err != nil {
		t.Fatal(err)
	}
	bad := ProviderRecord{NativeKey: "telegram-bad", Kind: "identity", Facts: []ProviderFact{{Predicate: "contact.email", ValueType: "text", Value: "invalid"}}}
	if err := commit(providerDelta, "bad", []ProviderRecord{bad}); err == nil {
		t.Fatal("invalid typed fact committed")
	}
	page, err := s.ProviderSourceRecords(ctx, GlobalProfile, owner, collection, "", "", 10)
	if err != nil || page.Revision != 2 || len(page.Records) != 2 ||
		!hasProviderFact(page.Records[0], "contact.name", "text", "Alice Updated") || page.Records[1].Revision != 1 {
		t.Fatalf("partial/failure changed another record: %+v %v", page, err)
	}
	var cursor string
	if err = s.DB.QueryRow(`SELECT cursor FROM most_provider_stream WHERE account_id=? AND collection=?`, owner, collection).Scan(&cursor); err != nil || cursor != "page" {
		t.Fatalf("failed batch advanced cursor: %q %v", cursor, err)
	}
}

func TestProviderSourceMigrationBackfillsKnownEvidence(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "before.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	if err = s.upgradeTo(ctx, 45); err != nil {
		t.Fatal(err)
	}
	const owner = "linkedin:migration"
	if err = s.UpsertAccount(ctx, &Account{ID: owner, Network: "linkedin", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	entry := DirectoryEntry{Network: "linkedin", NativeID: "owner/18:linkedin:migration/alice", Name: "Alice Fixture",
		Relation: "connection", Extra: map[string]string{"export_position": "Designer"}, Keys: [][2]string{{"email", "alice@example.com"}}}
	if _, err = s.ImportIdentities(ctx, FileImportAccountID(owner), OriginDirectory, 1, []DirectoryEntry{entry}); err != nil {
		t.Fatal(err)
	}
	const data = `{"timestamp":1000,"conversation":"archive-thread","text":"Retained fixture"}`
	if _, err = db.Exec(`INSERT INTO most_linkedin_archive(account_id,kind,ordinal,ts,data) VALUES (?,'message',0,1000,?)`, owner, data); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	coverage, err := s.ProviderSourceCoverage(ctx, EverythingProfile, owner)
	if err != nil || len(coverage) != 2 || coverage[0].Records != 1 || coverage[0].Coverage != "legacy" || coverage[0].SchemaVersion != 0 {
		t.Fatalf("legacy coverage: %+v %v", coverage, err)
	}
	page, err := s.ProviderSourceRecords(ctx, EverythingProfile, owner, LinkedInConnectionCollection, "", "", 10)
	if err != nil || len(page.Records) != 1 || !hasProviderFact(page.Records[0], "employment.title", "text", "Designer") {
		t.Fatalf("legacy facts: %+v %v", page, err)
	}
	var retained, integrity string
	if err = db.QueryRow(`SELECT data FROM most_linkedin_archive WHERE account_id=? AND ordinal=0`, owner).Scan(&retained); err != nil || retained != data {
		t.Fatalf("canonical archive changed: %q %v", retained, err)
	}
	if err = db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("database integrity: %q %v", integrity, err)
	}
}

func hasProviderFact(record ProviderRecord, predicate, valueType, value string) bool {
	for _, fact := range record.Facts {
		if fact.Predicate == predicate && fact.ValueType == valueType && fact.Value == value {
			return true
		}
	}
	return false
}
