package api

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/bitchat"
	"most/core/store"
)

// phonePeer is a second Bitchat node standing in for a phone running Bitchat. It is linked to the
// core through the same calls and events the radio helper uses, with no Bluetooth.
type phonePeer struct {
	*bitchat.Node
	mu      sync.Mutex
	public  []string
	private []string
	status  map[string]string
}

func (p *phonePeer) PeerSeen(bitchat.PeerInfo) {}
func (p *phonePeer) PublicMessage(_ bitchat.PeerInfo, _, text string, _ time.Time) {
	p.mu.Lock()
	p.public = append(p.public, text)
	p.mu.Unlock()
}
func (p *phonePeer) PrivateMessage(_ bitchat.PeerInfo, _, text string, _ time.Time) error {
	p.mu.Lock()
	p.private = append(p.private, text)
	p.mu.Unlock()
	return nil
}
func (p *phonePeer) MessageStatus(id, status, _ string) {
	p.mu.Lock()
	p.status[id] = status
	p.mu.Unlock()
}
func (p *phonePeer) NearbyChanged(int) {}

func (p *phonePeer) has(f func() bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return f()
}

func bitchatStatusOf(t *testing.T, c *Core) BitchatStatus {
	t.Helper()
	var st BitchatStatus
	if err := json.Unmarshal(call(t, c, "bitchat.status", nil), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestBitchatThroughTheCore(t *testing.T) {
	c, _ := newBareCore(t)
	if st := bitchatStatusOf(t, c); st.Enabled || st.Running {
		t.Fatalf("Bitchat is on by default: %+v", st)
	}
	// Nothing reaches the mesh while Bitchat is off.
	if msg := callErr(c, "bitchat.rx", map[string]any{"link": "phone", "data": "AA=="}); msg == "" {
		t.Fatal("a frame was accepted while Bitchat is off")
	}

	var st BitchatStatus
	_ = json.Unmarshal(call(t, c, "bitchat.configure", map[string]any{"enabled": true, "nickname": "Alice"}), &st)
	if !st.Enabled || !st.Running || st.Nickname != "Alice" || len(st.PeerID) != 16 || st.Mode != "open" {
		t.Fatalf("status after turning on: %+v", st)
	}
	me, _ := bitchat.ParsePeerID(st.PeerID)

	// The phone, linked through bitchat.tx events and bitchat.rx calls.
	id, _ := bitchat.NewIdentity(nil)
	connectPhone := func() *phonePeer {
		t.Helper()
		phone := &phonePeer{status: map[string]string{}}
		phone.Node = bitchat.NewNode(bitchat.Options{Identity: id, Nickname: "phone", Events: phone, Log: zerolog.Nop(),
			JitterMin: time.Millisecond, JitterMax: 3 * time.Millisecond,
			Send: func(link string, frame []byte) {
				raw, _ := json.Marshal(map[string]any{"method": "bitchat.rx", "params": map[string]any{
					"link": "phone", "data": base64.StdEncoding.EncodeToString(frame)}})
				c.Call(raw)
			}})
		phone.Start()
		t.Cleanup(phone.Stop)
		c.SetEventHandler(func(data []byte) {
			var evt struct {
				Type, Link, Data string
			}
			if json.Unmarshal(data, &evt) == nil && evt.Type == "bitchat.tx" && evt.Link == "phone" {
				if frame, err := base64.StdEncoding.DecodeString(evt.Data); err == nil {
					phone.Receive("most", frame)
				}
			}
		})
		call(t, c, "bitchat.link_up", map[string]any{"link": "phone", "max_frame": 512})
		phone.LinkUp("most", 512)
		waitUntil(t, func() bool { return bitchatStatusOf(t, c).Nearby == 1 && phone.Nearby() == 1 })
		return phone
	}
	phone := connectPhone()

	in := &bitchat.Inbox{AccountID: bitchat.AccountID(me), Store: c.Store}
	if acc, err := c.Store.GetAccount(c.ctx, in.AccountID); err != nil || acc == nil || acc.Network != "bitchat" || acc.RemoteName != "Alice" {
		t.Fatalf("account %+v, %v", acc, err)
	}

	// A public message from the phone lands in the mesh group, from the phone's identity.
	if _, err := phone.SendPublic("hello mesh"); err != nil {
		t.Fatal(err)
	}
	var meshID int64
	waitUntil(t, func() bool {
		meshID, _, _ = c.Store.ConversationIDByNativeID(c.ctx, in.MeshConversationID())
		items, _ := c.Store.ListItems(c.ctx, meshID, 0, 10)
		return len(items) == 1 && items[0].Summary == "hello mesh" && items[0].SenderIdentityID != nil
	})
	if conv, _ := c.Store.GetConversation(c.ctx, meshID); conv.Title != bitchat.MeshTitle || conv.Kind != "group" {
		t.Fatalf("mesh conversation %+v", conv)
	}

	// A private message from the phone opens a DM titled with its nickname and linked to a person.
	phone.SendPrivate(me, "PHONE-1", "hi Alice")
	var dmID int64
	waitUntil(t, func() bool {
		dmID, _, _ = c.Store.ConversationIDByNativeID(c.ctx, in.DMConversationID(id.PeerID()))
		items, _ := c.Store.ListItems(c.ctx, dmID, 0, 10)
		return dmID != 0 && len(items) == 1 && items[0].Summary == "hi Alice"
	})
	waitUntil(t, func() bool { return phone.has(func() bool { return phone.status["PHONE-1"] == "delivered" }) })
	conv, _ := c.Store.GetConversation(c.ctx, dmID)
	if conv.Kind != "dm" || conv.Title != "phone" || conv.ThreadPersonID == nil {
		t.Fatalf("DM %+v", conv)
	}

	phone.SetNickname("Renamed peer")
	waitUntil(t, func() bool {
		chat, _ := c.Store.GetConversation(c.ctx, dmID)
		return chat != nil && chat.Title == "Renamed peer" && chat.ThreadPersonID != nil &&
			personDisplayName(t, c, *chat.ThreadPersonID) == "Renamed peer"
	})
	phone.SetNickname("phone")
	waitUntil(t, func() bool {
		chat, _ := c.Store.GetConversation(c.ctx, dmID)
		return chat != nil && chat.Title == "phone"
	})

	// The user's reply goes out encrypted and comes back delivered; opening the DM sends a read receipt.
	call(t, c, "channel.send", map[string]any{"conversation_id": dmID, "text": "hi phone"})
	waitUntil(t, func() bool {
		return phone.has(func() bool { return len(phone.private) == 1 && phone.private[0] == "hi phone" })
	})
	waitUntil(t, func() bool {
		items, _ := c.Store.ListItems(c.ctx, dmID, 0, 10)
		for _, it := range items {
			if it.FromMe && it.SendStatus == "delivered" {
				return true
			}
		}
		return false
	})
	call(t, c, "channel.mark_read", map[string]any{"conversation_id": dmID})
	waitUntil(t, func() bool { return phone.has(func() bool { return phone.status["PHONE-1"] == "read" }) })
	checkPersonMultiBitchatAttempt(t, c, phone, conv)

	// The public mesh chat broadcasts the user's message.
	call(t, c, "channel.send", map[string]any{"conversation_id": meshID, "text": "hello from most"})
	waitUntil(t, func() bool {
		return phone.has(func() bool { return len(phone.public) == 1 && phone.public[0] == "hello from most" })
	})

	// A new nickname is announced and kept on the account.
	call(t, c, "bitchat.configure", map[string]any{"nickname": "Alice F"})
	if acc, _ := c.Store.GetAccount(c.ctx, in.AccountID); acc.RemoteName != "Alice F" {
		t.Fatalf("account name %q", acc.RemoteName)
	}
	if msg := callErr(c, "bitchat.configure", map[string]any{"nickname": "   "}); msg == "" {
		t.Fatal("an empty nickname was accepted")
	}

	// Turning it off stops the mesh but keeps the identity.
	_ = json.Unmarshal(call(t, c, "bitchat.configure", map[string]any{"enabled": false}), &st)
	if st.Enabled || st.Running || st.PeerID != me.String() {
		t.Fatalf("status after turning off: %+v", st)
	}
	dm := chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": dmID, "text": "Saved direct note"})
	mesh := chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": meshID, "text": "Saved public note"})
	for _, item := range []store.Item{dm, mesh} {
		if item.SendStatus != "failed" || !item.CanRetrySend {
			t.Fatalf("offline Bitchat attempt could not be recovered: %+v", item)
		}
	}
	// Reconnect the same identity with a fresh receiver session, as when both peers return.
	phone.Stop()
	call(t, c, "bitchat.configure", map[string]any{"enabled": true})
	phone = connectPhone()

	got := chatSendItem(t, c, "channel.retry_send", map[string]any{"conversation_id": meshID, "item_id": mesh.ID})
	if got.ID != mesh.ID || got.SendStatus != "sent" || got.NativeID == mesh.NativeID {
		t.Fatalf("public retry did not update exact original row: %+v", got)
	}
	chatSendItem(t, c, "channel.retry_send", map[string]any{"conversation_id": dmID, "item_id": dm.ID})
	waitUntil(t, func() bool {
		got, err := c.Store.GetItem(c.ctx, dm.ID)
		return err == nil && got != nil && got.SendStatus == "delivered" && got.NativeID != dm.NativeID
	})

	// Forgetting deletes the identity; the next start has a new peer ID.
	call(t, c, "bitchat.forget", nil)
	_ = json.Unmarshal(call(t, c, "bitchat.configure", map[string]any{"enabled": true}), &st)
	if st.PeerID == me.String() || len(st.PeerID) != 16 {
		t.Fatalf("identity not replaced: %+v", st)
	}
}

// TestBitchatStopsWhileItsNodeReportsAnEvent: stopping waits for the node's goroutine, and that
// goroutine takes the runtime's lock to report what the mesh heard. A peer announced just as
// Bitchat is turned off must not leave the two waiting for each other.
func TestBitchatStopsWhileItsNodeReportsAnEvent(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "bitchat.configure", map[string]any{"enabled": true, "nickname": "Alice"})
	call(t, c, "bitchat.link_up", map[string]any{"link": "phone", "max_frame": 512})

	// Bob's first frame on a new link is his signed announcement.
	id, err := bitchat.NewIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	frames := make(chan []byte, 16)
	bob := &phonePeer{status: map[string]string{}}
	bob.Node = bitchat.NewNode(bitchat.Options{Identity: id, Nickname: "Bob", Events: bob, Log: zerolog.Nop(),
		Send: func(_ string, frame []byte) {
			select {
			case frames <- append([]byte(nil), frame...):
			default:
			}
		}})
	bob.Start()
	t.Cleanup(bob.Stop)
	bob.LinkUp("most", 512)
	var announcement []byte
	select {
	case announcement = <-frames:
	case <-time.After(10 * time.Second):
		t.Fatal("no announcement")
	}

	node, _ := c.bitchatNode()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b := &c.bitchat
		b.mu.Lock()
		defer b.mu.Unlock()
		// The node reports the new peer before it handles the stop, and needs the lock for that.
		node.Receive("phone", announcement)
		c.bitchatStopLocked()
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("stopping Bitchat and a mesh event wait for each other")
	}
	if st := bitchatStatusOf(t, c); st.Running || st.Nearby != 0 {
		t.Fatalf("status after the stop: %+v", st)
	}
}

