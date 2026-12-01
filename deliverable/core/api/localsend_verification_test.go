package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"syscall"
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

func TestLocalSendDirectStockVerification(t *testing.T) {
	core, _ := newBareCore(t)
	bus := localsend.NewMemoryBus()
	core.localsend.mu.Lock()
	core.localsend.options = func(o *localsend.Options) {
		o.ListenAddr = "127.0.0.1:0"
		o.Multicast = bus.Join("127.0.0.1")
	}
	core.localsend.mu.Unlock()
	call(t, core, "localsend.configure", map[string]any{"enabled": true, "mode": "always", "alias": "Alice"})
	peer, inbox := core.localsendPeer()
	id, err := localsend.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	stock := &phoneDevice{}
	stock.Peer, err = localsend.NewPeer(localsend.Options{
		Identity: id, Alias: "Bob's stock peer", ListenAddr: "127.0.0.1:0",
		Multicast: bus.Join("127.0.0.1"), Events: stock,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := stock.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stock.Stop)
	var device localsend.Device
	until(t, "the stock peer to be discovered", func() bool {
		var ok bool
		device, ok = peer.Device(stock.Fingerprint())
		return ok
	})
	chat, identity, err := inbox.Conversation(core.ctx, device)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"conversation_id": chat, "profile_id": store.EverythingProfile}
	if raw := call(t, core, "localsend.verification_status", params); string(raw) != `{"supported":false}` {
		t.Fatalf("standard peer negotiated the extension: %s", raw)
	}
	if message := callErr(core, "localsend.request_verification", params); message != localsend.ErrVerificationUnsupported.Error() {
		t.Fatalf("unsupported extension diagnosis: %q", message)
	}
	var reviewed localsendTrustResult
	if err := json.Unmarshal(call(t, core, "localsend.compare_device", params), &reviewed); err != nil ||
		reviewed.LocalFingerprint != peer.Fingerprint() || reviewed.PeerFingerprint != stock.Fingerprint() ||
		reviewed.Alias != "Bob's stock peer" || reviewed.Token == "" {
		t.Fatalf("direct comparison did not provide exact observed proof: %v", err)
	}
	params["alias"] = reviewed.Alias
	if message := callErr(core, "localsend.mark_verified", params); !strings.Contains(message, "Compare the device") {
		t.Fatalf("a mark without its comparison token worked: %q", message)
	}
	params["comparison_token"] = reviewed.Token
	params["profile_id"] = "other-profile"
	if message := callErr(core, "localsend.mark_verified", params); !strings.Contains(message, "profile") {
		t.Fatalf("a mark outside the chat profile worked: %q", message)
	}
	params["profile_id"] = store.EverythingProfile
	stock.SetAlias("Changed alias after comparison")
	if message := callErr(core, "localsend.mark_verified", params); !strings.Contains(message, "alias changed") {
		t.Fatalf("a new alias was marked without comparison: %q", message)
	}
	stock.SetAlias("Bob's stock peer")
	call(t, core, "localsend.mark_verified", params)
	if alias, verified, err := core.Store.LocalSendReviewedAlias(core.ctx, identity, store.EverythingProfile); err != nil || !verified || alias != reviewed.Alias {
		t.Fatalf("direct mark did not use the reviewed alias: verified %v, error %v", verified, err)
	}
	if message := callErr(core, "localsend.mark_verified", params); !strings.Contains(message, "Compare the device") {
		t.Fatalf("a comparison token was reused: %q", message)
	}

	const text = "standard transfer after certificate comparison"
	sent := make(chan error, 1)
	go func() {
		dest := localsend.Device{Fingerprint: peer.Fingerprint(), IP: "127.0.0.1", Port: peer.Port(), Protocol: "https"}
		content := text
		_, err := stock.Send(core.ctx, dest, []localsend.OutFile{{ID: "1", Name: "message.txt", Text: &content}}, "", nil)
		sent <- err
	}()
	var offer *LocalSendOffer
	until(t, "the stock sender's certified offer", func() bool {
		var state localsendChatState
		if err := json.Unmarshal(call(t, core, "localsend.chat_state", params), &state); err != nil {
			t.Fatal(err)
		}
		offer = state.Offer
		return offer != nil
	})
	if offer.ConversationID != chat || !offer.Verified {
		t.Fatal("stock peer's TLS-authenticated offer was not in the verified chat")
	}
	call(t, core, "localsend.respond", map[string]any{
		"conversation_id": chat, "profile_id": store.EverythingProfile, "offer_id": offer.ID, "accept": true,
	})
	if err := <-sent; err != nil {
		t.Fatalf("standard send after verification: %v", err)
	}
}

func TestLocalSendComparisonErrorCauses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{"server unreachable", syscall.ECONNREFUSED, "listed nearby, but its LocalSend server is unreachable"},
		{"changed certificate", localsend.ErrFingerprint, "presented a different certificate"},
		{"invalid certificate time", localsend.ErrVerificationCertificateTime, "expired or is not valid yet"},
		{"timeout", context.DeadlineExceeded, "probe timed out"},
		{"missing certificate fingerprint", localsend.ErrVerificationUnsupported, "does not have a SHA-256"},
		{"malformed info", localsend.ErrVerificationResponse, "did not return valid LocalSend information"},
		{"HTTP error", &localsend.StatusError{Step: "verification info", Code: 503}, "did not return valid LocalSend information"},
		{"other transient failure", errors.New("connection reset"), "Could not check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const privateRoute = "https://127.0.0.1:53317"
			got := localSendComparisonError(&url.Error{Op: "Get", URL: privateRoute, Err: tc.cause}).Error()
			if !strings.Contains(got, tc.want) || strings.Contains(got, privateRoute) {
				t.Errorf("comparison error = %q, want %q without the private route", got, tc.want)
			}
		})
	}
}
