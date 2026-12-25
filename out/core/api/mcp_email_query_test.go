package api

import (
	"testing"
	"time"
)

func TestParseEmailOperators(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	op := parseEmailOperators(`from:alice@example.com subject:"lunch plans" newer_than:7d is:unread invoice`, now)
	if op.From != "alice@example.com" || op.Subject != "lunch plans" || op.Words != "invoice" ||
		op.SinceTS != now.Add(-7*24*time.Hour).UnixMilli() {
		t.Fatalf("%+v", op)
	}
	op = parseEmailOperators("after:2026/11/01 before:2026-11-15 to:bob in:Receipts", now)
	if op.To != "bob" || op.SinceTS == 0 || op.UntilTS <= op.SinceTS || len(op.Folders) != 1 || op.Words != "" {
		t.Fatalf("%+v", op)
	}
	if op := parseEmailOperators("*", now); op.Words != "*" {
		t.Fatalf("%+v", op) // store.EmailWords drops it, so "*" lists the newest mail
	}
	if op := parseEmailOperators("newer_than:2d", now); op.Words != "" || op.SinceTS != now.Add(-48*time.Hour).UnixMilli() {
		t.Fatalf("%+v", op)
	}
}

func TestParseEmailOperatorsIgnoresAnAgeTooLongToCount(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, q := range []string{"newer_than:300y invoice", "older_than:99999999999999999999d invoice", "newer_than:2562048h invoice"} {
		if op := parseEmailOperators(q, now); op.SinceTS != 0 || op.UntilTS != 0 || op.Words != "invoice" {
			t.Fatalf("%q = %+v", q, op)
		}
	}
	// The longest ages that still count keep their bound.
	if op := parseEmailOperators("newer_than:292y", now); op.SinceTS != now.Add(-292*365*24*time.Hour).UnixMilli() {
		t.Fatalf("%+v", op)
	}
	if d, ok := relativeAge("2562047h"); !ok || d != 2562047*time.Hour {
		t.Fatalf("%v %v", d, ok)
	}
}
