package directory

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// blockingTarget holds a directory page (the first, or the one from cursor) until released.
type blockingTarget struct {
	fakeTarget
	cursor           string
	entered, release chan struct{}
}

func newBlockingTarget(network, account string, people []string, cursor string) *blockingTarget {
	b := &blockingTarget{cursor: cursor, entered: make(chan struct{}), release: make(chan struct{})}
	b.network, b.account, b.people, b.list = network, account, people, true
	return b
}

func (b *blockingTarget) ListPage(ctx context.Context, cursor string, size int) (Page, error) {
	if cursor == b.cursor {
		close(b.entered)
		<-b.release
	}
	return b.fakeTarget.ListPage(ctx, cursor, size)
}

// While a pass is running, the steps it is about to reach are not reported as due now: the timer
// loop would wake again and again for work that is already under way (battery.md "Polls").
func TestNextDueLeavesOutStepsOfARunningPass(t *testing.T) {
	ctx := context.Background()
	st, clk := openStore(t), newClock()
	people := make([]string, 450)
	for i := range people {
		people[i] = fmt.Sprint("Member ", i)
	}
	slow := newBlockingTarget("slack", "slack:T1", people, "200")
	queued := &fakeTarget{network: "telegram", account: "telegram:fixtures", people: []string{"Alice"}, list: true}
	targets := []Target{slow}
	s := &Sync{Store: st, Targets: func() []Target { return targets }, Now: clk.now}
	if ran := s.RunDue(ctx); ran != 1 {
		t.Fatalf("first page: ran %d", ran)
	}
	clk.add(10 * time.Second)
	targets = []Target{slow, queued}
	now := clk.now().UnixMilli()
	if due := s.NextDue(ctx); due == 0 || due > now {
		t.Fatalf("the second page and the new account are due now, got %d", due-now)
	}
	done := make(chan int)
	go func() { done <- s.RunDue(ctx) }()
	<-slow.entered
	if due := s.NextDue(ctx); due != 0 && due <= now {
		t.Fatalf("a step of the running pass is reported due %v ago", time.Duration(now-due)*time.Millisecond)
	}
	close(slow.release)
	if ran := <-done; ran != 2 {
		t.Fatalf("the pass ran %d steps, want both accounts", ran)
	}
	if due := s.NextDue(ctx); due != clk.now().Add(10*time.Second).UnixMilli() {
		t.Fatalf("after the pass the third page is due after the pause, got %v", time.UnixMilli(due).Sub(clk.now()))
	}
}

// An account waits for the request in flight on its network, so it is not reported as due now
// until that request ends.
func TestNextDueWaitsForTheRequestInFlightOnTheNetwork(t *testing.T) {
	ctx := context.Background()
	st, clk := openStore(t), newClock()
	slow := newBlockingTarget("telegram", "telegram:first", []string{"Alice"}, "")
	other := &fakeTarget{network: "telegram", account: "telegram:second", people: []string{"Bob"}, list: true}
	s := &Sync{Store: st, Targets: func() []Target { return []Target{slow, other} }, Now: clk.now}
	done := make(chan int)
	go func() { done <- s.Trigger(ctx, "search", slow.account) }()
	<-slow.entered
	if due := s.NextDue(ctx); due != 0 {
		t.Fatalf("an account is reported due while its network is busy: %d", due)
	}
	if ran := s.RunDue(ctx); ran != 0 || other.calls != 0 {
		t.Fatalf("a second request ran on the busy network: %d steps, %d calls", ran, other.calls)
	}
	close(slow.release)
	if ran := <-done; ran != 1 {
		t.Fatalf("the triggered step ran %d times", ran)
	}
	if due := s.NextDue(ctx); due != clk.now().UnixMilli() {
		t.Fatalf("the second account is due once the network is free, got %d", due)
	}
}
