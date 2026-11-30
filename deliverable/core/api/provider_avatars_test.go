package api

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
)

func TestLinkedInAvatarOfferStaysScopedAndUnfetchedUntilChosen(t *testing.T) {
	now := time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)
	c := &Core{cfg: Config{Now: func() time.Time { return now }}}
	work := &bridgeTarget{network: "linkedin", accountID: "linkedin:work", login: &bridgev2.UserLogin{}}
	personal := &bridgeTarget{network: "linkedin", accountID: "linkedin:personal", login: &bridgev2.UserLogin{}}
	reconnected := &bridgeTarget{network: "linkedin", accountID: work.accountID, login: &bridgev2.UserLogin{}}
	photo := &bridgev2.Avatar{ID: "fixture", Get: func(context.Context) ([]byte, error) {
		t.Fatal("keeping or choosing a descriptor made an unbudgeted request")
		return nil, nil
	}}
	c.rememberLinkedInAvatar(work, "alice", photo)
	if c.takeLinkedInAvatar(personal, "alice") != nil || c.takeLinkedInAvatar(work, "bob") != nil {
		t.Fatal("a descriptor crossed its account or identity")
	}
	if got := c.takeLinkedInAvatar(work, "alice"); got == nil || got.ID != photo.ID || c.takeLinkedInAvatar(work, "alice") != nil {
		t.Fatal("a chosen descriptor was missing or reusable")
	}
	c.rememberLinkedInAvatar(work, "alice", photo)
	if c.takeLinkedInAvatar(reconnected, "alice") != nil {
		t.Fatal("a descriptor from another login instance survived reconnect")
	}
	c.rememberLinkedInAvatar(work, "alice", photo)
	now = now.Add(linkedinAvatarLifetime)
	if c.takeLinkedInAvatar(work, "alice") != nil {
		t.Fatal("an expired search descriptor was accepted")
	}
}
