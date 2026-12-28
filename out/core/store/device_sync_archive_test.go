package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDeviceSyncImportedSetupKeepsArchiveOriginSeparate(t *testing.T) {
	archive := ArchiveAccount{Account: Account{Network: "linkedin", Kind: "chat"}, ProfileID: GlobalProfile,
		sourceAccountID: "linkedin:ACoAA-fixture", providerID: "ACoAA-fixture"}
	peer := Account{Network: archive.Network, PeerDeviceID: strings.Repeat("a", 64), peerGeneration: strings.Repeat("b", 32)}
	peer.ID = deviceSyncProjectedAccountID(peer.PeerDeviceID, peer.peerGeneration, deviceSyncAccountKey(peer.peerGeneration, archive.sourceAccountID))
	if !peer.DeviceSyncHistoryForImportedSetup(archive) {
		t.Fatal("exact source descriptor did not match its generation key")
	}
	key := deviceSyncArchivePrefix + `["fixture-origin","linkedin","linkedin:ACoAA-fixture","ACoAA-fixture",""]`
	peer.ID = deviceSyncProjectedAccountID(peer.PeerDeviceID, peer.peerGeneration, deviceSyncAccountKey(peer.peerGeneration, key))
	if peer.DeviceSyncHistoryForImportedSetup(archive) {
		t.Fatal("an archive-origin key was treated as a provider source key")
	}
}

func TestDeviceSyncArchiveSummariesUpgradeReplayAndRemoval(t *testing.T) {
	ctx := t.Context()
	source, receiver := openTestAt(t, 70), openTest(t)
	const peer = "fixture-peer"
	const oldGeneration = "0123456789abcdef0123456789abcdef"
	base := deviceSyncArchiveFixture("a", "telegram:original-fixture", "fixture-room")
	base.Contacts = currentArchiveFixtureRows(CurrentArchiveContact{SourceID: 10, Name: "Private Fixture", Identities: []CurrentArchiveIdentity{
		{SourceID: 11, Network: "telegram", NativeID: "fixture-private", Name: "Private Fixture"},
	}})
	base.Members = currentArchiveFixtureRows(CurrentArchiveParticipant{ParentSourceID: 2, IdentitySourceID: 11})
	base.Conversations = currentArchiveFixtureRows(
		CurrentArchiveConversation{SourceID: 1, Network: "telegram", AccountID: "telegram:original-fixture", ProviderID: "fixture-provider",
			NativeID: "fixture-room", Kind: "group", Title: "Saved group"},
		CurrentArchiveConversation{SourceID: 2, Network: "telegram", AccountID: "telegram:original-fixture", ProviderID: "fixture-provider",
			NativeID: "fixture-private-room", Kind: "dm", Title: "Private fixture"})
	base.Items = currentArchiveFixtureRows(
		CurrentArchiveItem{SourceID: 1, ConversationSourceID: 1, NativeID: "fixture-first", Kind: "message", Summary: "Saved summary", SenderName: "Fixture Sender", Timestamp: 12},
		CurrentArchiveItem{SourceID: 2, ConversationSourceID: 1, NativeID: "fixture-second", Kind: "message", Summary: "Saved summary", Timestamp: 13, Outgoing: true},
		CurrentArchiveItem{SourceID: 3, ConversationSourceID: 1, NativeID: "fixture-missing", Kind: "message", Summary: "Attachment text", Timestamp: 14, AttachmentUnavailable: true},
		CurrentArchiveItem{SourceID: 4, ConversationSourceID: 1, NativeID: "fixture-retained", Kind: "message", Summary: "Deleted text", Timestamp: 15, Retained: true},
		CurrentArchiveItem{SourceID: 5, ConversationSourceID: 1, NativeID: "fixture-relation", Kind: "message", Summary: "Relation text", Timestamp: 16, RelationType: "edit", RelatesTo: "fixture-first"},
		CurrentArchiveItem{SourceID: 6, ConversationSourceID: 2, NativeID: "fixture-private-item", Kind: "message", Summary: "Private text", Timestamp: 17})
	if _, err := source.ApplyCurrentArchive(ctx, GlobalProfile, base); err != nil {
		t.Fatal(err)
	}
	if _, err := source.DB.ExecContext(ctx, `INSERT INTO most_person_mark(network,native_id,mark,ts)
		VALUES ('telegram','fixture-private','blocked',1)`); err != nil {
		t.Fatal(err)
	}
	profile, err := source.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		profile string
		archive CurrentArchiveImport
	}{
		{profile.ID, deviceSyncArchiveFixture("b", "telegram:private-fixture", "custom-profile-room")},
		{GlobalProfile, deviceSyncArchiveFixture("c", "device-sync:fixture-peer", "device-sync-chat/fixture")},
	} {
		if _, err := source.ApplyCurrentArchive(ctx, fixture.profile, fixture.archive); err != nil {
			t.Fatal(err)
		}
	}
	// A v70 stream had already walked these rows and had not admitted any of them to its journal.
	if _, err := source.DB.ExecContext(ctx, `INSERT INTO most_device_sync_stream(id,generation,snapshot_after,snapshot_through)
		SELECT 1,?,max(id),max(id) FROM most_item`, oldGeneration); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := source.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var integrity string
	if err := source.DB.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("archive upgrade integrity: %q, %v", integrity, err)
	}
	batch := deviceSyncPull(t, source, receiver, peer, 64)
	if batch.Generation != oldGeneration || batch.More || batch.Progress != "caught_up" {
		t.Fatalf("archive backfill replaced an existing stream: %+v", batch)
	}
	var received []DeviceSyncChange
	for _, change := range batch.Changes {
		if !change.Removed {
			received = append(received, change)
		}
	}
	if len(received) != 2 || received[0].AccountName != "Imported archive history" || received[0].Network != "telegram" ||
		received[0].Sender != "Fixture Sender" || received[0].Body != "Saved summary" || received[1].Body != "Saved summary" ||
		received[0].Account != received[1].Account || received[0].Item == received[1].Item || !received[1].FromMe {
		t.Fatalf("archive summary changed type, provenance or identity: %+v", received)
	}
	raw, err := json.Marshal(batch)
	if err != nil || strings.Contains(string(raw), "fixture-provider") || strings.Contains(string(raw), "telegram:original-fixture") ||
		strings.Contains(string(raw), "fixture-first") || strings.Contains(string(raw), "Private text") {
		t.Fatalf("the wire exposes source-only metadata: %v", err)
	}
	if err := receiver.DeviceSyncApply(ctx, peer, batch); err != nil {
		t.Fatal(err)
	}
	threads, err := receiver.ListThreads(ctx, HubFilter{ProfileID: GlobalProfile})
	if err != nil || len(threads) != 1 || !threads[0].ArchiveReadOnly {
		t.Fatalf("missing read-only archive sync thread: %+v, %v", threads, err)
	}
	rows, err := receiver.ChannelTimeline(ctx, threads[0].ConversationID, TimelineQuery{ArchiveProfile: GlobalProfile})
	if err != nil || len(rows) != 2 || rows[0].Summary != "Saved summary" || !rows[0].ArchiveReadOnly {
		t.Fatalf("archive replay duplicated or lost messages: %+v, %v", rows, err)
	}
	if echo, err := receiver.DeviceSyncExport(ctx, 0, 64); err != nil || len(echo.Changes) != 0 {
		t.Fatalf("receiver re-exported peer history: %+v, %v", echo, err)
	}
	if _, err := source.ApplyCurrentArchive(ctx, GlobalProfile, base); err != nil {
		t.Fatal(err)
	}
	if replay := deviceSyncPull(t, source, receiver, peer, 64); len(replay.Changes) != 0 {
		t.Fatalf("unchanged import journaled again: %+v", replay)
	}
	if _, err := source.DB.ExecContext(ctx, `DELETE FROM most_current_archive_item WHERE archive_id=? AND source_id=1`, base.ID); err != nil {
		t.Fatal(err)
	}
	removed := deviceSyncPull(t, source, receiver, peer, 64)
	if len(removed.Changes) != 1 || !removed.Changes[0].Removed || removed.Changes[0].Item != received[0].Item {
		t.Fatalf("source removal did not address its exact mirror item: %+v", removed)
	}
	rows, err = receiver.ChannelTimeline(ctx, threads[0].ConversationID, TimelineQuery{ArchiveProfile: GlobalProfile})
	if err != nil || len(rows) != 1 || !rows[0].FromMe {
		t.Fatalf("archive removal changed unrelated peer text: %+v, %v", rows, err)
	}
}

