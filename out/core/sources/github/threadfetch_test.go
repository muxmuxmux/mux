package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/github/githubtest"
	"most/core/store"
)

// scripted is alice's account on a server that answers by "METHOD /path?query" prefix, longest
// first; anything else is 404. Each request is recorded.
type scripted struct {
	*httptest.Server
	mu       sync.Mutex
	answers  map[string]http.HandlerFunc
	requests []string
	acc      *Account
	s        *store.Store
	sink     *testSink
	now      time.Time
}

func newScripted(t *testing.T) *scripted {
	t.Helper()
	writeGap = time.Millisecond
	sc := &scripted{answers: map[string]http.HandlerFunc{}, s: openStore(t), sink: &testSink{}, now: time.Now()}
	sc.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := r.Method + " " + r.URL.RequestURI()
		sc.mu.Lock()
		sc.requests = append(sc.requests, line)
		best := ""
		for prefix := range sc.answers {
			if strings.HasPrefix(line, prefix) && len(prefix) > len(best) {
				best = prefix
			}
		}
		h := sc.answers[best]
		sc.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(sc.Close)
	_ = sc.s.UpsertAccount(context.Background(), &store.Account{ID: "github:alice", Kind: "code", Network: Network, LoginID: "alice"})
	sc.acc = New(Options{Login: "alice", Token: token, Store: sc.s, Sink: sc.sink, Log: zerolog.Nop(), API: sc.URL,
		Now: func() time.Time { return sc.now }})
	return sc
}

// on sets the answer of a request; count is how many requests started with prefix.
func (sc *scripted) on(prefix string, h http.HandlerFunc) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.answers[prefix] = h
}

func (sc *scripted) count(prefix string) int {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	n := 0
	for _, r := range sc.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func jsonAnswer(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
}

// notification is one inbox entry of example-org/api.
func (sc *scripted) notification(id, typ, path, updated string) map[string]any {
	n := map[string]any{"id": id, "unread": true, "reason": "subscribed", "updated_at": updated,
		"subject": map[string]any{"title": "Thread " + id, "type": typ}, "repository": map[string]any{"full_name": "example-org/api"}}
	if path != "" {
		n["subject"].(map[string]any)["url"] = sc.URL + "/repos/example-org/api/" + path
	}
	return n
}

func comment(id int, body, created, updated string) map[string]any {
	return map[string]any{"id": id, "body": body, "user": map[string]any{"login": "bob"}, "created_at": created, "updated_at": updated}
}

func (sc *scripted) thread(t *testing.T, typ string, n int) *store.Conversation {
	t.Helper()
	ref := store.GitHubThreadRef{AccountID: "github:alice", Owner: "example-org", Repo: "api", Type: typ, Number: n}
	id, _, err := sc.s.ConversationIDByNativeID(context.Background(), ref.NativeID())
	if err != nil || id == 0 {
		t.Fatalf("no conversation %s: %v", ref.NativeID(), err)
	}
	c, err := sc.s.GetConversation(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A thread fetch that fails between two pages of comments reads the same pages again: the first
// page holds an old comment edited lately, whose time is later than the comments not read yet.
func TestCommentCursorWaitsForEveryPage(t *testing.T) {
	ctx := context.Background()
	const updated = "2026-02-03T10:00:00Z"
	sc := newScripted(t)
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "PullRequest", "pulls/5", updated)}))
	sc.on("GET /repos/example-org/api/issues/5", jsonAnswer(map[string]any{"id": 5, "title": "Fix", "state": "open", "user": map[string]any{"login": "bob"},
		"created_at": "2026-02-01T09:00:00Z"}))
	sc.on("GET /repos/example-org/api/pulls/5", jsonAnswer(map[string]any{"state": "open"}))
	sc.on("GET /repos/example-org/api/pulls/5/reviews", jsonAnswer([]any{}))
	pages := func(path string, first, second map[string]any) {
		sc.on("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("since") > second["updated_at"].(string) {
				jsonAnswer([]any{first})(w, r) // GitHub leaves out what the cursor is past
				return
			}
			if r.URL.Query().Get("page") != "2" {
				w.Header().Set("Link", "<"+sc.URL+path+`?page=2>; rel="next"`)
				jsonAnswer([]any{first})(w, r)
				return
			}
			if sc.count("GET "+path+"?page=2") == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			jsonAnswer([]any{second})(w, r)
		})
	}
	pages("/repos/example-org/api/issues/5/comments", comment(51, "Edited lately", "2026-02-01T10:00:00Z", updated),
		comment(52, "Second page", "2026-02-02T10:00:00Z", "2026-02-02T10:00:00Z"))
	pages("/repos/example-org/api/pulls/5/comments", comment(61, "Review edited lately", "2026-02-01T10:00:00Z", updated),
		comment(62, "Review second page", "2026-02-02T10:00:00Z", "2026-02-02T10:00:00Z"))
	for i := 0; i < 2; i++ {
		if err := sc.acc.Poll(ctx); err == nil {
			t.Fatalf("poll %d with a broken page succeeded", i+1)
		}
		sc.now = sc.now.Add(time.Minute)
	}
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	conv := sc.thread(t, "pull", 5)
	items, err := sc.s.ConversationItems(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Summary)
	}
	all := strings.Join(got, "|")
	if len(items) != 5 || !strings.Contains(all, "Second page") || !strings.Contains(all, "Review second page") {
		t.Fatalf("items = %q", got)
	}
	ts, _, err := sc.acc.Thread(ctx, conv)
	if err != nil || ts.Since != updated || ts.ReviewSince != updated {
		t.Fatalf("cursors after every page = %+v %v", ts, err)
	}
}

