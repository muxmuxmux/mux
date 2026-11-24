package gmail

import (
	"bytes"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Authentication-Results (RFC 8601) as Gmail writes it (email.md "Authentication results",
// sender-logos.md "Authenticated senders"). This is the one shared helper for every feature that
// needs Gmail's verdict on a message: only the topmost Authentication-Results header counts, and
// only when Gmail's receiving server (authserv-id GmailAuthServID) wrote it. Headers further down
// were added before the message reached Gmail, possibly by the sender, and are never trusted.

// GmailAuthServID is the authserv-id of the Authentication-Results header Gmail adds on receipt.
const GmailAuthServID = "mx.google.com"

// AuthResults is one parsed Authentication-Results header.
type AuthResults struct {
	// AuthServID is the server that wrote the header, lowercased.
	AuthServID string
	// Results are the method results in header order.
	Results []AuthResult
}

// AuthResult is one method's result, such as dmarc=pass header.from=example.com.
type AuthResult struct {
	Method string // lowercased: "dmarc", "dkim", "spf", ...
	Result string // lowercased: "pass", "fail", "none", ...
	Reason string
	// Props are the properties by lowercased "ptype.property" ("header.from", "smtp.mailfrom").
	Props map[string]string
}

// Find returns the first result of a method, or nil.
func (a *AuthResults) Find(method string) *AuthResult {
	if a == nil {
		return nil
	}
	for i := range a.Results {
		if a.Results[i].Method == method {
			return &a.Results[i]
		}
	}
	return nil
}

// ParseAuthResults parses one Authentication-Results header value. Comments are dropped; a value
// without an authserv-id yields nil.
func ParseAuthResults(value string) *AuthResults {
	parts := splitOutsideQuotes(stripComments(value), ';')
	if len(parts) == 0 {
		return nil
	}
	head := strings.Fields(parts[0])
	if len(head) == 0 {
		return nil
	}
	out := &AuthResults{AuthServID: strings.ToLower(head[0])}
	for _, p := range parts[1:] {
		toks := fieldsOutsideQuotes(p)
		if len(toks) == 0 {
			continue
		}
		method, result, ok := strings.Cut(toks[0], "=")
		if !ok {
			continue // "none", or junk
		}
		r := AuthResult{Method: strings.ToLower(strings.TrimSpace(method)), Result: strings.ToLower(unquote(result)), Props: map[string]string{}}
		if m, _, found := strings.Cut(r.Method, "/"); found {
			r.Method = m
		}
		for _, t := range toks[1:] {
			k, v, ok := strings.Cut(t, "=")
			if !ok {
				continue
			}
			k = strings.ToLower(strings.TrimSpace(k))
			if k == "reason" {
				r.Reason = unquote(v)
			} else if strings.Contains(k, ".") {
				if _, dup := r.Props[k]; !dup {
					r.Props[k] = unquote(v)
				}
			}
		}
		out.Results = append(out.Results, r)
	}
	return out
}

// TopAuthResults returns the topmost Authentication-Results header of a raw message when its
// authserv-id is authServID, otherwise nil: a lower header is never used in its place.
func TopAuthResults(raw []byte, authServID string) *AuthResults {
	for _, f := range headerFields(raw) {
		if !strings.EqualFold(f.name, "Authentication-Results") {
			continue
		}
		ar := ParseAuthResults(f.value)
		if ar == nil || ar.AuthServID != strings.ToLower(authServID) {
			return nil
		}
		return ar
	}
	return nil
}

// DMARCVerdict is Gmail's DMARC verdict on a message for its From domain.
type DMARCVerdict struct {
	// Result is the dmarc result ("pass", "fail", "none", ...); "" when Gmail gave none.
	Result string
	// HeaderFrom is the domain the verdict is about, lowercased.
	HeaderFrom string
	// Aligned is true when HeaderFrom is the domain of the message's From address, or a parent of
	// it that is still a registrable domain: Gmail names the organisational domain for mail from a
	// subdomain (From mail.bank.example, header.from=bank.example).
	Aligned bool
}

// Pass reports a DMARC pass aligned with the From domain: the sender really is its domain.
func (v DMARCVerdict) Pass() bool { return v.Result == "pass" && v.Aligned }

// Outcome is the verdict as kept per sender: "pass", "unaligned" (a pass for another domain),
// the result itself ("fail", "none", ...), or "" when Gmail gave no verdict.
func (v DMARCVerdict) Outcome() string {
	if v.Result == "pass" && !v.Aligned {
		return "unaligned"
	}
	return v.Result
}

// GmailDMARC reads Gmail's DMARC verdict from a raw message's topmost Authentication-Results
// header, for the domain of fromAddr.
func GmailDMARC(raw []byte, fromAddr string) DMARCVerdict {
	ar := TopAuthResults(raw, GmailAuthServID)
	d := ar.Find("dmarc")
	if d == nil {
		return DMARCVerdict{}
	}
	v := DMARCVerdict{Result: d.Result, HeaderFrom: strings.ToLower(strings.TrimSuffix(d.Props["header.from"], "."))}
	if i := strings.LastIndexByte(fromAddr, '@'); i >= 0 && v.HeaderFrom != "" {
		from := strings.ToLower(strings.TrimSuffix(fromAddr[i+1:], "."))
		if from == v.HeaderFrom {
			v.Aligned = true
		} else if strings.HasSuffix(from, "."+v.HeaderFrom) {
			_, err := publicsuffix.EffectiveTLDPlusOne(v.HeaderFrom)
			v.Aligned = err == nil
		}
	}
	return v
}

type headerField struct{ name, value string }

// maxHeaderBytes bounds how much of a message is read as its header.
const maxHeaderBytes = 256 << 10

// headerFields returns the message's header fields in order, unfolded.
func headerFields(raw []byte) []headerField {
	if len(raw) > maxHeaderBytes {
		raw = raw[:maxHeaderBytes]
	}
	var out []headerField
	for len(raw) > 0 {
		line := raw
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			line, raw = raw[:i], raw[i+1:]
		} else {
			raw = nil
		}
		line = bytes.TrimRight(line, "\r")
		if len(line) == 0 {
			break // end of the header
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(out) > 0 {
				out[len(out)-1].value += " " + strings.TrimSpace(string(line))
			}
			continue
		}
		name, value, ok := bytes.Cut(line, []byte{':'})
		if !ok {
			continue
		}
		out = append(out, headerField{strings.TrimSpace(string(name)), strings.TrimSpace(string(value))})
	}
	return out
}

// stripComments removes RFC 5322 comments (nested parentheses), keeping quoted strings intact.
func stripComments(s string) string {
	var b strings.Builder
	depth, quoted, escaped := 0, false, false
	for _, r := range s {
		switch {
		case escaped:
			escaped = false
			if depth == 0 {
				b.WriteRune(r)
			}
			continue
		case r == '\\':
			escaped = true
			if depth == 0 {
				b.WriteRune(r)
			}
			continue
		case quoted:
			if r == '"' {
				quoted = false
			}
			b.WriteRune(r)
			continue
		case r == '"' && depth == 0:
			quoted = true
			b.WriteRune(r)
			continue
		case r == '(':
			depth++
			continue
		case r == ')' && depth > 0:
			depth--
			if depth == 0 {
				b.WriteRune(' ')
			}
			continue
		}
		if depth == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitOutsideQuotes(s string, sep rune) []string {
	var out []string
	var b strings.Builder
	quoted := false
	for _, r := range s {
		if r == '"' {
			quoted = !quoted
		}
		if r == sep && !quoted {
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	return append(out, b.String())
}

func fieldsOutsideQuotes(s string) []string {
	var out []string
	var b strings.Builder
	quoted := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		if r == '"' {
			quoted = !quoted
		}
		if !quoted && (r == ' ' || r == '\t' || r == '\r' || r == '\n') {
			flush()
			continue
		}
		b.WriteRune(r)
	}
	flush()
	// "a = b" written with spaces around "=" joins back into one token.
	var joined []string
	for i := 0; i < len(out); i++ {
		t := out[i]
		for i+1 < len(out) && (strings.HasSuffix(t, "=") || strings.HasPrefix(out[i+1], "=")) {
			t += out[i+1]
			i++
		}
		joined = append(joined, t)
	}
	return joined
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.ReplaceAll(s[1:len(s)-1], `\"`, `"`)
	}
	return s
}
