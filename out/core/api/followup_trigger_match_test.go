package api

import (
	"encoding/json"
	"strings"
	"testing"

	"most/core/sources/gmail"
	"most/core/store"
)

func TestFollowupArrivalMatchesBoundStructuredEvidence(t *testing.T) {
	p := func(kind, value string) *followupMatchPattern { return &followupMatchPattern{kind, value} }
	mail := gmail.Payload{
		From: gmail.Address{Addr: "seller@example.com"}, To: []gmail.Address{{Addr: "buyer@example.com"}},
		Cc: []gmail.Address{{Addr: "helper@example.com"}}, Subject: "Pickup Window", Text: "Ready at 4",
		Quoted: "The prior message said delayed",
	}
	body, err := json.Marshal(mail)
	if err != nil {
		t.Fatal(err)
	}
	item := store.Item{Kind: "email", AccountID: "fixture", ConversationID: 7, TS: 100, Payload: body}
	rule := followupArrivalRule{AccountID: "fixture", ConversationID: 7, StartsAt: 100, ExpiresAt: 200,
		From: p("regex", `^seller@example\.com$`), To: p("literal", "BUYER@EXAMPLE.COM"),
		CC: p("literal", "helper@"), Subject: p("literal", "pickup"), Body: p("regex", `Ready at [0-9]`)}
	if !rule.matches(&item) {
		t.Fatal("valid message at inclusive start failed matching")
	}
	for name, change := range map[string]func(*store.Item){
		"cross account":      func(i *store.Item) { i.AccountID = "another" },
		"cross chat":         func(i *store.Item) { i.ConversationID = 8 },
		"expired":            func(i *store.Item) { i.TS = 200 },
		"not started":        func(i *store.Item) { i.TS = 99 },
		"sent message":       func(i *store.Item) { i.FromMe = true },
		"archive":            func(i *store.Item) { i.ArchiveReadOnly = true },
		"redaction":          func(i *store.Item) { i.Redacted = true },
		"malformed metadata": func(i *store.Item) { i.Payload = []byte(`"seller@example.com"`) },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := item
			change(&candidate)
			if rule.matches(&candidate) {
				t.Fatal("ineligible message matched")
			}
		})
	}
	rule.Body = p("literal", "delayed")
	if rule.matches(&item) {
		t.Fatal("quoted email body became current evidence")
	}
	rule.Body = p("regex", `(?=Ready)`)
	if rule.matches(&item) {
		t.Fatal("unsupported regex matched")
	}
	rule.Body = p("regex", strings.Repeat("x", followupTriggerPatternBytes+1))
	if rule.matches(&item) {
		t.Fatal("oversized regex matched")
	}
	chat := store.Item{Kind: "message", AccountID: "fixture", ConversationID: 7, TS: 100, SenderMXID: "@seller:example.com",
		Summary: "From: seller@example.com To: buyer@example.com, subject Pickup; Ready at 4"}
	if rule.matches(&chat) {
		t.Fatal("pasted headers became structured metadata")
	}
	rule = followupArrivalRule{AccountID: "fixture", From: p("literal", "@seller:"), Body: p("literal", "ready at 4")}
	if !rule.matches(&chat) {
		t.Fatal("valid scoped chat evidence did not match")
	}
}
