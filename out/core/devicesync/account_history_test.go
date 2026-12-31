package devicesync

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func accountHistoryFixtureChat() *ChatOptions {
	return &ChatOptions{
		Next:        func(context.Context, string) (*ChatMessage, error) { return nil, nil },
		Receive:     func(context.Context, Peer, ChatMessage) error { return nil },
		Acknowledge: func(context.Context, string, string) error { return nil },
	}
}

func TestPairedAccountHistoryUsesTheExactOwnDevice(t *testing.T) {
	ctx := t.Context()
	scope, generation := strings.Repeat("a", 64), strings.Repeat("b", 32)
	from, to := testHistory(), testHistory()
	type request struct {
		device, peer string
		query        AccountHistoryQuery
	}
	requests := make(chan request, 3)
	from.account = func(_ context.Context, device, peer string, query AccountHistoryQuery) (Batch[string], error) {
		requests <- request{device, peer, query}
		if query.Scope != scope {
			return Batch[string]{}, ErrUnavailable
		}
		return Batch[string]{Generation: generation, After: query.After, Cursor: query.After + 1,
			Changes: []string{"account-only page"}, Progress: "caught_up"}, nil
	}
	to.account = from.account
	a, b := from.openWithChat(t, accountHistoryFixtureChat()), to.openWithChat(t, accountHistoryFixtureChat())
	invite, err := a.InviteFor("Peer", testAddress, purposeBoth)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := b.Pair(ctx, "Local", invite.Invite, testAddress)
	if err != nil {
		t.Fatal(err)
	}
	reverse := a.Status().Peers[0]
	var applied int
	prepare := func(_ context.Context, device, peer string) (AccountHistoryQuery, error) {
		if device != reverse.ID || peer != paired.ID {
			t.Fatalf("prepared for different pairing")
		}
		return AccountHistoryQuery{Scope: scope}, nil
	}
	apply := func(_ context.Context, query AccountHistoryQuery, batch Batch[string]) error {
		applied++
		if query.Scope != scope || query.Version != 1 || len(batch.Changes) != 1 || batch.Changes[0] != "account-only page" {
			t.Fatalf("unexpected scoped page %+v", batch)
		}
		return nil
	}
	page, err := b.PullAccountHistory(ctx, paired.ID, prepare, apply)
	if err != nil || applied != 1 || page.Generation != generation || page.Progress != "caught_up" || to.count(paired.ID) != 0 {
		t.Fatalf("scoped pull = %+v, applied=%d, %v", page, applied, err)
	}
	got := <-requests
	if got.device != paired.ID || got.peer != reverse.ID || got.query.Scope != scope {
		t.Fatal("sender received a different authenticated binding")
	}
	to.allowed.Store(false)
	if _, err := b.PullAccountHistory(ctx, paired.ID, prepare, apply); !errors.Is(err, ErrPaused) || applied != 1 {
		t.Fatalf("paused device reapplied scoped history: applied=%d, %v", applied, err)
	}
	to.allowed.Store(true)
	if err := b.Unpair(paired.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PullAccountHistory(ctx, paired.ID, prepare, apply); !errors.Is(err, ErrPeerNotFound) || applied != 1 {
		t.Fatalf("revoked device reapplied scoped history: applied=%d, %v", applied, err)
	}
}

func TestPairedAccountHistoryLeavesOldPeersAndMessagesOnlyAlone(t *testing.T) {
	for _, purpose := range []string{purposeBoth, PurposeMessages} {
		t.Run(purpose, func(t *testing.T) {
			from, to := testHistory(), testHistory()
			to.account = func(context.Context, string, string, AccountHistoryQuery) (Batch[string], error) {
				return Batch[string]{}, errors.New("unexpected incoming projection")
			}
			a, b := from.openWithChat(t, accountHistoryFixtureChat()), to.openWithChat(t, accountHistoryFixtureChat())
			invitation, err := a.InviteFor("Peer", testAddress, purpose)
			if err != nil {
				t.Fatal(err)
			}
			peer, err := b.Pair(t.Context(), "Local", invitation.Invite, testAddress)
			if err != nil {
				t.Fatal(err)
			}
			prepare := func(context.Context, string, string) (AccountHistoryQuery, error) {
				return AccountHistoryQuery{Scope: strings.Repeat("a", 64)}, nil
			}
			apply := func(context.Context, AccountHistoryQuery, Batch[string]) error {
				t.Fatal("applied missing account history")
				return nil
			}
			want := ErrAccountHistoryUnsupported
			if purpose == PurposeMessages {
				want = ErrPeerNotFound
			}
			if _, err := b.PullAccountHistory(t.Context(), peer.ID, prepare, apply); !errors.Is(err, want) {
				t.Fatalf("account history error = %v, want %v", err, want)
			}
		})
	}
}
