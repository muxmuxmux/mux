package api

import (
	"testing"

	"maunium.net/go/mautrix/bridgev2"
)

func TestGoogleChatProviderFactFields(t *testing.T) {
	info := &bridgev2.UserInfo{Name: name(" Alex Example "),
		Identifiers: []string{"mailto:Alex@example.com", "tel:+16135550101", "mailto:", "not-a-profile-url"}}
	facts := googleChatProfileFacts(info)
	if len(facts) != 2 || facts[0].Predicate != "contact.name" || facts[0].ValueType != "text" || facts[0].Value != "Alex Example" ||
		facts[1].Predicate != "contact.email" || facts[1].ValueType != "email" || facts[1].Value != "alex@example.com" {
		t.Fatalf("unexpected provider observations: %+v", facts)
	}
}
