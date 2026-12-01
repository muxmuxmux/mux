package api

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/kdeconnect"
)

// laptop is a KDE Connect node standing in for a computer, over loopback.
type laptop struct {
	*kdeconnect.Node
	mu    sync.Mutex
	texts []string
	pings []string
	files map[string][]byte
	asked []kdeconnect.Device
}

func (l *laptop) DevicesChanged() {}
func (l *laptop) PairRequested(d kdeconnect.Device) {
	l.mu.Lock()
	l.asked = append(l.asked, d)
	l.mu.Unlock()
}
func (l *laptop) Paired(kdeconnect.TrustedDevice)                             {}
func (l *laptop) Unpaired(kdeconnect.Device)                                  {}
func (l *laptop) PairFailed(kdeconnect.Device, string)                        {}
func (l *laptop) URL(kdeconnect.Device, string)                               {}
func (l *laptop) Notification(kdeconnect.Device, kdeconnect.NotificationBody) {}
func (l *laptop) Notice(kdeconnect.Device, string)                            {}
func (l *laptop) Ping(_ kdeconnect.Device, m string) {
	l.mu.Lock()
	l.pings = append(l.pings, m)
	l.mu.Unlock()
}
func (l *laptop) Text(_ kdeconnect.Device, t string) {
	l.mu.Lock()
	l.texts = append(l.texts, t)
	l.mu.Unlock()
}
func (l *laptop) File(_ kdeconnect.Device, f kdeconnect.IncomingFile, r io.Reader) error {
	b, err := io.ReadAll(r)
	l.mu.Lock()
	l.files[f.Name] = b
	l.mu.Unlock()
	return err
}

func (l *laptop) has(f func() bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return f()
}

