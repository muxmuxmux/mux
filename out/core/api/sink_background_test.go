package api

import (
	"testing"
	"time"
)

// TestSinkBackgroundWorkEndsBeforeShutdown: work a stored item started off the sink's goroutine is
// finished when Shutdown returns, and none starts once the core is stopping.
func TestSinkBackgroundWorkEndsBeforeShutdown(t *testing.T) {
	c, _ := newBareCore(t)
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	c.sinkBackground(func() {
		close(started)
		<-release
		close(finished)
	})
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the work did not start")
	}
	stopped := make(chan struct{})
	go func() {
		c.Shutdown()
		close(stopped)
	}()
	// The stopping core cancels its context first; the work is still running then.
	select {
	case <-c.ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown did not start")
	}
	select {
	case <-stopped:
		t.Fatal("Shutdown returned while the work was running")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(30 * time.Second):
		t.Fatal("Shutdown did not return after the work ended")
	}
	select {
	case <-finished:
	default:
		t.Fatal("Shutdown returned before the work ended")
	}
	ran := make(chan struct{}, 1)
	c.sinkBackground(func() { ran <- struct{}{} })
	select {
	case <-ran:
		t.Fatal("work started after Shutdown")
	case <-time.After(100 * time.Millisecond):
	}
}
