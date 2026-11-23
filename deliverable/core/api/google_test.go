package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"most/core/sources/gmail/gmailtest"
	"most/core/sources/google"
)

// fakeGoogle is a local token endpoint and People API.
type fakeGoogle struct {
	mu        sync.Mutex
	address   string
	verifiers []string
	scopes    string
}

func (g *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch r.URL.Path {
	case "/token":
		_ = r.ParseForm()
		if r.Form.Get("client_secret") != "shh" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		resp := map[string]any{"access_token": "at1", "expires_in": 3600}
		if r.Form.Get("grant_type") == "authorization_code" {
			if r.Form.Get("code") != "the-code" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			g.verifiers = append(g.verifiers, r.Form.Get("code_verifier"))
			claims, _ := json.Marshal(map[string]any{"email": g.address, "email_verified": true})
			resp["refresh_token"] = "1//refresh-secret-xyz"
			resp["scope"] = g.scopes
			resp["id_token"] = "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
		}
		_ = json.NewEncoder(w).Encode(resp)
	case "/v1/people/me/connections":
		if r.Header.Get("Authorization") != "Bearer at1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"connections":[{"resourceName":"people/c1","names":[{"displayName":"Nadja B"}],"emailAddresses":[{"value":"nadja@example.com"}]}],"nextSyncToken":"s1"}`))
	default:
		http.NotFound(w, r)
	}
}

func TestGoogleSignInForGmailAndContacts(t *testing.T) {
	const addr = "me.test@gmail.com"
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	g := &fakeGoogle{address: addr}
	srv := httptest.NewServer(g)
	defer srv.Close()
	imap := gmailtest.New(t, addr, "unused-app-pass!")
	imap.AcceptToken("at1")
	imap.Add(&gmailtest.Msg{ThrID: 7, Labels: []string{`\Inbox`}, Raw: []byte("From: nadja@example.com\r\nTo: " + addr +
		"\r\nSubject: Hi\r\nMessage-ID: <h1@example.com>\r\n\r\nHello\r\n")})
	testGmailServers = gmailServers{imap: imap.Addr(), smtp: "127.0.0.1:1", plain: true}
	testGoogle.endpoints = google.Endpoints{Auth: srv.URL + "/auth", Token: srv.URL + "/token"}
	testGoogle.peopleURL = srv.URL
	t.Cleanup(func() {
		testGmailServers = gmailServers{}
		testGoogle.endpoints, testGoogle.peopleURL = google.Endpoints{}, ""
	})
	dir := t.TempDir()
	core, err := New(Config{DataDir: dir, LogLevel: "debug", Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			core.Shutdown()
		}
	})
	call := func(req string) map[string]any {
		t.Helper()
		var resp struct {
			OK     bool           `json:"ok"`
			Error  string         `json:"error"`
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal(core.Call([]byte(req)), &resp); err != nil {
			t.Fatal(err)
		}
		if !resp.OK {
			t.Fatalf("%s: %s", req, resp.Error)
		}
		return resp.Result
	}
	signIn := func(network, scopes, secret string) {
		t.Helper()
		g.mu.Lock()
		g.scopes = scopes
		g.mu.Unlock()
		r := call(`{"method":"login.start","params":{"network":"` + network + `","flow_id":"oauth"}}`)
		loginID := r["login_id"].(string)
		step := r["step"].(map[string]any)
		if !strings.Contains(step["instructions"].(string), "Desktop app") {
			t.Fatal("the client step lacks the setup instructions")
		}
		r = call(`{"method":"login.submit","params":{"login_id":"` + loginID + `","input":{"client_id":"123-abc.apps.googleusercontent.com","client_secret":"` + secret + `"}}}`)
		step = r["step"].(map[string]any)
		wait := step["display_and_wait"].(map[string]any)
		authURL, err := url.Parse(wait["data"].(string))
		if err != nil || !strings.HasPrefix(authURL.String(), srv.URL+"/auth?") {
			t.Fatalf("consent URL %v", wait["data"])
		}
		q := authURL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("access_type") != "offline" || q.Get("include_granted_scopes") != "true" {
			t.Fatalf("consent URL lacks PKCE or offline access: %s", authURL)
		}
		// The browser follows Google's redirect to the loopback listener.
		go func() {
			time.Sleep(50 * time.Millisecond)
			resp, err := http.Get(q.Get("redirect_uri") + "?state=" + url.QueryEscape(q.Get("state")) + "&code=the-code")
			if err == nil {
				resp.Body.Close()
			}
		}()
		if r = call(`{"method":"login.wait","params":{"login_id":"` + loginID + `"}}`); r["done"] != true {
			t.Fatalf("sign-in not done: %v", r)
		}
	}

	signIn("gmail", google.ScopeMail+" openid email", "shh")
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", what)
	}
	waitFor("the OAuth Gmail thread in the hub", func() bool {
		raw := core.Call([]byte(`{"method":"hub.list","params":{"limit":10}}`))
		return strings.Contains(string(raw), `"title":"Hi"`)
	})

	// Contacts reuse the saved client (empty secret) and the account's grant.
	signIn("gcontacts", google.ScopeContacts+" openid email", "")
	waitFor("the contact card", func() bool {
		var n int
		_ = core.Store.DB.QueryRow(`SELECT COUNT(*) FROM most_identity WHERE network = 'gcontacts' AND native_id = 'gcontacts:` + addr + `/people/c1' AND display_name = 'Nadja B'`).Scan(&n)
		return n == 1
	})
	g.mu.Lock()
	if len(g.verifiers) != 2 || g.verifiers[0] == "" || g.verifiers[0] == g.verifiers[1] {
		t.Fatalf("PKCE verifiers %v", g.verifiers)
	}
	g.mu.Unlock()
	core.Shutdown()
	stopped = true
	for _, name := range []string{"most.db", "most.db-wal", "settings.json", filepath.Join("logs", "most.log")} {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		for _, secret := range []string{"refresh-secret-xyz", "shh\"", "Bearer at1"} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("%q leaked into %s", secret, name)
			}
		}
	}
}
