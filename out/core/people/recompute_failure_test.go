package people

import "testing"

// People are not suggested while it is unknown who is hidden (people.md "Hide").
func TestSuggestionsNeedTheHiddenList(t *testing.T) {
	f := newFixture(t)
	f.chatIdent("whatsapp:1", "whatsapp", "16135550101", "Alice Example", "phone:+16135550101")
	f.chatIdent("telegram:1", "telegram", "301", "Alice Example")
	f.recompute()
	if len(f.suggestionIDs()) != 1 {
		t.Fatal("fixture: no suggestion")
	}
	if _, err := f.s.DB.Exec(`DROP TABLE most_person_mark`); err != nil {
		t.Fatal(err)
	}
	if err := f.e.RefreshSuggestions(f.ctx); err == nil {
		t.Fatal("suggestions were rebuilt without the hidden list")
	}
}

// What a recomputation wrote before a later step failed is reported by the next one, so the app
// still hears about it.
func TestAFailedRecomputationIsReportedByTheNext(t *testing.T) {
	f := newFixture(t)
	f.chatIdent("whatsapp:1", "whatsapp", "16135550101", "Alice Example", "phone:+16135550101")
	rename := func(from, to string) {
		t.Helper()
		if _, err := f.s.DB.Exec(`ALTER TABLE ` + from + ` RENAME TO ` + to); err != nil {
			t.Fatal(err)
		}
	}
	rename("most_person_mark", "fixture_mark")
	if _, err := f.e.Recompute(f.ctx); err == nil {
		t.Fatal("the recomputation did not fail")
	}
	if len(f.groups()) != 1 {
		t.Fatalf("fixture: the people were not written before the failure: %v", f.groups())
	}
	rename("fixture_mark", "most_person_mark")
	if c := f.recompute(); !c.Persons {
		t.Errorf("the new person is not reported: %+v", c)
	}
	if c := f.recompute(); !c.Empty() {
		t.Errorf("a change is reported twice: %+v", c)
	}
}
