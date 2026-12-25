package directory

import (
	"fmt"
	"testing"
)

// Accounts spread over the whole window (directory.md "Sync modes"): each keeps its own offset
// within ±Jitter, and the offsets do not bunch together.
func TestJitterSpreadsAccountsAcrossTheWindow(t *testing.T) {
	lo, hi := Jitter, -Jitter
	for i := range 200 {
		account := fmt.Sprint("telegram:", 1000+i)
		j := jitter(account)
		if j < -Jitter || j >= Jitter {
			t.Fatalf("jitter of %s is %v, outside ±%v", account, j, Jitter)
		}
		if j != jitter(account) {
			t.Fatalf("jitter of %s is not stable", account)
		}
		lo, hi = min(lo, j), max(hi, j)
	}
	if hi-lo < Jitter {
		t.Fatalf("200 accounts fall within %v of each other (%v to %v)", hi-lo, lo, hi)
	}
}
