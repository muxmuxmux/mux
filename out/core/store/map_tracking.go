package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	trk "most/core/tracking"
)

type MapTrackingQuery struct {
	Profile  string
	Past     bool
	MineOnly bool
	BeforeTS int64
	BeforeID int64
	ID       int64
}

type MapTrackingSource struct {
	ConversationID int64 `json:"conversation_id"`
	ItemID         int64 `json:"item_id"`
}

type MapTrackingPlace struct {
	trk.MapPlace
	Airport string
	Role    string
	Source  MapTrackingSource
}

type MapTrackingActivity struct {
	ID      int64
	Details trk.Details
	Start   int64
	End     int64
	Owned   bool
	Status  string
	Places  []MapTrackingPlace
	Source  MapTrackingSource
	Airbnb  bool
}

type MapTrackingPage struct {
	Activities []MapTrackingActivity
	NextTS     int64
	NextID     int64
}

const mapTrackingPageSize = 48
const mapTrackingRecent = 7 * 24 * time.Hour
const mapTrackingUpcoming = 90 * 24 * time.Hour

type mapTrackingRow struct {
	id   int64
	chat int64
	ts   int64
	kind string
}

// MapTrackingActivities projects the durable Tracking evidence in a single profile snapshot.
func (s *Store) MapTrackingActivities(ctx context.Context, q MapTrackingQuery, now time.Time) (MapTrackingPage, error) {
	var page MapTrackingPage
	view, done, err := s.readSnapshot(ctx)
	if err != nil {
		return page, err
	}
	defer done()
	prefs, err := view.Prefs(ctx, "tracking")
	if err != nil || prefs["enabled"] == "0" {
		return page, err
	}
	rows, err := view.mapTrackingRows(ctx, q, now)
	if err != nil || len(rows) == 0 {
		return page, err
	}
	membership, err := view.LoadMembership(ctx)
	if err != nil {
		return page, err
	}
	self, err := view.SelfEmailAddresses(ctx)
	if err != nil {
		return page, err
	}
	if len(rows) > mapTrackingPageSize {
		rows = rows[:mapTrackingPageSize]
		tail := rows[len(rows)-1]
		page.NextTS, page.NextID = tail.ts, tail.id
	}
	for _, row := range rows {
		activity, err := view.mapTrackingActivity(ctx, q, row, membership, self, now)
		if err != nil {
			return page, err
		}
		if activity != nil {
			page.Activities = append(page.Activities, *activity)
		}
	}
	return page, nil
}

