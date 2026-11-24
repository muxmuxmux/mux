package gmail

import (
	"regexp"
	"strings"
)

// AuthResult is what the topmost Authentication-Results header says about a message's From domain
// (email.md "Authentication", tracking.md "The authentication gate").
type AuthResult struct {
	// DMARC is the header's dmarc result ("pass", "fail", "none", …), or "" without a header.
	DMARC string `json:"dmarc,omitempty"`
	// Domain is the From domain the result is for (header.from).
	Domain string `json:"domain,omitempty"`
	// Server is the authserv-id ("mx.google.com"), empty for Microsoft's header.
	Server string `json:"server,omitempty"`
}

var (
	dmarcRe      = regexp.MustCompile(`(?i)\bdmarc\s*=\s*([a-z]+)`)
	headerFromRe = regexp.MustCompile(`(?i)\bheader\.from\s*=\s*"?([^\s;"()]+)`)
)

// ParseAuthResults reads one Authentication-Results header value.
func ParseAuthResults(v string) AuthResult {
	v = strings.Join(strings.Fields(v), " ")
	if v == "" {
		return AuthResult{}
	}
	var a AuthResult
	first, _, _ := strings.Cut(v, ";")
	first = strings.TrimSpace(first)
	if !strings.Contains(first, "=") {
		// The authserv-id, optionally with a version: "mx.google.com" or "mx.example.com 1".
		a.Server = strings.ToLower(strings.Fields(first + " ")[0])
	}
	if m := dmarcRe.FindStringSubmatch(v); m != nil {
		a.DMARC = strings.ToLower(m[1])
	}
	if m := headerFromRe.FindStringSubmatch(v); m != nil {
		a.Domain = strings.ToLower(strings.TrimSuffix(m[1], "."))
	}
	return a
}

// Authenticated reports whether the result passes DMARC for the From address's own domain, written
// by the receiving server of the account's provider: mx.google.com for Gmail; for Outlook none
// (Microsoft's header carries no authserv-id) or a Microsoft host.
func (a AuthResult) Authenticated(network, fromAddr string) bool {
	if a.DMARC != "pass" || a.Domain == "" {
		return false
	}
	_, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(fromAddr)), "@")
	// Gmail names the organizational domain for mail from a subdomain ("header.from=example.com" for
	// "news.example.com"), which DMARC's relaxed alignment accepts.
	if !ok || !strings.Contains(a.Domain, ".") || domain != a.Domain && !strings.HasSuffix(domain, "."+a.Domain) {
		return false
	}
	switch network {
	case "gmail":
		return a.Server == "mx.google.com"
	case "outlook":
		s := a.Server
		return s == "" || s == "outlook.com" || strings.HasSuffix(s, ".outlook.com") || s == "hotmail.com" || strings.HasSuffix(s, ".hotmail.com")
	}
	return false
}
