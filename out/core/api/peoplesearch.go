package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"most/core/people"
	"most/core/store"
)

// People search (directory.md "People search"): one request answers the local Chats, People and
// Messages sections; live network results follow as search.results events (livesearch.go).

// PeopleRow is a person in search results and the People directory.
type PeopleRow struct {
	*people.PersonSummary
	// SavedContactPreview is set on the local name-only row before identities are loaded.
	SavedContactPreview bool `json:"saved_contact_preview,omitempty"`
	// Known is the strongest way the person is known, in plain words ("In your LinkedIn
	// connections").
	Known string `json:"known,omitempty"`
	// Reach lists the chat networks the person can be messaged on: an existing 1:1, or an identity on
	// a network with a logged-in account.
	Reach []string `json:"reach"`
}

// SearchResponse holds the local sections of a people search.
type SearchResponse struct {
	SearchID string           `json:"search_id"`
	Chats    []*store.Thread  `json:"chats"`
	People   []*PeopleRow     `json:"people"`
	Messages []*searchResult  `json:"messages"`
	Live     []*LiveSearching `json:"live"`
	// Results is hub search's one ranked list (views.md "Hub search"), for the hub scope only.
	Results []*RankedResult `json:"results"`
	// NextOffset is set while more local contacts are available for an empty rail search.
	NextOffset int `json:"next_offset,omitempty"`
}

// LiveSearching names an account whose live results will follow as an event.
type LiveSearching struct {
	Network   string `json:"network"`
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
}

type searchQueryParams struct {
	Query string `json:"query"`
	// Scope is hub, new_conversation, merge or directory.
	Scope string `json:"scope"`
	// Live asks the networks too (directory.md "Live search").
	Live bool `json:"live"`
	// SearchID optionally owns the automatic search starting at local dispatch.
	SearchID string `json:"search_id"`
	Limit    int    `json:"limit"`
	// Progressive opts a reserved, typed Hub search into local progress events.
	Progressive bool `json:"progressive"`
	// OmitLegacyMessages skips the separate Messages section for a ranked Hub caller.
	OmitLegacyMessages bool `json:"omit_legacy_messages"`
	// Offset pages an empty network or account search.
	Offset int `json:"offset"`
	// ProfileID scopes the search to a profile (views.md "Search and filters"): Chats, People and
	// Messages to its conversations, and live network search to its accounts. Empty or Everything
	// searches everywhere.
	ProfileID string `json:"profile_id"`
	// Types keeps only messages of these content types in the hub's ranked list (views.md "Search
	// and filters"); with types the query may be empty.
	Types []string `json:"types"`
	// Rail is the channel rail's filter (views.md "Search and filters"): search covers only that
	// channel, locally and live.
	Rail *store.HubFilter `json:"rail"`
	// Only the dedicated local preview method can set this mode.
	contactPreview bool
}

var searchSeq atomic.Int64

