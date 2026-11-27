package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"most/core/sources/github"
)

// GitHub in Graph (graph.md "Edge kinds", "GitHub"): the people pass's state, read from the main
// store, links the people who share a repository, a review, a team or an organization, and gives
// the profile its GitHub block. Repositories, teams and organizations are evidence, never nodes.

// GitHub edge kinds.
const (
	EdgeGHReview = "gh_review"
	EdgeGHRepo   = "gh_repo"
	EdgeGHTeam   = "gh_team"
	EdgeGHOrg    = "gh_org"
	EdgeGHThread = "gh_thread"
)

const (
	maxGHTeam      = 50
	maxGHOrg       = 1000
	maxGHWriters   = 10
	ghApartHalving = 3 * 365 * 24 * time.Hour
)

// ghRepoWeight is gh_repo's weight in a repository of n contributors: 2 ÷ log₂(n + 1), at most 1.5.
func ghRepoWeight(n int) float64 { return math.Min(1.5, 2/math.Log2(float64(n)+1)) }

// ghTeamWeight is gh_team's weight in a team of n: 2 ÷ log₂(max(n, 4)).
func ghTeamWeight(n int) float64 { return 2 / math.Log2(math.Max(float64(n), 4)) }

// ghOrgWeight is gh_org's weight in an organization of n members: 3 ÷ log₂(max(n, 8)), a medium
// link close to a small team's (graph.md "GitHub weights").
func ghOrgWeight(n int) float64 { return 3 / math.Log2(math.Max(float64(n), 8)) }

// apart reports whether two people's dated activity is more than 3 years apart.
func apart(a, b *github.Activity) bool {
	if a == nil || b == nil || a.First == 0 || b.First == 0 {
		return false
	}
	gap := int64(0)
	if a.Last < b.First {
		gap = b.First - a.Last
	} else if b.Last < a.First {
		gap = a.First - b.Last
	}
	return time.Duration(gap)*time.Millisecond > ghApartHalving
}

// githubLogins maps every github identity's login to its person.
func (g *Graph) githubLogins(ctx context.Context) (map[string]int64, error) {
	rows, err := g.main.QueryContext(ctx, `SELECT i.native_id, pi.person_id FROM most_identity i
		JOIN most_person_identity pi ON pi.identity_id = i.id WHERE i.network = ?`, github.Network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var login string
		var pid int64
		if err = rows.Scan(&login, &pid); err != nil {
			return nil, err
		}
		out[strings.ToLower(login)] = pid
	}
	return out, rows.Err()
}

// githubNodesQuery adds the people the GitHub people pass imported to Graph's nodes.
const githubNodesQuery = ` OR id IN (SELECT pi.person_id FROM most_person_identity pi
	JOIN most_identity i ON i.id = pi.identity_id JOIN most_identity_source src ON src.identity_id = i.id
	WHERE i.network = 'github' AND src.origin = 'directory' AND src.relation IN ('collaborator', 'team', 'org_member'))`

