package api

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestDirectoryImportDescriptor(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	c, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	const owner = "messenger:alice-example"
	if err = c.Store.UpsertAccount(c.ctx, &store.Account{ID: owner, Network: "messenger", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "export.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	entry, err := w.Create("connections/friends/your_friends.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte(`{"friends_v2":[{"name":"Bob Example","timestamp":1704067200}]}`)); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"account_id": owner}
	imported := call(t, c, "directory.import", map[string]any{"account_id": owner, "fd": int(f.Fd())})
	var status store.FileImportStatus
	if err = json.Unmarshal(imported, &status); err != nil || status.People != 1 || status.At <= 0 {
		t.Fatalf("import status: %+v %v", status, err)
	}
	wrong := filepath.Join(t.TempDir(), "wrong.json")
	if err = os.WriteFile(wrong, []byte(`{"different_data":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"method": "directory.import", "params": map[string]any{"account_id": owner, "path": wrong}})
	var response Response
	if err = json.Unmarshal(c.Call(raw), &response); err != nil || response.OK {
		t.Fatalf("import accepted a different export: %v", err)
	}
	if checked := call(t, c, "directory.import_status", params); string(checked) != string(imported) {
		t.Fatalf("unsuccessful import changed the prior status: %s", checked)
	}
	if err = json.Unmarshal(call(t, c, "directory.remove_import", params), &status); err != nil || status.People != 0 || status.At != 0 {
		t.Fatalf("forget status: %+v %v", status, err)
	}
	if a, err := c.Store.GetAccount(c.ctx, owner); err != nil || a == nil {
		t.Fatalf("forget removed its chat account: %v", err)
	}
}
