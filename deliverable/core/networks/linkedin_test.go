//go:build !no_linkedin

package networks

import (
	"testing"

	linkedin "go.mau.fi/mautrix-linkedin/pkg/connector"
)

func TestLinkedInRegistered(t *testing.T) {
	n, err := Get("linkedin")
	if err != nil {
		t.Fatal(err)
	}
	if n.DisplayName != "LinkedIn" || n.NeedsConfig(&Settings{}) != "" {
		t.Errorf("unexpected network: %+v", n)
	}
	connector, err := n.New(&Settings{})
	if err != nil {
		t.Fatal(err)
	}
	lc, ok := connector.(*linkedin.LinkedInConnector)
	if !ok {
		t.Fatalf("connector is %T", connector)
	}
	if got := lc.Config.FormatDisplayname(linkedin.DisplaynameParams{FirstName: "Nadja", LastName: "Ford"}); got != "Nadja Ford" {
		t.Errorf("display name = %q", got)
	}
	if got := lc.Config.FormatDisplayname(linkedin.DisplaynameParams{FirstName: "Nadja"}); got != "Nadja" {
		t.Errorf("display name without a last name = %q", got)
	}
	if got := lc.Config.FormatDisplayname(linkedin.DisplaynameParams{Organization: "Acme"}); got != "Acme" {
		t.Errorf("organization name = %q", got)
	}
	flows := n.Flows(connector)
	if len(flows) != 1 || flows[0].ID != linkedin.FlowIDCookies {
		t.Errorf("offered flows = %+v", flows)
	}
	if n.OffersFlow(linkedin.FlowIDPassword) || len(connector.GetLoginFlows()) < 2 {
		t.Error("the password flow should be hidden, not missing upstream")
	}
	pos := map[string]int{}
	for i, id := range IDs() {
		pos[id] = i
	}
	if g, ok := pos["gmessages"]; ok && pos["linkedin"] < g {
		t.Errorf("linkedin listed before Google Messages: %v", IDs())
	}
}
