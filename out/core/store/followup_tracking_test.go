package store

import (
	"context"
	"testing"

	trk "most/core/tracking"
)

func TestFollowupTrackingCandidatesIgnoreTheCaseOfNonASCIILetters(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: followupTrackingAccount, Kind: "tracking", Network: "tracking"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "tracking/fixture", followupTrackingAccount, "tracking")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConversationTitle(ctx, conv, "Žlutá Lamp delivery"); err != nil {
		t.Fatal(err)
	}
	item := &Item{AccountID: followupTrackingAccount, ConversationID: conv, Kind: "tracking", NativeID: "tracking/fixture/1",
		EventType: "most.tracking", TS: 1000, Payload: []byte(`{"source_native_id":"fixture/msg/1"}`)}
	if _, err := s.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_tracking(id,conversation_id,kind,created_ts,updated_ts) VALUES (1,?,?,1,1);
		INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated) VALUES (1,'fixture/msg/1',1000,1);
		INSERT INTO most_tracking_key(tracking_id,type,value) VALUES (1,'order','FIXTURE-1')`, conv, trk.KindDelivery); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"": 1, "žlutá": 1, "lamp": 1, "fixture-1": 1, "žlutý": 0} {
		if ids, err := s.FollowupTrackingCandidates(ctx, query, 10); err != nil || len(ids) != want {
			t.Errorf("candidates for %q = %v, %v; want %d", query, ids, err, want)
		}
	}
}
