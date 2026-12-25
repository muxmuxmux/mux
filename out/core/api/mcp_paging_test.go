package api

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"most/core/store"
	tb "most/core/toolbroker"
)

// mcpPagingBodies reads every page of a list tool and returns the record bodies in order.
func mcpPagingBodies(t *testing.T, f *mcpFixture, p tb.Principal, tool string, args map[string]any) []string {
	t.Helper()
	var bodies []string
	for page := 0; ; page++ {
		if page > 20 {
			t.Fatalf("%s never stopped paging", tool)
		}
		r := f.call(t, p, tool, args)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		for _, rec := range r.Records {
			bodies = append(bodies, rec.Body)
		}
		if r.NextCursor == "" {
			return bodies
		}
		args["cursor"] = r.NextCursor
	}
}

func TestMCPListMessagesPagesPastHiddenItems(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	conv, _, err := f.s.EnsureConversation(ctx, "!bob:mux.local", "signal:me", "dm")
	if err != nil {
		t.Fatal(err)
	}
	// Newest first: a message, two calls the tool never lists, then two older messages. The
	// second read is a short batch that still holds more than the page takes.
	for i, row := range []struct{ kind, text string }{
		{"message", "second"}, {"message", "third"},
		{"call", "missed call"}, {"call", "voice call"}, {"message", "newest"},
	} {
		item := &store.Item{AccountID: "signal:me", ConversationID: conv, Kind: row.kind, NativeID: "$paging" + itoa(i),
			SenderName: "Bob", TS: int64(3000 + i), Summary: row.text}
		if _, err := f.s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: allRead})
	got := mcpPagingBodies(t, f, p, "mux.list_messages",
		map[string]any{"profile_id": store.GlobalProfile, "chat_id": idStr(conv), "limit": 2})
	if want := []string{"newest", "third", "second"}; !slices.Equal(got, want) {
		t.Fatalf("paged messages = %q, want %q", got, want)
	}
}

func TestMCPListStoriesPagesThroughAShortBatch(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	feed, _, err := f.s.EnsureConversation(ctx, "!paging-stories:mux.local", "signal:me", store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	want := []string{"story 4", "story 3", "story 2", "story 1", "story 0"}
	for i := range len(want) {
		item := &store.Item{AccountID: "signal:me", ConversationID: feed, Kind: store.KindStory, NativeID: "$story" + itoa(i),
			SenderName: "Alice", TS: now.Add(time.Duration(i-10) * time.Minute).UnixMilli(), Summary: "story " + itoa(i)}
		if _, err := f.s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	call(t, f.c, "account.set_prefs", map[string]any{"account_id": "signal:me", "stories_enabled": true})
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeStories}})
	got := mcpPagingBodies(t, f, p, "mux.list_stories", map[string]any{"profile_id": store.GlobalProfile, "limit": 2})
	if !slices.Equal(got, want) {
		t.Fatalf("paged stories = %q, want %q", got, want)
	}
}

func TestMCPListStoriesContinuesPastTheScanBound(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	now := time.Now()
	story := func(feed int64, account, native, text string, age time.Duration) {
		t.Helper()
		item := &store.Item{AccountID: account, ConversationID: feed, Kind: store.KindStory, NativeID: native,
			SenderName: "Alice", TS: now.Add(-age).UnixMilli(), Summary: text}
		if _, err := f.s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	// One call scans at most 2000 stories. That many newer ones belong to an account the call
	// leaves out, so the first page ends at the bound with nothing on it.
	other, _, err := f.s.EnsureConversation(ctx, "!bound-stories-other:mux.local", "signal:me", store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		story(other, "signal:me", "$bound-other"+itoa(i), "left out", time.Minute+time.Duration(i)*time.Second)
	}
	feed, _, err := f.s.EnsureConversation(ctx, "!bound-stories:mux.local", "telegram:me", store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	story(feed, "telegram:me", "$bound-newer", "newer story", 2*time.Hour)
	story(feed, "telegram:me", "$bound-older", "older story", 3*time.Hour)
	for _, account := range []string{"signal:me", "telegram:me"} {
		call(t, f.c, "account.set_prefs", map[string]any{"account_id": account, "stories_enabled": true})
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeStories}})
	got := mcpPagingBodies(t, f, p, "mux.list_stories",
		map[string]any{"profile_id": store.GlobalProfile, "account_ids": []string{"telegram:me"}, "limit": 2})
	if want := []string{"newer story", "older story"}; !slices.Equal(got, want) {
		t.Fatalf("paged stories = %q, want %q", got, want)
	}
}