func (s *Store) mapTrackingRows(ctx context.Context, q MapTrackingQuery, now time.Time) ([]mapTrackingRow, error) {
	oldest, latest := now.Add(-mapTrackingRecent).UnixMilli(), now.Add(mapTrackingUpcoming).UnixMilli()
	rows, err := s.queryer().QueryContext(ctx, `WITH candidates AS (
		SELECT t.id,t.conversation_id,t.kind,t.start_ts,
			COALESCE(NULLIF(t.done_ts,0),NULLIF(t.end_ts,0),NULLIF(t.start_ts,0),
				CASE WHEN t.kind='delivery' THEN
					(SELECT MAX(f.ts) FROM most_tracking_source f
						WHERE f.tracking_id=t.id AND f.authenticated=1 AND f.method IN ('rules','markup')) END,0) AS ts
		FROM most_tracking t JOIN most_conversation c ON c.id=t.conversation_id
		WHERE t.kind IN ('delivery','flight','ride','lodging') AND t.status<>'cancelled'
			AND c.account_id=? AND (?=0 OR t.id=?))
		SELECT id,conversation_id,kind,ts FROM candidates
		WHERE (CASE WHEN ? THEN ts>0 AND ts<? ELSE ts>=? AND COALESCE(NULLIF(start_ts,0),ts)<=? END)
			AND (?=0 OR ts<? OR ts=? AND id<?)
		ORDER BY ts DESC,id DESC LIMIT ?`, followupTrackingAccount, q.ID, q.ID,
		q.Past, oldest, oldest, latest, q.BeforeID, q.BeforeTS, q.BeforeTS, q.BeforeID, mapTrackingPageSize+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mapTrackingRow
	for rows.Next() {
		var row mapTrackingRow
		if err := rows.Scan(&row.id, &row.chat, &row.kind, &row.ts); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

type mapTrackingEvidence struct {
	trk.Evidence
	origin TrackingOrigin
}

func (s *Store) mapTrackingEvidence(ctx context.Context, row mapTrackingRow) ([]mapTrackingEvidence, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT f.ts,f.item_native_id,f.method,f.finding, CASE WHEN
		f.method IN ('rules','markup') THEN COALESCE(
			(SELECT p.payload FROM most_item p WHERE p.conversation_id=?1 AND p.account_id=?2 AND p.kind='tracking'
				AND p.event_type='most.tracking' AND p.relation_type='' AND p.native_id='trk/'||?3||'/'||f.item_native_id),
			(SELECT CASE WHEN COUNT(*)=1 THEN MIN(p.payload) END FROM most_item p
				WHERE p.conversation_id=?1 AND +p.account_id=?2 AND p.kind='tracking' AND p.event_type='most.tracking'
					AND p.relation_type='' AND CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_native_id') END=f.item_native_id)
		) END FROM most_tracking_source f
		WHERE f.tracking_id=? AND f.authenticated=1 AND f.method IN ('rules','markup','service','user')
		ORDER BY f.ts,f.item_native_id LIMIT ?`, row.chat, followupTrackingAccount, row.id, row.id, maxFollowupTrackingSources+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mapTrackingEvidence
	for rows.Next() {
		var entry mapTrackingEvidence
		var method, payload string
		var witness sql.NullString
		if err := rows.Scan(&entry.TS, &entry.SourceID, &method, &payload, &witness); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(payload), &entry.Finding) != nil || entry.Finding.Kind != row.kind || entry.Finding.Method != method {
			return nil, nil
		}
		if method == trk.MethodRules || method == trk.MethodMarkup {
			// Tracking can move the original witness from a merged row while preserving its
			// native ID. Its source pointer is required whenever an original contributes.
			if !witness.Valid || json.Unmarshal([]byte(witness.String), &entry.origin) != nil ||
				entry.origin.NativeID != entry.SourceID || entry.origin.ItemID <= 0 {
				return nil, nil
			}
		}
		out = append(out, entry)
	}
	if len(out) > maxFollowupTrackingSources {
		return nil, rows.Err()
	}
	return out, rows.Err()
}

func (s *Store) mapTrackingActivity(ctx context.Context, q MapTrackingQuery, row mapTrackingRow,
	members *Membership, self map[string]bool, now time.Time) (*MapTrackingActivity, error) {
	entries, err := s.mapTrackingEvidence(ctx, row)
	if err != nil || len(entries) == 0 {
		return nil, err
	}

	result := &MapTrackingActivity{ID: row.id}
	var evidence []trk.Evidence
	provenPlaces := map[string]MapTrackingPlace{}
	for _, entry := range entries {
		f := entry.Finding
		evidence = append(evidence, entry.Evidence)
		if entry.origin.ItemID == 0 {
			continue
		}
		source, err := s.exactFollowupTrackingSource(ctx, members, q.Profile, entry.origin)
		if err != nil || source == nil {
			return nil, err
		}
		result.Source = MapTrackingSource{ConversationID: source.ConversationID, ItemID: source.ItemID}
		if f.Map != nil && f.Map.ActorEmail != "" && !result.Owned {
			result.Owned = self[f.Map.ActorEmail]
			if !result.Owned {
				account, err := s.GetAccount(ctx, source.AccountID)
				if err != nil {
					return nil, err
				}
				result.Owned = account != nil && account.Kind == "email" &&
					strings.EqualFold(strings.TrimSpace(account.RemoteName), f.Map.ActorEmail)
			}
		}
		if f.Map != nil && f.Map.Airbnb {
			result.Airbnb = true
		}
		mapTrackingPlaces(provenPlaces, f, result.Source)
	}
	if result.Source.ItemID == 0 || q.MineOnly && !result.Owned || len(provenPlaces) == 0 {
		return nil, nil
	}
	result.Details = trk.Fold(evidence)
	if result.Details.Status == trk.StatusCancelled {
		return nil, nil
	}
	for _, role := range []string{"origin", "destination", "current", "stay"} {
		place, ok := provenPlaces[role]
		if !ok {
			continue
		}
		// A service can announce a changed airport. If the original no longer agrees with
		// the flight record, omit that endpoint until there is a matching original.
		if row.kind == trk.KindFlight {
			if role == "origin" && result.Details.From.Code != place.Airport ||
				role == "destination" && result.Details.To.Code != place.Airport {
				continue
			}
		}
		result.Places = append(result.Places, place)
	}
	if !result.setMapTrackingTime(row.ts, q.Past, now) {
		return nil, nil
	}
	return result, nil
}

func (a *MapTrackingActivity) setMapTrackingTime(fallback int64, past bool, now time.Time) bool {
	start, end := trk.Window(&a.Details)
	if a.Details.Kind == trk.KindDelivery && a.Details.DeliveredTS > 0 {
		start, end = a.Details.DeliveredTS, a.Details.DeliveredTS
	} else if start == 0 && a.Details.Kind == trk.KindDelivery {
		start, end = fallback, fallback
	}
	if start == 0 || start > now.Add(mapTrackingUpcoming).UnixMilli() {
		return false
	}
	end = max(start, end)
	switch {
	case end < now.Add(-mapTrackingRecent).UnixMilli():
		a.Status = "past"
	case end < now.UnixMilli():
		a.Status = "recent"
	default:
		a.Status = "upcoming"
	}
	if past != (a.Status == "past") {
		return false
	}
	a.Start, a.End = start, end
	return true
}

func mapTrackingPlaces(places map[string]MapTrackingPlace, f trk.Finding, source MapTrackingSource) {
	var e trk.MapEvidence
	if f.Map != nil {
		e = *f.Map
	}
	switch f.Kind {
	case trk.KindRide:
		if e.Origin == (trk.MapPlace{}) {
			e.Origin.Address = f.From.Name
		}
		if e.Destination == (trk.MapPlace{}) {
			e.Destination.Address = f.To.Name
		}
	case trk.KindLodging:
		if e.Stay == (trk.MapPlace{}) {
			e.Stay.Address = f.Address
		}
	}
	add := func(role string, place trk.MapPlace, airport string) {
		if place.Address != "" || place.Point != nil || airport != "" {
			prior := places[role]
			// A repeated address supplies no new point. Keep the original coordinate and
			// its source only when the later ride evidence names the same address.
			if f.Kind == trk.KindRide && (place.Point == nil || !place.Point.Valid()) &&
				prior.Point != nil && prior.Point.Valid() && airport == prior.Airport &&
				place.Address != "" && strings.EqualFold(strings.TrimSpace(place.Address), strings.TrimSpace(prior.Address)) {
				return
			}
			places[role] = MapTrackingPlace{MapPlace: place, Airport: airport, Role: role, Source: source}
		}
	}
	add("origin", e.Origin, f.From.Code)
	add("destination", e.Destination, f.To.Code)
	add("current", e.Checkpoint, "")
	add("stay", e.Stay, "")
}
