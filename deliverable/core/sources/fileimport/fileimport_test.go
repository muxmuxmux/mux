package fileimport

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"most/core/people"
	"most/core/store"
)

const connections = "\xef\xbb\xbfNotes:\n\"When exporting your connection data, you may notice that some of the email addresses are missing.\"\n\n" +
	"First Name,Last Name,URL,Email Address,Company,Position,Connected On\n" +
	"Nadja,Ford,https://www.linkedin.com/in/nadjaford,nadja@example.com,Acme,CTO,01 Jan 2024\n" +
	"Eve,Roe,https://www.linkedin.com/in/everoe/,,Beta,Dev,02 Feb 2025\n"

func TestParseLinkedIn(t *testing.T) {
	cs, err := ParseLinkedIn([]byte(connections))
	if err != nil || len(cs) != 2 {
		t.Fatalf("%+v %v", cs, err)
	}
	if cs[0].Name != "Nadja Ford" || cs[0].Key != "nadjaford" || len(cs[0].Emails) != 1 || cs[1].Key != "everoe" || len(cs[1].Emails) != 0 {
		t.Errorf("%+v", cs)
	}
	if _, err = ParseLinkedIn([]byte("a,b\n1,2")); err == nil {
		t.Error("a random CSV parsed")
	}
}

func TestParseFacebook(t *testing.T) {
	// Facebook escapes UTF-8 bytes: "Ň" is Å\u0087.
	cs, err := ParseFacebook([]byte(`{"friends_v2":[{"name":"Å\u0087adja Bell","timestamp":1},{"name":"Eve Roe"}]}`))
	if err != nil || len(cs) != 2 || cs[0].Name != "Ňadja Bell" {
		t.Fatalf("%+v %v", cs, err)
	}
}

// TestImportLinksByName: imported connections are cards, so a LinkedIn identity with the same unique
// full name joins the card's person, and the export's email links an email identity.
func TestImportLinksByName(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st := store.New(db)
	if err = st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	li, _, _ := st.EnsureIdentity(ctx, "linkedin", "ACoAA1", "")
	_ = st.SetIdentityName(ctx, li, "Nadja Ford")
	mail, _, _ := st.EnsureIdentity(ctx, "gmail", "nadja@example.com", "")
	_ = st.AddIdentityKey(ctx, mail, "email", "nadja@example.com")
	res, err := Import(ctx, st, LinkedIn, []byte(connections))
	if err != nil || res.Cards != 2 {
		t.Fatalf("import: %+v %v", res, err)
	}
	e := people.NewEngine(st)
	if _, err = e.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var a, b int64
	_ = db.QueryRow(`SELECT person_id FROM most_person_identity WHERE identity_id = ?`, li).Scan(&a)
	_ = db.QueryRow(`SELECT person_id FROM most_person_identity WHERE identity_id = ?`, mail).Scan(&b)
	if a == 0 || a != b {
		t.Errorf("LinkedIn %d and email %d not one person", a, b)
	}
	if res, err = Remove(ctx, st, LinkedIn); err != nil || res.Removed != 2 {
		t.Errorf("remove: %+v %v", res, err)
	}
}
