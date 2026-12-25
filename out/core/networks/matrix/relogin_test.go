//go:build goolm

package matrix

import (
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/id"
)

// TestSigningInAgainKeepsWhatSyncsTold signs in to the same account on the same device again. The
// sync goes on from its place, so what only earlier syncs told stays: the pending invitations and
// the rooms another client marked unread or muted.
func TestSigningInAgainKeepsWhatSyncsTold(t *testing.T) {
	e, s, _, _ := startExtras(t)
	s.sync(map[string]any{"rooms": map[string]any{"invite": map[string]any{inviteRoom: map[string]any{"invite_state": map[string]any{"events": []any{
		map[string]any{"type": "m.room.name", "state_key": "", "sender": alice, "content": map[string]any{"name": "Book club"}},
		map[string]any{"type": "m.room.member", "state_key": me, "sender": alice, "content": map[string]any{"membership": "invite"}},
	}}}}}})
	s.c.mu.Lock()
	s.c.meta().MarkedUnread, s.c.meta().PushMuted, s.c.meta().PushRulesSeen = map[id.RoomID]bool{dmRoom: true}, map[id.RoomID]bool{teamRoom: true}, true
	s.c.mu.Unlock()

	// The full Matrix ID names the account before the sign-in, so its device is asked for again.
	if done, err := passwordLogin(t, e, me, password); err != nil || done.Type != bridgev2.LoginStepTypeComplete {
		t.Fatalf("signing in again: %+v %v", done, err)
	}
	c := e.br.GetCachedUserLoginByID(LoginID(me)).Client.(*MatrixClient)
	if c == s.c {
		t.Fatal("signing in again kept the old client")
	}
	if inv := c.Invites()[inviteRoom]; inv.Inviter != alice || inv.RoomName != "Book club" {
		t.Fatalf("invitations after signing in again = %+v", c.Invites())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.meta(); !m.MarkedUnread[dmRoom] || !m.PushMuted[teamRoom] || !m.PushRulesSeen {
		t.Fatalf("room state after signing in again = %v, %v, %v", m.MarkedUnread, m.PushMuted, m.PushRulesSeen)
	}
}
