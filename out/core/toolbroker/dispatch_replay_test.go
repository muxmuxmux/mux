package toolbroker

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

const syntheticWrite = "mux.synthetic_write"

var syntheticArgs = json.RawMessage(`{"profile_id":"p1","request_id":"first","target":9007199254740992}`)

func openSyntheticWrite(t *testing.T, b *Broker, policy Policy, prepare func(), execute func(*Call) (*Result, error)) Principal {
	t.Helper()
	b.MustRegister(RegistryMux, Tool{
		Name: syntheticWrite, Scopes: []Scope{ScopeChatSend}, Group: GroupSend, Approval: ApprovalAlways,
		Prepare: func(context.Context, *Call) (*Review, error) {
			if prepare != nil {
				prepare()
			}
			return &Review{Summary: "Synthetic write"}, nil
		},
		Execute: func(_ context.Context, call *Call, _ *Review) (*Result, error) { return execute(call) },
	})
	p, err := b.Open(Session{ID: "test-client", Source: SourceMCPClient,
		Grant: Grant{Profiles: []string{"p1"}, Scopes: []Scope{ScopeChatSend}, Policy: policy}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAllowedWriteReplaysExactOperation(t *testing.T) {
	ctx := context.Background()
	b := New(Options{})
	prepares, writes := 0, 0
	var operation string
	p := openSyntheticWrite(t, b, Policy{GroupSend: DecisionAllow}, func() { prepares++ }, func(c *Call) (*Result, error) {
		writes++
		operation = c.OperationID
		r := &Result{}
		return r, r.SetData(map[string]string{"operation_id": operation, "status": "queued"})
	})
	first := b.Invoke(ctx, p, syntheticWrite, syntheticArgs, "")
	if first.Error != nil || first.Proposal != nil || operation == "" {
		t.Fatalf("first result = %+v", first)
	}
	if err := b.SetPolicy(p, Policy{GroupSend: DecisionAsk}); err != nil {
		t.Fatal(err)
	}
	// Key order is immaterial. Replaying a settled automatic call may not make a new approval card.
	reordered := json.RawMessage(`{"target":9007199254740992,"request_id":"first","profile_id":"p1"}`)
	again := b.Propose(ctx, p, syntheticWrite, reordered)
	if again.Error != nil || again.Proposal != nil || string(again.Data) != string(first.Data) || prepares != 1 || writes != 1 {
		t.Fatalf("replayed result = %+v, prepares %d, writes %d", again, prepares, writes)
	}
	changed := json.RawMessage(`{"profile_id":"p1","request_id":"first","target":9007199254740993}`)
	if r := b.Invoke(ctx, p, syntheticWrite, changed, ""); r.Error == nil || r.Error.Class != ErrInvalidArgument || writes != 1 {
		t.Fatalf("changed request = %+v, writes %d", r, writes)
	}
	op, err := b.Operation(p, operation)
	if err != nil || op.State != OpExecuted || op.Outcome == nil || string(op.Outcome.Data) != string(first.Data) {
		t.Fatalf("operation = %+v, err = %v", op, err)
	}
	next, err := b.Update(p, fullGrant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Operation(next, operation); err == nil {
		t.Fatal("automatic outcome retained access after its grant epoch ended")
	}
	if r := b.Invoke(ctx, next, syntheticWrite, syntheticArgs, ""); r.Error == nil || r.Error.Class != ErrUnauthorized || writes != 1 {
		t.Fatalf("old request under new grant = %+v, writes %d", r, writes)
	}
}

func TestAllowedWriteConcurrentReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b := New(Options{})
	duringPrepare, proceedToExecute := make(chan struct{}), make(chan struct{})
	duringExecute, finishExecute := make(chan struct{}), make(chan struct{})
	p := openSyntheticWrite(t, b, Policy{GroupSend: DecisionAllow}, func() {
		close(duringPrepare)
		select {
		case <-proceedToExecute:
		case <-ctx.Done():
		}
	}, func(c *Call) (*Result, error) {
		close(duringExecute)
		select {
		case <-finishExecute:
		case <-ctx.Done():
		}
		return nil, Errorf(ErrTemporarilyUnavailable, "synthetic outcome could not be confirmed")
	})
	done := make(chan *Result, 1)
	go func() { done <- b.Invoke(ctx, p, syntheticWrite, syntheticArgs, "") }()
	for _, phase := range []struct{ entered, next chan struct{} }{
		{duringPrepare, proceedToExecute}, {duringExecute, finishExecute},
	} {
		select {
		case <-phase.entered:
		case <-ctx.Done():
			t.Fatal("first call did not reach expected phase")
		}
		r := b.Invoke(ctx, p, syntheticWrite, syntheticArgs, "")
		if r.Error == nil || r.Error.Class != ErrBusy || r.Proposal != nil {
			t.Fatalf("concurrent replay = %+v", r)
		}
		close(phase.next)
	}
	first := <-done
	replayed := b.Invoke(ctx, p, syntheticWrite, syntheticArgs, "")
	if first.Error == nil || first.Error.Class != ErrTemporarilyUnavailable ||
		replayed.Error == nil || *replayed.Error != *first.Error {
		t.Fatalf("uncertain outcome first = %+v, replay = %+v", first.Error, replayed.Error)
	}
}

func TestWriteRechecksAuthorizationAfterPrepare(t *testing.T) {
	for _, tc := range []struct {
		name    string
		review  bool
		revoke  func(*Broker, Principal) error
		errType ErrorClass
	}{
		{"allowed grant revoked", false, func(b *Broker, p Principal) error {
			b.Close(p)
			return nil
		}, ErrUnauthorized},
		{"reviewed grant updated", true, func(b *Broker, p Principal) error {
			_, err := b.Update(p, Grant{Profiles: []string{"p1"}})
			return err
		}, ErrUnauthorized},
		{"allowed policy changed", false, func(b *Broker, p Principal) error {
			return b.SetPolicy(p, Policy{GroupSend: DecisionAsk})
		}, ErrDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			b := New(Options{})
			policy, prepareToRevoke := Policy{GroupSend: DecisionAllow}, 1
			if tc.review {
				policy[GroupSend], prepareToRevoke = DecisionAsk, 2
			}
			prepares, writes := 0, 0
			var p Principal
			var revokeErr error
			p = openSyntheticWrite(t, b, policy, func() {
				prepares++
				if prepares == prepareToRevoke {
					revokeErr = tc.revoke(b, p)
				}
			}, func(*Call) (*Result, error) {
				writes++
				return &Result{}, nil
			})
			args := json.RawMessage(`{"profile_id":"p1","target":7}`)
			out := b.Propose(ctx, p, syntheticWrite, args)
			if tc.review {
				if out.Proposal == nil {
					t.Fatalf("missing review: %+v", out)
				}
				ref, err := b.Approve(out.Proposal.ID)
				if err != nil {
					t.Fatal(err)
				}
				out = b.ExecuteApproved(ctx, ref)
			}
			if revokeErr != nil || out.Error == nil || out.Error.Class != tc.errType || writes != 0 {
				t.Fatalf("result = %+v, revoke error = %v, writes %d", out.Error, revokeErr, writes)
			}
		})
	}
}

// Operations of ended sessions are forgotten, while a live session keeps its own however old, so a
// repeated request_id can never run twice.
func TestEndedSessionsLeaveNoOperations(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	writes := 0
	live := openSyntheticWrite(t, f.b, Policy{GroupSend: DecisionAllow}, nil, func(*Call) (*Result, error) {
		writes++
		return &Result{}, nil
	})
	open := func(id string) Principal {
		t.Helper()
		p, err := f.b.Open(Session{ID: id, Source: SourceMCPClient, Grant: Grant{Profiles: []string{"p1"},
			Scopes: []Scope{ScopeChatSend}, Policy: Policy{GroupSend: DecisionAllow}}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ended := open("ended")
	for _, p := range []Principal{live, ended} {
		if r := f.b.Invoke(ctx, p, syntheticWrite, syntheticArgs, ""); r.Error != nil {
			t.Fatal(r.Error)
		}
	}
	f.b.Close(ended)
	open("soon after")
	if n := len(f.b.Proposals(ended.SessionKey())); n != 1 {
		t.Fatalf("a session that just ended has %d operations, want 1", n)
	}
	f.clk.add(30 * 24 * time.Hour)
	open("later")
	if n := len(f.b.Proposals(ended.SessionKey())); n != 0 {
		t.Fatalf("an ended session still has %d operations", n)
	}
	if r := f.b.Invoke(ctx, live, syntheticWrite, syntheticArgs, ""); r.Error != nil || writes != 2 {
		t.Fatalf("replay in a live session = %+v, writes %d", r.Error, writes)
	}
}
