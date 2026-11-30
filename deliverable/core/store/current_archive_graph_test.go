package store

import (
	"errors"
	"strings"
	"testing"
)

func TestCurrentArchiveGraphMigrationPreservesV49AndRollsBackInvalidRows(t *testing.T) {
	ctx := t.Context()
	db, err := SchemaTemplate(ctx, 49)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	library := New(db)
	archiveID := strings.Repeat("f", 64)
	if _, err = db.ExecContext(ctx, `INSERT INTO most_current_archive(id,profile_id,imported_ts) VALUES (?,?,1);
		INSERT INTO most_current_archive_contact(archive_id,source_id,name) VALUES (?,1,'Existing fixture')`,
		archiveID, GlobalProfile, archiveID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = library.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var version int
	var contact, integrity string
	if err = db.QueryRowContext(ctx, `SELECT version,(SELECT name FROM most_current_archive_contact) FROM most_version`).
		Scan(&version, &contact); err != nil || version != 50 || contact != "Existing fixture" {
		t.Fatalf("migration produced %d, %q, %v", version, contact, err)
	}
	if err = db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity = %q, %v", integrity, err)
	}
	archive := CurrentArchiveImport{
		ID: archiveID,
		Graph: func(yield func(CurrentArchiveGraphRecord, error) bool) {
			if yield(CurrentArchiveGraphRecord{Table: "graph_entities", Key: "[1]", Data: `{"id":1,"label":"Fixture"}`}, nil) {
				yield(CurrentArchiveGraphRecord{Table: "most_account", Key: "[2]", Data: "{}"}, nil)
			}
		},
	}
	if _, err = library.ApplyCurrentArchive(ctx, GlobalProfile, archive); !errors.Is(err, ErrCurrentArchive) {
		t.Fatalf("invalid portable table returned %v", err)
	}
	result, err := library.CurrentArchiveGraph(ctx, GlobalProfile, 0, 10, "")
	if err != nil || len(result.Rows) != 0 {
		t.Fatalf("partially committed rejected Graph = %+v, %v", result, err)
	}
}
