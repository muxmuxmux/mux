// Package outbound sends confirmed message broadcasts (outbound.md "Broadcasts"): one recipient at a
// time per network, throttled with random delays and an hourly cap, from a queue that survives
// restarts. It never creates a broadcast; the API does that only after the user's confirmation.
package outbound

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"most/core/store"
)

// ErrOffline means the recipient's account cannot send right now; the recipient stays queued.
var ErrOffline = errors.New("account is not connected")

// Sender sends one message through the same path as the composer's Send.
type Sender interface {
	// Ready returns nil when the conversation's account can send now, or an error wrapping
	// ErrOffline while it cannot.
	Ready(ctx context.Context, conv *store.Conversation) error
	// Send sends text in the conversation and returns the sent item's native ID.
	Send(ctx context.Context, conv *store.Conversation, text string) (string, error)
}

// ReviewedSender sends a saved Blast through its frozen route, retaining the source item before submission.
type ReviewedSender interface {
	ReadyReviewed(context.Context, *store.Conversation, *store.BroadcastRecipient) error
	SendReviewed(context.Context, *store.Conversation, *store.BroadcastRecipient) error
}

// Throttle limits (outbound.md "Ban safety").
const (
	MinDelay   = 20 * time.Second
	MaxDelay   = 60 * time.Second
	MetaCap    = 30 // broadcast sends per hour on a Meta network
	DefaultCap = 60 // broadcast sends per hour on any other network
	// OfflineRetry is how often a recipient waiting for its account is checked again.
	OfflineRetry = 30 * time.Second
)

// MetaNetworks are the networks with Meta's bulk-send detection.
var MetaNetworks = map[string]bool{"whatsapp": true, "messenger": true, "instagram": true}

// HourlyCap is the hard cap of broadcast sends per hour on a network.
func HourlyCap(network string) int {
	if MetaNetworks[network] {
		return MetaCap
	}
	return DefaultCap
}

// Runner sends queued broadcast recipients.
type Runner struct {
	Store  *store.Store
	Sender Sender
	// Now and Delay are replaceable for tests.
	Now   func() time.Time
	Delay func() time.Duration

	mu     sync.Mutex
	nextAt map[string]time.Time // per network: no broadcast send before this time
	inited map[string]bool
}

// NewRunner returns a runner with the real clock and random delays.
func NewRunner(st *store.Store, sender Sender) *Runner {
	return &Runner{Store: st, Sender: sender, Now: time.Now, Delay: func() time.Duration {
		return MinDelay + time.Duration(rand.Int64N(int64(MaxDelay-MinDelay)+1))
	}}
}

// Start prepares the queue after a start: a send left in progress is marked failed, never resent.
func (r *Runner) Start(ctx context.Context) (int64, error) {
	return r.Store.RecoverInterruptedSends(ctx)
}

// Step sends at most one due recipient per network and returns when it should run again (zero
// when nothing is queued).
func (r *Runner) Step(ctx context.Context) (time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nextAt == nil {
		r.nextAt, r.inited = map[string]time.Time{}, map[string]bool{}
	}
	queued, err := r.Store.QueuedRecipients(ctx)
	if err != nil || len(queued) == 0 {
		return time.Time{}, err
	}
	var next time.Time
	later := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	tried := map[string]bool{}
	for _, rc := range queued {
		if tried[rc.Network] || ctx.Err() != nil {
			continue
		}
		tried[rc.Network] = true
		now := r.Now()
		if !r.inited[rc.Network] {
			r.inited[rc.Network] = true
			// After a restart the throttle continues from the last send on each network.
			if last, err := r.Store.LastBroadcastSend(ctx, rc.Network); err == nil && last > 0 {
				if t := time.UnixMilli(last).Add(MinDelay); t.After(r.nextAt[rc.Network]) {
					r.nextAt[rc.Network] = t
				}
			}
		}
		if at := r.nextAt[rc.Network]; now.Before(at) {
			later(at)
			continue
		}
		n, oldest, err := r.Store.BroadcastSendsSince(ctx, rc.Network, now.Add(-time.Hour).UnixMilli())
		if err != nil {
			return next, err
		}
		if n >= HourlyCap(rc.Network) {
			later(time.UnixMilli(oldest).Add(time.Hour))
			continue
		}
		conv, err := r.Store.GetConversation(ctx, rc.ConversationID)
		if err != nil {
			return next, err
		}
		frozen := rc.Reviewed()
		addressed := (rc.BlastGroupID != 0 || rc.PersonMultiSend) && rc.AddressRoute != ""
		if !addressed && conv == nil {
			if err = r.Store.FailRecipient(ctx, rc.ID, "the chat no longer exists"); err != nil {
				return next, err
			}
			later(now) // the next recipient on this network can go now
			continue
		}
		if frozen && !addressed && (conv.AccountID != rc.FrozenAccountID || conv.NativeID != rc.FrozenConversationNativeID) {
			if err = r.Store.FailRecipient(ctx, rc.ID, "the reviewed chat is no longer available"); err != nil {
				return next, err
			}
			later(now)
			continue
		}
		reviewed, supportsReview := r.Sender.(ReviewedSender)
		switch {
		case !frozen:
			err = r.Sender.Ready(ctx, conv)
		case supportsReview:
			err = reviewed.ReadyReviewed(ctx, conv, rc)
		default:
			err = errors.New("the reviewed route is unavailable")
		}
		if err != nil {
			if frozen {
				if errors.Is(err, ErrOffline) {
					err = r.Store.MarkSavedRecipientWaiting(ctx, rc.ID)
				} else {
					err = r.Store.FailRecipient(ctx, rc.ID, "the reviewed route is no longer available")
				}
				if err != nil {
					return next, err
				}
			}
			later(now.Add(OfflineRetry))
			continue
		}
		ok, err := r.Store.MarkRecipientSending(ctx, rc.ID)
		if err != nil {
			return next, err
		} else if !ok {
			later(now)
			continue
		}
		if frozen {
			sendErr := reviewed.SendReviewed(ctx, conv, rc)
			if rc.PersonMultiSend && errors.Is(sendErr, ErrOffline) {
				waiting, waitErr := r.Store.WaitPersonMultiSendBeforeSubmission(ctx, rc.ID)
				if waitErr != nil {
					return next, waitErr
				}
				if waiting {
					later(now.Add(OfflineRetry))
					continue
				}
			}
			err = r.Store.FinishSavedRecipient(ctx, rc.ID, sendErr)
		} else {
			nativeID, sendErr := r.Sender.Send(ctx, conv, rc.Text)
			err = r.Store.FinishRecipient(ctx, rc.ID, nativeID, sendErr)
		}
		if err != nil {
			return next, err
		}
		at := r.Now().Add(r.Delay())
		r.nextAt[rc.Network] = at
		later(at)
	}
	return next, nil
}