// mcpPagingEmail stores one email in the thread; labels name its folder.
func mcpPagingEmail(t *testing.T, f *mcpFixture, thread int64, n int, text, label string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"subject": text, "text": text, "labels": []string{label},
		"from": map[string]string{"name": "Bob", "addr": "bob@example.com"}})
	item := &store.Item{AccountID: "gmail:me", ConversationID: thread, Kind: "email", NativeID: "<paging" + itoa(n) + "@example.com>",
		TS: int64(9000 - n), Summary: text, Payload: payload}
	if _, err := f.s.InsertItem(context.Background(), item, false); err != nil {
		t.Fatal(err)
	}
}

func mcpPagingEmailThread(t *testing.T, f *mcpFixture) int64 {
	t.Helper()
	ctx := context.Background()
	if err := f.s.UpsertAccount(ctx, &store.Account{ID: "gmail:me", Kind: "email", Network: "gmail", State: "connected"}); err != nil {
		t.Fatal(err)
	}
	thread, _, err := f.s.EnsureConversation(ctx, "paging-thread", "gmail:me", "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	return thread
}

func TestMCPSearchEmailContinuesPastTheScanBound(t *testing.T) {
	f := newMCPFixture(t)
	thread := mcpPagingEmailThread(t, f)
	// With limit 1 one call reads ten batches of two. Twenty newer emails sit in another folder,
	// so the first page ends at the bound with nothing on it.
	for n := range 20 {
		mcpPagingEmail(t, f, thread, n, "invoice in the inbox", "INBOX")
	}
	mcpPagingEmail(t, f, thread, 20, "invoice for the newer receipt", "Receipts")
	mcpPagingEmail(t, f, thread, 21, "invoice for the older receipt", "Receipts")
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeEmail}})
	args := map[string]any{"profile_id": store.GlobalProfile, "query": "invoice", "folders": []string{"Receipts"}, "limit": 1}
	first := f.call(t, p, "mux.search_email", args)
	if first.Error != nil || len(first.Records) != 0 || first.NextCursor == "" || strings.Contains(string(first.Data), "hint") {
		t.Fatalf("the page that reached the bound = %d records, cursor %q, %s %v", len(first.Records), first.NextCursor, first.Data, first.Error)
	}
	got := mcpPagingBodies(t, f, p, "mux.search_email", args)
	if want := []string{"invoice for the newer receipt", "invoice for the older receipt"}; !slices.Equal(got, want) {
		t.Fatalf("paged email = %q, want %q", got, want)
	}
}

