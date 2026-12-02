//go:build goolm

package matrix

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/store"
)

const (
	teamRoom   = "!team:" + fakeServer
	inviteRoom = "!invite:" + fakeServer
)

// syncer feeds synthetic /sync responses to a logged-in client, as the homeserver would send them.
type syncer struct {
	t *testing.T
	c *MatrixClient
	n int
}

func (s *syncer) id() string { s.n++; return "$x" + strconv.Itoa(s.n) }

// ev is a timeline or account data event; a state key makes it a state event.
func (s *syncer) ev(typ, sender string, content map[string]any, stateKey ...string) map[string]any {
	evt := map[string]any{"type": typ, "sender": sender, "content": content, "event_id": s.id(), "origin_server_ts": time.Now().UnixMilli()}
	if len(stateKey) > 0 {
		evt["state_key"] = stateKey[0]
	}
	return evt
}

func (s *syncer) sync(resp map[string]any) {
	s.t.Helper()
	var r mautrix.RespSync
	if err := json.Unmarshal(mustJSON(s.t, resp), &r); err != nil {
		s.t.Fatal(err)
	}
	s.c.handleSync(context.Background(), &r, "live")
}

func (s *syncer) timeline(room string, evts ...map[string]any) {
	s.sync(map[string]any{"rooms": map[string]any{"join": map[string]any{room: map[string]any{"timeline": map[string]any{"events": evts}}}}})
}

func (s *syncer) roomAccount(room string, evts ...map[string]any) {
	s.sync(map[string]any{"rooms": map[string]any{"join": map[string]any{room: map[string]any{"account_data": map[string]any{"events": evts}}}}})
}

func (s *syncer) pushRules(rules map[string]any) {
	s.sync(map[string]any{"account_data": map[string]any{"events": []any{map[string]any{"type": "m.push_rules", "content": map[string]any{"global": rules}}}}})
}

// startExtras logs in with a DM with Alice and a named group, with a poll and an unanswered call
// already in the DM's history.
func startExtras(t *testing.T) (*testEnv, *syncer, *store.Conversation, *store.Conversation) {
	t.Helper()
	e := startEnv(t)
	f := e.fake
	f.addRoom(dmRoom, []string{me, alice})
	f.addRoom(teamRoom, []string{me, alice},
		map[string]any{"type": "m.room.name", "state_key": "", "sender": alice, "content": map[string]any{"name": "Team"}})
	f.addToken(me, "OTHER", password)
	old := time.Now().Add(-time.Hour).UnixMilli()
	f.locked(func() {
		for i, evt := range []map[string]any{
			{"type": "org.matrix.msc3381.poll.start", "content": map[string]any{
				"org.matrix.msc3381.poll.start": map[string]any{"question": map[string]any{"org.matrix.msc1767.text": "Old poll?"},
					"answers": []any{map[string]any{"id": "y", "org.matrix.msc1767.text": "Yes"}}},
				"org.matrix.msc1767.text": "Old poll?"}},
			{"type": "m.call.invite", "content": map[string]any{"call_id": "old", "lifetime": 60000, "version": "1", "offer": map[string]any{"type": "offer", "sdp": "v=0\r\nm=audio 9\r\n"}}},
			{"type": "m.call.hangup", "content": map[string]any{"call_id": "old", "version": "1", "reason": "invite_timeout"}},
		} {
			evt["sender"], evt["event_id"], evt["origin_server_ts"], evt["room_id"] = alice, "$h"+strconv.Itoa(i), old+int64(i), dmRoom
			f.log = append(f.log, logEntry{dmRoom, evt})
		}
	})
	if done, err := passwordLogin(t, e, "me", password); err != nil || done.Type != bridgev2.LoginStepTypeComplete {
		t.Fatalf("login: %+v %v", done, err)
	}
	dm := e.conversation(t, dmRoom, "alice")
	team := e.conversation(t, teamRoom, "Team")
	e.item(t, dm.ID, "the history", func(it *store.Item) bool { return it.Kind == "call" })
	c := e.br.GetCachedUserLoginByID(LoginID(me)).Client.(*MatrixClient)
	return e, &syncer{t: t, c: c}, dm, team
}

