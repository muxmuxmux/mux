package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Matching a Blast reply, discarding a failed Blast route, recovering interrupted chat sends,
// reading who has seen a chat, following a live location, keeping a deleted message's text,
// exporting a message to a paired device and the other lookups below reach the item table through
// an index of the rows they want, and a chat's or a person's identities through their links. None
// reads every item, every item of an account, of a sender or of a conversation's whole history to
// find one message's relations, or every identity of a network: the store keeps no table
// statistics, so SQLite picks between equally ranked indexes by their order alone.
func TestBlastSendAndSeenLookupsUseIndexes(t *testing.T) {
	ctx := context.Background()
	rec := &planRecorder{dsn: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(rec)
	t.Cleanup(func() { db.Close() })
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	account := &Account{ID: "telegram:12345", Network: "telegram", Kind: "chat", BridgeID: "telegram", LoginID: "12345"}
	if err := s.UpsertAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	const room = "!fixture:most.local"
	conv, _, err := s.EnsureConversation(ctx, room, account.ID, "group")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.SaveBlastGroup(ctx, 0, 0, "Fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	route := &BroadcastRecipient{ConversationID: conv, Network: account.Network, Text: "Fixture",
		FrozenAccountID: account.ID, FrozenConversationNativeID: room}
	dispatch, err := s.CreateSavedBlast(ctx, "Fixture", []*BroadcastRecipient{route}, group, 1, "review")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.GetBroadcast(ctx, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	recipient := b.Recipients[0].ID
	if claimed, err := s.MarkRecipientSending(ctx, recipient); err != nil || !claimed {
		t.Fatalf("claim = %t, %v", claimed, err)
	}
	if _, err := s.InsertItem(WithBlastRecipient(ctx, recipient), &Item{Kind: "message", ConversationID: conv,
		AccountID: account.ID, NativeID: "$failed", FromMe: true, TS: 1000, SendStatus: "pending"}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSavedRecipient(ctx, recipient, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetItemSendStatus(ctx, "$failed", "failed", ""); err != nil {
		t.Fatal(err)
	}

	// A live location from Alice, a text message to delete, and a direct chat a paired device reads.
	alice, _, err := s.EnsureIdentity(ctx, "telegram", "alice", "@telegram_alice:most.local")
	if err != nil {
		t.Fatal(err)
	}
	live := &Item{AccountID: account.ID, ConversationID: conv, Kind: "message", NativeID: "$live", EventType: "m.room.message",
		TS: 2000, Summary: "Location", SenderIdentityID: &alice, Payload: json.RawMessage(
			`{"msgtype":"m.location","body":"Live Location","geo_uri":"geo:48.144,17.1078","org.matrix.msc3488.location":{"description":"Live Location"}}`)}
	text := &Item{AccountID: account.ID, ConversationID: conv, Kind: "message", NativeID: "$text", EventType: "m.room.message",
		TS: 2100, Summary: "A fictional note", Payload: json.RawMessage(`{"msgtype":"m.text","body":"A fictional note"}`)}
	for _, it := range []*Item{live, text} {
		if _, err := s.InsertItem(ctx, it, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetLiveLocation(ctx, "$live", LiveLocation{Lat: 48.145, Lng: 17.109, UpdatedTS: 2500}); err != nil {
		t.Fatal(err)
	}
	direct := deviceSyncChat(t, s, "signal:fixture", "signal", "!direct:most.local", "Alice")
	deviceSyncMessage(t, s, "signal:fixture", direct, "$synced", "A fictional message", 3000, "", "")
	pin, peer, scope := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	owner := AnalyzerOwnerBinding{AccountID: account.ID, ScopeID: scope, LocalPin: pin, PeerPin: peer, OwnerPin: pin, Epoch: 1}
	if err := s.StageAnalyzerOwner(ctx, owner, 1000); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateInitialAnalyzerOwner(ctx, owner, AnalyzerOwnerFence{ScopeID: scope, FencedPin: peer, NextOwnerPin: pin, Epoch: 1}, 1000); err != nil {
		t.Fatal(err)
	}
	rec.take()

	if _, err := s.BlastIncomingItems(ctx, 0, 0); err != nil {
		t.Fatal(err)
	}
	if removed, err := s.DiscardFailedReviewedRecipient(ctx, dispatch, recipient); err != nil || len(removed) != 1 {
		t.Fatalf("discard = %+v, %v", removed, err)
	}
	if _, err := s.RecoverInterruptedChatSends(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DirectSeen(ctx, []int64{conv}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GroupReadPositions(ctx, []int64{conv}, "@owner:most.local"); err != nil {
		t.Fatal(err)
	}
	if starts, err := s.LiveLocationStarts(ctx, 0); err != nil || len(starts) != 1 || starts[0].NativeID != "$live" ||
		starts[0].Live == nil || starts[0].Live.Lat != 48.145 {
		t.Fatalf("live starts = %+v, %v", starts, err)
	}
	if starts, err := s.LiveStartsFrom(ctx, account.ID, []int64{alice}, 0, 3000); err != nil || len(starts) != 1 || starts[0].NativeID != "$live" {
		t.Fatalf("matching live starts = %+v, %v", starts, err)
	}
	if _, err := s.HeldBlastCounts(ctx, 0, 5000, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CalendarDeliveryEstimates(ctx, "", 0, 5000, time.UnixMilli(5000), time.UTC, time.UTC); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DiscoveryCandidates(ctx, time.UnixMilli(5000)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DiscoveryPreference(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GitHubDiscussionParticipants(ctx, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FollowupTrackingCandidates(ctx, "", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReceiptBeforePost(ctx, &Conversation{ID: conv, AccountID: account.ID}, text); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutItemText(ctx, &ItemText{ItemID: text.ID, Kind: "translation", Lang: "en", Text: "Fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertItem(WithMessageDeletion(ctx, "", true, false, nil), &Item{AccountID: account.ID, ConversationID: conv,
		Kind: "message", NativeID: "$revoke", EventType: "m.room.redaction", RelationType: "redaction", RelatesTo: "$text", TS: 2200}, true); err != nil {
		t.Fatal(err)
	}
	if kept, err := s.RevealDeletedContent(ctx, conv, text.ID); err != nil || kept == nil || kept.Body != "A fictional note" {
		t.Fatalf("kept = %+v, %v", kept, err)
	}
	if batch, err := s.DeviceSyncExport(ctx, 0, 10); err != nil || len(batch.Changes) == 0 {
		t.Fatalf("export = %+v, %v", batch, err)
	}
	// The source is not one this device owns; the lookup still runs.
	_, _ = analyzerOwnershipSource(ctx, s.DB, GlobalProfile, AnalyzerRef{ItemID: text.ID, ConversationID: conv})

	// Each statement is named by a piece of its text, with a plan step it must never have besides
	// the ones no statement may have.
	never := map[string]string{
		"WITH lanes AS (": "",
		"JOIN most_blast_route route ON route.recipient_id = a.recipient_id": "",
		"UPDATE most_item SET send_status = 'uncertain'":                     "",
		"WITH readers AS (": "",
		"FROM most_group_read_position p JOIN most_conversation c": "",
		"JOIN most_item l ON it.native_id = l.relates_to":          "",
		"AND (CAST(it.payload AS TEXT) LIKE '%m.location%' OR":     "",
		"FROM most_blast_held_notice n":                            "",
		"LEFT JOIN most_item i ON i.native_id = f.item_native_id":  "SEARCH r USING INDEX most_item_conversation_ts_idx",
		"mail AS MATERIALIZED (":                                   "",
		"WITH numbers AS (":                                        "",
		"SELECT e.summary FROM most_item e":                        "SEARCH e USING INDEX most_item_conversation_ts_idx",
		"SELECT e.payload,e.blob_ref FROM most_item e":             "SEARCH e USING INDEX most_item_conversation_ts_idx",
		"FROM most_analyzer_owner_source p":                        "",
		"WITH authors AS MATERIALIZED (":                           "SEARCH d USING INDEX most_item_conversation_ts_idx",
		"SELECT min(p.id) FROM most_tracking t":                    "",
		"SELECT i.id, i.ts, i.native_id FROM most_item i":          "SEARCH d USING INDEX most_item_conversation_ts_idx",
		"INSERT INTO most_item_text":                               "SEARCH d USING INDEX most_item_conversation_ts_idx",
	}
	checked := map[string]bool{}
	raw, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, query := range rec.take() {
		named, banned := false, ""
		for marker, step := range never {
			if strings.Contains(query, marker) {
				checked[marker], named, banned = true, true, step
			}
		}
		if !named {
			continue
		}
		aliases := map[string]bool{"most_item": true}
		for _, m := range itemAlias.FindAllStringSubmatch(query, -1) {
			aliases[m[1]] = true
		}
		inputs := 0
		if err := raw.Raw(func(c any) error {
			stmt, err := c.(driver.Conn).Prepare("EXPLAIN QUERY PLAN " + query)
			if err != nil {
				return err
			}
			inputs = stmt.NumInput()
			return stmt.Close()
		}); err != nil {
			t.Fatalf("%v\n%s", err, query)
		}
		rows, err := raw.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, make([]any, inputs)...)
		if err != nil {
			t.Fatalf("%v\n%s", err, query)
		}
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			table, scans := strings.CutPrefix(detail, "SCAN ")
			table, _, _ = strings.Cut(table, " ")
			if scans && aliases[table] || strings.Contains(detail, "most_item_account_idx") ||
				strings.Contains(detail, "most_item_sender_idx") || strings.HasSuffix(detail, "most_identity_1 (network=?)") ||
				banned != "" && strings.Contains(detail, banned) {
				t.Errorf("%q in the plan of\n%s", detail, strings.Join(strings.Fields(query), " "))
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	for marker := range never {
		if !checked[marker] {
			t.Errorf("no statement with %q was checked", marker)
		}
	}
}
