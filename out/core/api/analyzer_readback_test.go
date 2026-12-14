package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"most/core/store"
)

func TestAnalyzerHostReadbackAndVisibility(t *testing.T) {
	f := newMCPFixture(t)
	c := f.c
	ctx := c.ctx
	var elapsed time.Duration
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	c.cfg.Now = func() time.Time { return base.Add(elapsed) }
	c.cfg.Location = time.UTC
	readback := func(method string, args any) (any, error) {
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return c.handle(method, raw)
	}
	status := func() analyzerStatus {
		t.Helper()
		value, err := readback("analyzer.status", nil)
		if err != nil {
			t.Fatal(err)
		}
		return value.(analyzerStatus)
	}
	reviews := func() []analyzerReviewView {
		t.Helper()
		value, err := readback("analyzer.reviews", nil)
		if err != nil {
			t.Fatal(err)
		}
		return value.([]analyzerReviewView)
	}
	enable := func(generation int64, enabled bool) (any, error) {
		return readback("analyzer.set_enabled", map[string]any{"profile_id": store.GlobalProfile, "generation": generation, "enabled": enabled})
	}
	if s := status(); !s.Enabled || s.RuntimeAvailable || s.Reason != "runtime_unavailable" || s.Generation != 0 {
		t.Fatalf("initial unavailable status: %+v", s)
	}
	if _, err := enable(0, false); err != nil {
		t.Fatal(err)
	}
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: f.signal, AccountID: cv.AccountID, Kind: "message", NativeID: "new-fixture-message", Summary: "Two replies", TS: base.UnixMilli()}
	if _, err := f.s.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	c.cfg.analyzerEngine = analyzerFake(func(_ context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
		calls.Add(1)
		return []analyzerProposal{{Ref: input[0].Ref, Decision: "review", Title: "Review fictional goal"}}, nil
	})
	if s := status(); !s.RuntimeAvailable || s.Reason != "disabled" {
		t.Fatalf("disabled: %+v", s)
	}
	if _, err := enable(1, true); err != nil {
		t.Fatal(err)
	}
	if _, err := enable(0, false); !errors.Is(err, store.ErrAnalyzerScopeChanged) {
		t.Fatalf("stale clear: %v", err)
	}
	if err := c.enqueueAnalyzerItem(ctx, item, cv, false); err != nil {
		t.Fatal(err)
	}
	elapsed = 30 * time.Second
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	if s := status(); s.Reason != "host_conditions_unknown" || s.CallsToday != 0 || calls.Load() != 0 {
		t.Fatalf("unknown host: %+v", s)
	}
	conditions := analyzerHostConditions{Known: true, Awake: true, Idle: true, BatteryOkay: false, ThermalOkay: true, ObservedAt: base.Add(elapsed)}
	c.cfg.analyzerConditions = func() analyzerHostConditions { return conditions }
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	if s := status(); s.Reason != "device_power" || calls.Load() != 0 {
		t.Fatalf("battery gate: %+v", s)
	}
	conditions.BatteryOkay = true
	conditions.ObservedAt = base.Add(-time.Minute)
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	if s := status(); s.Reason != "host_conditions_unknown" || calls.Load() != 0 {
		t.Fatalf("stale host sample: %+v", s)
	}
	conditions.ObservedAt = base.Add(elapsed)
	c.offerAnalyzerOpportunity()
	c.sourcesWG.Wait()
	if s := status(); s.Reason != "eligible" || s.CallsToday != 1 || calls.Load() != 1 {
		t.Fatalf("opportunity: %+v", s)
	}
	if rows := reviews(); len(rows) != 1 || rows[0].ItemID != item.ID || rows[0].Evidence.Link == "" {
		t.Fatalf("staged evidence: %+v", rows)
	}
	if err := f.s.SetShowInIncognito(ctx, cv, true); err != nil {
		t.Fatal(err)
	}
	if len(reviews()) != 0 {
		t.Fatal("Incognito leaked source")
	}
	if err := f.s.SetShowInIncognito(ctx, cv, false); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetPref(ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	if _, err := readback("analyzer.reviews", map[string]string{"profile_id": store.GlobalProfile}); !errors.Is(err, store.ErrInboxFollowupProfile) {
		t.Fatalf("inactive profile exposed reviews: %v", err)
	}
	if len(reviews()) != 0 {
		t.Fatal("Everything inherited Global reviews")
	}
	if err := f.s.SetPref(ctx, "", "profile.active", store.GlobalProfile); err != nil {
		t.Fatal(err)
	}
	c.cfg.analyzerEngine = nil
	if _, err := enable(2, false); err != nil {
		t.Fatal(err)
	}
	if len(reviews()) != 1 || status().Enabled {
		t.Fatal("pause must preserve the reviewed evidence")
	}
}
