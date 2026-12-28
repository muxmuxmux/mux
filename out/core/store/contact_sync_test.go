package store

import (
	"strings"
	"testing"

	"most/core/contactsync"
)

func TestContactSyncDefaultReenablesExistingStream(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if err := s.EnableContactSync(ctx, device, peer); err != nil {
		t.Fatal(err)
	}
	first, err := s.ExportContactSync(ctx, device, peer, []contactsync.Decision{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_meta SET value=json_set(value,'$.enabled',json('false')) WHERE key=?`,
		contactSyncStateKey+peer); err != nil {
		t.Fatal(err)
	}
	if enabled, err := s.ContactSyncEnabled(ctx, device, peer); err != nil || enabled {
		t.Fatalf("legacy disabled fixture is enabled: %t, %v", enabled, err)
	}
	if err := s.EnableContactSync(ctx, device, peer); err != nil {
		t.Fatal(err)
	}
	reenabled, err := s.ExportContactSync(ctx, device, peer, []contactsync.Decision{})
	if err != nil || reenabled.Generation != first.Generation || reenabled.Revision != first.Revision {
		t.Fatalf("reactivating an unchanged stream advanced its cursor: %+v, %v", reenabled, err)
	}
}
