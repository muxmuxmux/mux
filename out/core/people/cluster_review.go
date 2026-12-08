package people

import (
	"context"
	"errors"
	"slices"

	"most/core/store"
)

// ClusterMergeReview returns the canonical contact and the candidates whose exact matches were
// beyond the previous pair cap. The screen still checks which pairs survive the merge.
type ClusterMergeReview struct {
	PersonID int64    `json:"person_id"`
	Undo     []string `json:"undo"`
	Overflow []int64  `json:"overflow_person_ids"`
}

// ReviewClusterMerge records the deliberate merge alone. Existing split and dismissal decisions
// also constrain the review when two selected rows were connected only through a third row.
func (e *Engine) ReviewClusterMerge(ctx context.Context, chosen, rest []int64, excluded map[int64]bool) (ClusterMergeReview, *Change, error) {
	var result ClusterMergeReview
	if len(chosen) < 2 {
		return result, nil, errors.New("select at least two contacts to merge")
	}
	visible := make(map[int64]bool, len(chosen)+len(rest))
	for _, id := range append(slices.Clone(chosen), rest...) {
		if id <= 0 || visible[id] {
			return result, nil, errors.New("invalid suggestion selection")
		}
		visible[id] = true
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	snap, err := e.loadSuggestionInputs(ctx)
	if err != nil {
		return result, nil, err
	}
	if snap.marketplaceOnly, err = e.loadMarketplaceOnly(ctx); err != nil {
		return result, nil, err
	}
	plans, err := e.committedSuggestionPeople(ctx, snap)
	if err != nil {
		return result, nil, err
	}
	concealed, err := e.s.ConcealedPersonIDs(ctx)
	if err != nil {
		return result, nil, err
	}
	summaries, err := e.loadSummaries(ctx, chosen)
	if err != nil {
		return result, nil, err
	}
	byID := make(map[int64]*personPlan, len(plans))
	for _, p := range plans {
		byID[p.id] = p
	}
	g := group(snap.members, snap.ops)
	var selectedPairs []*Suggestion
	for index, id := range chosen {
		p, summary := byID[id], summaries[id]
		if p == nil || p.self || summary == nil || concealed[id] || excluded[id] || snap.onlyInMarketplace(p.members) {
			return result, nil, errors.New("the contact suggestion has changed")
		}
		nearby, err := e.NearbyContact(ctx, summary)
		if err != nil {
			return result, nil, err
		}
		if nearby == nil || len(nearby.Identities) != len(summary.Identities) {
			return result, nil, errors.New("the contact suggestion has changed")
		}
		for _, other := range chosen[:index] {
			q := byID[other]
			if g.keptApart(p.members, q.members) || g.wasDismissed(p.members, q.members) {
				return result, nil, errors.New("these contacts have already been reviewed")
			}
			refs := func(plan *personPlan) []Ref {
				out := make([]Ref, 0, len(plan.members))
				for _, member := range plan.members {
					out = append(out, snap.idents[member].Ref)
				}
				return out
			}
			selectedPairs = append(selectedPairs, &Suggestion{PersonIDs: [2]int64{id, other}, refsA: refs(p), refsB: refs(q)})
		}
	}
	profile, _ := ctx.Value(nearbyProfileKey{}).(string)
	allowed, err := e.filterArchivedReviews(ctx, profile, selectedPairs)
	if err != nil {
		return result, nil, err
	}
	if len(allowed) != len(selectedPairs) {
		return result, nil, errors.New("these contacts have already been reviewed")
	}
	settings, err := e.s.SuggestionSettings(ctx)
	if err != nil {
		return result, nil, err
	}
	snap.uncappedPairs = true
	uncapped := e.suggest(ctx, snap, g, plans, excluded, settings.PeopleMode == store.PeopleSuggestionsStrict)
	capped := capPerPerson(uncapped, maxSuggestionsPerPerson)
	result.Overflow, err = e.clusterOverflow(ctx, profile, uncapped, capped, chosen, visible)
	if err != nil {
		return result, nil, err
	}

	person, change, op, err := e.mergeLocked(ctx, chosen, nil)
	if err != nil {
		return result, nil, err
	}
	result.PersonID, result.Undo = person, []string{op}
	return result, change, nil
}

func (e *Engine) clusterOverflow(ctx context.Context, profile string, uncapped, capped []*Suggestion, chosen []int64, visible map[int64]bool) ([]int64, error) {
	kept := make(map[[2]int64]bool, len(capped))
	for _, pair := range capped {
		kept[pair.PersonIDs] = true
	}
	var missing []*Suggestion
	for _, pair := range uncapped {
		a, b := pair.PersonIDs[0], pair.PersonIDs[1]
		if !kept[pair.PersonIDs] && ((slices.Contains(chosen, a) && !visible[b]) || (slices.Contains(chosen, b) && !visible[a])) {
			missing = append(missing, pair)
		}
	}
	eligible, err := e.filterArchivedReviews(ctx, profile, missing)
	if err != nil {
		return nil, err
	}
	overflow := []int64{}
	for _, pair := range eligible {
		for _, id := range pair.PersonIDs {
			if !visible[id] {
				overflow = append(overflow, id)
			}
		}
	}
	slices.Sort(overflow)
	return slices.Compact(overflow), nil
}
