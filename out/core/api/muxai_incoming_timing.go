package api

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"most/core/muxai"
	"most/core/muxrules"
	"most/core/store"
)

func incomingRunBudget(mode muxrules.Background, profile, account string, now time.Time) muxrules.RunBudgetRequest {
	request := muxrules.RunBudgetRequest{Day: now.Format(time.DateOnly), Scope: store.IncomingBudgetScope, Key: profile, Account: account}
	if mode.Budgeted() {
		request.DailyRuns = mode.Limits.DailyRuns
		request.Tokens = mode.Run().Tokens
		request.AccountDailyTokens = mode.Limits.AccountDailyTokens
	}
	return request
}

type incomingProviderCooldown struct {
	Until int64 `json:"until"`
	Delay int64 `json:"delay"`
}

func incomingCooldownKey(profile string, route analyzerProviderRoute) string {
	return "muxai.incoming.cooldown:" + profile + ":" + route.binding
}

func (c *Core) incomingCooldown(ctx context.Context, profile string, route analyzerProviderRoute) (incomingProviderCooldown, error) {
	var cooldown incomingProviderCooldown
	raw, err := c.reads.Meta(ctx, incomingCooldownKey(profile, route))
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &cooldown)
	}
	return cooldown, err
}

func providerCooldown(err error, prior incomingProviderCooldown, now time.Time) (incomingProviderCooldown, bool) {
	var pe *muxai.ProviderError
	if !errors.As(err, &pe) {
		return incomingProviderCooldown{}, false
	}
	var delay time.Duration
	switch pe.Class {
	case muxai.ErrUnavailable, muxai.ErrUsageLimit:
		previous := time.Duration(min(max(0, prior.Delay), (5*time.Minute).Milliseconds())) * time.Millisecond
		if prior.Until < now.Add(-10*time.Minute).UnixMilli() {
			previous = 0
		}
		delay = min(5*time.Minute, max(15*time.Second, 2*previous))
	case muxai.ErrAuth, muxai.ErrNotEligible, muxai.ErrBadRequest:
		delay = 5 * time.Minute
	default:
		return incomingProviderCooldown{}, false
	}
	until := now.Add(delay)
	if pe.Class == muxai.ErrUsageLimit && pe.ResetsAt != "" {
		reset, _ := time.Parse(time.RFC3339, pe.ResetsAt)
		if unix, err := strconv.ParseInt(pe.ResetsAt, 10, 64); err == nil {
			reset = time.Unix(unix, 0)
		}
		if reset.After(until) && !reset.After(now.AddDate(0, 0, 30)) {
			until = reset
		}
	}
	return incomingProviderCooldown{Until: until.UnixMilli(), Delay: delay.Milliseconds()}, true
}

func (c *Core) recordIncomingProviderResult(ctx context.Context, profile string, route analyzerProviderRoute, result muxai.Result) error {
	prior, err := c.incomingCooldown(ctx, profile, route)
	if err != nil {
		return err
	}
	switch {
	case result.Status == muxai.StatusCompleted && prior.Until > 0:
		return c.Store.SetMeta(ctx, incomingCooldownKey(profile, route), "")
	case result.Status == muxai.StatusFailed:
		if next, ok := providerCooldown(result.Err, prior, c.now()); ok {
			raw, _ := json.Marshal(next)
			return c.Store.SetMeta(ctx, incomingCooldownKey(profile, route), string(raw))
		}
	}
	return nil
}

// incomingBlock reports the configured run/token quota or an actual provider cooldown.
func (c *Core) incomingBlock(ctx context.Context, profile string, route analyzerProviderRoute, now time.Time) (int64, string, int, error) {
	mode := c.muxAIBackground(ctx)
	request := incomingRunBudget(mode, profile, route.account.ID, now)
	reason, calls, err := muxrules.CheckRunBudget(ctx, c.reads.DB, request)
	if err != nil {
		return 0, "", 0, err
	}
	if reason != "" {
		label := "daily_budget"
		if reason == "account_daily_tokens" {
			label = "provider_daily_tokens"
		}
		tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
		return tomorrow.UnixMilli(), label, calls, nil
	}
	cooldown, err := c.incomingCooldown(ctx, profile, route)
	if err == nil && cooldown.Until > now.UnixMilli() {
		return cooldown.Until, "provider_backoff", calls, nil
	}
	return 0, "", calls, err
}

func (c *Core) incomingWindow(ctx context.Context, profile string, now time.Time, manual bool) (int64, string, error) {
	due, err := c.reads.IncomingNextWindow(ctx, profile, manual)
	if err != nil || due == 0 {
		return due, "", err
	}
	route, err := readAnalyzerProviderRoute(ctx, c.reads)
	if err != nil {
		return 0, "", err
	}
	blockedUntil, reason, _, err := c.incomingBlock(ctx, profile, route, now)
	return max(due, blockedUntil), reason, err
}

// Injected and historical Analyzer engines keep their original timing and usage accounting.
func (c *Core) analyzerWindow(ctx context.Context, profile string, now time.Time, manual bool) (int64, string, error) {
	if c.cfg.analyzerEngine == nil {
		return c.incomingWindow(ctx, profile, now, manual)
	}
	calls, err := c.reads.LegacyAnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
	if err != nil {
		return 0, "", err
	}
	if calls >= 8 {
		return 0, "daily_budget", nil
	}
	var due int64
	if manual {
		due, err = c.reads.AnalyzerManualWindow(ctx, profile)
	} else {
		due, err = c.reads.AnalyzerNextWindow(ctx, profile)
	}
	return due, "", err
}
