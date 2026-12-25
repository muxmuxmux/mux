package graph

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"most/core/graph/geo"
)

// Calendar feeds (graph.md "Events from email and calendar feeds"): ICS links the user pastes,
// fetched hourly from their own host only, and events crossed with people.

const (
	SourceICS       = "ics"
	PredEventAt     = "event_at"
	EntityEvent     = "event"
	icsEvery        = time.Hour
	icsAhead        = 30 * 24 * time.Hour
	icsMaxBytes     = 5 << 20
	icsExtractor    = "ics"
	icsExtractorVer = 1
)

func init() {
	Sources = append(Sources, Source{ID: SourceICS, Name: "Calendar feeds", Group: "Event feeds",
		Reads: "The ICS feeds you subscribe to by pasting their link (a Luma calendar, a Meetup group): their events of the coming 30 days and who attends.",
		Gives: "Events with the people who attend them.", Class: "green", Handling: "ingest", Hosts: []string{},
		Needs: "A feed link you add", DefaultOn: true, Stored: true})
	Predicates = append(Predicates, Predicate{ID: PredEventAt, Label: "Event", Sensitivity: "normal", Trust: []string{SourceICS}})
}

// ICSFeed is one subscribed ICS link.
type ICSFeed struct {
	URL          string `json:"url"`
	Host         string `json:"host"`
	AddedTS      int64  `json:"added_ts"`
	LastFetch    int64  `json:"last_fetch"`
	LastModified string `json:"last_modified,omitempty"`
	ETag         string `json:"etag,omitempty"`
	Error        string `json:"error,omitempty"`
	Events       int    `json:"events"`
}

func (g *Graph) feeds(ctx context.Context) []ICSFeed {
	fs, err := g.readFeeds(ctx)
	if err != nil {
		return []ICSFeed{}
	}
	return fs
}

// readFeeds reads the feed list for a change to it: a list that cannot be read is an error, so it
// is never saved back without the feeds it holds.
func (g *Graph) readFeeds(ctx context.Context) ([]ICSFeed, error) {
	db, err := g.conn(false)
	if err != nil {
		return nil, err
	}
	raw, err := metaGet(ctx, db, "ics/feeds")
	if err != nil {
		return nil, err
	}
	out := []ICSFeed{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out, nil
}

func (g *Graph) saveFeeds(ctx context.Context, fs []ICSFeed) error {
	db, err := g.conn(false)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(fs)
	return metaSet(ctx, db, "ics/feeds", string(b))
}

// Feeds lists the subscribed feeds.
func (g *Graph) Feeds(ctx context.Context) []ICSFeed { return g.feeds(ctx) }

// FeedHosts are the hosts the calendar feeds contact, for the source registry.
func (g *Graph) FeedHosts(ctx context.Context) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, f := range g.feeds(ctx) {
		if !seen[f.Host] {
			seen[f.Host] = true
			out = append(out, f.Host)
		}
	}
	sort.Strings(out)
	return out
}

// NormalizeFeedURL accepts https and webcal links; webcal becomes https.
func NormalizeFeedURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "webcal://") {
		raw = "https://" + raw[len("webcal://"):]
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", errors.New("a calendar feed must be an https or webcal link")
	}
	return u.String(), strings.ToLower(u.Hostname()), nil
}

// AddFeed subscribes to an ICS link; it is fetched on the next pass.
func (g *Graph) AddFeed(ctx context.Context, raw string) error {
	u, host, err := NormalizeFeedURL(raw)
	if err != nil {
		return err
	}
	g.feedMu.Lock()
	defer g.feedMu.Unlock()
	fs, err := g.readFeeds(ctx)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if f.URL == u {
			return nil
		}
	}
	fs = append(fs, ICSFeed{URL: u, Host: host, AddedTS: g.now().UnixMilli()})
	return g.saveFeeds(ctx, fs)
}

