package github

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/github/githubtest"
	"most/core/store"
)

// teamFixture is a GitHub account "alice" in example-org (teams example-team and platform) and
// other-org (team devs).
func teamFixture(t *testing.T) *fixture {
	t.Helper()
	writeGap = time.Millisecond
	gh := githubtest.New(token)
	t.Cleanup(gh.Close)
	gh.Teams = []string{"example-org/example-team", "example-org/platform", "other-org/devs"}
	s := openStore(t)
	f := &fixture{gh: gh, s: s, sink: &testSink{}, now: time.Now()}
	_ = s.UpsertAccount(context.Background(), &store.Account{ID: "github:alice", Kind: "code", Network: Network, LoginID: "alice"})
	f.acc = New(Options{Login: "alice", Token: token, Store: s, Sink: f.sink, Log: zerolog.Nop(), API: gh.URL,
		Now: func() time.Time { return f.now }})
	return f
}

// thread adds an issue whose notification has reason, opened two hours ago by author.
func (f *fixture) thread(repo string, n int, reason, author string) *githubtest.Thread {
	past := f.now.Add(-2 * time.Hour)
	return f.gh.Add(&githubtest.Thread{Repo: repo, Number: n, Type: "Issue", Title: "Thread", User: author, Body: "Opening",
		Created: past, Reason: reason, Unread: true, Updated: past})
}

func (f *fixture) issueConv(t *testing.T, th *githubtest.Thread) *store.Conversation {
	t.Helper()
	owner, name, _ := strings.Cut(th.Repo, "/")
	return f.conv(t, store.GitHubThreadRef{AccountID: f.acc.ID(), Owner: owner, Repo: name, Type: threadType(th.Type), Number: th.Number})
}

// alerts counts the notifications of a thread's items.
func (f *fixture) alerts(t *testing.T, th *githubtest.Thread) int {
	t.Helper()
	c := f.issueConv(t, th)
	n := 0
	for _, id := range f.sink.alerted {
		if id == c.ID {
			n++
		}
	}
	return n
}

func TestIgnoreTeamOnlyMentionsPerOrg(t *testing.T) {
	ctx := context.Background()
	f := teamFixture(t)
	teamOnly := f.thread("example-org/api", 1, "team_mention", "bob")
	direct := f.thread("example-org/api", 2, "mention", "bob")
	otherOrg := f.thread("other-org/web", 3, "team_mention", "bob")
	both := f.thread("example-org/api", 4, "team_mention", "bob")
	bothMention := f.thread("example-org/api", 5, "mention", "bob")
	mine := f.thread("example-org/api", 6, "team_mention", "alice")
	review := f.thread("example-org/api", 7, "review_requested", "bob")
	f.poll(t)
	if f.sink.notified != 0 {
		t.Fatalf("first sync notified %d", f.sink.notified)
	}
	if err := f.acc.SetTeamMention(ctx, "Example-Org", "", true); err != nil {
		t.Fatal(err)
	}

	f.now = f.now.Add(2 * time.Minute)
	at := f.now.Add(-time.Minute)
	f.gh.AddComment(teamOnly, "bob", "@example-org/example-team please take a look", at)
	f.gh.AddComment(direct, "bob", "@alice what do you think?", at)
	f.gh.AddComment(otherOrg, "bob", "cc @other-org/devs", at)
	f.gh.AddComment(both, "bob", "@example-org/example-team and @alice: thoughts?", at)
	f.gh.AddComment(bothMention, "bob", "@alice, @example-org/example-team", at)
	f.gh.AddComment(mine, "bob", "@example-org/example-team see the issue above", at)
	f.gh.AddComment(review, "bob", "@example-org/example-team review please", at)
	f.poll(t)

	for _, c := range []struct {
		name string
		th   *githubtest.Thread
		want int
	}{
		{"team-only mention in the opted-in org", teamOnly, 0},
		{"direct mention", direct, 1},
		{"team mention in another org", otherOrg, 1},
		{"team and direct mention, reported as team_mention", both, 1},
		{"team and direct mention, reported as mention", bothMention, 1},
		{"team mention in the user's own thread", mine, 1},
		{"review requested", review, 1},
	} {
		if got := f.alerts(t, c.th); got != c.want {
			t.Errorf("%s: %d notifications, want %d", c.name, got, c.want)
		}
	}

	// The quiet thread still arrives, unread, with the new comment.
	conv := f.issueConv(t, teamOnly)
	items, _ := f.s.ConversationItems(ctx, conv.ID)
	if conv.UnreadCount != 1 || len(items) != 2 {
		t.Fatalf("quiet thread: unread %d, %d items", conv.UnreadCount, len(items))
	}

	// A later direct mention in the same thread notifies.
	f.now = f.now.Add(2 * time.Minute)
	f.gh.AddComment(teamOnly, "carol", "@alice can you confirm?", f.now.Add(-time.Minute))
	f.poll(t)
	if got := f.alerts(t, teamOnly); got != 1 {
		t.Fatalf("direct mention after a team mention: %d notifications", got)
	}

	// Turning the switch off notifies team mentions again.
	if err := f.acc.SetTeamMention(ctx, "example-org", "", false); err != nil {
		t.Fatal(err)
	}
	again := f.thread("example-org/api", 8, "team_mention", "bob")
	f.poll(t)
	f.now = f.now.Add(2 * time.Minute)
	f.gh.AddComment(again, "bob", "@example-org/example-team", f.now.Add(-time.Minute))
	f.poll(t)
	if got := f.alerts(t, again); got != 1 {
		t.Fatalf("after turning it off: %d notifications", got)
	}
}