// linkGitHub adds the gh_* edges.
func (g *Graph) linkGitHub(ctx context.Context, n *network, link func(x, y int64, kind string, w, max float64, ev string)) error {
	if !g.SourceOn(ctx, SourceGitHub) {
		return nil
	}
	states, err := github.LoadPeople(ctx, g.main)
	if err != nil {
		return err
	}
	person, err := g.githubLogins(ctx)
	if err != nil {
		return err
	}
	for _, ps := range states {
		me := ps.Login
		for _, d := range ps.Repos {
			// Co-contributors in a repository of at most 100 contributors.
			if !d.Big {
				size := d.Contributors
				var logins []string
				for login, act := range d.People {
					if login != me && (act.Commits > 0 || act.PRs > 0) {
						logins = append(logins, login)
					}
				}
				size = max(size, len(logins))
				if size <= github.BigRepo {
					sort.Strings(logins)
					w := ghRepoWeight(size)
					// The user's own co-contributors (graph.md "Links to the user").
					if mine, ok := d.People[me]; ok && (mine.Commits > 0 || mine.PRs > 0) {
						for _, login := range logins {
							ww := w
							if apart(mine, d.People[login]) {
								ww /= 2
							}
							n.linkMe(person[login], EdgeGHRepo, ww, 3, d.Name)
						}
					}
					for i := range logins {
						for j := i + 1; j < len(logins); j++ {
							x, y := person[logins[i]], person[logins[j]]
							ww := w
							if apart(d.People[logins[i]], d.People[logins[j]]) {
								ww /= 2
							}
							link(x, y, EdgeGHRepo, ww, 3, d.Name)
						}
					}
				}
			}
			for _, r := range d.Reviews {
				if r.By == me || r.Of == me {
					other := r.By
					if other == me {
						other = r.Of
					}
					if other != me {
						n.linkMe(person[other], EdgeGHReview, 0.5*float64(r.Count), 3, d.Name)
					}
					continue
				}
				link(person[r.By], person[r.Of], EdgeGHReview, 0.5*float64(r.Count), 3, d.Name)
			}
		}
		for _, o := range ps.Orgs {
			if !o.TooBig && len(o.Members) <= maxGHOrg {
				var members []int64
				seen := map[int64]bool{}
				for _, m := range o.Members {
					if p := person[m]; p != 0 && m != me && n.persons[p] != nil && !seen[p] {
						seen[p] = true
						members = append(members, p)
					}
				}
				sort.Slice(members, func(i, j int) bool { return members[i] < members[j] })
				w := ghOrgWeight(len(o.Members))
				// The organizations are the user's own.
				for _, m := range members {
					n.linkMe(m, EdgeGHOrg, w, 1, o.Login)
				}
				for i := range members {
					for j := i + 1; j < len(members); j++ {
						link(members[i], members[j], EdgeGHOrg, w, 1, o.Login)
					}
				}
			}
			for _, t := range o.Teams {
				if t.TooBig || len(t.Members) < 2 || len(t.Members) > maxGHTeam {
					continue
				}
				w := ghTeamWeight(len(t.Members))
				if slices.Contains(t.Members, me) {
					seen := map[int64]bool{}
					for _, m := range t.Members {
						if p := person[m]; m != me && !seen[p] {
							seen[p] = true
							n.linkMe(p, EdgeGHTeam, w, 1.5, "@"+o.Login+"/"+t.Slug)
						}
					}
				}
				for i := range t.Members {
					for j := i + 1; j < len(t.Members); j++ {
						if t.Members[i] == me || t.Members[j] == me {
							continue
						}
						link(person[t.Members[i]], person[t.Members[j]], EdgeGHTeam, w, 1.5, "@"+o.Login+"/"+t.Slug)
					}
				}
			}
		}
	}
	// Threads the user holds: everyone who wrote in the same issue or pull request.
	return g.scanMembers(ctx, `SELECT it.conversation_id, c.title, pi.person_id, c.id FROM most_item it
		JOIN most_conversation c ON c.id = it.conversation_id
		JOIN most_item_identity ii ON ii.item_id = it.id JOIN most_person_identity pi ON pi.identity_id = ii.identity_id
		WHERE it.kind = 'github' AND ii.role = 'from' ORDER BY 1`, nil, func(_ int64, title string, members []int64) {
		if len(members) < 2 || len(members) > maxGHWriters {
			return
		}
		if i := strings.IndexByte(title, ' '); i > 0 {
			title = title[:i] // "owner/repo#12"
		}
		for i := range members {
			for j := i + 1; j < len(members); j++ {
				link(members[i], members[j], EdgeGHThread, 0.25, 1.5, title)
			}
		}
		if self, others := n.splitSelf(members); self {
			for _, o := range others {
				n.linkMe(o, EdgeGHThread, 0.25, 1.5, title)
			}
		}
	})
}

