package api

import (
	"testing"
	"time"

	"most/core/sources/gphotos"
	"most/core/store"
)

func TestAccountAttention(t *testing.T) {
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	chat := func(state string) *store.Account {
		return &store.Account{ID: "whatsapp:1", Network: "whatsapp", BridgeID: "whatsapp", LoginID: "1", State: state}
	}
	at := func(a *store.Account, held time.Duration, signIn bool) *Attention {
		return accountAttention(a, attentionInput{Since: t0, Now: t0.Add(held), GPhotosSignIn: signIn, CanReconnect: true})
	}
	for state, fix := range map[string]string{"BAD_CREDENTIALS": "relogin", "LOGGED_OUT": "relogin", "UNKNOWN_ERROR": "reconnect",
		"CONTACTS_OFF": "contacts", "ACCESS_OFF": ""} {
		got := at(chat(state), 0, false)
		if got == nil || got.Fix != fix {
			t.Errorf("%s: got %+v, want fix %q", state, got, fix)
		}
	}
	for _, state := range []string{"CONNECTED", "BACKFILLING", "PAUSED", "OFF", "", "STARTING"} {
		if got := at(chat(state), 24*time.Hour, false); got != nil {
			t.Errorf("%s needs no attention, got %+v", state, got)
		}
	}
	for _, state := range []string{"CONNECTING", "TRANSIENT_DISCONNECT", "BRIDGE_UNREACHABLE"} {
		if got := at(chat(state), StuckAfter, false); got != nil {
			t.Errorf("%s for 30 min is not stuck yet, got %+v", state, got)
		}
		if got := at(chat(state), 2*time.Hour, false); got == nil || got.Reason != "stuck" || got.Text != "Not connected for 2 h" {
			t.Errorf("%s for 2 h: got %+v", state, got)
		}
	}
	limited := chat("TRANSIENT_DISCONNECT")
	limited.StateMessage = "Rate limited until 14:00"
	if got := at(limited, 2*time.Hour, false); got != nil {
		t.Errorf("a rate limit ends by itself, got %+v", got)
	}
	// A bridge installed with no login is the network's state, not an account the user added.
	for _, net := range []string{"googlechat", "irc", "line", "xmpp"} {
		bare := &store.Account{ID: net + ":", Network: net, BridgeID: net, State: "UNCONFIGURED"}
		if got := at(bare, 24*time.Hour, false); got != nil {
			t.Errorf("%s with no login: got %+v", net, got)
		}
		bare.State = "UNKNOWN_ERROR"
		if got := at(bare, 0, false); got != nil {
			t.Errorf("%s with no login in error: got %+v", net, got)
		}
	}
	photos := &store.Account{ID: gphotos.AccountID, Network: gphotos.Network, LoginID: "takeout", State: "CONNECTED"}
	if got := at(photos, 0, true); got == nil || got.Fix != "gphotos_sign_in" || got.Text != "Sign in to continue the export" {
		t.Errorf("Google Photos waiting for a sign-in: got %+v", got)
	}
	if got := at(photos, 0, false); got != nil {
		t.Errorf("Google Photos with nothing waiting: got %+v", got)
	}
}

func TestStateWatchRestartsOnChange(t *testing.T) {
	var w stateWatch
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	if got := w.since("a", "CONNECTING", t0); !got.Equal(t0) {
		t.Fatalf("first sight: %v", got)
	}
	if got := w.since("a", "CONNECTING", t0.Add(time.Hour)); !got.Equal(t0) {
		t.Errorf("same state keeps its time: %v", got)
	}
	if got := w.since("a", "TRANSIENT_DISCONNECT", t0.Add(2*time.Hour)); !got.Equal(t0.Add(2 * time.Hour)) {
		t.Errorf("a new state starts now: %v", got)
	}
}
