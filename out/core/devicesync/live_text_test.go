package devicesync

import (
	"context"
	"testing"
	"time"
)

func TestDeviceSyncLiveTextDoesNotWaitForHistory(t *testing.T) {
	phoneHistory := testHistory()
	for range maxBatchRecords * maxBatchesPerRun {
		phoneHistory.add("history fixture")
	}
	phoneHistory.liveText = &LiveTextOptions[string]{Export: func(_ context.Context, ref LiveTextRef) (*LiveText[string], error) {
		return &LiveText[string]{"fixture", "live fixture", ref.ObservedAt, ref.Code}, nil
	}}
	macHistory := testHistory()
	received := make(chan LiveText[string], 2)
	macHistory.liveText = &LiveTextOptions[string]{Receive: func(ctx context.Context, _ string, text LiveText[string]) error {
		select {
		case received <- text:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	chat := &ChatOptions{
		Next:        func(context.Context, string) (*ChatMessage, error) { return nil, nil },
		Receive:     func(context.Context, Peer, ChatMessage) error { return nil },
		Acknowledge: func(context.Context, string, string) error { return nil },
	}
	phone, mac := phoneHistory.openWithChat(t, chat), macHistory.openWithChat(t, chat)
	invite, err := phone.InviteFor("Fixture phone", testAddress, purposeBoth)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := mac.Pair(t.Context(), "Fixture Mac", invite.Invite, testAddress)
	if err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		for _, peer := range phone.peers {
			return peer.liveTextReady
		}
		return false
	})
	blocked := make(chan struct{}, 1)
	blockHistory := func(ctx context.Context) error {
		select {
		case blocked <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}
	phoneHistory.block.Store(&blockHistory)
	if err := mac.Sync(peer.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocked:
	case <-time.After(4 * time.Second):
		t.Fatal("history was not blocked")
	}
	phone.QueueLiveText(LiveTextRef{ItemID: 1, ObservedAt: time.Now().UnixMilli(), Code: true})
	select {
	case text := <-received:
		if text.Change != "live fixture" || !text.Code {
			t.Fatal("incorrect live text envelope")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("live arrival waited on history")
	}
}
