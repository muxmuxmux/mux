package gmail

import (
	"context"
	"strings"

	"most/core/logos"
	"most/core/people"
	"most/core/store"
)

// RecordSenderAuth keeps Gmail's DMARC verdict on one received message for its sender address and
// organisational domain (sender-logos.md "Authenticated senders"). A message without a Gmail
// verdict records nothing.
func RecordSenderAuth(ctx context.Context, st *store.Store, raw []byte, fromAddr string, tsMS int64) error {
	addr := people.NormalizeEmail(fromAddr)
	if addr == "" {
		return nil
	}
	outcome := TopAuthResult(raw).Outcome(Network, addr)
	if outcome == "" {
		return nil
	}
	domain := logos.DomainOf(addr)
	return st.RecordSenderAuth(ctx, addr, domain, logos.OrgDomain(domain), outcome, tsMS)
}

// SenderOf is the first From address of a raw message ("" when it has none).
func SenderOf(raw []byte) string {
	for _, f := range headerFields(raw) {
		if strings.EqualFold(f.name, "From") {
			p, err := Parse([]byte("From: " + f.value + "\r\n\r\n"))
			if err == nil && len(p.From) > 0 {
				return p.From[0].Addr
			}
			return ""
		}
	}
	return ""
}
