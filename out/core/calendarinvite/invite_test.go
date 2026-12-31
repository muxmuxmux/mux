package calendarinvite

import (
	"strings"
	"testing"
	"time"
)

const single = "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\n" +
	"UID:occurrence@example.com\r\nSEQUENCE:3\r\nDTSTAMP:20261122T080000Z\r\n" +
	"ORGANIZER;CN=\"Bob: Studio\":mailto:bob@example.com\r\n" +
	"ATTENDEE;CN=Alice:mailto:alice+studio@example.com\r\n" +
	"RECURRENCE-ID;TZID=America/Toronto:20261101T110000\r\n" +
	"DTSTART;TZID=America/Toronto:20261101T110000\r\nDTEND;TZID=America/Toronto:20261101T120000\r\n" +
	"SUMMARY:Studio planning\r\nLOCATION:Room A\\, North building\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestCalendarInviteOccurrenceAndReply(t *testing.T) {
	events := Parse([]byte(single))
	if len(events) != 1 || events[0].Unsupported || events[0].Location != "Room A, North building" {
		t.Fatalf("invitation: %+v", events)
	}
	e := events[0]
	raw, err := Reply(e, "alice+studio@example.com", "tentative", time.Unix(1770000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PRODID:-//mux//Calendar//EN", "UID:occurrence@example.com", "METHOD:REPLY", "SEQUENCE:3", "ATTENDEE;PARTSTAT=TENTATIVE:mailto:alice+studio@example.com",
		"ORGANIZER:mailto:bob@example.com", "RECURRENCE-ID;TZID=America/Toronto:20261101T110000", "BEGIN:VTIMEZONE", "TZOFFSETTO:-0500"} {
		if !strings.Contains(raw, want+"\r\n") {
			t.Errorf("missing %s in %q", want, raw)
		}
	}
	if _, err := Reply(e, "alice@example.com", "accepted", time.Now()); err == nil {
		t.Fatal("different mailbox may not respond")
	}
}

func TestCalendarInviteRefusesIncompleteComponentAndUnsupportedZone(t *testing.T) {
	if rows := Parse([]byte(strings.Replace(single, "END:VCALENDAR", "", 1))); len(rows) != 0 {
		t.Fatal("accepted truncated invite")
	}
	unknown := Parse([]byte(strings.ReplaceAll(single, "America/Toronto", "Missing/Zone")))
	if len(unknown) != 1 || !unknown[0].Unsupported {
		t.Fatalf("unsupported zone: %+v", unknown)
	}
	allDay := single
	allDay = strings.ReplaceAll(allDay, "TZID=America/Toronto:20261101T110000", "VALUE=DATE:20261101")
	allDay = strings.ReplaceAll(allDay, "TZID=America/Toronto:20261101T120000", "VALUE=DATE:20261102")
	e := Parse([]byte(allDay))
	if len(e) != 1 || e[0].Start.Kind != "date" {
		t.Fatalf("all-day: %+v", e)
	}
	reply, err := Reply(e[0], "alice+studio@example.com", "declined", time.Now())
	if err != nil || !strings.Contains(reply, "RECURRENCE-ID;VALUE=DATE:20261101\r\n") {
		t.Fatalf("all-day reply: %q %v", reply, err)
	}
}

func TestCalendarInviteDSTResolvesFirstRepeatedHour(t *testing.T) {
	date := parseDate("20261101T013000", map[string]string{"TZID": "America/Toronto"})
	if got := time.UnixMilli(date.Time).UTC().Format(time.RFC3339); got != "2026-11-01T05:30:00Z" {
		t.Fatal(got)
	}
}

func TestCalendarInviteUnfoldBoundsLogicalLines(t *testing.T) {
	prefix := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:fixture\r\nDESCRIPTION:"
	tail := "\r\nDTSTART:20260301T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	bad := []byte(prefix + strings.Repeat("\r\n x", maxCalendarLine) + tail)
	if _, err := ParseFeed(bad); err == nil || unfold(bad, 1<<20) != nil {
		t.Fatal("oversized logical line was accepted")
	}
	ok := []byte(prefix + "long\r\n\t description" + tail)
	events, err := ParseFeed(ok)
	if err != nil || len(events) != 1 || events[0].Description != "long description" {
		t.Fatalf("ordinary folding failed: %+v, %v", events, err)
	}
}

// TestCalendarInviteUnfoldRejoinsSplitCharacter: a writer may fold a line between the bytes of one
// character (RFC 5545 section 3.1); the unfolded line is whole again and the calendar is read.
func TestCalendarInviteUnfoldRejoinsSplitCharacter(t *testing.T) {
	// "ľ" is 0xC4 0xBE; the fold falls between its two bytes.
	folded := strings.Replace(single, "SUMMARY:Studio planning", "SUMMARY:Stretnutie s riadite\xc4\r\n \xbeom", 1)
	events := Parse([]byte(folded))
	if len(events) != 1 || events[0].Title != "Stretnutie s riaditeľom" {
		t.Fatalf("invitation: %+v", events)
	}
	feed, err := ParseFeed([]byte(folded))
	if err != nil || len(feed) != 1 || feed[0].Title != "Stretnutie s riaditeľom" {
		t.Fatalf("feed: %+v, %v", feed, err)
	}
	// Text that is not UTF-8 once unfolded is still refused.
	for _, bad := range []string{
		"SUMMARY:Studio \xff planning",
		"SUMMARY:Stretnutie s riadite\xc4\r\nX-NOTE:\xbeom",
		"SUMMARY:Stretnutie s riadite\xc4\r\n om",
	} {
		raw := []byte(strings.Replace(single, "SUMMARY:Studio planning", bad, 1))
		if events := Parse(raw); events != nil {
			t.Errorf("%q: accepted %+v", bad, events)
		}
		if _, err := ParseFeed(raw); err == nil {
			t.Errorf("%q: feed accepted", bad)
		}
	}
}

// TestCalendarWithByteOrderMark: a calendar saved with a UTF-8 byte order mark reads like one
// without it, as an invitation and as a feed; a mark anywhere else is no part of the format.
func TestCalendarWithByteOrderMark(t *testing.T) {
	marked := []byte("\ufeff" + single)
	if events := Parse(marked); len(events) != 1 || events[0].UID != "occurrence@example.com" {
		t.Fatalf("invitation: %+v", events)
	}
	if feed, err := ParseFeed(marked); err != nil || len(feed) != 1 || feed[0].Title != "Studio planning" {
		t.Fatalf("feed: %+v, %v", feed, err)
	}
	if events := Parse([]byte("\ufeff\ufeff" + single)); events != nil {
		t.Fatalf("two marks: %+v", events)
	}
}
