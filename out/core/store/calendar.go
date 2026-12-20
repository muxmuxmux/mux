package store

import (
	"context"
	"database/sql"
)

// Store helpers for calendar events (calendar-meetings.md): an event conversation holds one event
// series, and each instance is an item whose ts is its start.

// ConversationKindEvent is the conversation kind of one calendar event series.
const ConversationKindEvent = "event"

// ClearItemIdentities removes every participant link of an item (an event whose attendees changed).
func (s *Store) ClearItemIdentities(ctx context.Context, itemID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM most_item_identity WHERE item_id = ?`, itemID)
	return err
}

// SetItemTS moves an item to another time (an event instance whose start changed in place).
func (s *Store) SetItemTS(ctx context.Context, itemID, ts int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE most_item SET ts = ? WHERE id = ?`, ts, itemID)
	return err
}

// AccountItemRef is an item's ID, native ID and conversation, for reconciling a source's window.
type AccountItemRef struct {
	ID             int64
	NativeID       string
	ConversationID int64
}

// AccountItemsBetween lists the timeline items of an account whose ts is in [from, to).
func (s *Store) AccountItemsBetween(ctx context.Context, accountID string, from, to int64) ([]AccountItemRef, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, native_id, conversation_id FROM most_item
		WHERE account_id = ? AND relation_type = '' AND ts >= ? AND ts < ?`, accountID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountItemRef
	for rows.Next() {
		var r AccountItemRef
		if err = rows.Scan(&r.ID, &r.NativeID, &r.ConversationID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ConversationNativeIDsOfAccount lists an account's conversations by native ID.
func (s *Store) ConversationNativeIDsOfAccount(ctx context.Context, accountID string) (map[string]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, native_id FROM most_conversation WHERE account_id = ?`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var native string
		if err = rows.Scan(&id, &native); err != nil {
			return nil, err
		}
		out[native] = id
	}
	return out, rows.Err()
}