func (e *testEnv) conv(t *testing.T, convID int64, what string, ok func(*store.Conversation) bool) {
	t.Helper()
	waitFor(t, what, func() bool {
		conv, _ := e.st.GetConversation(context.Background(), convID)
		return conv != nil && ok(conv)
	})
}

func (e *testEnv) noWritesSince(t *testing.T, from int) {
	t.Helper()
	var writes []string
	e.fake.locked(func() { writes = append(writes, e.fake.writes[from:]...) })
	for _, w := range writes {
		for _, bad := range []string{"/join", "/leave", "/invite", "/forget", "/receipt", "/typing", "/read_markers", "/account_data", "/pushrules", "/send/", "/state/", "/tags"} {
			if strings.Contains(w, bad) {
				t.Fatalf("sync answered the server: %s", w)
			}
		}
	}
}

func (e *testEnv) writes() int {
	n := 0
	e.fake.locked(func() { n = len(e.fake.writes) })
	return n
}

// TestRoomTagsUnreadMarksAndPushRuleMutes follows Element's favourites, unread marks and mutes,
// only on changes, so a choice made in mux is not fought.
func TestRoomTagsUnreadMarksAndPushRuleMutes(t *testing.T) {
	ctx := context.Background()
	e, s, dm, team := startExtras(t)
	from := e.writes()

	s.roomAccount(teamRoom, s.ev("m.tag", "", map[string]any{"tags": map[string]any{"m.favourite": map[string]any{"order": 0.5}}}))
	e.conv(t, team.ID, "favourite pins", func(c *store.Conversation) bool { return c.Pinned })
	s.roomAccount(teamRoom, s.ev("m.tag", "", map[string]any{"tags": map[string]any{"m.lowpriority": map[string]any{}}}))
	e.conv(t, team.ID, "removing the favourite unpins", func(c *store.Conversation) bool { return !c.Pinned })

	if err := e.st.MarkConversationRead(ctx, dm.ID); err != nil {
		t.Fatal(err)
	}
	s.roomAccount(dmRoom, s.ev("com.famedly.marked_unread", "", map[string]any{"unread": true}))
	e.conv(t, dm.ID, "marked unread", func(c *store.Conversation) bool { return c.UnreadCount > 0 })
	s.roomAccount(dmRoom, s.ev("m.marked_unread", "", map[string]any{"unread": false}), s.ev("com.famedly.marked_unread", "", map[string]any{"unread": true}))
	e.conv(t, dm.ID, "the stable mark wins and clears it", func(c *store.Conversation) bool { return c.UnreadCount == 0 })

	// Element's mute: a room rule without notify; an override rule for the room's ID.
	roomRule := map[string]any{"rule_id": teamRoom, "enabled": true, "actions": []any{"dont_notify"}}
	s.pushRules(map[string]any{"room": []any{roomRule}, "override": []any{
		map[string]any{"rule_id": ".m.rule.master", "enabled": false, "actions": []any{}},
	}})
	e.conv(t, team.ID, "muted by a room rule", func(c *store.Conversation) bool { return c.Muted })

	// The user unmutes in mux; an unrelated push-rule change does not mute it again.
	if err := e.st.SetConversationMuted(ctx, team.ID, false); err != nil {
		t.Fatal(err)
	}
	override := map[string]any{"rule_id": dmRoom, "enabled": true, "actions": []any{},
		"conditions": []any{map[string]any{"kind": "event_match", "key": "room_id", "pattern": dmRoom}}}
	s.pushRules(map[string]any{"room": []any{roomRule}, "override": []any{override}})
	e.conv(t, dm.ID, "muted by an override rule", func(c *store.Conversation) bool { return c.Muted })
	time.Sleep(200 * time.Millisecond)
	if conv, _ := e.st.GetConversation(ctx, team.ID); conv.Muted {
		t.Fatal("an unchanged push rule muted a chat the user unmuted again")
	}

	// Turning the room rule into one that notifies, or removing a rule, unmutes.
	if err := e.st.SetConversationMuted(ctx, team.ID, true); err != nil {
		t.Fatal(err)
	}
	s.pushRules(map[string]any{"room": []any{map[string]any{"rule_id": teamRoom, "enabled": true, "actions": []any{"notify"}}}, "override": []any{override}})
	e.conv(t, team.ID, "a rule that notifies unmutes", func(c *store.Conversation) bool { return !c.Muted })
	s.pushRules(map[string]any{})
	e.conv(t, dm.ID, "removing the override rule unmutes", func(c *store.Conversation) bool { return !c.Muted })
	e.noWritesSince(t, from)
}

