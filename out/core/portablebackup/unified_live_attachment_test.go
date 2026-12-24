package portablebackup

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"most/core/store"
)

func TestCoreExportRetainedAttachment(t *testing.T) {
	live := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(live, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.New(db).Upgrade(t.Context()); err != nil {
		t.Fatal(err)
	}
	archive := strings.Repeat("a", 64)
	payload := []byte("synthetic")
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	bucket := filepath.Join(live, "blobs", hash[:2])
	if err = os.MkdirAll(bucket, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bucket, hash), payload, 0600); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO most_current_archive(id,profile_id,imported_ts) VALUES (?,'global',1)`, []any{archive}},
		{`INSERT INTO most_current_archive_conversation(id,archive_id,source_id,network,account_id,provider_id,native_id,kind,title) VALUES (1,?,1,'telegram','fixture','fixture','chat','group','Fixture')`, []any{archive}},
		{`INSERT INTO most_current_archive_item(id,archive_id,source_id,conversation_id,native_id,kind,sender_name,timestamp,summary,outgoing,retained,relation_type,relates_to,attachment,attachment_unavailable) VALUES(1,?,1,1,'m','message','',1,'',0,0,'','',?,0)`, []any{archive, hash}},
	} {
		if _, err = db.Exec(row.query, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	origin := ed25519.NewKeyFromSeed(make([]byte, 32))
	scratch := t.TempDir()
	var out bytes.Buffer
	if err = WriteTransfer(t.Context(), &out, live, scratch, key, origin); err != nil {
		t.Fatal(err)
	}
	stage, _, err := verifyUnified(t.Context(), bytes.NewReader(out.Bytes()), scratch, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(stage, "blobs", hash[:2], hash))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("verified attachment mismatch: %v", err)
	}

	t.Run("retained recovery wins over wrong live hash", func(t *testing.T) {
		recovery := t.TempDir()
		recoveryBucket := filepath.Join(recovery, "blobs", hash[:2])
		if err := os.MkdirAll(recoveryBucket, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(recoveryBucket, hash), payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bucket, hash), bytes.Repeat([]byte{'x'}, len(payload)), 0o600); err != nil {
			t.Fatal(err)
		}
		projected := t.TempDir()
		if err := projectUnified(t.Context(), projected, live, true); err != nil {
			t.Fatal(err)
		}
		files, err := projectUnifiedBlobs(t.Context(), projected, filepath.Join(live, "blobs"), filepath.Join(recovery, "blobs"))
		if err != nil || len(files) != 1 || files[0].SHA256 != hash {
			t.Fatalf("expected one hash-verified recovery blob: files=%d error=%v", len(files), err)
		}
	})

	for _, tc := range []struct {
		name   string
		change func() error
	}{
		{"wrong hash", func() error {
			return os.WriteFile(filepath.Join(bucket, hash), bytes.Repeat([]byte{'x'}, len(payload)), 0o600)
		}},
		{"missing", func() error { return os.Remove(filepath.Join(bucket, hash)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.change(); err != nil {
				t.Fatal(err)
			}
			out.Reset()
			err := WriteTransfer(t.Context(), &out, live, scratch, key, origin)
			if !errors.Is(err, ErrArchiveIntegrity) || out.Len() != 0 {
				t.Fatalf("invalid attachment: error=%v bytes=%d", err, out.Len())
			}
		})
	}
}

func TestUnifiedExportOptionalAttachmentAndLimits(t *testing.T) {
	ctx := t.Context()
	live, scratch := t.TempDir(), t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(live, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.New(db).Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("good"))
	hash := hex.EncodeToString(sum[:])
	bucket := filepath.Join(live, "blobs", hash[:2])
	if err = os.MkdirAll(bucket, 0o700); err != nil {
		t.Fatal(err)
	}
	blob := filepath.Join(bucket, hash)
	if err = os.WriteFile(blob, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`
		INSERT INTO most_conversation(id,account_id,native_id) VALUES(1,'fixture','synthetic-chat');
		INSERT INTO most_item(id,account_id,conversation_id,kind,native_id,ts,blob_ref)
			VALUES(1,'fixture',1,'message','synthetic-message',1,?);`, localBlobPrefix+hash); err != nil {
		t.Fatal(err)
	}
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	origin := ed25519.NewKeyFromSeed(make([]byte, 32))
	var out bytes.Buffer
	if err = WriteTransfer(ctx, &out, live, scratch, key, origin); err != nil {
		t.Fatal(err)
	}
	stage, _, err := verifyUnified(ctx, bytes.NewReader(out.Bytes()), scratch, key)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := openUnified(filepath.Join(stage, unifiedDB), true)
	if err != nil {
		t.Fatal(err)
	}
	defer projected.Close()
	var ref string
	var unavailable bool
	if err = projected.QueryRow(`SELECT attachment,attachment_unavailable FROM messages`).Scan(&ref, &unavailable); err != nil || ref != "" || !unavailable {
		t.Fatalf("expected unavailable attachment: present=%t unavailable=%t err=%v", ref != "", unavailable, err)
	}
	if _, err = os.Lstat(filepath.Join(stage, "blobs", hash[:2], hash)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt bytes escaped into the verified archive: %v", err)
	}
	if got, err := os.ReadFile(blob); err != nil || string(got) != "fake" {
		t.Fatalf("live cache changed: %v", err)
	}

	if err = os.Truncate(blob, MaxPortableEntryBytes+1); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err = WriteTransfer(ctx, &out, live, scratch, key, origin); !errors.Is(err, ErrUnifiedTooLarge) || out.Len() != 0 {
		t.Fatalf("payload limit: bytes=%d err=%v", out.Len(), err)
	}
	settings := `{"padding":"` + strings.Repeat("x", maxSettingsBytes) + `"}`
	if err = os.WriteFile(filepath.Join(live, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = WriteTransfer(ctx, &out, live, scratch, key, origin); !errors.Is(err, ErrArchiveSettingsTooLarge) || out.Len() != 0 {
		t.Fatalf("settings limit: bytes=%d err=%v", out.Len(), err)
	}
}

// Every reference form keeps its own outcome when the references of one column
// span several statement batches and some rows share a reference.
func TestUnifiedExportNormalizesAttachmentReferencesAcrossBatches(t *testing.T) {
	ctx := t.Context()
	live := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(live, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.New(db).Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	saveBlob := func(name string, content []byte) string {
		sum := sha256.Sum256([]byte(name))
		hash := hex.EncodeToString(sum[:])
		if content == nil {
			return hash
		}
		bucket := filepath.Join(live, "blobs", hash[:2])
		if err := os.MkdirAll(bucket, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bucket, hash), content, 0o600); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	type outcome struct {
		attachment  string
		unavailable bool
	}
	want := map[int]outcome{}
	files := map[string]bool{}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`INSERT INTO most_conversation(id,account_id,native_id) VALUES(1,'fixture','synthetic-chat')`); err != nil {
		t.Fatal(err)
	}
	insert := func(id int, ref string, expected outcome) {
		if _, err := tx.Exec(`INSERT INTO most_item(id,account_id,conversation_id,kind,native_id,ts,blob_ref)
			VALUES(?,'fixture',1,'message',?,?,?)`, id, "synthetic-"+strconv.Itoa(id), id, ref); err != nil {
			t.Fatal(err)
		}
		want[id] = expected
	}
	const groups = unifiedBlobRefBatch + 3
	for i := range groups {
		name, id := "payload-"+strconv.Itoa(i), 10*i
		// A verified local URI keeps only its hash, and a second row shares it.
		local := saveBlob("local-"+name, []byte("local-"+name))
		insert(id+1, localBlobPrefix+local, outcome{local, false})
		insert(id+2, localBlobPrefix+local, outcome{local, false})
		files[local] = true
		// A bare verified hash is already normalized.
		bare := saveBlob("bare-"+name, []byte("bare-"+name))
		insert(id+3, bare, outcome{bare, false})
		files[bare] = true
		// A missing file, changed bytes and a remote location all clear the reference.
		insert(id+4, localBlobPrefix+saveBlob("missing-"+name, nil), outcome{"", true})
		insert(id+5, localBlobPrefix+saveBlob("changed-"+name, []byte("other bytes")), outcome{"", true})
		insert(id+6, "mxc://example.com/"+name, outcome{"", true})
		insert(id+7, "mxc://example.com/"+name, outcome{"", true})
		insert(id+8, "", outcome{"", false})
	}
	avatar := saveBlob("avatar", []byte("avatar"))
	files[avatar] = true
	if _, err = tx.Exec(`INSERT INTO most_person(id,display_name,avatar) VALUES
		(1,'Alice',?),(2,'Bob','mxc://example.com/bob'),(3,'Carol','')`, localBlobPrefix+avatar); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}

	projected := t.TempDir()
	if err = projectUnified(ctx, projected, live, false); err != nil {
		t.Fatal(err)
	}
	staged, err := projectUnifiedBlobs(ctx, projected, filepath.Join(live, "blobs"), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(staged) != len(files) {
		t.Fatalf("staged %d files, want %d", len(staged), len(files))
	}
	for _, file := range staged {
		if !files[file.SHA256] {
			t.Fatalf("staged an unexpected file %s", file.Name)
		}
	}
	result, err := openUnified(filepath.Join(projected, unifiedDB), true)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Close()
	rows, err := result.Query(`SELECT id,attachment,attachment_unavailable FROM messages`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var id int
		var got outcome
		if err = rows.Scan(&id, &got.attachment, &got.unavailable); err != nil {
			t.Fatal(err)
		}
		if got != want[id] {
			t.Fatalf("message %d: attachment=%q unavailable=%t, want %q %t",
				id, got.attachment, got.unavailable, want[id].attachment, want[id].unavailable)
		}
		seen++
	}
	if err = rows.Err(); err != nil || seen != len(want) {
		t.Fatalf("checked %d of %d messages: %v", seen, len(want), err)
	}
	var avatars string
	if err = result.QueryRow(`SELECT group_concat(avatar, '|' ORDER BY id) FROM people`).Scan(&avatars); err != nil || avatars != avatar+"||" {
		t.Fatalf("contact avatars = %q, %v", avatars, err)
	}
}
