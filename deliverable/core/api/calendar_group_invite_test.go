package api

import (
	"encoding/json"
	"testing"

	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/store"
)

func TestCalendarGroupInviteCandidatesKeepsExactSeatsAndScopesRoutes(t *testing.T) {
	c, _ := newBareCore(t)
	room := func(native string) string {
		return localmx.RoomIDFor("whatsapp", networkid.PortalKey{ID: networkid.PortalID(native), Receiver: "1"}).String()
	}
	groupRoom := room("readers@g.us")
	group := groupConversation(t, c, groupRoom, "Readers")
	person := broadcastPerson(t, c, "Alice Example", "fixture-person", true)
	convs, _, err := c.Store.PersonConversations(c.ctx, person)
	if err != nil || len(convs) != 1 {
		t.Fatalf("person chats: %v, %v", convs, err)
	}
	dm := convs[0].ID
	dmRoom := room("16135550101@s.whatsapp.net")
	if _, err := c.Store.DB.ExecContext(c.ctx, `UPDATE most_conversation SET native_id = ? WHERE id = ?`, dmRoom, dm); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(c.ctx, `CREATE TABLE whatsmeow_lid_map (lid TEXT PRIMARY KEY, pn TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(c.ctx, `INSERT INTO whatsmeow_lid_map VALUES ('9001', '16135550101')`); err != nil {
		t.Fatal(err)
	}
	join := func(roomID, native, name string, membership event.Membership, link bool) {
		t.Helper()
		mxid := localmx.GhostMXID("whatsapp", networkid.UserID(native)).String()
		identity, _, err := c.Store.EnsureIdentity(c.ctx, "whatsapp", native, mxid)
		if err != nil {
			t.Fatal(err)
		}
		if link {
			if _, err := c.Store.DB.ExecContext(c.ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, person, identity); err != nil {
				t.Fatal(err)
			}
		}
		body, err := json.Marshal(event.MemberEventContent{Membership: membership, Displayname: name})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.PutState(c.ctx, &store.StateEvent{RoomID: roomID, Type: event.StateMember.Type, StateKey: mxid, Content: body}); err != nil {
			t.Fatal(err)
		}
	}
	join(groupRoom, "lid-9001", "Alice", event.MembershipJoin, true)
	join(groupRoom, "16135550101", "Alice alias", event.MembershipJoin, true)
	join(groupRoom, "16135550102", "Bob", event.MembershipJoin, true)
	join(groupRoom, "16135550103", "Drew", event.MembershipLeave, false)
	join(groupRoom, "1", "Organizer", event.MembershipJoin, false)
	join(dmRoom, "16135550101", "Alice alias", event.MembershipJoin, false)

	lookup := func(profile string) calendarGroupInviteCandidates {
		t.Helper()
		var got calendarGroupInviteCandidates
		if err := json.Unmarshal(call(t, c, "calendar.group_invite_candidates", calendarGroupInviteParams{GroupID: group, ProfileID: profile}), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := lookup(store.EverythingProfile)
	if got.Incomplete || got.UnresolvedCount != 1 || len(got.Members) != 2 {
		t.Fatalf("unexpected roster: %+v", got)
	}
	alice, bob := got.Members[0], got.Members[1]
	if alice.Name != "Alice" || bob.Name != "Bob" || alice.PersonID != bob.PersonID || alice.Key == bob.Key ||
		len(alice.Routes) != 1 || alice.Routes[0].ConversationID != dm || len(bob.Routes) != 0 {
		t.Fatalf("routes were not bound to exact seats: %+v", got.Members)
	}

	var work store.Profile
	if err := json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &work); err != nil {
		t.Fatal(err)
	}
	call(t, c, "profiles.assign", map[string]any{"conversation_id": group, "profile_id": work.ID})
	if err := callErr(c, "calendar.group_invite_candidates", calendarGroupInviteParams{GroupID: group, ProfileID: work.ID}); err == "" {
		t.Fatal("explicit group assignment exposed a group on an out-of-scope account")
	}
	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": "whatsapp:1", "member": true})
	call(t, c, "profiles.assign", map[string]any{"thread_id": store.PersonThreadID(person), "profile_id": store.GlobalProfile})
	got = lookup(work.ID)
	if len(got.Members) != 2 || got.Members[0].Key != alice.Key || len(got.Members[0].Routes) != 0 || got.UnresolvedCount != 2 {
		t.Fatalf("out-of-scope DM was offered: %+v", got)
	}

	second := groupConversation(t, c, room("other@g.us"), "Other readers")
	if _, err := c.Store.DB.ExecContext(c.ctx, `UPDATE most_conversation SET thread_group_id = ? WHERE id IN (?, ?)`, group, group, second); err != nil {
		t.Fatal(err)
	}
	got = lookup(store.EverythingProfile)
	if !got.NeedsRoomSelection || got.ConversationID != 0 || len(got.Rooms) != 2 || len(got.Members) != 0 {
		t.Fatalf("merged roster was exposed without an explicit room: %+v", got)
	}
	var selected calendarGroupInviteCandidates
	if err := json.Unmarshal(call(t, c, "calendar.group_invite_candidates", calendarGroupInviteParams{
		GroupID: group, ProfileID: store.EverythingProfile, ConversationID: second,
	}), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.NeedsRoomSelection || selected.ConversationID != second || !selected.Incomplete || len(selected.Members) != 0 {
		t.Fatalf("selected unavailable roster leaked members from a sibling room: %+v", selected)
	}
	if err := callErr(c, "calendar.group_invite_candidates", calendarGroupInviteParams{
		GroupID: group, ProfileID: store.EverythingProfile, ConversationID: dm,
	}); err == "" {
		t.Fatal("accepted a room outside the canonical group")
	}

}
