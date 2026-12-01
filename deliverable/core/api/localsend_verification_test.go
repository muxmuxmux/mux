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
	outgoingNative := card(alice, aliceInbox, bobPeer.Fingerprint(), true)
	native := card(bob, bobInbox, alicePeer.Fingerprint(), false)
	aliceItem, err := alice.Store.ItemByNativeID(alice.ctx, outgoingNative)
	if err != nil || aliceItem == nil {
		t.Fatalf("outgoing item missing: %v", err)
	}
	aliceCompare := map[string]any{"conversation_id": aliceConversation, "profile_id": store.EverythingProfile, "item_id": aliceItem.ID}
	compare := func(c *Core, params map[string]any, want string) string {
		t.Helper()
		var result localsendTrustResult
		if err := json.Unmarshal(call(t, c, "localsend.compare_verification", params), &result); err != nil || result.Alias != want || result.Saved || len(result.Token) != 32 {
			t.Fatalf("authenticated comparison: %v", err)
		}
		return result.Token
	}
	compare(alice, aliceCompare, "Bob")

	bobItem, err := bob.Store.ItemByNativeID(bob.ctx, native)
	if err != nil || bobItem == nil {
		t.Fatalf("incoming item missing: %v", err)
	}
	identity, _, err := bob.Store.EnsureIdentity(bob.ctx, localsend.Network, alicePeer.Fingerprint(), "")
	if err != nil {
		t.Fatal(err)
	}
	assertReviewed := func(profile, want string) {
		t.Helper()
		got, verified, err := bob.Store.LocalSendReviewedAlias(bob.ctx, identity, profile)
		if err != nil || got != want || verified != (want != "") {
			t.Fatalf("reviewed alias: %q, verified %v, error %v", got, verified, err)
		}
	}
	assertReviewed(store.EverythingProfile, "")
	trust := map[string]any{"conversation_id": bobItem.ConversationID, "item_id": bobItem.ID}
	trust["profile_id"] = "unrelated-profile"
	if err := callErr(bob, "localsend.mark_verified", trust); !strings.Contains(err, "unavailable in this profile") {
		t.Fatalf("out-of-scope mark: %q", err)
	}
	trust["profile_id"] = store.EverythingProfile
	trust["alias"] = "Alice"
	if err := callErr(bob, "localsend.mark_verified", trust); !strings.Contains(err, "Compare the device") {
		t.Fatalf("mark without comparison worked: %q", err)
	}
	trust["comparison_token"] = compare(bob, trust, "Alice")
	trust["alias"] = "Impostor"
	if err := callErr(bob, "localsend.mark_verified", trust); !strings.Contains(err, "alias changed") {
		t.Fatalf("changed alias worked: %q", err)
	}
	assertReviewed(store.EverythingProfile, "")
	forged := *bobItem
	forged.ID = 0
	forged.NativeID = bobInbox.ItemID("verification", "no-authenticated-proof")
	if inserted, err := bob.Store.InsertItem(bob.ctx, &forged, false); err != nil || !inserted {
		t.Fatalf("forged test item: %v", err)
	}
	trust["item_id"] = forged.ID
	if err := callErr(bob, "localsend.mark_verified", trust); !strings.Contains(err, "authenticated verification request") {
		t.Fatalf("unproven card worked: %q", err)
	}
	trust["item_id"], trust["alias"] = bobItem.ID, "Alice"
	call(t, bob, "localsend.mark_verified", trust)
	if err := callErr(bob, "localsend.mark_verified", trust); !strings.Contains(err, "Compare the device") {
		t.Fatalf("consumed comparison token worked: %q", err)
	}
	assertReviewed(store.EverythingProfile, "Alice")
	assertReviewed("unrelated-profile", "")
	if err := bob.Store.SetIdentityName(bob.ctx, identity, "Unreviewed alias"); err != nil {
		t.Fatal(err)
	}
	assertReviewed(store.EverythingProfile, "Alice")
	account, err := bob.Store.GetAccount(bob.ctx, bobInbox.AccountID)
	if err != nil || account == nil {
		t.Fatalf("LocalSend account missing: %v", err)
	}
	replacement := *account
	replacement.LoginID = strings.Repeat("A", 64)
	replacement.ID = localsend.AccountID(replacement.LoginID)
	if err := bob.Store.UpsertAccount(bob.ctx, &replacement); err != nil {
		t.Fatal(err)
	}
	assertReviewed(store.EverythingProfile, "")
	if err := bob.Store.DeleteAccountData(bob.ctx, replacement.ID); err != nil {
		t.Fatal(err)
	}
	if err := bob.Store.SetLocalSendActiveIdentity(bob.ctx, replacement.LoginID); err != nil {
		t.Fatal(err)
	}
	assertReviewed(store.EverythingProfile, "")
	if err := bob.Store.SetLocalSendActiveIdentity(bob.ctx, account.LoginID); err != nil {
		t.Fatal(err)
	}
	call(t, bob, "localsend.configure", map[string]any{"enabled": false})
	assertReviewed(store.EverythingProfile, "Alice")
	call(t, bob, "localsend.revoke_verification", trust)
	assertReviewed(store.EverythingProfile, "")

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
