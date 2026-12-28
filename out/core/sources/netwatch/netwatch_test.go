package netwatch

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestDebouncerGathersABurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		d := &debouncer{fn: func() { calls++ }}
		for i := 0; i < 5; i++ {
			d.signal()
		}
		time.Sleep(Settle)
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("%d changes for one burst", calls)
		}
		d.signal()
		d.stop()
		time.Sleep(Settle)
		synctest.Wait()
		if calls != 1 {
			t.Fatal("a stopped watcher reported a change")
		}
	})
}
