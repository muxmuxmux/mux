package dedup

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// easternICS is an invitation as Outlook writes it: a Windows zone name, defined in the object.
func easternICS(id, tzid, start string) []byte {
	return []byte(strings.Join([]string{
		"BEGIN:VCALENDAR", "METHOD:REQUEST",
		"BEGIN:VTIMEZONE", "TZID:" + id,
		"BEGIN:STANDARD", "DTSTART:16010101T020000", "TZOFFSETFROM:-0400", "TZOFFSETTO:-0500",
		"RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=1SU;BYMONTH=11", "END:STANDARD",
		"BEGIN:DAYLIGHT", "DTSTART:16010101T020000", "TZOFFSETFROM:-0500", "TZOFFSETTO:-0400",
		"RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=2SU;BYMONTH=3", "END:DAYLIGHT",
		"END:VTIMEZONE",
		"BEGIN:VEVENT", "UID:outlook@example.com", "DTSTART;TZID=" + tzid + ":" + start,
		"LOCATION:https://example.zoom.us/j/91234567890", "END:VEVENT", "END:VCALENDAR",
	}, "\r\n"))
}

func TestParseICSReadsTheInvitationsOwnTimeZone(t *testing.T) {
	const quoted = "(UTC-05:00) Eastern Time (US & Canada)"
	for _, tc := range []struct{ id, tzid, start, want string }{
		{"Eastern Standard Time", "Eastern Standard Time", "20261215T100000", "2026-12-15T15:00:00Z"},
		{"Eastern Standard Time", "Eastern Standard Time", "20260115T100000", "2026-01-15T15:00:00Z"},
		{"Eastern Standard Time", "Eastern Standard Time", "20260715T100000", "2026-07-15T14:00:00Z"},
		// The days the clocks change: March 8 and November 1, 2026.
		{"Eastern Standard Time", "Eastern Standard Time", "20260308T013000", "2026-03-08T06:30:00Z"},
		{"Eastern Standard Time", "Eastern Standard Time", "20260308T033000", "2026-03-08T07:30:00Z"},
		{"Eastern Standard Time", "Eastern Standard Time", "20261101T003000", "2026-11-01T04:30:00Z"},
		{"Eastern Standard Time", "Eastern Standard Time", "20261101T030000", "2026-11-01T08:00:00Z"},
		{quoted, `"` + quoted + `"`, "20261215T100000", "2026-12-15T15:00:00Z"},
		{"Eastern Standard Time", `"America/New_York"`, "20260715T100000", "2026-07-15T14:00:00Z"},
		{"Eastern Standard Time", "Undefined Time", "20260715T100000", "2026-07-15T10:00:00Z"},
	} {
		evs := ParseICS(easternICS(tc.id, tc.tzid, tc.start))
		if len(evs) != 1 || evs[0].Start.UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("%s in %s: %+v, want %s", tc.start, tc.tzid, evs, tc.want)
		}
	}
	keys := KeysFromICS(easternICS("Eastern Standard Time", "Eastern Standard Time", "20261215T100000"))
	if want := ZoomKey("91234567890", time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)); !slices.Contains(keys, want) {
		t.Errorf("keys %v lack %v", keys, want)
	}
}

// zoneOffset reads a zone made of parts and returns its offset at a wall-clock time, in hours.
func zoneOffset(t *testing.T, wall string, parts ...string) (float64, bool) {
	t.Helper()
	lines := []string{"BEGIN:VTIMEZONE", "TZID:Fixture"}
	for _, p := range parts {
		lines = append(append(append(lines, "BEGIN:STANDARD"), strings.Split(p, " ")...), "END:STANDARD")
	}
	zone, ok := icsZones(append(lines, "END:VTIMEZONE"))["Fixture"]
	if !ok {
		return 0, false
	}
	at, err := time.Parse("20060102T150405", wall)
	if err != nil {
		t.Fatal(err)
	}
	_, offset := at.In(zone.at(at)).Zone()
	return float64(offset) / 3600, true
}

