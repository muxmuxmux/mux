package store

import (
	"context"
	"testing"
)

func TestLabelsOnThreadsAndHubFilter(t *testing.T) {
	ctx := context.Background()
	f := newCuratedFixture(t)
	s := f.s
	pid, gid := PersonThreadID(f.person), ConversationThreadID(f.group)

	family, err := s.CreateLabel(ctx, "Family", "green")
	if err != nil {
		t.Fatal(err)
	}
	climbing, _ := s.CreateLabel(ctx, "Climbing", "blue")
	if _, err = s.CreateLabel(ctx, "family", "red"); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err = s.CreateLabel(ctx, "X", "magenta"); err == nil {
		t.Fatal("unknown colour accepted")
	}
	if _, err = s.CreateLabel(ctx, "  ", "red"); err == nil {
		t.Fatal("empty name accepted")
	}

	_ = s.SetThreadLabels(ctx, pid, []int64{family.ID, climbing.ID})
	_ = s.SetThreadLabels(ctx, gid, []int64{family.ID})
	if th := f.thread(t, HubFilter{}, pid); len(th.Labels) != 2 || th.Labels[0] != climbing.ID {
		t.Fatalf("person labels = %v", th.Labels)
	}
	threads, _ := s.ListThreads(ctx, HubFilter{LabelIDs: []int64{climbing.ID}})
	if len(threads) != 1 || threads[0].ID != pid {
		t.Fatalf("climbing filter = %+v", threads)
	}
	threads, _ = s.ListThreads(ctx, HubFilter{LabelIDs: []int64{family.ID}})
	if len(threads) != 2 {
		t.Fatalf("family filter = %d threads", len(threads))
	}
	labels, _ := s.ListLabels(ctx)
	if len(labels) != 2 || labels[0].Name != "Climbing" || labels[0].Threads != 1 || labels[1].Threads != 2 {
		t.Fatalf("labels = %+v", labels)
	}

	// Setting replaces; renaming and recolouring keep the threads.
	_ = s.SetThreadLabels(ctx, pid, []int64{climbing.ID})
	if th := f.thread(t, HubFilter{}, pid); len(th.Labels) != 1 || th.Labels[0] != climbing.ID {
		t.Fatalf("after set = %v", th.Labels)
	}
	if err = s.UpdateLabel(ctx, climbing.ID, "Bouldering", "purple"); err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateLabel(ctx, climbing.ID, "Family", "purple"); err == nil {
		t.Fatal("rename onto an existing name accepted")
	}
	l, _ := s.GetLabel(ctx, climbing.ID)
	if l.Name != "Bouldering" || l.Color != "purple" {
		t.Fatalf("label = %+v", l)
	}
	// Deleting a label takes it off every thread and deletes no chat.
	_ = s.DeleteLabel(ctx, family.ID)
	if th := f.thread(t, HubFilter{}, gid); th == nil || len(th.Labels) != 0 {
		t.Fatalf("group after delete = %+v", th)
	}
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM most_label_thread WHERE label_id = ?`, family.ID).Scan(&n)
	if n != 0 {
		t.Fatal("label rows left")
	}
}

// Two labels cannot share a name in any capitalisation, for letters outside ASCII too.
func TestLabelNamesAreUniqueInAnyCapitalisation(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	school, err := s.CreateLabel(ctx, "Škola", "green")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"škola", "ŠKOLA", "Škola"} {
		if _, err = s.CreateLabel(ctx, name, "red"); err == nil {
			t.Fatalf("duplicate name %q accepted", name)
		}
	}
	plain, err := s.CreateLabel(ctx, "Skola", "blue")
	if err != nil {
		t.Fatalf("a different name was refused: %v", err)
	}
	if err = s.UpdateLabel(ctx, plain.ID, "ŠKOLA", "blue"); err == nil {
		t.Fatal("rename onto an existing name accepted")
	}
	if err = s.UpdateLabel(ctx, school.ID, "ŠKOLA", "teal"); err != nil {
		t.Fatalf("a label could not change its own capitalisation: %v", err)
	}

	// Labels that already share a name can still be recoloured.
	res, err := s.DB.ExecContext(ctx, `INSERT INTO most_label (name, color, created_ts, updated_ts) VALUES ('école', 'red', 1, 1), ('École', 'red', 1, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := res.LastInsertId()
	if err = s.UpdateLabel(ctx, second, "École", "purple"); err != nil {
		t.Fatalf("recolouring a label that keeps its name: %v", err)
	}
	if l, _ := s.GetLabel(ctx, second); l == nil || l.Color != "purple" {
		t.Fatalf("label = %+v", l)
	}
}
