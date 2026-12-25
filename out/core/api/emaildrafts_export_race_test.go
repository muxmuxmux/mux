package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"most/core/sources/gmail/gmailtest"
)

// draftHoldProxy forwards IMAP connections to a fake server and can hold one draft save on its
// way there, so a test can change the draft while the save is in flight.
type draftHoldProxy struct {
	ln       net.Listener
	upstream string
	mu       sync.Mutex
	hold     string // the command the next hold is for; "" for none
	held     chan struct{}
	release  chan struct{}
	conns    []net.Conn
}

func newDraftHoldProxy(t *testing.T, upstream string) *draftHoldProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &draftHoldProxy{ln: ln, upstream: upstream, held: make(chan struct{}, 1), release: make(chan struct{}, 1)}
	go p.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, conn := range p.conns {
			_ = conn.Close()
		}
	})
	return p
}

func (p *draftHoldProxy) serve() {
	for {
		client, err := p.ln.Accept()
		if err != nil {
			return
		}
		server, err := net.Dial("tcp", p.upstream)
		if err != nil {
			_ = client.Close()
			continue
		}
		p.mu.Lock()
		p.conns = append(p.conns, client, server)
		p.mu.Unlock()
		go func() {
			_, _ = io.Copy(client, server)
			_ = client.Close()
		}()
		go func() {
			defer server.Close()
			buf := make([]byte, 32<<10)
			for {
				n, err := client.Read(buf)
				if n > 0 {
					if p.takeHold(buf[:n]) {
						p.held <- struct{}{}
						<-p.release
					}
					if _, werr := server.Write(buf[:n]); werr != nil {
						return
					}
				}
				if err != nil {
					return
				}
			}
		}()
	}
}

func (p *draftHoldProxy) takeHold(sent []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hold == "" || !bytes.Contains(sent, []byte(" "+p.hold)) {
		return false
	}
	p.hold = ""
	return true
}

// holdNextSave makes the next draft save wait at the server's door until resume.
func (p *draftHoldProxy) holdNextSave() { p.holdNext("APPEND ") }

// holdNext makes the next command of a kind wait at the server's door until resume.
func (p *draftHoldProxy) holdNext(command string) {
	p.mu.Lock()
	p.hold = command
	p.mu.Unlock()
}

func (p *draftHoldProxy) waitHeld(t *testing.T) {
	t.Helper()
	select {
	case <-p.held:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out: the held command was never sent")
	}
}

func (p *draftHoldProxy) resume() { p.release <- struct{}{} }

// A new-email draft that changes while its save to Gmail is in flight keeps the change: text typed
// meanwhile is not replaced by the saved version, and a draft deleted meanwhile (as sending does)
// does not come back (email.md, Drafts).
func TestStandaloneDraftChangedDuringExport(t *testing.T) {
	const addr, pass = "alice.test@gmail.com", "abcdefghijklmnop"
	// New points the process at the core's own directories; restore them for later tests.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	f := gmailtest.New(t, addr, pass)
	proxy := newDraftHoldProxy(t, f.Addr())
	testGmailServers = gmailServers{imap: proxy.ln.Addr().String(), smtp: "127.0.0.1:1", plain: true}
	draftTestDelay = 100 * time.Millisecond
	t.Cleanup(func() { testGmailServers = gmailServers{}; draftTestDelay = 0 })
	core, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	call := func(req string) Response {
		t.Helper()
		var resp Response
		if err := json.Unmarshal(core.Call([]byte(req)), &resp); err != nil {
			t.Fatal(err)
		}
		if !resp.OK {
			t.Fatalf("%s: %s", req, resp.Error)
		}
		return resp
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", what)
	}
	var login LoginStepResponse
	raw, _ := json.Marshal(call(`{"method":"login.start","params":{"network":"gmail","flow_id":"app_password"}}`).Result)
	_ = json.Unmarshal(raw, &login)
	call(`{"method":"login.submit","params":{"login_id":"` + login.LoginID + `","input":{"email":"` + addr + `","app_password":"` + pass + `"}}}`)
	accountID := "gmail:" + addr
	waitFor("the account to run", func() bool { return core.draftAccount(accountID) != nil })

	setDraft := func(id, subject, body string) StandaloneDraft {
		t.Helper()
		params, _ := json.Marshal(map[string]any{"id": id, "to": []string{"bob@example.com"}, "subject": subject, "body": body})
		raw, _ := json.Marshal(call(`{"method":"email.draft.set","params":` + string(params) + `}`).Result)
		var d StandaloneDraft
		if err := json.Unmarshal(raw, &d); err != nil || d.ID == "" {
			t.Fatalf("draft not saved: %s", raw)
		}
		return d
	}
	stored := func(subject string) *StandaloneDraft {
		list, err := core.standaloneDrafts(accountID)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range list {
			if d.Subject == subject {
				return d
			}
		}
		return nil
	}
	gmailDraftsWith := func(text string) int {
		n := 0
		for _, d := range f.Drafts() {
			if strings.Contains(string(d.Raw), text) {
				n++
			}
		}
		return n
	}

	// Edited during the save: the newer text stays and reaches Gmail by its own export.
	proxy.holdNextSave()
	plan := setDraft("", "Plan", "first version")
	proxy.waitHeld(t)
	setDraft(plan.ID, "Plan", "second version")
	proxy.resume()
	waitFor("the held save to be recorded", func() bool { d := stored("Plan"); return d != nil && d.inGmail() })
	if d := stored("Plan"); d.Body != "second version" {
		t.Fatalf("text typed during the save was replaced by %q", d.Body)
	}
	waitFor("the newer text in Gmail", func() bool {
		d := stored("Plan")
		return gmailDraftsWith("second version") == 1 && gmailDraftsWith("first version") == 0 &&
			d != nil && d.Body == "second version" && d.Hash == textHash(standaloneBody(d))
	})

	// Deleted during the save: the draft stays deleted here and its saved copy leaves Gmail.
	moved := len(f.Moved())
	proxy.holdNextSave()
	dinner := setDraft("", "Dinner", "gone soon")
	proxy.waitHeld(t)
	call(`{"method":"email.draft.delete","params":{"id":"` + dinner.ID + `"}}`)
	proxy.resume()
	waitFor("the held save to settle", func() bool { return stored("Dinner") != nil || len(f.Moved()) > moved })
	if stored("Dinner") != nil {
		t.Fatal("a draft deleted during its save came back")
	}
	if gmailDraftsWith("Subject: Dinner") != 0 {
		t.Fatal("the saved copy of a deleted draft stayed in Gmail")
	}
}
