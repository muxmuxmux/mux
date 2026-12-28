package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"most/core/store"
)

func TestReviewClusterMergeTwoEstablishedPeopleKeepsExactChoices(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("whatsapp:fixture", "whatsapp", "first", "Alice Stone")
	second := f.chatIdent("telegram:fixture", "telegram", "second", "Alice Stone")
	third := f.chatIdent("messenger:fixture", "messenger", "third", "Alice Stone")
	fourth := f.chatIdent("signal:fixture", "signal", "fourth", "Alice Stone")
	unchecked := f.chatIdent("linkedin:fixture", "linkedin", "unchecked", "Alice Stone")
	for _, pair := range [][]int64{{first, second}, {third, fourth}} {
		if _, _, err := f.e.Merge(f.ctx, nil, pair); err != nil {
			t.Fatal(err)
		}
	}
	checked := []int64{f.personOf(first), f.personOf(third)}
	rest := []int64{f.personOf(unchecked)}
	if cluster := clusterOf(f.e.Clusters(), checked[0]); cluster == nil || !slices.Contains(cluster.PersonIDs, checked[1]) ||
		!slices.Contains(cluster.PersonIDs, rest[0]) {
		t.Fatal("expected a current suggestion connecting two existing multi-identity people")
	}
	expected := map[int64][]int64{checked[0]: {first, second}, checked[1]: {third, fourth}}
	witness := ClusterMergeWitness{
		Refs: map[int64]Ref{first: {"whatsapp", "first"}, second: {"telegram", "second"},
			third: {"messenger", "third"}, fourth: {"signal", "fourth"}},
		ValidateScope: func(_ context.Context, people []*PersonSummary) error {
			if len(people) != 2 || len(people[0].Identities) != 2 || len(people[1].Identities) != 2 {
				t.Fatal("scope verification did not receive both exact sets of identities")
			}
			return nil
		},
	}
	review, _, err := f.e.ReviewClusterMerge(f.ctx, checked, rest, nil, expected, witness)
	if err != nil || len(review.Undo) != 1 || len(f.person(review.PersonID).Identities) != 4 || f.personOf(unchecked) == review.PersonID {
		t.Fatalf("review did not merge exactly the four selected identities: %v", err)
	}
	if _, err := f.e.UndoOps(f.ctx, review.Undo); err != nil {
		t.Fatal(err)
	}
	if f.personOf(first) != f.personOf(second) || f.personOf(third) != f.personOf(fourth) || f.personOf(first) == f.personOf(third) {
		t.Fatal("undo lost or combined the two previous contact groupings")
	}
}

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
	review, _, err := f.e.ReviewClusterMerge(f.ctx, selected, visible[1:], nil, nil)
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
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, pair, []int64{f.personOf(anchor)}, nil, nil); err == nil || err.Error() != "these contacts have already been reviewed" {
		t.Fatalf("legacy review should reject an existing dismissal, got %v", err)
	}
	expected := map[int64][]int64{pair[0]: {first}, pair[1]: {second}}
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, pair, []int64{f.personOf(anchor)}, nil, expected); !errors.Is(err, ErrSuggestionChanged) {
		t.Fatalf("witnessed review should refresh after an existing dismissal, got %v", err)
	}
	if f.personOf(first) == f.personOf(second) {
		t.Fatal("dismissed contacts merged")
	}
}

