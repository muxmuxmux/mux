package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

// TestIncomingEventExcerptCarriesTheDeviceOffset pins that the event times an incoming turn gives
// the model carry the device's UTC offset (mux-ai.md "Date and time"), and that the retained
// length of an excerpt written under another offset still previews the whole event.
func TestIncomingEventExcerptCarriesTheDeviceOffset(t *testing.T) {
	c, _ := newBareCoreWith(t, nil, time.FixedZone("UTC-05:00", -5*60*60))
	start := time.Date(2026, time.December, 3, 14, 0, 0, 0, time.UTC)
	times := devicecalendar.Payload{Start: start.UnixMilli(), End: start.Add(time.Hour).UnixMilli(), Description: "Bring the signed forms"}
	payload, err := json.Marshal(times)
	if err != nil {
		t.Fatal(err)
	}
	event := &store.Item{Kind: "event", Summary: "Dentist", Payload: payload}
	local := string(c.incomingExcerpt(event))
	if !strings.Contains(local, `"starts":"2026-12-03T09:00:00-05:00"`) || !strings.Contains(local, `"ends":"2026-12-03T10:00:00-05:00"`) ||
		!strings.HasSuffix(local, `"details":"Bring the signed forms"}`) {
		t.Fatalf("event excerpt = %s", local)
	}
	utc := []rune(analyzerEventExcerpt(event, times, time.UTC))
	if len(utc) >= len([]rune(local)) {
		t.Fatalf("the fixture's UTC excerpt is not the shorter one: %s", string(utc))
	}
	if got := c.incomingPreview(event, len(utc)); got != local {
		t.Fatalf("event preview = %s, want the whole excerpt %s", got, local)
	}

	message := &store.Item{Kind: "message", Summary: "See you at nine"}
	if got := c.incomingPreview(message, 3); got != "See" {
		t.Fatalf("message preview = %q, want the retained three runes", got)
	}
	if got := c.incomingPreview(message, incomingExcerptMax); got != message.Summary {
		t.Fatalf("message preview = %q, want the whole message", got)
	}
}