func TestICSZoneRules(t *testing.T) {
	const (
		winter = "DTSTART:19961027T030000 TZOFFSETFROM:+0200 TZOFFSETTO:+0100 RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU"
		summer = "DTSTART:19810329T020000 TZOFFSETFROM:+0100 TZOFFSETTO:+0200 RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"
	)
	for _, tc := range []struct {
		name, wall string
		want       float64
		parts      []string
	}{
		{"last Sunday, before", "20260329T013000", 1, []string{winter, summer}},
		{"last Sunday, after", "20260329T033000", 2, []string{winter, summer}},
		{"one offset", "20260701T120000", 5.5, []string{"DTSTART:19700101T000000 TZOFFSETFROM:+0530 TZOFFSETTO:+0530"}},
		{"before the first change", "19600101T000000", 1, []string{winter, summer}},
		{"weekday among dates", "20260309T000000", -4, []string{
			"DTSTART:20070311T020000 TZOFFSETFROM:-0500 TZOFFSETTO:-0400 RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=SU;BYMONTHDAY=8,9,10,11,12,13,14",
			"DTSTART:20071104T020000 TZOFFSETFROM:-0400 TZOFFSETTO:-0500 RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"}},
		{"rule that ended", "20260701T120000", 3, []string{
			"DTSTART:19930328T020000 TZOFFSETFROM:+0200 TZOFFSETTO:+0300 RRULE:FREQ=YEARLY;UNTIL=20100328T000000Z;BYMONTH=3;BYDAY=-1SU",
			"DTSTART:19961027T030000 TZOFFSETFROM:+0300 TZOFFSETTO:+0200 RRULE:FREQ=YEARLY;UNTIL=20091025T000000Z;BYMONTH=10;BYDAY=-1SU"}},
		{"listed changes", "20260701T120000", 4, []string{
			"DTSTART:20240101T000000 TZOFFSETFROM:+0300 TZOFFSETTO:+0400 RDATE:20250101T000000,20260101T000000",
			"DTSTART:20240601T000000 TZOFFSETFROM:+0400 TZOFFSETTO:+0300 RDATE:20250601T000000"}},
	} {
		if got, ok := zoneOffset(t, tc.wall, tc.parts...); !ok || got != tc.want {
			t.Errorf("%s: offset %v (read %v), want %v", tc.name, got, ok, tc.want)
		}
	}
	for _, part := range []string{
		"DTSTART:20260101T000000 TZOFFSETFROM:+0100 TZOFFSETTO:+0200 RRULE:FREQ=SECONDLY",
		"DTSTART:20260101T000000 TZOFFSETFROM:+0100 TZOFFSETTO:+0200 RRULE:FREQ=YEARLY;BYDAY=;BYMONTH=3",
		"DTSTART:20260101T000000 TZOFFSETFROM:+0100 TZOFFSETTO:later",
		"TZOFFSETFROM:+0100 TZOFFSETTO:+0200",
	} {
		if _, ok := zoneOffset(t, "20260701T120000", part); ok {
			t.Errorf("a zone mux cannot read was used: %s", part)
		}
	}
}

// Quoted parameters may hold the characters that otherwise end them.
func TestParseICSKeepsQuotedParametersApart(t *testing.T) {
	evs := ParseICS([]byte(strings.Join([]string{
		"BEGIN:VEVENT", "UID:quoted@example.com",
		`SUMMARY;ALTREP="https://example.com/a;b":Lunch: "Alice"`,
		`DESCRIPTION;X-NOTE="open:Meet at noon`,
		"END:VEVENT",
	}, "\r\n")))
	if len(evs) != 1 || evs[0].Summary != `Lunch: "Alice"` || evs[0].Description != "Meet at noon" {
		t.Fatalf("events: %+v", evs)
	}
}
