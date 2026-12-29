package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"most/core/store"
)

func TestDeviceSyncProjectedAccountCannotSend(t *testing.T) {
	sourceDir, replicaDir := t.TempDir(), t.TempDir()
	// Core uses its cache for process-wide temporary files.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	open := func(dir string) *Core {
		t.Helper()
		core, err := New(Config{DataDir: dir, LogLevel: "warn"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(core.Shutdown)
		return core
	}
	call := func(core *Core, method string, params map[string]any) Response {
		t.Helper()
		req, err := json.Marshal(map[string]any{"method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		var response Response
		if err := json.Unmarshal(core.Call(req), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	source, replica := open(sourceDir), open(replicaDir)
	ctx := t.Context()
	const accountID = "imessage:fixture"
	if err := source.Store.UpsertAccount(ctx, &store.Account{ID: accountID, Kind: "chat", Network: "imessage", RemoteName: "Fixture account"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := source.Store.EnsureConversation(ctx, "fixture-room", accountID, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Store.SetConversationTitle(ctx, convID, "Fixture conversation"); err != nil {
		t.Fatal(err)
	}
	inserted, err := source.Store.InsertItem(ctx, &store.Item{
		AccountID: accountID, ConversationID: convID, NativeID: "fixture-message",
		Kind: "message", EventType: "m.room.message", TS: 1234, Summary: "synthetic text",
		Payload: json.RawMessage(`{"msgtype":"m.text","body":"synthetic text"}`),
	}, false)
	if err != nil || !inserted {
		t.Fatalf("insert fixture: %t, %v", inserted, err)
	}
	batch, err := source.Store.DeviceSyncExport(ctx, 0, 10)
	if err != nil || len(batch.Changes) != 1 {
		t.Fatalf("projection: %d changes, %v", len(batch.Changes), err)
	}
	if err := replica.Store.DeviceSyncApply(ctx, "fixture-peer", batch); err != nil {
		t.Fatal(err)
	}
	response := call(replica, "accounts.list", nil)
	body, err := json.Marshal(response.Result)
	if err != nil || !response.OK {
		t.Fatalf("accounts.list failed: %v, %v", response.Error, err)
	}
	var views []AccountView
	if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	var replicaID string
	for _, view := range views {
		if view.Account != nil && strings.HasPrefix(view.ID, "device-sync:") {
			replicaID = view.ID
			if view.CanReconnect || view.CanLogout || view.OutgoingSMTP || view.CanRemove {
				t.Fatal("projected account has provider actions")
			}
		}
	}
	if replicaID == "" {
		t.Fatal("projected account is missing from accounts.list")
	}
	var replicaConv int64
	if err := replica.Store.DB.QueryRowContext(ctx, "SELECT id FROM most_conversation WHERE account_id = ?", replicaID).Scan(&replicaConv); err != nil {
		t.Fatal(err)
	}
	response = call(replica, "channel.send", map[string]any{
		"conversation_id": replicaConv, "opened_account_id": replicaID, "text": "must not send",
	})
	if response.OK {
		t.Fatal("a projected conversation accepted a provider send")
	}
	var count int
	if err := replica.Store.DB.QueryRowContext(ctx, "SELECT count(*) FROM most_item WHERE account_id = ?", replicaID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("replica item count after denied send: %d, %v", count, err)
	}
}

func TestAccountsListAssociatesOnlyExactPairedProviderHistory(t *testing.T) {
	source, _ := newBareCore(t)
	replica, _ := newBareCore(t)
	ctx := t.Context()
	save := func(st *store.Store, network, principal string) string {
		t.Helper()
		id := network + ":" + principal
		if err := st.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: network,
			BridgeID: network, LoginID: principal, RemoteName: "Same fixture label", State: "CONNECTED"}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	pairedAccounts := []struct {
		network, principal string
		hasLocal           bool
	}{
		{"matrix", "@alex:example.org", true},
		{"matrix", "@alex:example.net", false},
		{"googlechat", "100000000000000000001", true},
		{"linkedin", "ACoAA-fixture", true},
		{"messenger", "120000000001", true},
		{"messenger", "120000000002", false},
		{"signal", "93c26ce7-f9f3-4432-acc6-e349c4b2e006", true},
		{"signal", "4f938d64-ecc7-4ab7-85c7-c75a96a3c6bb", false},
		{"signal", "pni_93c26ce7-f9f3-4432-acc6-e349c4b2e006", false},
		{"slack", "T01234567-U89ABCDEF", true},
		{"slack", "T11234567-U89ABCDEF", false},
		{"slack", "T01234567", false},
		{"x", "180000000000000001", true},
		{"x", "180000000000000002", false},
		{"x", "fixture_handle", false},
		{"gmessages", "phone-fixture", false},
	}
	wantLocal := make(map[string]int)
	wantUnmatched := 0
	for _, fixture := range pairedAccounts {
		id := save(source.Store, fixture.network, fixture.principal)
		if fixture.hasLocal {
			wantLocal[save(replica.Store, fixture.network, fixture.principal)] = 2
		} else {
			wantUnmatched += 2
		}
		conv, _, err := source.Store.EnsureConversation(ctx, "fixture-room/"+id, id, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if added, err := source.Store.InsertItem(ctx, &store.Item{AccountID: id, ConversationID: conv, NativeID: "fixture-item/" + id,
			Kind: "message", EventType: "m.room.message", TS: 1234, Summary: "Synthetic text",
			Payload: json.RawMessage(`{"msgtype":"m.text","body":"Synthetic text"}`)}, false); err != nil || !added {
			t.Fatalf("insert fixture: %t, %v", added, err)
		}
	}
	save(replica.Store, "matrix", "@other:example.net")
	// Matching input strings still need a canonical provider login. A Signal PNI or a Slack
	// workspace alone must stay separate even if both devices saved the same value.
	save(replica.Store, "signal", "pni_93c26ce7-f9f3-4432-acc6-e349c4b2e006")
	save(replica.Store, "slack", "T01234567")
	save(replica.Store, "x", "fixture_handle")
	// Google Messages uses a device login identifier, so equality alone isn't provider proof.
	save(replica.Store, "gmessages", "phone-fixture")
	batch, err := source.Store.DeviceSyncExport(ctx, 0, 16)
	if err != nil || len(batch.Changes) != len(pairedAccounts) {
		t.Fatalf("history projection: %d changes, %v", len(batch.Changes), err)
	}
	for _, change := range batch.Changes {
		if change.Removed {
			t.Fatal("history fixture became a tombstone")
		}
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range pairedAccounts {
		if strings.Contains(string(raw), fixture.principal) {
			t.Fatal("history stream gained an unscoped provider login")
		}
	}
	for _, peer := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		if err := replica.Store.DeviceSyncApply(ctx, peer, batch); err != nil {
			t.Fatal(err)
		}
	}
	var views []AccountView
	if err := json.Unmarshal(call(t, replica, "accounts.list", nil), &views); err != nil {
		t.Fatal(err)
	}
	unmatched := 0
	for _, view := range views {
		if view.PeerDeviceID == "" {
			continue
		}
		if view.CanReconnect || view.CanRemove || view.CanLogout || view.LoginID != "" {
			t.Fatal("paired history gained local provider controls or credentials")
		}
		if view.SameProviderAccountID == "" {
			unmatched++
			continue
		}
		if wantLocal[view.SameProviderAccountID] <= 0 {
			t.Fatal("unverified or repeated presentation match")
		}
		wantLocal[view.SameProviderAccountID]--
	}
	if unmatched != wantUnmatched {
		t.Fatalf("unmatched histories = %d, want %d", unmatched, wantUnmatched)
	}
	for _, pending := range wantLocal {
		if pending != 0 {
			t.Fatal("an exact provider account did not keep both paired sources")
		}
	}
	if err := replica.Store.SetPref(ctx, "", "profile.active", "fixture-other-profile"); err != nil {
		t.Fatal(err)
	}
	views = nil
	if err := json.Unmarshal(call(t, replica, "accounts.list", nil), &views); err != nil {
		t.Fatal(err)
	}
	for _, view := range views {
		if view.PeerDeviceID != "" {
			t.Fatal("paired history escaped its profile scope")
		}
	}
}

func TestAccountsListAssociatesOnlyUniqueGlobalImportedSetup(t *testing.T) {
	source, _ := newBareCore(t)
	replica, _ := newBareCore(t)
	ctx := t.Context()
	fixtures := []store.CurrentArchiveAccount{
		{SourceID: "googlechat:100000000000000000011", Network: "googlechat", Kind: "chat", ProviderID: "100000000000000000011", Label: "Same fixture label"},
		{SourceID: "instagram:170000000001", Network: "instagram", Kind: "chat", ProviderID: "170000000001", Label: "Same fixture label"},
		{SourceID: "linkedin:ACoAA-fixture", Network: "linkedin", Kind: "chat", ProviderID: "ACoAA-fixture", Label: "Same fixture label"},
		{SourceID: "steam:fixture", Network: "steam", Kind: "chat", ProviderID: "", Label: "Same fixture label"},
	}
	localAccount := func(fixture store.CurrentArchiveAccount) *store.Account {
		return &store.Account{ID: fixture.SourceID, Kind: fixture.Kind, Network: fixture.Network,
			BridgeID: fixture.Network, LoginID: fixture.ProviderID, RemoteName: fixture.Label, State: "CONNECTED"}
	}
	for _, fixture := range fixtures {
		if err := source.Store.UpsertAccount(ctx, localAccount(fixture)); err != nil {
			t.Fatal(err)
		}
		conv, _, err := source.Store.EnsureConversation(ctx, "fixture-room/"+fixture.SourceID, fixture.SourceID, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if added, err := source.Store.InsertItem(ctx, &store.Item{AccountID: fixture.SourceID, ConversationID: conv, NativeID: "fixture-item/" + fixture.SourceID,
			Kind: "message", EventType: "m.room.message", TS: 1234, Summary: "Synthetic text",
			Payload: json.RawMessage(`{"msgtype":"m.text","body":"Synthetic text"}`)}, false); err != nil || !added {
			t.Fatalf("insert fixture: %t, %v", added, err)
		}
	}
	importAccounts := func(id, profile string, accounts ...store.CurrentArchiveAccount) {
		t.Helper()
		archive := store.CurrentArchiveImport{ID: strings.Repeat(id, 64), Transfer: true, Accounts: func(yield func(store.CurrentArchiveAccount, error) bool) {
			for _, account := range accounts {
				if !yield(account, nil) {
					return
				}
			}
		}}
		if _, err := replica.Store.ApplyCurrentArchive(ctx, profile, archive); err != nil {
			t.Fatal(err)
		}
	}
	importAccounts("a", store.GlobalProfile, fixtures...)
	batch, err := source.Store.DeviceSyncExport(ctx, 0, 16)
	if err != nil || len(batch.Changes) != len(fixtures) {
		t.Fatalf("history projection: %d changes, %v", len(batch.Changes), err)
	}
	for _, peer := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		if err := replica.Store.DeviceSyncApply(ctx, peer, batch); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantImported map[string]bool, wantLocal *store.Account) {
		t.Helper()
		var views []AccountView
		if err := json.Unmarshal(call(t, replica, "accounts.list", nil), &views); err != nil {
			t.Fatal(err)
		}
		archives := make(map[string]AccountView)
		for _, view := range views {
			if view.ImportedPlaceholder {
				archives[view.ID] = view
				if view.LoginID != "" || view.CanReconnect || view.State != "needs_sign_in" {
					t.Fatal("imported setup acquired a provider login")
				}
			}
		}
		peerCounts := make(map[string]int)
		for _, view := range views {
			if view.PeerDeviceID == "" {
				continue
			}
			peerCounts[view.Network]++
			if view.CanReconnect || view.CanRemove || view.CanLogout || view.LoginID != "" {
				t.Fatal("paired source gained provider actions or credentials")
			}
			if wantImported[view.Network] {
				if archive, ok := archives[view.SameImportedAccountID]; !ok || archive.Network != view.Network || view.SameProviderAccountID != "" {
					t.Fatalf("missing exact imported setup association for %s", view.Network)
				}
			} else if view.SameImportedAccountID != "" {
				t.Fatalf("unexpected imported setup association for %s", view.Network)
			}
			if wantLocal != nil && wantLocal.Network == view.Network {
				if view.SameProviderAccountID != wantLocal.ID {
					t.Fatalf("expected the local login to take priority for %s", view.Network)
				}
			} else if view.SameProviderAccountID != "" {
				t.Fatalf("imported description became a provider login for %s", view.Network)
			}
		}
		for _, fixture := range fixtures {
			if peerCounts[fixture.Network] != 2 {
				t.Fatalf("lost a history source for %s", fixture.Network)
			}
		}
	}
	check(map[string]bool{"googlechat": true, "instagram": true, "linkedin": true}, nil)
	// Another Global archive claiming the same source makes the setup association ambiguous.
	importAccounts("b", store.GlobalProfile, fixtures[1])
	// A custom-profile import is visible in Everything but cannot anchor Global peer history.
	profile, err := replica.Store.CreateProfile(ctx, "Archive fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	importAccounts("c", profile.ID, fixtures[0])
	if err := replica.Store.SetPref(ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	active := localAccount(fixtures[2])
	if err := replica.Store.UpsertAccount(ctx, active); err != nil {
		t.Fatal(err)
	}
	check(map[string]bool{"googlechat": true}, active)
}