// RemoveFeed unsubscribes and deletes what the feed gave.
func (g *Graph) RemoveFeed(ctx context.Context, raw string) error {
	u, _, err := NormalizeFeedURL(raw)
	if err != nil {
		return err
	}
	g.feedMu.Lock()
	defer g.feedMu.Unlock()
	fs, err := g.readFeeds(ctx)
	if err != nil {
		return err
	}
	keep := []ICSFeed{}
	for _, f := range fs {
		if f.URL != u {
			keep = append(keep, f)
		}
	}
	if err = g.saveFeeds(ctx, keep); err != nil {
		return err
	}
	db, err := g.conn(false)
	if err != nil {
		return err
	}
	defer g.dropMoments()
	_, err = deleteFeedObservations(ctx, db, u)
	return err
}

// rereadFeeds makes the next hourly fetch of each feed ask for all of it, after its events were
// forgotten: a feed that did not change would otherwise give nothing.
func (g *Graph) rereadFeeds(ctx context.Context) error {
	g.feedMu.Lock()
	defer g.feedMu.Unlock()
	g.feedsForgotten++
	fs, err := g.readFeeds(ctx)
	if err != nil || len(fs) == 0 {
		return err
	}
	for i := range fs {
		fs[i].LastModified, fs[i].ETag, fs[i].Events = "", "", 0
	}
	return g.saveFeeds(ctx, fs)
}

// deleteFeedObservations deletes the observations of exactly one feed. Its link is matched as
// written: a "%" or "_" in it stands for itself, and letter case counts.
func deleteFeedObservations(ctx context.Context, db execer, feedURL string) (int64, error) {
	prefix := "ics:" + feedURL + "#"
	return deleteObservations(ctx, db, `source = ? AND substr(source_ref, 1, length(?)) = ?`, SourceICS, prefix, prefix)
}

// FetchFeeds fetches every feed not fetched in the last hour. It returns whether any changed.
// The list is not held while a feed downloads: a feed removed meanwhile stays removed with nothing
// stored for it, and one added meanwhile stays listed. A feed forgotten meanwhile is read whole next time.
func (g *Graph) FetchFeeds(ctx context.Context, client *http.Client) (bool, error) {
	if g.State() != StateOn || !g.SourceOn(ctx, SourceICS) {
		return false, nil
	}
	g.feedMu.Lock()
	forgotten := g.feedsForgotten
	g.feedMu.Unlock()
	fs := g.feeds(ctx)
	now := g.now()
	changed := false
	var storeErr error
	fetched := map[string]*ICSFeed{}
	for i := range fs {
		f := &fs[i]
		if now.Sub(time.UnixMilli(f.LastFetch)) < icsEvery {
			continue
		}
		if loc := g.loc(); time.UnixMilli(f.LastFetch).In(loc).Format(time.DateOnly) != now.In(loc).Format(time.DateOnly) {
			// The day's first fetch asks for the whole feed: a feed that did not change still has
			// events the coming 30 days have only now reached.
			f.LastModified, f.ETag = "", ""
		}
		events, notModified, lastMod, etag, err := fetchICS(ctx, client, f, g.loc())
		f.LastFetch = now.UnixMilli()
		fetched[f.URL] = f
		if err != nil {
			f.Error = err.Error()
			continue
		}
		f.Error = ""
		if notModified {
			continue
		}
		n, stored, err := g.storeFetchedFeed(ctx, f, events, forgotten)
		if err != nil {
			// The fetch still counts, so a feed that cannot be stored is not downloaded on every pass.
			storeErr = errors.Join(storeErr, fmt.Errorf("store the feed of %s: %w", f.Host, err))
			continue
		}
		f.LastModified, f.ETag = lastMod, etag
		if !stored {
			continue
		}
		f.Events = n
		changed = true
	}
	if changed {
		g.dropMoments()
	}
	return changed, errors.Join(storeErr, g.saveFetchedFeeds(ctx, fetched, forgotten))
}

// sameFeed reports whether a listed feed is the subscription a fetch started from.
func sameFeed(listed, fetched *ICSFeed) bool {
	return listed.URL == fetched.URL && listed.AddedTS == fetched.AddedTS
}

