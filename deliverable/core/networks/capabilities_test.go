package networks

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

// Every linked network declares every capability, Yes or No with a reason, and its row agrees
// with the hooks it registers (networks.md "Capabilities").
func TestEveryNetworkDeclaresEveryCapability(t *testing.T) {
	for _, id := range IDs() {
		n := registry[id]
		if _, ok := declared[id]; !ok {
			t.Errorf("%s has no row in capabilities.go's declared table", id)
			continue
		}
		for name, c := range n.Caps.fields() {
			if c.Reason == "" {
				t.Errorf("%s.%s says neither how nor why not", id, name)
			}
		}
		if (n.Wake != nil) != n.Caps.Wake.Supported {
			t.Errorf("%s: Wake hook set = %v, but Caps.Wake.Supported = %v", id, n.Wake != nil, n.Caps.Wake.Supported)
		}
		if n.Reset != nil && n.Wake == nil {
			t.Errorf("%s registers Reset without Wake: the core resets only logins whose wake check went unanswered, so it would never run", id)
		}
		if (n.Requests != nil || n.AcceptMessageRequest != nil) && !n.Caps.Requests.Supported {
			t.Errorf("%s registers a requests hook but Caps.Requests says No", id)
		}
		if (n.LiveLocation != nil) != n.Caps.LiveLocationSend.Supported {
			t.Errorf("%s: LiveLocation hook set = %v, but Caps.LiveLocationSend.Supported = %v", id, n.LiveLocation != nil, n.Caps.LiveLocationSend.Supported)
		}
		if n.Directory != nil && !n.Caps.Directory.Supported {
			t.Errorf("%s registers a Directory hook but Caps.Directory says No", id)
		}
	}
	// A row only for a network some build leaves out (Signal without libsignal, Matrix without goolm).
	for id := range declared {
		if _, ok := registry[id]; !ok && id != "signal" && id != "matrix" {
			t.Errorf("declared has a row for %s, which is not a network", id)
		}
	}
}

// The app's NetworkSpecs (deliverable/app/.../NetworkSpecs.kt) lists every bridge network and
// source the core runs, so the UI's per-network tables can't miss one.
func TestAppNetworkSpecsListEveryNetwork(t *testing.T) {
	raw, err := os.ReadFile("../../app/shared/src/commonMain/kotlin/io/most/shared/NetworkSpecs.kt")
	if err != nil {
		t.Skipf("no app sources beside the core: %v", err)
	}
	specs := map[string]bool{}
	for _, m := range regexp.MustCompile(`NetworkSpec\("([a-z]+)"`).FindAllStringSubmatch(string(raw), -1) {
		specs[m[1]] = true
	}
	// Constants the Kotlin rows use instead of a literal ID.
	for _, m := range regexp.MustCompile(`NetworkSpec\((ArrivalsNetwork|PhoneNetwork)`).FindAllStringSubmatch(string(raw), -1) {
		specs[map[string]string{"ArrivalsNetwork": "quickshare", "PhoneNetwork": "androidcalllog"}[m[1]]] = true
	}
	want := append(IDs(), "gmail", "outlook", "github", "bitchat", "localsend", "kdeconnect", "quickshare", "androidcalllog")
	var missing []string
	for _, id := range want {
		if !specs[id] {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("NetworkSpecs.kt has no row for %v; add one (networks.md \"Adding a network\")", missing)
	}
}

func TestBroadcastRefusal(t *testing.T) {
	for _, id := range []string{"discord", "x", "irc", "line", "googlechat", "bonjour", "bitchat", "localsend", "kdeconnect"} {
		if BroadcastRefusal(id) == "" {
			t.Errorf("%s must refuse broadcasts (outbound.md \"Ban safety\")", id)
		}
	}
	if BroadcastRefusal("whatsapp") != "" || BroadcastRefusal("gmail") != "" {
		t.Error("WhatsApp and email take broadcasts")
	}
}

// The app's liveLocation column says Yes exactly where the core follows live locations
// (live_location_receive), so the card never promises updates most does not receive.
func TestAppLiveLocationFollowsTheCore(t *testing.T) {
	raw, err := os.ReadFile("../../app/shared/src/commonMain/kotlin/io/most/shared/NetworkSpecs.kt")
	if err != nil {
		t.Skipf("no app sources beside the core: %v", err)
	}
	rows := regexp.MustCompile(`NetworkSpec\("([a-z]+)"`).FindAllStringSubmatchIndex(string(raw), -1)
	for i, m := range rows {
		end := len(raw)
		if i+1 < len(rows) {
			end = rows[i+1][0]
		}
		id, row := string(raw[m[2]:m[3]]), string(raw[m[0]:end])
		n, ok := registry[id]
		if !ok {
			continue
		}
		app := regexp.MustCompile(`liveLocation = Feature\.Yes`).MatchString(row)
		if app != n.Caps.LiveLocationReceive.Supported {
			t.Errorf("%s: NetworkSpecs liveLocation Yes = %v, core live_location_receive = %v", id, app, n.Caps.LiveLocationReceive.Supported)
		}
	}
}
