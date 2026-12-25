package api

import (
	"testing"
	"time"
)

// A directory run holds back the next pass only for the length of its own pass. While it still
// records correspondents, a step that comes due starts a pass of its own (directory.md).
func TestDirectoryRunFreesNextPassAfterItsOwn(t *testing.T) {
	c, _ := newBareCore(t)
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", what)
	}
	idle := func() bool { return !c.dir.running.Load() && !c.dir.afterPass.Load() }
	lastRecorded := func() string {
		last, err := c.Store.SourceState(c.ctx, "people", "correspondents/last")
		if err != nil {
			t.Fatal(err)
		}
		return last
	}
	// Correspondents were last recorded two hours ago, so the next run records them again.
	long := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	for attempt := 0; ; attempt++ {
		waitFor("the directory to be idle", idle)
		if err := c.Store.SetSourceState(c.ctx, "people", "correspondents/last", long); err != nil {
			t.Fatal(err)
		}
		// An open transaction holds every other write back: the run gets as far as recording
		// correspondents and waits there.
		tx, err := c.db.RawDB.BeginTx(c.ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !idle() || lastRecorded() != long {
			// A run of the core's own got in between; start over once it is done.
			_ = tx.Rollback()
			if attempt == 20 {
				t.Fatal("the directory never stayed idle")
			}
			continue
		}
		c.runDirectory("test")
		// The run cannot end before the transaction does. Until then it must let a pass start.
		reached, freed := false, false
		for deadline := time.Now().Add(5 * time.Second); !(reached && freed) && time.Now().Before(deadline); {
			reached, freed = c.dir.afterPass.Load(), !c.dir.running.Load()
			time.Sleep(5 * time.Millisecond)
		}
		if err = tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if !reached {
			t.Fatal("the run never reached its work after the pass")
		}
		if !freed {
			t.Fatal("the run still held back the next pass after its own was over")
		}
		break
	}
	waitFor("the run to end", func() bool { return idle() && lastRecorded() != long })
}
