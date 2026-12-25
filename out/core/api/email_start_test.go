package api

import (
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"most/core/sources/gmail"
	"most/core/sources/gmail/gmailtest"
)

// emailStartGoroutines counts the goroutines startEmail started that still run: the connection of
// every account started and not stopped.
func emailStartGoroutines() int {
	buf := make([]byte, 1<<20)
	for {
		if n := runtime.Stack(buf, true); n < len(buf) {
			return strings.Count(string(buf[:n]), "created by most/core/api.(*Core).startEmail ")
		}
		buf = make([]byte, 2*len(buf))
	}
}

// Starts of one email account at the same moment leave one connection running: each stops the
// one before it (email.md, Login).
func TestEmailStartsAtOnceLeaveOneConnection(t *testing.T) {
	const addr, pass = "alice.test@gmail.com", "abcdefghijklmnop"
	f := gmailtest.New(t, addr, pass)
	testGmailServers = gmailServers{imap: f.Addr(), smtp: "127.0.0.1:1", plain: true}
	t.Cleanup(func() { testGmailServers = gmailServers{} })
	c, _ := newBareCore(t)
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", what)
	}
	var login LoginStepResponse
	if err := json.Unmarshal(call(t, c, "login.start", map[string]any{"network": "gmail", "flow_id": "app_password"}), &login); err != nil {
		t.Fatal(err)
	}
	call(t, c, "login.submit", map[string]any{"login_id": login.LoginID, "input": map[string]any{"email": addr, "app_password": pass}})
	accountID := gmail.AccountID(addr)
	waitFor("the account to run", func() bool { return c.gmailByID(accountID) != nil })
	one := emailStartGoroutines()
	if one == 0 {
		t.Fatal("the running account's goroutines were not found")
	}

	const starts = 16
	auth := gmail.AppPassword{Username: addr, Password: pass}
	release := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < starts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-release
			c.startGmail(accountID, addr, auth)
		}()
	}
	close(release)
	wg.Wait()
	// Every start but the last was stopped by the one after it; a connection no later start
	// stopped would run on.
	waitFor("one running connection", func() bool { return emailStartGoroutines() == one })
	time.Sleep(200 * time.Millisecond)
	if n := emailStartGoroutines(); n != one {
		t.Fatalf("%d goroutines of started accounts run, want %d", n, one)
	}
}

// A start asked for before its account was removed does not run the account again.
func TestRemovedEmailAccountIsNotStarted(t *testing.T) {
	f := newEmailDraftsFixture(t)
	c := f.core
	if err := c.removeAccount(f.accountID); err != nil {
		t.Fatal(err)
	}
	c.startEmail(c.gmailOptions(f.accountID, "alice.test@gmail.com", nil))
	if c.gmailByID(f.accountID) != nil {
		t.Fatal("a removed account runs again")
	}
}
