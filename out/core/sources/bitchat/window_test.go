package bitchat

import (
	"fmt"
	"math/rand"
	"testing"
)

// TestReplayWindowMatchesAModel drives the sliding replay window with nonces in and out of order
// and compares every decision with a plain record of what was accepted.
func TestReplayWindowMatchesAModel(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for round := 0; round < 200; round++ {
		s := &session{}
		accepted := map[uint64]bool{}
		var highest uint64
		any := false
		base := uint64(rnd.Intn(5000))
		for step := 0; step < 400; step++ {
			var n uint64
			switch rnd.Intn(10) {
			case 0: // a long jump ahead, sometimes past the whole window
				n = highest + uint64(rnd.Intn(3*replayWindowSize))
			case 1, 2: // around the window's far edge
				n = base
				if edge := highest - replayWindowSize; highest >= replayWindowSize+2 {
					n = edge - 2 + uint64(rnd.Intn(5))
				}
			case 3, 4, 5: // reordered, a little behind
				n = highest - min(highest, uint64(rnd.Intn(200)))
			default: // the next few
				n = highest + uint64(rnd.Intn(3))
			}
			want := !any || n > highest || (highest-n < replayWindowSize && !accepted[n])
			if got := s.nonceFresh(n); got != want {
				t.Fatalf("round %d step %d: nonce %d with highest %d: fresh = %v, want %v", round, step, n, highest, got, want)
			}
			if !want {
				continue
			}
			s.markNonce(n)
			accepted[n] = true
			if !any || n > highest {
				highest, any = n, true
			}
			if s.nonceFresh(n) {
				t.Fatalf("round %d step %d: nonce %d is fresh again right after it was accepted", round, step, n)
			}
		}
	}
}

func TestSeenSetForgetsByAgeAndCapacity(t *testing.T) {
	s := newSeenSet()
	if s.check("a", 0) || !s.check("a", dedupMaxAge) {
		t.Fatal("a key was not remembered up to the age limit")
	}
	if s.check("a", dedupMaxAge+1) {
		t.Fatal("a key older than the age limit still counted as seen")
	}
	// The check above recorded "a" again; filling the set pushes the oldest keys out.
	now := int64(dedupMaxAge + 1)
	for i := 0; i < dedupCapacity; i++ {
		if s.check(fmt.Sprintf("key %d", i), now) {
			t.Fatalf("new key %d counted as seen", i)
		}
	}
	if len(s.m) != dedupCapacity || s.ll.Len() != dedupCapacity {
		t.Fatalf("the set holds %d keys in a list of %d, want %d", len(s.m), s.ll.Len(), dedupCapacity)
	}
	if s.check("a", now) {
		t.Fatal("the oldest key survived a full set")
	}
}

func TestReassemblerLimits(t *testing.T) {
	part := func(id byte, index, total uint16, size int) *Fragment {
		return &Fragment{ID: [8]byte{id}, Index: index, Total: total, OriginalType: TypeMessage, Data: make([]byte, size)}
	}
	sender := PeerID{1}

	// An unfinished assembly is dropped after its timeout, so its late last piece completes nothing.
	r := newReassembler()
	if r.add(sender, part(1, 0, 2, 10), 0) != nil {
		t.Fatal("half a frame was returned")
	}
	if r.add(sender, part(1, 1, 2, 10), assemblyTimeout+1) != nil {
		t.Fatal("a piece completed an assembly that had timed out")
	}
	if frame := r.add(sender, part(1, 0, 2, 10), assemblyTimeout+2); len(frame) != 20 {
		t.Fatalf("the restarted assembly gave %d bytes, want 20", len(frame))
	}

	// A repeated piece does not count twice.
	r = newReassembler()
	r.add(sender, part(2, 0, 2, 10), 0)
	if r.add(sender, part(2, 0, 2, 10), 0) != nil {
		t.Fatal("a repeated piece completed the frame")
	}

	// Pieces that add up to more than the original type's largest frame drop the assembly.
	r = newReassembler()
	limit := MaxFrameBytes(TypeMessage)
	r.add(sender, part(3, 0, 3, limit), 0)
	if r.add(sender, part(3, 1, 3, 1), 0) != nil || len(r.m) != 0 {
		t.Fatalf("an oversized assembly was kept: %d open", len(r.m))
	}

	// Only maxAssemblies are open at once; the oldest makes room.
	r = newReassembler()
	for i := 0; i <= maxAssemblies; i++ {
		r.add(PeerID{byte(i), byte(i >> 8), 1}, part(4, 0, 2, 1), int64(i))
	}
	if len(r.m) != maxAssemblies {
		t.Fatalf("%d assemblies open, want %d", len(r.m), maxAssemblies)
	}
	if r.add(PeerID{0, 0, 1}, part(4, 1, 2, 1), maxAssemblies) != nil {
		t.Fatal("the oldest assembly was not the one dropped")
	}
}
