package tracking

import (
	"strings"
	"testing"
	"time"
)

func BenchmarkFlightRulesOrdinaryEmail(b *testing.B) {
	body := strings.Repeat("Thanks for shopping with Example Shop. Your receipt is attached and your points balance was updated.\n", 200)
	in := &Input{Network: "gmail", TS: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), From: "news@example.com", Domain: "example.com",
		FromName: "Example Shop", Subject: "Your receipt", Text: body, Zone: time.UTC}
	b.ReportAllocs()
	for b.Loop() {
		if fs := flightRules(in); len(fs) != 0 {
			b.Fatal("an ordinary email is no flight")
		}
	}
}