func TestReviewClusterMergeDoesNotResurfaceAfterOtherMerges(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-stone", "Alice Stone")
	second := f.chatIdent("telegram:fixture", "telegram", "fixture-stone", "Alice Stone")
	third := f.chatIdent("signal:fixture", "signal", "fixture-stone", "Alice Stone")
	otherPairs := [][2]int64{
		{f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-miller", "Bob Miller"),
			f.chatIdent("telegram:fixture", "telegram", "fixture-miller", "Bob Miller")},
		{f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-watts", "Cora Watts"),
			f.chatIdent("telegram:fixture", "telegram", "fixture-watts", "Cora Watts")},
	}
	f.recompute()
	ctx := WithNearbyProfile(f.ctx, store.EverythingProfile)
	views, err := f.e.ClusterViews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var original *ClusterView
	for _, view := range views {
		if slices.ContainsFunc(view.Persons, func(p *PersonSummary) bool { return p.ID == f.personOf(first) }) {
			original = view
			break
		}
	}
	if original == nil || len(original.Persons) != 3 {
		t.Fatalf("fixture should initially have one three-contact suggestion: %+v", original)
	}
	chosen := make([]int64, 0, len(original.Persons))
	expected := make(map[int64][]int64)
	for _, person := range original.Persons {
		chosen = append(chosen, person.ID)
		for _, identity := range person.Identities {
			expected[person.ID] = append(expected[person.ID], identity.ID)
		}
	}
	if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected); err != nil {
		t.Fatal(err)
	}
	for _, pair := range otherPairs {
		if _, _, err := f.e.ReviewClusterMerge(ctx, []int64{f.personOf(pair[0]), f.personOf(pair[1])}, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	newIdentity := f.chatIdent("instagram:fixture", "instagram", "fixture-stone", "Alice Stone")
	f.recompute()
	if err := f.e.RefreshSuggestions(ctx); err != nil {
		t.Fatal(err)
	}
	canonical, newPerson := f.personOf(first), f.personOf(newIdentity)
	if canonical != f.personOf(second) || canonical != f.personOf(third) {
		t.Fatal("the accepted contact identities no longer share one person")
	}
	views, err = f.e.ClusterViews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var hasNewMatch bool
	for _, view := range views {
		if view.ID == original.ID {
			t.Fatal("the completed suggestion resurfaced")
		}
		for _, pair := range view.Pairs {
			hasNewMatch = hasNewMatch || (slices.Contains(pair[:], canonical) && slices.Contains(pair[:], newPerson))
		}
	}
	if !hasNewMatch {
		t.Fatal("new evidence for the merged contact should still be listed")
	}
	if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected); !errors.Is(err, ErrSuggestionChanged) {
		t.Fatalf("stale review returned %v, expected a refreshable conflict", err)
	}
	ops, err := f.e.Ops(ctx)
	if err != nil || len(ops) != 3 {
		t.Fatalf("stale review changed decisions, ops=%d err=%v", len(ops), err)
	}
}

func TestReviewClusterMergeChecksIdentitiesAtReusedPersonID(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-stone", "Alice Stone")
	second := f.chatIdent("telegram:fixture", "telegram", "fixture-miller", "Bob Miller")
	third := f.chatIdent("signal:fixture", "signal", "fixture-watts", "Cora Watts")
	f.recompute()
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, []int64{f.personOf(first), f.personOf(third)}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	anchor, other := f.personOf(first), f.personOf(second)
	expected := map[int64][]int64{anchor: {first}, other: {second}}
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, []int64{anchor, other}, nil, nil, expected); !errors.Is(err, ErrSuggestionChanged) {
		t.Fatalf("stale identities returned %v, expected a refreshable conflict", err)
	}
	if f.personOf(second) == f.personOf(first) {
		t.Fatal("stale review merged a contact whose identities changed")
	}
}

