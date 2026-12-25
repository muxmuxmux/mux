package graph

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

const testICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\nUID:ev1@lu.ma\r\nSUMMARY:Founders\\, Coffee\r\nDTSTART:20261125T080000Z\r\nDTEND:20261125T090000Z\r\n" +
	"LOCATION:Café\\, Bratislava\r\nURL:https://lu.ma/abc\r\nATTENDEE;CN=Sofia:mailto:Sofia@example.com\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:ev2@lu.ma\r\nSUMMARY:Nobody we know\r\nDTSTART;VALUE=DATE:20261126\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:ev3@lu.ma\r\nSUMMARY:Far future\r\nDTSTART:20270601T080000Z\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

// TestCalendarFeeds: a feed is fetched once an hour with If-Modified-Since; an event with a known
// attendee shows in Today; one nobody known attends does not; removing the feed deletes it.
func TestCalendarFeeds(t *testing.T) {
	f := newFixture(t)
	f.person("Sofia", "engaged", "email/sofia@example.com")
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("If-Modified-Since") == "Mon, 23 Nov 2026 08:00:00 GMT" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", "Mon, 23 Nov 2026 08:00:00 GMT")
		_, _ = w.Write([]byte(testICS))
	}))
	defer srv.Close()
	f.on()
	if err := f.g.AddFeed(f.ctx, "ftp://nope"); err == nil {
		t.Fatal("ftp feed accepted")
	}
	if err := f.g.AddFeed(f.ctx, srv.URL+"/cal.ics"); err != nil {
		t.Fatal(err)
	}
	if changed, err := f.g.FetchFeeds(f.ctx, srv.Client()); err != nil || !changed {
		t.Fatalf("fetch %v %v", changed, err)
	}
	cards := f.cards(KindEvent)
	if len(cards) != 1 || cards[0].Title != "Founders, Coffee" || !strings.Contains(cards[0].Line, "Sofia is going") ||
		cards[0].PointerURL != "https://lu.ma/abc" || cards[0].Detail != "Café, Bratislava" {
		t.Fatalf("cards %+v", cards)
	}
	// Within the hour nothing is fetched; after it, a conditional request answers 304.
	_, _ = f.g.FetchFeeds(f.ctx, srv.Client())
	if hits != 1 {
		t.Fatalf("%d fetches within the hour", hits)
	}
	f.now = f.now.Add(2 * time.Hour)
	changed, _ := f.g.FetchFeeds(f.ctx, srv.Client())
	if hits != 2 || changed {
		t.Fatalf("hits %d changed %v", hits, changed)
	}
	src := f.g.SourceList(f.ctx)
	for _, s := range src {
		if s.ID == SourceICS && (len(s.Hosts) != 1 || s.Hosts[0] != "127.0.0.1") {
			t.Fatalf("hosts %+v", s.Hosts)
		}
	}
	if err := f.g.RemoveFeed(f.ctx, srv.URL+"/cal.ics"); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(-2 * time.Hour)
	if len(f.cards(KindEvent)) != 0 {
		t.Fatal("removed feed still shows")
	}
}