func TestIgnoreTeamOnlyMentionsPerTeam(t *testing.T) {
	ctx := context.Background()
	f := teamFixture(t)
	ignored := f.thread("example-org/api", 1, "team_mention", "bob")
	kept := f.thread("example-org/api", 2, "team_mention", "bob")
	unknown := f.thread("example-org/api", 3, "team_mention", "bob")
	f.poll(t)

	tm, err := f.acc.TeamMentions(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(tm.Orgs) != 2 || tm.Orgs[0].Org != "example-org" || len(tm.Orgs[0].Teams) != 2 || tm.Orgs[1].Org != "other-org" || tm.TeamsError != "" {
		t.Fatalf("team mentions = %+v", tm)
	}
	if err = f.acc.SetTeamMention(ctx, "example-org", "Example-Team", true); err != nil {
		t.Fatal(err)
	}
	tm, _ = f.acc.TeamMentions(ctx, false)
	if o := tm.Orgs[0]; o.All || !o.Teams[0].Ignored || o.Teams[0].Slug != "example-team" || o.Teams[1].Ignored {
		t.Fatalf("after ticking example-team: %+v", o)
	}

	f.now = f.now.Add(2 * time.Minute)
	at := f.now.Add(-time.Minute)
	f.gh.AddComment(ignored, "bob", "@example-org/example-team.", at)
	f.gh.AddComment(kept, "bob", "@example-org/example-team @example-org/platform", at)
	f.gh.AddComment(unknown, "bob", "no team named here", at)
	f.poll(t)
	if got := f.alerts(t, ignored); got != 0 {
		t.Errorf("ignored team: %d notifications", got)
	}
	if got := f.alerts(t, kept); got != 1 {
		t.Errorf("an unignored team is mentioned too: %d notifications", got)
	}
	if got := f.alerts(t, unknown); got != 1 {
		t.Errorf("no team found: %d notifications", got)
	}
}

func TestTeamMentionsWithoutTeamScope(t *testing.T) {
	ctx := context.Background()
	f := teamFixture(t)
	f.gh.TeamsForbidden = true
	th := f.thread("example-org/api", 1, "team_mention", "bob")
	f.thread("alice/dotfiles", 2, "author", "alice")
	f.poll(t)
	tm, err := f.acc.TeamMentions(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	// The organisations come from the repositories seen, never the user's own; the switch works.
	if len(tm.Orgs) != 1 || tm.Orgs[0].Org != "example-org" || len(tm.Orgs[0].Teams) != 0 || tm.TeamsError == "" {
		t.Fatalf("team mentions = %+v", tm)
	}
	if err = f.acc.SetTeamMention(ctx, "example-org", "", true); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Minute)
	f.gh.AddComment(th, "bob", "@example-org/example-team", f.now.Add(-time.Minute))
	f.poll(t)
	if got := f.alerts(t, th); got != 0 {
		t.Fatalf("team-only mention: %d notifications", got)
	}
}

func TestMentionMatching(t *testing.T) {
	for _, c := range []struct {
		body string
		want bool
	}{
		{"@alice hi", true}, {"hi @Alice.", true}, {"(@alice)", true},
		{"@alicex", false}, {"bob@alice.example.com", false}, {"@example-org/alice", false}, {"@alice-team", false},
	} {
		if got := mentionsLogin(c.body, "alice"); got != c.want {
			t.Errorf("mentionsLogin(%q) = %v", c.body, got)
		}
	}
	got := mentionedTeams("@Example-Org/Example-Team, @other-org/devs and @example-org/platform.", "example-org")
	if len(got) != 2 || got[0] != "example-team" || got[1] != "platform" {
		t.Errorf("mentionedTeams = %v", got)
	}
}

func TestTeamOnlyPullRequestsStayVisibleAndPersonalInvolvementSticks(t *testing.T) {
	ctx := context.Background()
	f := teamFixture(t)
	pull := func(n int, reviewers, teams, assignees []string) *githubtest.Thread {
		past := f.now.Add(-2 * time.Hour)
		return f.gh.Add(&githubtest.Thread{Repo: "example-org/api", Number: n, Type: "PullRequest", Title: "Fixture pull",
			User: "bob", Body: "Opening", Created: past, Updated: past, Unread: true, Reason: "review_requested",
			Reviewers: reviewers, RequestedTeams: teams, Assignees: assignees})
	}
	team := []string{"example-team"}
	quiet := pull(1, []string{}, team, nil)
	direct := pull(2, []string{"alice"}, team, nil)
	unknown := pull(3, nil, team, nil)
	assigned := pull(4, []string{}, team, []string{"alice"})
	otherTeam := pull(5, []string{}, []string{"platform"}, nil)
	if _, err := f.acc.TeamMentions(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := f.acc.SetTeamMention(ctx, "example-org", "example-team", true); err != nil {
		t.Fatal(err)
	}
	f.poll(t)
	f.now = f.now.Add(2 * time.Minute)
	for _, pr := range []*githubtest.Thread{quiet, direct, unknown, assigned, otherTeam} {
		f.gh.AddComment(pr, "bob", "Review notes", f.now.Add(-time.Minute))
	}
	f.poll(t)
	if got := f.alerts(t, quiet); got != 0 {
		t.Fatalf("verified team request alerted %d times", got)
	}
	for _, pr := range []*githubtest.Thread{direct, unknown, assigned, otherTeam} {
		if got := f.alerts(t, pr); got != 1 {
			t.Fatalf("personal, unknown or unmuted request %d alerted %d times", pr.Number, got)
		}
	}
	account, err := f.s.GetAccount(ctx, f.acc.ID())
	if err != nil {
		t.Fatal(err)
	}
	quietID := f.issueConv(t, quiet).ID
	checkHub := func(expectQuiet bool) {
		t.Helper()
		mutes, err := TeamMutedConversations(ctx, f.s, account)
		if err != nil || mutes[quietID] != expectQuiet || (expectQuiet && len(mutes) != 1) {
			t.Fatalf("computed team mutes: %+v, %v", mutes, err)
		}
		rows, err := f.s.ListThreads(ctx, store.HubFilter{MutedConvs: mutes})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ConversationID == quietID {
				if row.UnreadCount != 1 || row.Muted != expectQuiet {
					t.Fatalf("muted thread changed unread or visibility: %+v", row)
				}
				return
			}
		}
		t.Fatal("team rule hid a thread")
	}
	checkHub(true)
	conv := f.issueConv(t, quiet)
	if conv.Muted {
		t.Fatal("automatic team mute changed the stored manual mute")
	}
	if err := f.acc.SetTeamMention(ctx, "example-org", "example-team", false); err != nil {
		t.Fatal(err)
	}
	checkHub(false)
	if err := f.acc.SetTeamMention(ctx, "example-org", "example-team", true); err != nil {
		t.Fatal(err)
	}
	checkHub(true)
	stale, ref, err := f.acc.Thread(ctx, conv)
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Minute)
	f.gh.AddComment(quiet, "carol", "@alice please review", f.now.Add(-time.Minute))
	f.poll(t)
	checkHub(false)
	if err := f.acc.saveThread(ctx, ref, stale); err != nil || !stale.DirectInvolvement {
		t.Fatalf("an older writer overwrote direct involvement: %+v, %v", stale, err)
	}
	checkHub(false)
	f.now = f.now.Add(2 * time.Minute)
	f.gh.AddComment(quiet, "bob", "New team review", f.now.Add(-time.Minute))
	f.poll(t)
	checkHub(false)
	if got := f.alerts(t, quiet); got != 2 {
		t.Fatalf("verified personal involvement was not sticky: %d alerts", got)
	}
	if err = f.s.SetConversationMuted(ctx, quietID, true); err != nil {
		t.Fatal(err)
	}
	rows, err := f.s.ListThreads(ctx, store.HubFilter{MutedOnly: true})
	if err != nil || len(rows) != 1 || rows[0].ConversationID != quietID {
		t.Fatalf("manual mute did not apply independently: %+v, %v", rows, err)
	}
}

