package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestCoreStartsLinkedNetworks starts every linked network on one shared database (no logins, so
// nothing connects to a network) and exercises the request router.
func TestCoreStartsLinkedNetworks(t *testing.T) {
	dir := t.TempDir()
	// New points TMPDIR (and HOME if unset) at the core's folders; restore them for later tests.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: dir, LogLevel: "warn"})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	core.SetEventHandler(func(data []byte) {
		if strings.Contains(string(data), `"core.ready"`) {
			ready <- struct{}{}
		}
	})
	select {
	case <-ready:
	case <-time.After(60 * time.Second):
		t.Fatal("core did not become ready")
	}

	call := func(req string) Response {
		t.Helper()
		var resp Response
		if err := json.Unmarshal(core.Call([]byte(req)), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := call(`{"method":"networks.list"}`)
	if !resp.OK {
		t.Fatalf("networks.list: %s", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var nets []NetworkInfo
	_ = json.Unmarshal(raw, &nets)
	byID := map[string]NetworkInfo{}
	for _, n := range nets {
		byID[n.ID] = n
	}
	for _, id := range []string{"whatsapp", "messenger", "gmessages"} {
		n, ok := byID[id]
		if !ok || !n.Running || len(n.Flows) == 0 {
			t.Errorf("%s not running with login flows: %+v", id, n)
		}
	}
	if tg := byID["telegram"]; tg.Running || tg.NeedsConfig != "telegram_api_keys" {
		t.Errorf("telegram should wait for API keys: %+v", tg)
	}

	if resp = call(`{"method":"hub.list","params":{"limit":10}}`); !resp.OK {
		t.Fatalf("hub.list: %s", resp.Error)
	}
	if resp = call(`{"method":"accounts.list"}`); !resp.OK {
		t.Fatalf("accounts.list: %s", resp.Error)
	}
	if resp = call(`{"method":"search","params":{"query":"hello"}}`); !resp.OK {
		t.Fatalf("search: %s", resp.Error)
	}
	for _, req := range []string{
		`{"method":"hub.threads","params":{"limit":10,"kinds":["person"]}}`,
		`{"method":"people.search","params":{"query":"nadja"}}`,
		`{"method":"people.suggestions"}`,
		`{"method":"people.ops"}`,
		`{"method":"hub.reorder_pins","params":{"thread_ids":[]}}`,
	} {
		if resp = call(req); !resp.OK {
			t.Fatalf("%s: %s", req, resp.Error)
		}
	}
	for _, req := range []string{
		`{"method":"person.get","params":{"person_id":999}}`,
		`{"method":"hub.pin","params":{"thread_id":"bogus"}}`,
		`{"method":"people.merge","params":{"identity_ids":[]}}`,
	} {
		if resp = call(req); resp.OK {
			t.Fatalf("%s should fail", req)
		}
	}
	if resp = call(`{"method":"nope"}`); resp.OK {
		t.Fatal("unknown method succeeded")
	}
	if resp = call(`not json`); resp.OK {
		t.Fatal("invalid JSON succeeded")
	}
	if resp = call(`{"method":"channel.send","params":{"conversation_id":999,"text":"x"}}`); resp.OK {
		t.Fatal("send to a missing conversation succeeded")
	}
	core.Shutdown()

	// Restarting on the same database must work (schemas already upgraded).
	core2, err := New(Config{DataDir: dir, LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	core2.Shutdown()
}