// DeleteEmptyConversations removes an account's conversations that have no timeline items left.
func (s *Store) DeleteEmptyConversations(ctx context.Context, accountID string) (int, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM most_conversation WHERE account_id = ? AND NOT EXISTS (
		SELECT 1 FROM most_item it WHERE it.conversation_id = most_conversation.id AND it.relation_type = '')`, accountID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.conversationChanged(0)
	}
	return int(n), nil
}

// Calendar occurrences retain their scheduled start in it.ts. The only activity for an all-day
// occurrence is the local midnight normalized by its source.
const eventAllDay = `json_extract(it.payload, '$.all_day')`
const eventDayStart = `COALESCE(json_extract(it.payload, '$.surface_at'), it.ts)`
const eventAlerts = ` FROM json_each(it.payload, '$.reminders') r WHERE r.type = 'integer' AND r.value >= 0`
const eventAlertAt = `(it.ts - 60000 * r.value)`

// eventActivityAt returns the last reached scheduled activity, or NULL before the event surfaces.
// clock is a SQL expression for the wall time, using the same value throughout the read or update.
func eventActivityAt(clock string) string {
	return `(CASE WHEN ` + eventAllDay + ` THEN CASE WHEN ` + eventDayStart + ` <= ` + clock + ` THEN ` + eventDayStart + ` END
		WHEN it.ts <= ` + clock + ` THEN it.ts
		ELSE (SELECT MAX(` + eventAlertAt + `)` + eventAlerts + ` AND ` + eventAlertAt + ` <= ` + clock + `) END)`
}

// CalendarOccurrenceRef identifies one saved timeline occurrence independently of activity order.
type CalendarOccurrenceRef struct {
	ConversationID int64 `json:"conversation_id"`
	ItemID         int64 `json:"item_id"`
	Start          int64 `json:"start"`
}

// ScopedSurfacedCalendarItem verifies the exact non-archived calendar item visible in a profile.
func (s *Store) ScopedSurfacedCalendarItem(ctx context.Context, profile string, ref CalendarOccurrenceRef, at int64) (*Item, error) {
	if ref.ConversationID <= 0 || ref.ItemID <= 0 {
		return nil, nil
	}
	series, err := s.ConversationLite(ctx, ref.ConversationID)
	if err != nil || series == nil || series.Kind != ConversationKindEvent || series.ArchiveReadOnly {
		return nil, err
	}
	membership, err := s.LoadMembership(ctx)
	if err != nil || !membership.In(series, profile) {
		return nil, err
	}
	item, err := s.SurfacedCalendarItem(ctx, ref.ConversationID, ref.ItemID, ref.Start, at)
	if err != nil || item == nil || item.AccountID != series.AccountID {
		return nil, err
	}
	return item, nil
}

// SurfacedCalendarItem opens the exact occurrence already shown in a timeline. Its
// scheduled start identifies the occurrence even when an alert changes its timeline position.
func (s *Store) SurfacedCalendarItem(ctx context.Context, conversationID, itemID, start, at int64) (*Item, error) {
	items, err := s.timelineItems(ctx, "it.conversation_id = ? AND it.id = ? AND it.ts = ? AND it.kind = 'event'",
		[]any{conversationID, itemID, start}, TimelineQuery{Limit: 1, activityNow: at})
	if err != nil || len(items) == 0 || items[0].Redacted {
		return nil, err
	}
	return items[0], nil
}

// EventSurfacedSQL tests whether a stored item may appear in messaging and search. It binds now.
const EventSurfacedSQL = `(it.kind <> 'event' OR (CASE WHEN ` + eventAllDay + ` THEN ` + eventDayStart + `
	ELSE it.ts - 60000 * COALESCE((SELECT MAX(r.value)` + eventAlerts + `), 0) END) <= ?)`

// eventConversationActivity reduces one event series to the latest activity of its occurrences.
func eventConversationActivity(clock string) string {
	return `COALESCE((SELECT MAX(` + eventActivityAt(clock) + `) FROM most_item it
		WHERE it.conversation_id = most_conversation.id AND it.kind = 'event' AND it.relation_type = ''), 0)`
}

// RefreshEventActivity updates the event conversation's Hub position from the wall clock.
func (s *Store) RefreshEventActivity(ctx context.Context, now int64) (int, error) {
	latest := eventConversationActivity("?1")
	res, err := s.DB.ExecContext(ctx, `UPDATE most_conversation SET last_activity_ts = `+latest+`
		WHERE kind = ? AND last_activity_ts <> `+latest, now, ConversationKindEvent)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// NextEventSurface returns the next due activity. A reached but unapplied activity is due now,
// including on restart or a wall-clock change while the app was asleep.
func (s *Store) NextEventSurface(ctx context.Context, now int64) (int64, error) {
	next := `CASE WHEN ` + eventAllDay + ` THEN CASE WHEN ` + eventDayStart + ` > ?1 THEN ` + eventDayStart + ` END
		WHEN it.ts > ?1 THEN COALESCE((SELECT MIN(` + eventAlertAt + `)` + eventAlerts + ` AND ` + eventAlertAt + ` > ?1), it.ts) END`
	var ts sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT MIN(due) FROM (
		SELECT CASE WHEN COALESCE(MAX(`+eventActivityAt("?1")+`), 0) <> c.last_activity_ts THEN ?1
			ELSE MIN(`+next+`) END AS due
		FROM most_conversation c JOIN most_item it ON it.conversation_id = c.id
		WHERE c.kind = ? AND it.kind = 'event' AND it.relation_type = '' GROUP BY c.id)`, now, ConversationKindEvent).Scan(&ts)
	if err != nil {
		return 0, err
	}
	return ts.Int64, nil
}

// EventEntry is one event instance with its conversation's thread, for the Agenda and Upcoming.
type EventEntry struct {
	Item           *Item  `json:"item"`
	Title          string `json:"title"`
	ThreadKind     string `json:"thread_kind"`
	ThreadPersonID *int64 `json:"thread_person_id,omitempty"`
}