// storeFetchedFeed stores a fetched feed's events while the feed is still subscribed. stored is
// false when it was removed during the fetch, or forgotten since the pass read forgotten.
func (g *Graph) storeFetchedFeed(ctx context.Context, f *ICSFeed, events []icsEvent, forgotten int) (n int, stored bool, err error) {
	g.feedMu.Lock()
	defer g.feedMu.Unlock()
	if g.feedsForgotten != forgotten {
		return 0, false, nil
	}
	current, err := g.readFeeds(ctx)
	if err != nil {
		return 0, false, err
	}
	listed := false
	for _, cur := range current {
		listed = listed || sameFeed(&cur, f)
	}
	if !listed {
		return 0, false, nil
	}
	n, err = g.storeFeed(ctx, f.URL, f.Host, events)
	return n, err == nil, err
}

// saveFetchedFeeds writes what a pass learned about the feeds it fetched into the current list. The
// validators of a pass that Forget overtook are dropped, so an unchanged feed is not left empty.
func (g *Graph) saveFetchedFeeds(ctx context.Context, fetched map[string]*ICSFeed, forgotten int) error {
	if len(fetched) == 0 {
		return nil
	}
	g.feedMu.Lock()
	defer g.feedMu.Unlock()
	current, err := g.readFeeds(ctx)
	if err != nil {
		return err
	}
	for i := range current {
		if f := fetched[current[i].URL]; f != nil && sameFeed(&current[i], f) {
			current[i] = *f
			if g.feedsForgotten != forgotten {
				current[i].LastModified, current[i].ETag, current[i].Events = "", "", 0
			}
		}
	}
	return g.saveFeeds(ctx, current)
}

// sameHostRedirects follows a feed's redirects within its own host only (graph.md "Events from
// email and calendar feeds").
func sameHostRedirects(host string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if to := strings.ToLower(req.URL.Hostname()); to != host {
			return fmt.Errorf("the feed redirects to another host, %s", to)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
}

func fetchICS(ctx context.Context, client *http.Client, f *ICSFeed, loc *time.Location) ([]icsEvent, bool, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, false, "", "", err
	}
	req.Header.Set("User-Agent", "most-calendar-feed/1")
	req.Header.Set("Accept", "text/calendar")
	if f.LastModified != "" {
		req.Header.Set("If-Modified-Since", f.LastModified)
	}
	if f.ETag != "" {
		req.Header.Set("If-None-Match", f.ETag)
	}
	own := *client
	own.CheckRedirect = sameHostRedirects(f.Host)
	resp, err := own.Do(req)
	if err != nil {
		return nil, false, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, true, f.LastModified, f.ETag, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, "", "", fmt.Errorf("the feed answered %s", resp.Status)
	}
	evs, err := ParseICS(io.LimitReader(resp.Body, icsMaxBytes), loc)
	return evs, false, resp.Header.Get("Last-Modified"), resp.Header.Get("ETag"), err
}

// icsEvent is one VEVENT.
type icsEvent struct {
	UID       string   `json:"uid"`
	Title     string   `json:"title"`
	Start     int64    `json:"start"`
	End       int64    `json:"end,omitempty"`
	AllDay    bool     `json:"all_day,omitempty"`
	Location  string   `json:"location,omitempty"`
	URL       string   `json:"url,omitempty"`
	Attendees []string `json:"attendees,omitempty"`

	// cancelled is set for an event, or one instance of it, that no longer happens; recurrence is
	// the start of the instance of a repeating event this one replaces, 0 for none.
	cancelled  bool
	recurrence int64
}

