package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLinkedInLoginFlow starts and stops the core with only LinkedIn, not logged in, and checks that
// the login it offers is the webview cookie step (chat-networks.md "LinkedIn"). Starting the step
// makes no request to LinkedIn.
func TestLinkedInLoginFlow(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"linkedin"}})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	core.SetEventHandler(func(data []byte) {
		if strings.Contains(string(data), `"core.ready"`) {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	})
	select {
	case <-ready:
	case <-time.After(60 * time.Second):
		t.Fatal("core did not become ready")
	}
	defer core.Shutdown()

	call := func(req string, out any) Response {
		t.Helper()
		var resp Response
		if err := json.Unmarshal(core.Call([]byte(req)), &resp); err != nil {
			t.Fatal(err)
		}
		if out != nil && resp.OK {
			raw, _ := json.Marshal(resp.Result)
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatal(err)
			}
		}
		return resp
	}

	var nets []NetworkInfo
	if resp := call(`{"method":"networks.list"}`, &nets); !resp.OK {
		t.Fatalf("networks.list: %s", resp.Error)
	}
	var li *NetworkInfo
	for i := range nets {
		if nets[i].ID == "linkedin" {
			li = &nets[i]
		}
	}
	if li == nil || !li.Running || li.DisplayName != "LinkedIn" || li.NeedsConfig != "" {
		t.Fatalf("linkedin not running: %+v", li)
	}
	if len(li.Flows) != 1 || li.Flows[0].ID != "cookies" {
		t.Fatalf("linkedin should offer only the cookie flow: %+v", li.Flows)
	}

	if resp := call(`{"method":"login.start","params":{"network":"linkedin","flow_id":"password"}}`, nil); resp.OK {
		t.Fatal("the hidden password flow started")
	}

	type source struct {
		Type            string `json:"type"`
		Name            string `json:"name"`
		RequestURLRegex string `json:"request_url_regex"`
	}
	var start struct {
		LoginID string `json:"login_id"`
		Step    struct {
			Type    string `json:"type"`
			StepID  string `json:"step_id"`
			Cookies struct {
				URL               string `json:"url"`
				WaitForURLPattern string `json:"wait_for_url_pattern"`
				ExtractJS         string `json:"extract_js"`
				Fields            []struct {
					ID       string   `json:"id"`
					Required bool     `json:"required"`
					Sources  []source `json:"sources"`
				} `json:"fields"`
			} `json:"cookies"`
		} `json:"step"`
	}
	if resp := call(`{"method":"login.start","params":{"network":"linkedin"}}`, &start); !resp.OK {
		t.Fatalf("login.start: %s", resp.Error)
	}
	st := start.Step
	if st.Type != "cookies" || st.StepID != "fi.mau.linkedin.login.enter_cookies" {
		t.Fatalf("unexpected first step: %+v", st)
	}
	c := st.Cookies
	if !strings.Contains(c.URL, "linkedin.com/login") || !strings.Contains(c.WaitForURLPattern, "feed") || c.ExtractJS == "" {
		t.Errorf("cookie step params: %+v", c)
	}
	required := map[string]string{}
	for _, f := range c.Fields {
		if !f.Required {
			continue
		}
		if len(f.Sources) != 1 || f.Sources[0].Type != "request_header" || f.Sources[0].RequestURLRegex == "" {
			t.Errorf("field %s: unexpected sources %+v", f.ID, f.Sources)
			continue
		}
		required[f.ID] = f.Sources[0].Name
	}
	want := map[string]string{
		"fi.mau.linkedin.login.cookie_header":      "Cookie",
		"fi.mau.linkedin.login.x_li_track":         "X-LI-Track",
		"fi.mau.linkedin.login.x_li_page_instance": "X-LI-Page-Instance",
	}
	if len(required) != len(want) {
		t.Errorf("required fields = %v, want %v", required, want)
	}
	for id, header := range want {
		if required[id] != header {
			t.Errorf("required field %s reads %q, want header %q", id, required[id], header)
		}
	}
	if resp := call(`{"method":"login.cancel","params":{"login_id":"`+start.LoginID+`"}}`, nil); !resp.OK {
		t.Fatalf("login.cancel: %s", resp.Error)
	}
}