func TestPushRuleMutes(t *testing.T) {
	got := pushRuleMutes(mustJSON(t, map[string]any{"global": map[string]any{
		"room": []any{
			map[string]any{"rule_id": "!a:example.org", "enabled": true, "actions": []any{}},
			map[string]any{"rule_id": "!b:example.org", "enabled": false, "actions": []any{"dont_notify"}},
			map[string]any{"rule_id": "!c:example.org", "enabled": true, "actions": []any{"notify", map[string]any{"set_tweak": "sound", "value": "default"}}},
		},
		"override": []any{
			map[string]any{"rule_id": "!d:example.org", "enabled": true, "actions": []any{"dont_notify"},
				"conditions": []any{map[string]any{"kind": "event_match", "key": "room_id", "pattern": "!d:example.org"}}},
			map[string]any{"rule_id": "wild", "enabled": true, "actions": []any{},
				"conditions": []any{map[string]any{"kind": "event_match", "key": "room_id", "pattern": "!*"}}},
			map[string]any{"rule_id": "two", "enabled": true, "actions": []any{},
				"conditions": []any{map[string]any{"kind": "event_match", "key": "room_id", "pattern": "!e:example.org"},
					map[string]any{"kind": "event_match", "key": "sender", "pattern": "@alice:example.org"}}},
			map[string]any{"rule_id": ".m.rule.suppress_notices", "enabled": true, "actions": []any{"dont_notify"},
				"conditions": []any{map[string]any{"kind": "event_match", "key": "room_id", "pattern": "!f:example.org"}}},
		},
	}}))
	if len(got) != 2 || !got["!a:example.org"] || !got["!d:example.org"] {
		t.Fatalf("muted rooms = %v", got)
	}
	if !appliesChange(false, true, true) || appliesChange(true, false, true) || !appliesChange(true, false, false) || appliesChange(true, true, false) {
		t.Fatal("the first sync must only set, later syncs apply changes")
	}
}

// TestInvitesAreReadOnlyRequests keeps each invite with its inviter and room name until the room
// shows up joined or left elsewhere; mux joins and leaves nothing.
func TestInvitesAreReadOnlyRequests(t *testing.T) {
	ctx := context.Background()
	e, s, _, _ := startExtras(t)
	from := e.writes()
	s.sync(map[string]any{"rooms": map[string]any{"invite": map[string]any{inviteRoom: map[string]any{"invite_state": map[string]any{"events": []any{
		map[string]any{"type": "m.room.name", "state_key": "", "sender": alice, "content": map[string]any{"name": "Book club"}},
		map[string]any{"type": "m.room.member", "state_key": alice, "sender": alice, "content": map[string]any{"membership": "join", "displayname": "Alice"}},
		map[string]any{"type": "m.room.member", "state_key": me, "sender": alice, "content": map[string]any{"membership": "invite"}},
	}}}}}})
	inv, ok := s.c.Invites()[inviteRoom]
	if !ok || inv.Inviter != alice || inv.InviterName != "Alice" || inv.RoomName != "Book club" || inv.TS == 0 {
		t.Fatalf("invites = %+v", s.c.Invites())
	}
	if link := InviteLink(inviteRoom, alice); link != "https://matrix.to/#/!invite:fake.test?via=fake.test" {
		t.Fatalf("link = %q", link)
	}
	native := localmx.RoomIDFor("matrix", networkid.PortalKey{ID: inviteRoom, Receiver: LoginID(me)})
	if convID, _, _ := e.st.ConversationIDByNativeID(ctx, string(native)); convID != 0 {
		t.Fatal("an invite became a chat")
	}
	// Accepted in Element: the room arrives joined.
	s.sync(map[string]any{"rooms": map[string]any{"join": map[string]any{inviteRoom: map[string]any{}}}})
	if len(s.c.Invites()) != 0 {
		t.Fatalf("an accepted invite is still pending: %+v", s.c.Invites())
	}
	// Declined in Element: the room arrives left.
	s.sync(map[string]any{"rooms": map[string]any{"invite": map[string]any{"!other:" + fakeServer: map[string]any{"invite_state": map[string]any{"events": []any{
		map[string]any{"type": "m.room.member", "state_key": me, "sender": alice, "content": map[string]any{"membership": "invite", "is_direct": true}},
	}}}}}})
	if inv := s.c.Invites()["!other:"+fakeServer]; !inv.Direct || inv.InviterName != "" {
		t.Fatalf("direct invite = %+v", inv)
	}
	s.sync(map[string]any{"rooms": map[string]any{"leave": map[string]any{"!other:" + fakeServer: map[string]any{}}}})
	if len(s.c.Invites()) != 0 {
		t.Fatalf("a declined invite is still pending: %+v", s.c.Invites())
	}
	e.noWritesSince(t, from)
}