func TestDeviceSyncNewArchiveSummaryUsesExistingStream(t *testing.T) {
	ctx := t.Context()
	source, receiver := openTest(t), openTest(t)
	const peer = "fixture-peer"
	initial := deviceSyncPull(t, source, receiver, peer, 64)
	archive := deviceSyncArchiveFixture("a", "telegram:fixture", "fixture-room")
	if _, err := source.ApplyCurrentArchive(ctx, GlobalProfile, archive); err != nil {
		t.Fatal(err)
	}
	batch := deviceSyncPull(t, source, receiver, peer, 64)
	if batch.Generation != initial.Generation || len(batch.Changes) != 1 || batch.Changes[0].Removed {
		t.Fatalf("new archive did not join the existing stream: %+v", batch)
	}
}

func deviceSyncArchiveFixture(id, account, room string) CurrentArchiveImport {
	return CurrentArchiveImport{
		ID: strings.Repeat(id, 64), Transfer: true, Origin: "fixture-archive-origin",
		Conversations: currentArchiveFixtureRows(CurrentArchiveConversation{SourceID: 1, Network: "telegram", AccountID: account,
			ProviderID: "fixture-provider", NativeID: room, Kind: "group", Title: "Saved group"}),
		Items: currentArchiveFixtureRows(CurrentArchiveItem{SourceID: 1, ConversationSourceID: 1, NativeID: "fixture-row",
			Kind: "message", Summary: "Fixture summary", Timestamp: 10}),
	}
}
