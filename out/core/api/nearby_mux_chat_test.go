package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"most/core/devicesync"
	"most/core/people"
	"most/core/store"
)

type fixtureMuxNearbyPeers struct {
	peers   []devicesync.Peer
	granted map[string]bool
}

func (f *fixtureMuxNearbyPeers) Status() devicesync.Status {
	return devicesync.Status{Enabled: true, Peers: f.peers}
}

func (f *fixtureMuxNearbyPeers) OnlineMessagingPeer(id string) (devicesync.Peer, bool) {
	for _, peer := range f.peers {
		if peer.ID == id && peer.Connected && f.granted[id] {
			return peer, true
		}
	}
	return devicesync.Peer{}, false
}

func TestNearbyMuxChatShowsOnlyTheExactPermittedOnlinePeer(t *testing.T) {
	c, _ := newBareCore(t)
	first, second, history, offline := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	peers := &fixtureMuxNearbyPeers{
		peers: []devicesync.Peer{
			{ID: first, Name: "Fixture device", Connected: true},
			{ID: second, Name: "Fixture device", Connected: true},
			{ID: history, Name: "History only", Connected: true},
			{ID: offline, Name: "Offline device"},
		},
		granted: map[string]bool{first: true, second: true, offline: true},
	}
	read := func(profile string) []nearbyEndpoint {
		t.Helper()
		result, err := c.resolveNearbyEndpoints(c.ctx, profile, nil, c.nearbyMuxChatRoutes(peers, profile))
		if err != nil {
			t.Fatal(err)
		}
		return result.([]nearbyEndpoint)
	}
	tap := func(profile string, key nearbyEndpointKey, routes []nearbyRoute) (any, error) {
		t.Helper()
		return c.resolveNearbyEndpoints(c.ctx, profile, &key, routes)
	}
	assertNoChat := func(peer string) {
		t.Helper()
		id, _, err := c.Store.ConversationIDByNativeID(c.ctx, muxChatNative(peer))
		if err != nil || id != 0 {
			t.Fatalf("endpoint read or rejected tap created a chat: id=%d err=%v", id, err)
		}
	}
	global := read(store.GlobalProfile)
	key := nearbyEndpointKey{muxChatNetwork, muxChatAccount(second), second}
	if len(global) != 2 || global[0].ID != first || global[1].nearbyEndpointKey != key ||
		!global[0].Online || !global[1].Online || global[0].ConversationID != 0 || global[1].ConversationID != 0 {
		t.Fatalf("expected only the two exact online Mux endpoints: %+v", global)
	}
	assertNoChat(first)
	assertNoChat(second)
	var work store.Profile
	if err := json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work fixture"}), &work); err != nil {
		t.Fatal(err)
	}
	if len(read(work.ID)) != 0 {
		t.Fatal("an unassigned peer appeared in the custom profile")
	}
	if _, err := tap(work.ID, key, c.nearbyMuxChatRoutes(peers, work.ID)); !errors.Is(err, errNearbyEndpointUnavailable) {
		t.Fatalf("out-of-profile tap was not rejected: %v", err)
	}
	badKey := nearbyEndpointKey{muxChatNetwork, muxChatAccount(first), second}
	if _, err := tap(store.GlobalProfile, badKey, c.nearbyMuxChatRoutes(peers, store.GlobalProfile)); !errors.Is(err, errNearbyEndpointUnavailable) {
		t.Fatalf("mismatched account and peer tap was not rejected: %v", err)
	}
	assertNoChat(first)
	assertNoChat(second)

	var exactID int64
	for range 2 {
		result, err := tap(store.GlobalProfile, key, c.nearbyMuxChatRoutes(peers, store.GlobalProfile))
		if err != nil {
			t.Fatal(err)
		}
		conv := result.(*store.Conversation)
		if conv.ID == 0 || conv.AccountID != key.AccountID || conv.NativeID != muxChatNative(second) ||
			(exactID != 0 && conv.ID != exactID) {
			t.Fatalf("tap failed to open the exact existing chat: %+v", conv)
		}
		exactID = conv.ID
	}
	if items, err := c.Store.ListItems(c.ctx, exactID, 0, 10); err != nil || len(items) != 0 {
		t.Fatalf("opening a nearby chat generated messages: %d, %v", len(items), err)
	}
	assertNoChat(first)
	assertNoChat(history)
	assertNoChat(offline)

	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": key.AccountID, "member": true})
	if got := read(work.ID); len(got) != 1 || got[0].ID != second || got[0].ConversationID != exactID {
		t.Fatalf("assigned route did not report its exact conversation for pin deduplication: %+v", got)
	}
	if got := read(store.GlobalProfile); len(got) != 1 || got[0].ID != first {
		t.Fatalf("profile assignment did not move the exact endpoint: %+v", got)
	}

	staleRoutes := c.nearbyMuxChatRoutes(peers, work.ID)
	incognito := true
	if err := c.setPrivacy(privacyParams{Incognito: &incognito}); err != nil {
		t.Fatal(err)
	}
	if len(read(work.ID)) != 0 {
		t.Fatal("Incognito exposed a paired Mux peer")
	}
	if _, err := tap(work.ID, key, staleRoutes); !errors.Is(err, errNearbyEndpointUnavailable) {
		t.Fatalf("Incognito did not refuse a previously listed endpoint: %v", err)
	}
	incognito = false
	if err := c.setPrivacy(privacyParams{Incognito: &incognito}); err != nil {
		t.Fatal(err)
	}
	delete(peers.granted, second)
	if len(read(work.ID)) != 0 {
		t.Fatal("revoked messaging grant kept an endpoint visible")
	}
	if _, err := tap(work.ID, key, staleRoutes); !errors.Is(err, errNearbyEndpointUnavailable) {
		t.Fatalf("revoked grant did not refuse a previously listed endpoint: %v", err)
	}
}

