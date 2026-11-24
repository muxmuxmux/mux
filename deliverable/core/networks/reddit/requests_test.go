package reddit

import (
	"encoding/json"
	"testing"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/id"
)

// TestChatRequestsFromSync checks requests.md: an invite in the chat sync is kept as a pending chat
// request with its inviter and room name, until the room is joined or left on Reddit. Nothing is
// accepted.
func TestChatRequestsFromSync(t *testing.T) {
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{Metadata: &UserLoginMetadata{UserID: me}}}
	c := &RedditClient{login: login}
	var resp mautrix.RespSync
	raw := `{"rooms":{"invite":{"!req:reddit.com":{"invite_state":{"events":[
		{"type":"m.room.member","state_key":"` + me + `","sender":"` + alice + `","origin_server_ts":1700000000000,"content":{"membership":"invite"}},
		{"type":"m.room.member","state_key":"` + alice + `","sender":"` + alice + `","content":{"membership":"join","displayname":"alice_r"}},
		{"type":"m.room.name","state_key":"","sender":"` + alice + `","content":{"name":"Plants"}}
	]}}}}}`
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	c.noteInvites(&resp)
	got := c.ChatRequests()
	r, ok := got["!req:reddit.com"]
	if !ok || len(got) != 1 {
		t.Fatalf("chat requests = %+v", got)
	}
	if r.Inviter != id.UserID(alice) || r.InviterName != "alice_r" || r.RoomName != "Plants" || r.TS != 1700000000000 {
		t.Fatalf("chat request = %+v", r)
	}
	// Declined on Reddit: the room comes back under leave and the request goes.
	var left mautrix.RespSync
	if err := json.Unmarshal([]byte(`{"rooms":{"leave":{"!req:reddit.com":{}}}}`), &left); err != nil {
		t.Fatal(err)
	}
	c.noteInvites(&left)
	if got = c.ChatRequests(); len(got) != 0 {
		t.Fatalf("after leaving = %+v", got)
	}
}
