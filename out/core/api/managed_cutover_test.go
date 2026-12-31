package api

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"maunium.net/go/mautrix/bridgev2/status"

	"most/core/store"
)

func TestManagedCutoverNeedsCurrentProcessAccounts(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := context.Background()
	c.managedCutoverRecovery.Store(cutoverRecoveryClean)
	add := func(a *store.Account) {
		t.Helper()
		if err := c.Store.UpsertAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	bridge := &store.Account{ID: "slack:sample", Kind: "chat", Network: "slack", BridgeID: "slack", LoginID: "sample", State: "CONNECTED"}
	mail := &store.Account{ID: "gmail:example", Kind: "email", Network: "gmail", LoginID: "alice@example.com", State: "CONNECTED"}
	add(bridge)
	add(mail)
	key := bytes.Repeat([]byte{1}, 32)
	if _, err := c.sampleManagedCutover(ctx, key); !errors.Is(err, errManagedCutoverUnavailable) {
		t.Fatalf("persisted CONNECTED states before the new process were trusted: %v", err)
	}
	c.keeper.onState(bridge.ID, string(status.StateConnected))
	c.noteConnected(mail.ID, true)
	baseline, err := c.sampleManagedCutover(ctx, key)
	if err != nil || len(baseline.ConnectedBridges) != 1 || len(baseline.ConnectedMail) != 1 || baseline.Store <= 0 || baseline.Graph <= 0 {
		t.Fatalf("expected current schema and exact connectors: %v", err)
	}
	changed, err := c.sampleManagedCutover(ctx, bytes.Repeat([]byte{2}, 32))
	if err != nil || changed.Configured == baseline.Configured || changed.ConnectedMail[0] == baseline.ConnectedMail[0] {
		t.Fatalf("identifiers did not change with the operation key: %v", err)
	}
	offline := &store.Account{ID: "slack:other", Kind: "chat", Network: "slack", BridgeID: "slack", LoginID: "other", State: "BAD_CREDENTIALS"}
	add(offline)
	c.keeper.onState(offline.ID, string(status.StateBadCredentials))
	changed, err = c.sampleManagedCutover(ctx, key)
	if err != nil || changed.Configured == baseline.Configured || len(changed.BridgeFaults) != 1 || len(changed.ConnectedBridges) != 1 {
		t.Fatalf("a changed configured account set or current bridge fault was missed: %v", err)
	}
	c.noteConnected(mail.ID, false)
	if _, err = c.sampleManagedCutover(ctx, key); !errors.Is(err, errManagedCutoverUnavailable) {
		t.Fatalf("missing connected mail did not hold the managed route: %v", err)
	}
}
