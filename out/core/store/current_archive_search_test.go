package store

import (
	"context"
	"strings"
	"testing"
)

func TestCurrentArchiveSearchIgnoresTheCaseOfNonASCIILetters(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	archive := strings.Repeat("a", 64)
	if _, err := s.DB.ExecContext(ctx, `
		INSERT INTO most_current_archive(id,profile_id,imported_ts) VALUES (?,?,1);
		INSERT INTO most_current_archive_contact(archive_id,source_id,name) VALUES (?,1,'Élodie Fixture');
		INSERT INTO most_current_archive_conversation(archive_id,source_id,network,account_id,provider_id,native_id,kind,title)
			VALUES (?,1,'fixture','fixture','fixture','thread','group','Čaj Club');
		INSERT INTO most_current_archive_graph(archive_id,origin,record_type,record_key,data)
			VALUES (?,'fixture','graph_entities','["1"]','{"id":"1","label":"Žilina","kind":"place"}');`,
		archive, GlobalProfile, archive, archive, archive); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "élodie", "ÉLODIE f"} {
		page, err := s.CurrentArchiveContacts(ctx, GlobalProfile, 0, 10, query, 0)
		if err != nil || len(page.Rows) != 1 {
			t.Errorf("contacts %q = %+v, %v", query, page.Rows, err)
		}
	}
	for _, query := range []string{"čaj", "ČAJ C", "club"} {
		page, err := s.CurrentArchiveConversations(ctx, GlobalProfile, 0, 0, 10, query)
		if err != nil || len(page.Rows) != 1 {
			t.Errorf("conversations %q = %+v, %v", query, page.Rows, err)
		}
	}
	for _, query := range []string{"žilina", "ŽIL"} {
		page, err := s.CurrentArchiveGraph(ctx, GlobalProfile, 0, 10, query)
		if err != nil || len(page.Rows) != 1 {
			t.Errorf("graph %q = %+v, %v", query, page.Rows, err)
		}
	}
	if page, err := s.CurrentArchiveContacts(ctx, GlobalProfile, 0, 10, "élena", 0); err != nil || len(page.Rows) != 0 {
		t.Errorf("unmatched contacts = %+v, %v", page.Rows, err)
	}
}
