package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"most/core/sources/gmail"
	srctracking "most/core/sources/tracking"
	"most/core/store"
)

// withoutTracking drops the Tracking account, which exists from the start (tracking.md).
func withoutTracking(views []AccountView) []AccountView {
	out := views[:0]
	for _, v := range views {
		if v.Account != nil && v.Account.Network == srctracking.Network {
			continue
		}
		out = append(out, v)
	}
	return out
}

// TestTrackingThroughTheAPI: Tracking is on by default with its account, reads a new email a moment
// after it arrives, and answers its card, status and settings (tracking.md "Core API").
func TestTrackingThroughTheAPI(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := context.Background()
	var st TrackingStatus
	deadline := time.Now().Add(5 * time.Second)
	for {
		_ = json.Unmarshal(call(t, c, "tracking.status", nil), &st)
		if st.Backfill.State == "done" || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !st.Enabled || st.Backfill.State != "done" || len(st.Services) != 4 || st.DeliveryService != "off" {
		t.Fatalf("status: %+v", st)
	}
	if acc, _ := c.Store.GetAccount(ctx, srctracking.AccountID); acc == nil {
		t.Fatal("the Tracking account exists from the start")
	}
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "gmail:alice@example.com", Kind: "email", Network: "gmail", LoginID: "alice@example.com"})
	conv, _, _ := c.Store.EnsureConversation(ctx, "gmail:t1", "gmail:alice@example.com", "email_thread")
	p, _ := json.Marshal(gmail.Payload{MessageID: "<m1@example.com>", Subject: "Your package was delivered",
		From: gmail.Address{Name: "UPS", Addr: "mcinfo@ups.com"}, Text: "Tracking Number: 1Z999AA10123456784\nYour package was delivered.",
		Auth: &gmail.AuthResult{DMARC: "pass", Domain: "ups.com", Server: "mx.google.com"}})
	it := &store.Item{AccountID: "gmail:alice@example.com", ConversationID: conv, Kind: "email", NativeID: "<m1@example.com>",
		TS: time.Now().UnixMilli(), Summary: "Your package was delivered", Payload: p}
	if _, err := c.Store.InsertItem(ctx, it, true); err != nil {
		t.Fatal(err)
	}
	(*sink)(c).ItemAdded(ctx, it, true)
	var convID int64
	for deadline = time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		_ = c.Store.DB.QueryRow(`SELECT conversation_id FROM most_tracking`).Scan(&convID)
		if convID != 0 {
			break
		}
	}
	if convID == 0 {
		t.Fatal("no tracking chat")
	}
	var card struct {
		Status string `json:"status"`
		Title  string `json:"title"`
		Stage  int    `json:"stage"`
	}
	_ = json.Unmarshal(call(t, c, "tracking.card", map[string]any{"conversation_id": convID}), &card)
	if card.Status != "delivered" || card.Stage != 4 || card.Title != "📦 UPS: 1Z999AA10123456784" {
		t.Fatalf("card: %+v", card)
	}
	_ = json.Unmarshal(call(t, c, "tracking.set", map[string]any{"delivery_service": "ship24", "leave_reminder": true}), &st)
	if st.DeliveryService != "ship24" || !st.LeaveReminder || st.Active.Total != 1 {
		t.Fatalf("after set: %+v", st)
	}
	_ = json.Unmarshal(call(t, c, "tracking.set_key", map[string]any{"service": "ship24", "key": "k-123"}), &st)
	for _, s := range st.Services {
		if s.ID == "ship24" && !s.HasKey {
			t.Fatal("key not kept")
		}
	}
	if v, _ := c.secrets.Get("tracking/ship24/key"); v != "k-123" {
		t.Fatal("the key lives in the secret store")
	}
}
