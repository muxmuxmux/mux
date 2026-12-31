package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func deviceSyncMessage(t *testing.T, s *Store, account string, conv int64, id, body string, ts int64, relation, target string) {
	t.Helper()
	eventType := "m.room.message"
	if relation == "redaction" {
		eventType = "m.room.redaction"
	}
	payload, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": body, "metadata": "must stay local"})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.InsertItem(t.Context(), &Item{AccountID: account, ConversationID: conv, NativeID: id, Kind: "message",
		EventType: eventType, TS: ts, Summary: body, Payload: payload, RelationType: relation, RelatesTo: target}, false)
	if err != nil || !stored {
		t.Fatalf("InsertItem: %t, %v", stored, err)
	}
}

func deviceSyncChat(t *testing.T, s *Store, account, network, id, title string) int64 {
	t.Helper()
	ctx := t.Context()
	if err := s.UpsertAccount(ctx, &Account{ID: account, Kind: "chat", Network: network, BridgeID: "never send bridge",
		LoginID: "never send login", RemoteName: "My account"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, id, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConversationTitle(ctx, conv, title); err != nil {
		t.Fatal(err)
	}
	return conv
}

func deviceSyncPull(t *testing.T, from, to *Store, peer string, limit int) DeviceSyncBatch {
	t.Helper()
	ctx := t.Context()
	cursor, err := to.DeviceSyncCursor(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := from.DeviceSyncExport(ctx, cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	if err := to.DeviceSyncApply(ctx, peer, batch); err != nil {
		t.Fatal(err)
	}
	return batch
}

func TestDeviceSyncSparsePeriodicPullProjectsIMessage(t *testing.T) {
	for _, fixture := range []struct {
		name       string
		sparseRows int
		emptyPull  bool
	}{
		{"over_32k_in_one_pull", 32_769, false},
		{"over_budget_resumes_next_pull_with_archive", 65_536 + 32_769, true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			ctx := t.Context()
			from, to := openTest(t), openTest(t)
			const emailAccount = "fake-email"
			if err := from.UpsertAccount(ctx, &Account{ID: emailAccount, Kind: "email", Network: "imap"}); err != nil {
				t.Fatal(err)
			}
			email, _, err := from.EnsureConversation(ctx, "fixture-email", emailAccount, "dm")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := from.DB.ExecContext(ctx, `WITH RECURSIVE fixture(n) AS (
				VALUES(1) UNION ALL SELECT n+1 FROM fixture WHERE n<?
			)
			INSERT INTO most_item(account_id,conversation_id,kind,native_id,event_type,ts)
			SELECT ?,?,'message','fixture-mail-'||n,'m.room.message',n FROM fixture`, fixture.sparseRows, emailAccount, email); err != nil {
				t.Fatal(err)
			}
			const messagesAccount = "imessage:fixture"
			chat := deviceSyncChat(t, from, messagesAccount, "imessage", "test-chat", "Test chat")
			deviceSyncMessage(t, from, messagesAccount, chat, "fixture-message", "orchard", 3, "", "")
			want := 1
			if fixture.emptyPull {
				archive := deviceSyncArchiveFixture("a", "telegram:fixture", "fixture-room")
				if _, err := from.ApplyCurrentArchive(ctx, GlobalProfile, archive); err != nil {
					t.Fatal(err)
				}
				want++
			}

			const peer = "fixture-peer"
			const periodicPageLimit = 64
			if fixture.emptyPull {
				batch := deviceSyncPull(t, from, to, peer, periodicPageLimit)
				if batch.Cursor != 0 || batch.More || len(batch.Changes) != 0 || batch.Progress != "preparing" {
					t.Fatalf("expected an empty page with preparation pending: %+v", batch)
				}
				var scanned int
				if err := from.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_item
					WHERE id <= (SELECT snapshot_after FROM most_device_sync_stream)`).Scan(&scanned); err != nil || scanned != 65_536 {
					t.Fatalf("metadata rows scanned = %d, %v", scanned, err)
				}
			}
			batch := deviceSyncPull(t, from, to, peer, periodicPageLimit)
			if batch.Cursor != int64(want) || batch.More || len(batch.Changes) != want ||
				batch.Changes[0].Network != "imessage" || batch.Progress != "caught_up" {
				t.Fatalf("expected the final iMessage page: %+v", batch)
			}
			if fixture.emptyPull && batch.Changes[1].AccountName != "Imported archive history" {
				t.Fatalf("sparse scan skipped the following archive summary: %+v", batch)
			}
			threads, err := to.ListThreads(ctx, HubFilter{ProfileID: GlobalProfile})
			if err != nil || len(threads) != want {
				t.Fatalf("read-only receiver projection: %+v, %v", threads, err)
			}
			for _, thread := range threads {
				if !thread.ArchiveReadOnly {
					t.Fatalf("received history is writable: %+v", thread)
				}
				wantSummary := "Fixture summary"
				if thread.Title == "Test chat" {
					wantSummary = "orchard"
				}
				items, err := to.ChannelTimeline(ctx, thread.ConversationID, TimelineQuery{ArchiveProfile: GlobalProfile})
				if err != nil || len(items) != 1 || items[0].Summary != wantSummary {
					t.Fatalf("projected history: %+v, %v", items, err)
				}
			}
		})
	}
}

func TestDeviceSyncPendingJournalPrecedesSnapshotRescan(t *testing.T) {
	ctx := t.Context()
	from, to := openTest(t), openTest(t)
	const account = "imessage:fixture"
	const peer = "fixture-peer"
	chat := deviceSyncChat(t, from, account, "imessage", "test-chat", "Test chat")
	deviceSyncMessage(t, from, account, chat, "first", "orchard", 1, "", "")
	first := deviceSyncPull(t, from, to, peer, 1)
	deviceSyncMessage(t, from, account, chat, "second", "harbor", 2, "", "")
	if err := from.SetConversationTitle(ctx, chat, "Renamed chat"); err != nil {
		t.Fatal(err)
	}

	// An older peer can still read the genuine earlier sequence while a rescan is pending.
	earlier, err := from.DeviceSyncExport(ctx, 0, 1)
	if err != nil || earlier.Cursor != first.Cursor || len(earlier.Changes) != 1 || earlier.Changes[0].Body != "orchard" || !earlier.More {
		t.Fatalf("earlier sequence: %+v, %v", earlier, err)
	}
	pending := deviceSyncPull(t, from, to, peer, 1)
	if pending.Cursor != first.Cursor+1 || len(pending.Changes) != 1 || pending.Changes[0].Body != "harbor" || !pending.More {
		t.Fatalf("pending live sequence: %+v", pending)
	}
	rescan := deviceSyncPull(t, from, to, peer, 1)
	if rescan.Cursor <= pending.Cursor || len(rescan.Changes) != 1 || rescan.Changes[0].Item != first.Changes[0].Item ||
		rescan.Changes[0].ChatTitle != "Renamed chat" || rescan.Generation != first.Generation {
		t.Fatalf("rescan sequence: %+v", rescan)
	}
}

func TestDeviceSyncLegacyProjectionReconnectAndEdits(t *testing.T) {
	ctx := t.Context()
	from := openTestAt(t, 68)
	to := openTest(t)
	const account = "imessage:device"
	const room = "imessage/chat/device-local-identifier"
	conv := deviceSyncChat(t, from, account, "imessage", room, "Synthetic chat")
	deviceSyncMessage(t, from, account, conv, "known old one", "orchard", 11, "", "")
	deviceSyncMessage(t, from, account, conv, "known old two", "orchard", 12, "", "")
	for range 2 {
		if err := from.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	to.Hooks = Hooks{
		IdentityChanged:     func(_ int64) { t.Error("replication triggered an identity ingress hook") },
		ConversationChanged: func(_ int64) { t.Error("replication triggered a conversation ingress hook") },
	}

	first := deviceSyncPull(t, from, to, "first-peer", 1)
	if len(first.Changes) != 1 || !first.More || first.Cursor <= 0 || first.Changes[0].Body != "orchard" {
		t.Fatalf("initial page: %+v", first)
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"must stay local", "never send login", "never send bridge", account, room, "known old"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("wire contained forbidden field %s", secret)
		}
	}

	// Reconnect with a stale acknowledgement after a new arrival, then resume from the same
	// receiver Store under a new wrapper. A content duplicate with a different ID stays distinct.
	deviceSyncMessage(t, from, account, conv, "live item", "harbor", 13, "", "")
	if err := to.DeviceSyncApply(ctx, "first-peer", first); err != nil {
		t.Fatal(err)
	}
	reopened := New(to.DB)
	reopened.fts5 = to.fts5
	if got, err := reopened.DeviceSyncCursor(ctx, "first-peer"); err != nil || got != first.Cursor {
		t.Fatalf("reopened cursor = %d, %v", got, err)
	}
	for range 3 {
		deviceSyncPull(t, from, reopened, "first-peer", 1)
	}
	rows, err := to.ListThreads(ctx, HubFilter{ProfileID: GlobalProfile})
	if err != nil || len(rows) != 1 || !rows[0].ArchiveReadOnly {
		t.Fatalf("read-only hub projection: %+v, %v", rows, err)
	}
	id := rows[0].ConversationID
	items, err := to.ChannelTimeline(ctx, id, TimelineQuery{ArchiveProfile: GlobalProfile})
	if err != nil || len(items) != 3 || items[0].Summary != "orchard" || items[1].Summary != "orchard" ||
		items[0].ID == items[1].ID || items[2].Summary != "harbor" || !items[0].ArchiveReadOnly {
		t.Fatalf("deduplicated normal timeline: %+v, %v", items, err)
	}
	if err := to.DeviceSyncSetPeerState(ctx, "first-peer", "Test Mac", true); err != nil {
		t.Fatal(err)
	}
	inventory, err := to.ListDeviceSyncAccounts(ctx)
	if err != nil || len(inventory) != 1 || inventory[0].PeerDeviceName != "Test Mac" || inventory[0].State != "CONNECTED" {
		t.Fatalf("inventory: %+v, %v", inventory, err)
	}
	if err := to.DeviceSyncSetPeerState(ctx, "first-peer", "Test Mac", false); err != nil {
		t.Fatal(err)
	}
	inventory, err = to.ListDeviceSyncAccounts(ctx)
	if err != nil || len(inventory) != 1 || inventory[0].State != "DISCONNECTED" {
		t.Fatalf("disconnected inventory: %+v, %v", inventory, err)
	}
	if direct, err := to.GetAccount(ctx, inventory[0].ID); err != nil || direct != nil {
		t.Fatalf("peer history is routable as local account: %+v, %v", direct, err)
	}
	if values, err := to.ListAccounts(ctx); err != nil || len(values) != 0 {
		t.Fatalf("peer history is a local account: %+v, %v", values, err)
	}
	if custom, err := to.ChannelTimeline(ctx, id, TimelineQuery{ArchiveProfile: "another-profile"}); err != nil || len(custom) != 0 {
		t.Fatalf("peer history appeared outside Global: %+v, %v", custom, err)
	}
	if echo, err := to.DeviceSyncExport(ctx, 0, 64); err != nil || len(echo.Changes) != 0 {
		t.Fatalf("peer history re-exported: %+v, %v", echo, err)
	}

	deviceSyncMessage(t, from, account, conv, "one edit", "riverbank", 20, "edit", "known old one")
	deviceSyncPull(t, from, to, "first-peer", 64)
	if hits, err := to.SearchItems(ctx, ItemSearch{Query: "riverbank", Best: 10}); err != nil || len(hits) != 1 {
		t.Fatalf("edited message missing from FTS: %+v, %v", hits, err)
	}
	deviceSyncMessage(t, from, account, conv, "one redaction", "", 21, "redaction", "known old one")
	deviceSyncPull(t, from, to, "first-peer", 64)
	if hits, err := to.SearchItems(ctx, ItemSearch{Query: "riverbank", Best: 10}); err != nil || len(hits) != 0 {
		t.Fatalf("deleted message remained in FTS: %+v, %v", hits, err)
	}
	if items, err := to.ChannelTimeline(ctx, id, TimelineQuery{ArchiveProfile: GlobalProfile}); err != nil ||
		len(items) != 2 || items[0].Summary != "orchard" || items[1].Summary != "harbor" {
		t.Fatalf("redaction removed unrelated message: %+v, %v", items, err)
	}
}

func TestDeviceSyncPeerStateCoalescesIdleUpdates(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	const peer = "fixture-peer"
	const generation = "00000000000000000000000000000001"
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_device_sync_peer(id,generation,cursor,name,last_contact)
		VALUES (?,?,17,'Test Mac',8)`, peer, generation); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE test_peer_updates (peer_id TEXT);
		CREATE TRIGGER test_peer_update AFTER UPDATE ON most_device_sync_peer BEGIN
			INSERT INTO test_peer_updates VALUES (new.id);
		END`); err != nil {
		t.Fatal(err)
	}
	update := func(name string, connected bool, wantUpdates int) {
		t.Helper()
		if err := s.DeviceSyncSetPeerState(ctx, peer, name, connected); err != nil {
			t.Fatal(err)
		}
		var savedName, savedGeneration string
		var contact, cursor int64
		var updates int
		if err := s.DB.QueryRowContext(ctx, `SELECT name,last_contact,generation,cursor,
			(SELECT count(*) FROM test_peer_updates WHERE peer_id=?) FROM most_device_sync_peer WHERE id=?`, peer, peer).
			Scan(&savedName, &contact, &savedGeneration, &cursor, &updates); err != nil {
			t.Fatal(err)
		}
		if savedName != name || (connected && contact <= 8) || (!connected && contact != 0) ||
			savedGeneration != generation || cursor != 17 || updates != wantUpdates {
			t.Fatalf("peer state = (%q, %d, %q, %d, %d updates)", savedName, contact, savedGeneration, cursor, updates)
		}
	}
	update("Renamed Mac", true, 1)
	update("Renamed Mac", false, 2)
	update("Renamed Mac", false, 2)
	update("Another name", false, 3)
	update("Another name", false, 3)
	update("Another name", true, 4)
}

func TestDeviceSyncFiltersSourcesAndUsesScopedTombstones(t *testing.T) {
	ctx := t.Context()
	from, to := openTest(t), openTest(t)
	const account = "imessage:device"
	allowed := deviceSyncChat(t, from, account, "imessage", "allowed", "Synthetic chat")
	restricted := deviceSyncChat(t, from, account, "imessage", "restricted", "Secret chat")
	blocked := deviceSyncChat(t, from, account, "imessage", "blocked", "Blocked chat")
	request := deviceSyncChat(t, from, account, "imessage", "pending", "Request")
	private := deviceSyncChat(t, from, "muxai:assistant", "muxai", "private", "Private assistant")
	work, err := from.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = from.AssignThread(ctx, ConversationThreadID(restricted), work.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = from.DB.Exec(`INSERT INTO most_request_chat(conversation_id) VALUES (?)`, request); err != nil {
		t.Fatal(err)
	}
	identity, _, err := from.EnsureIdentity(ctx, "imessage", "synthetic-blocked-participant", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = from.AddConversationIdentity(ctx, blocked, identity); err != nil {
		t.Fatal(err)
	}
	if _, err = from.DB.Exec(`INSERT INTO most_person_mark(network,native_id,mark,ts)
		VALUES ('imessage','synthetic-blocked-participant','blocked',1)`); err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, from, account, allowed, "normal", "public history", 20, "", "")
	deviceSyncMessage(t, from, account, allowed, "file", "Attachments: /private/synthetic/path", 21, "", "")
	deviceSyncMessage(t, from, account, allowed, "large", strings.Repeat("z", deviceSyncBodyLimit+1), 22, "", "")
	deviceSyncMessage(t, from, account, restricted, "work", "private profile", 23, "", "")
	deviceSyncMessage(t, from, account, blocked, "hidden", "private blocked", 24, "", "")
	deviceSyncMessage(t, from, account, request, "request", "private request", 25, "", "")
	deviceSyncMessage(t, from, "muxai:assistant", private, "private", "private assistant", 26, "", "")
	initial := deviceSyncPull(t, from, to, "source-A", 64)
	var actual []string
	for _, c := range initial.Changes {
		if !c.Removed {
			actual = append(actual, c.Body)
		}
	}
	if !reflect.DeepEqual(actual, []string{"public history"}) {
		t.Fatalf("exported content: %v", actual)
	}
	if err = from.AssignThread(ctx, ConversationThreadID(allowed), work.ID); err != nil {
		t.Fatal(err)
	}
	page := deviceSyncPull(t, from, to, "source-A", 64)
	if len(page.Changes) == 0 {
		t.Fatal("profile restriction did not invalidate existing peer copy")
	}
	for _, change := range page.Changes {
		if !change.Removed {
			t.Errorf("restricted item sent with body: %v", change)
		}
	}
	if visible, err := to.ListHub(ctx, 10, false); err != nil || len(visible) != 0 {
		t.Fatalf("restricted projection still visible: %+v, %v", visible, err)
	}

	// Replaying a genuine peer page under another peer's identity creates a separate
	// projection. That other peer cannot remove the first source's records.
	if err := to.DeviceSyncApply(ctx, "source-B", initial); err != nil {
		t.Fatal(err)
	}
	live, err := to.ListHub(ctx, 10, false)
	if err != nil || len(live) != 1 {
		t.Fatalf("independent projection: %+v, %v", live, err)
	}
	retry := page
	retry.Generation = strings.Repeat("a", 32)
	if err := to.DeviceSyncApply(ctx, "source-B", retry); !errors.Is(err, ErrDeviceSyncCursor) {
		t.Fatalf("generation replacement was accepted: %v", err)
	}
	if err := to.DeviceSyncApply(ctx, "source-B", page); err != nil {
		t.Fatal(err)
	}
	if direct, err := from.ListHub(ctx, 10, false); err != nil || len(direct) < 1 {
		t.Fatalf("source data was affected: %+v, %v", direct, err)
	}
}

func TestDeviceSyncInvalidBatchDoesNotAdvanceCursor(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	change := DeviceSyncChange{Sequence: 1, Account: strings.Repeat("a", 64), Chat: strings.Repeat("b", 64),
		Item: strings.Repeat("c", 64), Network: "imessage", ChatKind: "dm", Body: "hello", Timestamp: 12}
	for _, batch := range []DeviceSyncBatch{
		{Generation: strings.Repeat("a", 32), After: 1, Cursor: 1},
		{Generation: strings.Repeat("a", 32), After: 0, Cursor: 2, Changes: []DeviceSyncChange{change, change}},
		{Generation: strings.Repeat("a", 32), After: 0, Cursor: 2, Changes: []DeviceSyncChange{change}},
	} {
		if err := st.DeviceSyncApply(ctx, "fixture", batch); !errors.Is(err, ErrDeviceSyncCursor) {
			t.Fatalf("invalid batch was accepted: %v", err)
		}
	}
	if cursor, err := st.DeviceSyncCursor(ctx, "fixture"); err != nil || cursor != 0 {
		t.Fatalf("invalid batch moved cursor to %d: %v", cursor, err)
	}
	if accounts, err := st.ListDeviceSyncAccounts(ctx); err != nil || len(accounts) != 0 {
		t.Fatalf("invalid batch created accounts: %+v, %v", accounts, err)
	}
}

func TestInboxPrefersExactLocalChatOverPairedHistory(t *testing.T) {
	ctx := t.Context()
	sender, receiver := openTest(t), openTest(t)
	peer := strings.Repeat("a", 64)
	const account, room, otherRoom = "whatsapp:101", "!exact-room:example.com", "!different-room:example.com"
	copied := deviceSyncChat(t, sender, account, "whatsapp", room, "Alice")
	other := deviceSyncChat(t, sender, account, "whatsapp", otherRoom, "Alice")
	deviceSyncMessage(t, sender, account, copied, "$latest:example.com", "Same preview", 20, "", "")
	deviceSyncMessage(t, sender, account, other, "$unrelated:example.com", "Same preview", 20, "", "")
	batch := deviceSyncPull(t, sender, receiver, peer, 50)
	historyAccount := deviceSyncProjectedAccountID(peer, batch.Generation, deviceSyncAccountKey(batch.Generation, account))
	archivedNative := deviceSyncProjectedChatID(peer, batch.Generation, deviceSyncAccountKey(batch.Generation, account), deviceSyncChatKey(batch.Generation, account, room))
	archivedID, _, err := receiver.ConversationIDByNativeID(ctx, archivedNative)
	if err != nil || archivedID == 0 {
		t.Fatalf("copied conversation wasn't saved: %d, %v", archivedID, err)
	}
	if err := receiver.UpsertAccount(ctx, &Account{ID: account, Kind: "chat", Network: "whatsapp", BridgeID: "whatsapp", LoginID: "101"}); err != nil {
		t.Fatal(err)
	}
	live, _, err := receiver.EnsureConversation(ctx, room, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	person, err := receiver.DB.ExecContext(ctx, `INSERT INTO most_person(display_name) VALUES ('Alice')`)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := person.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.SetConversationThread(ctx, live, "person", &pid); err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, receiver, account, live, "$tie:example.com", "Same preview", 20, "", "")

	read := func(filter HubFilter) []*Thread {
		t.Helper()
		rows, err := receiver.ListThreads(ctx, filter)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := read(HubFilter{ProfileID: GlobalProfile}); len(rows) != 3 {
		t.Fatalf("matching titles, previews and timestamps must not hide history still missing locally: %+v", rows)
	}
	deviceSyncMessage(t, receiver, account, live, "$latest:example.com", "Same preview", 20, "", "")
	deviceSyncMessage(t, receiver, account, live, "$next-local:example.com", "Local activity", 30, "", "")

	page := read(HubFilter{ProfileID: GlobalProfile, Limit: 1})
	if len(page) != 1 || page[0].ID != PersonThreadID(pid) || !sameIDs(page[0].ConversationIDs, live) {
		t.Fatalf("expected canonical person first, got %+v", page)
	}
	cursor := page[0].HubCursor(true)
	tail := read(HubFilter{ProfileID: GlobalProfile, Limit: 1, PageAfter: &cursor})
	if len(tail) != 1 || !tail[0].ArchiveReadOnly || tail[0].ConversationID == archivedID {
		t.Fatalf("different chat with the same name and text must stay visible, got %+v", tail)
	}
	afterTail := tail[0].HubCursor(true)
	if rows := read(HubFilter{ProfileID: GlobalProfile, PageAfter: &afterTail}); len(rows) != 0 {
		t.Fatalf("unexpected duplicate on a later page: %+v", rows)
	}
	if rows := read(HubFilter{ProfileID: GlobalProfile, AccountIDs: []string{historyAccount}}); len(rows) != 2 {
		t.Fatalf("paired account should retain its conversations: %+v", rows)
	}
	if rows := read(HubFilter{ProfileID: GlobalProfile, SearchTitles: true}); len(rows) != 3 {
		t.Fatalf("search should retain exact source results: %+v", rows)
	}
	items, err := receiver.ChannelTimeline(ctx, archivedID, TimelineQuery{ArchiveProfile: GlobalProfile})
	if err != nil || len(items) != 1 || !items[0].ArchiveReadOnly || items[0].Summary != "Same preview" {
		t.Fatalf("paired source history changed: %+v, %v", items, err)
	}

	private, err := receiver.CreateProfile(ctx, "Only local account", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.SetAccountMember(ctx, private.ID, account, true); err != nil {
		t.Fatal(err)
	}
	if rows := read(HubFilter{ProfileID: GlobalProfile}); len(rows) != 2 || !rows[0].ArchiveReadOnly || !rows[1].ArchiveReadOnly {
		t.Fatalf("a live match in another profile should not hide the visible history: %+v", rows)
	}
}
