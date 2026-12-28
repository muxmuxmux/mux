package api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"most/core/store"
)

func TestAndroidConnectionSnapshotUsesOnlyLocalProviderCounts(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.AndroidHost = true
	for _, account := range []store.Account{
		{ID: "gmail:fixture-secret-a", Network: "gmail", Kind: "email", State: "CONNECTED", RemoteName: "fixture@example.com"},
		{ID: "gmail:fixture-secret-b", Network: "gmail", Kind: "email", State: "BAD_CREDENTIALS", StateMessage: "fixture error"},
		{ID: "outlook:fixture", Network: "outlook", Kind: "email", State: "CONNECTING"},
		{ID: "smtp:fixture", Network: "imap", Kind: "email", State: "OFF"},
		{ID: "androidcalllog:fixture", Network: store.PhoneHistoryNetwork, Kind: "calllog", State: "CONNECTED"},
		{ID: "quickshare:fixture", Network: "quickshare", Kind: "chat", State: "CONNECTED"},
		{ID: "telegram:missing-bridge", Network: "telegram", Kind: "chat", State: "CONNECTED", BridgeID: "telegram", LoginID: "fixture"},
		{ID: "device-sync:fixture", Network: "whatsapp", Kind: "chat", State: "CONNECTED"},
		{ID: "fbexport:fixture", Network: "fbexport", Kind: "chat", State: "CONNECTED"},
		{ID: "unconfigured:fixture", Network: "instagram", Kind: "chat", State: "UNCONFIGURED"},
		{ID: "future:fixture", Network: "private.example.com", Kind: "chat", State: "UNVERIFIED"},
	} {
		if err := c.Store.UpsertAccount(c.ctx, &account); err != nil {
			t.Fatal(err)
		}
	}
	raw := call(t, c, "notifications.connection_status", nil)
	for _, value := range []string{"fixture", "private.example.com", "facebook", "whatsapp", "instagram", "tracking"} {
		if strings.Contains(string(raw), value) {
			t.Fatalf("unexpected identifier, settings, or history in aggregate: %q", value)
		}
	}
	var out androidConnectionStatus
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	want := androidConnectionStatus{State: "ready", Providers: []androidConnectionGroup{
		{Provider: store.PhoneHistoryNetwork, Counts: map[string]int{"available": 1}},
		{Provider: "gmail", Counts: map[string]int{"connected": 1, "attention": 1}},
		{Provider: "imap", Counts: map[string]int{"offline": 1}},
		{Provider: "other", Counts: map[string]int{"unknown": 1}},
		{Provider: "outlook", Counts: map[string]int{"connecting": 1}},
		{Provider: "quickshare", Counts: map[string]int{"available": 1}},
		{Provider: "telegram", Counts: map[string]int{"offline": 1}},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("status = %+v, want %+v", out, want)
	}
	c.mu.Lock()
	c.settings.Incognito = true
	c.mu.Unlock()
	if got := string(call(t, c, "notifications.connection_status", nil)); got != `{"state":"private"}` {
		t.Fatalf("Incognito returned connection details: %s", got)
	}
	c.mu.Lock()
	c.settings.Incognito, c.ready = false, false
	c.mu.Unlock()
	if got := string(call(t, c, "notifications.connection_status", nil)); got != `{"state":"startup"}` {
		t.Fatalf("startup displayed cached connection details: %s", got)
	}
}

func TestAndroidReportedConnectionRespectsUserLogoutAndRetry(t *testing.T) {
	for _, tc := range []struct {
		state, stateError, want string
		attention               bool
	}{
		{state: "LOGGED_OUT", stateError: "LOCAL_LOGOUT", want: "offline"},
		{state: "LOGGED_OUT", want: "attention"},
		{state: "NEEDS_REAUTH", want: "attention"},
		{state: "TRANSIENT_DISCONNECT", want: "connecting"},
		{state: "TRANSIENT_DISCONNECT", attention: true, want: "attention"},
		{state: "CONNECTED", want: "connected"},
		{state: "BACKFILLING", want: "connected"},
		{state: "PAUSED", want: "offline"},
		{state: "", want: "unknown"},
	} {
		got := androidReportedConnection(&store.Account{State: tc.state, StateError: tc.stateError}, tc.attention, nil)
		if got != tc.want {
			t.Errorf("state %q (attention=%v): got %q, want %q", tc.state, tc.attention, got, tc.want)
		}
	}
}
