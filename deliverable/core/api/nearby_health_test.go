package api

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"most/core/sources/localsend"
	"most/core/sources/netwatch"
)

type fakeWatch struct {
	mu       sync.Mutex
	onChange func()
	open     int
	closed   int
}

func (f *fakeWatch) watch(fn func()) (*netwatch.Watcher, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onChange = fn
	f.open++
	return netwatch.NewWatcher(func() error {
		f.mu.Lock()
		f.closed++
		f.mu.Unlock()
		return nil
	}), nil
}

func (f *fakeWatch) counts() (open, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open, f.closed
}

func alwaysLocalSend(t *testing.T, probes, keys *atomic.Int32) (*Core, *fakeWatch) {
	t.Helper()
	c, _ := newBareCore(t)
	w := &fakeWatch{}
	c.nearbyHealth.watch = w.watch
	bus := localsend.NewMemoryBus()
	c.localsend.mu.Lock()
	c.localsend.options = func(o *localsend.Options) {
		o.ListenAddr = "127.0.0.1:0"
		o.Multicast = bus.Join("127.0.0.1")
		o.ManagedLink = false
		o.Probe = func(int) error { probes.Add(1); return nil }
		o.NetworkKey = func() string { keys.Add(1); return "fixture" }
	}
	c.localsend.mu.Unlock()
	return c, w
}

// A network event reaches the running peer, and the watcher runs only while LocalSend runs.
func TestNearbyNetworkEventReachesLocalSend(t *testing.T) {
	var probes, keys atomic.Int32
	c, w := alwaysLocalSend(t, &probes, &keys)
	if open, _ := w.counts(); open != 0 {
		t.Fatal("a watcher runs while LocalSend is off")
	}
	call(t, c, "localsend.configure", map[string]any{"enabled": true, "mode": "always"})
	if open, _ := w.counts(); open != 1 {
		t.Fatalf("watcher not started: %d", open)
	}
	before := keys.Load()
	w.mu.Lock()
	fn := w.onChange
	w.mu.Unlock()
	fn()
	waitNearby(t, "the event's interface check and probe", func() bool { return keys.Load() > before && probes.Load() >= 1 })
	call(t, c, "localsend.configure", map[string]any{"enabled": false})
	// The watcher closes on its own goroutine, so stopping does not wait for the platform.
	waitNearby(t, "the watcher to close while off", func() bool { open, closed := w.counts(); return open == closed })
}

// Background wake-ups run the checks at most every 15 minutes, and not while on screen.
func TestNearbyMaintainIsThrottledAndBackgroundOnly(t *testing.T) {
	var probes, keys atomic.Int32
	c, _ := alwaysLocalSend(t, &probes, &keys)
	call(t, c, "localsend.configure", map[string]any{"enabled": true, "mode": "always"})
	c.nearby.mu.Lock()
	c.nearby.on = true
	c.nearby.mu.Unlock()
	c.nearbyMaintain()
	time.Sleep(50 * time.Millisecond)
	if probes.Load() != 0 {
		t.Fatal("background maintenance ran on screen")
	}
	c.nearby.mu.Lock()
	c.nearby.on = false
	c.nearby.mu.Unlock()
	c.nearbyMaintain()
	waitNearby(t, "the background probe", func() bool { return probes.Load() == 1 })
	c.nearbyMaintain()
	time.Sleep(50 * time.Millisecond)
	if probes.Load() != 1 {
		t.Fatalf("maintenance not throttled: %d probes", probes.Load())
	}
}

func waitNearby(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
