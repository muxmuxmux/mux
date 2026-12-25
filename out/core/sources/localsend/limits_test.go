package localsend

import (
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"
)

func TestDevicesAreCappedAndProvenOnesStay(t *testing.T) {
	p := startPeer(t, 0, "Alice", NewMemoryBus(), nil)
	now := time.Now()
	p.mu.Lock()
	for i := 0; i < maxDevices; i++ {
		fp := fmt.Sprintf("DEVICE%d", i)
		// Heard one after the other within the last minutes; the first two proved who they are.
		p.devices[fp] = &Device{Fingerprint: fp, Authenticated: i < 2, LastSeen: now.Add(time.Duration(i-maxDevices) * time.Millisecond)}
	}
	p.mu.Unlock()
	known := func(fp string) bool { _, ok := p.Device(fp); return ok }
	p.saw(Device{Fingerprint: "NEW", Alias: "Bob", IP: "127.0.0.1", Port: 1, Protocol: "https"})
	if !known("NEW") || !known("DEVICE0") || !known("DEVICE1") || known("DEVICE2") || !known("DEVICE3") || len(p.Devices()) != maxDevices {
		t.Fatalf("%d devices; the oldest unproven one should have made room", len(p.Devices()))
	}
	// When every device is proven, a mere claim is ignored and a proven one takes the oldest place.
	p.mu.Lock()
	for _, d := range p.devices {
		d.Authenticated = true
	}
	p.mu.Unlock()
	p.saw(Device{Fingerprint: "CLAIM", IP: "127.0.0.1", Port: 1, Protocol: "https"})
	if known("CLAIM") || !known("DEVICE0") {
		t.Fatal("a claimed fingerprint displaced a proven device")
	}
	p.saw(Device{Fingerprint: "PROVEN", IP: "127.0.0.1", Port: 1, Protocol: "https", Authenticated: true})
	if !known("PROVEN") || known("DEVICE0") || !known("DEVICE1") {
		t.Fatal("a proven device did not take the oldest place")
	}
}

func TestARepeatedAnnouncementIsAnsweredOnceAtATime(t *testing.T) {
	bus := NewMemoryBus()
	p := startPeer(t, 0, "Alice", bus, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// The announcing device takes connections and does not say anything.
	conns := make(chan net.Conn, 8)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	member := bus.Join("127.0.0.1")
	defer member.Close()
	send := func(fp string, port int, ask bool) {
		t.Helper()
		data, _ := json.Marshal(Info{Alias: fp, Fingerprint: fp, Port: port, Protocol: "https", Announce: &ask})
		if err := member.Send(data); err != nil {
			t.Fatal(err)
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	next := func() net.Conn {
		t.Helper()
		select {
		case c := <-conns:
			return c
		case <-time.After(5 * time.Second):
			t.Fatal("the announcement was not answered")
			return nil
		}
	}
	for i := 0; i < 3; i++ {
		send("BOB", port, true)
	}
	send("LAST", port, false)
	first := next()
	waitUntil(t, "every announcement to be heard", func() bool { _, ok := p.Device("LAST"); return ok })
	select {
	case <-conns:
		t.Fatal("a repeated announcement got a second answer while the first was under way")
	case <-time.After(150 * time.Millisecond):
	}
	// Once that answer is over, the next announcement gets one again.
	first.Close()
	waitUntil(t, "the answer to end", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.answering) == 0 })
	send("BOB", port, true)
	next().Close()
}