func callItems(t *testing.T, e *testEnv, convID int64) map[string]*localmx.CallInfo {
	items, _ := e.st.ListItems(context.Background(), convID, 0, 100)
	out := map[string]*localmx.CallInfo{}
	for _, it := range items {
		if it.Kind == "call" {
			out[it.Summary] = localmx.CallInfoOf(it.EventType, it.Payload)
		}
	}
	return out
}

func waitCall(t *testing.T, e *testEnv, convID int64, summary, state string) {
	t.Helper()
	waitFor(t, summary, func() bool {
		info := callItems(t, e, convID)[summary]
		return info != nil && info.State == state
	})
}

// TestCallsBecomeCallItems maps 1:1 VoIP and MatrixRTC signalling to call items, ringing only
// while live, and never answers.
func TestCallsBecomeCallItems(t *testing.T) {
	e, s, dm, team := startExtras(t)
	from := e.writes()
	// The unanswered call in the history is one missed item, without ringing.
	waitCall(t, e, dm.ID, "Missed voice call", "missed")
	if _, rang := callItems(t, e, dm.ID)["Incoming voice call"]; rang {
		t.Fatal("a call in the history rang")
	}

	offer := func(callID, media string) map[string]any {
		return map[string]any{"call_id": callID, "lifetime": 60000, "version": "1", "offer": map[string]any{"type": "offer", "sdp": "v=0\r\nm=" + media + " 9\r\n"}}
	}
	s.timeline(dmRoom, s.ev("m.call.invite", alice, offer("c1", "audio")))
	waitCall(t, e, dm.ID, "Incoming voice call", "ringing")
	s.timeline(dmRoom, s.ev("m.call.invite", alice, offer("c2", "video")),
		s.ev("m.call.answer", me, map[string]any{"call_id": "c2", "version": "1"}),
		s.ev("m.call.hangup", alice, map[string]any{"call_id": "c2", "version": "1"}),
		s.ev("m.call.hangup", me, map[string]any{"call_id": "c2", "version": "1"}))
	waitCall(t, e, dm.ID, "Video call ended", "ended")
	s.timeline(dmRoom, s.ev("m.call.reject", me, map[string]any{"call_id": "c1", "version": "1"}))
	waitCall(t, e, dm.ID, "Declined voice call", "rejected")

	// A stale invite does not ring.
	stale := s.ev("m.call.invite", alice, offer("c3", "audio"))
	stale["origin_server_ts"] = time.Now().Add(-5 * time.Minute).UnixMilli()
	s.timeline(dmRoom, stale)

	// Element Call in the group: Alice joins and rings, then leaves without the user joining.
	member := func(sender, device string, on bool) map[string]any {
		content := map[string]any{}
		if on {
			content = map[string]any{"application": "m.call", "call_id": "", "scope": "m.room", "device_id": device, "focus_active": map[string]any{"type": "livekit"}}
		}
		return s.ev("org.matrix.msc3401.call.member", sender, content, "_"+sender+"_"+device)
	}
	s.timeline(teamRoom, member(alice, "ADEV", true),
		s.ev("m.rtc.notification", alice, map[string]any{"notification_type": "ring", "sender_ts": time.Now().UnixMilli(), "lifetime": 30000}),
		s.ev("m.call.notify", alice, map[string]any{"application": "m.call", "notify_type": "ring", "call_id": ""}))
	waitCall(t, e, team.ID, "Incoming video call", "ringing")
	s.timeline(teamRoom, member(alice, "ADEV", false))
	waitCall(t, e, team.ID, "Missed video call", "missed")
	// A call the user's own account joined ends without being missed.
	s.timeline(teamRoom, member(alice, "ADEV", true), s.ev("m.call.notify", alice, map[string]any{"notify_type": "notify"}), member(me, "OTHER", true))
	s.timeline(teamRoom, member(alice, "ADEV", false), member(me, "OTHER", false))
	waitCall(t, e, team.ID, "Video call ended", "ended")

	time.Sleep(200 * time.Millisecond)
	var rings int
	items, _ := e.st.ListItems(context.Background(), dm.ID, 0, 100)
	for _, it := range items {
		if it.Kind == "call" && it.Summary == "Incoming voice call" {
			rings++
		}
	}
	if rings != 1 {
		t.Fatalf("ringing items = %d", rings)
	}
	if items, _ := e.st.ListItems(context.Background(), team.ID, 0, 100); countSummary(items, "Incoming video call") != 1 {
		t.Fatal("both ring notifications of one group call rang")
	}
	e.noWritesSince(t, from)
}

