//go:build goolm

package matrix

import (
	"net/url"
	"testing"

	"maunium.net/go/mautrix"
)

func TestPairedHistoryPrincipalRequiresHTTPSAndKeepsTheClientBase(t *testing.T) {
	for _, tt := range []struct {
		address, expected string
	}{
		{"https://EXAMPLE.ORG:443/client/", "https://example.org/client"},
		{"https://example.org:9443/client", "https://example.org:9443/client"},
		{"https://example.org/another-client", "https://example.org/another-client"},
		{"http://example.org/client", ""},
		{"https://example.org/client?opaque=value", ""},
		{"https://user@example.org/client", ""},
	} {
		base, err := url.Parse(tt.address)
		if err != nil {
			t.Fatal(err)
		}
		c := &MatrixClient{cli: &mautrix.Client{HomeserverURL: base, UserID: "@alice:example.org", AccessToken: "fixture-token"}}
		principal, realm := c.PairedHistoryPrincipal()
		if realm != tt.expected || (principal != "") != (tt.expected != "") {
			t.Fatalf("scope result at %q = %q, %q", tt.address, principal, realm)
		}
	}
}
