package people

import (
	"slices"
	"testing"

	"most/core/store"
)

// People results come by tier, then a match at the start of a word, then recent activity, then name
// (directory.md "Results").
func TestSortPeopleOrder(t *testing.T) {
	directory := func(id int64, name, origin, relation string) *PersonSummary {
		return &PersonSummary{ID: id, DisplayName: name, Tier: TierDirectory,
			Identities: []*IdentityInfo{{Sources: []*store.IdentitySource{{Origin: origin, Relation: relation}}}}}
	}
	want := []*PersonSummary{
		{ID: 1, DisplayName: "Zoé Ali", Tier: TierEngaged, LastActivityTS: 20},
		{ID: 2, DisplayName: "ALICE Moss", Tier: TierEngaged, LastActivityTS: 10},
		{ID: 3, DisplayName: "Natalie Reed", Tier: TierEngaged, LastActivityTS: 90},
		{ID: 4, DisplayName: "Alina Moss", Tier: TierCard, LastActivityTS: 0},
		{ID: 5, DisplayName: "Alina Moss", Tier: TierCard, LastActivityTS: 0},
		{ID: 6, DisplayName: "Alina Reed", Tier: TierCard, LastActivityTS: 0},
		directory(7, "Ali Friend", store.OriginDirectory, "friend"),
		directory(8, "Ali Member", store.OriginDirectory, "member"),
		directory(9, "Ali Found", store.OriginSearch, ""),
	}
	got := slices.Clone(want)
	slices.Reverse(got)
	SortPeople(got, "ali")
	if !slices.Equal(got, want) {
		var ids []int64
		for _, p := range got {
			ids = append(ids, p.ID)
		}
		t.Fatalf("order: %v", ids)
	}
}