func TestMCPSearchEmailNeverMixesEveryWordAndSomeWordMatches(t *testing.T) {
	f := newMCPFixture(t)
	thread := mcpPagingEmailThread(t, f)
	// Four emails have both words, which is exactly one batch at limit 2, and only the first is
	// in the folder asked for. The older email has one of the words.
	mcpPagingEmail(t, f, thread, 0, "quarterly numbers summary", "Receipts")
	for n := 1; n <= 3; n++ {
		mcpPagingEmail(t, f, thread, n, "quarterly numbers in the inbox", "INBOX")
	}
	mcpPagingEmail(t, f, thread, 4, "quarterly outlook", "Receipts")
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeEmail}})
	args := map[string]any{"profile_id": store.GlobalProfile, "query": "quarterly numbers", "folders": []string{"Receipts"}, "limit": 2}
	r := f.call(t, p, "mux.search_email", args)
	if r.Error != nil || len(r.Records) != 1 || r.Records[0].Body != "quarterly numbers summary" ||
		r.NextCursor != "" || strings.Contains(string(r.Data), "some_words") {
		t.Fatalf("every-word search = %d records, cursor %q, %s %v", len(r.Records), r.NextCursor, r.Data, r.Error)
	}

	// No email has both of these words, so the list is the some-word matches on every page.
	args = map[string]any{"profile_id": store.GlobalProfile, "query": "quarterly budget", "limit": 2}
	if r = f.call(t, p, "mux.search_email", args); r.Error != nil || !strings.Contains(string(r.Data), "some_words") {
		t.Fatalf("some-word search = %s %v", r.Data, r.Error)
	}
	got := mcpPagingBodies(t, f, p, "mux.search_email", args)
	want := []string{"quarterly numbers summary", "quarterly numbers in the inbox", "quarterly numbers in the inbox",
		"quarterly numbers in the inbox", "quarterly outlook"}
	if !slices.Equal(got, want) {
		t.Fatalf("paged some-word email = %q, want %q", got, want)
	}
}

func TestMCPListRoutesPagesThroughEveryRoute(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	person := mcpPagingPerson(t, f)
	want := []string{}
	for i := range 5 {
		conv, _, err := f.s.EnsureConversation(ctx, "!paging-route"+itoa(i)+":mux.local", "signal:me", "dm")
		if err != nil {
			t.Fatal(err)
		}
		mcpPagingPersonChat(t, f, conv, person, 900) // the same activity time, so the chat ID orders them
		want = append([]string{idStr(conv)}, want...)
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: allRead})
	args := map[string]any{"profile_id": store.GlobalProfile, "person_id": idStr(person), "limit": 2}
	var got []string
	for range 5 {
		r := f.call(t, p, "mux.list_routes", args)
		var data struct {
			Routes []mcpPersonRoute `json:"routes"`
		}
		if r.Error != nil || json.Unmarshal(r.Data, &data) != nil {
			t.Fatalf("routes = %s %v", r.Data, r.Error)
		}
		for _, route := range data.Routes {
			got = append(got, route.ChatID)
		}
		if r.NextCursor == "" {
			break
		}
		args["cursor"] = r.NextCursor
	}
	if !slices.Equal(got, want) {
		t.Fatalf("paged routes = %q, want %q", got, want)
	}
}

