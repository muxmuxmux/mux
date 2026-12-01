package api

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"most/core/localmx"
	"most/core/store"
)

func TestExpiredStatusMediaDryRunKeepsSharedAndRecentBlobs(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	main, err := sql.Open("sqlite3", filepath.Join(dir, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer main.Close()
	st := store.New(main)
	if err := st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	blobs, err := localmx.NewBlobs(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-80 * time.Hour)
	account := "whatsapp:fixture"
	if err := st.UpsertAccount(ctx, &store.Account{ID: account, Network: "whatsapp", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	feed, _, err := st.EnsureConversation(ctx, "fixture-status-feed", account, store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	type fixtureBlob struct{ hash, path string }
	put := func(name string, posted, modified time.Time) fixtureBlob {
		t.Helper()
		hash, err := blobs.Put([]byte(name))
		if err != nil {
			t.Fatal(err)
		}
		path, err := blobs.PathFor(blobs.URI(hash))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(map[string]string{"msgtype": "m.video", "url": string(blobs.URI(hash))})
		if err != nil {
			t.Fatal(err)
		}
		item := &store.Item{AccountID: account, ConversationID: feed, Kind: store.KindStory,
			NativeID: name, TS: posted.UnixMilli(), Payload: payload, BlobRef: hash}
		if _, err := st.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		return fixtureBlob{hash, path}
	}
	orphan := put("expired status alone", old, old)
	shared := put("expired status with a saved reference", old, old)
	graphShared := put("expired status with a Graph reference", old, old)
	active := put("unexpired status", now.Add(-time.Hour), old)
	refreshed := put("expired status with a recently saved blob", old, now)
	if _, err := main.ExecContext(ctx, "CREATE TABLE synthetic_saved_refs (payload TEXT);"); err != nil {
		t.Fatal(err)
	}
	if _, err := main.ExecContext(ctx, "INSERT INTO synthetic_saved_refs VALUES (?)", blobs.URI(shared.hash)); err != nil {
		t.Fatal(err)
	}
	graphDB, err := sql.Open("sqlite3", filepath.Join(dir, "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphDB.ExecContext(ctx, "CREATE TABLE synthetic_graph (payload TEXT); INSERT INTO synthetic_graph VALUES (?)", graphShared.hash); err != nil {
		t.Fatal(err)
	}
	if err := graphDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unknown-store"), []byte("fictional opaque store"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := scanExpiredStatusMedia(ctx, main, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	want := statusMediaReport{Candidates: 3, Referenced: 2, Unreferenced: 1, Unclassified: 1,
		UnreferencedBytes: int64(len("expired status alone"))}
	if report != want {
		t.Fatalf("dry-run counts = %+v, want %+v", report, want)
	}
	for _, blob := range []fixtureBlob{orphan, shared, graphShared, active, refreshed} {
		if _, err := os.Stat(blob.path); err != nil {
			t.Fatal("dry run changed cached files")
		}
	}
}
