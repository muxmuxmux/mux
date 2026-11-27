package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

type PersonMultiSendOwner struct {
	ID        int64
	PersonID  int64
	ProfileID string
}

func (s *Store) CreatePersonMultiSend(ctx context.Context, owner PersonMultiSendOwner, reviewID, text string, lanes []*BroadcastRecipient) (int64, error) {
	return s.createBroadcast(ctx, text, lanes, 0, 0, reviewID, nil, &owner)
}

func (s *Store) PersonMultiSendByID(ctx context.Context, id int64) (*PersonMultiSendOwner, error) {
	return s.personMultiSend(ctx, "blast_id = ?", id)
}

func (s *Store) PersonMultiSendByReview(ctx context.Context, reviewID string) (*PersonMultiSendOwner, error) {
	return s.personMultiSend(ctx, "review_id = ?", reviewID)
}

func (s *Store) personMultiSend(ctx context.Context, where string, value any) (*PersonMultiSendOwner, error) {
	var owner PersonMultiSendOwner
	err := s.DB.QueryRowContext(ctx, `SELECT blast_id, person_id, profile_id
		FROM most_person_multi_send WHERE `+where, value).Scan(&owner.ID, &owner.PersonID, &owner.ProfileID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &owner, err
}

func (s *Store) RetryPersonMultiSendRecipient(ctx context.Context, dispatchID, recipientID int64) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient AS r
		SET status = 'queued', error = '', item_native_id = '', sent_ts = NULL, updated_ts = ?
		WHERE r.blast_id = ? AND r.id = ?
		AND EXISTS (SELECT 1 FROM most_person_multi_send WHERE blast_id = r.blast_id)
		AND `+personMultiSendDisplayableLane+`
		AND ((r.status = 'failed' AND r.item_native_id = '') OR (r.status = 'accepted' AND
			EXISTS (SELECT 1 FROM most_item it WHERE it.native_id = r.item_native_id AND it.send_status = 'failed'
				AND `+searchableItemSQL+`)))`,
		now(), dispatchID, recipientID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("only a definite delivery failure can be retried")
	}
	return nil
}

type PersonMultiSendRoute struct {
	ID             int64   `json:"id,omitempty"`
	ConversationID int64   `json:"conversation_id"`
	Network        string  `json:"network"`
	AccountID      string  `json:"account_id"`
	Label          string  `json:"label"`
	AccountLabel   string  `json:"account_label,omitempty"`
	Status         string  `json:"status,omitempty"`
	ItemStatus     string  `json:"item_status,omitempty"`
	Error          string  `json:"error,omitempty"`
	AttemptedTS    int64   `json:"attempted_ts,omitempty"`
	CanRetry       bool    `json:"can_retry,omitempty"`
	SourceItemIDs  []int64 `json:"source_item_ids,omitempty"`
}

type PersonMultiSend struct {
	ID     int64                  `json:"id"`
	Text   string                 `json:"text"`
	TS     int64                  `json:"ts"`
	Routes []PersonMultiSendRoute `json:"routes"`
}

// PersonMultiSendScope is the intersection of the profile's chats and accounts for the
// canonical person. It is deliberately stricter than a visible person row by itself.
func (s *Store) PersonMultiSendScope(ctx context.Context, personID int64, profileID string) (map[int64]bool, error) {
	if profileID == "" {
		return map[int64]bool{}, nil
	}
	membership, err := s.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	if profileID != EverythingProfile && membership.Profile(profileID) == nil {
		return map[int64]bool{}, nil
	}
	convs, err := s.liteConversations(ctx, `c.thread_kind = 'person' AND c.thread_person_id = ?`, personID)
	if err != nil {
		return nil, err
	}
	scope := map[int64]bool{}
	for _, c := range convs {
		accountProfiles := membership.accounts[c.AccountID]
		accountAllowed := profileID == EverythingProfile || (profileID == GlobalProfile && len(accountProfiles) == 0) ||
			slices.Contains(accountProfiles, profileID)
		if c.Network != "" && accountAllowed && membership.In(c, profileID) {
			scope[c.ID] = true
		}
	}
	return scope, nil
}

// A split, chat reassignment, or destination change invalidates aggregation as a whole.
// Each source item then appears normally wherever its own current conversation belongs.
const personMultiSendIntact = `NOT EXISTS (
	SELECT 1 FROM most_blast_recipient pr
	LEFT JOIN most_blast_route route ON route.recipient_id = pr.id
	LEFT JOIN most_conversation cv ON cv.id = pr.conversation_id
	LEFT JOIN most_account account ON account.id = cv.account_id
	WHERE pr.blast_id = pm.blast_id AND (
		cv.id IS NULL OR cv.thread_kind <> 'person' OR cv.thread_person_id IS NOT pm.person_id
		OR cv.kind <> 'dm' OR account.network IS NOT pr.network
		OR cv.account_id IS NOT route.account_id OR cv.native_id IS NOT route.conversation_native_id
		OR NOT EXISTS (
			SELECT 1 FROM most_conversation_identity ci JOIN most_person_identity pi ON pi.identity_id = ci.identity_id
			WHERE ci.conversation_id = cv.id AND ci.identity_id = CAST(pr.thread_key AS INTEGER)
				AND pi.person_id = pm.person_id AND (SELECT COUNT(*) FROM most_person_identity links
					WHERE links.identity_id = ci.identity_id) = 1
		)
	)
)`

func (s *Store) PersonMultiSendIntact(ctx context.Context, id int64) (bool, error) {
	var intact bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM most_person_multi_send pm
		WHERE pm.blast_id = ? AND `+personMultiSendIntact+`)`, id).Scan(&intact)
	return intact, err
}

