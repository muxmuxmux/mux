package api

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"most/core/phonetools"
)

func phoneCall(t *testing.T, c *Core, method string, params any) Response {
	t.Helper()
	p, _ := json.Marshal(params)
	req, _ := json.Marshal(Request{Method: method, Params: p})
	var res Response
	if err := json.Unmarshal(c.Call(req), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// TestPhoneToolBridge runs one session tool and one per-use tool through the host calls and events
// the native app uses (core-api.md "Phone tool bridge").
func TestPhoneToolBridge(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	events := make(chan map[string]any, 64)
	core.SetEventHandler(func(b []byte) {
		var e map[string]any
		if json.Unmarshal(b, &e) == nil && strings.HasPrefix(e["type"].(string), "phone.") {
			events <- e
		}
	})
	nextEvent := func(want string) map[string]any {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e["type"] == want {
					return e
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("no %s event", want)
			}
		}
	}

	// Phone tools are not Core methods.
	if res := phoneCall(t, core, "phone.battery.get", map[string]any{}); res.OK {
		t.Fatal("phone.battery.get answered as a Core method")
	}
	if res := phoneCall(t, core, "phonetools.host.capabilities", map[string]any{"tools": []string{"phone.battery.get", "phone.tts.speak"}}); !res.OK {
		t.Fatal(res.Error)
	}
	phoneCall(t, core, "phonetools.host.state", map[string]any{"visible": true, "unlocked": true})
	reg := core.PhoneTools()
	p := reg.OpenSession("profile-a")
	if res := phoneCall(t, core, "phonetools.session.set", map[string]any{"session_id": p.Session, "tool": "phone.battery.get", "enabled": true}); !res.OK {
		t.Fatal(res.Error)
	}
	if res := phoneCall(t, core, "phonetools.session.set", map[string]any{"session_id": p.Session, "tool": "phone.tts.speak", "enabled": true}); res.OK {
		t.Fatal("per-use tool enabled for the session")
	}

	done := make(chan phonetools.Result, 1)
	go func() { done <- reg.Invoke(context.Background(), p, "phone.battery.get", nil, "") }()
	req := nextEvent("phone.request")
	res := phoneCall(t, core, "phonetools.host.complete", map[string]any{
		"request_id": req["request_id"], "outcome": "ok", "result": map[string]any{"percent": 80, "charging": false}})
	if !res.OK || res.Result.(map[string]any)["accepted"] != true {
		t.Fatalf("complete = %+v", res)
	}
	if r := <-done; r.Outcome != phonetools.OK || r.Result["percent"] != int64(80) {
		t.Fatalf("battery = %+v", r)
	}

	first := reg.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"Hello Bob"}`), "")
	ap := nextEvent("phone.approval")
	if ap["proposal_id"] != first.ProposalID || ap["args"].(map[string]any)["text"] != "Hello Bob" {
		t.Fatalf("approval = %+v", ap)
	}
	if res := phoneCall(t, core, "phonetools.approval.decide", map[string]any{"proposal_id": first.ProposalID, "approve": false}); res.Result.(map[string]any)["accepted"] != true {
		t.Fatalf("decide = %+v", res)
	}
	nextEvent("phone.approval.closed")

	phoneCall(t, core, "phonetools.host.state", map[string]any{"visible": false, "unlocked": true})
	if r := reg.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"Hello Bob"}`), ""); r.Outcome != phonetools.ForegroundRequired {
		t.Fatalf("background = %s", r.Outcome)
	}
}
