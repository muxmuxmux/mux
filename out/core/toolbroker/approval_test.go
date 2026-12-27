package toolbroker

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

// The user approves at the moment the waiting call gives up: Approve reports that the waiting call
// carries the action out, so that call must take the approval and run it.
func TestApprovalRacingTheEndOfTheWaitStillRuns(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Approve reads the clock while it holds the broker's lock. Ending the caller's context there
	// makes the waiting call stop waiting and queue for the lock before the approval is signalled.
	var armed atomic.Bool
	locked := func() bool {
		if f.b.mu.TryLock() {
			f.b.mu.Unlock()
			return false
		}
		return true
	}
	f.b.opts.Now = func() time.Time {
		if armed.Load() && locked() && armed.CompareAndSwap(true, false) {
			cancel()
			time.Sleep(50 * time.Millisecond)
		}
		return f.clk.now()
	}
	p, _ := f.b.Open(Session{Source: SourceMCPClient, ID: "race", Grant: fullGrant})
	done := make(chan *Result, 1)
	go func() {
		done <- f.b.Invoke(ctx, p, "mux.send_message", json.RawMessage(`{"profile_id":"p1","body":"hi"}`), "")
	}()
	card := waitCard(t, f.b, p.SessionKey())
	select {
	case <-done:
		t.Fatal("returned before the decision")
	case <-time.After(50 * time.Millisecond):
	}
	armed.Store(true)
	if ref, err := f.b.Approve(card.ID); err != nil || ref != "" {
		t.Fatalf("approve with a waiter = %q %v", ref, err)
	}
	r := <-done
	if r.Error != nil || len(f.sent) != 1 {
		t.Fatalf("approved while the wait ended = %+v sent=%d", r, len(f.sent))
	}
	if got, _ := f.b.Proposal(card.ID); got == nil || got.State != OpExecuted {
		t.Fatalf("proposal = %+v", got)
	}
}

// The user can decide as soon as the card appears, which is before the call that asked starts to
// wait. The approval still belongs to that call, and a decline still ends it.
func TestDecisionBeforeTheWaitStartsIsKept(t *testing.T) {
	for _, tc := range []struct {
		name    string
		decide  func(*Broker, string) error
		sent    int
		errType ErrorClass
	}{
		{"approve", func(b *Broker, id string) error {
			ref, err := b.Approve(id)
			if ref != "" {
				t.Error("approve handed out a ref although a call waits")
			}
			return err
		}, 1, ""},
		{"decline", (*Broker).Decline, 0, ErrDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			// The observer runs in the calling goroutine, between the card and the wait.
			f.b.opts.Observer = func(a Activity) {
				if a.Phase == PhaseProposal && a.Proposal.State == OpPending {
					if err := tc.decide(f.b, a.Proposal.ID); err != nil {
						t.Error(err)
					}
				}
			}
			p, _ := f.b.Open(Session{Source: SourceMCPClient, ID: "quick", Grant: fullGrant})
			r := f.b.Invoke(context.Background(), p, "mux.send_message", json.RawMessage(`{"profile_id":"p1","body":"hi"}`), "")
			var class ErrorClass
			if r.Error != nil {
				class = r.Error.Class
			}
			if class != tc.errType || len(f.sent) != tc.sent {
				t.Fatalf("result = %+v, sent %d", r.Error, len(f.sent))
			}
		})
	}
}