func countSummary(items []*store.Item, summary string) int {
	n := 0
	for _, it := range items {
		if it.Summary == summary {
			n++
		}
	}
	return n
}

// TestPollsShowTheirQuestion stores poll starts, stable and unstable, live and from history, and
// routes responses and ends to the poll hook.
func TestPollsShowTheirQuestion(t *testing.T) {
	e, s, dm, _ := startExtras(t)
	var mu sync.Mutex
	var routed []string
	e.mc.OnPollRelation = func(_ *bridgev2.UserLogin, key networkid.PortalKey, evt *event.Event) {
		mu.Lock()
		defer mu.Unlock()
		routed = append(routed, string(key.ID)+" "+evt.Type.Type)
	}
	e.item(t, dm.ID, "the poll from history", func(it *store.Item) bool { return it.Summary == "Poll: Old poll?" })

	start := s.ev("m.poll.start", alice, map[string]any{
		"m.poll": map[string]any{"question": map[string]any{"m.text": []any{map[string]any{"mimetype": "text/html", "body": "<b>Lunch?</b>"}, map[string]any{"body": "Lunch?"}}},
			"kind": "m.disclosed", "max_selections": 1,
			"answers": []any{map[string]any{"m.id": "p", "m.text": []any{map[string]any{"body": "Pizza"}}}}},
		"m.text": []any{map[string]any{"body": "Lunch?\n1. Pizza"}},
	})
	s.timeline(dmRoom, start)
	it := e.item(t, dm.ID, "the live poll", func(it *store.Item) bool { return it.Summary == "Poll: Lunch?" })
	var payload struct {
		Poll struct {
			Answers []struct {
				ID   string `json:"id"`
				Text string `json:"org.matrix.msc1767.text"`
			} `json:"answers"`
		} `json:"org.matrix.msc3381.poll.start"`
		Stable json.RawMessage `json:"m.poll"`
	}
	if err := json.Unmarshal(it.Payload, &payload); err != nil || it.EventType != "m.poll.start" || len(payload.Stable) == 0 ||
		len(payload.Poll.Answers) != 1 || payload.Poll.Answers[0].ID != "p" || payload.Poll.Answers[0].Text != "Pizza" {
		t.Fatalf("poll item = %s %s", it.EventType, it.Payload)
	}
	ref := map[string]any{"rel_type": "m.reference", "event_id": start["event_id"]}
	s.timeline(dmRoom, s.ev("m.poll.response", alice, map[string]any{"m.relates_to": ref, "m.selections": []any{"p"}}),
		s.ev("org.matrix.msc3381.poll.end", alice, map[string]any{"m.relates_to": ref}))
	mu.Lock()
	got := strings.Join(routed, ",")
	mu.Unlock()
	if got != dmRoom+" m.poll.response,"+dmRoom+" org.matrix.msc3381.poll.end" {
		t.Fatalf("routed = %q", got)
	}
	if !isShown(&event.Event{Type: event.Type{Type: pollStartUnstable}}) || isShown(&event.Event{Type: event.Type{Type: pollResponse}}) {
		t.Fatal("isShown")
	}
}
