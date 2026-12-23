package api

import (
	"encoding/json"
	"regexp"
	"strings"

	"most/core/sources/gmail"
	"most/core/store"
)

const (
	followupTriggerPatternBytes = 256
	followupTriggerFieldBytes   = 16 * 1024
	followupTriggerPayloadBytes = 128 * 1024
	followupTriggerAddresses    = 64
)

type followupMatchPattern struct {
	Kind, Value string
}

type followupArrivalRule struct {
	AccountID      string
	ConversationID int64
	StartsAt       int64
	ExpiresAt      int64
	From, To, CC   *followupMatchPattern
	Subject, Body  *followupMatchPattern
}

func (rule followupArrivalRule) matches(item *store.Item) bool {
	if item == nil || item.FromMe || item.Redacted || item.ArchiveReadOnly || item.RelationType != "" ||
		item.Kind != "message" && item.Kind != "email" ||
		rule.AccountID != "" && item.AccountID != rule.AccountID ||
		rule.ConversationID != 0 && item.ConversationID != rule.ConversationID ||
		rule.StartsAt != 0 && item.TS < rule.StartsAt ||
		rule.ExpiresAt != 0 && item.TS >= rule.ExpiresAt {
		return false
	}
	from, subject, body := item.SenderMXID, "", item.Summary
	var to, cc []gmail.Address
	if item.Kind == "email" {
		var mail gmail.Payload
		if len(item.Payload) > followupTriggerPayloadBytes || json.Unmarshal(item.Payload, &mail) != nil || mail.Unreadable {
			// Metadata-free rules can still match the envelope. No text or headers
			// can be inferred from a placeholder or an unparsed payload.
			from, body = "", ""
		} else {
			from, to, cc, subject, body = mail.From.Addr, mail.To, mail.Cc, mail.Subject, mail.Text
		}
	}
	return rule.From.matches(from) && rule.To.matchesAddresses(to) && rule.CC.matchesAddresses(cc) &&
		rule.Subject.matches(subject) && rule.Body.matches(body)
}

func (p *followupMatchPattern) matches(field string) bool {
	if p == nil {
		return true
	}
	if field == "" || len(field) > followupTriggerFieldBytes || strings.TrimSpace(p.Value) == "" ||
		len(p.Value) > followupTriggerPatternBytes {
		return false
	}
	switch p.Kind {
	case "literal":
		return strings.Contains(strings.ToLower(field), strings.ToLower(p.Value))
	case "regex":
		re, err := regexp.Compile(p.Value)
		return err == nil && re.MatchString(field)
	default:
		return false
	}
}

func (p *followupMatchPattern) matchesAddresses(addresses []gmail.Address) bool {
	if p == nil {
		return true
	}
	if len(addresses) > followupTriggerAddresses {
		return false
	}
	for _, address := range addresses {
		if p.matches(address.Addr) {
			return true
		}
	}
	return false
}
