package store

import (
	"errors"
	"strings"
	"testing"
)

func TestDeviceSyncAccountHistoryReconcilesWithoutMovingPeerCursor(t *testing.T) {
	ctx := t.Context()
	source, receiver := openTest(t), openTest(t)
	peer, scope := strings.Repeat("a", 64), strings.Repeat("b", 64)
	account := &Account{ID: "matrix:@alice:example.org", Kind: "chat", Network: "matrix", BridgeID: "matrix", LoginID: "@alice:example.org"}
	other := "matrix:@bob:example.org"
	room := deviceSyncChat(t, source, account.ID, account.Network, "scoped-room", "Scoped history")
	otherRoom := deviceSyncChat(t, source, other, account.Network, "other-room", "Other history")
	if err := source.UpsertAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, source, account.ID, room, "scoped-earlier", "Earlier text", 10, "", "")
	deviceSyncMessage(t, source, other, otherRoom, "other", "Other account", 11, "", "")
	deviceSyncMessage(t, source, account.ID, room, "scoped-later", "Later text", 12, "", "")
	before, err := source.DeviceSyncExport(ctx, 0, 64)
	if err != nil || len(before.Changes) != 3 {
		t.Fatalf("initial history = %+v, %v", before, err)
	}
	if _, err := source.DB.ExecContext(ctx, `DELETE FROM most_item WHERE native_id='scoped-earlier'`); err != nil {
		t.Fatal(err)
	}
	oldPage := before
	oldPage.Cursor, oldPage.Changes, oldPage.More = before.Changes[0].Sequence, before.Changes[:1], true

	count := func(summary string, want int) {
		t.Helper()
		var got int
		if err := receiver.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_item WHERE summary=?`, summary).Scan(&got); err != nil || got != want {
			t.Fatalf("projection count for %q = %d, want %d, %v", summary, got, want, err)
		}
	}
	pull := func(limit int, want int) DeviceSyncBatch {
		t.Helper()
		cursor, err := receiver.DeviceSyncAccountPosition(ctx, peer, account, scope)
		if err != nil {
			t.Fatal(err)
		}
		page, err := source.DeviceSyncExportAccount(ctx, account, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := receiver.DeviceSyncApplyAccount(ctx, peer, account, scope, page); err != nil || got != want {
			t.Fatalf("scoped apply count = %d, want %d: %v", got, want, err)
		}
		return page
	}
	first := pull(1, 1)
	if !first.More || first.Changes[0].Body != "Later text" {
		t.Fatalf("first scoped page = %+v", first)
	}
	last := pull(1, 1)
	if last.More || !last.Changes[0].Removed {
		t.Fatalf("final scoped page = %+v", last)
	}
	if got, err := receiver.DeviceSyncApplyAccount(ctx, peer, account, scope, first); err != nil || got != 0 {
		t.Fatalf("replayed scoped page = %d, %v", got, err)
	}
	if received, err := receiver.DeviceSyncCursor(ctx, peer); err != nil || received != 0 {
		t.Fatalf("scoped apply advanced peer cursor: %d, %v", received, err)
	}
	count("Other account", 0)
	count("Earlier text", 0)
	count("Later text", 1)

	// A previously fetched ordinary page arrives after a newer scoped tombstone.
	if err := receiver.DeviceSyncApply(ctx, peer, oldPage); err != nil {
		t.Fatal(err)
	}
	count("Earlier text", 0)
	deviceSyncPull(t, source, receiver, peer, 64)
	count("Other account", 1)
	count("Later text", 1)

	// A second replica runs the previous app after scoped catch-up. It can acknowledge a
	// genuine older ordinary page without moving the scope marker used by the newer app.
	receiver = openTest(t)
	pull(64, 2)
	tx, err := receiver.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDeviceSyncChange(ctx, tx, peer, oldPage.Generation, oldPage.Changes[0]); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_device_sync_peer SET cursor=? WHERE id=?`, oldPage.Cursor, peer); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	count("Earlier text", 1)
	pull(64, 2)
	count("Earlier text", 0)
	count("Later text", 1)
	count("Other account", 0)

	deviceSyncPull(t, source, receiver, peer, 64)
	count("Other account", 1)
	count("Earlier text", 0)
	count("Later text", 1)
	if _, err := receiver.DeviceSyncAccountPosition(ctx, peer, account, strings.Repeat("f", 64)); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("changed login namespace reused its cursor: %v", err)
	}

	wrongAccount := before
	wrongAccount.After, wrongAccount.Cursor, wrongAccount.Changes = before.Changes[0].Sequence, before.Changes[1].Sequence, before.Changes[1:2]
	if _, err := receiver.DeviceSyncApplyAccount(ctx, peer, account, scope, wrongAccount); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("different account accepted: %v", err)
	}
	if _, err := source.DeviceSyncExportAccount(ctx, account, DeviceSyncAccountCursor{Generation: strings.Repeat("7", 32)}, 1); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("old generation accepted: %v", err)
	}
	if _, err := source.DeviceSyncExportAccount(ctx, account, DeviceSyncAccountCursor{Generation: before.Generation, After: last.Cursor + 1}, 1); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("older source cursor accepted: %v", err)
	}
}

func TestDeviceSyncAccountHistoryCheckpointFailureRollsBackPage(t *testing.T) {
	ctx := t.Context()
	receiver := openTest(t)
	peer, scope := strings.Repeat("a", 64), strings.Repeat("b", 64)
	account := &Account{ID: "matrix:@alice:example.org", Kind: "chat", Network: "matrix", BridgeID: "matrix", LoginID: "@alice:example.org"}
	gen := strings.Repeat("c", 32)
	page := DeviceSyncBatch{Generation: gen, Cursor: 1, Changes: []DeviceSyncChange{{
		Sequence: 1, Account: deviceSyncAccountKey(gen, account.ID), Chat: strings.Repeat("d", 64), Item: strings.Repeat("e", 64),
		Network: "matrix", ChatKind: "dm", Body: "Fixture text", Timestamp: 4,
	}}}
	if _, err := receiver.DB.ExecContext(ctx, `CREATE TRIGGER reject_scoped_checkpoint BEFORE INSERT ON most_meta
		WHEN NEW.key LIKE 'devicesync.account.history:%' BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if n, err := receiver.DeviceSyncApplyAccount(ctx, peer, account, scope, page); err == nil || n != 0 {
		t.Fatalf("checkpoint failure acknowledged %d rows: %v", n, err)
	}
	var items int
	if err := receiver.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_item`).Scan(&items); err != nil || items != 0 {
		t.Fatalf("rolled-back page left %d rows: %v", items, err)
	}
	cursor, err := receiver.DeviceSyncAccountPosition(ctx, peer, account, scope)
	if err != nil || cursor != (DeviceSyncAccountCursor{}) {
		t.Fatalf("rolled-back scope cursor = %+v, %v", cursor, err)
	}
	if _, err := receiver.DB.ExecContext(ctx, `DROP TRIGGER reject_scoped_checkpoint`); err != nil {
		t.Fatal(err)
	}
	if n, err := receiver.DeviceSyncApplyAccount(ctx, peer, account, scope, page); err != nil || n != 1 {
		t.Fatalf("retry acknowledged %d rows: %v", n, err)
	}
}
