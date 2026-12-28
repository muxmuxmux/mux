package gmail

import (
	"context"
	"encoding/json"

	"github.com/emersion/go-imap"
)

// The queued email actions are kept in the source state, so an action taken without a connection
// still reaches the server after a restart (email.md, Actions). Repeating a change that was sent
// just before mux stopped does nothing new: a STORE sets the same value, and a moved message has
// left its UID.

const opsKey = "mail_actions"

// savedOp is one queued change as stored.
type savedOp struct {
	UIDs     []uint32 `json:"uids"`
	Validity uint32   `json:"validity"`
	What     string   `json:"what"`
	MoveTo   string   `json:"move_to,omitempty"`
	Value    string   `json:"value,omitempty"`
	Label    bool     `json:"label,omitempty"`
	Add      bool     `json:"add,omitempty"`
}

func (s savedOp) op() op {
	o := op{what: s.What, moveTo: s.MoveTo}
	if s.MoveTo == "" {
		field := string(imap.FetchFlags) + ".SILENT"
		if s.Label {
			field = "X-GM-LABELS"
		}
		o = storeOp(s.What, s.Add, field, s.Value)
	}
	o.uids, o.validity = s.UIDs, s.Validity
	return o
}

// restoreOps puts the changes an earlier run left unsent before this run's.
func (a *Account) restoreOps(ctx context.Context) error {
	a.opsMu.Lock()
	defer a.opsMu.Unlock()
	return a.restoreOpsLocked(ctx)
}

func (a *Account) restoreOpsLocked(ctx context.Context) error {
	if a.opsRestored {
		return nil
	}
	var saved []savedOp
	raw, err := a.opts.Store.SourceState(ctx, a.opts.AccountID, opsKey)
	if err != nil {
		return err
	}
	if raw != "" {
		if err = json.Unmarshal([]byte(raw), &saved); err != nil {
			a.log.Warn().Err(err).Msg("Dropped the saved email actions: they cannot be read")
			saved = nil
		}
	}
	ops := make([]op, 0, len(saved))
	for _, s := range saved {
		ops = append(ops, s.op())
	}
	a.mu.Lock()
	a.pending = append(ops, a.pending...)
	a.mu.Unlock()
	a.opsRestored = true
	return nil
}

// saveOps stores the changes the server has not confirmed. A failure is only logged: the queue in
// memory still works.
func (a *Account) saveOps(ctx context.Context) {
	ctx, cancel := lateContext(ctx)
	defer cancel()
	a.opsMu.Lock()
	defer a.opsMu.Unlock()
	err := a.restoreOpsLocked(ctx)
	if err == nil {
		saved := []savedOp{}
		a.mu.Lock()
		for _, ops := range [][]op{a.inFlight, a.pending} {
			for _, o := range ops {
				saved = append(saved, savedOp{UIDs: o.uids, Validity: o.validity, What: o.what, MoveTo: o.moveTo, Value: o.value, Label: o.label, Add: o.add})
			}
		}
		a.mu.Unlock()
		if len(saved) == 0 {
			err = a.opts.Store.SetSourceState(ctx, a.opts.AccountID, opsKey, "")
		} else {
			err = a.opts.Store.SetSourceStateJSON(ctx, a.opts.AccountID, opsKey, saved)
		}
	}
	if err != nil {
		a.log.Warn().Err(err).Msg("Failed to save the queued email actions")
	}
}