// TestBitchatStartRestoresALargeOutbox: a start hands every undelivered private message of the
// last day to the node's goroutine through its bounded work queue, and that goroutine takes the
// runtime's lock to report each message a full per-peer outbox drops. A start with more of them
// than the outbox and the queue hold must not leave the two waiting for each other.
func TestBitchatStartRestoresALargeOutbox(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "bitchat.configure", map[string]any{"enabled": true, "nickname": "Alice"})
	_, in := c.bitchatNode()
	id, err := bitchat.NewIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	conv, err := in.DMConversation(c.ctx, bitchat.PeerInfo{ID: id.PeerID(), Nickname: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	// The outbox keeps 100 messages a peer and the work queue holds 256.
	const undelivered, kept = 400, 100
	first := time.Now().Add(-time.Hour)
	for i := range undelivered {
		if _, err = in.Outgoing(c.ctx, conv, "fixture-"+strconv.Itoa(i), "Hello", first.Add(time.Duration(i)*time.Second), "pending"); err != nil {
			t.Fatal(err)
		}
	}
	call(t, c, "bitchat.configure", map[string]any{"enabled": false})
	started := make(chan string, 1)
	go func() { started <- callErr(c, "bitchat.configure", map[string]any{"enabled": true}) }()
	select {
	case msg := <-started:
		if msg != "" {
			t.Fatalf("start: %s", msg)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the start and the node wait for each other while the outbox is restored")
	}
	node, _ := c.bitchatNode()
	node.Peers() // answered by the node's goroutine once it handled every restored message
	var pending, uncertain int
	if err = c.Store.DB.QueryRowContext(c.ctx, `SELECT COALESCE(SUM(send_status = 'pending'), 0),
		COALESCE(SUM(send_status = 'uncertain'), 0) FROM most_item WHERE conversation_id = ?`, conv).Scan(&pending, &uncertain); err != nil {
		t.Fatal(err)
	}
	if pending != kept || uncertain != undelivered-kept {
		t.Fatalf("after the restore %d are pending and %d uncertain, want %d and %d", pending, uncertain, kept, undelivered-kept)
	}
}
