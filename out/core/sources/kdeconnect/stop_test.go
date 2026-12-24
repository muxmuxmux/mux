package kdeconnect

import (
	"bytes"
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
