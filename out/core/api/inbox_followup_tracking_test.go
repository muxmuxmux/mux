package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"most/core/followupsync"
	srctracking "most/core/sources/tracking"
	"most/core/store"
	trk "most/core/tracking"
)

func TestFollowupTrackingConnectionsAreScopedAndKeepTheirOriginal(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(method string, params map[string]any) any {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, method, params)
		check(err)
		return result
	}
	origin := func(account, native string) store.TrackingOrigin {
		t.Helper()
		check(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "native", Network: "gmail"}))
		conv, _, err := c.Store.EnsureConversation(ctx, "fixture-chat", account, "email_thread")
		check(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{ConversationID: conv, AccountID: account, Kind: "email",
			NativeID: native, TS: 120, Summary: "Fictional tracking notice"}, false)
		check(err)
		var id int64
		check(c.Store.DB.QueryRowContext(ctx, `SELECT id FROM most_item WHERE account_id=? AND native_id=?`, account, native).Scan(&id))
		return store.TrackingOrigin{Source: "email", ItemID: id, ConversationID: conv, NativeID: native}
	}
	const trackingAccount = "tracking:device"
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: trackingAccount, Kind: "native", Network: "tracking"}))
	type trackingFixture struct{ id, chat, witness int64 }
	tracked := func(kind, label string, source store.TrackingOrigin, auth bool) trackingFixture {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, "tracking/"+kind+"/"+label, trackingAccount, "thread")
		check(err)
		check(c.Store.SetConversationTitle(ctx, chat, label))
		res, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking(conversation_id,kind,created_ts,updated_ts) VALUES(?,?,1,1)`, chat, kind)
		check(err)
		id, err := res.LastInsertId()
		check(err)
		_, err = c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method) VALUES(?,?,120,?,'heuristic')`, id, source.NativeID, auth)
		check(err)
		payload, err := json.Marshal(source)
		check(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{ConversationID: chat, AccountID: trackingAccount, Kind: "tracking",
			NativeID: "trk/" + label, EventType: "most.tracking", TS: 120, Payload: payload}, false)
		check(err)
		witness, err := c.Store.ItemByNativeID(ctx, "trk/"+label)
		check(err)
		return trackingFixture{id, chat, witness.ID}
	}
	parcelOrigin := origin("fixture-global", "parcel-notice")
	parcel := tracked(trk.KindDelivery, "Example Parcel", parcelOrigin, true)
	flight := tracked(trk.KindFlight, "Example Flight", origin("fixture-global", "flight-notice"), true)
	privateOrigin := origin("fixture-work", "other-notice")
	other := tracked(trk.KindDelivery, "Hidden Parcel", privateOrigin, true)
	tracked(trk.KindDelivery, "Quoted unverified parcel", origin("fixture-global", "quoted-notice"), false)
	forgedOrigin := parcelOrigin
	forgedOrigin.ItemID = privateOrigin.ItemID
	forged := tracked(trk.KindDelivery, "Wrong account", forgedOrigin, true)
	engine := srctracking.New(srctracking.Options{Store: c.Store})
	items, handled, err := engine.Items(ctx, parcel.chat, 0, 10)
	check(err)
	if !handled || len(items) != 1 || items[0].AccountID != "fixture-global" || items[0].Via == nil {
		t.Fatal("the exact Tracking original was not displayed")
	}
	items, handled, err = engine.Items(ctx, forged.chat, 0, 10)
	check(err)
	if !handled || len(items) != 1 || items[0].AccountID != trackingAccount || items[0].Via != nil {
		t.Fatal("a stale item binding disclosed an original by native ID alone")
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	check(err)
	check(c.Store.SetAccountMember(ctx, profile.ID, "fixture-work", true))
	candidates := run("followups.tracking_candidates", nil).([]inboxFollowupLinkView)
	if len(candidates) != 2 {
		t.Fatalf("candidate scope admitted the wrong targets: %+v", candidates)
	}
	if got := run("followups.tracking_candidates", map[string]any{"query": "example flight"}).([]inboxFollowupLinkView); len(got) != 1 || got[0].ID != flight.witness {
		t.Fatalf("flight not found by its label: %+v", got)
	}
	f := run("followups.create", map[string]any{"title": "Collect fixture"}).(inboxFollowupView)
	attach := func(target trackingFixture, remove bool) (inboxFollowupView, error) {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, "followups.attach", map[string]any{
			"id": f.ID, "expected_revision": f.Revision, "remove": remove,
			"link": store.InboxFollowupLink{Kind: "tracking", ID: target.witness, ConversationID: target.chat},
		})
		if err != nil {
			return inboxFollowupView{}, err
		}
		return result.(inboxFollowupView), nil
	}
	if _, err := attach(other, false); !errors.Is(err, errInboxFollowupSource) {
		t.Fatalf("wrong account link: %v", err)
	}
	f, err = attach(parcel, false)
	check(err)
	if len(f.Links) != 1 || f.Links[0].ConversationID != parcel.chat || f.Links[0].Link == "" {
		t.Fatalf("missing signed Tracking link: %+v", f.Links)
	}
	first := f.Links[0].Link
	same, err := attach(parcel, false)
	check(err)
	if same.Revision != f.Revision || len(same.Links) != 1 {
		t.Fatal("duplicate tracking connection changed the Follow-up")
	}
	f = run("followups.update", map[string]any{"id": f.ID, "expected_revision": f.Revision, "status": "done"}).(inboxFollowupView)
	if len(f.Links) != 1 {
		t.Fatal("closing a Follow-up removed its Tracking connection")
	}
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	check(c.Store.SetFollowupSync(ctx, device, peer, device, true))
	page, err := c.Store.FollowupSyncExport(ctx, device, peer, followupsync.Request{Version: followupsync.Version, Coordinator: device})
	check(err)
	wire, err := page.Encode()
	check(err)
	if len(page.Changes) != 1 || !strings.Contains(string(wire), "Collect fixture") || strings.Contains(string(wire), "parcel-notice") || strings.Contains(string(wire), "links") {
		t.Fatal("Follow-up sync must carry shared fields only")
	}
	// Tracking consolidates the synthetic source item into the surviving chat without replacing its ID.
	survivor := tracked(trk.KindDelivery, "Merged Parcel", origin("fixture-global", "merged-notice"), true)
	_, err = c.Store.DB.ExecContext(ctx, `UPDATE most_tracking_source SET tracking_id=? WHERE tracking_id=?`, survivor.id, parcel.id)
	check(err)
	_, err = c.Store.DB.ExecContext(ctx, `UPDATE most_item SET conversation_id=? WHERE id=?`, survivor.chat, parcel.witness)
	check(err)
	_, err = c.Store.DB.ExecContext(ctx, `DELETE FROM most_conversation WHERE id=?`, parcel.chat)
	check(err)
	resolve := func(link string) (any, error) {
		raw, err := json.Marshal(map[string]any{"link": link, "profile_id": store.GlobalProfile})
		check(err)
		return c.resolveMuxAILink(ctx, raw)
	}
	dest, err := resolve(first)
	check(err)
	if resolved := dest.(muxAILinkDestination); resolved.ConversationID != survivor.chat || resolved.TrackingSourceID != parcel.witness {
		t.Fatal("connection did not follow the original source into the merged chat")
	}
	same, err = attach(survivor, false)
	check(err)
	if same.Revision != f.Revision || len(same.Links) != 1 {
		t.Fatal("a second witness for the same merged chat duplicated the connection")
	}
	check(c.Store.SetAccountMember(ctx, profile.ID, "fixture-global", true))
	if _, err := resolve(first); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("stale link exposed a newly out-of-scope source: %v", err)
	}
	f, err = attach(trackingFixture{witness: parcel.witness}, true)
	check(err)
	if len(f.Links) != 0 {
		t.Fatal("could not disconnect an unavailable Tracking link")
	}
}
