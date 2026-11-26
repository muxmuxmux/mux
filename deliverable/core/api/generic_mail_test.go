package api

import (
	"os"
	"strings"
	"testing"

	"most/core/sources/gmail"
)

func TestGenericMailLoginUsesTLSSettings(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Shutdown() })
	for _, test := range []struct {
		network string
		port    string
	}{{gmail.IMAPNetwork, "993"}, {gmail.POP3Network, "995"}} {
		t.Run(test.network, func(t *testing.T) {
			resp, err := core.loginStart(test.network, incomingMailFlow)
			if err != nil {
				t.Fatal(err)
			}
			fields := resp.Step.UserInputParams.Fields
			if len(fields) != 5 || fields[2].ID != "port" || fields[2].DefaultValue != test.port {
				t.Fatal("wrong fields for incoming TLS")
			}
			info := genericMailNetworkInfo(test.network)
			if info.Capabilities == nil || info.Capabilities.Broadcasts.Supported || info.Capabilities.StartByEmail.Supported {
				t.Fatal("a receiving-only account advertises outbound capabilities")
			}
			values := map[string]string{"email": "reader@example.com", "server": "https://example.com", "password": "fixture password"}
			bad, err := core.loginSubmit(resp.LoginID, resp.Step.StepID, values)
			if err != nil || bad == nil || !bad.Repeated || !strings.Contains(bad.Error, "hostname") {
				t.Fatalf("expected invalid host rejected on the same step: %v, %+v", err, bad)
			}
			values["server"] = "example.com"
			values["password"] = "fixture\r\nQUIT"
			if _, err = core.loginSubmit(resp.LoginID, resp.Step.StepID, values); err == nil {
				t.Fatal("credential contained a protocol line break")
			}
			accounts, err := core.Store.ListAccountsByNetwork(core.ctx, test.network)
			if err != nil || len(accounts) != 0 {
				t.Fatalf("invalid login stored an account: %v", err)
			}
		})
	}
}

func TestMailServerAddress(t *testing.T) {
	if got, err := mailServerAddress(" EXAMPLE.com. ", "0993"); err != nil || got != "example.com:993" {
		t.Fatalf("canonical host: %q, %v", got, err)
	}
	if got, err := mailServerAddress("[2001:db8::1]", "995"); err != nil || got != "[2001:db8::1]:995" {
		t.Fatalf("IPv6 host: %q, %v", got, err)
	}
	for _, pair := range [][2]string{{"/var/run/server", "993"}, {"example.com:993", "993"}, {"example.com", "0"}, {"example.com", "65536"}} {
		if _, err := mailServerAddress(pair[0], pair[1]); err == nil {
			t.Fatalf("accepted invalid fixture: %q", pair)
		}
	}
}
