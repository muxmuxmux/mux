package kdeconnect

import (
	"bytes"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// gateWriter holds the first log line containing marker until release is closed.
type gateWriter struct {
	marker  string
	reached chan struct{}
	release chan struct{}
	once    sync.Once
	opened  sync.Once
}

func (g *gateWriter) open() { g.opened.Do(func() { close(g.release) }) }

func (g *gateWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(g.marker)) {
		g.once.Do(func() {
			close(g.reached)
			<-g.release
		})
	}
	return len(p), nil
}

func TestStopDoesNotWaitForAHostNameLookup(t *testing.T) {
	looking := make(chan string, 1)
	var end func()
	phone := newSupervisedPeer(t, func(o *Options) {
		o.Addresses = []string{"desk.example.com"}
		ctx, cancel := context.WithCancel(context.Background())
		end = cancel
		// A name server that never answers.
		o.LookupIP = func(lookup context.Context, host string) ([]net.IP, error) {
			looking <- host
			select {
			case <-lookup.Done():
				return nil, lookup.Err()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	})
	t.Cleanup(end)
	select {
	case host := <-looking:
		if host != "desk.example.com" {
			t.Fatalf("looked up %q", host)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the added host was not looked up")
	}
	stopped := make(chan struct{})
	go func() {
		phone.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop waits for the lookup")
	}
}

func TestAnAddedHostNameGetsTheAnnouncement(t *testing.T) {
	desk := newPeer(t, "Laptop", "laptop", nil, nil)
	_, port, err := net.SplitHostPort(desk.UDPAddr())
	if err != nil {
		t.Fatal(err)
	}
	phone := newSupervisedPeer(t, func(o *Options) {
		o.Addresses = []string{net.JoinHostPort("desk.example.com", port)}
		o.LookupIP = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil }
	})
	waitFor(t, "the computer to connect", func() bool { d, ok := phone.Device(desk.ID()); return ok && d.Reachable })
}

func TestStopWaitsForALinkThatConnectedWhileStopping(t *testing.T) {
	desk := newPeer(t, "Laptop", "laptop", nil, nil)
	// The phone pauses right after it added the link, before the link's reader runs.
	gate := &gateWriter{marker: "device connected", reached: make(chan struct{}), release: make(chan struct{})}
	phone := newSupervisedPeer(t, func(o *Options) { o.Log = zerolog.New(gate) })
	t.Cleanup(gate.open)
	if err := desk.AnnounceTo(phone.UDPAddr()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("the link was never added")
	}
	stopped := make(chan struct{})
	go func() {
		phone.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a link it closed had not started its reader")
	case <-time.After(150 * time.Millisecond):
	}
	gate.open()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop never returned")
	}
}
