package followupsync

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

var (
	writerA = strings.Repeat("a", 64)
	writerB = strings.Repeat("b", 64)
	record  = strings.Repeat("c", 32)
)

func edit(writer string, sequence int64, seen Clock, patch map[Field]Value) Operation {
	return Operation{Record: record, Dot: Dot{Writer: writer, Sequence: sequence}, Seen: seen, Patch: patch}
}

func apply(t *testing.T, operations ...Operation) State {
	t.Helper()
	var state State
	for _, op := range operations {
		if err := state.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func TestFollowupSyncConvergesOfflineEditsInEitherOrder(t *testing.T) {
	create := edit(writerA, 1, nil, map[Field]Value{Title: {Text: "Plan the sample event"}, Lifecycle: {Text: "open"}})
	a := edit(writerA, 2, Clock{writerA: 1}, map[Field]Value{Title: {Text: "Plan the fictional concert"}})
	b := edit(writerB, 1, Clock{writerA: 1}, map[Field]Value{Due: {Timestamp: 1800000000000}, Progress: {Text: "Venue chosen"}})
	first := apply(t, create, a, b, a, b)
	second := apply(t, b, a, create, b, create)
	if !reflect.DeepEqual(first, second) || len(first.Conflicts(record)) != 0 {
		t.Fatal("independent field edits failed to converge across reorder and replay")
	}
	title, _ := first.Value(Title)
	due, _ := first.Value(Due)
	progress, _ := first.Value(Progress)
	if title != a.Patch[Title] || due != b.Patch[Due] || progress != b.Patch[Progress] {
		t.Fatal("reconciliation discarded a disjoint offline edit")
	}
}

func TestFollowupSyncKeepsConcurrentVariantsAndClosesAgainstStaleReopen(t *testing.T) {
	create := edit(writerA, 1, nil, map[Field]Value{Title: {Text: "Sample"}, Lifecycle: {Text: "open"}, Progress: {Text: "Planning"}})
	a := edit(writerA, 2, Clock{writerA: 1}, map[Field]Value{
		Lifecycle: {Text: "dismissed", Timestamp: 1800000000000}, Progress: {Text: "First original"},
	})
	b := edit(writerB, 1, Clock{writerA: 1}, map[Field]Value{
		Lifecycle: {Text: "waiting"}, Progress: {Text: "Second original"},
	})
	first, second := apply(t, create, a, b), apply(t, b, create, a, b)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("concurrent values depend on delivery order")
	}
	conflicts := first.Conflicts(record)
	if len(conflicts) != 2 || conflicts[0].Field != Lifecycle || conflicts[1].Field != Progress ||
		len(conflicts[1].Variants) != 2 || conflicts[1].Variants[0].Value == conflicts[1].Variants[1].Value {
		t.Fatal("lost lifecycle or original competing text values")
	}
	lifecycle, _ := first.Value(Lifecycle)
	if lifecycle != a.Patch[Lifecycle] {
		t.Fatal("a competing open state resurrected a dismissed follow-up")
	}
	resolved := edit(writerA, 3, first.Seen, map[Field]Value{Lifecycle: {Text: "open"}, Progress: {Text: "Reviewed combined update"}})
	first = apply(t, resolved, b, a, create)
	if len(first.Conflicts(record)) != 0 {
		t.Fatal("replay resurrected a causally resolved conflict")
	}
	lifecycle, _ = first.Value(Lifecycle)
	if lifecycle.Text != "open" {
		t.Fatal("explicit reopen that observes the closure should take effect")
	}
}

func TestFollowupSyncRejectsInvalidWireAndIgnoresIdenticalVariants(t *testing.T) {
	const text = "Same edit"
	a := edit(writerA, 1, nil, map[Field]Value{Progress: {Text: text}})
	b := edit(writerB, 1, nil, map[Field]Value{Progress: {Text: text}})
	if got := apply(t, a, b).Conflicts(record); len(got) != 0 {
		t.Fatal("identical concurrent edits need no model invocation")
	}
	raw, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(a, decoded) {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, err := Decode(append(raw, '\n')); !errors.Is(err, ErrInvalid) {
		t.Fatal("noncanonical operation entered the authenticated journal")
	}
	for _, malformed := range []Operation{
		edit(writerA, 2, nil, map[Field]Value{Field("account_id"): {Text: "fixture"}}),
		edit(writerA, 2, Clock{writerA: 2}, map[Field]Value{Title: {Text: "Circular context"}}),
		edit(writerA, 2, nil, map[Field]Value{Lifecycle: {Text: "dismissed"}}),
		edit(writerA, 2, nil, map[Field]Value{Content: {Text: strings.Repeat("x", 16001)}}),
	} {
		if _, err := malformed.Encode(); !errors.Is(err, ErrInvalid) {
			t.Fatal("malformed or unsupported change was accepted")
		}
	}
}
