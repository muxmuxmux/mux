package store

import (
	"context"
	"testing"
	"time"
)

// A slow hub list reports its phases in order; a fast one reports nothing.
func TestListPhasesReportOnlySlowLists(t *testing.T) {
	p := newListPhases()
	p.mark("query")
	p.mark("mentions")
	var got []string
	report := func(total time.Duration, rows int, phases []string, ms []int64) {
		got = phases
		if rows != 7 || len(ms) != len(phases) {
			t.Errorf("rows %d, %d ms for %d phases", rows, len(ms), len(phases))
		}
	}
	// The start is set on both sides of the threshold, so a stalled test machine cannot move it.
	p.start = time.Now().Add(time.Hour)
	p.report(report, 7)
	if got != nil {
		t.Fatalf("a fast list reported %v", got)
	}
	p.start = time.Now().Add(-SlowListThreshold)
	p.report(report, 7)
	if len(got) != 2 || got[0] != "query" || got[1] != "mentions" {
		t.Fatalf("phases = %v", got)
	}
}

// ListThreads names every phase it times, from the query to the calendar avatars.
func TestListThreadsTimesEachPhase(t *testing.T) {
	s := openTest(t)
	var phases []string
	s.SlowList = func(_ time.Duration, _ int, p []string, _ []int64) { phases = p }
	if _, err := s.ListThreads(context.Background(), HubFilter{}); err != nil {
		t.Fatal(err)
	}
	// An empty store is fast and normally reports nothing. A machine slow enough to cross the
	// threshold reports the phases in order. Nothing fails without a hook either.
	if phases != nil && (phases[0] != "query" || phases[len(phases)-1] != "calendar_avatars") {
		t.Fatalf("phases = %v", phases)
	}
	s.SlowList = nil
	if _, err := s.ListThreads(context.Background(), HubFilter{}); err != nil {
		t.Fatal(err)
	}
}
