package people

import (
	"strings"
	"testing"

	"most/core/store"
)

const (
	liAccount   = "linkedin:alice-fixture"
	liOther     = "linkedin:other-fixture"
	liProfileIn = "https://www.linkedin.com/in/"
)

// importConnections imports LinkedIn connections for an account, each as {native suffix, name,
// profile slug}.
func (f *fixture) importConnections(owner string, rows ...[3]string) map[string]int64 {
	f.t.Helper()
	if err := f.s.UpsertAccount(f.ctx, &store.Account{ID: owner, Network: "linkedin", Kind: "chat"}); err != nil {
		f.t.Fatal(err)
	}
	entries := make([]store.DirectoryEntry, len(rows))
	for i, r := range rows {
		entries[i] = store.DirectoryEntry{Network: "linkedin", NativeID: "owner/" + owner + "/" + r[0], Name: r[1],
			Relation: "connection", Extra: map[string]string{"export_url": liProfileIn + r[2]}}
	}
	receipt := store.LinkedInArchiveReceipt{ContentHash: strings.Repeat("c", 64)}
	if _, _, err := f.s.ReplaceLinkedInArchive(f.ctx, owner, entries, nil, nil, receipt); err != nil {
		f.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, r := range rows {
		var id int64
		if err := f.s.DB.QueryRow(`SELECT id FROM most_identity WHERE native_id = ?`, "owner/"+owner+"/"+r[0]).Scan(&id); err != nil {
			f.t.Fatal(err)
		}
		out[r[0]] = id
	}
	return out
}

// liveProfile is a live LinkedIn identity known from a search or lookup, with an optional handle.
func (f *fixture) liveProfile(account, origin, memberID, name, handle string) int64 {
	f.t.Helper()
	id := f.dirIdent(account, origin, "", "linkedin", memberID, name)
	if handle != "" {
		if err := f.s.SetIdentityHandle(f.ctx, id, handle); err != nil {
			f.t.Fatal(err)
		}
	}
	return id
}

func (f *fixture) suggestionReason(a, b int64) string {
	pa, pb := f.personOf(a), f.personOf(b)
	for _, s := range f.e.Suggestions() {
		if (s.PersonIDs[0] == pa && s.PersonIDs[1] == pb) || (s.PersonIDs[0] == pb && s.PersonIDs[1] == pa) {
			return s.Reason
		}
	}
	return ""
}

func TestLinkedInPublicSlugLinksLiveProfileToImportedConnection(t *testing.T) {
	f := newFixture(t)
	imported := f.importConnections(liAccount,
		[3]string{"bob", "Bob Example", "bob-example-1a2b"},
		[3]string{"carol-1", "Carol Example", "carol-shared"},
		[3]string{"carol-2", "Carol Sample", "carol-shared"},
		[3]string{"dave", "Dave Example", "ACoAADave1"},
	)
	other := f.importConnections(liOther, [3]string{"bob", "Bob Example", "bob-example-1a2b"})
	bob := f.liveProfile(liAccount, store.OriginSearch, "ACoAABob1", "Bob Example", "Bob-Example-1A2B")
	carol := f.liveProfile(liAccount, store.OriginSearch, "ACoAACarol1", "Carol Example", "carol-shared")
	// A handle that is only the member ID is not a public slug.
	dave := f.liveProfile(liAccount, store.OriginSearch, "ACoAADave1", "Dave Example", "ACoAADave1")
	f.recompute()

	if f.personOf(bob) != f.personOf(imported["bob"]) {
		t.Fatal("the live profile did not join the imported connection with its public slug")
	}
	if f.personOf(bob) == f.personOf(other["bob"]) {
		t.Error("another account's import was linked")
	}
	if f.personOf(carol) == f.personOf(imported["carol-1"]) || f.personOf(carol) == f.personOf(imported["carol-2"]) {
		t.Error("a slug shared by two imported connections was linked")
	}
	if f.personOf(dave) == f.personOf(imported["dave"]) {
		t.Error("a member ID handle was linked as a public slug")
	}

	// A split pair is never re-linked by the slug.
	if _, _, err := f.e.Split(f.ctx, f.personOf(bob), []int64{bob}); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	if f.personOf(bob) == f.personOf(imported["bob"]) {
		t.Error("the slug re-linked a split pair")
	}
}

func TestOpenedLinkedInProfileSuggestedAgainstSameNameConnection(t *testing.T) {
	f := newFixture(t)
	imported := f.importConnections(liAccount,
		[3]string{"erin", "Erin Example", "erin-example"},
		[3]string{"frank", "Frank Example", "frank-example"},
		[3]string{"grace-1", "Grace Example", "grace-example"},
		[3]string{"grace-2", "Grace Example", "grace-example-2"},
		[3]string{"heidi", "Heidi", "heidi"},
	)
	// The connection belongs to a known person with a chat, as when the user merged it.
	chat := f.chatIdent("whatsapp:1", "whatsapp", "16135550111", "Erin", "phone:+16135550111")
	f.recompute()
	if _, _, err := f.e.Merge(f.ctx, nil, []int64{chat, imported["erin"]}); err != nil {
		t.Fatal(err)
	}
	erin := f.liveProfile(liAccount, store.OriginLookup, "ACoAAErin1", "Erin Example", "")
	frankSearch := f.liveProfile(liAccount, store.OriginSearch, "ACoAAFrank1", "Frank Example", "")
	grace := f.liveProfile(liAccount, store.OriginLookup, "ACoAAGrace1", "Grace Example", "")
	heidi := f.liveProfile(liAccount, store.OriginLookup, "ACoAAHeidi1", "Heidi", "")
	otherErin := f.liveProfile(liOther, store.OriginLookup, "ACoAAErin2", "Erin Example", "")
	f.recompute()

	if got := f.suggestionReason(erin, chat); got != linkedInNameReason {
		t.Fatalf("opened profile reason = %q, want %q", got, linkedInNameReason)
	}
	for _, s := range f.e.Suggestions() {
		if s.Reason == linkedInNameReason && s.Score != linkedInNameScore {
			t.Errorf("score = %d", s.Score)
		}
	}
	if f.suggested(frankSearch, imported["frank"]) {
		t.Error("a search result the user never opened was suggested")
	}
	if f.suggested(grace, imported["grace-1"]) || f.suggested(grace, imported["grace-2"]) {
		t.Error("a name shared by two imported connections was suggested")
	}
	if f.suggested(heidi, imported["heidi"]) {
		t.Error("a one-word name was suggested")
	}
	if f.suggested(otherErin, chat) {
		t.Error("another account's opened profile was suggested")
	}

	// Dismissing it keeps it dismissed.
	var id string
	for _, s := range f.e.Suggestions() {
		if s.Reason == linkedInNameReason {
			id = s.ID
		}
	}
	if _, err := f.e.Dismiss(f.ctx, id); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	if f.suggested(erin, chat) {
		t.Error("a dismissed suggestion came back")
	}
}