// An item the database could not keep is stored by the next fetch: the opening's ETag is only sent
// back once its item is there.
func TestThreadETagWaitsForItsItem(t *testing.T) {
	ctx := context.Background()
	sc := newScripted(t)
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Issue", "issues/5", "2026-02-03T10:00:00Z")}))
	sc.on("GET /repos/example-org/api/issues/5", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		jsonAnswer(map[string]any{"id": 5, "title": "Bug", "state": "open", "body": "Opening text", "user": map[string]any{"login": "bob"},
			"created_at": "2026-02-01T09:00:00Z"})(w, r)
	})
	sc.on("GET /repos/example-org/api/issues/5/comments", jsonAnswer([]any{}))
	if _, err := sc.s.DB.Exec(`CREATE TRIGGER refuse_items BEFORE INSERT ON most_item BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if err := sc.acc.Poll(ctx); err == nil {
		t.Fatal("the poll kept an item the database refused")
	}
	if _, err := sc.s.DB.Exec(`DROP TRIGGER refuse_items`); err != nil {
		t.Fatal(err)
	}
	sc.now = sc.now.Add(time.Minute)
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := sc.s.ConversationItems(ctx, sc.thread(t, "issue", 5).ID)
	if err != nil || len(items) != 1 || items[0].Summary != "Opening text" {
		t.Fatalf("items after the database recovered = %v %v", items, err)
	}
}

// A discussion GitHub no longer resolves (deleted, or in an organisation this token may not read)
// answers a GraphQL error with status 200. Like a 404 it is not read again until it changes, and
// the inbox stays conditional.
func TestUnreadableDiscussionIsSkipped(t *testing.T) {
	ctx := context.Background()
	const modified = "Tue, 03 Feb 2026 10:00:00 GMT"
	sc := newScripted(t)
	sc.on("GET /notifications", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-Modified-Since") == modified {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", modified)
		jsonAnswer([]any{sc.notification("1", "Discussion", "discussions/7", "2026-02-03T10:00:00Z")})(w, r)
	})
	sc.on("POST /graphql", jsonAnswer(map[string]any{"data": map[string]any{"repository": nil},
		"errors": []any{map[string]any{"type": "NOT_FOUND", "message": "Could not resolve to a Repository."}}}))
	for i := 0; i < 2; i++ {
		if err := sc.acc.Poll(ctx); err != nil {
			t.Fatalf("poll %d = %v", i+1, err)
		}
		sc.now = sc.now.Add(time.Minute)
	}
	if n := sc.count("POST /graphql"); n != 1 {
		t.Fatalf("the unreadable discussion was read %d times, want once", n)
	}
	// Any other GraphQL error is a failure, tried again at the next poll.
	sc.on("POST /graphql", jsonAnswer(map[string]any{"data": nil,
		"errors": []any{map[string]any{"message": "Something went wrong while executing your query."}}}))
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Discussion", "discussions/7", "2026-02-03T11:00:00Z")}))
	for i := 0; i < 2; i++ {
		if err := sc.acc.Poll(ctx); err == nil {
			t.Fatal("a failed query passed for an unreadable discussion")
		}
		sc.now = sc.now.Add(time.Minute)
	}
	if n := sc.count("POST /graphql"); n != 3 {
		t.Fatalf("%d discussion reads, want the failed one repeated", n)
	}
}

// A discussion whose number cannot be looked up for now is still listed: a full reconciliation
// that could not name it archives nothing.
func TestUnnamedDiscussionIsNotTakenForDone(t *testing.T) {
	ctx := context.Background()
	sc := newScripted(t)
	at := sc.now.Add(-time.Hour).UTC().Format(time.RFC3339)
	discussion := map[string]any{"data": map[string]any{"repository": map[string]any{"discussion": map[string]any{
		"id": "D_7", "title": "Thread 1", "url": "https://github.com/example-org/api/discussions/7", "body": "What next?", "createdAt": at,
		"author": map[string]any{"login": "bob"}, "comments": map[string]any{"nodes": []any{}}}}}}
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Discussion", "discussions/7", at)}))
	sc.on("POST /graphql", jsonAnswer(discussion))
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	// The same discussion without a URL, and a search that fails.
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Discussion", "", at)}))
	sc.on("POST /graphql", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	sc.now = sc.now.Add(fullEvery + time.Minute)
	if err := sc.acc.Poll(ctx); err == nil {
		t.Fatal("a failed search passed")
	}
	if c := sc.thread(t, "discussion", 7); c.Archived {
		t.Fatal("a listed discussion was archived as done elsewhere")
	}
}

// changeSink counts the conversations announced as changed.
type changeSink struct {
	testSink
	changed []int64
}

func (s *changeSink) ConversationChanged(_ context.Context, id int64) {
	s.changed = append(s.changed, id)
}

// A changed inbox lists every thread again. Only the one that changed is written and announced; a
// conversation that no longer matches its thread (read here while GitHub still says unread) is too.
func TestUnchangedThreadsAreLeftAlone(t *testing.T) {
	ctx := context.Background()
	f := newAliceFixture(t)
	sink := &changeSink{}
	f.acc.opts.Sink = sink
	past := f.now.Add(-2 * time.Hour)
	var threads []*githubtest.Thread
	for n := 1; n <= 3; n++ {
		threads = append(threads, f.gh.Add(&githubtest.Thread{Repo: "example-org/api", Number: n, Type: "Issue", Title: "Thread", User: "bob", Body: "Opening",
			Created: past, Reason: "subscribed", Unread: true, Updated: past}))
	}
	f.gh.Add(&githubtest.Thread{Repo: "example-org/api", Type: "RepositoryAdvisory", Title: "Example advisory", Reason: "security_alert",
		Unread: true, Updated: past})
	f.poll(t)
	if _, err := f.s.DB.Exec(`CREATE TABLE written (id INTEGER);
		CREATE TRIGGER conv_written AFTER UPDATE ON most_conversation BEGIN INSERT INTO written VALUES (new.id); END;
		CREATE TRIGGER state_written AFTER UPDATE ON most_source_state WHEN new.key GLOB 'gh/thread/*' BEGIN INSERT INTO written VALUES (0); END`); err != nil {
		t.Fatal(err)
	}
	sink.changed = nil
	f.now = f.now.Add(time.Minute)
	f.gh.Touch()
	f.poll(t)
	var written int
	if err := f.s.DB.QueryRow(`SELECT COUNT(*) FROM written`).Scan(&written); err != nil {
		t.Fatal(err)
	}
	if written != 0 || len(sink.changed) != 0 {
		t.Fatalf("unchanged threads: %d writes, announced %v", written, sink.changed)
	}
	// One read on GitHub, one read only here.
	f.gh.Lock(func() { threads[0].Unread = false })
	first, second := f.issueConv(t, threads[0]), f.issueConv(t, threads[1])
	if err := f.s.SetConversationUnreadCount(ctx, second.ID, 0); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	f.poll(t)
	if len(sink.changed) != 2 || sink.changed[0] != first.ID || sink.changed[1] != second.ID {
		t.Fatalf("announced %v, want %d and %d", sink.changed, first.ID, second.ID)
	}
	if n := f.issueConv(t, threads[0]).UnreadCount; n != 0 {
		t.Fatalf("read on GitHub, still %d unread", n)
	}
	if n := f.issueConv(t, threads[1]).UnreadCount; n != 1 {
		t.Fatalf("unread on GitHub, %d unread here", n)
	}
}

// github.md "Rate limits": with few requests left only the inbox is polled and thread fetches wait
// for the reset. They run at the first poll after it, though the inbox itself has not changed.
func TestThreadFetchesResumeAfterTheReset(t *testing.T) {
	f := newAliceFixture(t)
	past := f.now.Add(-2 * time.Hour)
	f.gh.Add(&githubtest.Thread{Repo: "example-org/api", Number: 1, Type: "Issue", Title: "Thread", User: "bob", Body: "Opening",
		Created: past, Reason: "subscribed", Unread: true, Updated: past})
	f.gh.Lock(func() { f.gh.Remaining, f.gh.Reset = 50, f.now.Add(10*time.Minute).Truncate(time.Second) })
	f.poll(t)
	if n := f.gh.Count("GET /repos/"); n != 0 {
		t.Fatalf("%d thread requests with 50 left", n)
	}
	f.now = f.now.Add(5 * time.Minute)
	f.poll(t)
	if f.gh.NotModified != 1 || f.gh.Count("GET /repos/") != 0 {
		t.Fatalf("before the reset: %d answers unchanged, %d thread requests", f.gh.NotModified, f.gh.Count("GET /repos/"))
	}
	f.now = f.now.Add(6 * time.Minute)
	f.poll(t)
	if n := f.gh.Count("GET /repos/example-org/api/issues/1"); n == 0 {
		t.Fatal("the waiting thread was not fetched after the reset")
	}
	reads := f.gh.Count("GET /repos/")
	f.now = f.now.Add(time.Minute)
	f.poll(t)
	if f.gh.NotModified != 2 || f.gh.Count("GET /repos/") != reads {
		t.Fatalf("after catching up: %d answers unchanged, %d thread requests, want the inbox conditional again", f.gh.NotModified, f.gh.Count("GET /repos/"))
	}
}

// Every waiting thread is fetched after the reset, one on a later page of the inbox too.
func TestThreadFetchesResumeOnEveryPage(t *testing.T) {
	sc := newScripted(t)
	at := sc.now.Add(-time.Hour).UTC().Format(time.RFC3339)
	reset, left := sc.now.Add(5*time.Minute).Truncate(time.Second), "50"
	sc.on("GET /notifications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", left)
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
		if r.URL.Query().Get("page") == "2" {
			jsonAnswer([]any{sc.notification("2", "Issue", "issues/2", at)})(w, r)
			return
		}
		w.Header().Set("Link", "<"+sc.URL+`/notifications?page=2>; rel="next"`)
		jsonAnswer([]any{sc.notification("1", "Issue", "issues/1", at)})(w, r)
	})
	for _, n := range []string{"1", "2"} {
		sc.on("GET /repos/example-org/api/issues/"+n, jsonAnswer(map[string]any{"title": "Thread " + n, "state": "open",
			"user": map[string]any{"login": "bob"}, "created_at": at}))
		sc.on("GET /repos/example-org/api/issues/"+n+"/comments", jsonAnswer([]any{}))
	}
	poll := func() {
		t.Helper()
		if err := sc.acc.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// The second poll, still short of requests, reads only the first page: the other still waits.
	poll()
	sc.now = sc.now.Add(2 * time.Minute)
	poll()
	if n := sc.count("GET /repos/"); n != 0 {
		t.Fatalf("%d thread requests with 50 left", n)
	}
	sc.now, reset, left = sc.now.Add(4*time.Minute), reset.Add(time.Hour), "4000"
	poll()
	for _, n := range []string{"1", "2"} {
		if sc.count("GET /repos/example-org/api/issues/"+n) == 0 {
			t.Errorf("thread %s was not fetched after the reset", n)
		}
	}
	pages := sc.count("GET /notifications?page=2")
	sc.now = sc.now.Add(time.Minute)
	poll()
	if n := sc.count("GET /notifications?page=2"); n != pages {
		t.Errorf("every page read again after catching up")
	}
}

// A user's action and a poll can cover the same thread: an action's request waits behind the
// poll's. Neither undoes what the other stored meanwhile.
func TestActionsKeepWhatAPollStored(t *testing.T) {
	ctx := context.Background()
	const before, after = "2026-02-03T10:00:00Z", "2026-02-03T11:00:00Z"
	sc := newScripted(t)
	issue := func(n string) http.HandlerFunc {
		return jsonAnswer(map[string]any{"title": "Thread " + n, "state": "open", "user": map[string]any{"login": "bob"}, "created_at": before})
	}
	var list []any
	for _, n := range []string{"1", "2", "3"} {
		list = append(list, sc.notification(n, "Issue", "issues/"+n, before))
		sc.on("GET /repos/example-org/api/issues/"+n, issue(n))
		sc.on("GET /repos/example-org/api/issues/"+n+"/comments", jsonAnswer([]any{}))
	}
	list = append(list, sc.notification("9", "RepositoryAdvisory", "", before))
	sc.on("GET /notifications", jsonAnswer(list))
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	// polled stores what a poll of new activity in a thread would, while a request is answered.
	polled := func(ref store.GitHubThreadRef, status int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if _, err := sc.acc.changeThread(ctx, ref, func(ts *ThreadState) {
				ts.UpdatedAt, ts.Synced, ts.Unread, ts.Since = after, after, true, after
				if rec := ts.Notifications["9"]; rec != nil {
					rec.UpdatedAt, rec.Unread = after, true
				}
			}); err != nil {
				t.Error(err)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte("{}"))
		}
	}
	state := func(ref store.GitHubThreadRef) *ThreadState {
		t.Helper()
		ts, err := sc.acc.loadThread(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	one, two := sc.thread(t, "issue", 1), sc.thread(t, "issue", 2)
	oneRef, _ := store.ParseGitHubNativeID(one.NativeID)
	twoRef, _ := store.ParseGitHubNativeID(two.NativeID)
	repoRef := store.GitHubThreadRef{AccountID: "github:alice", Owner: "example-org", Repo: "api", Type: store.GitHubRepoEvents}

	sc.on("PATCH /notifications/threads/1", polled(oneRef, http.StatusResetContent))
	if err := sc.acc.MarkRead(ctx, one); err != nil {
		t.Fatal(err)
	}
	if ts := state(oneRef); !ts.Unread || ts.UpdatedAt != after || ts.Since != after {
		t.Fatalf("mark read undid a poll: %+v", ts)
	}
	sc.on("PATCH /notifications/threads/9", polled(repoRef, http.StatusResetContent))
	if err := sc.acc.MarkRead(ctx, sc.repoEvents(t)); err != nil {
		t.Fatal(err)
	}
	if rec := state(repoRef).Notifications["9"]; !rec.Unread || rec.UpdatedAt != after {
		t.Fatalf("mark read undid a poll of repository events: %+v", rec)
	}
	sc.on("DELETE /notifications/threads/2", polled(twoRef, http.StatusNoContent))
	if err := sc.acc.ThreadAction(ctx, two, "done"); err != nil {
		t.Fatal(err)
	}
	if ts := state(twoRef); !ts.Done || ts.Unread || ts.UpdatedAt != after || ts.Since != after {
		t.Fatalf("done undid a poll: %+v", ts)
	}
	sc.on("GET /repos/example-org/api/issues/1/comments", func(w http.ResponseWriter, r *http.Request) {
		polled(oneRef, http.StatusOK)(httptest.NewRecorder(), r)
		jsonAnswer([]any{})(w, r)
	})
	if _, err := sc.acc.changeThread(ctx, oneRef, func(ts *ThreadState) { ts.UpdatedAt, ts.Synced, ts.Unread = before, before, false }); err != nil {
		t.Fatal(err)
	}
	if err := sc.acc.ThreadAction(ctx, one, "refresh"); err != nil {
		t.Fatal(err)
	}
	if ts := state(oneRef); !ts.Unread || ts.UpdatedAt != after || sc.thread(t, "issue", 1).UnreadCount != 1 {
		t.Fatalf("refresh undid a poll: %+v", ts)
	}

	// The other way round: Done while the poll reads the thread it will save.
	three := sc.thread(t, "issue", 3)
	threeRef, _ := store.ParseGitHubNativeID(three.NativeID)
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("3", "Issue", "issues/3", after)}))
	sc.on("GET /repos/example-org/api/issues/3/comments", func(w http.ResponseWriter, r *http.Request) {
		if _, err := sc.acc.changeThread(ctx, threeRef, func(ts *ThreadState) { ts.Done, ts.Unread = true, false }); err != nil {
			t.Error(err)
		}
		jsonAnswer([]any{})(w, r)
	})
	sc.now = sc.now.Add(time.Minute)
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if ts := state(threeRef); !ts.Done || ts.Unread || ts.Synced != after || !sc.thread(t, "issue", 3).Archived {
		t.Fatalf("a poll undid the user's Done: %+v", ts)
	}
}

func (sc *scripted) repoEvents(t *testing.T) *store.Conversation {
	t.Helper()
	ref := store.GitHubThreadRef{AccountID: "github:alice", Owner: "example-org", Repo: "api", Type: store.GitHubRepoEvents}
	id, _, err := sc.s.ConversationIDByNativeID(context.Background(), ref.NativeID())
	if err != nil || id == 0 {
		t.Fatalf("no repository conversation: %v", err)
	}
	c, err := sc.s.GetConversation(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// GraphQL names an app without the "[bot]" REST adds, and only the author's type tells it: an app
// that comments in a discussion is no person either.
func TestAppsInDiscussionsAreNotPeople(t *testing.T) {
	ctx := context.Background()
	const updated = "2026-02-03T10:00:00Z"
	sc := newScripted(t)
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Discussion", "discussions/3", updated)}))
	sc.on("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		by := func(login, typ string) map[string]any {
			if !strings.Contains(string(raw), "type: __typename") {
				return map[string]any{"login": login}
			}
			return map[string]any{"login": login, "type": typ}
		}
		jsonAnswer(map[string]any{"data": map[string]any{"repository": map[string]any{"discussion": map[string]any{
			"id": "D_3", "databaseId": 3, "title": "Ideas", "body": "Opening", "createdAt": updated, "updatedAt": updated, "author": by("bob", "User"),
			"comments": map[string]any{"nodes": []any{map[string]any{"id": "DC_1", "databaseId": 1, "body": "Welcome", "createdAt": updated,
				"updatedAt": updated, "author": by("welcome-helper", "Bot")}}}}}}})(w, r)
	})
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := sc.s.ConversationItems(ctx, sc.thread(t, "discussion", 3).ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("%d items, %v", len(items), err)
	}
	if items[0].SenderIdentityID == nil && items[1].SenderIdentityID == nil {
		t.Fatal("bob is no person")
	}
	ids, err := sc.s.IdentityIDsByNative(ctx, Network, []string{"bob", "welcome-helper"})
	if err != nil || ids["bob"] == 0 || ids["welcome-helper"] != 0 {
		t.Fatalf("identities = %v, %v", ids, err)
	}
	if n := sc.count("GET /users/welcome-helper"); n != 0 {
		t.Fatalf("an app's profile was read %d times", n)
	}
}

// A login GitHub no longer has is asked for once a week like any other, not at every poll that
// reads a thread it wrote in.
func TestGoneLoginIsLookedUpOnce(t *testing.T) {
	ctx := context.Background()
	sc := newScripted(t)
	sc.on("GET /repos/example-org/api/issues/1", jsonAnswer(map[string]any{"id": 1, "title": "Fix", "state": "open", "user": map[string]any{"login": "bob"},
		"created_at": "2026-02-01T09:00:00Z"}))
	sc.on("GET /repos/example-org/api/issues/1/comments", jsonAnswer([]any{map[string]any{"id": 11, "body": "Mine", "user": map[string]any{"login": "alice"},
		"created_at": "2026-02-01T10:00:00Z", "updated_at": "2026-02-01T10:00:00Z"}}))
	for _, updated := range []string{"2026-02-03T10:00:00Z", "2026-02-03T11:00:00Z"} {
		sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Issue", "issues/1", updated)}))
		if err := sc.acc.Poll(ctx); err != nil {
			t.Fatal(err)
		}
		sc.now = sc.now.Add(time.Minute)
	}
	if n := sc.count("GET /users/bob"); n != 1 {
		t.Fatalf("%d profile reads of a gone login, want 1", n)
	}
}

// A pull request with more reviews than one page gives them oldest first: the newest still arrive,
// though the first page never changes again.
func TestReviewsBeyondTheFirstPageArrive(t *testing.T) {
	ctx := context.Background()
	const path = "/repos/example-org/api/pulls/5"
	sc := newScripted(t)
	sc.on("GET /repos/example-org/api/issues/5", jsonAnswer(map[string]any{"id": 5, "title": "Fix", "state": "open", "user": map[string]any{"login": "bob"},
		"created_at": "2026-02-01T09:00:00Z"}))
	sc.on("GET /repos/example-org/api/issues/5/comments", jsonAnswer([]any{}))
	sc.on("GET "+path, jsonAnswer(map[string]any{"state": "closed"}))
	sc.on("GET "+path+"/comments", jsonAnswer([]any{}))
	total := 100
	sc.on("GET "+path+"/reviews", func(w http.ResponseWriter, r *http.Request) {
		from := 0
		if r.URL.Query().Get("page") == "2" {
			from = 100
		} else if total > 100 {
			w.Header().Set("Link", "<"+sc.URL+path+`/reviews?page=2>; rel="next"`)
		}
		tag := fmt.Sprintf(`"reviews-%d-%d"`, from, min(total, from+100))
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", tag)
		list := []any{}
		for i := from; i < min(total, from+100); i++ {
			list = append(list, map[string]any{"id": i + 1, "state": "APPROVED", "user": map[string]any{"login": "bob"}, "submitted_at": "2026-02-02T09:00:00Z"})
		}
		jsonAnswer(list)(w, r)
	})
	reviews := func(updated string) int {
		t.Helper()
		sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "PullRequest", "pulls/5", updated)}))
		if err := sc.acc.Poll(ctx); err != nil {
			t.Fatal(err)
		}
		sc.now = sc.now.Add(time.Minute)
		items, err := sc.s.ConversationItems(ctx, sc.thread(t, "pull", 5).ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(items) - 1 // without the opening
	}
	for i, want := range []int{100, 101, 102} {
		total = want
		if got := reviews(fmt.Sprintf("2026-02-03T1%d:00:00Z", i)); got != want {
			t.Fatalf("%d reviews, want %d", got, want)
		}
	}
}

// A comment edited on GitHub while the user's reaction to it is sent keeps its new text.
func TestReactionKeepsWhatAPollStored(t *testing.T) {
	ctx := context.Background()
	const before, after = "2026-02-03T10:00:00Z", "2026-02-03T11:00:00Z"
	sc := newScripted(t)
	sc.on("GET /notifications", jsonAnswer([]any{sc.notification("1", "Issue", "issues/1", before)}))
	sc.on("GET /repos/example-org/api/issues/1", jsonAnswer(map[string]any{"id": 1, "title": "Fix", "state": "open", "user": map[string]any{"login": "bob"},
		"created_at": before}))
	sc.on("GET /repos/example-org/api/issues/1/comments", jsonAnswer([]any{comment(11, "Old text", before, before)}))
	if err := sc.acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	conv := sc.thread(t, "issue", 1)
	it := func() *store.Item {
		t.Helper()
		items, err := sc.s.ConversationItems(ctx, conv.ID)
		if err != nil || len(items) != 2 {
			t.Fatalf("%d items, %v", len(items), err)
		}
		return items[1]
	}
	sc.on("POST /repos/example-org/api/issues/comments/11/reactions", func(w http.ResponseWriter, r *http.Request) {
		p, _ := DecodePayload(it().Payload)
		p.Body, p.UpdatedAt, p.Reactions = "New text", after, map[string]int{"+1": 2}
		raw, _ := json.Marshal(p)
		if err := sc.s.UpdateItemContent(ctx, it().ID, Summary(p), raw, ""); err != nil {
			t.Error(err)
		}
		jsonAnswer(map[string]any{"id": 77})(w, r)
	})
	if err := sc.acc.React(ctx, it(), "heart", true); err != nil {
		t.Fatal(err)
	}
	p, err := DecodePayload(it().Payload)
	if err != nil || p.Body != "New text" || p.Reactions["+1"] != 2 || p.Reactions["heart"] != 1 || p.MyReactions["heart"] != "77" {
		t.Fatalf("after reacting: %+v, %v", p, err)
	}
}
