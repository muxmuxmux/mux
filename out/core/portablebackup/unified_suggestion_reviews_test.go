package portablebackup

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"path/filepath"
	"testing"

	"most/core/people"
	"most/core/store"
)

func TestPortableReviewedSuggestions(t *testing.T) {
	for _, test := range []struct {
		name, kind, network, native string
		legacy                      bool
	}{
		{"merge-v6", "merge", "whatsapp", "16135550102", true},
		{"dismiss", "dismiss", "whatsapp", "16135550102", false},
		{"merge-mailbox", "merge", "gmail", "bob@example.com", false},
		{"dismiss-mailbox", "dismiss", "gmail", "bob@example.com", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			key, err := recoveryCode()
			if err != nil {
				t.Fatal(err)
			}
			_, signer, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			openLibrary := func(root string, base int) (*store.Store, *people.Engine, []int64) {
				t.Helper()
				db, err := sql.Open("sqlite3", filepath.Join(root, "most.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				library := store.New(db)
				if err = library.Upgrade(ctx); err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec(`
					INSERT INTO most_identity(id,network,native_id,display_name) VALUES
						(?,?,?,'Bob Example'),(?,'telegram','302','Bob Example')`, base, test.network, test.native, base+1)
				if err != nil {
					t.Fatal(err)
				}
				if test.network == "whatsapp" {
					if err = library.AddIdentityKey(ctx, int64(base), "phone", "+16135550102"); err != nil {
						t.Fatal(err)
					}
				}
				login := ":desktop-fixture"
				if base == 10 {
					login = ":phone-fixture"
				}
				for i, network := range []string{test.network, "telegram"} {
					if err = library.AddIdentitySource(ctx, int64(base+i), network+login, store.OriginChat, "", 0); err != nil {
						t.Fatal(err)
					}
				}
				engine := people.NewEngine(library)
				if _, err = engine.Recompute(ctx); err != nil {
					t.Fatal(err)
				}
				views, err := engine.ClusterViews(people.WithNearbyProfile(ctx, store.GlobalProfile))
				if err != nil || len(views) != 1 || len(views[0].Persons) != 2 {
					t.Fatalf("expected one live suggestion, got %v: %v", views, err)
				}
				return library, engine, []int64{views[0].Persons[0].ID, views[0].Persons[1].ID}
			}
			sourceRoot := t.TempDir()
			sourceStore, source, sourcePeople := openLibrary(sourceRoot, 10)
			if test.kind == "dismiss" {
				_, _, err = source.DismissClusterOps(ctx, sourcePeople)
			} else {
				_, _, _, err = source.MergeClusterOps(ctx, sourcePeople, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			export := func(root string, signer ed25519.PrivateKey) []byte {
				t.Helper()
				var encoded bytes.Buffer
				if err := WriteTransfer(ctx, &encoded, root, t.TempDir(), key, signer); err != nil {
					t.Fatal(err)
				}
				return encoded.Bytes()
			}
			encoded := export(sourceRoot, signer)
			if test.legacy {
				// v6 has the same table shape and payload for merge operations.
				// Reframe the fixture as a signed archive from that writer.
				encoded = legacyContactFixture(t, encoded, key, signer, 6, false)
			}
			targetRoot := t.TempDir()
			target, targetEngine, targetPeople := openLibrary(targetRoot, 200)
			work, err := target.CreateProfile(ctx, "Work", "", "")
			if err != nil {
				t.Fatal(err)
			}
			selection := UnifiedSelection{Categories: []string{"contacts"}}
			apply := func(dest *store.Store, profile string, archive []byte, wantAdded int64) {
				t.Helper()
				stage := t.TempDir()
				review, err := StageUnified(ctx, bytes.NewReader(archive), stage, key, nil)
				if err != nil {
					t.Fatal(err)
				}
				err = WithTransferArchive(ctx, stage, review.StageToken, inputReceipt(archive, true), selection,
					func(preview CurrentArchivePreview, input store.CurrentArchiveImport) error {
						if preview.ContactDecisions == 0 {
							t.Fatal("decision missing from review")
						}
						receipt, err := dest.ApplyCurrentArchive(ctx, profile, input)
						if err == nil && receipt.ContactDecisionsAdded != wantAdded {
							t.Fatalf("added decisions=%d want %d", receipt.ContactDecisionsAdded, wantAdded)
						}
						return err
					})
				if err != nil {
					t.Fatal(err)
				}
			}
			check := func(engine *people.Engine, profile string, want int) {
				t.Helper()
				views, err := engine.ClusterViews(people.WithNearbyProfile(ctx, profile))
				if err != nil || len(views) != want {
					t.Fatalf("%s clusters=%d want %d: %v", profile, len(views), want, err)
				}
			}
			check(targetEngine, work.ID, 1)
			apply(target, work.ID, encoded, 1)
			check(targetEngine, work.ID, 0)
			check(targetEngine, store.GlobalProfile, 1)
			var distinct int
			err = target.DB.QueryRow("SELECT count(DISTINCT person_id) FROM most_person_identity WHERE identity_id IN (200,201)").Scan(&distinct)
			if err != nil || distinct != 2 {
				t.Fatalf("target live grouping changed: %d: %v", distinct, err)
			}
			apply(target, work.ID, encoded, 0)
			check(targetEngine, work.ID, 0)
			_, relaySigner, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			relayed := export(targetRoot, relaySigner)
			third, thirdEngine, _ := openLibrary(t.TempDir(), 300)
			apply(third, store.GlobalProfile, relayed, 1)
			check(thirdEngine, store.GlobalProfile, 0)
			apply(third, store.GlobalProfile, encoded, 0)
			check(thirdEngine, store.GlobalProfile, 0)

			// A fresh setup receives the decision as well, without turning an
			// imported dismissal into a local, reversible card action.
			parent := t.TempDir()
			fresh, err := PrepareUnified(ctx, bytes.NewReader(encoded), parent, t.TempDir(), key, selection, inputReceipt(encoded, true))
			if err != nil {
				t.Fatal(err)
			}
			freshDB, err := sql.Open("sqlite3", filepath.Join(parent, fresh.Token, "most.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer freshDB.Close()
			check(people.NewEngine(store.New(freshDB)), store.GlobalProfile, 0)
			if test.kind == "dismiss" {
				var retained int
				if err = freshDB.QueryRow("SELECT count(*) FROM most_archive_contact_decision WHERE kind='dismiss'").Scan(&retained); err != nil || retained != 1 {
					t.Fatalf("fresh imported dismissals=%d: %v", retained, err)
				}
			}
			if test.kind == "merge" {
				var merged int64
				if err = sourceStore.DB.QueryRow("SELECT person_id FROM most_person_identity WHERE identity_id=10").Scan(&merged); err != nil {
					t.Fatal(err)
				}
				if _, _, err = source.Split(ctx, merged, []int64{11}); err != nil {
					t.Fatal(err)
				}
				newer := export(sourceRoot, signer)
				apply(third, store.GlobalProfile, newer, 1)
				check(thirdEngine, store.GlobalProfile, 1)
				apply(third, store.GlobalProfile, encoded, 0)
				check(thirdEngine, store.GlobalProfile, 1)
			}

			_, undo, err := targetEngine.DismissClusterOps(ctx, targetPeople)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = targetEngine.UndoOps(ctx, undo); err != nil {
				t.Fatal(err)
			}
			apply(target, work.ID, encoded, 0)
			check(targetEngine, work.ID, 1)
		})
	}
}