// The team settings open while GitHub gives no answer: with the teams read last, their rules, and
// no word that GitHub refused the list. The next request reads the list again.
func TestTeamMentionsWhileGitHubDoesNotAnswer(t *testing.T) {
	ctx := context.Background()
	sc := newScripted(t)
	teams := func(slugs ...string) http.HandlerFunc {
		list := []any{}
		for _, slug := range slugs {
			list = append(list, map[string]any{"slug": slug, "name": slug, "organization": map[string]any{"login": "example-org"}})
		}
		return jsonAnswer(list)
	}
	sc.on("GET /user/teams", teams("example-team"))
	if _, err := sc.acc.TeamMentions(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := sc.acc.SetTeamMention(ctx, "example-org", "example-team", true); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		answer http.HandlerFunc
	}{
		{"502", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }},
		{"no answer", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }},
		{"rate limit", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		}},
	} {
		sc.now = sc.now.Add(2 * time.Hour)
		sc.on("GET /user/teams", c.answer)
		tm, err := sc.acc.TeamMentions(ctx, false)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(tm.Orgs) != 1 || len(tm.Orgs[0].Teams) != 1 || !tm.Orgs[0].Teams[0].Ignored || tm.TeamsError != "" {
			t.Fatalf("%s: %+v", c.name, tm)
		}
	}
	// Without an hour's wait: the failed attempts did not count as reading the list.
	sc.now = sc.now.Add(2 * time.Minute)
	sc.on("GET /user/teams", teams("example-team", "platform"))
	if tm, err := sc.acc.TeamMentions(ctx, false); err != nil || len(tm.Orgs[0].Teams) != 2 {
		t.Fatalf("after GitHub answered again: %+v, %v", tm, err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := sc.acc.TeamMentions(stopped, true); err == nil {
		t.Fatal("a cancelled request answered")
	}
}

// A team thread saved without its evidence gets it once, when the account starts: the same mutes,
// without the hub reading its items each time.
func TestTeamEvidenceIsKeptForThreadsSavedWithoutIt(t *testing.T) {
	ctx := context.Background()
	f := teamFixture(t)
	quiet := f.thread("example-org/api", 1, "team_mention", "bob")
	mine := f.thread("example-org/api", 2, "team_mention", "bob")
	f.gh.AddComment(quiet, "bob", "@example-org/example-team please", f.now.Add(-time.Hour))
	f.gh.AddComment(mine, "bob", "@alice please", f.now.Add(-time.Hour))
	if _, err := f.acc.TeamMentions(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := f.acc.SetTeamMention(ctx, "example-org", "example-team", true); err != nil {
		t.Fatal(err)
	}
	f.poll(t)
	checkMutes := func() {
		t.Helper()
		account, err := f.s.GetAccount(ctx, f.acc.ID())
		if err != nil {
			t.Fatal(err)
		}
		m, err := TeamMutedConversations(ctx, f.s, account)
		if err != nil || len(m) != 1 || !m[f.issueConv(t, quiet).ID] {
			t.Fatalf("mutes = %v, %v", m, err)
		}
	}
	if _, err := f.s.DB.Exec(`UPDATE most_source_state
		SET value = json_remove(value, '$.team_evidence_read', '$.mentioned_teams', '$.direct_involvement') WHERE key GLOB 'gh/thread/*'`); err != nil {
		t.Fatal(err)
	}
	checkMutes()
	if err := f.acc.backfillTeamEvidence(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _, err := f.acc.Thread(ctx, f.issueConv(t, quiet))
	if err != nil || !ts.TeamEvidenceRead || len(ts.MentionedTeams) != 1 || ts.DirectInvolvement || ts.UpdatedAt == "" {
		t.Fatalf("team thread = %+v, %v", ts, err)
	}
	if ts, _, err = f.acc.Thread(ctx, f.issueConv(t, mine)); err != nil || !ts.TeamEvidenceRead || !ts.DirectInvolvement {
		t.Fatalf("thread with a direct mention = %+v, %v", ts, err)
	}
	checkMutes()
}