// describeGitHub says a GitHub kind of a link in words.
func describeGitHub(k *EdgeKind, plural func(int, string, string) string) (string, []Evidence) {
	var why []Evidence
	src := SourceGitHub
	switch k.Kind {
	case EdgeGHRepo:
		for _, ev := range k.Evidence {
			why = append(why, Evidence{Source: src, Label: "Both contributed to " + ev})
		}
		return "both contributed to " + strings.Join(firstN(k.Evidence, 2), ", "), why
	case EdgeGHReview:
		for _, ev := range k.Evidence {
			why = append(why, Evidence{Source: src, Label: "Reviewed each other's pull requests in " + ev})
		}
		return "reviews on GitHub", why
	case EdgeGHTeam:
		for _, ev := range k.Evidence {
			why = append(why, Evidence{Source: src, Label: "Both in " + ev})
		}
		return "both in " + strings.Join(firstN(k.Evidence, 2), ", "), why
	case EdgeGHOrg:
		for _, ev := range k.Evidence {
			why = append(why, Evidence{Source: src, Label: "Both in " + ev + " on GitHub"})
		}
		return "both in " + strings.Join(firstN(k.Evidence, 2), ", ") + " on GitHub", why
	case EdgeGHThread:
		for _, ev := range k.Evidence {
			why = append(why, Evidence{Source: src, Label: "Both wrote in " + ev})
		}
		return plural(k.Count, "GitHub thread", "GitHub threads") + " together", why
	}
	return "", nil
}

// GitHubTogether is one repository the user and the person both have activity in.
type GitHubTogether struct {
	Repo   string `json:"repo"`
	Line   string `json:"line"`
	Mine   int    `json:"mine"`
	Theirs int    `json:"theirs"`
	From   int    `json:"from,omitempty"` // years, when known
	To     int    `json:"to,omitempty"`
}

// GitHubSection is the profile's GitHub block (graph.md "GitHub").
type GitHubSection struct {
	Login    string            `json:"login"`
	Name     string            `json:"name,omitempty"`
	URL      string            `json:"url"`
	Profile  *github.Profile   `json:"profile,omitempty"`
	Together []GitHubTogether  `json:"together"`
	Reviews  string            `json:"reviews,omitempty"`
	Groups   []string          `json:"groups"`
	Relation string            `json:"relation,omitempty"`
	Sources  map[string]string `json:"sources,omitempty"`
}

func describeActivity(a github.Activity) (string, int) {
	switch {
	case a.Commits > 0:
		return fmt.Sprintf("%d commit%s", a.Commits, map[bool]string{true: "", false: "s"}[a.Commits == 1]), a.Commits
	case a.PRs > 0:
		return fmt.Sprintf("%d pull request%s", a.PRs, map[bool]string{true: "", false: "s"}[a.PRs == 1]), a.PRs
	case a.Reviews > 0:
		return fmt.Sprintf("%d review%s", a.Reviews, map[bool]string{true: "", false: "s"}[a.Reviews == 1]), a.Reviews
	}
	return "", 0
}

