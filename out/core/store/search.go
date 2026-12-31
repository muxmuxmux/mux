package store

import (
	"context"
	"encoding/json"
	"strings"
)

// SearchPersonIDs returns full-text name candidates. Callers apply person visibility and scope.
func (s *Store) SearchPersonIDs(ctx context.Context, query string, limit int) ([]int64, error) {
	if limit <= 0 {
		limit = 50
	}
	match := s.ftsMatch(query)
	if match == "" {
		return nil, nil
	}
	// +rank keeps FTS5's rank values and lets SQLite sort only the filtered person rows.
	order := `+rank`
	if !s.fts5 {
		order = `rowid DESC`
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT ref FROM most_fts
		WHERE most_fts MATCH ? AND kind = 'person' ORDER BY `+order+` LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Hub search's message candidates (views.md "Hub search"): full-text matches over item summaries
// and voice-note transcripts, each with its content type, narrowed by type and scope in SQL. The
// API reranks them in memory.

// Content types a hub search can be narrowed to (views.md "Search and filters").
const (
	TypeMessage  = "message"
	TypeMedia    = "media" // Compatibility filter for clients that request both.
	TypePhoto    = "photo"
	TypeVideo    = "video"
	TypeFile     = "file"
	TypeAudio    = "audio"
	TypeLocation = "location"
	TypeLink     = "link"
	TypeEvent    = "event"
	TypeCall     = "call"
)

// ContentTypes are the types the hub's type chips offer.
var ContentTypes = []string{TypePhoto, TypeVideo, TypeFile, TypeAudio, TypeLocation, TypeLink, TypeEvent, TypeCall}

// msgTypeSQL is a message item's Matrix msgtype, NULL for anything else.
const msgTypeSQL = `(CASE WHEN it.kind = 'message' AND json_valid(it.payload) THEN json_extract(it.payload, '$.msgtype') END)`

// ContentTypeSQL is an item's content type.
const ContentTypeSQL = `(CASE
	WHEN it.kind = 'call' THEN 'call'
	WHEN it.kind = 'event' THEN 'event'
	WHEN ` + msgTypeSQL + ` = 'm.image' THEN 'photo'
	WHEN ` + msgTypeSQL + ` = 'm.video' THEN 'video'
	WHEN ` + msgTypeSQL + ` = 'm.audio' THEN 'audio'
	WHEN ` + msgTypeSQL + ` = 'm.location' THEN 'location'
	WHEN ` + msgTypeSQL + ` = 'm.file' THEN 'file'
	WHEN it.kind = 'email' AND json_valid(it.payload) AND json_array_length(it.payload, '$.attachments') > 0 THEN 'file'
	WHEN it.kind = 'message' AND (it.summary LIKE '%http://%' OR it.summary LIKE '%https://%' OR it.summary LIKE '%www.%') THEN 'link'
	ELSE 'message' END)`

// ItemHit is one item a hub search matched.
type ItemHit struct {
	ItemID         int64
	ConversationID int64
	TS             int64
	Kind           string
	// Type is the content type (TypeMessage, TypePhoto…).
	Type string
	// Text is the matched text: the summary, or the transcript when Transcript is set.
	Text       string
	Transcript bool
	// ThreadPersonID is the conversation's person for a 1:1, else 0.
	ThreadPersonID int64
	ConvKind       string
	ConvTitle      string
	ConvLastTS     int64
}

// ItemSearch narrows SearchItems.
type ItemSearch struct {
	// Query is the typed text; empty lists the newest items of Types.
	Query string
	// Types keeps only items of these content types; empty keeps every type.
	Types []string
	// Convs keeps only items of these conversations, when not nil.
	Convs map[int64]bool
	// Best and Newest are how many matches to take by full-text rank and by time.
	Best, Newest int
}

// SearchItems returns the items matching a hub search: the best matches by full-text rank and the
// newest ones, without duplicates. Calendar events that have not surfaced are left out.
func (s *Store) SearchItems(ctx context.Context, q ItemSearch) ([]*ItemHit, error) {
	match := s.ftsMatch(q.Query)
	q.Types = expandSearchTypes(q.Types)
	if match == "" && len(q.Types) == 0 {
		return []*ItemHit{}, nil
	}
	where := []string{EventSurfacedSQL, searchableItemSQL, `c.kind <> 'story_feed'`}
	args := []any{now()}
	if len(q.Types) > 0 {
		where = append(where, ContentTypeSQL+` IN (`+placeholders(len(q.Types))+`)`)
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	if q.Convs != nil {
		ids := make([]int64, 0, len(q.Convs))
		for id := range q.Convs {
			ids = append(ids, id)
		}
		raw, _ := json.Marshal(ids)
		where = append(where, `it.conversation_id IN (SELECT value FROM json_each(?))`)
		args = append(args, string(raw))
	}
	cols := `f.ref, f.src, f.text, it.conversation_id, it.ts, it.kind, ` + ContentTypeSQL + `,
		COALESCE(c.thread_person_id, 0), c.kind, c.title, c.last_activity_ts`
	var queries []string
	var argSets [][]any
	if match == "" {
		from := `(SELECT it.id AS ref, 'item' AS src, it.summary AS text FROM most_item it
			WHERE it.relation_type = '' AND it.kind IN ('message', 'email', 'call', 'event')) f`
		queries = append(queries, `SELECT `+cols+` FROM `+from+` JOIN most_item it ON it.id = f.ref
			JOIN most_conversation c ON c.id = it.conversation_id WHERE `+strings.Join(where, ` AND `)+`
			ORDER BY it.ts DESC, it.id DESC LIMIT ?`)
		argSets = append(argSets, append(append([]any(nil), args...), max(q.Best+q.Newest, 1)))
	} else {
		rk := `rank`
		if !s.fts5 {
			rk = `-rowid`
		}
		from := `(SELECT ref, kind AS src, text, ` + rk + ` AS rk FROM most_fts WHERE most_fts MATCH ? AND kind IN ('item', 'transcript')) f`
		base := `SELECT ` + cols + ` FROM ` + from + ` JOIN most_item it ON it.id = f.ref
			JOIN most_conversation c ON c.id = it.conversation_id WHERE ` + strings.Join(where, ` AND `)
		full := append([]any{match}, args...)
		if q.Best > 0 {
			queries = append(queries, base+` ORDER BY f.rk LIMIT ?`)
			argSets = append(argSets, append(append([]any(nil), full...), q.Best))
		}
		if q.Newest > 0 {
			queries = append(queries, base+` ORDER BY it.ts DESC, it.id DESC LIMIT ?`)
			argSets = append(argSets, append(append([]any(nil), full...), q.Newest))
		}
	}
	out := []*ItemHit{}
	seen := map[[2]any]bool{}
	for i, qs := range queries {
		rows, err := s.queryer().QueryContext(ctx, qs, argSets[i]...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var h ItemHit
			var src string
			if err = rows.Scan(&h.ItemID, &src, &h.Text, &h.ConversationID, &h.TS, &h.Kind, &h.Type,
				&h.ThreadPersonID, &h.ConvKind, &h.ConvTitle, &h.ConvLastTS); err != nil {
				rows.Close()
				return nil, err
			}
			h.Transcript = src == "transcript"
			k := [2]any{h.ItemID, src}
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, &h)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ConversationMessageCounts counts up to limit timeline items per conversation, for closeness.
func (s *Store) ConversationMessageCounts(ctx context.Context, convs []int64, limit int) (map[int64]int, error) {
	return s.searchMessageCounts(ctx, convs, limit, `FROM most_item it
		WHERE it.conversation_id = requested.value AND it.relation_type = ''`)
}

// PersonMessageCounts counts up to limit items from each person's 1:1 conversations, for closeness.
func (s *Store) PersonMessageCounts(ctx context.Context, persons []int64, limit int) (map[int64]int, error) {
	return s.searchMessageCounts(ctx, persons, limit, `FROM most_conversation c
		JOIN most_item it ON c.id = it.conversation_id
		WHERE c.thread_person_id = requested.value AND it.relation_type = ''`)
}

func (s *Store) searchMessageCounts(ctx context.Context, ids []int64, limit int, scope string) (map[int64]int, error) {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	raw, _ := json.Marshal(ids)
	rows, err := s.queryer().QueryContext(ctx, `SELECT requested.value,
		(SELECT COUNT(*) FROM (SELECT 1 `+scope+` LIMIT ?2))
		FROM json_each(?1) requested`, string(raw), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err = rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// SearchResultItems hydrates a page of ranked items without one statement per hit. A source
// redacted or removed between the candidate query and hydration cannot publish its old snippet.
func (s *Store) SearchResultItems(ctx context.Context, ids []int64) (map[int64]*Item, error) {
	out := map[int64]*Item{}
	if len(ids) == 0 {
		return out, nil
	}
	raw, _ := json.Marshal(ids)
	clock := now()
	rows, err := s.queryer().QueryContext(ctx, `SELECT `+itemCols+`, COALESCE(`+timelineActivitySQL+`, it.ts)`+
		itemFrom+` WHERE it.id IN (SELECT value FROM json_each(?)) AND `+searchableItemSQL+
		` AND NOT EXISTS (SELECT 1 FROM most_conversation c WHERE c.id = it.conversation_id AND c.kind = 'story_feed')`, clock, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanItemActivity(rows, true)
		if err != nil {
			return nil, err
		}
		out[item.ID] = item
	}
	return out, rows.Err()
}

// PersonName is a person's name, for hub search's in-memory name matching.
type PersonName struct {
	ID   int64
	Name string
}

// SavedContactName is the local row shown before Hub search loads identities and chat details.
type SavedContactName struct {
	ID           int64
	Name, Avatar string
}

func (s *Store) SearchSavedContactNames(ctx context.Context, query string, personScope map[int64]bool, limit int) ([]SavedContactName, error) {
	match := s.ftsMatch(query)
	if match == "" || limit <= 0 {
		return nil, nil
	}
	where := ""
	args := []any{match}
	if personScope != nil {
		ids := make([]int64, 0, len(personScope))
		for id := range personScope {
			ids = append(ids, id)
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		where = ` AND p.id IN (SELECT value FROM json_each(?))`
		args = append(args, string(raw))
	}
	order := `+rank`
	if !s.fts5 {
		order = `most_fts.rowid DESC`
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT p.id, p.display_name, p.avatar
		FROM most_fts JOIN most_person p ON p.id = most_fts.ref
		WHERE most_fts MATCH ? AND most_fts.kind = 'person' AND p.is_self = 0
		AND NOT (`+ArchivePersonSupersededSQL+`)
		AND EXISTS (
			SELECT 1 FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE pi.person_id = p.id AND (i.network IN ('androidcontacts','maccontacts','qrcontacts') OR EXISTS (
				SELECT 1 FROM most_identity_source src WHERE src.identity_id = i.id
				AND (src.origin = 'card' OR src.origin = 'directory' AND src.relation IN ('address_book','contact')))))
		AND NOT EXISTS (
			SELECT 1 FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE pi.person_id = p.id AND i.network IN ('localsend','kdeconnect','bitchat','bonjour')
			AND i.display_name = p.display_name)`+where+` ORDER BY `+order+`, p.id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []SavedContactName
	for rows.Next() {
		var row SavedContactName
		if err := rows.Scan(&row.ID, &row.Name, &row.Avatar); err != nil {
			return nil, err
		}
		matches = append(matches, row)
	}
	return matches, rows.Err()
}

// SelfPersonIDs lists self person IDs, including any legacy rows pending recomputation.
func (s *Store) SelfPersonIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM most_person WHERE is_self = 1 ORDER BY id`)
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

// PersonNames lists every person but the user with at least one identity.
func (s *Store) PersonNames(ctx context.Context) ([]PersonName, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.display_name FROM most_person p
		WHERE p.is_self = 0 AND p.display_name <> '' AND EXISTS (SELECT 1 FROM most_person_identity x WHERE x.person_id = p.id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PersonName{}
	for rows.Next() {
		var p PersonName
		if err = rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GroupParticipantMatch is a candidate from the identity name index and an exact group roster.
type GroupParticipantMatch struct {
	ConversationID int64
	PersonID       int64
	Name           string
	Term           int
}

// GroupParticipantMatches looks up visible conversations through the indexed reverse roster
// membership. Callers supply the exact active-scope group conversation IDs.
func (s *Store) GroupParticipantMatches(ctx context.Context, conversationIDs []int64, terms []string) ([]GroupParticipantMatch, error) {
	if len(conversationIDs) == 0 || len(terms) == 0 {
		return nil, nil
	}
	queries := make([]string, len(terms))
	for i, term := range terms {
		queries[i] = s.ftsMatch(term)
		if queries[i] == "" {
			return nil, nil
		}
	}
	queryJSON, err := json.Marshal(queries)
	if err != nil {
		return nil, err
	}
	groupJSON, err := json.Marshal(conversationIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.queryer().QueryContext(ctx, `
		SELECT ci.conversation_id, COALESCE(p.id, 0), i.display_name, term.key
		FROM json_each(?) term
		CROSS JOIN most_identity_fts
		CROSS JOIN most_conversation_identity ci INDEXED BY most_conversation_identity_identity_idx
				ON ci.identity_id = most_identity_fts.rowid
		JOIN most_conversation c ON c.id = ci.conversation_id AND c.kind = 'group'
		JOIN most_account a ON a.id = c.account_id
		JOIN most_identity i ON i.id = ci.identity_id AND i.display_name <> ''
		LEFT JOIN most_person_identity pi ON pi.identity_id = i.id
		LEFT JOIN most_person p ON p.id = pi.person_id
		WHERE most_identity_fts MATCH term.value
			AND ci.conversation_id IN (SELECT value FROM json_each(?))
			AND COALESCE(p.is_self, 0) = 0 AND LOWER(i.native_id) <> LOWER(TRIM(a.remote_name))
			AND NOT EXISTS (SELECT 1 FROM most_self_identity self
				WHERE self.network = i.network AND self.native_id = i.native_id AND self.state = 'mine')
			AND NOT EXISTS (SELECT 1 FROM most_person_mark mark
				WHERE mark.network = i.network AND mark.native_id = i.native_id AND mark.mark IN ('hidden', 'blocked'))`,
		string(queryJSON), string(groupJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []GroupParticipantMatch
	for rows.Next() {
		var m GroupParticipantMatch
		if err = rows.Scan(&m.ConversationID, &m.PersonID, &m.Name, &m.Term); err != nil {
			return nil, err
		}
		matches = append(matches, m)
	}
	return matches, rows.Err()
}

// searchableItemSQL guards both indexed and filter-only searches.
const searchableItemSQL = `it.relation_type = '' AND NOT EXISTS (SELECT 1 FROM most_item d
	WHERE d.conversation_id = it.conversation_id AND d.relates_to = it.native_id
	AND d.relates_to <> '' AND d.relation_type = 'redaction'
	AND d.send_status IN ('', 'sent', 'delivered', 'read'))`

func expandSearchTypes(types []string) []string {
	var expanded []string
	for _, t := range types {
		if t == TypeMedia {
			expanded = append(expanded, TypePhoto, TypeVideo)
		} else {
			expanded = append(expanded, t)
		}
	}
	return expanded
}
