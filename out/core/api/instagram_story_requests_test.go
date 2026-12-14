package api

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestInstagramStoryRequestSharesOnlyAnExactActiveRead(t *testing.T) {
	var requests instagramStoryRequests
	request, started := requests.start(context.Background(), "account-a", "ig:item-a")
	if !started {
		t.Fatal("first active read did not start")
	}
	duplicate, started := requests.start(context.Background(), "account-a", "ig:item-a")
	if started || duplicate != request {
		t.Fatal("duplicate did not join the existing read")
	}
	busy, started := requests.start(context.Background(), "account-a", "ig:item-b")
	if started || busy.key == "ig:item-b" {
		t.Fatal("a different item started or was reported as the active read")
	}
	other, started := requests.start(context.Background(), "account-b", "ig:item-b")
	if !started || other == request {
		t.Fatal("one account blocked a different account")
	}
	waiter, cancel := context.WithCancel(context.Background())
	cancel()
	if err := request.wait(waiter); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled caller got %v", err)
	}
	providerFailure := errors.New("fixture provider failure")
	requests.finish("account-a", request, providerFailure)
	if err := duplicate.wait(context.Background()); !errors.Is(err, providerFailure) {
		t.Fatalf("coalesced caller got %v", err)
	}
	requests.finish("account-b", other, nil)
	if len(requests.active) != 0 {
		t.Fatal("finished operations left account leases behind")
	}
}

func TestInstagramSettledSelectionCancelsOldReadAndAdmitsNewItem(t *testing.T) {
	var viewers instagramStoryViewers
	var requests instagramStoryRequests
	account := "instagram:fixture"
	a := instagramStorySelection{Viewer: "viewer", PersonID: 1, Key: "ig:item-a", ActiveProfile: "profile"}
	b := a
	b.Key = "ig:item-b"
	oldRevision := viewers.selectStory(context.Background(), a)
	oldCtx, ok := viewers.contextFor(a, oldRevision)
	if !ok {
		t.Fatal("first selection was not bound")
	}
	old, started := requests.start(oldCtx, account, a.Key)
	if !started {
		t.Fatal("first item did not start")
	}
	newRevision := viewers.selectStory(context.Background(), b)
	if oldCtx.Err() != context.Canceled {
		t.Fatal("leaving A left its request able to start another transport phase")
	}
	if _, ok := viewers.contextFor(a, oldRevision); ok {
		t.Fatal("stale A selection was accepted")
	}
	if _, ok := viewers.contextFor(a, newRevision); ok {
		t.Fatal("B selection authorized a different item")
	}
	newCtx, ok := viewers.contextFor(b, newRevision)
	if !ok {
		t.Fatal("B selection unavailable")
	}
	done := make(chan error, 1)
	go func() {
		request, started, err := requests.startCurrent(newCtx, account, b.Key)
		if err == nil && !started {
			err = errors.New("B shared a different story's result")
		}
		if started {
			requests.finish(account, request, nil)
		}
		done <- err
	}()
	requests.finish(account, old, oldCtx.Err())
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("previous cancellation blocked the current request")
	}
	viewers.clear(b.Viewer)
	if newCtx.Err() != context.Canceled {
		t.Fatal("closing the viewer left its request eligible")
	}
}

type waitObservedContext struct {
	context.Context
	doneObserved chan struct{}
	once         sync.Once
}

func (c *waitObservedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.doneObserved) })
	return c.Context.Done()
}

func TestInstagramReturningToSameStoryWaitsForCanceledOwner(t *testing.T) {
	var requests instagramStoryRequests
	const account, key = "instagram:fixture", "ig:item-a"
	oldCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old, started := requests.start(oldCtx, account, key)
	if !started {
		t.Fatal("first viewer did not acquire the story")
	}
	cancel()
	current := &waitObservedContext{Context: context.Background(), doneObserved: make(chan struct{})}
	result := make(chan bool, 1)
	go func() {
		request, started, err := requests.startCurrent(current, account, key)
		if started {
			requests.finish(account, request, nil)
		}
		result <- started && request != old && err == nil
	}()
	select {
	case <-current.doneObserved:
	case <-result:
		t.Fatal("new viewer followed the canceled request")
	case <-time.After(time.Second):
		t.Fatal("new viewer did not wait on the canceled owner's slot")
	}
	requests.finish(account, old, context.Canceled)
	select {
	case started := <-result:
		if !started {
			t.Fatal("new viewer did not reacquire the exact story")
		}
	case <-time.After(time.Second):
		t.Fatal("new viewer remained blocked after cancellation completed")
	}
}
