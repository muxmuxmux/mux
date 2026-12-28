package portablebackup

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestPortableContactPins(t *testing.T) {
	ctx := t.Context()
	open := func(root string) *store.Store {
		t.Helper()
		db, err := sql.Open("sqlite3", filepath.Join(root, "most.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		s := store.New(db)
		if err = s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		return s
	}
	sourceRoot := t.TempDir()
	source := open(sourceRoot)
	_, err := source.DB.Exec(`
		INSERT INTO most_person(id,display_name) VALUES (1,'Alice Example'),(2,'Bob Example'),(3,'Carol Example');
		INSERT INTO most_identity(id,network,native_id,display_name) VALUES
			(1,'telegram','1001','Alice Example'),(2,'signal','fixture-bob','Bob Example'),
			(3,'telegram','1003','Carol Example');
		INSERT INTO most_person_identity(person_id,identity_id,source) VALUES (1,1,'manual'),(2,2,'manual'),(3,3,'manual');
		INSERT INTO most_pin VALUES
			('person:telegram/1001',1,10,100),('person:signal/fixture-bob',1,2,100),
			('person:telegram/1003',1,20,100),('conv:archived-room',1,1,100)`)
	if err != nil {
		t.Fatal(err)
	}
	key, err := recoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	_, signer, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	export := func(root string) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := WriteTransfer(ctx, &b, root, t.TempDir(), key, signer); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	original := export(sourceRoot)
	targetRoot := t.TempDir()
	target := open(targetRoot)
	_, err = target.DB.Exec(`
		INSERT INTO most_person(id,display_name) VALUES (55,'Alice on destination'),(56,'Carol on destination'),(57,'Local');
		INSERT INTO most_identity(id,network,native_id,display_name) VALUES
			(88,'telegram','1001','Alice on destination'),(89,'telegram','1003','Carol'),
			(90,'email','carol@example.com','Carol'),(91,'telegram','9057','Local');
		INSERT INTO most_person_identity(person_id,identity_id,source) VALUES (55,88,'manual'),(56,89,'manual'),(56,90,'manual'),(57,91,'manual');
		INSERT INTO most_pin VALUES ('person:email/carol@example.com',0,1,1),('person:telegram/9057',1,0,1)`)
	if err != nil {
		t.Fatal(err)
	}
	work, err := target.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(dest *store.Store, profile string, data []byte, categories []string, wantPreview, wantAdded int64) {
		t.Helper()
		stage := t.TempDir()
		review, err := StageUnified(ctx, bytes.NewReader(data), stage, key, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = WithTransferArchive(ctx, stage, review.StageToken, inputReceipt(data, true), UnifiedSelection{Categories: categories}, func(preview CurrentArchivePreview, input store.CurrentArchiveImport) error {
			if preview.ContactPins != wantPreview {
				t.Fatalf("preview pins=%d want %d", preview.ContactPins, wantPreview)
			}
			receipt, err := dest.ApplyCurrentArchive(ctx, profile, input)
			if err == nil && receipt.ContactPinsAdded != wantAdded {
				t.Fatalf("applied pins=%d want %d", receipt.ContactPinsAdded, wantAdded)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	pins := func(s *store.Store, profile string) map[string]int {
		t.Helper()
		got, err := s.PinnedThreadsForProfile(ctx, profile)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	apply(target, work.ID, original, []string{"history"}, 0, 0)
	apply(target, work.ID, original, []string{"contacts"}, 3, 3)
	var bob int64
	err = target.DB.QueryRow(`SELECT m.person_id FROM most_archive_person m
		JOIN most_current_archive_identity i ON i.contact_id=m.archive_contact_id
		WHERE m.profile_id=? AND i.network='signal' AND i.native_id='fixture-bob'`, work.ID).Scan(&bob)
	if err != nil {
		t.Fatal(err)
	}
	got := pins(target, work.ID)
	if len(got) != 3 || got["p:57"] != 0 || got[store.PersonThreadID(bob)] != 1 || got["p:55"] != 2 {
		t.Fatalf("destination mapping or order: %v", got)
	}
	if got = pins(target, store.GlobalProfile); len(got) != 1 || got["p:57"] != 0 {
		t.Fatalf("pin crossed profile: %v", got)
	}
	apply(target, work.ID, original, []string{"contacts"}, 3, 0)
	if handled, err := target.SetTransferredPin(ctx, work.ID, "p:55", false); err != nil || !handled {
		t.Fatalf("scoped unpin handled=%t: %v", handled, err)
	}
	_, err = source.DB.Exec(`UPDATE most_pin SET pinned=0,updated_ts=200 WHERE thread_key='person:signal/fixture-bob'`)
	if err != nil {
		t.Fatal(err)
	}
	later := export(sourceRoot)
	apply(target, work.ID, later, []string{"contacts"}, 3, 3)
	apply(target, work.ID, original, []string{"contacts"}, 3, 0)
	if got = pins(target, work.ID); len(got) != 1 || got["p:57"] != 0 {
		t.Fatalf("source or local unpin lost: %v", got)
	}
	parent := t.TempDir()
	fresh, err := PrepareUnified(ctx, bytes.NewReader(original), parent, t.TempDir(), key, UnifiedSelection{Categories: []string{"contacts"}}, inputReceipt(original, true))
	if err != nil {
		t.Fatal(err)
	}
	if got = pins(open(filepath.Join(parent, fresh.Token)), store.GlobalProfile); len(got) != 3 || got["p:2"] != 0 || got["p:1"] != 1 {
		t.Fatalf("fresh pin order: %v", got)
	}
	legacy := legacyContactFixture(t, original, key, signer, 7, true)
	legacyTarget := open(t.TempDir())
	apply(legacyTarget, store.GlobalProfile, legacy, []string{"contacts"}, 3, 3)
	if got = pins(legacyTarget, store.GlobalProfile); len(got) != 3 {
		t.Fatalf("legacy existing-store pins: %v", got)
	}
	legacyParent := t.TempDir()
	legacyFresh, err := PrepareUnified(ctx, bytes.NewReader(legacy), legacyParent, t.TempDir(), key,
		UnifiedSelection{Categories: []string{"contacts"}}, inputReceipt(legacy, true))
	if err != nil {
		t.Fatal(err)
	}
	if got = pins(open(filepath.Join(legacyParent, legacyFresh.Token)), store.GlobalProfile); len(got) != 3 || got["p:2"] != 2 {
		t.Fatalf("legacy fresh pins: %v", got)
	}

	relayed := export(targetRoot)
	third := open(t.TempDir())
	apply(third, store.GlobalProfile, relayed, []string{"contacts"}, 10, 10)
	if got = pins(third, store.GlobalProfile); len(got) != 1 {
		t.Fatalf("relay changed preserved pin choices: %v", got)
	}
	relayedParent := t.TempDir()
	freshRelay, err := PrepareUnified(ctx, bytes.NewReader(relayed), relayedParent, t.TempDir(), key,
		UnifiedSelection{Categories: []string{"contacts"}}, inputReceipt(relayed, true))
	if err != nil {
		t.Fatal(err)
	}
	if got = pins(open(filepath.Join(relayedParent, freshRelay.Token)), store.GlobalProfile); len(got) != 1 {
		t.Fatalf("fresh relay changed preserved pin choices: %v", got)
	}
}

func legacyContactFixture(t *testing.T, content []byte, key string, signer ed25519.PrivateKey, version int, movePins bool) []byte {
	t.Helper()
	ctx := t.Context()
	stage, prior, err := verifyUnified(ctx, bytes.NewReader(content), t.TempDir(), key)
	if err != nil {
		t.Fatal(err)
	}
	db, err := openUnified(filepath.Join(stage, unifiedDB), false)
	if err != nil {
		t.Fatal(err)
	}
	if movePins {
		_, err = db.Exec("INSERT INTO pins SELECT 'local',thread_key,pinned,position,updated_ts FROM contact_pins")
	}
	if err == nil {
		_, err = db.Exec("DROP TABLE contact_pins; DROP TABLE carried_contact_pins")
	}
	if closeErr := db.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	summary := *prior.Unified
	summary.Version, summary.Origin = version, nil
	prior, err = assembleUnified(ctx, stage, nil, summary)
	if err != nil {
		t.Fatal(err)
	}
	if err = signOrigin(&prior, signer); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var encoded bytes.Buffer
	if err = writeArchive(ctx, &encoded, root, prior, key); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}
