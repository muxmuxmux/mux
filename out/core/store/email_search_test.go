package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakeMail struct {
	native, account, fromName, fromAddr, subject, text string
	to                                                 []string
	ts                                                 int64
}

func seedMail(t *testing.T, s *Store, mails []fakeMail) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	ids := map[string]int64{}
	for _, a := range []string{"gmail:me@example.com", "imap:work@example.com"} {
		if err := s.UpsertAccount(ctx, &Account{ID: a, Kind: "email", Network: "gmail", RemoteName: a}); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range mails {
		conv, _, err := s.EnsureConversation(ctx, m.account+"/thread/"+m.native, m.account, "email_thread")
		if err != nil {
			t.Fatal(err)
		}
		sender, _, err := s.EnsureIdentity(ctx, "email", m.fromAddr, "")
		if err != nil {
			t.Fatal(err)
		}
		_ = s.SetIdentityName(ctx, sender, m.fromName)
		var to []map[string]string
		for _, addr := range m.to {
			to = append(to, map[string]string{"addr": addr})
		}
		payload, _ := json.Marshal(map[string]any{"subject": m.subject, "text": m.text,
			"from": map[string]string{"name": m.fromName, "addr": m.fromAddr}, "to": to})
		summary := m.subject + " — " + m.text
		if len(summary) > 320 {
			summary = summary[:320]
		}
		it := &Item{AccountID: m.account, ConversationID: conv, Kind: "email", NativeID: m.native, TS: m.ts,
			Summary: summary, Payload: payload, SenderIdentityID: &sender}
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
		for _, addr := range m.to {
			rid, _, _ := s.EnsureIdentity(ctx, "email", addr, "")
			_ = s.AddItemIdentity(ctx, it.ID, rid, "to")
		}
		ids[m.native] = it.ID
	}
	return ids
}

func syntheticMailbox(t *testing.T) (*Store, map[string]int64) {
	s := openTest(t)
	long := strings.Repeat("Weekly notes and filler text. ", 30) + "The parking permit number is in the attachment."
	return s, seedMail(t, s, []fakeMail{
		{"m1", "gmail:me@example.com", "Alice Example", "alice@example.com", "Lunch on Friday", "Shall we meet at noon?", []string{"me@example.com"}, 1000},
		{"m2", "gmail:me@example.com", "Bob Example", "bob@example.com", "Invoice 4471", "Please find the invoice attached.", []string{"me@example.com"}, 2000},
		{"m3", "imap:work@example.com", "Alice Example", "alice@example.com", "Quarterly report", long, []string{"work@example.com", "carol@example.com"}, 3000},
		{"m4", "gmail:me@example.com", "Me", "me@example.com", "Re: Lunch on Friday", "Noon works.", []string{"alice@example.com"}, 4000},
		{"m5", "gmail:me@example.com", "Shop", "orders@shop.example.com", "Your order has shipped", "Tracking inside.", []string{"me@example.com"}, 5000},
	})
}

func hitNatives(ids map[string]int64, h EmailHits) []string {
	by := map[int64]string{}
	for k, v := range ids {
		by[v] = k
	}
	var out []string
	for _, id := range h.IDs {
		out = append(out, by[id])
	}
	return out
}

