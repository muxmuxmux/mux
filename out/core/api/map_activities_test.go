package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"most/core/graph"
	"most/core/store"
	trk "most/core/tracking"
)

func TestMapTrackingActivitiesScopeHistoryAndSource(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return now }, time.UTC)
	ctx := c.ctx
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const home = "gmail:me@example.com"
	const other = "gmail:work@example.com"
	const tracking = "tracking:device"
	for _, a := range []store.Account{
		{ID: home, Kind: "email", Network: "gmail", RemoteName: "me@example.com"},
		{ID: other, Kind: "email", Network: "gmail", RemoteName: "work@example.com"},
		{ID: tracking, Kind: "native", Network: "tracking"},
	} {
		must(c.Store.UpsertAccount(ctx, &a))
	}
	work, err := c.Store.CreateProfile(ctx, "Fixture Work", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, work.ID, other, true))

	insert := func(label, account string, stamp time.Time, finding trk.Finding, auth bool) *store.Item {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, "email/"+label, account, "email_thread")
		must(err)
		original := &store.Item{AccountID: account, ConversationID: chat, NativeID: "fixture-email/" + label,
			Kind: "email", TS: stamp.UnixMilli(), Payload: json.RawMessage(`{"subject":"Fixture private content"}`)}
		_, err = c.Store.InsertItem(ctx, original, false)
		must(err)
		conv, _, err := c.Store.EnsureConversation(ctx, "tracking/"+label, tracking, "thread")
		must(err)
		start, end := trk.Window(&finding.Details)
		res, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking
			(conversation_id,kind,status,start_ts,end_ts,created_ts,updated_ts) VALUES(?,?,?,?,?,?,?)`,
			conv, finding.Kind, finding.Status, start, end, stamp.UnixMilli(), stamp.UnixMilli())
		must(err)
		id, err := res.LastInsertId()
		must(err)
		encoded, err := json.Marshal(finding)
		must(err)
		_, err = c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking_source
			(tracking_id,item_native_id,ts,authenticated,method,finding) VALUES(?,?,?,?,?,?)`,
			id, original.NativeID, original.TS, auth, finding.Method, string(encoded))
		must(err)
		origin, err := json.Marshal(store.TrackingOrigin{Source: "email", ItemID: original.ID, ConversationID: chat, NativeID: original.NativeID})
		must(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{AccountID: tracking, ConversationID: conv, Kind: "tracking",
			EventType: "most.tracking", NativeID: fmt.Sprintf("trk/%d/%s", id, original.NativeID), TS: original.TS, Payload: origin}, false)
		must(err)
		return original
	}
	place := func(lat, lon float64) trk.MapPlace {
		return trk.MapPlace{Point: &trk.MapCoordinate{Lat: lat, Lon: lon}}
	}
	future := now.Add(24 * time.Hour)
	recent := now.Add(-24 * time.Hour)
	old := now.Add(-14 * 24 * time.Hour)
	delivery := trk.Finding{Method: trk.MethodMarkup, Details: trk.Details{Kind: trk.KindDelivery, Status: trk.StageInTransit},
		Map: &trk.MapEvidence{Destination: place(45, -71), ActorEmail: "me@example.com"}}
	deliverySource := insert("delivery", home, now, delivery, true)
	flight := trk.Finding{Method: trk.MethodRules, Details: trk.Details{Kind: trk.KindFlight, Status: trk.FlightScheduled,
		From: trk.Place{Code: "YYZ"}, To: trk.Place{Code: "LHR"}, Depart: trk.Times{Local: "2026-12-21T12:00", TS: future.UnixMilli()}}}
	insert("flight", home, now, flight, true)
	insert("unverified", home, now, flight, false)
	flight.Status = trk.StatusCancelled
	insert("cancelled", home, now, flight, true)
	ride := trk.Finding{Method: trk.MethodMarkup, Details: trk.Details{Kind: trk.KindRide, Status: trk.StatusCompleted,
		Company: "Uber", Start: trk.Times{Local: "2026-12-19T12:00", TS: recent.UnixMilli()}},
		Map: &trk.MapEvidence{Origin: place(43, -79), Destination: place(44, -79), ActorEmail: "guest@example.com"}}
	insert("ride", home, recent, ride, true)
	ride.Start.Local, ride.Start.TS = "2026-12-06T12:00", old.UnixMilli()
	insert("old-ride", home, old, ride, true)
	stay := trk.Finding{Method: trk.MethodMarkup, Details: trk.Details{Kind: trk.KindLodging, Status: trk.StatusConfirmed,
		Start: trk.Times{Local: "2026-12-06", TS: old.UnixMilli()}},
		Map: &trk.MapEvidence{Stay: place(40, -74), ActorEmail: "me@example.com", Airbnb: true}}
	insert("old-stay", home, old, stay, true)
	stay.Start.Local, stay.Start.TS = "2026-12-21", future.UnixMilli()
	insert("work-stay", other, now, stay, true)

	page := func(query map[string]any) mapActivityPage {
		t.Helper()
		raw := call(t, c, "graph.map.activities", query)
		for _, secret := range []string{"@example.com", "Fixture private content", "fixture-email/"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("Map projection discloses a private evidence field: %s", raw)
			}
		}
		var page mapActivityPage
		must(json.Unmarshal(raw, &page))
		return page
	}
	global := page(nil)
	byKind := map[string]mapActivity{}
	for _, a := range global.Activities {
		byKind[a.Kind] = a
	}
	if len(global.Activities) != 3 || len(byKind[trk.KindFlight].Points) != 2 ||
		byKind[trk.KindFlight].Status != "upcoming" || len(byKind[trk.KindRide].Points) != 2 ||
		byKind[trk.KindRide].Status != "recent" || byKind[trk.KindRide].SourceLabel != "Uber receipt" ||
		len(byKind[trk.KindDelivery].Points) != 1 || byKind[trk.KindDelivery].Points[0].Role != "destination" {
		t.Fatalf("unexpected recent and upcoming projection: %+v", global)
	}
	if mine := page(map[string]any{"mine_only": true}); len(mine.Activities) != 1 || mine.Activities[0].Kind != trk.KindDelivery {
		t.Fatalf("Mine treated a forwarded or role-less confirmation as owned: %+v", mine)
	}
	if past := page(map[string]any{"period": "past"}); len(past.Activities) != 2 ||
		past.Activities[0].Title != "Airbnb stay" || past.Activities[0].Status != "past" ||
		past.Activities[1].Kind != trk.KindRide || past.Activities[1].Status != "past" {
		t.Fatalf("missing older retained stay or ride: %+v", past)
	}
	if scoped := page(map[string]any{"profile_id": work.ID}); len(scoped.Activities) != 1 || scoped.Activities[0].Title != "Airbnb stay" {
		t.Fatalf("work profile crossed a source boundary: %+v", scoped)
	}

	// Newer retained records lacking evidence may fill a page of candidates. They must
	// neither be projected nor hide the older records from a later page.
	for i := 0; i < 48; i++ {
		conv, _, err := c.Store.EnsureConversation(ctx, fmt.Sprintf("tracking/no-proof-%d", i), tracking, "thread")
		must(err)
		when := old.Add(time.Hour).UnixMilli()
		_, err = c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking
			(conversation_id,kind,status,start_ts,end_ts,created_ts,updated_ts) VALUES(?,?,?,?,?,?,?)`,
			conv, trk.KindRide, trk.StatusCompleted, when, when, when, when)
		must(err)
	}
	firstPast := page(map[string]any{"period": "past"})
	if len(firstPast.Activities) != 0 || firstPast.NextCursor == "" {
		t.Fatalf("unverified records prevented paging: %+v", firstPast)
	}
	if more := page(map[string]any{"period": "past", "cursor": firstPast.NextCursor}); len(more.Activities) != 2 || more.NextCursor != "" {
		t.Fatalf("a past page missed older activities: %+v", more)
	}

	id := byKind[trk.KindDelivery].ID
	var source *mapActivitySource
	must(json.Unmarshal(call(t, c, "graph.map.activity_source", map[string]any{"id": id}), &source))
	if source == nil || source.Source.ItemID != deliverySource.ID || source.Source.ConversationID != deliverySource.ConversationID {
		t.Fatalf("source did not match the original: %+v", source)
	}
	must(json.Unmarshal(call(t, c, "graph.map.activity_source", map[string]any{"id": id, "profile_id": work.ID}), &source))
	if source != nil {
		t.Fatalf("a different profile opened a private original: %+v", source)
	}
	_, err = c.Store.DB.ExecContext(ctx, "DELETE FROM most_item WHERE id=?", deliverySource.ID)
	must(err)
	must(json.Unmarshal(call(t, c, "graph.map.activity_source", map[string]any{"id": id}), &source))
	if source != nil {
		t.Fatalf("removed source remained navigable: %+v", source)
	}

	must(c.setIncognito(true))
	if scoped := page(nil); len(scoped.Activities) != 0 {
		t.Fatalf("returned activity in Incognito: %+v", scoped)
	}
}

func TestMapTrackingUsesOnlyAResolvedExactAddress(t *testing.T) {
	const address = "123 Fictional Road, Example City"
	cached := map[string][2]float64{graph.AddressKey(address): {43, -78}}
	p := store.MapTrackingPlace{MapPlace: trk.MapPlace{Address: address}, Role: "stay"}
	if point, ok := resolveMapTrackingPlace(p, trk.KindLodging, cached); !ok || point.Lat != 43 || point.Lon != -78 || point.Label != "Stay" {
		t.Fatalf("exact local cache result was not used: %+v", point)
	}
	p.Address = "124 Fictional Road, Example City"
	if point, ok := resolveMapTrackingPlace(p, trk.KindLodging, cached); ok {
		t.Fatalf("a different street address received an unsupported location: %+v", point)
	}
}
