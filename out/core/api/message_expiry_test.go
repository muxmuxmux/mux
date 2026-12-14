package api

import (
	"encoding/json"
	"testing"

	"most/core/store"
)

func TestMessageExpiryRPCGuardsAndNativeTimer(t *testing.T) {
	c, _ := newBareCore(t)
	const account = "signal:expiry"
	const room = "!expiry-test:mux.local"
	ctx := t.Context()
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "signal"}); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(ctx, room, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.PutState(ctx, &store.StateEvent{RoomID: room, Type: "com.beeper.disappearing_timer",
		Content: json.RawMessage(`{"type":"after_read","timer":60000}`), TS: 1}); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"conversation_id": id, "account_id": account, "profile_id": store.GlobalProfile, "duration_ms": 3600000}
	for _, patch := range []map[string]any{
		{"account_id": "signal:other"},
		{"profile_id": store.EverythingProfile},
		{"duration_ms": 1},
		{"duration_ms": nil},
	} {
		checked := make(map[string]any, len(params))
		for key, v := range params {
			checked[key] = v
		}
		for key, v := range patch {
			checked[key] = v
		}
		payload, _ := json.Marshal(checked)
		if _, handled, err := c.handleChatState("conversation.set_message_expiry", payload); !handled || err == nil {
			t.Fatalf("unsafe expiry parameters accepted: %+v", patch)
		}
	}
	var policy store.MessageExpiry
	if err := json.Unmarshal(call(t, c, "conversation.set_message_expiry", params), &policy); err != nil || policy.DurationMS != 3600000 {
		t.Fatalf("configured expiry: %+v, %v", policy, err)
	}
	var state ChatState
	if err := json.Unmarshal(call(t, c, "conversation.chat_state", params), &state); err != nil ||
		state.LocalExpiry == nil || state.LocalExpiry.DurationMS != 3600000 || !state.NetworkTimerKnown ||
		state.Disappearing == nil || state.Disappearing.TimerMS != 60000 || state.Disappearing.Type != "after_read" {
		t.Fatalf("local expiry and provider state were not distinct: %+v, %v", state, err)
	}
}
