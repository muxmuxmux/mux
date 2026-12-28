package api

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A model downloaded by an earlier run is loaded at start, and the Settings row says so
// (suggested-replies.md "Settings": "Ready · 31 MB" while it is on).
func TestReplyLanguageModelReadyAfterRestart(t *testing.T) {
	dir := t.TempDir()
	c, _ := newBareCoreAt(t, dir, nil, nil)
	waitReplies(t, c)
	pinFake(t, c, fakeLMFiles(t), false)
	call(t, c, "replies.set", map[string]any{"language_model": true})
	waitLM(t, c, lmReady)
	waitReplies(t, c)
	c.Shutdown()

	c, _ = newBareCoreAt(t, dir, nil, nil)
	if st := waitLM(t, c, lmReady); st.Size == 0 || st.Error != "" {
		t.Fatalf("after a restart: %+v", st)
	}
	if got := c.replyEmbedder().Name(); got != "lex1*0.70+"+replyLM.name {
		t.Fatalf("embedder after a restart: %s", got)
	}
}

// lmStateForTest reads the model's state fields under their lock.
func lmStateForTest(c *Core) (state string, loaded, running bool) {
	c.lm.mu.Lock()
	defer c.lm.mu.Unlock()
	return c.lm.state, c.lm.model != nil, c.lm.cancel != nil
}

// A run stopped by turning the model off must not load its model afterwards: the lexical vectors
// serve alone while it is off.
func TestReplyLanguageModelStoppedLoadIsDropped(t *testing.T) {
	dir := t.TempDir()
	c, _ := newBareCoreAt(t, dir, nil, nil)
	waitReplies(t, c)
	pinFake(t, c, fakeLMFiles(t), false)
	call(t, c, "replies.set", map[string]any{"language_model": true})
	waitLM(t, c, lmReady)
	waitReplies(t, c)
	path := filepath.Join(c.lmDir(), replyLM.file)

	// The same file, loaded by a run that was stopped while it read it.
	c.lm.mu.Lock()
	c.lm.model, c.lm.state = nil, lmOff
	c.lm.mu.Unlock()
	ctx, cancel := context.WithCancel(c.ctx)
	cancel()
	if err := c.loadLM(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped load answered %v", err)
	}
	if state, loaded, _ := lmStateForTest(c); loaded || state != lmOff {
		t.Fatalf("a stopped load left state %q, loaded %t", state, loaded)
	}
	if got := c.replyEmbedder().Name(); got != "lex1" {
		t.Fatalf("embedder after a stopped load: %s", got)
	}
}

// Turning the model off and on again while a run is still finishing starts a second run. The first
// run must leave the second one's state alone, and their steps must not overlap: both write the
// same download files.
func TestReplyLanguageModelStoppedRunLeavesTheNextRunAlone(t *testing.T) {
	c, _ := newBareCore(t)
	waitReplies(t, c)

	start := func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(c.ctx)
		c.lm.mu.Lock()
		c.lm.cancel, c.lm.state = cancel, lmDownloading
		c.lm.mu.Unlock()
		return ctx, cancel
	}
	var inStep, overlapped atomic.Int32
	firstEntered, firstRelease, firstDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	secondRelease, secondDone := make(chan struct{}), make(chan struct{})
	releaseFirst, releaseSecond := sync.OnceFunc(func() { close(firstRelease) }), sync.OnceFunc(func() { close(secondRelease) })
	// A failed check must not leave a step blocked: shutdown waits for the runs.
	t.Cleanup(func() { releaseFirst(); releaseSecond() })

	ctx1, cancel1 := start()
	c.runLM(ctx1, func(context.Context) error {
		defer close(firstDone)
		if inStep.Add(1) > 1 {
			overlapped.Store(1)
		}
		close(firstEntered)
		<-firstRelease
		inStep.Add(-1)
		return errors.New("the first run was stopped")
	})
	<-firstEntered
	// Off: syncLanguageModel stops the run and clears its state under the lock.
	c.lm.mu.Lock()
	cancel1()
	c.lm.cancel, c.lm.state = nil, lmOff
	c.lm.mu.Unlock()
	// On again, before the first run has finished.
	ctx2, _ := start()
	c.runLM(ctx2, func(context.Context) error {
		defer close(secondDone)
		if inStep.Add(1) > 1 {
			overlapped.Store(1)
		}
		<-secondRelease
		inStep.Add(-1)
		return nil
	})
	// The second step would have started by now if nothing held it back.
	time.Sleep(100 * time.Millisecond)
	releaseFirst()
	<-firstDone
	// The first run has recorded how it ended once the second step can start.
	deadline := time.Now().Add(10 * time.Second)
	for inStep.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if overlapped.Load() != 0 {
		t.Fatal("the two runs' steps overlapped")
	}
	if state, _, running := lmStateForTest(c); state != lmDownloading || !running {
		t.Fatalf("the stopped run changed the next run's state to %q, running %t", state, running)
	}
	releaseSecond()
	<-secondDone
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if state, _, running := lmStateForTest(c); state == lmReady && !running {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	state, _, running := lmStateForTest(c)
	t.Fatalf("the second run ended in state %q, running %t", state, running)
}

// A sync that cannot read the settings, as one that runs while the core stops, must not take the
// model for switched off: the downloaded files stay, and so does the loaded model.
func TestReplyLanguageModelKeptWhenSettingsCannotBeRead(t *testing.T) {
	c, _ := newBareCore(t)
	waitReplies(t, c)
	pinFake(t, c, fakeLMFiles(t), false)
	call(t, c, "replies.set", map[string]any{"language_model": true})
	waitLM(t, c, lmReady)
	waitReplies(t, c)
	path := filepath.Join(c.lmDir(), replyLM.file)

	// The stopping core cancels its context, so the settings read fails.
	c.cancel()
	c.syncLanguageModel()
	if !fileExists(path) {
		t.Fatal("the downloaded model was deleted by a sync that could not read the settings")
	}
	if state, loaded, _ := lmStateForTest(c); !loaded || state != lmReady {
		t.Fatalf("a sync that could not read the settings left state %q, loaded %t", state, loaded)
	}
}
