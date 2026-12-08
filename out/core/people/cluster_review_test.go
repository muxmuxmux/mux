package people

import (
	"fmt"
	"slices"
	"testing"
)

func TestReviewClusterMergeUsesOnlyExactOverflowAndUndoesOnlyItsMerge(t *testing.T) {
	f := newFixture(t)
	anchor := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-anchor", "Alice Stone", "phone:+16135550101")
	var members []int64
	for i := range 3 {
		address := fmt.Sprintf("fixture%d@example.com", i)
		members = append(members, f.chatIdent("gmail:fixture", "gmail", address, "Alice", "email:"+address))
	}
	for i := range 2 {
		members = append(members, f.chatIdent("signal:fixture", "signal", fmt.Sprintf("fixture-stone-%d", i), "Stone"))
	}
	f.recompute()
	anchorPerson := f.personOf(anchor)
	cluster := clusterOf(f.e.Clusters(), anchorPerson)
	if cluster == nil || len(cluster.PersonIDs) != 4 {
		t.Fatalf("expected three visible pairs at the cap, got %+v", cluster)
	}
	var visible, hidden []int64
	for _, id := range members {
		person := f.personOf(id)
		if slices.Contains(cluster.PersonIDs, person) {
			visible = append(visible, person)
		} else {
			hidden = append(hidden, person)
		}
	}
	slices.Sort(hidden)
	selected := []int64{anchorPerson, visible[0]}
	review, _, err := f.e.ReviewClusterMerge(f.ctx, selected, visible[1:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(review.Overflow, hidden) || len(review.Undo) != 1 {
		t.Fatalf("overflow %v, expected %v; undo ops %d", review.Overflow, hidden, len(review.Undo))
	}
	ops, err := loadOps(f.ctx, f.s.DB)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Kind != OpMerge {
		t.Fatalf("unchecked contacts acquired decisions: %+v", ops)
	}
	views, err := f.e.ClusterViews(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	exposed := 0
	for _, view := range views {
		for _, pair := range view.Pairs {
			if pair[0] == review.PersonID && slices.Contains(hidden, pair[1]) ||
				pair[1] == review.PersonID && slices.Contains(hidden, pair[0]) {
				exposed++
			}
		}
	}
	if exposed == 0 {
		t.Fatal("expected at least one current pair to an overflow contact")
	}
	if _, err := f.e.UndoOps(f.ctx, review.Undo); err != nil {
		t.Fatal(err)
	}
	recovered := clusterOf(f.e.Clusters(), f.personOf(anchor))
	if recovered == nil || recovered.ID != cluster.ID {
		t.Fatal("undo did not restore the original card")
	}
}

func TestReviewClusterMergeCannotCrossDismissedPairInAConnectedCard(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("gmail:fixture", "gmail", "first@example.com", "Alice", "email:first@example.com")
	second := f.chatIdent("gmail:fixture", "gmail", "second@example.com", "Alice", "email:second@example.com")
	anchor := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-anchor", "Alice Stone", "phone:+16135550101")
	f.recompute()
	pair := []int64{f.personOf(first), f.personOf(second)}
	if _, _, err := f.e.DismissClusterOps(f.ctx, pair); err != nil {
		t.Fatal(err)
	}
	if cluster := clusterOf(f.e.Clusters(), f.personOf(anchor)); cluster == nil || len(cluster.PersonIDs) != 3 {
		t.Fatalf("fixture should remain a connected card: %+v", cluster)
	}
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, pair, []int64{f.personOf(anchor)}, nil); err == nil {
		t.Fatal("review crossed an existing dismissal")
	}
	if f.personOf(first) == f.personOf(second) {
		t.Fatal("dismissed contacts merged")
	}
}