func (s *Store) GetPersonMultiSend(ctx context.Context, owner PersonMultiSendOwner, q TimelineQuery) (*PersonMultiSend, error) {
	scope, err := s.PersonMultiSendScope(ctx, owner.PersonID, owner.ProfileID)
	if err != nil || len(scope) == 0 {
		return nil, err
	}
	intact, err := s.PersonMultiSendIntact(ctx, owner.ID)
	if err != nil || !intact {
		return nil, err
	}
	b, err := s.GetBroadcast(ctx, owner.ID)
	if err != nil || b == nil {
		return nil, err
	}
	return s.projectPersonMultiSend(ctx, b, scope, q)
}

type PersonMultiSendLocation struct {
	ID       int64 `json:"id"`
	CursorID int64 `json:"cursor_id"`
	TS       int64 `json:"ts"`
}

// LocatePersonMultiSend maps an exact visible source item to the parent the person timeline
// would show, independently of when the source attempt was made.
func (s *Store) LocatePersonMultiSend(ctx context.Context, personID int64, profileID string, itemID int64, q TimelineQuery) (*PersonMultiSendLocation, error) {
	owner := PersonMultiSendOwner{PersonID: personID, ProfileID: profileID}
	err := s.DB.QueryRowContext(ctx, `SELECT pm.blast_id FROM most_item it
		JOIN most_blast_attempt a ON a.item_native_id = it.native_id
		JOIN most_blast_recipient r ON r.id = a.recipient_id AND r.conversation_id = it.conversation_id
		JOIN most_blast_route route ON route.recipient_id = r.id AND route.account_id = it.account_id
		JOIN most_person_multi_send pm ON pm.blast_id = r.blast_id
		WHERE it.id = ? AND it.from_me = 1 AND pm.person_id = ? AND pm.profile_id = ?
		AND `+searchableItemSQL, itemID, personID, profileID).Scan(&owner.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := s.GetPersonMultiSend(ctx, owner, q)
	if err != nil || out == nil {
		return nil, err
	}
	if !slices.ContainsFunc(out.Routes, func(route PersonMultiSendRoute) bool {
		return slices.Contains(route.SourceItemIDs, itemID)
	}) {
		return nil, nil
	}
	return &PersonMultiSendLocation{ID: out.ID, CursorID: -out.ID, TS: out.TS}, nil
}

// A lane without any recorded submission can still be queued, failed before submission, or
// uncertain after interruption. With a linked attempt, deleting or losing all its source items
// removes the lane from history rather than reconstructing its text from the frozen send.
const personMultiSendDisplayableLane = `(
	(r.item_native_id = '' AND NOT EXISTS (SELECT 1 FROM most_blast_attempt a WHERE a.recipient_id = r.id))
	OR EXISTS (
		SELECT 1 FROM most_blast_attempt a
		JOIN most_blast_route source_route ON source_route.recipient_id = r.id
		JOIN most_item it ON it.native_id = a.item_native_id AND it.conversation_id = r.conversation_id
			AND it.account_id = source_route.account_id
		WHERE a.recipient_id = r.id AND ` + searchableItemSQL + `
	)
)`

func (s *Store) PersonMultiSendLaneDisplayable(ctx context.Context, id int64) (bool, error) {
	var displayable bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM most_blast_recipient r
		WHERE r.id = ? AND `+personMultiSendDisplayableLane+`)`, id).Scan(&displayable)
	return displayable, err
}

func (s *Store) projectPersonMultiSend(ctx context.Context, b *Broadcast, scope map[int64]bool, q TimelineQuery) (*PersonMultiSend, error) {
	out := &PersonMultiSend{ID: b.ID, TS: b.CreatedTS, Routes: []PersonMultiSendRoute{}}
	for _, lane := range b.Recipients {
		if !scope[lane.ConversationID] || (len(q.Networks) > 0 && !slices.Contains(q.Networks, lane.Network)) ||
			(len(q.AccountIDs) > 0 && !slices.Contains(q.AccountIDs, lane.FrozenAccountID)) {
			continue
		}
		route := PersonMultiSendRoute{ID: lane.ID, ConversationID: lane.ConversationID, Network: lane.Network, AccountID: lane.FrozenAccountID,
			Label: lane.Name, Status: lane.Status, ItemStatus: lane.ItemStatus, Error: lane.Error, AttemptedTS: lane.SentTS}
		rows, err := s.DB.QueryContext(ctx, `SELECT it.id, it.native_id FROM most_blast_recipient r
			LEFT JOIN most_blast_attempt a ON a.recipient_id = r.id
			LEFT JOIN most_item it ON it.native_id = a.item_native_id AND it.conversation_id = ? AND it.account_id = ?
				AND `+searchableItemSQL+`
			WHERE r.id = ? AND ((a.recipient_id IS NULL AND r.item_native_id = '') OR it.id IS NOT NULL)
			ORDER BY it.id`, lane.ConversationID, lane.FrozenAccountID, lane.ID)
		if err != nil {
			return nil, err
		}
		displayable := false
		for rows.Next() {
			var itemID sql.NullInt64
			var nativeID sql.NullString
			if err := rows.Scan(&itemID, &nativeID); err != nil {
				rows.Close()
				return nil, err
			}
			displayable = true
			if itemID.Valid {
				route.SourceItemIDs = append(route.SourceItemIDs, itemID.Int64)
			}
			if lane.Status == "failed" && (lane.ItemNativeID == "" ||
				(nativeID.Valid && nativeID.String == lane.ItemNativeID && lane.ItemStatus == "failed")) {
				route.CanRetry = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if !displayable {
			continue
		}
		account, err := s.GetAccount(ctx, lane.FrozenAccountID)
		if err != nil {
			return nil, err
		}
		if account != nil {
			route.AccountLabel = account.RemoteName
			if route.AccountLabel == "" {
				route.AccountLabel = account.LoginID
			}
		}
		out.Routes = append(out.Routes, route)
	}
	if len(out.Routes) == 0 {
		return nil, nil
	}
	out.Text = b.BodyTemplate
	return out, nil
}

func (s *Store) ScopedPersonTimeline(ctx context.Context, personID int64, profileID string, q TimelineQuery) ([]*TimelineEntry, error) {
	scope, err := s.PersonMultiSendScope(ctx, personID, profileID)
	if err != nil {
		return nil, err
	}
	out := []*TimelineEntry{}
	if len(scope) == 0 {
		return out, nil
	}
	chatIDs := make([]int64, 0, len(scope))
	for id := range scope {
		chatIDs = append(chatIDs, id)
	}
	raw, err := json.Marshal(chatIDs)
	if err != nil {
		return nil, err
	}
	itemScope := `it.conversation_id IN (SELECT value FROM json_each(?))`
	args := []any{string(raw)}
	// Search indexes and jump-to-message keep native source messages. Normal browsing
	// collapses only attempts linked to an intact parent in this profile.
	project := !q.Search && strings.TrimSpace(q.Query) == "" && len(q.Types) == 0
	if project {
		itemScope += ` AND NOT EXISTS (
			SELECT 1 FROM most_blast_attempt a
			JOIN most_blast_recipient pr ON pr.id = a.recipient_id
			JOIN most_blast_route route ON route.recipient_id = pr.id
			JOIN most_person_multi_send pm ON pm.blast_id = pr.blast_id
			WHERE a.item_native_id = it.native_id AND pr.conversation_id = it.conversation_id
				AND route.account_id = it.account_id AND pm.person_id = ? AND pm.profile_id = ?
				AND ` + searchableItemSQL + ` AND ` + personMultiSendIntact + `
		)`
		args = append(args, personID, profileID)
	}
	items, err := s.timelineItems(ctx, itemScope, args, q)
	if err != nil {
		return nil, err
	}
	networks, err := s.accountNetworks(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		out = append(out, &TimelineEntry{Type: "item", TS: item.TS, Network: networks[item.AccountID], Item: item, CursorID: item.ID})
	}
	if !project {
		return out, nil
	}
	if q.Limit <= 0 {
		q.Limit = 50
	}
	ids, err := s.personMultiSendPage(ctx, personID, profileID, string(raw), q)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		b, err := s.GetBroadcast(ctx, id)
		if err != nil {
			return nil, err
		}
		if b == nil {
			continue
		}
		parent, err := s.projectPersonMultiSend(ctx, b, scope, q)
		if err != nil {
			return nil, err
		}
		if parent != nil {
			out = append(out, &TimelineEntry{Type: "multi_send", TS: parent.TS, MultiSend: parent, CursorID: -parent.ID})
		}
	}
	slices.SortFunc(out, func(a, b *TimelineEntry) int {
		if order := cmp.Compare(a.TS, b.TS); order != 0 {
			return order
		}
		return cmp.Compare(a.CursorID, b.CursorID)
	})
	if len(out) > q.Limit {
		if q.AfterTS > 0 {
			out = out[:q.Limit]
		} else {
			out = out[len(out)-q.Limit:]
		}
	}
	return out, nil
}

func (s *Store) personMultiSendPage(ctx context.Context, personID int64, profileID, chatIDs string, q TimelineQuery) ([]int64, error) {
	query := `SELECT pm.blast_id FROM most_person_multi_send pm JOIN most_blast b ON b.id = pm.blast_id
		WHERE pm.person_id = ? AND pm.profile_id = ? AND ` + personMultiSendIntact + `
		AND EXISTS (SELECT 1 FROM most_blast_recipient r JOIN most_blast_route route ON route.recipient_id = r.id
			WHERE r.blast_id = pm.blast_id AND r.conversation_id IN (SELECT value FROM json_each(?))
			AND ` + personMultiSendDisplayableLane
	args := []any{personID, profileID, chatIDs}
	for _, filter := range []struct {
		column string
		values []string
	}{{"r.network", q.Networks}, {"route.account_id", q.AccountIDs}} {
		if len(filter.values) > 0 {
			query += ` AND ` + filter.column + ` IN (` + placeholders(len(filter.values)) + `)`
			for _, v := range filter.values {
				args = append(args, v)
			}
		}
	}
	query += `)`
	switch {
	case q.AfterTS > 0:
		query += ` AND (b.created_ts, -b.id) >= (?, ?) ORDER BY b.created_ts ASC, b.id DESC`
		afterID := q.AfterID
		if afterID == 0 && !q.AfterIDSet {
			afterID = math.MinInt64
		}
		args = append(args, q.AfterTS, afterID)
	default:
		if q.BeforeTS > 0 && q.BeforeID != 0 {
			query += ` AND (b.created_ts, -b.id) < (?, ?)`
			args = append(args, q.BeforeTS, q.BeforeID)
		} else if q.BeforeTS > 0 {
			query += ` AND b.created_ts < ?`
			args = append(args, q.BeforeTS)
		}
		query += ` ORDER BY b.created_ts DESC, b.id ASC`
	}
	query += ` LIMIT ?`
	args = append(args, q.Limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
