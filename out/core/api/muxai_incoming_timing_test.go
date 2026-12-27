package api

import (
	"errors"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/muxrules"
	"most/core/store"
)

func TestIncomingTimingSharesConfiguredBudgetWithoutTheLegacyEightRunCap(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	route := analyzerProviderRoute{account: muxAIProvider{ID: "fixture"}, binding: "fixture-route"}
	budget := incomingRunBudget(muxrules.DefaultBackground(), store.GlobalProfile, route.account.ID, now)
	ledger := muxrules.NewSQLStore(c.Store.DB)
	for range 9 {
		reason, err := ledger.ReserveRun(ctx, budget.Day, budget.Scope, budget.Key, budget.DailyRuns, budget.Account, budget.Tokens, budget.AccountDailyTokens)
		if err != nil || reason != "" {
			t.Fatalf("managed run blocked by a hidden cap: %q, %v", reason, err)
		}
		if err := ledger.SettleRun(ctx, budget.Day, budget.Account, budget.Tokens, 80); err != nil {
			t.Fatal(err)
		}
	}
	if until, reason, calls, err := c.incomingBlock(ctx, store.GlobalProfile, route, now); err != nil || until != 0 || reason != "" || calls != 9 {
		t.Fatalf("after nine managed runs: %d %q %d %v", until, reason, calls, err)
	}
	limited := muxrules.DefaultBackground()
	limited.Limits.DailyRuns = 9
	if err := c.setMuxAIBackground(ctx, limited); err != nil {
		t.Fatal(err)
	}
	if until, reason, _, err := c.incomingBlock(ctx, store.GlobalProfile, route, now); err != nil || reason != "daily_budget" || time.UnixMilli(until).UTC().Hour() != 0 {
		t.Fatalf("edited cap wasn't reported through local midnight: %d %q %v", until, reason, err)
	}
	limited.Limits.DailyRuns++
	limited.Limits.AccountDailyTokens = budget.Tokens
	if err := c.setMuxAIBackground(ctx, limited); err != nil {
		t.Fatal(err)
	}
	if _, reason, _, err := c.incomingBlock(ctx, store.GlobalProfile, route, now); err != nil || reason != "provider_daily_tokens" {
		t.Fatalf("account token exhaustion was not reported: %q, %v", reason, err)
	}
}

func TestIncomingTimingCooldownOnlyUsesProviderFailures(t *testing.T) {
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	if _, ok := providerCooldown(errors.New("local evidence changed"), incomingProviderCooldown{}, now); ok {
		t.Fatal("a non-provider error delayed new incoming work")
	}
	transient := &muxai.ProviderError{Class: muxai.ErrUnavailable}
	first, ok := providerCooldown(transient, incomingProviderCooldown{}, now)
	if !ok || first.Until != now.Add(15*time.Second).UnixMilli() {
		t.Fatalf("initial transient cooldown: %+v", first)
	}
	next, ok := providerCooldown(transient, first, now.Add(15*time.Second))
	if !ok || next.Delay != (30*time.Second).Milliseconds() {
		t.Fatalf("second transient cooldown: %+v", next)
	}
	usage := &muxai.ProviderError{Class: muxai.ErrUsageLimit, ResetsAt: now.Add(time.Hour).Format(time.RFC3339)}
	quota, ok := providerCooldown(usage, incomingProviderCooldown{}, now)
	if !ok || quota.Until != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("provider usage reset was ignored: %+v", quota)
	}
}
