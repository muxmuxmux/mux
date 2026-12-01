package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"most/core/sources/localsend"
	"most/core/store"
)

func TestLocalSendVerificationChat(t *testing.T) {
	alice, _ := newBareCore(t)
	bob, _ := newBareCore(t)
	bus := localsend.NewMemoryBus()
	received := make(chan localsend.VerificationRequest, 1)
	start := func(c *Core, alias string) (*localsend.Peer, *localsend.Inbox) {
		t.Helper()
		c.localsend.mu.Lock()
		c.localsend.options = func(o *localsend.Options) {
			o.ListenAddr = "127.0.0.1:0"
			o.Multicast = bus.Join("127.0.0.1")
			if c == bob {
				receive := o.VerificationRequest
				o.VerificationRequest = func(ctx context.Context, request localsend.VerificationRequest) error {
					received <- request
					return receive(ctx, request)
				}
			}
		}
		c.localsend.mu.Unlock()
		call(t, c, "localsend.configure", map[string]any{"enabled": true, "mode": "always", "alias": alias})
		return c.localsendPeer()
	}
	alicePeer, aliceInbox := start(alice, "Alice")
	bobPeer, bobInbox := start(bob, "Bob")
	var device localsend.Device
	until(t, "Alice to discover Bob", func() bool {
		var ok bool
		device, ok = alicePeer.Device(bobPeer.Fingerprint())
		return ok
	})
	aliceConversation, _, err := aliceInbox.Conversation(alice.ctx, device)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"conversation_id": aliceConversation, "profile_id": store.EverythingProfile}
	if raw := call(t, alice, "localsend.verification_status", params); string(raw) != `{"supported":true}` {
		t.Fatalf("request availability: %s", raw)
	}
	if err := callErr(alice, "localsend.request_verification", map[string]any{
		"conversation_id": aliceConversation, "profile_id": "unrelated-profile",
	}); !strings.Contains(err, "unavailable in this profile") {
		t.Fatalf("out of scope request: %q", err)
	}
	call(t, alice, "localsend.request_verification", params)
	card := func(c *Core, inbox *localsend.Inbox, target string, outgoing bool) string {
		t.Helper()
		var payload, nativeID, conversation string
		var fromMe bool
		err := c.Store.DB.QueryRow(`SELECT i.native_id, i.payload, i.from_me, c.native_id
			FROM most_item i JOIN most_conversation c ON c.id = i.conversation_id
			WHERE i.account_id = ? AND i.summary = ?`, inbox.AccountID, localsendVerificationLabel).
			Scan(&nativeID, &payload, &fromMe, &conversation)
		if err != nil || fromMe != outgoing || conversation != inbox.ConversationID(target) {
			t.Fatalf("incorrect verification card scope: outgoing=%v, error=%v", fromMe, err)
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal([]byte(payload), &fields); err != nil ||
			string(fields["sender_fingerprint"]) != `"`+alicePeer.Fingerprint()+`"` ||
			string(fields["receiver_fingerprint"]) != `"`+bobPeer.Fingerprint()+`"` ||
			fields["signature"] != nil || fields["nonce"] != nil {
			t.Fatalf("incorrect verification card details: %v", err)
		}
		return nativeID
	}
	_ = card(alice, aliceInbox, bobPeer.Fingerprint(), true)
	native := card(bob, bobInbox, alicePeer.Fingerprint(), false)
	request := <-received
	if strings.Contains(native, request.Nonce) {
		t.Fatal("the raw nonce was stored in the item ID")
	}
	if err := bob.localsendReceiveVerification(bob.ctx, bobInbox, request); err != nil {
		t.Fatalf("existing request should acknowledge without a new card: %v", err)
	}
	if err := bob.Store.DeleteItemForMe(bob.ctx, native); err != nil {
		t.Fatal(err)
	}
	if err := bob.localsendReceiveVerification(bob.ctx, bobInbox, request); !errors.Is(err, localsend.ErrVerificationRateLimited) {
		t.Fatalf("deleted request replay: %v", err)
	}
	if prior, err := bob.Store.ItemByNativeID(bob.ctx, native); err != nil || prior != nil {
		t.Fatalf("deleted request reappeared: %v", err)
	}
}
