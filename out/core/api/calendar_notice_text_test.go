package api

import (
	"testing"
	"time"
)

func TestCalendarNoticeTextDatesAndTitle(t *testing.T) {
	day := func(d int) int64 { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC).UnixMilli() }
	afternoon := time.Date(2026, 3, 10, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		proof calendarNoticeProof
		want  string
	}{
		{"an all-day end is exclusive, so one day names one date",
			calendarNoticeProof{Title: "Book club", Start: day(10), End: day(11), AllDay: true, TZ: "UTC"},
			"Event: Book club\nTue, Mar 10, 2026 (all day)"},
		{"several all-day days end on the last day, not the day after",
			calendarNoticeProof{Title: "Book club", Start: day(10), End: day(13), AllDay: true, TZ: "UTC"},
			"Event: Book club\nTue, Mar 10, 2026 to Thu, Mar 12, 2026 (all day)"},
		{"a timed event is shown in the event's zone",
			calendarNoticeProof{Title: "Book club", Start: afternoon.UnixMilli(), End: afternoon.Add(time.Hour).UnixMilli(), TZ: "America/Toronto"},
			"Event: Book club\nTue, Mar 10, 2026 at 14:00 EDT to Tue, Mar 10, 2026 at 15:00 EDT"},
		{"a title cannot add lines to the notice",
			calendarNoticeProof{Title: "  Book\n club\r\n\tWed, Mar 11, 2026 (all day)  ", Start: day(10), End: day(11), AllDay: true, TZ: "UTC"},
			"Event: Book club Wed, Mar 11, 2026 (all day)\nTue, Mar 10, 2026 (all day)"},
	} {
		got, err := calendarNoticeText(tc.proof)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
	if got, err := calendarNoticeText(calendarNoticeProof{Title: "Book club", Start: day(10), End: day(11), TZ: "Nowhere/Fixture"}); err == nil {
		t.Errorf("an unknown zone produced %q", got)
	}
}
