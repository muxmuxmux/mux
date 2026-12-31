package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"most/core/devicesync"
	"most/core/store"
)

// A stopped transport with exact synthetic saved grants can resolve routes without listening,
// dialing, or contacting a real peer. Calls to nextMuxChat simulate the transport's own lookup.
func offlinePersonMultiMux(t *testing.T, peers []devicesync.Peer) *deviceSyncRuntime {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Minute)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(map[string]any{"version": 2, "cert": der, "seed": key.Seed(), "port": 7779, "peers": peers})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	node, err := devicesync.New(ctx, devicesync.Options[store.DeviceSyncChange]{
		Load:  func() ([]byte, error) { return state, nil },
		Save:  func([]byte) error { return nil },
		Allow: func() bool { return false },
		Export: func(context.Context, int64, int) (devicesync.Batch[store.DeviceSyncChange], error) {
			return devicesync.Batch[store.DeviceSyncChange]{}, nil
		},
		Cursor: func(context.Context, string) (int64, error) { return 0, nil },
		Apply:  func(context.Context, string, devicesync.Batch[store.DeviceSyncChange]) error { return nil },
		Chat: &devicesync.ChatOptions{
			Next:        func(context.Context, string) (*devicesync.ChatMessage, error) { return nil, nil },
			Receive:     func(context.Context, devicesync.Peer, devicesync.ChatMessage) error { return nil },
			Acknowledge: func(context.Context, string, string) error { return nil },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(node.Close)
	return node
}

func TestPersonMultiMuxKeepsExactPeerAndDurableAttempt(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := t.Context()
	peer := devicesync.Peer{ID: strings.Repeat("a", 64), Name: "Example phone", Address: "192.168.250.8:7780", Purpose: devicesync.PurposeMessages}
	history := devicesync.Peer{ID: strings.Repeat("b", 64), Name: "Example tablet", Address: "192.168.250.9:7780"}
	c.deviceSync = offlinePersonMultiMux(t, []devicesync.Peer{peer, history})
	me := canonicalNearbyTestSelf(t, c)
	first, _, err := c.openMuxChat(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := c.openMuxChat(ctx, history)
	if err != nil {
		t.Fatal(err)
	}
	for _, conv := range []*store.Conversation{first, second} {
		if err := c.Store.SetConversationThreadPerson(ctx, conv.ID, me); err != nil {
			t.Fatal(err)
		}
		ids, err := c.Store.ConversationIdentities(ctx, conv.ID)
		if err != nil || len(ids) != 1 {
			t.Fatalf("expected one exact source identity: %v", err)
		}
		if _, err = c.Store.DB.ExecContext(ctx, "UPDATE most_person_identity SET person_id = ? WHERE identity_id = ?", me, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, first.AccountID, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, second.AccountID, true); err != nil {
		t.Fatal(err)
	}
	p := personMultiSendParams{PersonID: me, ProfileID: profile.ID}
	lanes, options, err := c.personMultiPayloadRoutes(p)
	if err != nil || len(options) != 1 || options[0].ConversationID != first.ID || options[0].AccountID != first.AccountID {
		t.Fatalf("expected only the exact messaging-granted route: %+v, %v", options, err)
	}
	draft := lanes[options[0].RouteID]
	draft.Text = "Fictional shared message"
	owner := store.PersonMultiSendOwner{PersonID: me, ProfileID: profile.ID}

	enqueue := func(review string) (*store.BroadcastRecipient, *devicesync.ChatMessage) {
		t.Helper()
		id, err := c.Store.CreatePersonMultiSend(ctx, owner, review, draft.Text, []*store.BroadcastRecipient{draft})
		if err != nil {
			t.Fatal(err)
		}
		b, err := c.Store.GetBroadcast(ctx, id)
		if err != nil || b == nil || len(b.Recipients) != 1 {
			t.Fatalf("expected an exact stored lane: %v", err)
		}
		lane := b.Recipients[0]
		claimed, err := c.Store.MarkRecipientSending(ctx, lane.ID)
		if err != nil || !claimed {
			t.Fatalf("claim of the selected lane: %v", err)
		}
		if err := (*broadcastSender)(c).SendReviewed(ctx, first, lane); err != nil {
			t.Fatal(err)
		}
		if err := c.Store.FinishSavedRecipient(ctx, lane.ID, nil); err != nil {
			t.Fatal(err)
		}
		msg, err := c.nextMuxChat(ctx, peer.ID)
		if err != nil || msg == nil || msg.Body != draft.Text {
			t.Fatalf("the exact paired route lost its pending text: %v", err)
		}
		bound, err := c.Store.CurrentPersonMultiSendLane(ctx, muxChatItem(peer.ID, "out", msg.ID))
		if err != nil || bound == nil || bound.ID != lane.ID || bound.FrozenAccountID != first.AccountID {
			t.Fatalf("the pending source did not bind to the selected attempt: %v", err)
		}
		return lane, msg
	}

	lane, msg := enqueue("fixture-accepted")
	if err := (*broadcastSender)(c).SendReviewed(ctx, first, lane); err == nil {
		t.Fatal("a replay created another native attempt")
	}
	if count, err := c.Store.CountMuxChatPending(ctx, first.AccountID, first.NativeID); err != nil || count != 1 {
		t.Fatalf("expected one durable source after replay: %d, %v", count, err)
	}
	if sibling, err := c.nextMuxChat(ctx, history.ID); err != nil || sibling != nil {
		t.Fatalf("the message appeared in another device's outbox: %v", err)
	}
	if err := c.acknowledgeMuxChat(ctx, peer.ID, msg.ID); err != nil {
		t.Fatal(err)
	}
	if record, err := c.Store.GetBroadcast(ctx, lane.BroadcastID); err != nil || record == nil || !slices.ContainsFunc(record.Recipients,
		func(row *store.BroadcastRecipient) bool { return row.ID == lane.ID && row.ItemStatus == "delivered" }) {
		t.Fatalf("the peer receipt did not update the selected lane: %v", err)
	}

	lane, msg = enqueue("fixture-before-revocation")
	if err := c.Store.SetAccountMember(ctx, profile.ID, first.AccountID, false); err != nil {
		t.Fatal(err)
	}
	if pending, err := c.nextMuxChat(ctx, peer.ID); err != nil || pending != nil {
		t.Fatalf("the queued attempt escaped its revoked account scope: %v", err)
	}
	item, err := c.Store.ItemByNativeID(ctx, muxChatItem(peer.ID, "out", msg.ID))
	if err != nil || item == nil || item.SendStatus != "uncertain" {
		t.Fatalf("the potentially accepted attempt was not held as uncertain: %v", err)
	}
	if err := c.Store.RetryPersonMultiSendRecipient(ctx, lane.BroadcastID, lane.ID, 0); err == nil {
		t.Fatal("an uncertain attempt must never be retried as a new send")
	}
}
