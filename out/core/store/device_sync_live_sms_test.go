package store

import (
	"errors"
	"strconv"
	"testing"
)

func TestDeviceSyncNativeSMSMigrationAppendsToTheSavedStream(t *testing.T) {
	ctx := t.Context()
	phone := openTestAt(t, 76)
	const account = "androidsms:device"
	const generation = "0123456789abcdef0123456789abcdef"
	if _, err := phone.DB.ExecContext(ctx, `INSERT INTO most_device_sync_stream(id,generation,snapshot_through)
		VALUES (1,?,0)`, generation); err != nil {
		t.Fatal(err)
	}
	if err := phone.UpsertAccount(ctx, &Account{ID: account, Network: "androidsms", Kind: "sms"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := phone.EnsureConversation(ctx, "fixture-migrated-chat", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, phone, account, chat, "fixture-existing", "Previously stored text", 42, "", "")
	for range 2 {
		if err := phone.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		batch, err := phone.DeviceSyncExport(ctx, 0, 64)
		if err != nil || batch.Generation != generation || len(batch.Changes) != 1 ||
			batch.Cursor != 1 || batch.Changes[0].Network != "androidsms" {
			t.Fatalf("saved stream lost or repeated a native row: generation matches=%t changes=%d cursor=%d error=%v",
				batch.Generation == generation, len(batch.Changes), batch.Cursor, err)
		}
	}
}

func TestDeviceSyncLiveNativeSMSProjectsAheadOfHistory(t *testing.T) {
	ctx := t.Context()
	phone, mac := openTest(t), openTest(t)
	const account = "androidsms:device"
	chat := deviceSyncChat(t, phone, "telegram:fixture", "telegram", "older-chat", "Older chat")
	for i := int64(1); i <= 140; i++ {
		deviceSyncMessage(t, phone, "telegram:fixture", chat, "older-"+strconv.FormatInt(i, 10), "Old message", i, "", "")
	}
	if first, err := phone.DeviceSyncExport(ctx, 0, 1); err != nil || !first.More {
		t.Fatalf("backlog not prepared: more=%t error=%v", first.More, err)
	}
	if err := phone.UpsertAccount(ctx, &Account{ID: account, Network: "androidsms", Kind: "sms"}); err != nil {
		t.Fatal(err)
	}
	sms, _, err := phone.EnsureConversation(ctx, "fixture-native-sms", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, phone, account, sms, "fixture-new", "A new text", 201, "", "")
	msg, err := phone.ItemByNativeID(ctx, "fixture-new")
	if err != nil || msg == nil {
		t.Fatal("native SMS missing")
	}
	gen, change, err := phone.DeviceSyncExportLiveSMS(ctx, msg.ID)
	if err != nil || gen == "" || change.Network != "androidsms" {
		t.Fatalf("live native SMS was unavailable: %v", err)
	}
	result, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", gen, change, 201, 0, false)
	if err != nil || !result.Inserted || result.ItemID == 0 || result.CodeReady {
		t.Fatalf("live arrival did not commit once: %+v %v", result, err)
	}
	if cursor, err := mac.DeviceSyncCursor(ctx, "phone"); cursor != 0 || err != nil {
		t.Fatalf("live arrival moved history cursor: %d %v", cursor, err)
	}
	// A protected arrival can corroborate an item already committed by the faster, ordinary path.
	proof, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", gen, change, 202, 0, true)
	if err != nil || proof.Inserted || proof.ItemID != result.ItemID || !proof.CodeReady {
		t.Fatalf("arrival proof did not bind the existing item: %+v %v", proof, err)
	}
	if repeated, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", gen, change, 203, 0, true); err != nil || repeated.ItemID != 0 {
		t.Fatalf("a repeated receipt was accepted: %+v %v", repeated, err)
	}
	for range 6 {
		deviceSyncPull(t, phone, mac, "phone", 64)
	}
	_, _, native := deviceSyncProjectionIDs("phone", gen, change)
	item, err := mac.ItemByNativeID(ctx, native)
	if err != nil || item == nil || item.ID != result.ItemID {
		t.Fatalf("history did not reuse the live projection: %v", err)
	}
	if err := phone.DeleteItem(ctx, msg.ID); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		deviceSyncPull(t, phone, mac, "phone", 64)
	}
	if item, err = mac.ItemByNativeID(ctx, native); err != nil || item != nil {
		t.Fatal("ordinary history did not remove the live projection")
	}
	if stale, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", gen, change, 204, 0, true); err != nil || stale.ItemID != 0 {
		t.Fatalf("late arrival resurrected a removed item: %+v %v", stale, err)
	}
	if _, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", "00000000000000000000000000000000", change, 205, 0, false); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("new stream generation was accepted: %v", err)
	}
}

func TestDeviceSyncLiveBeforeOlderHistoryDoesNotReplaceNewProjection(t *testing.T) {
	mac := openTest(t)
	ctx := t.Context()
	const generation = "0123456789abcdef0123456789abcdef"
	newText := DeviceSyncChange{Sequence: 4, Account: deviceSyncHash("account"), Chat: deviceSyncHash("chat"),
		Item: deviceSyncHash("item"), Network: "gmessages", ChatKind: "dm", Body: "Latest fixture", Timestamp: 100}
	got, err := mac.DeviceSyncApplyLiveSMS(ctx, "phone", generation, newText, 100, 0, true)
	if err != nil || got.ItemID == 0 {
		t.Fatalf("initial live projection missing: %v", err)
	}
	old := newText
	old.Sequence, old.Body = 2, "Earlier fixture"
	if err = mac.DeviceSyncApply(ctx, "phone", DeviceSyncBatch{Generation: generation, Cursor: 2, Changes: []DeviceSyncChange{old}}); err != nil {
		t.Fatal(err)
	}
	item, err := mac.GetItem(ctx, got.ItemID)
	if err != nil || item == nil || item.Summary != newText.Body {
		t.Fatal("older history replaced the live text")
	}
}