func TestConfirmReviewedClusterMergeAndUndo(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprintf("archive=%t", archive), func(t *testing.T) {
			f := newFixture(t)
			first := f.chatIdent("gmail:fixture", "gmail", "first@example.com", "Alice", "email:first@example.com")
			second := f.chatIdent("gmail:fixture", "gmail", "second@example.com", "Alice", "email:second@example.com")
			anchor := f.chatIdent("whatsapp:fixture", "whatsapp", "16135550101", "Alice Stone", "phone:+16135550101")
			f.recompute()
			if archive {
				id := strings.Repeat("c", 64)
				if _, err := f.s.DB.ExecContext(f.ctx, `INSERT INTO most_current_archive (id,profile_id,imported_ts) VALUES (?,'global',1)`, id); err != nil {
					t.Fatal(err)
				}
				if _, err := f.s.DB.ExecContext(f.ctx, `INSERT INTO most_archive_contact_decision VALUES (?,'fixture-op',1,'dismiss',?)`, id,
					`{"a":[{"network":"gmail","native_id":"first@example.com"}],"b":[{"network":"gmail","native_id":"second@example.com"}]}`); err != nil {
					t.Fatal(err)
				}
			} else if _, _, err := f.e.DismissClusterOps(f.ctx, []int64{f.personOf(first), f.personOf(second)}); err != nil {
				t.Fatal(err)
			}
			chosen := []int64{f.personOf(first), f.personOf(second), f.personOf(anchor)}
			ctx := WithNearbyProfile(f.ctx, store.GlobalProfile)
			views, err := f.e.ClusterViews(ctx)
			if err != nil || len(views) != 1 || len(views[0].Persons) != 3 {
				t.Fatalf("expected a currently visible three-contact card: %v", err)
			}
			expected := map[int64][]int64{chosen[0]: {first}, chosen[1]: {second}, chosen[2]: {anchor}}
			refs := map[int64]Ref{first: {"gmail", "first@example.com"}, second: {"gmail", "second@example.com"}, anchor: {"whatsapp", "16135550101"}}
			witness := ClusterMergeWitness{Refs: refs, ValidateScope: func(context.Context, []*PersonSummary) error { return nil }}
			before, err := f.e.Ops(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, witness); !errors.Is(err, ErrContactMergeReviewRequired) {
				t.Fatalf("expected explicit review, got %v", err)
			}
			witness.ConfirmReviewed = true
			blocked := witness
			blocked.ValidateScope = func(context.Context, []*PersonSummary) error { return ErrSuggestionChanged }
			if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, blocked); !errors.Is(err, ErrSuggestionChanged) {
				t.Fatalf("changed scope should block confirmation, got %v", err)
			}
			refs[second] = Ref{"gmail", "reassigned@example.com"}
			if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, witness); !errors.Is(err, ErrSuggestionChanged) {
				t.Fatalf("reused identity should block confirmation, got %v", err)
			}
			refs[second] = Ref{"gmail", "second@example.com"}
			if ops, err := f.e.Ops(ctx); err != nil || len(ops) != len(before) {
				t.Fatalf("declined requests wrote merge decisions: %v", err)
			}
			merged, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, witness)
			if err != nil || len(merged.Undo) != 1 || f.personOf(first) != f.personOf(second) || f.personOf(first) != f.personOf(anchor) {
				t.Fatalf("confirmed three-way merge failed: %+v %v", merged, err)
			}
			witness.ConfirmReviewed, witness.CheckLinkedOnly = false, true
			linked, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, witness)
			if err != nil || !linked.AlreadyLinked || linked.PersonID != merged.PersonID || len(linked.Undo) != 0 {
				t.Fatalf("read-back of exact linked identities: %+v %v", linked, err)
			}
			if _, err := f.e.UndoOps(ctx, merged.Undo); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.e.ReviewClusterMerge(ctx, chosen, nil, nil, expected, witness); !errors.Is(err, ErrSuggestionChanged) {
				t.Fatalf("read-only open can no longer find the exact linked contact, got %v", err)
			}
			if f.personOf(first) == f.personOf(second) || f.personOf(first) == f.personOf(anchor) || f.personOf(second) == f.personOf(anchor) {
				t.Fatal("undo did not restore the original separate people")
			}
			if archive {
				var count int
				if err := f.s.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_archive_contact_decision`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("archive review was changed: %d %v", count, err)
				}
			}
		})
	}
}

func TestConfirmReviewedClusterMergeCannotUndoLocalSplit(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("gmail:fixture", "gmail", "first@example.com", "Alice", "email:first@example.com")
	second := f.chatIdent("telegram:fixture", "telegram", "201", "Alice Stone")
	f.recompute()
	person, _, err := f.e.Merge(f.ctx, []int64{f.personOf(first), f.personOf(second)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.e.Split(f.ctx, person, []int64{second}); err != nil {
		t.Fatal(err)
	}
	chosen := []int64{f.personOf(first), f.personOf(second)}
	expected := map[int64][]int64{chosen[0]: {first}, chosen[1]: {second}}
	witness := ClusterMergeWitness{
		Refs:            map[int64]Ref{first: {"gmail", "first@example.com"}, second: {"telegram", "201"}},
		ConfirmReviewed: true, ValidateScope: func(context.Context, []*PersonSummary) error { return nil },
	}
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, chosen, nil, nil, expected, witness); !errors.Is(err, ErrContactMergeKeptApart) {
		t.Fatalf("confirmed suggestion must keep the local split: %v", err)
	}
}

func TestReviewAlreadyLinkedAfterThreeWayContactExpands(t *testing.T) {
	f := newFixture(t)
	first := f.chatIdent("gmail:fixture", "gmail", "first@example.com", "Avery", "email:first@example.com")
	second := f.chatIdent("telegram:fixture", "telegram", "fixture-second", "Avery")
	third := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-third", "Avery")
	extra := f.chatIdent("gmail:fixture", "gmail", "fourth@example.com", "Morgan", "email:fourth@example.com")
	f.recompute()
	chosen := []int64{f.personOf(first), f.personOf(second), f.personOf(third)}
	expected := map[int64][]int64{chosen[0]: {first}, chosen[1]: {second}, chosen[2]: {third}}
	refs := map[int64]Ref{first: {"gmail", "first@example.com"}, second: {"telegram", "fixture-second"}, third: {"whatsapp", "fixture-third"}}
	merged, _, err := f.e.Merge(f.ctx, chosen, nil)
	if err != nil {
		t.Fatal(err)
	}
	canonical, _, err := f.e.Merge(f.ctx, []int64{merged, f.personOf(extra)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.e.Ops(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	witness := ClusterMergeWitness{Refs: refs, ValidateScope: func(_ context.Context, people []*PersonSummary) error {
		if len(people) != 1 || people[0].ID != canonical || len(people[0].Identities) != 4 {
			t.Fatalf("scope must receive the whole linked contact: %+v", people)
		}
		return nil
	}}
	for _, checkOnly := range []bool{false, true} {
		witness.CheckLinkedOnly = checkOnly
		result, change, err := f.e.ReviewClusterMerge(f.ctx, chosen, nil, nil, expected, witness)
		if err != nil || change != nil || !result.AlreadyLinked || result.PersonID != canonical || len(result.Undo) != 0 {
			t.Fatalf("checkOnly=%v: expected read-only canonical contact, got %+v, %v", checkOnly, result, err)
		}
	}
	blocked := witness
	blocked.ValidateScope = func(context.Context, []*PersonSummary) error { return ErrContactMergeOutsideProfile }
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, chosen, nil, nil, expected, blocked); !errors.Is(err, ErrContactMergeOutsideProfile) {
		t.Fatalf("an expanded contact outside the active profile must stay unavailable: %v", err)
	}
	refs[second] = Ref{"telegram", "reassigned-id"}
	if _, _, err := f.e.ReviewClusterMerge(f.ctx, chosen, nil, nil, expected, witness); !errors.Is(err, ErrSuggestionChanged) {
		t.Fatalf("the same local identity ID cannot establish a changed provider reference: %v", err)
	}
	if after, err := f.e.Ops(f.ctx); err != nil || len(after) != len(before) {
		t.Fatalf("recovering or rejecting an already linked selection must not write an operation: %v", err)
	}
}