// ParseICS reads the VEVENTs of an iCalendar stream. A repeating event counts by its first instance.
// loc is the zone of a time that names none, or one the phone does not know.
func ParseICS(r io.Reader, loc *time.Location) ([]icsEvent, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var lines [][]byte // unfolded; a long value folds into thousands of pieces, each appended in place
	for sc.Scan() {
		l := bytes.TrimRight(sc.Bytes(), "\r")
		if len(l) > 0 && (l[0] == ' ' || l[0] == '\t') && len(lines) > 0 {
			lines[len(lines)-1] = append(lines[len(lines)-1], l[1:]...)
			continue
		}
		lines = append(lines, bytes.Clone(l))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var out []icsEvent
	var cur *icsEvent
	nested := 0 // components open inside the event, such as an alarm, whose properties are not its own
	for _, l := range lines {
		name, value, ok := icsProperty(string(l))
		if !ok {
			continue
		}
		prop, params, _ := strings.Cut(name, ";")
		switch strings.ToUpper(prop) {
		case "BEGIN":
			if strings.EqualFold(value, "VEVENT") {
				cur, nested = &icsEvent{}, 0
			} else {
				nested++
			}
			continue
		case "END":
			if strings.EqualFold(value, "VEVENT") && cur != nil {
				if cur.Start != 0 && cur.Title != "" {
					if cur.UID == "" {
						cur.UID = fmt.Sprintf("%s@%d", cur.Title, cur.Start)
					}
					out = append(out, *cur)
				}
				cur = nil
			} else if nested > 0 {
				nested--
			}
			continue
		}
		if cur == nil || nested > 0 {
			continue
		}
		switch strings.ToUpper(prop) {
		case "UID":
			cur.UID = value
		case "SUMMARY":
			cur.Title = icsText(value)
		case "LOCATION":
			cur.Location = icsText(value)
		case "URL":
			cur.URL = value
		case "DTSTART":
			cur.Start, cur.AllDay = icsTime(value, params, loc)
		case "DTEND":
			cur.End, _ = icsTime(value, params, loc)
		case "RECURRENCE-ID":
			cur.recurrence, _ = icsTime(value, params, loc)
		case "STATUS":
			cur.cancelled = strings.EqualFold(strings.TrimSpace(value), "CANCELLED")
		case "ATTENDEE", "ORGANIZER":
			if strings.HasPrefix(strings.ToLower(value), "mailto:") {
				cur.Attendees = append(cur.Attendees, strings.ToLower(strings.TrimSpace(value[7:])))
			}
		}
	}
	return out, nil
}

// icsProperty splits a content line at the colon before its value. A colon inside a quoted
// parameter, such as a zone named "(UTC+01:00) Prague", is part of the parameter.
func icsProperty(l string) (name, value string, ok bool) {
	quoted := false
	for i := 0; i < len(l); i++ {
		switch {
		case l[i] == '"':
			quoted = !quoted
		case l[i] == ':' && !quoted:
			return l[:i], l[i+1:], true
		}
	}
	return strings.Cut(l, ":")
}

func icsText(s string) string {
	return strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(s)
}

// icsTime reads a date or time, and whether it is a date. A date is its midnight in UTC.
func icsTime(value, params string, loc *time.Location) (int64, bool) {
	allDay := strings.Contains(strings.ToUpper(params), "VALUE=DATE") && !strings.Contains(strings.ToUpper(params), "DATE-TIME")
	for _, p := range strings.Split(params, ";") {
		if k, v, ok := strings.Cut(p, "="); ok && strings.EqualFold(k, "TZID") {
			if l, err := time.LoadLocation(strings.Trim(v, `"`)); err == nil {
				loc = l
			}
		}
	}
	for _, layout := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
		l := loc
		if strings.HasSuffix(layout, "Z") || layout == "20060102" {
			l = time.UTC
		}
		if t, err := time.ParseInLocation(layout, value, l); err == nil {
			return t.UnixMilli(), allDay || layout == "20060102"
		}
	}
	return 0, false
}

// countedEvents are the feed's events of the coming 30 days, one per UID: a repeating event counts
// by its first instance there, and an instance the feed replaced or cancelled is left out.
func countedEvents(events []icsEvent, now time.Time) []icsEvent {
	type instance struct {
		uid   string
		start int64
	}
	replaced := map[instance]bool{}
	for _, e := range events {
		if e.recurrence != 0 {
			replaced[instance{e.UID, e.recurrence}] = true
		}
	}
	from, to := now.Add(-24*time.Hour).UnixMilli(), now.Add(icsAhead).UnixMilli()
	var out []icsEvent
	at := map[string]int{}
	for _, e := range events {
		if e.cancelled || e.Start < from || e.Start > to || e.recurrence == 0 && replaced[instance{e.UID, e.Start}] {
			continue
		}
		i, ok := at[e.UID]
		switch {
		case !ok:
			at[e.UID] = len(out)
			out = append(out, e)
		case e.Start < out[i].Start:
			out[i] = e
		}
	}
	return out
}

