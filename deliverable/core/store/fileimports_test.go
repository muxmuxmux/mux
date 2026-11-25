package store

import (
	"context"
	"testing"
)

func TestFileImportReplacementAndOwnerRemoval(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const first, second = "linkedin:example-1", "linkedin:example-2"
	for _, owner := range []string{first, second} {
		if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "linkedin", Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
	}
	row := func(native, email string) DirectoryEntry {
		return DirectoryEntry{Network: LinkedInExportNetwork, NativeID: native, Relation: "connection", Name: "Alice Example",
			Keys: [][2]string{{"email", email}}, Extra: map[string]string{"export_company": "Acme Example"}}
	}
	if _, err := s.ReplaceFileImport(ctx, first, []DirectoryEntry{row("first-a", "alice@example.com"), row("first-b", "bob@example.com")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceFileImport(ctx, second, []DirectoryEntry{row("second-a", "alice@example.com")}); err != nil {
		t.Fatal(err)
	}
	var originalID int64
	if err := s.DB.QueryRow(`SELECT id FROM most_identity WHERE native_id = 'first-a'`).Scan(&originalID); err != nil {
		t.Fatal(err)
	}
	reimport := row("first-a", "alice-new@example.com")
	reimport.Extra = nil
	if result, err := s.ReplaceFileImport(ctx, first, []DirectoryEntry{reimport}); err != nil || result.People != 1 || result.At == 0 {
		t.Fatalf("replacement: %+v, %v", result, err)
	}
	var id int64
	var oldFields int
	if err := s.DB.QueryRow(`SELECT id,
		EXISTS (SELECT 1 FROM most_identity_key WHERE identity_id = i.id AND value = 'alice@example.com')
			OR json_extract(i.extra, '$.export_company') IS NOT NULL
		FROM most_identity i WHERE native_id = 'first-a'`).Scan(&id, &oldFields); err != nil || id != originalID || oldFields != 0 {
		t.Fatalf("replacement: id=%d old fields=%d %v", id, oldFields, err)
	}
	var rows int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM most_identity WHERE network = ?`, LinkedInExportNetwork).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("preserved export rows: %d %v", rows, err)
	}
	if err := s.DeleteAccountData(ctx, first); err != nil {
		t.Fatal(err)
	}
	if status, err := s.FileImportStatus(ctx, FileImportAccountID(first)); err != nil || status.At != 0 {
		t.Fatalf("removed account import status: %+v %v", status, err)
	}
	if status, err := s.FileImportStatus(ctx, FileImportAccountID(second)); err != nil || status.People != 1 {
		t.Fatalf("other account import status: %+v %v", status, err)
	}
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM most_identity WHERE network = ?`, LinkedInExportNetwork).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("remaining export rows: %d %v", rows, err)
	}
}
