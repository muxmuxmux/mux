package bonjour

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/keplersj/mautrix-xmpp/pkg/xmppx"
	"github.com/rs/zerolog"
)

// runningClient is a client whose runtime has a listener and a node that knows alice@laptop at the
// listener's address.
func runningClient(t *testing.T) (*BonjourClient, *runtime, net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	peer, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = ln.Close(), peer.Close() })
	node := newMDNSNode((&memBus{}).open(true), Service{Instance: "bob@desk", Host: "desk"}, zerolog.Nop(), nil)
	node.peers["alice@laptop."+serviceName] = &Peer{Instance: "alice@laptop", Host: "laptop.local.",
		Port: peer.Addr().(*net.TCPAddr).Port, Addrs: []net.IP{net.IPv4(127, 0, 0, 1)}}
	done := make(chan struct{})
	close(done)
	r := &runtime{cancel: func() {}, node: node, ln: ln, self: "bob@desk", streams: map[string]*stream{}, done: done}
	return &BonjourClient{log: zerolog.Nop(), run: r}, r, peer
}

// TestStopClosesReplacedStreams stops Bonjour after a peer opened a second stream beside its first:
// both end, so nothing goes on arriving over the first.
func TestStopClosesReplacedStreams(t *testing.T) {
	c, r, _ := runningClient(t)
	pipe := func() *stream {
		a, b := net.Pipe()
		t.Cleanup(func() { _ = b.Close() })
		go func() { _, _ = io.Copy(io.Discard, b) }()
		s := newStream(a, r.self, true)
		s.peer = "alice@laptop"
		return s
	}
	first, second, gone := pipe(), pipe(), pipe()
	for _, s := range []*stream{gone, first, second} {
		if !r.adopt(s) {
			t.Fatal("a stream was refused while Bonjour runs")
		}
	}
	gone.close()
	c.handler(r).streamClosed(gone)
	if len(r.older) != 1 || first.closed.Load() || second.closed.Load() {
		t.Fatalf("kept %d replaced streams, first closed %v, second closed %v", len(r.older), first.closed.Load(), second.closed.Load())
	}
	c.stop()
	if !first.closed.Load() || !second.closed.Load() {
		t.Fatalf("after the stop: first closed %v, second closed %v", first.closed.Load(), second.closed.Load())
	}
}

// TestStreamDialledIntoAStopIsClosed turns Bonjour off while a stream to a peer is being opened:
// the stream is closed and nothing is sent over it.
func TestStreamDialledIntoAStopIsClosed(t *testing.T) {
	c, r, peer := runningClient(t)
	dialled := make(chan error, 1)
	go func() {
		_, _, err := c.streamTo(context.Background(), "alice@laptop")
		dialled <- err
	}()
	conn, err := peer.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c.stop()
	if _, err = io.WriteString(conn, header("alice@laptop", "bob@desk")); err != nil {
		t.Fatal(err)
	}
	if err = <-dialled; !errors.Is(err, errPaused) {
		t.Fatalf("a stream opened into a stop = %v", err)
	}
	if len(r.streams) != 0 {
		t.Fatal("the stream was kept after the stop")
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err = io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("the stream was left open: %v", err)
	}
}

// TestFailedWriteEndsTheStream loses the peer in the middle of a send: the stream may hold half a
// stanza, so it ends and the next send opens a new one.
func TestFailedWriteEndsTheStream(t *testing.T) {
	a, b := net.Pipe()
	s := newStream(a, "bob@desk", false)
	s.peer = "alice@laptop"
	go func() {
		_, _ = b.Read(make([]byte, 5))
		_ = b.Close()
	}()
	if err := s.send(&xmppx.Message{Type: xmppx.MessageChat, To: "alice@laptop", Body: "hello"}); err == nil {
		t.Fatal("a send cut short reported no error")
	}
	if !s.closed.Load() {
		t.Fatal("the stream is still used after a write that failed midway")
	}
}