func TestCalendarFeedMatchesOnlyUnambiguousCardEmails(t *testing.T) {
	f := newFixture(t)
	f.person("Sofia", "card", "androidcontacts/device/sofia")
	f.person("Alice", "card", "maccontacts/device/alice")
	for network, native := range map[string]string{"androidcontacts": "device/sofia", "maccontacts": "device/alice"} {
		id, _, err := f.st.EnsureIdentity(f.ctx, network, native, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.st.AddIdentityKey(f.ctx, id, "email", "family@example.com"); err != nil {
			t.Fatal(err)
		}
		if network == "androidcontacts" {
			if err := f.st.AddIdentityKey(f.ctx, id, "email", "sofia@example.com"); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.on()
	start := f.now.Add(24 * time.Hour).UnixMilli()
	events := []icsEvent{
		{UID: "unique", Title: "Reading club", Start: start, Attendees: []string{"sofia@example.com"}},
		{UID: "shared", Title: "Shared invite", Start: start, Attendees: []string{"family@example.com"}},
	}
	if _, err := f.g.storeFeed(f.ctx, "https://example.com/events.ics", "example.com", events); err != nil {
		t.Fatal(err)
	}
	if cards := f.cards(KindEvent); len(cards) != 1 || cards[0].Title != "Reading club" || !strings.Contains(cards[0].Line, "Sofia is going") {
		t.Fatalf("expected only the event with an unambiguous card address: %+v", cards)
	}
}

// TestParseICSDates: folded lines and a TZID start.
func TestParseICSDates(t *testing.T) {
	evs, err := ParseICS(strings.NewReader("BEGIN:VEVENT\nUID:x\nSUMMARY:Long\n line\nDTSTART;TZID=Europe/Bratislava:20261125T190000\nEND:VEVENT\n"), time.UTC)
	if err != nil || len(evs) != 1 || evs[0].Title != "Longline" {
		t.Fatalf("%+v %v", evs, err)
	}
	loc, _ := time.LoadLocation("Europe/Bratislava")
	if want := time.Date(2026, 11, 25, 19, 0, 0, 0, loc).UnixMilli(); evs[0].Start != want {
		t.Fatalf("start %v", time.UnixMilli(evs[0].Start))
	}
}

// TestEventCrossing: a phone calendar event gains a person Facebook's email says is going.
func TestEventCrossing(t *testing.T) {
	f := newFixture(t)
	adam := f.person("Adam Roe", "engaged", "whatsapp/adam")
	f.mail("notification@facebookmail.com", "Adam Roe is going to Web Summit", "", f.now.Add(-time.Hour))
	_ = f.st.UpsertAccount(f.ctx, &store.Account{ID: "androidcalendar:x", Kind: "calendar", Network: "androidcalendar"})
	cid, _, _ := f.st.EnsureConversation(f.ctx, "conv/ws", "androidcalendar:x", "event")
	start := time.Date(2026, 11, 25, 9, 0, 0, 0, f.loc)
	if _, err := f.st.InsertItem(f.ctx, &store.Item{AccountID: "androidcalendar:x", ConversationID: cid, Kind: "event", NativeID: "ws",
		TS: start.UnixMilli(), Payload: []byte(`{"title":"Web Summit"}`)}, false); err != nil {
		t.Fatal(err)
	}
	f.on()
	_ = f.g.SetSourceOn(f.ctx, SourceEventMail, true)
	f.scan()
	cards := f.cards(KindEvent)
	if len(cards) != 1 || cards[0].People[0].ID != adam {
		t.Fatalf("cards %+v", cards)
	}
}

// TestCalendarFeedsWithSimilarLinksStayApart: refreshing or removing one feed leaves the events
// of another whose link differs only where the first has a "%" or "_", or only in letter case.
func TestCalendarFeedsWithSimilarLinksStayApart(t *testing.T) {
	f := newFixture(t)
	f.person("Sofia", "engaged", "email/sofia@example.com")
	f.on()
	start := f.now.Add(24 * time.Hour).UnixMilli()
	const feed = "https://example.com/ical/team_a%40example.com/basic.ics"
	others := map[string]string{
		"https://example.com/ical/teamXa.b%40example.com/basic.ics": "Percent and underscore",
		"https://example.com/ical/TEAM_A%40example.com/basic.ics":   "Letter case",
	}
	store := func(link, title string) {
		t.Helper()
		if _, err := f.g.storeFeed(f.ctx, link, "example.com", []icsEvent{
			{UID: title, Title: title, Start: start, Attendees: []string{"sofia@example.com"}}}); err != nil {
			t.Fatal(err)
		}
	}
	titles := func() map[string]bool {
		t.Helper()
		out := map[string]bool{}
		for _, c := range f.cards(KindEvent) {
			out[c.Title] = true
		}
		return out
	}
	for link, title := range others {
		store(link, title)
	}
	store(feed, "Own event")
	if got := titles(); len(got) != 3 {
		t.Fatalf("refreshing one feed changed another: %v", got)
	}
	if err := f.g.RemoveFeed(f.ctx, feed); err != nil {
		t.Fatal(err)
	}
	if got := titles(); len(got) != 2 || got["Own event"] {
		t.Fatalf("after removing one feed: %v", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// TestFeedEditsDuringAFetchSurvive: a feed removed while a pass is downloading it stays removed
// with nothing stored for it, and a feed added meanwhile stays subscribed.
func TestFeedEditsDuringAFetchSurvive(t *testing.T) {
	f := newFixture(t)
	f.on()
	const removed, kept, added = "https://a.example.com/cal.ics", "https://b.example.com/cal.ics", "https://c.example.com/cal.ics"
	for _, link := range []string{removed, kept} {
		if err := f.g.AddFeed(f.ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == removed {
			if err := f.g.RemoveFeed(f.ctx, removed); err != nil {
				t.Error(err)
			}
			if err := f.g.AddFeed(f.ctx, added); err != nil {
				t.Error(err)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(testICS)), Request: r}, nil
	})}
	if changed, err := f.g.FetchFeeds(f.ctx, client); err != nil || !changed {
		t.Fatalf("fetch %v %v", changed, err)
	}
	feeds := f.g.Feeds(f.ctx)
	if len(feeds) != 2 || feeds[0].URL != kept || feeds[0].LastFetch == 0 || feeds[0].Events != 2 ||
		feeds[1].URL != added || feeds[1].LastFetch != 0 {
		t.Fatalf("feeds after the pass: %+v", feeds)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics' AND instr(source_ref, 'ics:https://a.example.com/') = 1`); n != 0 {
		t.Fatalf("%d observations stored for the removed feed", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`); n != 2 {
		t.Fatalf("%d observations for the kept feed", n)
	}
}

// TestAllDayFeedEventKeepsItsDate: an all-day feed event shows on its own date west and east of
// UTC, on that day too.
func TestAllDayFeedEventKeepsItsDate(t *testing.T) {
	for _, zone := range []string{"America/Toronto", "Pacific/Auckland"} {
		t.Run(zone, func(t *testing.T) {
			f := newFixture(t)
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			f.loc = loc
			f.now = time.Date(2026, 11, 23, 10, 0, 0, 0, loc)
			f.person("Sofia", "engaged", "email/sofia@example.com")
			f.on()
			evs, err := ParseICS(strings.NewReader("BEGIN:VEVENT\nUID:day\nSUMMARY:Open day\nDTSTART;VALUE=DATE:20261125\n"+
				"ATTENDEE:mailto:sofia@example.com\nEND:VEVENT\n"), time.UTC)
			if err != nil || len(evs) != 1 || !evs[0].AllDay {
				t.Fatalf("parsed %+v: %v", evs, err)
			}
			if _, err = f.g.storeFeed(f.ctx, "https://example.com/events.ics", "example.com", evs); err != nil {
				t.Fatal(err)
			}
			for _, now := range []time.Time{f.now, time.Date(2026, 11, 25, 9, 0, 0, 0, loc)} {
				f.now = now
				cards := f.cards(KindEvent)
				if len(cards) != 1 || cards[0].Day != "2026-11-25" || !strings.HasPrefix(cards[0].Line, "All day") {
					t.Fatalf("at %s: %+v", now.Format(time.DateOnly), cards)
				}
			}
		})
	}
}

// TestFeedStaysOnItsOwnHost: a feed's redirect is followed within its own host and never to
// another one, which is not contacted; the feed's error names it and its stored events stay.
func TestFeedStaysOnItsOwnHost(t *testing.T) {
	f := newFixture(t)
	f.on()
	const feed = "https://a.example.com/cal.ics"
	if err := f.g.AddFeed(f.ctx, feed); err != nil {
		t.Fatal(err)
	}
	target := "https://a.example.com/moved.ics"
	asked := map[string]int{}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Host]++
		if r.URL.String() == feed {
			return &http.Response{StatusCode: http.StatusFound, Status: "302 Found", Header: http.Header{"Location": {target}},
				Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(testICS)), Request: r}, nil
	})}
	if changed, err := f.g.FetchFeeds(f.ctx, client); err != nil || !changed {
		t.Fatalf("fetch through the feed's own host: %v %v", changed, err)
	}
	if fs := f.g.Feeds(f.ctx); fs[0].Error != "" || fs[0].Events != 2 {
		t.Fatalf("feed %+v", fs[0])
	}
	target = "https://b.example.com/cal.ics"
	f.now = f.now.Add(2 * time.Hour)
	if changed, err := f.g.FetchFeeds(f.ctx, client); err != nil || changed {
		t.Fatalf("fetch redirected elsewhere: %v %v", changed, err)
	}
	if asked["b.example.com"] != 0 {
		t.Fatal("the feed's fetch contacted another host")
	}
	if fs := f.g.Feeds(f.ctx); !strings.Contains(fs[0].Error, target) {
		t.Fatalf("the feed does not say where it was sent: %+v", fs[0])
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`); n != 2 {
		t.Fatalf("%d stored events after the refused redirect", n)
	}
}

// TestFeedTimesWithoutAKnownZoneAreThePhones: a time with no zone, or with one the phone does not
// know, is that clock time where the phone is; one with a zone or in UTC keeps its instant.
func TestFeedTimesWithoutAKnownZoneAreThePhones(t *testing.T) {
	loc := time.FixedZone("UTC-5", -5*3600)
	at := func(h int, l *time.Location) int64 { return time.Date(2026, 11, 25, h, 0, 0, 0, l).UnixMilli() }
	for _, tc := range []struct {
		name, start string
		want        int64
	}{
		{"no zone", "DTSTART:20261125T190000", at(19, loc)},
		{"unknown zone", "DTSTART;TZID=Nowhere Standard Time:20261125T190000", at(19, loc)},
		{"known zone", "DTSTART;TZID=Asia/Tokyo:20261125T190000", at(10, time.UTC)},
		{"UTC", "DTSTART:20261125T190000Z", at(19, time.UTC)},
		{"a date", "DTSTART;VALUE=DATE:20261125", at(0, time.UTC)},
		{"a date in a zone", "DTSTART;TZID=Asia/Tokyo;VALUE=DATE:20261125", at(0, time.UTC)},
	} {
		evs, err := ParseICS(strings.NewReader("BEGIN:VEVENT\nUID:x\nSUMMARY:Dinner\n"+tc.start+"\nEND:VEVENT\n"), loc)
		if err != nil || len(evs) != 1 {
			t.Fatalf("%s: %+v %v", tc.name, evs, err)
		}
		if evs[0].Start != tc.want {
			t.Errorf("%s: starts %v, want %v", tc.name, time.UnixMilli(evs[0].Start).UTC(), time.UnixMilli(tc.want).UTC())
		}
	}
}

// TestParseICSReadsAnEventsOwnProperties: a colon in a quoted parameter does not end the
// property's name, and what an alarm inside the event carries does not replace the event's own.
func TestParseICSReadsAnEventsOwnProperties(t *testing.T) {
	evs, err := ParseICS(strings.NewReader("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:own\nSUMMARY:Dinner\n"+
		"DTSTART;TZID=\"(UTC+01:00) Prague\":20261125T190000\n"+
		"ATTENDEE;CN=\"Alice: host\";SENT-BY=\"mailto:bob@example.com\":mailto:alice@example.com\n"+
		"BEGIN:VALARM\nUID:alarm\nSUMMARY:Reminder\nATTENDEE:mailto:bob@example.com\nEND:VALARM\n"+
		"LOCATION:Main Street 1\nEND:VEVENT\nEND:VCALENDAR\n"), time.UTC)
	if err != nil || len(evs) != 1 {
		t.Fatalf("%+v %v", evs, err)
	}
	e := evs[0]
	if e.UID != "own" || e.Title != "Dinner" || e.Location != "Main Street 1" ||
		e.Start != time.Date(2026, 11, 25, 19, 0, 0, 0, time.UTC).UnixMilli() ||
		len(e.Attendees) != 1 || e.Attendees[0] != "alice@example.com" {
		t.Fatalf("event %+v", e)
	}
}

// TestFeedEventsCountOnce: a repeating event counts by its first instance, moved or cancelled as
// the feed says, a cancelled event is left out, and an event in two feeds shows once.
func TestFeedEventsCountOnce(t *testing.T) {
	f := newFixture(t)
	f.person("Sofia", "engaged", "email/sofia@example.com")
	f.on()
	event := func(uid, title, start, more string) string {
		return "BEGIN:VEVENT\nUID:" + uid + "\nSUMMARY:" + title + "\nDTSTART:" + start + "\n" + more +
			"ATTENDEE:mailto:sofia@example.com\nEND:VEVENT\n"
	}
	evs, err := ParseICS(strings.NewReader(
		event("weekly", "Weekly", "20261125T100000", "RRULE:FREQ=WEEKLY\n")+
			event("weekly", "Weekly later", "20261127T100000", "RECURRENCE-ID:20261202T100000\n")+
			event("moved", "Moved", "20261125T100000", "RRULE:FREQ=WEEKLY\n")+
			event("moved", "Moved", "20261125T140000", "RECURRENCE-ID:20261125T100000\n")+
			event("off", "Called off", "20261125T100000", "STATUS:CANCELLED\n")+
			event("skipped", "Skipped", "20261125T100000", "RRULE:FREQ=WEEKLY\n")+
			event("skipped", "Skipped", "20261125T100000", "RECURRENCE-ID:20261125T100000\nSTATUS:CANCELLED\n")), f.loc)
	if err != nil || len(evs) != 7 {
		t.Fatalf("parsed %+v: %v", evs, err)
	}
	for _, link := range []string{"https://a.example.com/cal.ics", "https://b.example.com/cal.ics"} {
		if n, err := f.g.storeFeed(f.ctx, link, "example.com", evs); err != nil || n != 2 {
			t.Fatalf("stored %d: %v", n, err)
		}
	}
	got := map[string]string{}
	cards := f.cards(KindEvent)
	for _, c := range cards {
		got[c.Title] = time.UnixMilli(c.TS).In(f.loc).Format("2006-01-02 15:04")
	}
	if len(cards) != 2 || got["Weekly"] != "2026-11-25 10:00" || got["Moved"] != "2026-11-25 14:00" {
		t.Fatalf("cards %v of %+v", got, cards)
	}
}

// TestFeedReadsEventsTheWindowReaches: an event further ahead than 30 days when the feed was read
// is stored once it is near, though the feed never changes and answers 304 to a conditional
// request; a first fetch of the day that fails is followed by one for the whole feed.
func TestFeedReadsEventsTheWindowReaches(t *testing.T) {
	f := newFixture(t)
	f.on()
	const body = "BEGIN:VEVENT\nUID:far\nSUMMARY:Reading club\nDTSTART:20261225T100000Z\nEND:VEVENT\n"
	conditional, whole, down := 0, 0, false
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if down {
			return nil, io.ErrUnexpectedEOF
		}
		res := &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Etag": {`"v1"`}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}
		if r.Header.Get("If-None-Match") != "" {
			conditional++
			res.StatusCode, res.Status, res.Body = http.StatusNotModified, "304 Not Modified", io.NopCloser(strings.NewReader(""))
		} else {
			whole++
		}
		return res, nil
	})}
	if err := f.g.AddFeed(f.ctx, "https://example.com/cal.ics"); err != nil {
		t.Fatal(err)
	}
	fetch := func(stored, wantConditional, wantWhole int) {
		t.Helper()
		if _, err := f.g.FetchFeeds(f.ctx, client); err != nil {
			t.Fatal(err)
		}
		if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`); n != stored || conditional != wantConditional || whole != wantWhole {
			t.Fatalf("at %s: %d stored, %d conditional and %d whole reads; want %d, %d, %d", f.now.Format(time.DateTime),
				n, conditional, whole, stored, wantConditional, wantWhole)
		}
	}
	f.now = time.Date(2026, 11, 23, 10, 0, 0, 0, f.loc)
	fetch(0, 0, 1)
	f.now = f.now.Add(2 * time.Hour)
	fetch(0, 1, 1)
	f.now = time.Date(2026, 11, 26, 8, 0, 0, 0, f.loc)
	down = true
	fetch(0, 1, 1)
	down = false
	f.now = f.now.Add(2 * time.Hour)
	fetch(1, 1, 2)
	f.now = f.now.Add(2 * time.Hour)
	fetch(1, 2, 2)
}

// TestFeedThatCannotBeStoredWaitsLikeTheOthers: when one feed's events cannot be stored, the other
// feeds are still read, and none is downloaded again before its hour.
func TestFeedThatCannotBeStoredWaitsLikeTheOthers(t *testing.T) {
	f := newFixture(t)
	f.on()
	hits := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hits++
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(testICS)), Request: r}, nil
	})}
	for _, link := range []string{"https://a.example.com/cal.ics", "https://b.example.com/cal.ics"} {
		if err := f.g.AddFeed(f.ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	db, err := f.g.conn(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TRIGGER test_failed_feed BEFORE INSERT ON g_observation
		WHEN instr(NEW.source_ref, 'ics:https://a.example.com/') = 1 BEGIN SELECT RAISE(ABORT, 'synthetic store failure'); END`); err != nil {
		t.Fatal(err)
	}
	if changed, err := f.g.FetchFeeds(f.ctx, client); !changed || err == nil || !strings.Contains(err.Error(), "a.example.com") {
		t.Fatalf("first pass: changed %v, err %v", changed, err)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`); n != 2 {
		t.Fatalf("%d events of the other feed", n)
	}
	if changed, err := f.g.FetchFeeds(f.ctx, client); changed || err != nil || hits != 2 {
		t.Fatalf("within the hour: changed %v, err %v, %d downloads", changed, err, hits)
	}
}

// TestFeedListThatCannotBeReadIsKept: adding or removing a feed while the list cannot be read
// changes nothing, rather than saving a list without the feeds already there.
func TestFeedListThatCannotBeReadIsKept(t *testing.T) {
	f := newFixture(t)
	f.on()
	db, err := f.g.conn(true)
	if err != nil {
		t.Fatal(err)
	}
	// A NULL cannot be read as the list's text, while writing the row works.
	for _, q := range []string{`ALTER TABLE g_meta RENAME TO g_meta_away`, `CREATE TABLE g_meta (key TEXT PRIMARY KEY, value TEXT)`,
		`INSERT INTO g_meta (key, value) VALUES ('ics/feeds', NULL)`} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const feed = "https://example.com/cal.ics"
	if err = f.g.AddFeed(f.ctx, feed); err == nil {
		t.Error("a feed was added to a list that could not be read")
	}
	if err = f.g.RemoveFeed(f.ctx, feed); err == nil {
		t.Error("a feed was removed from a list that could not be read")
	}
	if n := f.count(`SELECT COUNT(*) FROM g_meta WHERE key = 'ics/feeds' AND value IS NULL`); n != 1 {
		t.Fatal("the unreadable list was replaced")
	}
}

// TestForgottenFeedsAreReadWhole: after what the feeds gave is forgotten, the next hourly fetch asks
// for the whole feed, so a feed that did not change gives its events again.
func TestForgottenFeedsAreReadWhole(t *testing.T) {
	f := newFixture(t)
	f.on()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		res := &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Etag": {`"v1"`}},
			Body: io.NopCloser(strings.NewReader(testICS)), Request: r}
		if r.Header.Get("If-None-Match") != "" {
			res.StatusCode, res.Status, res.Body = http.StatusNotModified, "304 Not Modified", io.NopCloser(strings.NewReader(""))
		}
		return res, nil
	})}
	if err := f.g.AddFeed(f.ctx, "https://example.com/cal.ics"); err != nil {
		t.Fatal(err)
	}
	stored := func() int { return f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`) }
	if _, err := f.g.FetchFeeds(f.ctx, client); err != nil || stored() != 2 {
		t.Fatalf("%d events, %v", stored(), err)
	}
	if err := f.g.Forget(f.ctx, SourceICS); err != nil || stored() != 0 {
		t.Fatalf("%d events after forgetting, %v", stored(), err)
	}
	if fs := f.g.Feeds(f.ctx); len(fs) != 1 || fs[0].Events != 0 {
		t.Fatalf("feeds after forgetting: %+v", fs)
	}
	f.now = f.now.Add(2 * time.Hour)
	if changed, err := f.g.FetchFeeds(f.ctx, client); err != nil || !changed || stored() != 2 {
		t.Fatalf("the next fetch: changed %v, %d events, %v", changed, stored(), err)
	}
}

// TestFeedsForgottenDuringAFetchAreReadWhole: a fetch that Forget overtakes stores nothing and does
// not bring back the validators, so the next one asks for the whole feed.
func TestFeedsForgottenDuringAFetchAreReadWhole(t *testing.T) {
	for _, unchanged := range []bool{false, true} {
		f := newFixture(t)
		f.on()
		forget, conditional := false, false
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			conditional = r.Header.Get("If-None-Match") != ""
			res := &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Etag": {`"v1"`}},
				Body: io.NopCloser(strings.NewReader(testICS)), Request: r}
			if conditional && unchanged {
				res.StatusCode, res.Status, res.Body = http.StatusNotModified, "304 Not Modified", io.NopCloser(strings.NewReader(""))
			}
			if forget {
				if err := f.g.Forget(f.ctx, SourceICS); err != nil {
					t.Error(err)
				}
			}
			return res, nil
		})}
		if err := f.g.AddFeed(f.ctx, "https://example.com/cal.ics"); err != nil {
			t.Fatal(err)
		}
		stored := func() int { return f.count(`SELECT COUNT(*) FROM g_observation WHERE source = 'ics'`) }
		if _, err := f.g.FetchFeeds(f.ctx, client); err != nil || stored() != 2 {
			t.Fatalf("%d events, %v", stored(), err)
		}
		forget = true
		f.now = f.now.Add(2 * time.Hour)
		if _, err := f.g.FetchFeeds(f.ctx, client); err != nil || !conditional || stored() != 0 {
			t.Fatalf("unchanged %v: %d events after forgetting, conditional %v, %v", unchanged, stored(), conditional, err)
		}
		forget = false
		f.now = f.now.Add(2 * time.Hour)
		if _, err := f.g.FetchFeeds(f.ctx, client); err != nil || conditional || stored() != 2 {
			t.Fatalf("unchanged %v: the next fetch gave %d events, conditional %v, %v", unchanged, stored(), conditional, err)
		}
	}
}

// TestFeedListUnreadableDuringAFetchIsAnError: a feed whose list cannot be read is not taken for a
// removed one, whose events would be skipped and its validators kept.
func TestFeedListUnreadableDuringAFetchIsAnError(t *testing.T) {
	f := newFixture(t)
	f.on()
	const link = "https://example.com/cal.ics"
	if err := f.g.AddFeed(f.ctx, link); err != nil {
		t.Fatal(err)
	}
	feed := f.g.Feeds(f.ctx)[0]
	db, err := f.g.conn(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`ALTER TABLE g_meta RENAME TO g_meta_away`, `CREATE TABLE g_meta (key TEXT PRIMARY KEY, value TEXT)`,
		`INSERT INTO g_meta (key, value) VALUES ('ics/feeds', NULL)`} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, stored, err := f.g.storeFetchedFeed(f.ctx, &feed, nil, 0); stored || err == nil {
		t.Fatalf("stored %v, err %v; want an error", stored, err)
	}
}
