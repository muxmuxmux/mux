//go:build goolm

package matrix

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
)

// TestWakeEndsTheRetryWait fails a sync, so the client waits 2 seconds before its retry, then
// brings the homeserver back: the wake check must start the next sync at once and see it answered
// (matrix.md "Sync and battery"), not report an unanswered check while the client still waits.
func TestWakeEndsTheRetryWait(t *testing.T) {
	e := startEnv(t)
	f := e.fake
	f.addRoom(dmRoom, []string{me, alice})
	f.addToken(me, "OTHER", password)
	if done, err := passwordLogin(t, e, "me", password); err != nil || done.Type != bridgev2.LoginStepTypeComplete {
		t.Fatalf("login: %+v %v", done, err)
	}
	e.conversation(t, dmRoom, "alice")
	c := e.br.GetCachedUserLoginByID(LoginID(me)).Client.(*MatrixClient)

	errs := c.syncErrs.Load()
	f.locked(func() { f.syncDown = true })
	waitFor(t, "a failed sync", func() bool { return c.syncErrs.Load() > errs })
	f.locked(func() { f.syncDown = false })

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if checked, unanswered := c.Wake(ctx); !checked || unanswered {
		t.Fatalf("wake during the retry wait = %v, %v, want an answered check", checked, unanswered)
	}
}

// TestKickReachesThisPollOrTheNext races kicks with the start of a long-poll: each one either
// interrupts that poll or keeps the next one from waiting, and never gets lost between the two.
func TestKickReachesThisPollOrTheNext(t *testing.T) {
	c := &MatrixClient{woken: make(chan struct{}, 1)}
	c.kick()
	poll, kicked, done := c.startPoll(context.Background())
	if !kicked || poll.Err() != nil {
		t.Fatalf("poll after a kick: kicked=%v, %v", kicked, poll.Err())
	}
	done()
	for i := range 2000 {
		_, _, done = c.startPoll(context.Background())
		done()
		kickedNow := make(chan struct{})
		go func() {
			c.kick()
			close(kickedNow)
		}()
		poll, kicked, done = c.startPoll(context.Background())
		<-kickedNow
		if !kicked && !errors.Is(context.Cause(poll), errKicked) {
			t.Fatalf("kick %d reached no poll", i)
		}
		done()
	}
}

// TestInterruptedPollIsNotAnAnsweredSync interrupts a long-poll no server answered: it ends as
// interrupted, so a failing account is not reported connected by it.
func TestInterruptedPollIsNotAnAnsweredSync(t *testing.T) {
	waiting, end := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		waiting <- struct{}{}
		<-end
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(end) })
	c := newClient(New("", nil), &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture", Metadata: &UserLoginMetadata{
		UserID: "@owner:example.test", AccessToken: "fixture", HomeserverURL: srv.URL, NextBatch: "fixture"}}})
	synced := make(chan error, 1)
	go func() { synced <- c.syncOnce(context.Background()) }()
	<-waiting
	c.kick()
	if err := <-synced; !errors.Is(err, errKicked) || c.syncs.Load() != 0 {
		t.Fatalf("interrupted sync = %v, %d answered", err, c.syncs.Load())
	}
}