func kdeconnectStatusOf(t *testing.T, c *Core) KDEConnectStatus {
	t.Helper()
	var st KDEConnectStatus
	if err := json.Unmarshal(call(t, c, "kdeconnect.status", nil), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestKDEConnectThroughTheCore(t *testing.T) {
	c, events := newBareCore(t)
	c.kdeconnect.loopback = true
	if st := kdeconnectStatusOf(t, c); st.Enabled || st.Running || st.Mode != "open" || st.Name != "mux" {
		t.Fatalf("KDE Connect is on by default: %+v", st)
	}
	if msg := callErr(c, "kdeconnect.configure", map[string]any{"name": "..."}); msg == "" {
		t.Fatal("a name of stripped characters was accepted")
	}

	// Only while open: on, but listening only once the app is on screen.
	var st KDEConnectStatus
	_ = json.Unmarshal(call(t, c, "kdeconnect.configure", map[string]any{"enabled": true, "name": "Phone most"}), &st)
	if !st.Enabled || st.Running {
		t.Fatalf("status before the app is visible: %+v", st)
	}
	call(t, c, "app.visible", map[string]bool{"visible": true})
	if st = kdeconnectStatusOf(t, c); !st.Running || len(st.DeviceID) != 32 {
		t.Fatalf("not running on screen: %+v", st)
	}
	acc, err := c.Store.GetAccount(c.ctx, kdeconnect.AccountID(st.DeviceID))
	if err != nil || acc == nil || acc.Network != "kdeconnect" || acc.RemoteName != "Phone most" || acc.Kind != "chat" {
		t.Fatalf("account %+v, %v", acc, err)
	}

	// The laptop hears the phone's announcement and connects; it asks to pair.
	id, _ := kdeconnect.NewIdentity(nil)
	lap := &laptop{files: map[string][]byte{}}
	lap.Node, err = kdeconnect.NewNode(kdeconnect.Options{Identity: id, Name: "Laptop", DeviceType: "laptop", Events: lap,
		Log: zerolog.Nop(), Loopback: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = lap.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lap.Stop)
	node, _ := c.kdeconnectNode()
	if err = node.AnnounceTo(lap.UDPAddr()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { d, ok := lap.Device(st.DeviceID); return ok && d.Reachable })
	if err = lap.RequestPair(st.DeviceID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		for _, e := range events() {
			if e["type"] == "kdeconnect.pair_request" {
				return true
			}
		}
		return false
	})
	st = kdeconnectStatusOf(t, c)
	lapView, _ := lap.Device(st.DeviceID)
	if len(st.Devices) != 1 || st.Devices[0].State != kdeconnect.PairRequestedByPeer ||
		st.Devices[0].VerificationKey != lapView.VerificationKey || st.Devices[0].Name != "Laptop" {
		t.Fatalf("devices %+v, laptop key %q", st.Devices, lapView.VerificationKey)
	}
	call(t, c, "kdeconnect.accept", map[string]any{"device_id": id.DeviceID})
	waitUntil(t, func() bool { d, _ := lap.Device(st.DeviceID); return d.Paired })

	// The pairing is kept, and the device has a DM titled with its name, linked to a person.
	in := &kdeconnect.Inbox{AccountID: acc.ID, Store: c.Store}
	var convID int64
	waitUntil(t, func() bool {
		convID, _, _ = c.Store.ConversationIDByNativeID(c.ctx, in.ConversationID(id.DeviceID))
		return convID != 0
	})
	conv, _ := c.Store.GetConversation(c.ctx, convID)
	if conv.Kind != "dm" || conv.Title != "Laptop" || conv.ThreadPersonID == nil {
		t.Fatalf("conversation %+v", conv)
	}
	c.kdeconnect.mu.Lock()
	trusted := len(c.kdeconnect.cfg.Trusted) == 1 && bytes.Equal(c.kdeconnect.cfg.Trusted[0].Cert, id.CertDER())
	c.kdeconnect.mu.Unlock()
	if !trusted {
		t.Fatal("the pairing was not saved")
	}

	// The laptop shares text, pings and a file: messages and a file bubble.
	if err = lap.SendText(st.DeviceID, "from the laptop"); err != nil {
		t.Fatal(err)
	}
	if err = lap.Node.Ping(st.DeviceID, ""); err != nil {
		t.Fatal(err)
	}
	photo := bytes.Repeat([]byte{0xff, 0xd8, 1, 2, 3}, 1000)
	if err = lap.SendFile(st.DeviceID, "holiday.jpg", int64(len(photo)), time.Now(), bytes.NewReader(photo)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		items, _ := c.Store.ListItems(c.ctx, convID, 0, 10)
		return len(items) == 3
	})
	items, _ := c.Store.ListItems(c.ctx, convID, 0, 10)
	got := map[string]bool{}
	for _, it := range items {
		got[it.Summary] = true
		if it.Summary == "Photo" {
			var content kdeconnect.Content
			_ = json.Unmarshal(it.Payload, &content)
			path, err := c.blobs.PathFor(c.blobs.URI(it.BlobRef))
			if err != nil || content.MsgType != "m.image" || content.Info.Size != int64(len(photo)) {
				t.Fatalf("file item %+v %v", content, err)
			}
			if b, _ := os.ReadFile(path); !bytes.Equal(b, photo) {
				t.Fatal("the stored file differs")
			}
		}
		if it.SenderIdentityID == nil || it.FromMe {
			t.Fatalf("item without the device as sender: %+v", it)
		}
	}
	if !got["from the laptop"] || !got["Ping"] || !got["Photo"] {
		t.Fatalf("items %v", got)
	}

	// The user's text and file go to the laptop, only on Send.
	call(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "hi laptop"})
	waitUntil(t, func() bool { return lap.has(func() bool { return len(lap.texts) == 1 && lap.texts[0] == "hi laptop" }) })
	doc := filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(doc, []byte("my notes"), 0o600)
	call(t, c, "channel.send_media", map[string]any{"conversation_id": convID, "kind": "file", "path": doc, "name": "notes.txt"})
	waitUntil(t, func() bool { return lap.has(func() bool { return string(lap.files["notes.txt"]) == "my notes" }) })
	waitUntil(t, func() bool {
		items, _ := c.Store.ListItems(c.ctx, convID, 0, 10)
		for _, it := range items {
			if it.FromMe && it.Summary == "File: notes.txt" && it.SendStatus == "sent" {
				return true
			}
		}
		return false
	})
	call(t, c, "kdeconnect.ping", map[string]any{"device_id": id.DeviceID})
	waitUntil(t, func() bool { return lap.has(func() bool { return len(lap.pings) == 1 }) })

	// The app leaving the screen stops it in Only while open mode once the nearby grace ends (here
	// Off, so at once; battery.md "Nearby features after leaving the app"); a send then fails at once.
	call(t, c, "battery.set", map[string]any{"nearby_minutes": 0})
	call(t, c, "app.visible", map[string]bool{"visible": false})
	if st = kdeconnectStatusOf(t, c); st.Running || !st.Enabled || len(st.Devices) != 1 || !st.Devices[0].Paired {
		t.Fatalf("status off screen: %+v", st)
	}
	offline := chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "saved offline"})
	if offline.SendStatus != "failed" || !offline.CanRetrySend || offline.Summary != "saved offline" {
		t.Fatalf("offline send is not recoverable: %+v", offline)
	}

	// Always mode runs off screen; the laptop reconnects with the pinned certificate.
	call(t, c, "kdeconnect.configure", map[string]any{"mode": "always"})
	node, _ = c.kdeconnectNode()
	if node == nil {
		t.Fatal("not running in Always mode")
	}
	_ = node.AnnounceTo(lap.UDPAddr())
	waitUntil(t, func() bool {
		st := kdeconnectStatusOf(t, c)
		return len(st.Devices) == 1 && st.Devices[0].Reachable && st.Devices[0].Paired
	})

	// Sending another message must not replace a failed row. Retry uses that original row.
	chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "later message"})
	saved, err := c.Store.GetItem(c.ctx, offline.ID)
	if err != nil || saved == nil || saved.SendStatus != "failed" || !saved.CanRetrySend {
		t.Fatalf("failed row was lost after a later message: %+v, %v", saved, err)
	}
	retry := map[string]any{"conversation_id": convID, "item_id": offline.ID}
	retried := chatSendItem(t, c, "channel.retry_send", retry)
	chatSendItem(t, c, "channel.retry_send", retry)
	if retried.ID != offline.ID || retried.SendStatus != "sent" || retried.NativeID == offline.NativeID {
		t.Fatalf("retry did not update the original row: %+v", retried)
	}
	waitUntil(t, func() bool {
		return lap.has(func() bool {
			n := 0
			for _, text := range lap.texts {
				if text == "saved offline" {
					n++
				}
			}
			return n == 1
		})
	})

	// Unpairing tells the laptop and forgets the certificate; the conversation stays.
	call(t, c, "kdeconnect.unpair", map[string]any{"device_id": id.DeviceID})
	waitUntil(t, func() bool { d, _ := lap.Device(st.DeviceID); return !d.Paired })
	c.kdeconnect.mu.Lock()
	left := len(c.kdeconnect.cfg.Trusted)
	c.kdeconnect.mu.Unlock()
	if left != 0 {
		t.Fatal("the pairing was kept after unpairing")
	}
	if id2, _, _ := c.Store.ConversationIDByNativeID(c.ctx, in.ConversationID(id.DeviceID)); id2 != convID {
		t.Fatal("the conversation went with the pairing")
	}

	// Forget identity: off, and the next start has a new device ID.
	call(t, c, "kdeconnect.forget", nil)
	_ = json.Unmarshal(call(t, c, "kdeconnect.configure", map[string]any{"enabled": true}), &st)
	if st.DeviceID == acc.LoginID || len(st.DeviceID) != 32 {
		t.Fatalf("identity not replaced: %+v", st)
	}
}
