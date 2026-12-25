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
	PersonID      int64    `json:"person_id"`
	Undo          []string `json:"undo"`
	Overflow      []int64  `json:"overflow_person_ids"`
	AlreadyLinked bool     `json:"already_linked,omitempty"`
}

// ErrSuggestionChanged indicates that displayed contacts can no longer be reviewed as selected.
var ErrSuggestionChanged = errors.New("the contact suggestion has changed")

var (
	ErrContactMergeReviewRequired = errors.New("confirm merging contacts that were already reviewed")
	ErrContactMergeKeptApart      = errors.New("these contacts were split on this device")
	ErrContactMergeOutsideProfile = errors.New("some selected contact details are outside the active profile")
)

// ClusterMergeWitness binds an app selection to its provider identities. ValidateScope reads
// scope without entering the people engine again, while the merge lock protects identity links.
type ClusterMergeWitness struct {
	Refs            map[int64]Ref
	ConfirmReviewed bool
	CheckLinkedOnly bool
	ValidateScope   func(context.Context, []*PersonSummary) error
}

// ReviewClusterMerge records the deliberate merge alone. Existing split and dismissal decisions
// also constrain the review when two selected rows were connected only through a third row.
func (e *Engine) ReviewClusterMerge(ctx context.Context, chosen, rest []int64, excluded map[int64]bool, expected map[int64][]int64, witnesses ...ClusterMergeWitness) (ClusterMergeReview, *Change, error) {
	var result ClusterMergeReview
	var witness ClusterMergeWitness
	if len(witnesses) != 0 {
		witness = witnesses[0]
	}
	if (witness.Refs != nil || witness.ConfirmReviewed || witness.CheckLinkedOnly) && (expected == nil || len(witness.Refs) == 0 || witness.ValidateScope == nil) {
		return result, nil, ErrSuggestionChanged
	}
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
	if witness.CheckLinkedOnly {
		return e.linkedClusterSelection(ctx, chosen, expected, witness, byID, snap, concealed, excluded)
	}
	g := group(snap.members, snap.ops)
	var selectedPairs []*Suggestion
	var selectedPeople []*PersonSummary
	dismissed, keptApart := false, false
	for index, id := range chosen {
		p, summary := byID[id], summaries[id]
		if p == nil || p.self || summary == nil || concealed[id] || excluded[id] || snap.onlyInMarketplace(p.members) {
			if p == nil || summary == nil {
				return e.linkedClusterSelection(ctx, chosen, expected, witness, byID, snap, concealed, excluded)
			}
			return result, nil, ErrSuggestionChanged
		}
		if expected != nil && !sameReviewIdentities(summary, expected[id], witness.Refs) {
			return e.linkedClusterSelection(ctx, chosen, expected, witness, byID, snap, concealed, excluded)
		}
		nearby, err := e.NearbyContact(ctx, summary)
		if err != nil {
			return result, nil, err
		}
		if nearby == nil || len(nearby.Identities) != len(summary.Identities) {
			return result, nil, ErrSuggestionChanged
		}
		selectedPeople = append(selectedPeople, summary)
		for _, other := range chosen[:index] {
			q := byID[other]
			keptApart = keptApart || g.keptApart(p.members, q.members)
			dismissed = dismissed || g.wasDismissed(p.members, q.members)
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
	if keptApart {
		if witness.Refs == nil {
			return result, nil, alreadyReviewed(expected)
		}
		if err := witness.ValidateScope(ctx, selectedPeople); err != nil {
			return result, nil, err
		}
		return result, nil, ErrContactMergeKeptApart
	}
	profile, _ := ctx.Value(nearbyProfileKey{}).(string)
	allowed, err := e.filterArchivedReviews(ctx, profile, selectedPairs)
	if err != nil {
		return result, nil, err
	}
	reviewed := dismissed || len(allowed) != len(selectedPairs)
	if reviewed || witness.ConfirmReviewed {
		if witness.Refs == nil {
			return result, nil, alreadyReviewed(expected)
		}
		if !reviewed {
			return result, nil, ErrSuggestionChanged
		}
	}
	settings, err := e.s.SuggestionSettings(ctx)
	if err != nil {
		return result, nil, err
	}
	snap.uncappedPairs = true
	uncapped, err := e.suggest(ctx, snap, g, plans, excluded, settings.PeopleMode == store.PeopleSuggestionsStrict)
	if err != nil {
		return result, nil, err
	}
	uncapped, err = e.filterContactSuggestions(ctx, profile, uncapped)
	if err != nil {
		return result, nil, err
	}
	capped := capPerPerson(uncapped, maxSuggestionsPerPerson)
	if reviewed {
		current, err := e.filterArchivedReviews(ctx, profile, capped)
		if err != nil {
			return result, nil, err
		}
		if !slices.ContainsFunc(clusterSuggestions(current), func(cluster *Cluster) bool {
			return !slices.ContainsFunc(chosen, func(id int64) bool { return !slices.Contains(cluster.PersonIDs, id) })
		}) {
			return result, nil, ErrSuggestionChanged
		}
		if !witness.ConfirmReviewed {
			if err := witness.ValidateScope(ctx, selectedPeople); err != nil {
				return result, nil, err
			}
			return result, nil, ErrContactMergeReviewRequired
		}
	}
	result.Overflow, err = e.clusterOverflow(ctx, profile, uncapped, capped, chosen, visible)
	if err != nil {
		return result, nil, err
	}

	if witness.Refs != nil {
		if err := witness.ValidateScope(ctx, selectedPeople); err != nil {
			return result, nil, err
		}
	}
	person, change, ops, err := e.mergeLocked(ctx, chosen, nil)
	if err != nil {
		return result, nil, err
	}
	result.PersonID, result.Undo = person, ops
	return result, change, nil
}

func (e *Engine) linkedClusterSelection(ctx context.Context, chosen []int64, expected map[int64][]int64, witness ClusterMergeWitness, plans map[int64]*personPlan, snap *snapshot, concealed, excluded map[int64]bool) (ClusterMergeReview, *Change, error) {
	var result ClusterMergeReview
	if witness.Refs == nil {
		return result, nil, ErrSuggestionChanged
	}
	var ids []int64
	for _, id := range chosen {
		if len(expected[id]) == 0 {
			return result, nil, ErrSuggestionChanged
		}
		ids = append(ids, expected[id]...)
	}
	if _, found := snap.byID[ids[0]]; !found {
		return result, nil, ErrSuggestionChanged
	}
	for _, plan := range plans {
		if plan.self || concealed[plan.id] || excluded[plan.id] || len(plan.members) < len(ids) || snap.onlyInMarketplace(plan.members) {
			continue
		}
		if !slices.ContainsFunc(plan.members, func(member int) bool { return snap.idents[member].ID == ids[0] }) {
			continue
		}
		summaries, err := e.loadSummaries(ctx, []int64{plan.id})
		if err != nil {
			return result, nil, err
		}
		summary := summaries[plan.id]
		person, err := e.NearbyContact(ctx, summary)
		if err != nil {
			return result, nil, err
		}
		if person == nil || len(person.Identities) != len(summary.Identities) || !containsReviewIdentities(person, ids, witness.Refs) {
			break
		}
		if err := witness.ValidateScope(ctx, []*PersonSummary{person}); err != nil {
			return result, nil, err
		}
		return ClusterMergeReview{PersonID: plan.id, Undo: []string{}, AlreadyLinked: true}, nil, nil
	}
	return result, nil, ErrSuggestionChanged
}

func alreadyReviewed(expected map[int64][]int64) error {
	if expected != nil {
		return ErrSuggestionChanged
	}
	return errors.New("these contacts have already been reviewed")
}

func sameReviewIdentities(summary *PersonSummary, expected []int64, refs map[int64]Ref) bool {
	return len(summary.Identities) == len(expected) && containsReviewIdentities(summary, expected, refs)
}

func containsReviewIdentities(summary *PersonSummary, expected []int64, refs map[int64]Ref) bool {
	if len(expected) == 0 {
		return false
	}
	remaining := make(map[int64]bool, len(expected))
	for _, id := range expected {
		remaining[id] = true
	}
	if len(remaining) != len(expected) {
		return false
	}
	for _, identity := range summary.Identities {
		if !remaining[identity.ID] {
			continue
		}
		if refs != nil && refs[identity.ID] != (Ref{Network: identity.Network, NativeID: identity.NativeID}) {
			return false
		}
		delete(remaining, identity.ID)
	}
	return len(remaining) == 0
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