// storeFeed replaces what a feed gave: one observation per event of the coming 30 days, an
// event_at claim on its event entity, and attends claims for attendees who are known identities.
func (g *Graph) storeFeed(ctx context.Context, feedURL, host string, events []icsEvent) (int, error) {
	db, err := g.conn(true)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = deleteFeedObservations(ctx, tx, feedURL); err != nil {
		return 0, err
	}
	now := g.now()
	n := 0
	for _, e := range countedEvents(events, now) {
		obsID, _, err := addObservation(ctx, tx, &Observation{Source: SourceICS, SourceRef: "ics:" + feedURL + "#" + e.UID, PointerURL: e.URL,
			ObservedTS: now.UnixMilli(), Extractor: icsExtractor, ExtractorVersion: icsExtractorVer, Raw: e})
		if err != nil {
			return n, err
		}
		ev, err := ensureEntity(ctx, tx, EntityEvent, "ics:"+e.UID, e.Title)
		if err != nil {
			return n, err
		}
		v := map[string]any{"title": e.Title, "start": e.Start, "host": host}
		if e.End > 0 {
			v["end"] = e.End
		}
		if e.AllDay {
			v["all_day"] = true
		}
		if e.Location != "" {
			v["location"] = e.Location
		}
		if e.URL != "" {
			v["url"] = e.URL
		}
		if _, err = insertClaim(ctx, tx, ev, newClaim{Predicate: PredEventAt, Value: v, Method: MethodStated, Confidence: 1}, obsID, now.UnixMilli()); err != nil {
			return n, err
		}
		for _, addr := range e.Attendees {
			anchor, err := g.calendarAttendeeAnchor(ctx, addr)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return n, err
			}
			subj, err := ensureEntity(ctx, tx, EntityIdentity, anchor, "")
			if err != nil {
				return n, err
			}
			if _, err = insertClaim(ctx, tx, subj, newClaim{Predicate: PredAttends, Object: ev,
				Value: map[string]any{"event": e.Title}, Method: MethodStated, Confidence: 1}, obsID, now.UnixMilli()); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, tx.Commit()
}

// calendarAttendeeAnchor resolves an address already saved for a single person, preferring that
// person's email identity when available. A shared address or an unknown attendee adds no claim.
func (g *Graph) calendarAttendeeAnchor(ctx context.Context, address string) (string, error) {
	var anchor string
	err := g.main.QueryRowContext(ctx, `WITH matches AS (
		SELECT id, network, native_id FROM most_identity WHERE network = 'email' AND native_id = ?
		UNION
		SELECT i.id, i.network, i.native_id FROM most_identity_key k
		JOIN most_identity i ON i.id = k.identity_id
		WHERE k.type = 'email' AND k.value = ? AND i.network IN ('androidcontacts','maccontacts','qrcontacts')
	)
	SELECT COALESCE(MIN(CASE WHEN m.network = 'email' THEN m.network || '/' || m.native_id END),
		MIN(m.network || '/' || m.native_id))
	FROM matches m JOIN most_person_identity pi ON pi.identity_id = m.id
	HAVING COUNT(DISTINCT pi.person_id) = 1`, address, address).Scan(&anchor)
	return anchor, err
}

// goingByTitle maps a folded event title to the identities (and the user, as SelfAnchor) with an
// attends claim from email or a feed.
func (g *Graph) goingByTitle(ctx context.Context) (map[string][]string, error) {
	claims, err := g.activeClaims(ctx, []string{PredAttends}, nil)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, c := range g.ofSourcesOn(ctx, claims) {
		k := geo.Fold(c.str("event"))
		if k != "" {
			out[k] = append(out[k], c.subject)
		}
	}
	return out, nil
}

// feedEventCards are the coming week's feed events that the user or a shown person attends.
func (g *Graph) feedEventCards(ctx context.Context, day0 time.Time, hidden map[string]bool) ([]Card, error) {
	if !g.SourceOn(ctx, SourceICS) {
		return nil, nil
	}
	db, err := g.conn(true)
	if err != nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT e.key, c.value FROM g_claim c JOIN g_entity e ON e.id = c.subject
		WHERE c.predicate = ? AND c.status = 'active' ORDER BY c.id`, PredEventAt)
	if err != nil {
		return nil, err
	}
	type fe struct {
		key string
		v   map[string]any
	}
	var evs []fe
	listed := map[string]bool{} // an event in two feeds is one entity with a claim from each
	for rows.Next() {
		var k, raw string
		if err = rows.Scan(&k, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if listed[k] {
			continue
		}
		listed[k] = true
		var v map[string]any
		_ = json.Unmarshal([]byte(raw), &v)
		evs = append(evs, fe{k, v})
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(evs) == 0 {
		return nil, nil
	}
	going, err := g.goingByTitle(ctx)
	if err != nil {
		return nil, err
	}
	// Attendees by event entity.
	arows, err := db.QueryContext(ctx, `SELECT o.key, s.key FROM g_claim c JOIN g_entity s ON s.id = c.subject JOIN g_entity o ON o.id = c.object
		WHERE c.predicate = ? AND c.status = 'active'`, PredAttends)
	if err != nil {
		return nil, err
	}
	byEvent := map[string][]string{}
	for arows.Next() {
		var ev, who string
		if err = arows.Scan(&ev, &who); err != nil {
			arows.Close()
			return nil, err
		}
		byEvent[ev] = append(byEvent[ev], who)
	}
	arows.Close()
	if err = arows.Err(); err != nil {
		return nil, err
	}
	end := day0.AddDate(0, 0, Days+1).UnixMilli()
	var out []Card
	for _, e := range evs {
		c := &claim{value: e.v}
		start := int64(0)
		if f, ok := e.v["start"].(float64); ok {
			start = int64(f)
		}
		allDay, _ := e.v["all_day"].(bool)
		if allDay {
			// An all-day event names a calendar date, kept as that date's midnight in UTC: it is
			// the same date here, whatever the zone.
			d := time.UnixMilli(start).UTC()
			start = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, day0.Location()).UnixMilli()
		}
		if start < day0.UnixMilli() || start >= end {
			continue
		}
		title := c.str("title")
		anchors := append(append([]string{}, byEvent[e.key]...), going[geo.Fold(title)]...)
		selfGoing := false
		var real []string
		for _, a := range anchors {
			if a == SelfAnchor {
				selfGoing = true
			} else {
				real = append(real, a)
			}
		}
		pids := g.personsOfAnchors(ctx, dedupe(real))
		ps, err := g.loadPeople(ctx, pids, nil)
		if err != nil {
			return nil, err
		}
		var people []Person
		for _, id := range pids {
			if p := ps.byID[id]; p.shown(hidden) {
				people = append(people, *p)
			}
		}
		if len(people) == 0 && !selfGoing {
			continue
		}
		sort.SliceStable(people, func(i, j int) bool { return people[i].Name < people[j].Name })
		loc := day0.Location()
		when := "All day"
		if !allDay {
			when = time.UnixMilli(start).In(loc).Format("15:04")
		}
		line := when
		switch {
		case len(people) == 1:
			line += " · " + people[0].Name + " is going"
		case len(people) > 1:
			line += " · " + names(people) + " are going"
		}
		if selfGoing {
			line += " · you're registered"
		}
		card := Card{Key: KindEvent + ":" + e.key, Kind: KindEvent, Day: time.UnixMilli(start).In(loc).Format(time.DateOnly), TS: start,
			People: people, Title: title, Line: line, Detail: c.str("location"), Source: "From your calendar feed " + c.str("host"),
			Why: []Evidence{{Source: SourceICS, Label: "Calendar feed " + c.str("host")}}, Actions: []string{"dismiss"}, PointerURL: c.str("url")}
		if card.PointerURL != "" {
			card.Actions = []string{"pointer", "dismiss"}
		}
		if len(people) > 0 {
			card.Person = &people[0]
		}
		out = append(out, card)
	}
	return out, nil
}
