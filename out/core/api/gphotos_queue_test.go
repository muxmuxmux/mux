package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"most/core/sources/gphotos"
)

// gphotosQueueBlocker is a part that reads until it is stopped, so the parts behind it wait.
func gphotosQueueBlocker(name string, started chan<- struct{}) gphotosJob {
	return gphotosJob{name: name, run: func(ctx context.Context) (*gphotos.Part, gphotos.Counts, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, gphotos.Counts{}, ctx.Err()
	}}
}

// gphotosQueueIdle waits until no part is running or waiting.
func gphotosQueueIdle(t *testing.T, c *Core) {
	t.Helper()
	waitUntil(t, func() bool {
		c.gphotos.mu.Lock()
		defer c.gphotos.mu.Unlock()
		return c.gphotos.workers == 0
	})
}

// A watched folder hands every part's descriptor over at once, and the core keeps its own
// duplicate of each until the part is read. Stop and Forget close the duplicates of the parts that
// were still waiting. The pipe's writer sees its last reader go.
func TestGPhotosStopClosesWaitingImports(t *testing.T) {
	for _, method := range []string{"gphotos.cancel", "gphotos.forget"} {
		t.Run(method, func(t *testing.T) {
			c, _ := newBareCore(t)
			call(t, c, "gphotos.set_settings", map[string]any{"parallel": 1})
			started := make(chan struct{}, 1)
			if !c.gphotosEnqueue(gphotosQueueBlocker("takeout-20261124T000000Z-001.zip", started)) {
				t.Fatal("the first part was not queued")
			}
			<-started
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			res := call(t, c, "gphotos.import", map[string]any{"fd": r.Fd(), "name": "takeout-20261124T000000Z-002.zip", "origin": "folder"})
			r.Close()
			if string(res) != `{"queued":true}` {
				t.Fatalf("import: %s", res)
			}
			if _, err = w.Write([]byte("x")); err != nil {
				t.Fatalf("the waiting part lost its descriptor before Stop: %v", err)
			}
			call(t, c, method, nil)
			if _, err = w.Write([]byte("x")); !errors.Is(err, syscall.EPIPE) {
				t.Errorf("the waiting part's descriptor is still open: write error %v", err)
			}
			gphotosQueueIdle(t, c)
		})
	}
}

// Lowering Parts at once while parts are being read: the parts already running finish, and from
// then on only the new number run side by side.
func TestPartsAtOnceLoweredWhileRunning(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "gphotos.set_settings", map[string]any{"parallel": 3})
	started := make(chan struct{}, 3)
	// Seed the three initial parts together so the cap-lowering check starts with all three active.
	c.gphotos.mu.Lock()
	c.gphotos.queued = make(map[string]bool, 3)
	for i := 1; i <= 3; i++ {
		name := "takeout-20261124T000000Z-00" + strconv.Itoa(i) + ".zip"
		c.gphotos.queued[name] = true
		c.gphotos.queue = append(c.gphotos.queue, gphotosQueueBlocker(name, started))
	}
	c.gphotosStartWorkersLocked()
	c.gphotos.mu.Unlock()
	startDeadline := time.NewTimer(5 * time.Second)
	defer startDeadline.Stop()
	for i := range 3 {
		select {
		case <-started:
		case <-startDeadline.C:
			t.Fatalf("started %d of 3 initial parts", i)
		}
	}
	var active, most atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	defer free()
	for i := 4; i <= 6; i++ {
		queued := c.gphotosEnqueue(gphotosJob{name: "takeout-20261124T000000Z-00" + strconv.Itoa(i) + ".zip",
			run: func(context.Context) (*gphotos.Part, gphotos.Counts, error) {
				most.Store(max(most.Load(), active.Add(1)))
				<-release
				active.Add(-1)
				return nil, gphotos.Counts{}, nil
			}})
		if !queued {
			t.Fatal("a later part was not queued")
		}
	}
	call(t, c, "gphotos.set_settings", map[string]any{"parallel": 1})
	// The three running parts end; their workers take the waiting parts only as the setting allows.
	c.gphotos.mu.Lock()
	c.gphotosCancelAllLocked()
	c.gphotos.mu.Unlock()
	waitUntil(t, func() bool {
		c.gphotos.mu.Lock()
		defer c.gphotos.mu.Unlock()
		return c.gphotos.workers == 1 && active.Load() == 1
	})
	free()
	gphotosQueueIdle(t, c)
	if most.Load() != 1 {
		t.Errorf("%d parts ran side by side with Parts at once set to 1", most.Load())
	}
}

// Shutdown returns only once a part that was being read has stopped, so the part never writes
// after the store closes.
func TestGPhotosShutdownWaitsForTheRunningPart(t *testing.T) {
	c, _ := newBareCore(t)
	started := make(chan struct{}, 1)
	returned := make(chan struct{})
	ended := make(chan struct{})
	var early atomic.Bool
	queued := c.gphotosEnqueue(gphotosJob{name: "takeout-20261124T000000Z-001.zip",
		run: func(ctx context.Context) (*gphotos.Part, gphotos.Counts, error) {
			defer close(ended)
			started <- struct{}{}
			<-ctx.Done()
			// What the part still does after it was stopped: Shutdown must not return meanwhile.
			select {
			case <-returned:
				early.Store(true)
			case <-time.After(500 * time.Millisecond):
			}
			return nil, gphotos.Counts{}, ctx.Err()
		}})
	if !queued {
		t.Fatal("the part was not queued")
	}
	<-started
	c.Shutdown()
	close(returned)
	<-ended
	if early.Load() {
		t.Fatal("Shutdown returned while a part was still being read")
	}
}

// Shutdown ends an import that is still being streamed, instead of waiting for the end of the
// archive: here one that never ends and holds no sidecar.
func TestGPhotosShutdownEndsAStreamedImport(t *testing.T) {
	c, _ := newBareCore(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	fed := make(chan struct{})
	go func() {
		defer close(fed)
		tw := tar.NewWriter(gzip.NewWriter(w))
		if err := tw.WriteHeader(&tar.Header{Name: "Takeout/Google Photos/Trip/long.mp4", Typeflag: tar.TypeReg, Mode: 0o600, Size: 1 << 40}); err != nil {
			return
		}
		chunk := make([]byte, 1<<20)
		for {
			if _, err := tw.Write(chunk); err != nil {
				return
			}
		}
	}()
	call(t, c, "gphotos.import", map[string]any{"fd": int(r.Fd()), "name": "takeout-20261124T000000Z-001.tgz"})
	r.Close()
	waitUntil(t, func() bool {
		c.gphotos.mu.Lock()
		defer c.gphotos.mu.Unlock()
		return len(c.gphotos.running) == 1
	})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		c.Shutdown()
	}()
	select {
	case <-stopped:
	case <-time.After(20 * time.Second):
		w.Close() // ends the archive, so the core can stop
		t.Fatal("Shutdown waited for a streamed import")
	}
	<-fed
	w.Close()
}
