package portablebackup

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"most/core/graph"
	"most/core/store"
)

func TestUnifiedRoundTripAndFreshActivation(t *testing.T) {
	ctx := t.Context()
	live := t.TempDir()
	scratch := t.TempDir()
	main, err := sql.Open("sqlite3", sqliteURI(filepath.Join(live, "most.db"), url.Values{"_journal_mode": {"wal"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer main.Close()
	if err = store.New(main).Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	crop := []byte("synthetic face crop")
	sum := sha256.Sum256(crop)
	hash := hex.EncodeToString(sum[:])
	bucket := filepath.Join(live, "blobs", hash[:2])
	if err = os.MkdirAll(bucket, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bucket, hash), crop, 0o600); err != nil {
		t.Fatal(err)
	}
	attachment := []byte("synthetic message attachment")
	attachmentDigest := sha256.Sum256(attachment)
	attachmentHash := hex.EncodeToString(attachmentDigest[:])
	attachmentBucket := filepath.Join(live, "blobs", attachmentHash[:2])
	if err = os.MkdirAll(attachmentBucket, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(attachmentBucket, attachmentHash), attachment, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = main.ExecContext(ctx, `
  INSERT INTO most_account(id,kind,network,login_id,created_ts,updated_ts) VALUES
    ('a','chat','messenger','provider-user',1,1),('b','chat','signal','second-user',1,1);
  INSERT INTO most_identity(id,network,native_id,display_name,avatar) VALUES
    (2,'messenger','friend','Alice',?), (3,'signal','separate-peer','Bob','');
  INSERT INTO most_person(id,display_name) VALUES(4,'Alice');
  INSERT INTO most_person_identity(person_id,identity_id,source) VALUES(4,2,'user');
  INSERT INTO most_identity_source(identity_id,account_id,origin,relation,first_seen,last_seen,sync_gen)
    VALUES(2,'a','directory','friend',1,2,7);
  INSERT INTO most_conversation(id,account_id,native_id,title) VALUES(5,'a','sample-room','Sample Room');
  INSERT INTO most_item(id,account_id,conversation_id,kind,native_id,ts,summary,payload,send_status,blob_ref)
    VALUES(6,'a',5,'message','settled-message',10,'Hello','{"private":"synthetic-secret"}','sent',?),
          (7,'a',5,'message','queued-message',11,'Never export this','{}','queued','');
  INSERT INTO most_gphotos_photo(id,photo_key,title,taken_ts,local_uri,updated_ts)
    VALUES(8,'photo-key','Example',10,'content://private-device/grant',10);
  INSERT INTO most_blast_group(id,name,created_ts) VALUES(9,'Book Club',10);
  INSERT INTO most_blast_member(group_id,position,thread_key,conversation_key)
    VALUES(9,0,'person:messenger/friend','conv:sample-room');
  INSERT INTO most_pref(scope,key,value,updated_ts) VALUES('person:messenger/friend','default_channel','{"address":"alice@example.com","account":"a"}',10);
  CREATE TABLE connector_session(secret TEXT);
  INSERT INTO connector_session VALUES('synthetic-secret');
 `, localBlobPrefix+hash, localBlobPrefix+attachmentHash)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(live, "settings.json"), []byte(`{"incognito":true,"device_name":"synthetic-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := graph.New(live, main)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.HidePerson(ctx, 4); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	plaintext := new(bytes.Buffer)
	summary, code, err := WriteUnified(ctx, plaintext, live, scratch, false, "")
	if err != nil || code != "" || !bytes.HasPrefix(plaintext.Bytes(), []byte(unifiedPlainMagic)) {
		t.Fatalf("write plaintext: %v", err)
	}
	for _, secret := range []string{"synthetic-secret", "private-device", "Never export this"} {
		if bytes.Contains(plaintext.Bytes(), []byte(secret)) {
			t.Fatalf("archive contains excluded field %q", secret)
		}
	}
	verified, err := VerifyUnified(ctx, bytes.NewReader(plaintext.Bytes()), scratch, "")
	if err != nil || !reflect.DeepEqual(summary, verified) {
		t.Fatalf("verify plaintext: %v", err)
	}
	if _, err = VerifyUnified(ctx, bytes.NewReader(append(bytes.Clone(plaintext.Bytes()), 1)), scratch, ""); err == nil {
		t.Fatal("accepted extra bytes")
	}
	encrypted := new(bytes.Buffer)
	_, code, err = WriteUnified(ctx, encrypted, live, scratch, true, "")
	if err != nil || code == "" {
		t.Fatalf("write encrypted: %v", err)
	}
	if _, err = VerifyUnified(ctx, bytes.NewReader(encrypted.Bytes()), scratch, ""); !errors.Is(err, ErrUnifiedCodeRequired) {
		t.Fatalf("missing code: %v", err)
	}
	wrong, err := GenerateRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyUnified(ctx, bytes.NewReader(encrypted.Bytes()), scratch, wrong); err == nil {
		t.Fatal("accepted wrong recovery code")
	}
	if _, reused, err := WriteUnified(ctx, new(bytes.Buffer), live, scratch, true, code); err != nil || reused != code {
		t.Fatalf("reuse generated code: %v", err)
	}
	target := t.TempDir()
	selection := UnifiedSelection{Categories: []string{"contacts", "history", "graph", "preferences", "blasts"}, Networks: []string{"messenger"}}
	// A different valid document with identical coverage and encoded size
	// cannot substitute for the verified input used in the preview.
	if _, err = main.ExecContext(ctx, "UPDATE most_item SET summary='Howdy' WHERE id=6"); err != nil {
		t.Fatal(err)
	}
	substituted := new(bytes.Buffer)
	substitutedManifest, _, err := WriteUnified(ctx, substituted, live, scratch, true, code)
	if err != nil {
		t.Fatal(err)
	}
	originalManifest, err := VerifyUnified(ctx, bytes.NewReader(encrypted.Bytes()), scratch, code)
	if err != nil || !reflect.DeepEqual(originalManifest.Coverage, substitutedManifest.Coverage) || substituted.Len() != encrypted.Len() {
		t.Fatalf("substitute does not match the preview coverage and size: %v", err)
	}
	if _, err = PrepareUnified(ctx, bytes.NewReader(substituted.Bytes()), target, scratch, code, selection, inputReceipt(encrypted.Bytes(), true)); err == nil {
		t.Fatal("prepared a substituted valid document")
	}
	if _, err = PrepareUnified(ctx, bytes.NewReader(encrypted.Bytes()), target, scratch, code, selection, inputReceipt(encrypted.Bytes(), false)); err == nil {
		t.Fatal("prepared a document with the wrong verified encryption mode")
	}
	prepared, err := PrepareUnified(ctx, bytes.NewReader(encrypted.Bytes()), target, scratch, code, selection, inputReceipt(encrypted.Bytes(), true))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.MaterializedRows == 0 || prepared.RecoveryOnlyRows == 0 {
		t.Fatalf("invalid activation counts: %+v", prepared)
	}
	for _, row := range prepared.Manifest.Coverage {
		if row.Network != "local" && row.Network != "messenger" {
			t.Fatalf("unexpected coverage: %+v", row)
		}
	}
	destination := filepath.Join(target, liveName)
	if err = os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = ActivateUnified(target, prepared.Token); err == nil {
		t.Fatal("overwrote an existing store")
	}
	if err = os.Remove(destination); err != nil {
		t.Fatal(err)
	}
	if err = ActivateUnified(target, prepared.Token); err != nil {
		t.Fatal(err)
	}
	if err = ActivateUnified(target, prepared.Token); err != nil {
		t.Fatal("activation retry:", err)
	}
	assertCount := func(db *sql.DB, query string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil || n != want {
			t.Fatalf("%s = %d, want %d: %v", query, n, want, err)
		}
	}
	restored, err := sql.Open("sqlite3", sqliteURI(filepath.Join(destination, "most.db"), url.Values{"mode": {"ro"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	assertCount(restored, "SELECT count(*) FROM most_identity WHERE native_id='friend'", 1)
	assertCount(restored, "SELECT count(*) FROM most_identity WHERE native_id='separate-peer'", 0)
	assertCount(restored, "SELECT count(*) FROM most_account", 0)
	assertCount(restored, "SELECT count(*) FROM most_item", 0)
	assertCount(restored, "SELECT count(*) FROM most_gphotos_photo", 0)
	archive, err := openUnified(filepath.Join(destination, unifiedRecoveryDir, unifiedDB), true)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	assertCount(archive, "SELECT count(*) FROM carried_messages WHERE native_id='settled-message'", 1)
	assertCount(archive, "SELECT count(*) FROM carried_messages WHERE native_id='queued-message'", 0)
	assertCount(archive, "SELECT count(*) FROM carried_directory_links WHERE relation='friend'", 1)
	assertCount(archive, "SELECT count(*) FROM carried_default_channels WHERE account_id='a'", 1)
	graphDB, err := sql.Open("sqlite3", sqliteURI(filepath.Join(destination, "graph.db"), url.Values{"mode": {"ro"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer graphDB.Close()
	assertCount(graphDB, "SELECT count(*) FROM g_user_op WHERE kind='hide_person'", 1)
	assertCount(archive, "SELECT count(*) FROM carried_identities", 0)
	if err = os.Remove(filepath.Join(destination, "blobs", attachmentHash[:2], attachmentHash)); err != nil {
		t.Fatal(err)
	}
	next := new(bytes.Buffer)
	nextManifest, _, err := WriteUnified(ctx, next, destination, scratch, true, code)
	if err != nil {
		t.Fatal(err)
	}
	var carried int64
	for _, row := range nextManifest.Coverage {
		carried += row.CarriedRows
	}
	if carried != prepared.RecoveryOnlyRows {
		t.Fatalf("re-export carried %d rows, want %d", carried, prepared.RecoveryOnlyRows)
	}
	nextStage, nextIndex, err := verifyUnified(ctx, bytes.NewReader(next.Bytes()), scratch, code)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(nextStage)
	nextDB, err := openUnified(filepath.Join(nextStage, unifiedDB), true)
	if err != nil {
		t.Fatal(err)
	}
	defer nextDB.Close()
	assertCount(nextDB, "SELECT count(*) FROM identities WHERE native_id='friend'", 1)
	assertCount(nextDB, "SELECT count(*) FROM carried_identities", 0)
	assertCount(nextDB, "SELECT count(*) FROM carried_messages WHERE native_id='settled-message' AND summary='Hello'", 1)
	var namespaces int
	if err = nextDB.QueryRowContext(ctx, "SELECT count(*) FROM carried_messages m JOIN carried_conversations c ON m.archive_id=c.archive_id AND m.conversation_id=c.id").Scan(&namespaces); err != nil || namespaces != 1 {
		t.Fatalf("lost carried reference: %d, %v", namespaces, err)
	}
	if bytes, err := os.ReadFile(filepath.Join(nextStage, "blobs", attachmentHash[:2], attachmentHash)); err != nil || string(bytes) != string(attachment) {
		t.Fatalf("lost recovery-only attachment: %v", err)
	}
	filtered := filepath.Join(t.TempDir(), "selection")
	if err = os.Mkdir(filtered, 0o700); err != nil {
		t.Fatal(err)
	}
	selection = UnifiedSelection{Categories: []string{"history"}, Networks: []string{}}
	selected, err := selectUnified(ctx, nextStage, filtered, selection, nextIndex)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected.Unified.Coverage) != 0 {
		t.Fatalf("excluded carried network survived: %+v", selected.Unified.Coverage)
	}

	secondTarget := t.TempDir()
	selectedAgain, err := PrepareUnified(ctx, bytes.NewReader(next.Bytes()), secondTarget, scratch, code,
		UnifiedSelection{Categories: []string{"history"}, Networks: []string{"messenger"}}, inputReceipt(next.Bytes(), true))
	if err != nil {
		t.Fatal(err)
	}
	if selectedAgain.MaterializedRows != 0 || selectedAgain.RecoveryOnlyRows != 2 {
		t.Fatalf("carried-only history activated live rows: %+v", selectedAgain)
	}
	if err = ActivateUnified(secondTarget, selectedAgain.Token); err != nil {
		t.Fatal(err)
	}
	again := new(bytes.Buffer)
	againManifest, _, err := WriteUnified(ctx, again, filepath.Join(secondTarget, liveName), scratch, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(againManifest.Coverage) != 1 || againManifest.Coverage[0].CarriedRows != selectedAgain.RecoveryOnlyRows {
		t.Fatalf("second re-export lost carried rows: %+v", againManifest.Coverage)
	}

}

func inputReceipt(data []byte, encrypted bool) UnifiedInputReceipt {
	digest := sha256.Sum256(data)
	return UnifiedInputReceipt{Digest: hex.EncodeToString(digest[:]), Bytes: int64(len(data)), Encrypted: encrypted}
}
