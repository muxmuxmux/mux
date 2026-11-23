package gcontacts

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"

	"most/core/people"
	"most/core/store"
)

type staticToken string

func (s staticToken) Token(context.Context) (string, error) { return string(s), nil }

type memBlobs struct{ n int }

func (b *memBlobs) Put([]byte) (string, error) { b.n++; return "photohash", nil }

// fakePeople serves the People API connections endpoint from a scripted list of responses.
type fakePeople struct {
	mu       sync.Mutex
	pages    map[string]any // keyed by syncToken+"|"+pageToken
	requests []string
	photos   int
}

func (f *fakePeople) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/photo.jpg" {
		f.photos++
		_, _ = w.Write([]byte("JPEG"))
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	key := q.Get("syncToken") + "|" + q.Get("pageToken")
	f.requests = append(f.requests, key)
	resp, ok := f.pages[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if code, ok := resp.(int); ok {
		w.WriteHeader(code)
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := store.New(db)
	if err = s.Upgrade(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func card(resource, name string, phones, emails []string, photo string) map[string]any {
	p := map[string]any{"resourceName": resource, "names": []any{map[string]any{"displayName": name, "metadata": map[string]any{"primary": true}}}}
	var ph, em []any
	for _, x := range phones {
		ph = append(ph, map[string]any{"value": x})
	}
	for _, x := range emails {
		em = append(em, map[string]any{"value": x})
	}
	p["phoneNumbers"], p["emailAddresses"] = ph, em
	if photo != "" {
		p["photos"] = []any{map[string]any{"url": photo, "default": false}}
	}
	return p
}

func TestContactCards(t *testing.T) {
	ctx := context.Background()
	people.SetDefaultRegion("CA")
	defer people.SetDefaultRegion("")
	st := openStore(t)
	fake := &fakePeople{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	fake.pages = map[string]any{
		"|": map[string]any{"connections": []any{
			card("people/c1", "Nadja B", []string{"(613) 555-0123"}, []string{"Nadja@Example.com"}, srv.URL+"/photo.jpg"),
		}, "nextPageToken": "p2"},
		"|p2": map[string]any{"connections": []any{
			card("people/c2", "Marta", nil, []string{"marta@example.com"}, ""),
		}, "nextSyncToken": "s1"},
	}
	acc := New(Options{Address: "me@gmail.com", Tokens: staticToken("tok"), Store: st, Blobs: &memBlobs{},
		AvatarURI: func(h string) string { return "mxc://most.local/" + h }, Log: zerolog.Nop(), BaseURL: srv.URL})
	if n, err := acc.Sync(ctx); err != nil || n != 2 {
		t.Fatalf("first sync: %d %v", n, err)
	}
	cards, _ := st.IdentitiesWithPrefix(ctx, Network, "gcontacts:me@gmail.com/")
	if len(cards) != 2 || cards[0].NativeID != "gcontacts:me@gmail.com/people/c1" || cards[0].DisplayName != "Nadja B" || cards[0].Avatar != "mxc://most.local/photohash" {
		t.Fatalf("cards %+v", cards)
	}
	keys, _ := st.IdentityKeys(ctx, cards[0].ID)
	if len(keys) != 2 || keys[0] != [2]string{"email", "nadja@example.com"} || keys[1] != [2]string{"phone", "+16135550123"} {
		t.Fatalf("keys %v", keys)
	}

	// A card glues a WhatsApp identity (phone) and an email identity into one person.
	wa, _, _ := st.EnsureIdentity(ctx, "whatsapp", "16135550123", "")
	_ = st.AddIdentityKey(ctx, wa, "phone", "+16135550123")
	gm, _, _ := st.EnsureIdentity(ctx, "gmail", "nadja@example.com", "")
	_ = st.AddIdentityKey(ctx, gm, "email", "nadja@example.com")
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var persons int
	_ = st.DB.QueryRow(`SELECT COUNT(DISTINCT person_id) FROM most_person_identity WHERE identity_id IN (?, ?, ?)`, wa, gm, cards[0].ID).Scan(&persons)
	if persons != 1 {
		t.Fatalf("the card did not merge the identities: %d persons", persons)
	}

	// Incremental: c1 loses its phone (photo unchanged, not fetched again), c2 is deleted.
	fake.pages["s1|"] = map[string]any{"connections": []any{
		card("people/c1", "Nadja B", nil, []string{"nadja@example.com"}, srv.URL+"/photo.jpg"),
		map[string]any{"resourceName": "people/c2", "metadata": map[string]any{"deleted": true}},
	}, "nextSyncToken": "s2"}
	if _, err := acc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	cards, _ = st.IdentitiesWithPrefix(ctx, Network, "gcontacts:me@gmail.com/")
	if len(cards) != 1 {
		t.Fatalf("deleted card kept: %+v", cards)
	}
	if keys, _ = st.IdentityKeys(ctx, cards[0].ID); len(keys) != 1 {
		t.Fatalf("removed phone kept: %v", keys)
	}
	if fake.photos != 1 {
		t.Fatalf("photo fetched %d times", fake.photos)
	}

	// An expired sync token falls back to a full read, which drops cards Google no longer returns.
	fake.pages["s2|"] = http.StatusGone
	fake.pages["|"] = map[string]any{"connections": []any{card("people/c3", "Oyuna", []string{"+976 9911 2233"}, nil, "")}, "nextSyncToken": "s3"}
	delete(fake.pages, "|p2")
	if _, err := acc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	cards, _ = st.IdentitiesWithPrefix(ctx, Network, "gcontacts:me@gmail.com/")
	if len(cards) != 1 || cards[0].DisplayName != "Oyuna" {
		t.Fatalf("after full resync: %+v", cards)
	}
	if tok, _ := st.SourceState(ctx, acc.opts.AccountID, "sync_token"); tok != "s3" {
		t.Fatalf("sync token %q", tok)
	}
	// Cards are never conversation participants.
	var links int
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM most_conversation_identity ci JOIN most_identity i ON i.id = ci.identity_id WHERE i.network = 'gcontacts'`).Scan(&links)
	if links != 0 {
		t.Fatal("a card is linked to a conversation")
	}
}
