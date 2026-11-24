package localmx

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"

	"most/core/store"
)

// TestNetworkIdentifierHandle checks that a ghost's identifier in the network's own scheme, such as
// Instagram's "instagram:<username>", becomes the identity's searchable handle and not a key
// (people.md), while tel: identifiers still become keys.
func TestNetworkIdentifierHandle(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st := store.New(db)
	if err = st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	blobs, err := NewBlobs(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	c := New("instagram", "instagram", st, blobs, &recordingSink{}, zerolog.Nop())
	ana := c.GhostIntent("17841400000000001")
	if err = ana.SetDisplayName(ctx, "Ana Kovac"); err != nil {
		t.Fatal(err)
	}
	meta := map[string]any{"com.beeper.bridge.identifiers": []string{"instagram:zvezdicka.ana", "facebook:nope"}}
	if err = ana.SetExtraProfileMeta(ctx, meta); err != nil {
		t.Fatal(err)
	}
	ident, err := st.IdentityByMXID(ctx, string(ana.GetMXID()))
	if err != nil || ident == nil {
		t.Fatalf("identity = %+v, %v", ident, err)
	}
	var handle string
	_ = db.QueryRow(`SELECT COALESCE(json_extract(extra, '$.handle'), '') FROM most_identity WHERE id = ?`, ident.ID).Scan(&handle)
	if handle != "zvezdicka.ana" {
		t.Errorf("handle = %q", handle)
	}
	if keys, _ := st.IdentityKeys(ctx, ident.ID); len(keys) != 0 {
		t.Errorf("an Instagram username became a key: %v", keys)
	}
	ids, err := st.SearchIdentityIDs(ctx, "zvezdicka", 10)
	if err != nil || len(ids) != 1 || ids[0] != ident.ID {
		t.Errorf("search by username = %v, %v", ids, err)
	}

	// The same handle again changes nothing; a phone identifier still becomes a key.
	if err = ana.SetExtraProfileMeta(ctx, map[string]any{"com.beeper.bridge.identifiers": []string{"instagram:zvezdicka.ana", "tel:+421900000001"}}); err != nil {
		t.Fatal(err)
	}
	if keys, _ := st.IdentityKeys(ctx, ident.ID); len(keys) != 1 || keys[0] != [2]string{"phone", "+421900000001"} {
		t.Errorf("keys = %v", keys)
	}
}