func mcpPagingPerson(t *testing.T, f *mcpFixture) int64 {
	t.Helper()
	res, err := f.s.DB.Exec(`INSERT INTO most_person (display_name) VALUES ('Alice Example')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func mcpPagingPersonChat(t *testing.T, f *mcpFixture, conv, person, activity int64) {
	t.Helper()
	if _, err := f.s.DB.Exec(`UPDATE most_conversation SET thread_kind = 'person', thread_person_id = ?, last_activity_ts = ? WHERE id = ?`,
		person, activity, conv); err != nil {
		t.Fatal(err)
	}
}

func TestMCPQueryGraphPagesThroughEveryConnection(t *testing.T) {
	c, _ := newBareCore(t)
	f := &mcpFixture{c: c, s: c.Store}
	center, _ := netPerson(t, c, "telegram", "Alice Example", "alice", "Hello")
	want := map[string]bool{}
	for i := range 5 {
		other, _ := netPerson(t, c, "telegram", "Contact "+itoa(i), "contact"+itoa(i), "Hello")
		call(t, c, "graph.connection.save", map[string]any{"profile_id": store.GlobalProfile, "person_id": center, "other_id": other, "label": "Friends"})
		want[idStr(other)] = true
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: append(slices.Clone(allRead), tb.ScopeGraph)})
	args := map[string]any{"profile_id": store.GlobalProfile, "view": "connections", "person_id": idStr(center), "limit": 2}
	got := map[string]bool{}
	pages := 0
	for range 5 {
		r := f.call(t, p, "mux.query_graph", args)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		pages++
		for _, rec := range r.Records {
			if got[rec.ItemID] {
				t.Fatalf("person %s was returned twice", rec.ItemID)
			}
			got[rec.ItemID] = true
		}
		if r.NextCursor == "" {
			break
		}
		args["cursor"] = r.NextCursor
	}
	if !maps.Equal(got, want) || pages != 3 {
		t.Fatalf("paged connections = %v in %d pages, want %v in 3", got, pages, want)
	}
}

func TestMCPSearchDocsPagesThroughEveryTopic(t *testing.T) {
	f := newMCPFixture(t)
	p := f.open(t, tb.Grant{})
	args := map[string]any{"limit": 4}
	var got []mcpDoc
	for range len(mcpDocs) {
		r := f.call(t, p, "mux.search_docs", args)
		var data struct {
			Docs []mcpDoc `json:"docs"`
		}
		if r.Error != nil || json.Unmarshal(r.Data, &data) != nil {
			t.Fatalf("docs = %s %v", r.Data, r.Error)
		}
		got = append(got, data.Docs...)
		if r.NextCursor == "" {
			break
		}
		args["cursor"] = r.NextCursor
	}
	if !slices.Equal(got, mcpDocs) {
		t.Fatalf("paged topics = %d, want %d", len(got), len(mcpDocs))
	}
}

// A person or chat named by every word is not a message with every word, so messages with some of
// the words are still returned and marked.
func TestMCPSearchMessagesFallsBackPastAMatchingPerson(t *testing.T) {
	f := newMCPFixture(t)
	if _, err := f.s.DB.Exec(`INSERT INTO most_person (display_name) VALUES ('Crag Fixture')`); err != nil {
		t.Fatal(err)
	}
	if hits, err := f.s.Search(context.Background(), "crag fixture", 10); err != nil || len(hits) == 0 {
		t.Fatalf("the person is not indexed: %v %v", hits, err)
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: allRead})
	r := f.call(t, p, "mux.search_messages", map[string]any{"profile_id": store.GlobalProfile, "query": "crag fixture"})
	if r.Error != nil || len(r.Records) != 1 || r.Records[0].Body != "lunch at the crag" || !strings.Contains(string(r.Data), "some_words") {
		t.Fatalf("search = %+v %s %v", r.Records, r.Data, r.Error)
	}
}

// A merged person shows only the identities the granted accounts know.
func TestMCPGetPersonHidesAnUngrantedAccountsIdentity(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	if err := f.s.UpsertAccount(ctx, &store.Account{ID: "signal:work", Kind: "chat", Network: "signal", State: "connected"}); err != nil {
		t.Fatal(err)
	}
	person := mcpPagingPerson(t, f)
	add := func(account, native string) {
		t.Helper()
		conv, _, err := f.s.EnsureConversation(ctx, "!merged-"+native+":mux.local", account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		ident, _, err := f.s.EnsureIdentity(ctx, "signal", native, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = f.s.AddConversationIdentity(ctx, conv, ident); err != nil {
			t.Fatal(err)
		}
		if _, err = f.s.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, person, ident); err != nil {
			t.Fatal(err)
		}
		mcpPagingPersonChat(t, f, conv, person, 900)
	}
	add("signal:me", "alice-personal")
	add("signal:work", "alice-work")
	identities := func(g tb.Grant) []string {
		t.Helper()
		g.Profiles, g.Scopes = []string{store.GlobalProfile}, allRead
		r := f.call(t, f.open(t, g), "mux.get_person", map[string]any{"profile_id": store.GlobalProfile, "person_id": idStr(person)})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		var out []string
		for _, rec := range r.Records {
			if rec.Kind == "identity" {
				out = append(out, rec.Sender.ID)
			}
		}
		return out
	}
	if got := identities(tb.Grant{Accounts: []string{"signal:me"}}); !slices.Equal(got, []string{"alice-personal"}) {
		t.Fatalf("one account's grant shows %q", got)
	}
	if got := identities(tb.Grant{AllAccounts: true}); !slices.Equal(got, []string{"alice-personal", "alice-work"}) {
		t.Fatalf("a grant of every account shows %q", got)
	}
}
