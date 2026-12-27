package bitchat

import (
	"crypto/rand"
	"fmt"
	"sync"
	"testing"

	"github.com/rs/zerolog"
)

func TestFragmentsFitTheLink(t *testing.T) {
	me, _ := NewIdentity(nil)
	to := PeerID{9}
	// Random bytes do not compress, so every fragment carries its full chunk.
	payload := make([]byte, 1500)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	for _, maxFrame := range []int{185, 244, 512} {
		for _, hops := range []int{0, 1, 3} {
			t.Run(fmt.Sprintf("frame %d with %d hops", maxFrame, hops), func(t *testing.T) {
				var mu sync.Mutex
				var frames [][]byte
				n := NewNode(Options{Identity: me, Nickname: "alice", Events: newRecorder(), Log: zerolog.Nop(),
					Send: func(_ string, frame []byte) {
						mu.Lock()
						frames = append(frames, frame)
						mu.Unlock()
					}})
				n.Start()
				defer n.Stop()
				n.LinkUp("bob", maxFrame)
				p := &Packet{Version: 1, Type: TypeNoiseEncrypted, TTL: DefaultTTL, Timestamp: 1, Sender: PeerID{1}, Recipient: &to, Payload: payload}
				if hops > 0 {
					p.Version, p.Route = 2, make([]PeerID, hops)
				}
				n.call(func() { n.sendOn("bob", p) })
				mu.Lock()
				defer mu.Unlock()
				if len(frames) < 2 {
					t.Fatalf("%d frames, want fragments", len(frames))
				}
				r := newReassembler()
				var whole []byte
				for i, frame := range frames {
					if len(frame) > maxFrame {
						t.Fatalf("fragment %d is %d bytes on a link that carries %d", i, len(frame), maxFrame)
					}
					fp, err := Decode(frame)
					if err != nil || fp.Type != TypeFragment || len(fp.Route) != hops {
						t.Fatalf("fragment %d: %+v, %v", i, fp, err)
					}
					f, err := DecodeFragment(fp.Payload)
					if err != nil {
						t.Fatal(err)
					}
					whole = r.add(fp.Sender, f, 0)
				}
				back, err := Decode(whole)
				if err != nil || string(back.Payload) != string(payload) || len(back.Route) != hops {
					t.Fatalf("reassembled: %v", err)
				}
			})
		}
	}
}
