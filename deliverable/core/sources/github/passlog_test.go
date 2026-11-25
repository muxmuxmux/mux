package github

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/github/githubtest"
)

// logged gives the fixture's account a log that the test reads.
func (pf *peopleFixture) logged() *bytes.Buffer {
	var buf bytes.Buffer
	pf.acc.log = zerolog.New(&buf)
	return &buf
}

// TestContributorsStillComputing (github.md "Pass log"): GitHub's 202 while it computes a
// repository's contributors is neither an error nor "no contributors": the repository is asked again
// at the end of the pass, and its people arrive then.
func TestContributorsStillComputing(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	pf.gh.People.Repos["example-org/api"].Computing = 1
	pf.gh.People.Repos["alice/dotfiles"].Empty = true
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	if got := pf.relationOf(t, "bob"); got != RelCollaborator {
		t.Fatalf("bob after the retry = %q", got)
	}
	p := pf.acc.loadPass(ctx)
	if p.Last == nil || len(p.Retry) != 0 || p.RetryAt != 0 {
		t.Fatalf("pass = %+v", p)
	}
	var contrib, retry StepStat
	for _, s := range p.Last.Steps {
		switch s.Step {
		case "contributors":
			contrib = s
		case "retry":
			retry = s
		}
	}
	if contrib.Skips[SkipComputing] != 1 || contrib.Skips[SkipEmpty] != 1 || contrib.Skips[SkipBig] != 1 {
		t.Fatalf("contributors = %+v", contrib)
	}
	if retry.In != 1 || retry.Out != 1 || retry.Requests != 1 || retry.Skips[SkipBot] != 1 {
		t.Fatalf("retry = %+v", retry)
	}

	// Still computing at the retry: the stored people stand, and a short pass is due later.
	pf2 := newPeopleFixture(t)
	pf2.gh.People.Repos["example-org/api"].Computing = 5
	if err := pf2.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	p2 := pf2.acc.loadPass(ctx)
	if p2.RetryAt == 0 || pf2.acc.PeopleDue(ctx).After(pf2.now.Add(20*time.Minute)) {
		t.Fatalf("no early retry: %+v due %v", p2, pf2.acc.PeopleDue(ctx))
	}
	if d, _ := pf2.acc.loadRepo(ctx, "example-org/api"); d.Contributors != 0 || len(d.ETags) != 0 {
		t.Fatalf("a 202 was stored as data: %+v", d)
	}
	if pf2.relationOf(t, "bob") != RelCollaborator {
		t.Fatal("bob still comes in through his pull requests and reviews")
	}
}

// TestPassSummariesAndPrivacy (github.md "Pass log"): the pass logs its trigger, plan, budget,
// steps with counts and skips, and totals, and the settings get the same in words; nothing logged
// names a login, a repository or an organization.
func TestPassSummariesAndPrivacy(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	buf := pf.logged()
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	for _, want := range []string{`"trigger":"first_time"`, `"steps":"repos,contributors,reviews,orgs,identities,profiles,matching,retry"`,
		`"core_per_hour":500`, `"graphql_per_hour":500`, `"message":"GitHub people pass step started"`, `"skip_fork":2`,
		`"skip_too_many_contributors":1`, `"message":"GitHub people pass finished"`, `"new":4`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s", want)
		}
	}
	for _, secret := range []string{"bob", "carol", "example-org", "dotfiles", "monorepo", "bob@example.com", "Bob Example"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log names %q", secret)
		}
	}
	v, err := pf.acc.People(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Last) != 9 || !strings.HasPrefix(v.Last[0], "First pass: ") || !strings.Contains(v.Last[0], "4 people (4 new, 0 updated)") {
		t.Fatalf("last = %q", v.Last)
	}
	if !strings.HasPrefix(v.Last[1], "repos: 5 in, 3 out") || !strings.Contains(v.Last[1], "skipped 2 fork") {
		t.Fatalf("repos line = %q", v.Last[1])
	}
	// Sync now: queued, then a running pass that is asked again says so.
	buf.Reset()
	_ = pf.acc.SyncPeopleNow(ctx)
	if !strings.Contains(buf.String(), `"trigger":"manual","message":"GitHub people pass queued"`) {
		t.Fatalf("queued: %s", buf.String())
	}
	_ = pf.acc.PeoplePass(ctx)
	if p := pf.acc.loadPass(ctx); p.Last.Trigger != TriggerManual || p.Last.NotModified == 0 {
		t.Fatalf("second pass = %+v", p.Last)
	}
}

