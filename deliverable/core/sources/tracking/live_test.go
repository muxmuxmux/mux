package tracking

import (
	"context"
	"testing"
	"time"

	trk "most/core/tracking"
)

// Everything here is made up: example.com shops, test numbers and fake codes.

func TestLiveSettingsDefaults(t *testing.T) {
	f := newFixture(t)
	s := f.e.Settings(context.Background())
	if !s.LiveUpdates || !s.LiveDeliveries || !s.LiveFlights || s.LiveRides {
		t.Fatalf("defaults: %+v", s.LiveSettings)
	}
	off, on := false, true
	if err := f.e.Set(context.Background(), Change{LiveFlights: &off, LiveRides: &on}); err != nil {
		t.Fatal(err)
	}
	s = f.e.Settings(context.Background())
	if !s.LiveUpdates || !s.LiveDeliveries || s.LiveFlights || !s.LiveRides {
		t.Fatalf("after a change: %+v", s.LiveSettings)
	}
}

func TestLiveCandidatesFollowTheDeliveryAndTheSwitches(t *testing.T) {
	f := newFixture(t)
	f.live()
	ctx := context.Background()
	amazonShipped(f, f.now, pass)
	f.scan()
	f.text(f.now.Add(26*time.Hour), "69877", "", "UPS: Your package "+upsNum+" is out for delivery today.")
	f.scan()
	f.now = f.now.Add(27 * time.Hour)
	got, err := f.e.LiveCandidates(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("candidates: %+v %v", got, err)
	}
	e := got[0]
	if e.Kind != trk.KindDelivery || e.Status != trk.StageOutForDelivery || e.Stage != 3 || e.Carrier != "UPS" ||
		e.CopyValue != upsNum || e.TrackURL != trk.TrackURL("ups", upsNum) || e.ConversationID == 0 {
		t.Fatalf("entry: %+v", e)
	}
	off := false
	if err = f.e.Set(ctx, Change{LiveDeliveries: &off}); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.e.LiveCandidates(ctx); len(got) != 0 {
		t.Fatalf("deliveries off: %+v", got)
	}
	on := true
	_ = f.e.Set(ctx, Change{LiveDeliveries: &on, LiveUpdates: &off})
	if got, _ = f.e.LiveCandidates(ctx); len(got) != 0 {
		t.Fatalf("live updates off: %+v", got)
	}
	_ = f.e.Set(ctx, Change{LiveUpdates: &on})
	// Three days later (past the expected day too) the stale Out for delivery is no longer a candidate.
	f.now = f.now.Add(72 * time.Hour)
	if got, _ = f.e.LiveCandidates(ctx); len(got) != 0 {
		t.Fatalf("stale: %+v", got)
	}
}
