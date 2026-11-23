package people

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"most/core/store"
)

// IdentityInfo describes one identity for the person header and the merge screens.
type IdentityInfo struct {
	ID          int64    `json:"id"`
	Network     string   `json:"network"`
	NativeID    string   `json:"native_id"`
	DisplayName string   `json:"display_name"`
	Avatar      string   `json:"avatar,omitempty"`
	Phones      []string `json:"phones"`
	Emails      []string `json:"emails"`
	Source      string   `json:"source"`
}

// PersonSummary is a person with its identities.
type PersonSummary struct {
	ID             int64           `json:"id"`
	DisplayName    string          `json:"display_name"`
	Avatar         string          `json:"avatar,omitempty"`
	IsSelf         bool            `json:"is_self"`
	Networks       []string        `json:"networks"`
	Identities     []*IdentityInfo `json:"identities"`
	LastActivityTS int64           `json:"last_activity_ts"`
}

// loadSummaries returns every person (or only the given ones) with identities and keys.
func (e *Engine) loadSummaries(ctx context.Context, only []int64) (map[int64]*PersonSummary, error) {
	db := e.s.DB
	filter, args := "", []any{}
	if len(only) > 0 {
		filter = ` WHERE p.id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(only)), ",") + `)`
		for _, id := range only {
			args = append(args, id)
		}
	}
	rows, err := db.QueryContext(ctx, `
		SELECT p.id, p.display_name, p.avatar, p.is_self,
			COALESCE((SELECT MAX(c.last_activity_ts) FROM most_conversation c WHERE c.thread_person_id = p.id), 0)
		FROM most_person p`+filter, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]*PersonSummary{}
	for rows.Next() {
		p := &PersonSummary{Networks: []string{}, Identities: []*IdentityInfo{}}
		if err = rows.Scan(&p.ID, &p.DisplayName, &p.Avatar, &p.IsSelf, &p.LastActivityTS); err != nil {
			rows.Close()
			return nil, err
		}
		out[p.ID] = p
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, `
		SELECT pi.person_id, pi.source, i.id, i.network, i.native_id, i.display_name, i.avatar
		FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
		JOIN most_person p ON p.id = pi.person_id`+filter+`
		ORDER BY i.network, i.native_id`, args...)
	if err != nil {
		return nil, err
	}
	byIdent := map[int64]*IdentityInfo{}
	for rows.Next() {
		var pid int64
		ii := &IdentityInfo{Phones: []string{}, Emails: []string{}}
		if err = rows.Scan(&pid, &ii.Source, &ii.ID, &ii.Network, &ii.NativeID, &ii.DisplayName, &ii.Avatar); err != nil {
			rows.Close()
			return nil, err
		}
		p := out[pid]
		if p == nil {
			continue
		}
		p.Identities = append(p.Identities, ii)
		byIdent[ii.ID] = ii
		if !containsString(p.Networks, ii.Network) {
			p.Networks = append(p.Networks, ii.Network)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, `SELECT identity_id, type, value FROM most_identity_key ORDER BY type, value`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var typ, value string
		if err = rows.Scan(&id, &typ, &value); err != nil {
			return nil, err
		}
		ii := byIdent[id]
		if ii == nil {
			continue
		}
		switch typ {
		case "phone":
			ii.Phones = append(ii.Phones, value)
		case "email":
			ii.Emails = append(ii.Emails, value)
		}
	}
	return out, rows.Err()
}

// Summaries returns the given persons with their identities.
func (e *Engine) Summaries(ctx context.Context, ids []int64) (map[int64]*PersonSummary, error) {
	if len(ids) == 0 {
		return map[int64]*PersonSummary{}, nil
	}
	return e.loadSummaries(ctx, ids)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fold lowercases and strips accents, for search.
func fold(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(stripAccents(s)), func(r rune) bool {
		return unicode.IsSpace(r)
	}), " ")
}

func stripAccents(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	if out, _, err := transform.String(t, s); err == nil {
		return out
	}
	return s
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Search finds persons by name, phone, email or network handle across all networks (people.md),
// most recently active first.
func (e *Engine) Search(ctx context.Context, query string, limit int) ([]*PersonSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	all, err := e.loadSummaries(ctx, nil)
	if err != nil {
		return nil, err
	}
	q := fold(query)
	qDigits := digitsOf(query)
	var out []*PersonSummary
	for _, p := range all {
		if len(p.Identities) == 0 {
			continue
		}
		if q == "" || matches(p, q, qDigits) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivityTS != out[j].LastActivityTS {
			return out[i].LastActivityTS > out[j].LastActivityTS
		}
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func matches(p *PersonSummary, q, qDigits string) bool {
	if strings.Contains(fold(p.DisplayName), q) {
		return true
	}
	for _, ii := range p.Identities {
		if strings.Contains(fold(ii.DisplayName), q) || strings.Contains(strings.ToLower(ii.NativeID), q) {
			return true
		}
		for _, e := range ii.Emails {
			if strings.Contains(e, q) {
				return true
			}
		}
		if len(qDigits) >= 3 {
			for _, ph := range ii.Phones {
				if strings.Contains(digitsOf(ph), qDigits) {
					return true
				}
			}
		}
	}
	return false
}

// Channel is one of a person's 1:1 conversations, for the person view's reply picker.
type Channel struct {
	*store.Conversation
	LastSentTS int64 `json:"last_sent_ts"`
}

// PersonDetail is everything the person view's header needs.
type PersonDetail struct {
	*PersonSummary
	ThreadID string     `json:"thread_id"`
	Pinned   bool       `json:"pinned"`
	Channels []*Channel `json:"channels"`
	// ReplyConversationID is the channel last used 1:1 with the person (views.md).
	ReplyConversationID int64 `json:"reply_conversation_id,omitempty"`
}

// Person returns one person with identities, channels and view settings, or nil.
func (e *Engine) Person(ctx context.Context, personID int64) (*PersonDetail, error) {
	ps, err := e.loadSummaries(ctx, []int64{personID})
	if err != nil {
		return nil, err
	}
	p := ps[personID]
	if p == nil {
		return nil, nil
	}
	d := &PersonDetail{PersonSummary: p, ThreadID: store.PersonThreadID(personID), Channels: []*Channel{}}
	pins, err := e.s.PinnedThreads(ctx)
	if err != nil {
		return nil, err
	}
	_, d.Pinned = pins[d.ThreadID]
	convs, lastSent, err := e.s.PersonConversations(ctx, personID)
	if err != nil {
		return nil, err
	}
	var bestSent int64
	for _, c := range convs {
		d.Channels = append(d.Channels, &Channel{Conversation: c, LastSentTS: lastSent[c.ID]})
		if lastSent[c.ID] > bestSent {
			bestSent, d.ReplyConversationID = lastSent[c.ID], c.ID
		}
	}
	if d.ReplyConversationID == 0 && len(convs) > 0 {
		d.ReplyConversationID = convs[0].ID
	}
	return d, nil
}

// SuggestionView is a suggestion with its two persons, for the Suggestions screen.
type SuggestionView struct {
	ID      string           `json:"id"`
	Reason  string           `json:"reason"`
	Persons []*PersonSummary `json:"persons"`
}

// SuggestionViews returns the open suggestions with their persons.
func (e *Engine) SuggestionViews(ctx context.Context) ([]*SuggestionView, error) {
	sugg := e.Suggestions()
	if len(sugg) == 0 {
		return []*SuggestionView{}, nil
	}
	ids := map[int64]bool{}
	for _, s := range sugg {
		ids[s.PersonIDs[0]], ids[s.PersonIDs[1]] = true, true
	}
	var only []int64
	for id := range ids {
		only = append(only, id)
	}
	ps, err := e.loadSummaries(ctx, only)
	if err != nil {
		return nil, err
	}
	out := make([]*SuggestionView, 0, len(sugg))
	for _, s := range sugg {
		a, b := ps[s.PersonIDs[0]], ps[s.PersonIDs[1]]
		if a == nil || b == nil {
			continue
		}
		out = append(out, &SuggestionView{ID: s.ID, Reason: s.Reason, Persons: []*PersonSummary{a, b}})
	}
	sort.SliceStable(out, func(i, j int) bool {
		li := max(out[i].Persons[0].LastActivityTS, out[i].Persons[1].LastActivityTS)
		lj := max(out[j].Persons[0].LastActivityTS, out[j].Persons[1].LastActivityTS)
		return li > lj
	})
	return out, nil
}
