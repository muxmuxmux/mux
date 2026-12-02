package kdeconnect

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// crashListener is a loopback listener whose Accept can be made to fail for good.
type crashListener struct {
	net.Listener
	fail chan struct{}
	once sync.Once
}

func (l *crashListener) Accept() (net.Conn, error) {
	type result struct {
		c   net.Conn
		err error
	}
	got := make(chan result, 1)
	go func() {
		c, err := l.Listener.Accept()
		got <- result{c, err}
	}()
	select {
	case r := <-got:
		return r.c, r.err
	case <-l.fail:
		return nil, errors.New("fixture: accept failed")
	}
}

func (l *crashListener) crash() { l.once.Do(func() { close(l.fail) }) }

type listenFixture struct {
	mu     sync.Mutex
	opened []*crashListener
	refuse int
}

func (f *listenFixture) listen(network, addr string) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse > 0 {
		f.refuse--
		return nil, errors.New("fixture: address in use")
	}
	ln, err := net.Listen(network, addr)
	if err != nil {
		return nil, err
	}
	l := &crashListener{Listener: ln, fail: make(chan struct{})}
	f.opened = append(f.opened, l)
	return l, nil
}

func (f *listenFixture) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opened)
}

func (f *listenFixture) last() *crashListener {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened[len(f.opened)-1]
}

func newSupervisedPeer(t *testing.T, mod func(*Options)) *peer {
	t.Helper()
	id, err := NewIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := newRecorder()
	o := Options{Identity: id, Name: "most", DeviceType: "phone", Events: rec, Log: zerolog.Nop(), Loopback: true,
		PairTimeout: 300 * time.Millisecond, RetryMin: 5 * time.Millisecond, RetryMax: 20 * time.Millisecond}
	mod(&o)
	n, err := NewNode(o)
	if err != nil {
		t.Fatal(err)
	}
	if err = n.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Stop)
	return &peer{Node: n, rec: rec, id: id}
}

func TestListenerCrashReopensAndLinks(t *testing.T) {
	f := &listenFixture{}
	phone := newSupervisedPeer(t, func(o *Options) { o.Listen = f.listen })
	desk := newPeer(t, "Laptop", "laptop", nil, nil)
	f.mu.Lock()
	f.refuse = 2
	f.mu.Unlock()
	f.last().crash()
	waitFor(t, "the listener reopened after failed retries", func() bool { return f.count() == 2 })
	// The computer reaches the reopened listener from the next announcement.
	linkPeers(t, phone, desk)
}

func TestListenerSelfProbeReopens(t *testing.T) {
	f := &listenFixture{}
	var failing atomic.Bool
	newSupervisedPeer(t, func(o *Options) {
		o.Listen = f.listen
		o.HealthInterval = 15 * time.Millisecond
		o.Probe = func(int) error {
			if failing.Load() {
				return errors.New("fixture: probe refused")
			}
			return nil
		}
	})
	time.Sleep(50 * time.Millisecond)
	if f.count() != 1 {
		t.Fatal("a healthy listener was reopened")
	}
	failing.Store(true)
	waitFor(t, "the unresponsive listener replaced", func() bool { return f.count() >= 2 })
}

func TestDiscoverySocketLossRebinds(t *testing.T) {
	phone := newSupervisedPeer(t, func(o *Options) {})
	desk := newPeer(t, "Laptop", "laptop", nil, nil)
	first := phone.UDPAddr()
	phone.mu.Lock()
	_ = phone.udp.Close() // the socket fails under the node
	phone.mu.Unlock()
	waitFor(t, "the discovery socket rebound", func() bool { a := phone.UDPAddr(); return a != "" && a != first })
	// The rebound socket hears the computer's announcement and the phone connects.
	linkPeers(t, desk, phone)
}

func TestNetworkChangeAnnouncesAgain(t *testing.T) {
	observer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	var key atomic.Value
	key.Store("fixture0/192.0.2.10/24")
	newSupervisedPeer(t, func(o *Options) {
		o.Addresses = []string{observer.LocalAddr().String()}
		o.HealthInterval = 15 * time.Millisecond
		o.NetworkKey = func() string { return key.Load().(string) }
	})
	read := func(wait time.Duration) bool {
		buf := make([]byte, 64<<10)
		_ = observer.SetReadDeadline(time.Now().Add(wait))
		_, _, err := observer.ReadFrom(buf)
		return err == nil
	}
	if !read(time.Second) {
		t.Fatal("no announcement at start")
	}
	if read(80 * time.Millisecond) {
		t.Fatal("announced again without a network change")
	}
	key.Store("fixture0/198.51.100.10/24")
	if !read(time.Second) {
		t.Fatal("no announcement after the network changed")
	}
}

func TestBackoffDoubles(t *testing.T) {
	var b backoff
	now := time.Unix(0, 0)
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second}
	for _, w := range want {
		if got := b.failed(now, time.Second, 5*time.Second); got != w {
			t.Fatalf("backoff %v, want %v", got, w)
		}
	}
}
