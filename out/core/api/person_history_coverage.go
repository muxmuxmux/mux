package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"most/core/store"
)

type personHistoryCoverage struct {
	Revision  uint64 `json:"revision"`
	Checked   bool   `json:"checked"`
	Exhausted bool   `json:"exhausted"`
	Failed    bool   `json:"failed"`
}

func personHistoryKey(p personHistoryRequest, a *store.Account, source []string) string {
	parts, _ := json.Marshal([]any{p.ProfileID, p.PersonID, a.Network, a.LoginID, a.CreatedTS, source})
	return fmt.Sprintf("person-history/v1/%x", sha256.Sum256(parts))
}

func personHistoryReached(p personHistoryRequest, oldest store.PersonHistoryBoundary) bool {
	if oldest.TS == 0 {
		return true
	}
	return !p.Empty && (p.BeforeTS < oldest.TS || p.BeforeTS == oldest.TS && p.BeforeID <= oldest.ID)
}

func (s personHistoryCoverage) shouldCheck(p personHistoryRequest, oldest store.PersonHistoryBoundary) bool {
	if s.Exhausted {
		return false
	}
	switch p.Mode {
	case "initial":
		return !s.Checked && !s.Failed && oldest.TS == 0
	case "earlier":
		return !s.Failed && personHistoryReached(p, oldest)
	case "retry":
		return s.Failed && personHistoryReached(p, oldest)
	}
	return false
}

func (c *Core) checkPersonHistoryRoute(ctx context.Context, p personHistoryRequest, account, key string, oldest store.PersonHistoryBoundary,
	mail bool, allowed func() bool, result *personHistoryResult, check func() (bool, error)) {
	if !allowed() {
		return
	}
	result.Supported = true
	raw, err := c.reads.SourceState(ctx, account, key)
	var state personHistoryCoverage
	if err != nil || raw != "" && json.Unmarshal([]byte(raw), &state) != nil {
		result.Failures++
		return
	}
	if state.shouldCheck(p, oldest) && allowed() {
		exhausted, fetchErr := check()
		if !allowed() {
			return
		}
		if fetchErr == nil {
			state.Checked, state.Exhausted, state.Failed = true, exhausted, false
		} else {
			state.Failed = true
		}
		state.Revision++
		next, _ := json.Marshal(state)
		ok, err := c.Store.ComparePersonHistoryState(ctx, account, key, raw, string(next), p.ProfileID)
		if err != nil || !ok {
			result.Failures++
			return
		}
	}
	if state.Failed {
		result.Failures++
	}
	if !state.Exhausted {
		result.More = true
		result.MoreMail = result.MoreMail || mail
	}
}
