package graph

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"most/core/sources/github"
	"most/core/store"
)

// ghFixture is alice's GitHub account with the people pass's state for example-org (fictional).
func ghFixture(t *testing.T) (*fixture, map[string]int64) {
	f := newFixture(t)
	if err := f.st.UpsertAccount(f.ctx, &store.Account{ID: "github:alice", Kind: "code", Network: "github", LoginID: "alice"}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{
		"bob":   f.person("Bob Example", "directory", "github/bob"),
		"carol": f.person("Carol Example", "engaged", "github/carol", "gmail/carol@example.com"),
		"erin":  f.person("Erin Example", "directory", "github/erin"),
		"frank": f.person("Frank Example", "directory", "github/frank"),
	}
	rel := map[string]string{"bob": github.RelCollaborator, "carol": github.RelCollaborator, "erin": github.RelTeam}
	for login, r := range rel {
		var id int64
		_ = f.st.DB.QueryRow(`SELECT id FROM most_identity WHERE network = 'github' AND native_id = ?`, login).Scan(&id)
		if err := f.st.AddIdentitySource(f.ctx, id, "github:alice", store.OriginDirectory, r, 1); err != nil {
			t.Fatal(err)
		}
	}
	recent := f.now.AddDate(0, -2, 0).UnixMilli()
	old := f.now.AddDate(-6, 0, 0).UnixMilli()
	put := func(key string, v any) {
		raw, _ := json.Marshal(v)
		if err := f.st.SetSourceState(f.ctx, "github:alice", key, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	put("gh/people/repos", map[string]any{"repos": map[string]any{
		"example-org/api":  map[string]any{"name": "example-org/api", "mine": map[string]any{"c": 12}},
		"example-org/tool": map[string]any{"name": "example-org/tool", "fork": true, "mine": map[string]any{"c": 1}},
	}})
	put("gh/people/repo/example-org/api", github.RepoData{Name: "example-org/api", Contributors: 3, People: map[string]*github.Activity{
		"alice": {Commits: 12, First: recent, Last: recent},
		"bob":   {Commits: 34, PRs: 2, First: recent, Last: recent},
		"carol": {Commits: 3, PRs: 1, First: old, Last: old},
	}, Reviews: []github.ReviewCount{{By: "bob", Of: "alice", Count: 5}, {By: "alice", Of: "bob", Count: 3}, {By: "bob", Of: "carol", Count: 2}}})
	// A fork's data, had it been stored, never counts.
	put("gh/people/repo/example-org/tool", github.RepoData{Name: "example-org/tool", Contributors: 2, People: map[string]*github.Activity{
		"bob": {Commits: 9}, "frank": {Commits: 9}}})
	put("gh/people/org/example-org", github.OrgData{Login: "example-org", Members: []string{"alice", "bob", "carol", "erin", "frank"},
		Teams: []github.TeamData{{Slug: "platform", Name: "Platform", Members: []string{"alice", "bob", "erin"}}}})
	return f, ids
}

// TestGitHubLinks (graph.md "Edge kinds"): co-contributors, reviews, teams and organizations link
// people, never the user; activity more than 3 years apart counts half; forks give nothing; a
// repository is never a node.
func TestGitHubLinks(t *testing.T) {
	f, ids := ghFixture(t)
	f.on()
	n, err := f.g.networkOf(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n.persons[ids["bob"]] == nil || n.persons[ids["erin"]] == nil || n.persons[ids["frank"]] != nil {
		t.Fatalf("nodes: bob %v erin %v frank %v", n.persons[ids["bob"]] != nil, n.persons[ids["erin"]] != nil, n.persons[ids["frank"]] != nil)
	}
	for _, p := range n.persons {
		if strings.Contains(p.Name, "/") {
			t.Fatalf("a repository became a node: %q", p.Name)
		}
	}
	kind := func(a, b, k string) *EdgeKind {
		e := n.edges[pairOf(ids[a], ids[b])]
		if e == nil {
			return nil
		}
		return e.kinds[k]
	}
	// bob and carol: a repository of 3 (weight 1), halved for 6 years apart; 2 reviews (1); one org.
	if k := kind("bob", "carol", EdgeGHRepo); k == nil || math.Abs(k.Weight-0.5) > 1e-9 || k.Evidence[0] != "example-org/api" {
		t.Fatalf("bob–carol gh_repo = %+v", k)
	}
	if k := kind("bob", "carol", EdgeGHReview); k == nil || k.Weight != 1 {
		t.Fatalf("bob–carol gh_review = %+v", k)
	}
	if k := kind("bob", "carol", EdgeGHOrg); k == nil || math.Abs(k.Weight-1) > 1e-9 {
		t.Fatalf("bob–carol gh_org = %+v", k)
	}
	// bob and erin: the platform team of 3 (weight 1) and the organization.
	if k := kind("bob", "erin", EdgeGHTeam); k == nil || math.Abs(k.Weight-1) > 1e-9 || k.Evidence[0] != "@example-org/platform" {
		t.Fatalf("bob–erin gh_team = %+v", k)
	}
	// The fork gives bob and frank nothing (frank is not even a node).
	if kind("bob", "frank", EdgeGHRepo) != nil {
		t.Fatal("a fork linked people")
	}
	cs, _ := f.g.Connections(f.ctx, ids["bob"], 0)
	if len(cs) != 2 || !strings.Contains(cs[0].Line+cs[1].Line, "both contributed to example-org/api") {
		t.Fatalf("connections = %+v", cs)
	}
	// Weights as documented.
	for n, want := range map[int]float64{3: 1, 15: 0.5, 100: 0.3} {
		if got := ghRepoWeight(n); math.Abs(got-want) > 0.01 {
			t.Errorf("gh_repo(%d) = %.2f", n, got)
		}
	}
	for n, want := range map[int]float64{4: 1, 16: 0.5, 50: 0.35} {
		if got := ghTeamWeight(n); math.Abs(got-want) > 0.01 {
			t.Errorf("gh_team(%d) = %.2f", n, got)
		}
	}
	for n, want := range map[int]float64{8: 1, 16: 0.75, 50: 0.53, 1000: 0.3} {
		if got := ghOrgWeight(n); math.Abs(got-want) > 0.01 {
			t.Errorf("gh_org(%d) = %.2f", n, got)
		}
	}
	// Turning the source off removes the links and the GitHub-only nodes.
	if err = f.g.SetSourceOn(f.ctx, SourceGitHub, false); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Hour)
	n, _ = f.g.networkOf(f.ctx)
	if n.persons[ids["bob"]] != nil || len(n.edges) != 0 {
		t.Fatalf("source off: bob %v, %d edges", n.persons[ids["bob"]] != nil, len(n.edges))
	}
}

// TestGitHubProfileSection (graph.md "GitHub"): together, reviews, teams and orgs, and the profile.
func TestGitHubProfileSection(t *testing.T) {
	f, ids := ghFixture(t)
	var bobID int64
	_ = f.st.DB.QueryRow(`SELECT id FROM most_identity WHERE native_id = 'bob'`).Scan(&bobID)
	_ = f.st.SetIdentityExtraField(f.ctx, bobID, github.ProfileExtra, github.Profile{Login: "bob", Company: "@example-org", Bio: "Builds caches"})
	f.on()
	secs, err := f.g.GitHub(f.ctx, ids["bob"])
	if err != nil || len(secs) != 1 {
		t.Fatalf("sections = %+v %v", secs, err)
	}
	s := secs[0]
	if len(s.Together) != 1 || !strings.HasPrefix(s.Together[0].Line, "example-org/api · you 12 commits, Bob 34 commits") {
		t.Fatalf("together = %+v", s.Together)
	}
	if s.Reviews != "Reviewed 5 of your pull requests · you reviewed 3 of theirs" {
		t.Fatalf("reviews = %q", s.Reviews)
	}
	if strings.Join(s.Groups, "|") != "Both in @example-org/platform|Member of example-org" {
		t.Fatalf("groups = %v", s.Groups)
	}
	if s.Profile == nil || s.Profile.Bio != "Builds caches" || s.Relation != github.RelCollaborator || s.URL != "https://github.com/bob" {
		t.Fatalf("section = %+v", s)
	}
}
