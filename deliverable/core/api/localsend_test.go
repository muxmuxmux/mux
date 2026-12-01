package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/localsend"
)

// phoneDevice is a second LocalSend peer standing in for a phone running the LocalSend app, on
// loopback, with the multicast group in memory (localsend.md "Tests").
type phoneDevice struct {
	*localsend.Peer
	mu     sync.Mutex
	files  map[string][]byte
	texts  []string
	accept bool
	hold   chan localsend.Offer
}

func (p *phoneDevice) DevicesChanged() {}
func (p *phoneDevice) Offer(o localsend.Offer) {
	p.mu.Lock()
	accept, hold := p.accept, p.hold
	p.mu.Unlock()
	if hold != nil {
		hold <- o
		return
	}
	go func() { _ = p.Respond(o.ID, accept) }()
}
func (p *phoneDevice) OfferEnded(string, string) {}
func (p *phoneDevice) FileReceived(_ localsend.Offer, f localsend.FileMeta, path string) error {
	data, err := os.ReadFile(path)
	os.Remove(path)
	p.mu.Lock()
	p.files[f.FileName] = data
	p.mu.Unlock()
	return err
}
func (p *phoneDevice) TextReceived(_ localsend.Offer, _ localsend.FileMeta, text string) error {
	p.mu.Lock()
	p.texts = append(p.texts, text)
	p.mu.Unlock()
	return nil
}

