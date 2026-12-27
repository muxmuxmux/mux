package api

import (
	"context"

	"most/core/people"
	"most/core/store"
)

const hubSearchPreviewLimit = 10

func (c *Core) hubContactNamePreview(ctx context.Context, query string, personScope map[int64]bool) ([]*RankedResult, error) {
	contacts, err := c.reads.SearchSavedContactNames(ctx, query, personScope, 3*hubSearchPreviewLimit)
	if err != nil {
		return nil, err
	}
	rows := make([]*RankedResult, 0, min(len(contacts), hubSearchPreviewLimit))
	if len(contacts) == 0 {
		return rows, nil
	}
	concealed, err := c.reads.ConcealedPersonIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, contact := range contacts {
		if concealed[contact.ID] {
			continue
		}
		row := &PeopleRow{PersonSummary: &people.PersonSummary{
			ID: contact.ID, DisplayName: contact.Name, Avatar: contact.Avatar,
			Networks: []string{}, Identities: []*people.IdentityInfo{},
		}, Reach: []string{}, Known: "In your contacts", SavedContactPreview: true}
		rows = append(rows, hubPersonResult(row, nil, personScope != nil, row.Known, 0))
		if len(rows) == hubSearchPreviewLimit {
			break
		}
	}
	return rows, nil
}

// The producer publishes a bounded preview and hands the same candidates to the final ranker.
// Closing done makes the candidate snapshot visible to the owning search goroutine.
type hubSearchMessagePage struct {
	done chan struct{}
	hits []*store.ItemHit
	err  error
}

type hubSearchPeoplePage struct {
	done    chan struct{}
	persons []*people.PersonSummary
	rows    []*PeopleRow
	err     error
}

func (c *Core) prefetchHubPeople(ctx context.Context, profileID string, rail *railScope, in hubSearchIn, limit int, publish func([]*RankedResult)) *hubSearchPeoplePage {
	page := &hubSearchPeoplePage{done: make(chan struct{})}
	go func() {
		defer close(page.done)
		page.persons, page.rows, page.err = c.hubPeople(nearbyProfile(ctx, profileID), in.query, limit, false)
		if page.err != nil || ctx.Err() != nil || in.scoped && exactSearchAddress(in.query) != "" {
			return
		}
		var contacts []*PeopleRow
		var ids []int64
		for _, row := range page.rows {
			if (!in.scoped || in.inPersons[row.ID] || row.RawPhoneSearchMatch) && savedSearchContact(row) {
				contacts = append(contacts, row)
				ids = append(ids, row.ID)
				if len(contacts) == hubSearchPreviewLimit {
					break
				}
			}
		}
		if len(contacts) == 0 {
			return
		}
		var threads []*store.Thread
		if rail != nil {
			threads = rail.threads
		} else {
			var err error
			threads, err = c.reads.ListThreads(ctx, store.HubFilter{ProfileID: profileID, PersonIDs: ids})
			if err != nil {
				return
			}
		}
		byPerson := map[int64]*store.Thread{}
		for _, thread := range threads {
			if thread.Kind == "person" && thread.PersonID != nil && !thread.Blocked {
				byPerson[*thread.PersonID] = thread
			}
		}
		results := make([]*RankedResult, 0, len(contacts))
		for _, row := range contacts {
			results = append(results, hubPersonResult(row, byPerson[row.ID], in.scoped, row.Known, 0))
		}
		publish(results)
	}()
	return page
}

func savedSearchContact(row *PeopleRow) bool {
	if row.IsSelf {
		return false
	}
	for _, identity := range row.Identities {
		if people.IsContactNetwork(identity.Network) {
			return true
		}
		for _, source := range identity.Sources {
			if source.Origin == store.OriginCard || source.Origin == store.OriginDirectory &&
				(source.Relation == "address_book" || source.Relation == "contact") {
				return true
			}
		}
	}
	return false
}

func (c *Core) prefetchHubMessages(ctx context.Context, in hubSearchIn, folded string, publish func([]*RankedResult)) *hubSearchMessagePage {
	page := &hubSearchMessagePage{done: make(chan struct{})}
	go func() {
		defer close(page.done)
		page.hits, page.err = c.hubMessageHits(ctx, in, folded)
		if page.err != nil || ctx.Err() != nil {
			return
		}
		rows := make([]*RankedResult, 0, hubSearchPreviewLimit)
		seen := map[int64]bool{}
		for _, hit := range page.hits {
			if seen[hit.ItemID] {
				continue
			}
			seen[hit.ItemID] = true
			typ := hit.Type
			if hit.Transcript {
				typ = store.TypeAudio
			}
			rows = append(rows, hubMessageResult(hit, folded, typ, 0))
			if len(rows) == hubSearchPreviewLimit {
				break
			}
		}
		if hydrated, err := c.hydrateHubSearchResults(ctx, rows); err == nil && ctx.Err() == nil {
			publish(hydrated)
		}
	}()
	return page
}

func previewHubChats(hits []threadTitleHit) []*RankedResult {
	rows := make([]*RankedResult, 0, min(hubSearchPreviewLimit, len(hits)))
	for _, hit := range hits {
		if hit.thread.Hidden || hit.thread.Blocked || hit.thread.Kind == "person" {
			continue
		}
		rows = append(rows, &RankedResult{Kind: "chat", Chat: hit.thread})
		if len(rows) == hubSearchPreviewLimit {
			break
		}
	}
	return rows
}
