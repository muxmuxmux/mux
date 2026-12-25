package localsend

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"testing"
	"time"
)

// uploadChunk is larger than the HTTP client's write buffer, so each chunk goes out as it is written.
const uploadChunk = 8 << 10

// slowUpload offers one file of chunks pieces from a to b and starts its upload from feed. The
// upload's status arrives on the channel, 0 when the request failed.
func slowUpload(t *testing.T, a, b *testPeer, chunks int, feed io.Reader) (status <-chan int, offerID string) {
	t.Helper()
	size := int64(chunks * uploadChunk)
	resp, pr := rawOffer(t, a, b, a.info(nil), map[string]FileMeta{"f": {ID: "f", FileName: "slow.bin", Size: size, FileType: "application/octet-stream"}})
	if resp.StatusCode != http.StatusOK || pr.SessionID == "" {
		t.Fatalf("offer: %d", resp.StatusCode)
	}
	u := fmt.Sprintf("%supload?sessionId=%s&fileId=f&token=%s", b.self().baseURL(), pr.SessionID, pr.Files["f"])
	req, err := http.NewRequest(http.MethodPost, u, feed)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = size
	done := make(chan int, 1)
	go func() {
		client, _ := a.client(b.self())
		defer client.CloseIdleConnections()
		up, err := client.Do(req)
		if err != nil {
			done <- 0
			return
		}
		up.Body.Close()
		done <- up.StatusCode
	}()
	return done, b.rec.offers[0].ID
}

func TestUploadLongerThanTheIdleLimitIsReceived(t *testing.T) {
	bus := NewMemoryBus()
	a := startPeer(t, 0, "Alice", bus, nil)
	b := startPeer(t, 1, "Bob", bus, func(o *Options) { o.SessionIdle = 500 * time.Millisecond })
	b.rec.decide = accept(true)
	// Two seconds of steady bytes: four idle periods, with 40 ms between chunks.
	const chunks = 50
	body, feed := io.Pipe()
	go func() {
		chunk := bytes.Repeat([]byte{'x'}, uploadChunk)
		for i := 0; i < chunks; i++ {
			if _, err := feed.Write(chunk); err != nil {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		feed.Close()
	}()
	status, offerID := slowUpload(t, a, b, chunks, body)
	if got := <-status; got != http.StatusOK {
		t.Fatalf("a steady upload longer than the idle limit answered %d", got)
	}
	if !b.rec.has(func() bool { return len(b.rec.files["slow.bin"]) == chunks*uploadChunk }) {
		t.Fatal("the file was not received whole")
	}
	waitUntil(t, "the transfer to finish", func() bool { return b.rec.has(func() bool { return b.rec.ended[offerID] == "done" }) })
}

func TestStalledUploadEndsItsSession(t *testing.T) {
	bus := NewMemoryBus()
	a := startPeer(t, 0, "Alice", bus, nil)
	dir := t.TempDir()
	b := startPeer(t, 1, "Bob", bus, func(o *Options) {
		o.SessionIdle = 100 * time.Millisecond
		o.TempFile = func() (*os.File, error) { return os.CreateTemp(dir, "up-*") }
	})
	b.rec.decide = accept(true)
	// The sender writes half of the file and then nothing more.
	body, feed := io.Pipe()
	go func() { _, _ = feed.Write(bytes.Repeat([]byte{'x'}, 2*uploadChunk)) }()
	status, offerID := slowUpload(t, a, b, 4, body)
	waitUntil(t, "the stalled session to end", func() bool { return b.rec.has(func() bool { return b.rec.ended[offerID] == "failed" }) })
	if _, waiting := b.Pending(); waiting {
		t.Fatal("the stalled session still blocks the receiver")
	}
	// The sender still holds its connection open; the receiver ends the upload all the same.
	defer feed.Close()
	select {
	case got := <-status:
		if got == http.StatusOK || b.rec.has(func() bool { return len(b.rec.files) > 0 }) {
			t.Fatalf("a stalled upload was taken as received: HTTP %d", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the upload outlived its session")
	}
	waitUntil(t, "the temporary file to go", func() bool { left, err := os.ReadDir(dir); return err == nil && len(left) == 0 })
}

func TestOfferSizesThatOverflowAreRefused(t *testing.T) {
	bus := NewMemoryBus()
	a := startPeer(t, 0, "Alice", bus, nil)
	b := startPeer(t, 1, "Bob", bus, func(o *Options) { o.OfferTimeout = 200 * time.Millisecond })
	// Each size is valid alone; their sum wraps around to a small total.
	resp, _ := rawOffer(t, a, b, a.info(nil), map[string]FileMeta{
		"1": {ID: "1", FileName: "a.bin", Size: math.MaxInt64, FileType: "application/octet-stream"},
		"2": {ID: "2", FileName: "b.bin", Size: math.MaxInt64, FileType: "application/octet-stream"},
		"3": {ID: "3", FileName: "c.bin", Size: 16, FileType: "application/octet-stream"},
	})
	if resp.StatusCode != http.StatusForbidden || b.rec.has(func() bool { return len(b.rec.offers) > 0 }) {
		t.Fatalf("an offer over the size limit answered %d and reached the user: %v", resp.StatusCode, len(b.rec.offers) > 0)
	}
	// The limit itself is still accepted for the prompt.
	b.rec.decide = func(Offer) *bool { v := false; return &v }
	resp, _ = rawOffer(t, a, b, a.info(nil), map[string]FileMeta{
		"1": {ID: "1", FileName: "a.bin", Size: MaxOfferBytes - 1, FileType: "application/octet-stream"},
		"2": {ID: "2", FileName: "b.bin", Size: 1, FileType: "application/octet-stream"},
	})
	if !b.rec.has(func() bool { return len(b.rec.offers) == 1 && b.rec.offers[0].Size == MaxOfferBytes }) {
		t.Fatalf("an offer of exactly the limit answered %d without a prompt", resp.StatusCode)
	}
}
