//go:build goolm

package matrix

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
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
