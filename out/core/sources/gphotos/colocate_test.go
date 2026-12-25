package gphotos

import (
	"context"
	"fmt"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

// TestColocationSources: a static location shared in a chat, a live location's newest point, a
// tracked flight naming the person as a passenger, and a hotel booking email from the person each
// suggest phone photos taken there and then, with their own reason; places or times that don't
// match suggest nothing. All data is fictional.
func TestColocationSources(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	day := time.Date(2026, 8, 3, 12, 0, 0, 0, time.UTC).UnixMilli()
	hour := int64(3600 * 1000)
	_ = st.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	ident := func(native, name string) int64 {
		id, _, err := st.EnsureIdentity(ctx, "whatsapp", native, "")
		if err != nil {
			t.Fatal(err)
		}
		_ = st.SetIdentityName(ctx, id, name)
		return id
	}
	n := 0
	item := func(sender int64, ts int64, kind, payload, relatesTo, relation string) string {
		n++
		cid, _, _ := st.EnsureConversation(ctx, fmt.Sprintf("dm%d", sender), "whatsapp:1", "dm")
		_ = st.AddConversationIdentity(ctx, cid, sender)
		native := fmt.Sprintf("it%d", n)
		it := &store.Item{AccountID: "whatsapp:1", ConversationID: cid, Kind: kind, NativeID: native, EventType: "m.room.message",
			TS: ts, Payload: []byte(payload), RelatesTo: relatesTo, RelationType: relation}
		if sender != 0 {
			it.SenderIdentityID = &sender
		}
		if _, err := st.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
		return native
	}
	bob, carol, eve := ident("bob", "Bob Roe"), ident("carol", "Carol Diaz"), ident("eve", "Eve Stone")
	ident("dan", "Dan Ito")
	// Bob shares where he is in Vienna, an hour before the photo.
	item(bob, day-hour, "message", `{"msgtype":"m.location","body":"Location","geo_uri":"geo:48.2085,16.3721"}`, "", "")
	// Carol starts a live location in Lisbon in the morning; its newest point is in Vienna at noon.
	start := item(carol, day-6*hour, "message", `{"msgtype":"m.location","body":"Live Location","geo_uri":"geo:38.7167,-9.1333",
		"org.matrix.msc3488.location":{"description":"Live Location"}}`, "", "")
	item(0, day, "message", `{"lat":48.21,"lng":16.37,"updated_ts":0}`, start, store.RelationLive)
	// A flight to Lisbon with Dan as a passenger, and a hotel in Lisbon booked by email from Eve, the next week.
	week := day + 7*24*hour
	cid, _, _ := st.EnsureConversation(ctx, "trk1", "whatsapp:1", "tracking")
	cid2, _, _ := st.EnsureConversation(ctx, "trk2", "whatsapp:1", "tracking")
	hotelMail := item(eve, week-48*hour, "email", `{}`, "", "")
	for _, q := range []struct {
		conv       int64
		kind       string
		start, end int64
		native     string
		finding    string
	}{
		{cid, "flight", week, week + 3*hour, "src1", `{"kind":"flight","passengers":["DAN ITO"],"from":{"code":"VIE","name":"Vienna"},"to":{"code":"LIS","name":"Lisbon"}}`},
		{cid2, "lodging", week + 4*hour, week + 72*hour, hotelMail, `{"kind":"lodging","name":"Hotel Example","address":"Rua Exemplo 1, 1100-100 Lisboa, Portugal"}`},
	} {
		res, err := st.DB.Exec(`INSERT INTO most_tracking (conversation_id, kind, start_ts, end_ts, created_ts, updated_ts) VALUES (?, ?, ?, ?, 0, 0)`,
			q.conv, q.kind, q.start, q.end)
		if err != nil {
			t.Fatal(err)
		}
		tid, _ := res.LastInsertId()
		if _, err = st.DB.Exec(`INSERT INTO most_tracking_source (tracking_id, item_native_id, ts, finding) VALUES (?, ?, ?, ?)`, tid, q.native, q.start, q.finding); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := DeviceAdd(ctx, st, []DevicePhoto{
		{ID: "i1", URI: "content://media/external/images/media/1", Taken: day, HasGeo: true, Lat: 48.2101, Lon: 16.3702},
		{ID: "i2", URI: "content://media/external/images/media/2", Taken: week + 5*hour, HasGeo: true, Lat: 38.7223, Lon: -9.1393},
		// Vienna, but a month later: nobody.
		{ID: "i3", URI: "content://media/external/images/media/3", Taken: day + 30*24*hour, HasGeo: true, Lat: 48.2101, Lon: 16.3702},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	person := func(native string) int64 {
		var id int64
		_ = st.DB.QueryRow(`SELECT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE i.network = 'whatsapp' AND i.native_id = ?`, native).Scan(&id)
		return id
	}
	for _, c := range []struct{ who, uri, reason string }{
		{"bob", "content://media/external/images/media/1", "Bob may be in this photo · they shared their location in Vienna on 3 Aug"},
		{"carol", "content://media/external/images/media/1", "Carol may be in this photo · they were sharing their live location in Vienna on 3 Aug"},
		{"dan", "content://media/external/images/media/2", "Dan may be in this photo · you were on the same flight, in Lisbon on 10 Aug"},
		{"eve", "content://media/external/images/media/2", "Eve may be in this photo · you were at the same hotel, in Lisbon on 10 Aug"},
	} {
		list, err := Suggestions(ctx, st, person(c.who), 0, time.UTC)
		if err != nil || len(list) != 1 || list[0].Photo.URI != c.uri || list[0].Reason != c.reason {
			t.Errorf("%s: %+v %v", c.who, list, err)
		}
	}
	// The viewer asks per photo.
	for uri, want := range map[string]int{"content://media/external/images/media/1": 2, "content://media/external/images/media/2": 2,
		"content://media/external/images/media/3": 0} {
		if list, _ := SuggestionsFor(ctx, st, uri, time.UTC); len(list) != want {
			t.Errorf("%s: %+v", uri, list)
		}
	}
}

// TestSuggestionsForAgreesWithEachPersonsList: the viewer's people for a photo are those whose own
// lists hold it, at the edges of the sightings' times too.
func TestSuggestionsForAgreesWithEachPersonsList(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-ag-001.tgz", tgz(t, library()))
	_ = st.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	eve, _, err := st.EnsureIdentity(ctx, "whatsapp", "eve", "")
	if err != nil {
		t.Fatal(err)
	}
	cid, _, _ := st.EnsureConversation(ctx, "dm1", "whatsapp:1", "dm")
	at := t2019 * 1000
	for i, it := range []*store.Item{
		{Kind: "event", TS: at, Payload: []byte(fmt.Sprintf(`{"start":%d,"end":%d,"location":"Vienna"}`, at, at+3600_000))},
		{Kind: "message", TS: at, Payload: []byte(`{"msgtype":"m.location","body":"Location","geo_uri":"geo:48.2085,16.3721"}`)},
	} {
		it.AccountID, it.ConversationID, it.NativeID, it.SenderIdentityID = "whatsapp:1", cid, fmt.Sprintf("it%d", i), &eve
		if _, err = st.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
		if err = st.AddItemIdentity(ctx, it.ID, eve, "attendee"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var photos []DevicePhoto
	const hour = 3600_000
	for i, d := range []int64{-3*hour - 1, -3 * hour, -2*hour - 1, -2 * hour, -hour - 1, -hour, 0, 2 * hour, 2*hour + 1, 3 * hour, 4 * hour, 4*hour + 1, 30 * hour} {
		photos = append(photos, DevicePhoto{ID: fmt.Sprintf("i%d", i), URI: fmt.Sprintf("content://media/%d", i), Taken: at + d, HasGeo: true, Lat: vienna, Lon: viennaLon})
	}
	photos = append(photos, DevicePhoto{ID: "i99", URI: "content://media/99", Taken: at})
	if _, err = DeviceAdd(ctx, st, photos, time.Now()); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[int64]string{}
	rows, err := st.DB.Query(`SELECT id FROM most_person`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		list, err := Suggestions(ctx, st, id, 100, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if want[s.Photo.URI] == nil {
				want[s.Photo.URI] = map[int64]string{}
			}
			want[s.Photo.URI][id] = s.Reason
		}
	}
	if len(want) < 9 {
		t.Fatalf("suggestions for %d photos only", len(want))
	}
	for _, p := range photos {
		list, err := SuggestionsFor(ctx, st, p.URI, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, s := range list {
			got[s.PersonID] = s.Reason
		}
		if fmt.Sprint(got) != fmt.Sprint(want[p.URI]) {
			t.Errorf("%s: %v, want %v", p.URI, got, want[p.URI])
		}
	}
}