func localsendStatusOf(t *testing.T, c *Core) LocalSendStatus {
	t.Helper()
	var st LocalSendStatus
	if err := json.Unmarshal(call(t, c, "localsend.status", nil), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func tinyPNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "beach.png")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLocalSendThroughTheCore(t *testing.T) {
	c, events := newBareCore(t)
	if st := localsendStatusOf(t, c); st.Enabled || st.Running {
		t.Fatalf("LocalSend is on by default: %+v", st)
	}
	bus := localsend.NewMemoryBus()
	c.localsend.mu.Lock()
	c.localsend.options = func(o *localsend.Options) {
		o.ListenAddr = "127.0.0.1:0"
		o.Multicast = bus.Join("127.0.0.1")
	}
	c.localsend.mu.Unlock()

	// The default mode runs only while the app is on screen.
	var st LocalSendStatus
	_ = json.Unmarshal(call(t, c, "localsend.configure", map[string]any{"enabled": true, "alias": "Alice's most"}), &st)
	if !st.Enabled || st.Running || st.Mode != "open" || len(st.Fingerprint) != 64 {
		t.Fatalf("on, app in the background: %+v", st)
	}
	call(t, c, "app.visible", map[string]any{"visible": true})
	if st = localsendStatusOf(t, c); !st.Running || st.Port == 0 || st.Alias != "Alice's most" {
		t.Fatalf("on, app on screen: %+v", st)
	}

	// The phone joins the group; the two find each other.
	id, err := localsend.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	phone := &phoneDevice{files: map[string][]byte{}, accept: true}
	phone.Peer, err = localsend.NewPeer(localsend.Options{Identity: id, Alias: "Bob's phone", ListenAddr: "127.0.0.1:0",
		Multicast: bus.Join("127.0.0.1"), Events: phone, Log: zerolog.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	if err = phone.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(phone.Stop)
	until(t, "the core to see the phone", func() bool {
		var res struct {
			Devices []LocalSendDevice `json:"devices"`
		}
		_ = json.Unmarshal(call(t, c, "localsend.devices", nil), &res)
		return len(res.Devices) == 1 && res.Devices[0].Fingerprint == phone.Fingerprint() && res.Devices[0].Alias == "Bob's phone"
	})
	core := localsend.Device{Fingerprint: st.Fingerprint, IP: "127.0.0.1", Port: st.Port, Protocol: "https"}

	// The phone sends a photo: nothing lands before the user's Accept.
	sent := make(chan error, 1)
	go func() {
		_, err := phone.Send(context.Background(), core, []localsend.OutFile{{ID: "p", Name: "beach.png", Mime: "image/png", Path: tinyPNG(t)}}, "", nil)
		sent <- err
	}()
	var offerID string
	until(t, "the offer event", func() bool {
		for _, e := range events() {
			if e["type"] == "localsend.offer" {
				o := e["offer"].(map[string]any)
				offerID, _ = o["id"].(string)
				return o["device"].(map[string]any)["alias"] == "Bob's phone" && o["files"].([]any)[0].(map[string]any)["name"] == "beach.png"
			}
		}
		return false
	})
	var offers struct {
		Offers []LocalSendOffer `json:"offers"`
	}
	_ = json.Unmarshal(call(t, c, "localsend.offers", nil), &offers)
	if len(offers.Offers) != 1 || offers.Offers[0].ID != offerID || !offers.Offers[0].Verified {
		t.Fatalf("waiting offers: %+v", offers)
	}
	var n int
	_ = c.Store.DB.QueryRow(`SELECT COUNT(*) FROM most_item WHERE account_id = ?`, st.AccountID).Scan(&n)
	if n != 0 {
		t.Fatal("an item landed before Accept")
	}
	call(t, c, "localsend.respond", map[string]any{"offer_id": offerID, "accept": true})
	if err = <-sent; err != nil {
		t.Fatal(err)
	}

	// The photo is a file bubble in the phone's own thread, with its blob.
	var convID int64
	var title, payload, blob string
	err = c.Store.DB.QueryRow(`SELECT c.id, c.title, i.payload, i.blob_ref FROM most_item i JOIN most_conversation c ON c.id = i.conversation_id
		WHERE i.account_id = ? AND i.from_me = 0`, st.AccountID).Scan(&convID, &title, &payload, &blob)
	if err != nil {
		t.Fatal(err)
	}
	var content struct {
		MsgType string `json:"msgtype"`
		URL     string `json:"url"`
		Info    struct {
			Mime string `json:"mimetype"`
			W    int    `json:"w"`
			H    int    `json:"h"`
		} `json:"info"`
	}
	_ = json.Unmarshal([]byte(payload), &content)
	if conv, err := c.Store.GetConversation(c.ctx, convID); err == nil && conv != nil {
		title = conv.Title
	}
	if title != "Bob's phone" || content.MsgType != "m.image" || content.Info.W != 3 || content.Info.H != 2 || blob == "" {
		t.Fatalf("thread %q, content %s", title, payload)
	}
	if path, err := c.blobs.PathFor(c.blobs.URI(blob)); err != nil || path == "" {
		t.Fatalf("blob: %v", err)
	}

	// A declined offer leaves nothing behind.
	go func() {
		_, err := phone.Send(context.Background(), core, []localsend.OutFile{{ID: "q", Name: "other.png", Mime: "image/png", Path: tinyPNG(t)}}, "", nil)
		sent <- err
	}()
	until(t, "the second offer", func() bool {
		_ = json.Unmarshal(call(t, c, "localsend.offers", nil), &offers)
		return len(offers.Offers) == 1 && offers.Offers[0].ID != offerID
	})
	call(t, c, "localsend.respond", map[string]any{"offer_id": offers.Offers[0].ID, "accept": false})
	if err = <-sent; err == nil {
		t.Fatal("a declined send succeeded")
	}
	_ = c.Store.DB.QueryRow(`SELECT COUNT(*) FROM most_item WHERE account_id = ?`, st.AccountID).Scan(&n)
	if n != 1 {
		t.Fatalf("%d items after a decline", n)
	}

	// The composer sends a file and a line of text back to the phone's thread.
	var f struct {
		Media *struct {
			Kinds map[string]any `json:"kinds"`
		} `json:"media"`
		Unavailable string `json:"unavailable_reason"`
	}
	_ = json.Unmarshal(call(t, c, "channel.features", map[string]any{"conversation_id": convID}), &f)
	if f.Media == nil || f.Media.Kinds["file"] == nil || f.Media.Kinds["image"] == nil || f.Unavailable != "" {
		t.Fatalf("features of a device's thread: %+v", f)
	}
	doc := filepath.Join(t.TempDir(), "plan.txt")
	_ = os.WriteFile(doc, []byte("meet at noon"), 0o600)
	call(t, c, "channel.send_media", map[string]any{"conversation_id": convID, "kind": "file", "path": doc, "mime": "text/plain", "name": "plan.txt"})
	until(t, "the phone to get the file", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		return string(phone.files["plan.txt"]) == "meet at noon"
	})
	until(t, "the send to finish", func() bool {
		var res struct {
			Transfers []LocalSendTransfer `json:"transfers"`
		}
		_ = json.Unmarshal(call(t, c, "localsend.transfers", nil), &res)
		return len(res.Transfers) == 1 && res.Transfers[0].State == "sent"
	})
	call(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "On my way"})
	until(t, "the phone to get the text", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		return len(phone.texts) == 1 && phone.texts[0] == "On my way"
	})
	until(t, "both sent items to be marked sent", func() bool {
		var pending int
		_ = c.Store.DB.QueryRow(`SELECT COUNT(*) FROM most_item WHERE conversation_id = ? AND from_me = 1 AND send_status <> 'sent'`, convID).Scan(&pending)
		var mine int
		_ = c.Store.DB.QueryRow(`SELECT COUNT(*) FROM most_item WHERE conversation_id = ? AND from_me = 1`, convID).Scan(&mine)
		return mine == 2 && pending == 0
	})

	// Occupy the receiver independently of the Core's queue, so the first send
	// gets the same explicit prepare-upload conflict as a stock LocalSend peer.
	held := make(chan localsend.Offer, 4)
	phone.mu.Lock()
	phone.hold = held
	phone.mu.Unlock()
	nextOffer := func() localsend.Offer {
		t.Helper()
		select {
		case offer := <-held:
			return offer
		case <-time.After(15 * time.Second):
			t.Fatal("no offer reached the receiver")
			return localsend.Offer{}
		}
	}
	thirdID, err := localsend.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	third, err := localsend.NewPeer(localsend.Options{Identity: thirdID, Alias: "Charlie", Log: zerolog.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	block := "occupied"
	blockCtx, blockCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer blockCancel()
	blocked := make(chan error, 1)
	go func() {
		_, err := third.Send(blockCtx, localsend.Device{Fingerprint: phone.Fingerprint(), IP: "127.0.0.1", Port: phone.Port(), Protocol: "https"},
			[]localsend.OutFile{{ID: "1", Name: "block.txt", Text: &block}}, "", nil)
		blocked <- err
	}()
	blocker := nextOffer()
	sendText := func(text string) LocalSendTransfer {
		t.Helper()
		var transfer LocalSendTransfer
		if err := json.Unmarshal(call(t, c, "localsend.send", map[string]any{"conversation_id": convID, "text": text}), &transfer); err != nil {
			t.Fatal(err)
		}
		return transfer
	}
	waitState := func(id, state string) {
		t.Helper()
		until(t, state, func() bool {
			c.localsend.mu.Lock()
			defer c.localsend.mu.Unlock()
			return c.localsend.sends[id].info.State == state
		})
	}
	first := sendText("first")
	waitState(first.ID, "receiver_busy")
	skipped := sendText("cancel this")
	second := sendText("second")
	waitState(second.ID, "queued")
	call(t, c, "localsend.cancel", map[string]any{"transfer_id": skipped.ID})
	waitState(skipped.ID, "cancelled")
	if err := phone.Respond(blocker.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-blocked; err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first", "second"} {
		offer := nextOffer()
		if got := offer.Files[0].Preview; got == nil || *got != want {
			t.Fatalf("expected next offer %q, got %+v", want, offer.Files)
		}
		if err := phone.Respond(offer.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	waitState(first.ID, "sent")
	waitState(second.ID, "sent")
	phone.mu.Lock()
	gotTexts := append([]string(nil), phone.texts...)
	phone.hold = nil
	phone.mu.Unlock()
	wantTexts := []string{"On my way", "occupied", "first", "second"}
	if !slices.Equal(gotTexts, wantTexts) {
		t.Fatalf("received %q, want %q", gotTexts, wantTexts)
	}

	// A declined send marks the item failed with the reason.
	phone.mu.Lock()
	phone.accept = false
	phone.mu.Unlock()
	call(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "Still there?"})
	until(t, "the declined item", func() bool {
		var errMsg string
		_ = c.Store.DB.QueryRow(`SELECT send_error FROM most_item WHERE conversation_id = ? AND summary = 'Still there?' AND send_status = 'failed'`, convID).Scan(&errMsg)
		return errMsg == "Declined on Bob's phone"
	})

	// Off with the app in the background in the default mode, once the nearby grace ends (here Off);
	// the account stays.
	call(t, c, "battery.set", map[string]any{"nearby_minutes": 0})
	call(t, c, "app.visible", map[string]any{"visible": false})
	if st = localsendStatusOf(t, c); st.Running || !st.Enabled {
		t.Fatalf("app in the background: %+v", st)
	}
	offline := chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "Saved while offline"})
	if offline.SendStatus != "failed" || !offline.CanRetrySend || offline.Summary != "Saved while offline" {
		t.Fatalf("offline send was not saved: %+v", offline)
	}
	chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "Next offline message"})
	item, err := c.Store.GetItem(c.ctx, offline.ID)
	if err != nil || item == nil || item.Summary != offline.Summary || !item.CanRetrySend {
		t.Fatalf("a later send replaced the failure: %+v, %v", item, err)
	}
	phone.mu.Lock()
	phone.accept = true
	phone.mu.Unlock()
	call(t, c, "app.visible", map[string]any{"visible": true})
	until(t, "the local peer after reconnect", func() bool {
		peer, _ := c.localsendPeer()
		if peer == nil {
			return false
		}
		_, ok := peer.Device(phone.Fingerprint())
		return ok
	})
	retry := map[string]any{"conversation_id": convID, "item_id": offline.ID}
	chatSendItem(t, c, "channel.retry_send", retry)
	chatSendItem(t, c, "channel.retry_send", retry)
	until(t, "the same LocalSend row succeeds", func() bool {
		got, err := c.Store.GetItem(c.ctx, offline.ID)
		return err == nil && got != nil && got.SendStatus == "sent" && got.NativeID != offline.NativeID
	})

	// A persisted pending item from an interrupted Core is failed on startup, never replayed.
	_, inbox := c.localsendPeer()
	native := inbox.ItemID("interrupted", "text")
	if _, err := inbox.Outgoing(c.ctx, convID, native, localsendTextContent("interrupted"), time.Now(), "pending"); err != nil {
		t.Fatal(err)
	}
	c.startLocalSend()
	var status, sendError string
	err = c.Store.DB.QueryRow(`SELECT send_status, send_error FROM most_item WHERE native_id = ?`, native).Scan(&status, &sendError)
	if err != nil || status != "failed" || sendError != "Interrupted; check the chat before retrying" {
		t.Fatalf("interrupted send status: %s, %s, %v", status, sendError, err)
	}
}

func TestLocalSendNeedsTheDeviceNearby(t *testing.T) {
	c, _ := newBareCore(t)
	bus := localsend.NewMemoryBus()
	c.localsend.mu.Lock()
	c.localsend.options = func(o *localsend.Options) {
		o.ListenAddr = "127.0.0.1:0"
		o.Multicast = bus.Join("127.0.0.1")
	}
	c.localsend.mu.Unlock()
	call(t, c, "localsend.configure", map[string]any{"enabled": true, "mode": "always"})
	if st := localsendStatusOf(t, c); !st.Running || st.Alias == "" {
		t.Fatalf("always mode: %+v", st)
	}
	if msg := callErr(c, "localsend.send", map[string]any{"fingerprint": "00", "text": "hi"}); msg != "The device is not nearby right now" {
		t.Fatalf("send to an unknown device: %q", msg)
	}
	if msg := callErr(c, "localsend.respond", map[string]any{"offer_id": "nope", "accept": true}); msg == "" {
		t.Fatal("an unknown offer took an answer")
	}
}