func TestNearbyMuxOpenUsesExactCanonicalContactAndKeepsDeviceRoutes(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	first, second, other := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	peers := &fixtureMuxNearbyPeers{
		peers: []devicesync.Peer{
			{ID: first, Name: "Example device", Purpose: "history_and_messages", Connected: true},
			{ID: second, Name: "Example device", Purpose: "history_and_messages", Connected: true},
			{ID: other, Name: "Example device", Purpose: devicesync.PurposeMessages, Connected: true},
		},
		granted: map[string]bool{first: true, second: true, other: true},
	}
	c.people.SetOwnMuxDevicePeers([]string{first, second})
	c.peopleReads.SetOwnMuxDevicePeers([]string{first, second})
	read := func() []nearbyEndpoint {
		t.Helper()
		result, err := c.resolveNearbyEndpoints(ctx, store.GlobalProfile, nil, c.nearbyMuxChatRoutes(peers, store.GlobalProfile))
		if err != nil {
			t.Fatal(err)
		}
		return result.([]nearbyEndpoint)
	}
	tap := func(peer string) *store.Conversation {
		t.Helper()
		key := nearbyEndpointKey{muxChatNetwork, muxChatAccount(peer), peer}
		result, err := c.resolveNearbyEndpoints(ctx, store.GlobalProfile, &key, c.nearbyMuxChatRoutes(peers, store.GlobalProfile))
		if err != nil {
			t.Fatal(err)
		}
		conv := result.(*store.Conversation)
		if conv.AccountID != key.AccountID || conv.NativeID != muxChatNative(peer) || conv.ThreadPersonID == nil {
			t.Fatalf("nearby open lost the exact channel or person: %+v", conv)
		}
		return conv
	}
	for _, row := range read() {
		if row.ConversationID != 0 || row.PersonID != 0 {
			t.Fatal("listing new devices should not assign a conversation or person")
		}
	}
	one, two := tap(first), tap(second)
	selves, err := c.Store.SelfPersonIDs(ctx)
	if err != nil || len(selves) != 1 || *one.ThreadPersonID != selves[0] || *two.ThreadPersonID != selves[0] || one.ID == two.ID {
		t.Fatalf("first taps did not return the one canonical Me with two exact routes: %v", err)
	}
	remaining := tap(other)
	if *remaining.ThreadPersonID == selves[0] {
		t.Fatal("a same-name messages-only peer was merged under Me")
	}
	rows := read()
	if len(rows) != 3 || rows[0].PersonID != selves[0] || rows[1].PersonID != selves[0] ||
		rows[0].PersonName != "Me" || rows[1].PersonName != "Me" || rows[2].PersonID != *remaining.ThreadPersonID {
		t.Fatalf("nearby endpoints projected the wrong canonical people: %+v", rows)
	}

	if _, err = c.people.MarkSelfRef(ctx, people.Ref{Network: muxChatNetwork, NativeID: first}, people.SelfNotMine); err != nil {
		t.Fatal(err)
	}
	separate := tap(first)
	if *separate.ThreadPersonID == selves[0] || *tap(second).ThreadPersonID != selves[0] {
		t.Fatal("the explicit Not me choice did not remove only the exact device from Me")
	}
	if _, _, err = c.people.Merge(ctx, []int64{*separate.ThreadPersonID, *remaining.ThreadPersonID}, nil); err != nil {
		t.Fatal(err)
	}
	linkedOne, linkedOther := tap(first), tap(other)
	if *linkedOne.ThreadPersonID != *linkedOther.ThreadPersonID || *linkedOne.ThreadPersonID == selves[0] {
		t.Fatal("manually linked ordinary devices should open their shared contact, apart from Me")
	}
	delete(peers.granted, second)
	rows = read()
	if len(rows) != 2 || rows[0].PersonID == selves[0] || rows[1].PersonID == selves[0] {
		t.Fatal("the revoked endpoint still supplied nearby presence for Me")
	}
}