// TestStepLines: the summaries in words.
func TestStepLines(t *testing.T) {
	s := StepStat{Step: "contributors", In: 36, Out: 35, Requests: 72, NotModified: 10, Started: 1, Ended: 2, WaitedMS: 420000,
		Skips: map[string]int{SkipComputing: 1, SkipBot: 3}, Counts: map[string]int{"contributors": 120}}
	if got := s.Line(); got != "contributors: 36 in, 35 out, 72 requests (10 not modified); 120 contributors; skipped 1 202 pending, 3 bot; waited 7m" {
		t.Fatalf("line = %q", got)
	}
	s.Ended, s.Errors = 0, 2
	if got := s.Line(); !strings.HasSuffix(got, "; 2 errors; waited 7m (running)") {
		t.Fatalf("running line = %q", got)
	}
	ps := PassSummary{Trigger: TriggerScopeChange, Started: 0, Ended: 95 * 60 * 1000, Requests: 300, NotModified: 120, People: 40, New: 3, Updated: 1, Links: 210, Errors: 1}
	if got := ps.Line(); got != "New permissions pass: 300 requests (120 not modified), 40 people (3 new, 1 updated), 210 links, 1 errors, took 1h35m" {
		t.Fatalf("pass line = %q", got)
	}
	for path, want := range map[string]string{
		"/repos/example-org/api/contributors?per_page=100": "repo.contributors",
		"/repos/example-org/api/commits?author=bob":        "repo.commits",
		"/orgs/example-org/members?page=2":                 "org.members",
		"/orgs/example-org/teams/platform/members":         "team.members",
		"https://api.github.com/user/orgs?per_page=100":    "user.orgs",
		"/users/bob": "user.profile",
	} {
		if got := endpointKind(path); got != want {
			t.Errorf("endpointKind(%s) = %s", path, got)
		}
	}
	if hid("Example-Org") != hid("example-org") || len(hid("x")) != 8 || hid("a") == hid("b") {
		t.Error("hid")
	}
}

// TestWaitShowsInTheView (github.md "Pacing"): a pass waiting for budget says so, with when its
// next step can go.
func TestWaitShowsInTheView(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	pf.gh.People.Limit = 120 // 12 an hour
	if err := pf.acc.PeoplePass(ctx); err != errPaused {
		t.Fatalf("pass = %v", err)
	}
	v, _ := pf.acc.People(ctx)
	if !v.Running || !strings.HasPrefix(v.Wait, "GitHub rate budget") || v.WaitUntil <= pf.now.UnixMilli() || len(v.Current) == 0 {
		t.Fatalf("view = %+v", v)
	}
}

// TestScopeChangeQueuesAPass (github.md "New permissions"): once the token has the scopes again,
// a pass is queued with that trigger.
func TestScopeChangeQueuesAPass(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	pf.gh.Scopes = "notifications, repo"
	pf.poll(t)
	pf.acc.okState(ctx, "CONNECTED")
	pf.gh.Lock(func() { pf.gh.Scopes = "notifications, repo, read:org, read:user" })
	pf.gh.Touch()
	pf.now = pf.now.Add(2 * time.Minute)
	pf.poll(t)
	p := pf.acc.loadPass(ctx)
	if !p.Requested || p.Trigger != TriggerScopeChange {
		t.Fatalf("pass = %+v", p)
	}
	_ = githubtest.Contrib{}
}