// EventsBetween lists event instances that start in [from, to), oldest first. A negative limit
// returns all entries in the requested window.
func (s *Store) EventsBetween(ctx context.Context, from, to int64, limit int) ([]*EventEntry, error) {
	if limit == 0 {
		limit = 500
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+itemBaseCols+`, c.title, c.thread_kind, c.thread_person_id
		FROM most_conversation c CROSS JOIN most_item it ON it.conversation_id = c.id
		LEFT JOIN most_identity si ON si.id = it.sender_identity_id
		WHERE c.kind = ? AND it.relation_type = '' AND it.ts >= ? AND it.ts < ?
		ORDER BY it.ts, it.id LIMIT ?`, ConversationKindEvent, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*EventEntry
	for rows.Next() {
		var it Item
		var e EventEntry
		var sender, person sql.NullInt64
		var payload string
		if err = rows.Scan(&it.ID, &it.AccountID, &it.ConversationID, &it.Kind, &it.NativeID, &it.EventType, &sender,
			&it.SenderName, &it.SenderMXID, &it.FromMe, &it.TS, &it.Summary, &payload, &it.BlobRef,
			&it.RelatesTo, &it.RelationType, &it.SendStatus, &it.SendError, &e.Title, &e.ThreadKind, &person); err != nil {
			return nil, err
		}
		if sender.Valid {
			it.SenderIdentityID = &sender.Int64
		}
		if person.Valid {
			e.ThreadPersonID = &person.Int64
		}
		it.Payload = []byte(payload)
		e.Item = &it
		out = append(out, &e)
	}
	return out, rows.Err()
}

// CalendarOccurrenceItemID resolves the saved item for an exact provider occurrence.
func (s *Store) CalendarOccurrenceItemID(ctx context.Context, accountID, calendarID, eventID string, start int64) (int64, error) {
	var itemID int64
	err := s.DB.QueryRowContext(ctx, `SELECT CASE WHEN COUNT(*) = 1 THEN MIN(id) ELSE 0 END
		FROM most_item WHERE account_id = ? AND ts = ? AND kind = 'event' AND relation_type = ''
		AND json_extract(payload, '$.calendar_id') = ? AND json_extract(payload, '$.event_id') = ?`,
		accountID, start, calendarID, eventID).Scan(&itemID)
	return itemID, err
}

// ActivitySource is another item of an item's activity: an invitation email, or the same event
// from another calendar (dedup.md).
type ActivitySource struct {
	ItemID         int64  `json:"item_id"`
	Kind           string `json:"kind"`
	ConversationID int64  `json:"conversation_id"`
	AccountID      string `json:"account_id"`
	Network        string `json:"network"`
	Title          string `json:"title"`
}

// ActivitySources lists the other items of an item's activity.
func (s *Store) ActivitySources(ctx context.Context, itemID int64) ([]ActivitySource, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT o.id, o.kind, o.conversation_id, o.account_id, COALESCE(a.network, ''), c.title
		FROM most_item it
		JOIN most_item o ON o.activity_id = it.activity_id AND o.id <> it.id
		JOIN most_conversation c ON c.id = o.conversation_id
		LEFT JOIN most_account a ON a.id = o.account_id
		WHERE it.id = ? AND it.activity_id IS NOT NULL ORDER BY o.ts, o.id LIMIT 20`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ActivitySource{}
	for rows.Next() {
		var a ActivitySource
		if err = rows.Scan(&a.ItemID, &a.Kind, &a.ConversationID, &a.AccountID, &a.Network, &a.Title); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// EnableCalendarReminders enables the global setting and clears Off overrides for shown calendars.
func (s *Store) EnableCalendarReminders(ctx context.Context, scope string, calendarIDs []string, watermark string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = setPref(ctx, tx, scope, "reminded_until", watermark); err != nil {
		return err
	}
	if err = setPref(ctx, tx, scope, "reminders", "on"); err != nil {
		return err
	}
	for _, id := range calendarIDs {
		if _, err = tx.ExecContext(ctx, `DELETE FROM most_pref WHERE scope = ? AND key = ? AND value = 'off'`,
			scope, "notify/"+id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