// GitHub answers the profile's GitHub block for a person: one entry per GitHub identity of theirs.
func (g *Graph) GitHub(ctx context.Context, personID int64) ([]GitHubSection, error) {
	out := []GitHubSection{}
	if g.State() != StateOn || !g.SourceOn(ctx, SourceGitHub) {
		return out, nil
	}
	rows, err := g.main.QueryContext(ctx, `SELECT i.native_id, i.display_name, COALESCE(json_extract(i.extra, '$.github'), ''),
		COALESCE((SELECT src.relation FROM most_identity_source src WHERE src.identity_id = i.id AND src.origin = 'directory' LIMIT 1), '')
		FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id
		WHERE pi.person_id = ? AND i.network = ? ORDER BY i.native_id`, personID, github.Network)
	if err != nil {
		return nil, err
	}
	type ident struct{ login, name, profile, relation string }
	var idents []ident
	for rows.Next() {
		var x ident
		if err = rows.Scan(&x.login, &x.name, &x.profile, &x.relation); err != nil {
			rows.Close()
			return nil, err
		}
		idents = append(idents, x)
	}
	rows.Close()
	if len(idents) == 0 {
		return out, nil
	}
	states, err := github.LoadPeople(ctx, g.main)
	if err != nil {
		return nil, err
	}
	first := strings.Fields(g.personName(ctx, personID))
	them := "They"
	if len(first) > 0 {
		them = first[0]
	}
	for _, x := range idents {
		login := strings.ToLower(x.login)
		s := GitHubSection{Login: x.login, Name: x.name, URL: "https://github.com/" + x.login, Together: []GitHubTogether{}, Groups: []string{},
			Relation: x.relation}
		if x.profile != "" {
			var p github.Profile
			if json.Unmarshal([]byte(x.profile), &p) == nil {
				s.Profile = &p
			}
		}
		reviewedMine, iReviewed := 0, 0
		groups := map[string]bool{}
		for _, ps := range states {
			if ps.Login == login {
				continue
			}
			for _, d := range ps.Repos {
				theirs := d.People[login]
				mine := ps.MyActivity(d)
				for _, r := range d.Reviews {
					if r.By == login && r.Of == ps.Login {
						reviewedMine += r.Count
					}
					if r.By == ps.Login && r.Of == login {
						iReviewed += r.Count
					}
				}
				if theirs == nil || !theirs.Any() || !mine.Any() {
					continue
				}
				ml, mn := describeActivity(mine)
				tl, tn := describeActivity(*theirs)
				t := GitHubTogether{Repo: d.Name, Mine: mn, Theirs: tn, Line: d.Name + " · you " + ml + ", " + them + " " + tl}
				lo, hi := theirs.First, theirs.Last
				if mine.First > 0 && (lo == 0 || mine.First < lo) {
					lo = mine.First
				}
				hi = max(hi, mine.Last)
				if lo > 0 {
					t.From, t.To = time.UnixMilli(lo).UTC().Year(), time.UnixMilli(hi).UTC().Year()
					if t.From == t.To {
						t.Line += fmt.Sprintf(" · %d", t.From)
					} else {
						t.Line += fmt.Sprintf(" · %d–%d", t.From, t.To)
					}
				}
				s.Together = append(s.Together, t)
			}
			for _, o := range ps.Orgs {
				for _, tm := range o.Teams {
					if containsLogin(tm.Members, login) && containsLogin(tm.Members, ps.Login) {
						groups["Both in @"+o.Login+"/"+tm.Slug] = true
					}
				}
				if containsLogin(o.Members, login) {
					groups["Member of "+o.Login] = true
				}
			}
		}
		sort.SliceStable(s.Together, func(i, j int) bool {
			a, b := s.Together[i], s.Together[j]
			if a.Mine+a.Theirs != b.Mine+b.Theirs {
				return a.Mine+a.Theirs > b.Mine+b.Theirs
			}
			return a.Repo < b.Repo
		})
		var parts []string
		if reviewedMine > 0 {
			parts = append(parts, fmt.Sprintf("Reviewed %d of your pull requests", reviewedMine))
		}
		if iReviewed > 0 {
			parts = append(parts, fmt.Sprintf("you reviewed %d of theirs", iReviewed))
		}
		if len(parts) > 0 {
			parts[0] = strings.ToUpper(parts[0][:1]) + parts[0][1:]
			s.Reviews = strings.Join(parts, " · ")
		}
		for gname := range groups {
			s.Groups = append(s.Groups, gname)
		}
		sort.Strings(s.Groups)
		out = append(out, s)
	}
	return out, nil
}

func containsLogin(list []string, login string) bool {
	for _, x := range list {
		if x == login {
			return true
		}
	}
	return false
}

// personName is a person's display name ("" when unknown).
func (g *Graph) personName(ctx context.Context, personID int64) string {
	var name string
	_ = g.main.QueryRowContext(ctx, `SELECT display_name FROM most_person WHERE id = ?`, personID).Scan(&name)
	return name
}