func (c *Core) handlePeopleSearch(method string, params json.RawMessage) (result any, ok bool, err error) {
	ok = true
	switch method {
	case "search.reserve":
		return map[string]string{"search_id": c.reserveSearch()}, ok, nil
	case "search.contacts_preview":
		p, err := parse[struct {
			Query     string           `json:"query"`
			ProfileID string           `json:"profile_id"`
			Rail      *store.HubFilter `json:"rail"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := c.searchQuery(searchQueryParams{Query: p.Query, ProfileID: p.ProfileID, Rail: p.Rail,
			Scope: "hub", contactPreview: true})
		if err != nil {
			return nil, ok, err
		}
		return res.Results, ok, nil
	case "search.query":
		p, err := parse[searchQueryParams](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := c.searchQuery(p)
		return res, ok, err
	case "search.types":
		// The tracking chips the user has items for (views.md "Search and filters").
		ts, err := c.searchTypesAvailable()
		return map[string]any{"tracking": ts}, ok, err
	case "search.index.status":
		status, err := c.reads.SearchIndexStatus(c.ctx)
		return status, ok, err
	case "search.index.repair":
		status, err := c.Store.ScheduleSearchIndexRepair(c.ctx)
		if err == nil {
			c.wakeSearchIndexMaintenance()
			c.publish(map[string]any{"type": "search.index.changed"})
		}
		return status, ok, err
	case "search.cancel":
		p, err := parse[struct {
			SearchID string `json:"search_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		c.cancelSearch(p.SearchID)
		return map[string]bool{"ok": true}, ok, nil
	case "search.network":
		p, err := parse[struct {
			SearchID  string `json:"search_id"`
			Query     string `json:"query"`
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		return c.searchNetworkNow(p.SearchID, p.AccountID, p.Query)
	case "people.directory":
		p, err := parse[directoryQuery](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := c.peopleDirectory(p)
		return res, ok, err
	case "search.add_identity":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
			UserID    string `json:"user_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := c.addLiveIdentity(p.AccountID, p.UserID)
		return res, ok, err
	}
	return nil, false, nil
}

func (c *Core) searchQuery(p searchQueryParams) (res *SearchResponse, err error) {
	ctx := c.ctx
	var request *ownedSearch
	id := p.SearchID
	if id != "" {
		if !p.Live {
			return nil, errors.New("reserved search ID requires live search")
		}
		request, err = c.beginOwnedSearch(id)
		if err != nil {
			return nil, err
		}
		ctx = request.ctx
		defer func() {
			if err != nil {
				c.cancelSearch(id)
			}
		}()
	} else {
		id = fmt.Sprint("s", searchSeq.Add(1))
	}
	q := strings.TrimSpace(p.Query)
	limit := p.Limit
	if limit <= 0 {
		limit = 30
	}
	res = &SearchResponse{SearchID: id, Chats: []*store.Thread{}, People: []*PeopleRow{},
		Messages: []*searchResult{}, Live: []*LiveSearching{}, Results: []*RankedResult{}}
	var types []string
	for _, t := range p.Types {
		if (containsStr(store.ContentTypes, t) || t == store.TypeMedia || containsStr(TrackingTypes, t)) && !containsStr(types, t) {
			types = append(types, t)
		}
	}
	hub := p.Scope == "hub"
	browseContacts := hub && len(types) == 0 && railContactScope(p.Rail)
	if (hub || p.Scope == "directory") && (!railActive(p.Rail) || browseContacts) {
		scope := store.HubFilter{ProfileID: p.ProfileID}
		if p.Rail != nil {
			scope.Networks, scope.AccountIDs = p.Rail.Networks, p.Rail.AccountIDs
		}
		ctx = people.WithRawContactPhoneSearch(ctx, scope)
	}
	if q == "" && browseContacts && !p.contactPreview {
		res.Results, res.NextOffset, err = c.railContacts(*p.Rail, p.ProfileID, max(0, p.Offset), min(limit, 200))
		return res, err
	}
	if q == "" && (!hub || len(types) == 0) {
		return res, nil
	}
	folded := people.Fold(q)
	if p.contactPreview {
		if folded == "" || exactSearchAddress(q) != "" {
			return res, nil
		}
		if railActive(p.Rail) {
			if !browseContacts {
				return res, nil
			}
			// Account and network rails can verify saved provenance without loading their chats.
			where, args, err := c.railContactWhere(*p.Rail, p.ProfileID)
			if err != nil {
				return nil, err
			}
			persons := map[int64]bool{}
			if err := c.collectPersons(persons, `SELECT p.id FROM most_person p WHERE `+where, args...); err != nil {
				return nil, err
			}
			res.Results, err = c.hubContactNamePreview(ctx, q, persons)
			return res, err
		}
	}
	var inConvs, inPersons map[int64]bool
	scoped := p.ProfileID != "" && p.ProfileID != store.EverythingProfile
	if scoped {
		if inConvs, inPersons, err = c.reads.ProfileScope(ctx, p.ProfileID); err != nil {
			return nil, err
		}
	}
	if p.contactPreview {
		res.Results, err = c.hubContactNamePreview(ctx, q, inPersons)
		return res, err
	}
	var rail *railScope
	var liveAccounts map[string]bool
	if railActive(p.Rail) {
		if rail, err = c.railScopeOf(*p.Rail, p.ProfileID); err != nil {
			return nil, err
		}
		inConvs, inPersons = intersect(inConvs, rail.convs), intersect(inPersons, rail.persons)
		scoped = true
		liveAccounts = rail.accounts
		if liveAccounts == nil {
			liveAccounts = map[string]bool{} // a channel that is not a network asks no network
		}
	}
	if browseContacts && p.ProfileID != "" && p.ProfileID != store.EverythingProfile {
		// The profile's conversation scope omits friends who have no chat in that profile yet.
		where, args, err := c.railContactWhere(*p.Rail, p.ProfileID)
		if err != nil {
			return nil, err
		}
		if err := c.collectPersons(inPersons, `SELECT p.id FROM most_person p WHERE `+where, args...); err != nil {
			return nil, err
		}
	}
	if q == "" || len(types) > 0 {
		// The type chips: only messages of those types, in the ranked list.
		res.Results, err = c.hubSearch(ctx, hubSearchIn{query: q, types: types, scoped: scoped, inConvs: inConvs, inPersons: inPersons})
		return res, err
	}
	want := limit + 1
	if hub {
		want = max(want, 200) // candidates for the ranked list's handle matches
	}
	var messagePage *hubSearchMessagePage
	var peoplePage *hubSearchPeoplePage
	var progress func([]*RankedResult)
	if hub && p.Progressive && request != nil && folded != "" {
		progress = func(results []*RankedResult) {
			if len(results) > 0 && ctx.Err() == nil {
				c.publish(map[string]any{"type": "search.progress", "search_id": id, "results": results})
			}
		}
		localCtx, cancelLocal := context.WithCancel(ctx)
		messagePage = c.prefetchHubMessages(localCtx, hubSearchIn{query: q, scoped: scoped, inConvs: inConvs}, folded, progress)
		peoplePage = c.prefetchHubPeople(localCtx, p.ProfileID, rail, hubSearchIn{query: q, scoped: scoped, inPersons: inPersons}, want, progress)
		defer func() {
			cancelLocal()
			<-messagePage.done
			<-peoplePage.done
		}()
	}
	var exactEmail string
	var exactPeople map[int64][]int64
	if hub && (rail == nil || browseContacts) {
		exactEmail = exactSearchAddress(q)
		if exactEmail != "" {
			exactPeople, err = c.exactEmailPeople(exactEmail, p.ProfileID, p.Rail)
			if err != nil {
				return nil, err
			}
		}
	}
	var threads []*store.Thread
	var chatMatches []threadTitleHit
	if p.Scope != "merge" && p.Scope != "directory" {
		if rail != nil {
			threads = rail.threads
		} else {
			filter := store.HubFilter{Limit: 2000, ProfileID: p.ProfileID}
			if hub {
				// Match titles on the scoped threads before capping the ranked results.
				filter.Limit = 0
				filter.SearchTitles = true
			}
			if threads, err = c.reads.ListThreads(ctx, filter); err != nil {
				return nil, err
			}
		}
		chatMatches = matchThreadTitles(threads, folded)
		if progress != nil {
			progress(previewHubChats(chatMatches))
		}
		if hub {
			titleMatchCount := len(chatMatches)
			chatMatches, err = c.matchGroupParticipants(ctx, threads, chatMatches, folded)
			if err != nil {
				return nil, err
			}
			if progress != nil {
				progress(previewHubChats(chatMatches[titleMatchCount:]))
			}
		}
		for _, hit := range chatMatches[:min(10, len(chatMatches))] {
			res.Chats = append(res.Chats, hit.thread)
		}
	}
	var persons []*people.PersonSummary
	var rows []*PeopleRow
	if peoplePage != nil {
		<-peoplePage.done
		persons, rows, err = peoplePage.persons, peoplePage.rows, peoplePage.err
	} else {
		peopleCtx := ctx
		if p.Scope == "merge" || p.Scope == "directory" || p.Scope == "new_conversation" || hub {
			peopleCtx = nearbyProfile(ctx, p.ProfileID)
		}
		persons, rows, err = c.hubPeople(peopleCtx, q, want, p.Scope == "merge")
	}
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.IsSelf {
			continue
		}
		if p.Scope == "new_conversation" && c.people.IsMarketplaceOnly(r.PersonSummary) {
			continue
		}
		if scoped && !inPersons[r.ID] && !r.RawPhoneSearchMatch {
			continue
		}
		res.People = append(res.People, r)
		if len(res.People) >= limit {
			break
		}
	}
	if p.Scope != "merge" && p.Scope != "directory" && !(hub && p.OmitLegacyMessages) {
		msgs, err := c.searchIn(c.reads, q, 30, inConvs)
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			if m.Kind == "item" && (!scoped || m.Item != nil && inConvs[m.Item.ConversationID]) {
				res.Messages = append(res.Messages, m)
			}
		}
	}
	if hub {
		photoNames, err := c.hubPhotoNames(p.ProfileID, p.Rail)
		if err != nil {
			return nil, err
		}
		if res.Results, err = c.hubSearch(ctx, hubSearchIn{query: q, scoped: scoped, inConvs: inConvs, inPersons: inPersons,
			threads: threads, chats: chatMatches, found: persons, photoNames: photoNames, includeSelf: rail == nil,
			exactEmail: exactEmail, exactPeople: exactPeople, messagePage: messagePage, progress: progress}); err != nil {
			return nil, err
		}
	}
	if p.Live {
		// The live part leaves out everyone the local results already show.
		local := append([]*PeopleRow(nil), res.People...)
		for _, r := range res.Results {
			if r.Person != nil {
				local = append(local, r.Person)
			}
		}
		res.Live, err = c.startLive(ctx, request, res.SearchID, q, local, p.ProfileID, liveAccounts)
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (c *Core) hubPeople(ctx context.Context, query string, limit int, forMerge bool) ([]*people.PersonSummary, []*PeopleRow, error) {
	persons, err := c.peopleReads.SearchFiltered(ctx, query, limit, forMerge, nil)
	if err != nil {
		return nil, nil, err
	}
	rows, err := c.peopleRowsIn(ctx, persons)
	return persons, rows, err
}

// peopleRows adds to persons how they are known and where they can be reached.
func (c *Core) peopleRows(persons []*people.PersonSummary) ([]*PeopleRow, error) {
	return c.peopleRowsIn(c.ctx, persons)
}

func (c *Core) peopleRowsIn(ctx context.Context, persons []*people.PersonSummary) ([]*PeopleRow, error) {
	loggedIn := map[string]bool{}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accountNetwork := map[string]string{}
	for _, a := range accounts {
		accountNetwork[a.ID] = a.Network
		if a.Kind == "chat" && a.State != "LOGGED_OUT" && a.State != "BAD_CREDENTIALS" {
			loggedIn[a.Network] = true
		}
	}
	out := make([]*PeopleRow, 0, len(persons))
	for _, p := range persons {
		r := &PeopleRow{PersonSummary: p, Reach: []string{}, Known: knownLine(p, accountNetwork)}
		for _, ii := range p.Identities {
			if isChatNetwork(ii.Network) && loggedIn[ii.Network] && !containsStr(r.Reach, ii.Network) &&
				!store.IsInstagramStoryAuthor(ii.Network, ii.NativeID) && !store.IsLinkedInArchiveIdentity(ii.Network, ii.NativeID) {
				r.Reach = append(r.Reach, ii.Network)
			}
		}
		sort.Strings(r.Reach)
		out = append(out, r)
	}
	return out, nil
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// originRank orders provenance for the person's "known" line: chats first, then cards, directories,
// email, lookups and searches.
var originRank = map[string]int{store.OriginChat: 0, store.OriginCard: 1, store.OriginDirectory: 2, store.OriginEmail: 3, store.OriginLookup: 4, store.OriginSearch: 5}

// knownLine is the strongest provenance of a person's identities in plain words (directory.md
// "Provenance").
func knownLine(p *people.PersonSummary, accountNetwork map[string]string) string {
	best, bestRank := "", 99
	for _, ii := range p.Identities {
		if people.IsContactNetwork(ii.Network) {
			if r := originRank[store.OriginCard]; r < bestRank {
				best, bestRank = "In your contacts", r
			}
			continue
		}
		for _, s := range ii.Sources {
			r, ok := originRank[s.Origin]
			if !ok || r >= bestRank {
				continue
			}
			network := accountNetwork[s.AccountID]
			if network == "" {
				network = ii.Network
			}
			best, bestRank = SourceText(s, network), r
		}
	}
	return best
}

// SourceText says how an account knows an identity, in plain words.
func SourceText(s *store.IdentitySource, network string) string {
	name := networkDisplayName(network)
	switch network {
	case store.LinkedInExportNetwork:
		name = "LinkedIn"
	case store.FacebookExportNetwork:
		name = "Facebook"
	case store.InstagramExportNetwork:
		name = "Instagram"
	}
	switch s.Origin {
	case store.OriginChat:
		return "Chatted on " + name
	case store.OriginCard:
		return "In your contacts"
	case store.OriginEmail:
		if s.Uses > 1 {
			return fmt.Sprintf("You emailed them %d times", s.Uses)
		}
		return "You emailed them"
	case store.OriginLookup:
		return "Looked up by you"
	case store.OriginSearch:
		return "Found by search"
	case store.OriginDirectory:
		switch s.Relation {
		case "connection":
			return "In your " + name + " connections"
		case "friend":
			return name + " friend"
		case "follower":
			return "Follows you on Instagram"
		case "following":
			return "You follow on Instagram"
		case "mutual_follow":
			return "You follow each other on Instagram"
		case "member":
			return "Member of your " + name + " workspace"
		case "address_book":
			return "In your " + name + " contacts"
		case "contact":
			return "In your " + name + " contacts"
		case "photo":
			return "Named in your Google Photos"
		case store.GitHubDiscussionRelation:
			return "Shared an issue or pull request on GitHub"
		case "observed":
			return "Previously discovered on GitHub"
		case "collaborator":
			return "Co-contributor on GitHub"
		case "team":
			return "In your team on GitHub"
		case "org_member":
			return "Member of an organization on GitHub"
		}
		return "In your " + name + " directory"
	}
	return ""
}

// directoryQuery filters the People directory (views.md "People directory").
type directoryQuery struct {
	ProfileID  string   `json:"profile_id"`
	Query      string   `json:"query"`
	Networks   []string `json:"networks"`
	AccountIDs []string `json:"account_ids"`
	// Origins keeps people known in these ways: chat, card, address_book, connections (friends,
	// connections and contacts), workspace, email, search.
	Origins []string `json:"origins"`
	// Everyone includes directory-only people; otherwise only people the user talks to or has a
	// card for.
	Everyone bool `json:"everyone"`
	Offset   int  `json:"offset"`
	Limit    int  `json:"limit"`
}

// DirectoryRow is a People directory row with its open suggestion count.
type DirectoryRow struct {
	*PeopleRow
	Suggestions int `json:"suggestions,omitempty"`
}

// originFilters turns the directory's "how they are known" chips into SQL over identity_source.
var originFilters = map[string]string{
	"chat":         `s.origin = 'chat'`,
	"address_book": `s.origin = 'directory' AND s.relation = 'address_book'`,
	"connections":  `s.origin = 'directory' AND s.relation IN ('friend', 'connection', 'contact')`,
	"workspace":    `s.origin = 'directory' AND s.relation = 'member'`,
	"email":        `s.origin = 'email'`,
	"search":       `s.origin IN ('search', 'lookup')`,
}

func (c *Core) peopleDirectory(q directoryQuery) ([]*DirectoryRow, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	ctx := nearbyProfile(c.ctx, q.ProfileID)
	where := []string{`p.is_self = 0`, `EXISTS (SELECT 1 FROM most_person_identity x WHERE x.person_id = p.id)`}
	profile := q.ProfileID
	if profile == "" {
		profile = c.archiveReadProfile(ctx, "")
	}
	where = append(where, `NOT EXISTS(SELECT 1 FROM most_archive_person ap WHERE ap.person_id=p.id AND ap.synthetic=1
		AND NOT (? OR ap.profile_id=?))`)
	where = append(where, "NOT ("+store.ArchivePersonSupersededSQL+")")
	args := []any{profile == store.EverythingProfile, profile}
	if !q.Everyone {
		where = append(where, `p.tier <> 'directory'`)
	}
	var rawCards map[int64]*people.PersonSummary
	if strings.TrimSpace(q.Query) != "" {
		search := people.WithRawContactPhoneSearch(ctx, store.HubFilter{ProfileID: profile, Networks: q.Networks, AccountIDs: q.AccountIDs})
		found, err := c.peopleReads.Search(search, q.Query, 2000)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			return []*DirectoryRow{}, nil
		}
		ph := make([]string, len(found))
		rawCards = make(map[int64]*people.PersonSummary)
		for i, f := range found {
			ph[i] = "?"
			args = append(args, f.ID)
			if f.RawPhoneSearchMatch {
				rawCards[f.ID] = f
			}
		}
		where = append(where, `p.id IN (`+strings.Join(ph, ",")+`)`)
	}
	if len(q.Networks) > 0 {
		ph := make([]string, len(q.Networks))
		for i, n := range q.Networks {
			ph[i] = "?"
			args = append(args, n)
		}
		where = append(where, `EXISTS (SELECT 1 FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE pi.person_id = p.id AND i.network IN (`+strings.Join(ph, ",")+`))`)
	}
	if len(q.AccountIDs) > 0 {
		for _, a := range q.AccountIDs {
			args = append(args, a, store.FileImportAccountID(a))
		}
		where = append(where, `EXISTS (SELECT 1 FROM most_person_identity pi JOIN most_identity_source s ON s.identity_id = pi.identity_id
			WHERE pi.person_id = p.id AND s.account_id IN (`+placeholders(2*len(q.AccountIDs))+`))`)
	}
	if len(q.Origins) > 0 {
		var ors []string
		for _, o := range q.Origins {
			if o == "card" {
				ors = append(ors, `EXISTS (SELECT 1 FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
					WHERE pi.person_id = p.id AND i.network IN ('androidcontacts', 'maccontacts', 'qrcontacts'))`)
			} else if f, ok := originFilters[o]; ok {
				ors = append(ors, `EXISTS (SELECT 1 FROM most_person_identity pi JOIN most_identity_source s ON s.identity_id = pi.identity_id
					WHERE pi.person_id = p.id AND `+f+`)`)
			}
		}
		if len(ors) > 0 {
			where = append(where, `(`+strings.Join(ors, " OR ")+`)`)
		}
	}
	query := `SELECT p.id FROM most_person p WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY CASE p.tier WHEN 'engaged' THEN 0 WHEN 'card' THEN 1 ELSE 2 END,
			COALESCE((SELECT MAX(c.last_activity_ts) FROM most_conversation c WHERE c.thread_person_id = p.id), 0) DESC,
			p.display_name COLLATE NOCASE, p.id LIMIT ? OFFSET ?`
	historyAliases, err := c.reads.MailHistoryAliasPersonIDs(ctx)
	if err != nil {
		return nil, err
	}
	ordered := make([]*people.PersonSummary, 0, q.Limit)
	skip := max(q.Offset, 0)
	batch := max(128, q.Limit)
	for cursor := 0; len(ordered) < q.Limit; {
		// Each read sorts every matching person, so one read covers the rows still to skip.
		fetch := batch + skip
		page, err := c.contactPageIDs(query, args, cursor, fetch)
		if err != nil {
			return nil, err
		}
		cursor += fetch
		for ids := range slices.Chunk(page, batch) {
			// A chunk that is skipped whole needs summaries only for the people whose row the
			// nearby projection or a matched card can drop; everyone else counts as one row.
			load, skipped := ids, skip >= len(ids)
			if skipped {
				if load, err = c.directorySkipNeedsSummary(ctx, ids, rawCards); err != nil {
					return nil, err
				}
			}
			sums, err := c.peopleReads.Summaries(ctx, load)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				if historyAliases[id] {
					continue
				}
				if skipped && !slices.Contains(load, id) {
					skip--
					continue
				}
				person := sums[id]
				if raw := rawCards[id]; raw != nil {
					person = raw
				}
				projected, err := c.peopleReads.NearbyContact(ctx, person)
				if err != nil {
					return nil, err
				}
				if projected == nil || (projected != sums[id] && !contactInDirectory(projected, q)) {
					continue
				}
				if skip > 0 {
					skip--
					continue
				}
				ordered = append(ordered, projected)
				if len(ordered) == q.Limit {
					break
				}
			}
			if len(ordered) == q.Limit {
				break
			}
		}
		if len(page) < fetch {
			break
		}
	}
	if len(ordered) == 0 {
		return []*DirectoryRow{}, nil
	}
	prs, err := c.peopleRows(ordered)
	if err != nil {
		return nil, err
	}
	open, err := c.directoryOpenSuggestions(ctx, q.ProfileID, q.Offset > 0)
	if err != nil {
		return nil, err
	}
	out := make([]*DirectoryRow, len(prs))
	for i, r := range prs {
		out[i] = &DirectoryRow{PeopleRow: r, Suggestions: open[r.ID]}
	}
	return out, nil
}

// directoryCountsLifetime bounds how long later directory pages reuse the first page's counts.
const directoryCountsLifetime = time.Minute

// directoryCounts holds the open suggestion count of each person for the pages of one directory
// list. The map is never changed once kept.
type directoryCounts struct {
	mu      sync.Mutex
	drops   int
	profile string
	at      time.Time
	open    map[int64]int
}

// drop forgets the counts after people or their suggestions changed.
func (d *directoryCounts) drop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.drops++
	d.open = nil
}

// directoryOpenSuggestions counts each person's open suggestions in the profile. Counting works out
// every suggestion again from all people, so a list counts for its first page and its later pages
// reuse that until people change.
func (c *Core) directoryOpenSuggestions(ctx context.Context, profile string, later bool) (map[int64]int, error) {
	kept := &c.directoryCounts
	kept.mu.Lock()
	open, drops := kept.open, kept.drops
	usable := later && open != nil && kept.profile == profile && c.now().Sub(kept.at) < directoryCountsLifetime
	kept.mu.Unlock()
	if usable {
		return open, nil
	}
	at := c.now()
	suggestions, err := c.people.SuggestionViews(ctx, c.discoveryHidden(ctx))
	if err != nil {
		return nil, err
	}
	open = map[int64]int{}
	for _, s := range suggestions {
		open[s.Persons[0].ID]++
		open[s.Persons[1].ID]++
	}
	kept.mu.Lock()
	if kept.drops == drops {
		kept.profile, kept.at, kept.open = profile, at, open
	}
	kept.mu.Unlock()
	return open, nil
}

// directorySkipNeedsSummary returns, in order, the people of a skipped directory chunk whose row
// the nearby projection or a matched card may drop or change: those with an identity on a nearby
// network, and the raw phone matches. Everyone else is listed as stored and counts as one row.
func (c *Core) directorySkipNeedsSummary(ctx context.Context, ids []int64, rawCards map[int64]*people.PersonSummary) ([]int64, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := c.reads.DB.QueryContext(ctx, `SELECT DISTINCT pi.person_id, i.network FROM most_person_identity pi
		JOIN most_identity i ON i.id = pi.identity_id WHERE pi.person_id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nearby := map[int64]bool{}
	for rows.Next() {
		var id int64
		var network string
		if err := rows.Scan(&id, &network); err != nil {
			return nil, err
		}
		if people.IsNearbyNetwork(network) {
			nearby[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range ids {
		if nearby[id] || rawCards[id] != nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// For a mixed person, removed nearby identities cannot satisfy a directory filter.
func contactInDirectory(p *people.PersonSummary, q directoryQuery) bool {
	if !contactInRail(p, store.HubFilter{Networks: q.Networks, AccountIDs: q.AccountIDs}) {
		return false
	}
	if len(q.Origins) == 0 {
		return true
	}
	for _, identity := range p.Identities {
		if people.IsContactNetwork(identity.Network) && containsStr(q.Origins, "card") {
			return true
		}
		for _, source := range identity.Sources {
			switch source.Origin {
			case store.OriginChat, store.OriginEmail:
				if containsStr(q.Origins, source.Origin) {
					return true
				}
			case store.OriginLookup, store.OriginSearch:
				if containsStr(q.Origins, "search") {
					return true
				}
			case store.OriginDirectory:
				switch source.Relation {
				case "friend", "connection", "contact":
					if containsStr(q.Origins, "connections") {
						return true
					}
				case "member":
					if containsStr(q.Origins, "workspace") {
						return true
					}
				case "address_book":
					if containsStr(q.Origins, "address_book") {
						return true
					}
				}
			}
		}
	}
	return false
}