func TestSearchEmailShapes(t *testing.T) {
	s, ids := syntheticMailbox(t)
	ctx := context.Background()
	cases := []struct {
		name string
		q    EmailQuery
		want string
	}{
		{"newest with no query", EmailQuery{Limit: 2}, "m5,m4"},
		{"sender by first name", EmailQuery{From: "alice"}, "m3,m1"},
		{"sender by address", EmailQuery{From: "bob@example.com"}, "m2"},
		{"sender by domain", EmailQuery{From: "shop.example.com"}, "m5"},
		{"recipient", EmailQuery{To: "carol"}, "m3"},
		{"subject", EmailQuery{Subject: "invoice"}, "m2"},
		{"natural language words", EmailQuery{Words: "the email from Alice about lunch"}, "m4,m1"},
		{"word deep in a long body", EmailQuery{Words: "parking permit"}, "m3"},
		{"address as a word", EmailQuery{Words: "bob@example.com"}, "m2"},
		{"account filter", EmailQuery{From: "alice", AccountIDs: []string{"gmail:me@example.com"}}, "m1"},
		{"date range", EmailQuery{SinceTS: 2000, UntilTS: 4000}, "m3,m2"},
		{"punctuation and case", EmailQuery{Words: "INVOICE #4471!"}, "m2"},
	}
	for _, c := range cases {
		h, err := s.SearchEmail(ctx, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := strings.Join(hitNatives(ids, h), ","); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestSearchEmailRelaxesToAnyWord(t *testing.T) {
	s, ids := syntheticMailbox(t)
	h, err := s.SearchEmail(context.Background(), EmailQuery{Words: "invoice from Zed"})
	if err != nil {
		t.Fatal(err)
	}
	if !h.AnyWord || strings.Join(hitNatives(ids, h), ",") != "m2" {
		t.Fatalf("relaxed %v hits %v", h.AnyWord, hitNatives(ids, h))
	}
}

func TestSearchEmailPages(t *testing.T) {
	s, ids := syntheticMailbox(t)
	ctx := context.Background()
	first, _ := s.SearchEmail(ctx, EmailQuery{Limit: 2})
	last, _ := s.GetItem(ctx, first.IDs[1])
	next, _ := s.SearchEmail(ctx, EmailQuery{Limit: 2, BeforeTS: last.TS, BeforeID: last.ID})
	if got := strings.Join(hitNatives(ids, next), ","); got != "m3,m2" {
		t.Fatalf("page 2 %q", got)
	}
}

func TestEmailWords(t *testing.T) {
	got := strings.Join(EmailWords("Find the latest EMAIL from alice@example.com about 'Invoice', please!"), "|")
	if got != "alice@example.com|invoice" {
		t.Fatalf("%q", got)
	}
}

// A later page of a search that matched every word stops when those matches run out. It does not
// continue with email that matches only some of the words.
func TestSearchEmailKeepsEveryWordOnLaterPages(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	ids := seedMail(t, s, []fakeMail{
		{"p1", "gmail:me@example.com", "Bob Example", "bob@example.com", "Lunch menu", "See attached.", []string{"me@example.com"}, 1000},
		{"p2", "gmail:me@example.com", "Alice Example", "alice@example.com", "Quarterly report", "Numbers inside.", []string{"me@example.com"}, 2000},
		{"p3", "gmail:me@example.com", "Alice Example", "alice@example.com", "Lunch on Friday", "Shall we meet at noon?", []string{"me@example.com"}, 3000},
		{"p4", "gmail:me@example.com", "Alice Example", "alice@example.com", "Lunch moved", "Now at one.", []string{"me@example.com"}, 4000},
	})
	page := func(words string, before *Item) EmailHits {
		t.Helper()
		q := EmailQuery{Words: words, Limit: 2}
		if before != nil {
			q.BeforeTS, q.BeforeID = before.TS, before.ID
		}
		h, err := s.SearchEmail(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := page("alice lunch", nil)
	if got := strings.Join(hitNatives(ids, first), ","); got != "p4,p3" || first.AnyWord {
		t.Fatalf("page 1 %q, any word %v", got, first.AnyWord)
	}
	last, err := s.GetItem(ctx, first.IDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if next := page("alice lunch", last); len(next.IDs) != 0 || next.AnyWord {
		t.Fatalf("page 2 %v, any word %v: want the end of the every-word matches", hitNatives(ids, next), next.AnyWord)
	}

	// A search that relaxed on its first page keeps relaxing.
	first = page("lunch zed", nil)
	if got := strings.Join(hitNatives(ids, first), ","); got != "p4,p3" || !first.AnyWord {
		t.Fatalf("relaxed page 1 %q, any word %v", got, first.AnyWord)
	}
	if next := page("lunch zed", last); strings.Join(hitNatives(ids, next), ",") != "p1" || !next.AnyWord {
		t.Fatalf("relaxed page 2 %v, any word %v", hitNatives(ids, next), next.AnyWord)
	}
}

// Letter case is ignored for letters outside ASCII too, in words and in each field.
func TestSearchEmailFoldsCaseOutsideASCII(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	ids := seedMail(t, s, []fakeMail{
		{"u1", "gmail:me@example.com", "Šimon Example", "simon@example.com", "Žiadosť o dovolenku", "Ďakujem za odpoveď.", []string{"me@example.com"}, 1000},
		{"u2", "gmail:me@example.com", "Bob Example", "bob@example.com", "ΑΓΟΡΑ tickets", "100% [draft]*", []string{"me@example.com"}, 2000},
		{"u3", "gmail:me@example.com", "Bob Example", "bob@example.com", "Ziadost", "Plain letters.", []string{"me@example.com"}, 3000},
	})
	cases := []struct {
		name string
		q    EmailQuery
		want string
	}{
		{"lowercase word, capitalised subject", EmailQuery{Words: "žiadosť"}, "u1"},
		{"uppercase word", EmailQuery{Words: "ŽIADOSŤ"}, "u1"},
		{"word in the body", EmailQuery{Words: "ďakujem ODPOVEĎ"}, "u1"},
		{"sender name", EmailQuery{From: "šimon"}, "u1"},
		{"sender name as a word", EmailQuery{Words: "ŠIMON"}, "u1"},
		{"subject field", EmailQuery{Subject: "dovolenku žiadosť"}, ""},
		{"subject field in another case", EmailQuery{Subject: "ŽIADOSŤ O"}, "u1"},
		{"another script", EmailQuery{Subject: "αγορα"}, "u2"},
		{"pattern characters stay literal", EmailQuery{Subject: "αγορα*"}, ""},
		{"plain letters are unchanged", EmailQuery{Subject: "ZIADOST"}, "u3"},
	}
	for _, c := range cases {
		h, err := s.SearchEmail(ctx, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := strings.Join(hitNatives(ids, h), ","); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	if glob, ok := emailFoldGlob(" Š*[a?] "); !ok || glob != "*[šŠ][*][[]a[?]]*" {
		t.Errorf("glob %q %v", glob, ok)
	}
	if _, ok := emailFoldGlob("Alice 100%"); ok {
		t.Error("a pattern of ASCII letters keeps LIKE")
	}
}
