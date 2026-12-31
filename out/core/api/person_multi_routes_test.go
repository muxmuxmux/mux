package api

import (
	"os"
	"regexp"
	"testing"

	"most/core/networks"
)

func TestEveryNetworkDeclaresPersonMultiText(t *testing.T) {
	raw, err := os.ReadFile("../../app/shared/src/commonMain/kotlin/io/most/shared/NetworkSpecs.kt")
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, id := range networks.IDs() {
		known[id] = true
	}
	for _, match := range regexp.MustCompile(`NetworkSpec\(\s*(?:"([a-z0-9_-]+)"|([A-Z][[:alnum:]_]*))`).FindAllStringSubmatch(string(raw), -1) {
		id := match[1]
		if id == "" {
			id = map[string]string{"ArrivalsNetwork": "quickshare", "PhoneNetwork": "androidcalllog"}[match[2]]
			if id == "" {
				t.Fatalf("register the source behind NetworkSpecs.%s in the multi-send eligibility coverage", match[2])
			}
		}
		known[id] = true
	}
	for id := range known {
		rule, ok := personMultiTextRoutes[id]
		if !ok || rule.reason == "" {
			t.Errorf("%s must declare a person multi-send transport or an exclusion reason", id)
		}
	}
	for id := range personMultiTextRoutes {
		if !known[id] {
			t.Errorf("%s is no longer a registered source", id)
		}
	}
	for _, id := range []string{"applefindmy", "googlefindhub", "androidsms", "imessage", "androidcalllog"} {
		if personMultiTextRoutes[id].transport != personMultiUnsupported {
			t.Errorf("%s must not become a text route through a read or handoff capability", id)
		}
	}
	if personMultiTextRoutes[muxChatNetwork].transport != personMultiMux {
		t.Fatal("Mux messages must use its native paired-device transport")
	}
}

func TestPersonMultiTextOnlyRestrictsBridgeCommandsOnTheSelectedBridge(t *testing.T) {
	if err := validatePersonMultiText("telegram", "!telegram status"); err == nil {
		t.Fatal("the aggregate could execute a Telegram bridge command")
	}
	for _, network := range []string{"bitchat", "muxchat", "localsend", "kdeconnect"} {
		if err := validatePersonMultiText(network, "!"+network+" is plain text here"); err != nil {
			t.Errorf("%s lost native text parity: %v", network, err)
		}
	}
}
