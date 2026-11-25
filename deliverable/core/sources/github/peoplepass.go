package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"most/core/store"
)

// The people pass (github.md "People from GitHub"): per account, a paced, resumable pass reads the
// user's non-fork repositories and who is active in them, the user's organizations and teams, and
// those people's profiles, then imports them as directory identities. Graph reads its state to link
// them (graph.md "Edge kinds").

const (
	pastYearsEvery = 30 * 24 * time.Hour
	profileBatch   = 50
	prPage         = 50
	pausedRetry    = 5 * time.Minute
	recheckEvery   = time.Hour
)

// Pass steps, run in order; each saves its progress.
const (
	stepRepos = iota
	stepContributors
	stepPulls
	stepOrgs
	stepIdentities
	stepProfiles
	stepCommits
	stepDone
)

var stepNames = []string{"repositories", "contributors", "pull requests", "organizations", "identities", "profiles", "commit emails", "done"}

// errPaused stops a pass for now: no budget the inbox could spare, a rate limit, the token
// rejected, or Graph turned off. The pass continues later where it stopped.
var errPaused = errors.New("GitHub people pass paused")

// passState is the pass's progress (github.md "Schedule").
type passState struct {
	Running      bool  `json:"running,omitempty"`
	Requested    bool  `json:"requested,omitempty"` // Sync now
	Step         int   `json:"step,omitempty"`
	Index        int   `json:"index,omitempty"`
	Gen          int64 `json:"gen,omitempty"`
	Started      int64 `json:"started,omitempty"`
	LastFinished int64 `json:"last_finished,omitempty"`
	// Counts of the running or last pass, for the log and the settings.
	Requests    int `json:"requests,omitempty"`
	NotModified int `json:"not_modified,omitempty"`
	People      int `json:"people,omitempty"`
}

func (a *Account) load(ctx context.Context, key string, v any) error {
	_, err := a.opts.Store.SourceStateJSON(ctx, a.opts.AccountID, key, v)
	return err
}

func (a *Account) save(ctx context.Context, key string, v any) error {
	return a.opts.Store.SetSourceStateJSON(ctx, a.opts.AccountID, key, v)
}

func (a *Account) peopleSettings(ctx context.Context) PeopleSettings {
	var s PeopleSettings
	_ = a.load(ctx, peopleSettingsKey, &s)
	return s
}

func (a *Account) loadPass(ctx context.Context) passState {
	var p passState
	_ = a.load(ctx, passKey, &p)
	return p
}

func everyDuration(every string) time.Duration {
	switch every {
	case EveryDaily:
		return 24 * time.Hour
	case EveryMonthly:
		return 30 * 24 * time.Hour
	}
	return 7 * 24 * time.Hour
}

// KickPeople asks the pass runner to look again now (a setting changed, Graph turned on).
func (a *Account) KickPeople() {
	select {
	case a.peopleKick <- struct{}{}:
	default:
	}
}

// SyncPeopleNow starts a pass at once, still paced (github.md "People settings").
func (a *Account) SyncPeopleNow(ctx context.Context) error {
	a.stateMu.Lock()
	p := a.loadPass(ctx)
	p.Requested = true
	err := a.save(ctx, passKey, &p)
	a.stateMu.Unlock()
	a.log.Info().Msg("GitHub people pass requested")
	a.KickPeople()
	return err
}

// PeopleDue is when the next pass is due (github.md "Schedule"): at once while one is running or
// Sync now was asked, else one interval after the last finished pass, at once for the first; zero
// for Manual, which runs only on Sync now.
func (a *Account) PeopleDue(ctx context.Context) time.Time {
	p := a.loadPass(ctx)
	now := a.opts.Now()
	if p.Running || p.Requested {
		return now
	}
	every := a.peopleSettings(ctx).every()
	switch {
	case every == EveryManual:
		return time.Time{}
	case p.LastFinished == 0:
		return now
	}
	return time.UnixMilli(p.LastFinished).Add(everyDuration(every))
}

// peopleWait is how long until the pass should next run, at most recheckEvery.
func (a *Account) peopleWait(ctx context.Context) time.Duration {
	due := a.PeopleDue(ctx)
	if due.IsZero() {
		return recheckEvery
	}
	return min(max(0, due.Sub(a.opts.Now())), recheckEvery)
}

func (a *Account) peopleReady() bool {
	a.mu.Lock()
	stopped := a.stopped
	a.mu.Unlock()
	return !stopped && a.opts.PeopleOn != nil && a.opts.PeopleOn() && (a.opts.Hold == nil || !a.opts.Hold())
}

// RunPeople runs the people pass whenever it is due and allowed, until ctx ends.
func (a *Account) RunPeople(ctx context.Context) {
	retry := time.Duration(0)
	for ctx.Err() == nil {
		wait := max(a.peopleWait(ctx), retry)
		if !a.peopleReady() {
			wait = max(wait, recheckEvery)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-a.peopleKick:
			t.Stop()
			retry = 0
			continue
		}
		if !a.peopleReady() || a.peopleWait(ctx) > 0 {
			continue
		}
		err := a.PeoplePass(ctx)
		switch {
		case err == nil:
			retry = 0
		case errors.Is(err, errPaused) || isStop(err):
			retry = pausedRetry
		case ctx.Err() != nil:
			return
		default:
			a.log.Warn().Err(err).Msg("GitHub people pass failed; trying again later")
			retry = recheckEvery
		}
	}
}

// PeoplePass runs (or continues) one full pass. It returns errPaused when it must wait for
// budget; its progress is saved after every step and repository.
func (a *Account) PeoplePass(ctx context.Context) error {
	a.passMu.Lock()
	defer a.passMu.Unlock()
	if a.opts.PeopleOn == nil || !a.opts.PeopleOn() {
		return errPaused
	}
	a.stateMu.Lock()
	p := a.loadPass(ctx)
	if !p.Running {
		last := p.LastFinished
		p = passState{Running: true, Started: a.opts.Now().UnixMilli(), Gen: a.opts.Now().UnixMilli(), LastFinished: last}
		a.log.Info().Msg("GitHub people pass started")
	}
	err := a.save(ctx, passKey, &p)
	a.stateMu.Unlock()
	if err != nil {
		return err
	}
	a.pass = &p
	defer func() { a.pass = nil }()
	saveProgress := func() error {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
		cur := a.loadPass(ctx)
		p.Requested = p.Requested && cur.Requested
		return a.save(ctx, passKey, &p)
	}
	for p.Step < stepDone {
		before := p.Requests
		err := a.runStep(ctx, &p, saveProgress)
		if serr := saveProgress(); serr != nil && err == nil {
			err = serr
		}
		if err != nil {
			if errors.Is(err, errPaused) || isStop(err) {
				a.log.Info().Str("step", stepNames[p.Step]).Int("requests", p.Requests-before).Msg("GitHub people pass paused")
			}
			return err
		}
		a.log.Info().Str("step", stepNames[p.Step]).Int("requests", p.Requests-before).Int("not_modified", p.NotModified).
			Int("people", p.People).Msg("GitHub people pass step done")
		p.Step++
		p.Index = 0
	}
	p.Running, p.Requested = false, false
	p.LastFinished = a.opts.Now().UnixMilli()
	a.log.Info().Int("requests", p.Requests).Int("not_modified", p.NotModified).Int("people", p.People).
		Dur("took", a.opts.Now().Sub(time.UnixMilli(p.Started))).Msg("GitHub people pass finished")
	return saveProgress()
}

func (a *Account) runStep(ctx context.Context, p *passState, save func() error) error {
	switch p.Step {
	case stepRepos:
		return a.stepRepos(ctx)
	case stepContributors:
		return a.eachRepo(ctx, p, save, a.stepContributors)
	case stepPulls:
		return a.eachRepo(ctx, p, save, a.stepPulls)
	case stepOrgs:
		return a.stepOrgs(ctx, p, save)
	case stepIdentities:
		n, err := a.importIdentities(ctx, p.Gen)
		p.People = n
		return err
	case stepProfiles:
		return a.stepProfiles(ctx, p, save)
	case stepCommits:
		return a.stepCommits(ctx, p, save)
	}
	return nil
}

// ---- paced requests ----

// sleepFor waits d or until ctx ends; tests replace it to move a fake clock.
func (a *Account) sleepFor(ctx context.Context, d time.Duration) error {
	if a.sleep != nil {
		return a.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// pace waits for the pacer to allow cost on resource. It pauses the pass instead when the inbox
// could run short (github.md "Pacing"): fewer than 100 REST requests left, a rate limit, a rejected
// token, or the people pass turned off.
func (a *Account) pace(ctx context.Context, resource string, cost float64) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		a.mu.Lock()
		stopped := a.stopped
		a.mu.Unlock()
		if stopped || a.client.Low() || !a.client.BlockedUntil().IsZero() || a.opts.PeopleOn == nil || !a.opts.PeopleOn() {
			return errPaused
		}
		wait := a.pacer.Take(resource, cost)
		if wait == 0 {
			return nil
		}
		if wait > pausedRetry {
			return errPaused
		}
		if err := a.sleepFor(ctx, wait); err != nil {
			return err
		}
	}
}

func (a *Account) count(notModified bool) {
	if a.pass != nil {
		a.pass.Requests++
		if notModified {
			a.pass.NotModified++
		}
	}
}

// pget is a paced, conditional GET. A 304 gives its token back.
func (a *Account) pget(ctx context.Context, path, etag string, v any) (*Response, error) {
	if err := a.pace(ctx, ResourceREST, 1); err != nil {
		return nil, err
	}
	resp, err := a.client.Do(ctx, Request{Path: path, ETag: etag})
	if err != nil {
		a.count(false)
		return nil, err
	}
	a.count(resp.NotModified)
	if resp.NotModified {
		a.pacer.Refund(ResourceREST, 1)
		return resp, nil
	}
	if v != nil && resp.Status != 204 && len(strings.TrimSpace(string(resp.Body))) > 0 {
		if err = json.Unmarshal(resp.Body, v); err != nil {
			return nil, fmt.Errorf("decode %s: %w", path, err)
		}
	}
	return resp, nil
}

// pgraphql is a paced GraphQL query, one point each (the pass's queries ask for at most 100 nodes
// per connection).
func (a *Account) pgraphql(ctx context.Context, query string, vars map[string]any, v any) error {
	if err := a.pace(ctx, ResourceGraphQL, 1); err != nil {
		return err
	}
	a.count(false)
	return a.client.GraphQL(ctx, query, vars, v)
}

// skippable is an answer about one repository or organization that should not stop the pass: gone,
// not readable with this token, or behind single sign-on.
func skippable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != 429
}

// ---- step 1: the user's repositories ----

type gqlRepoContrib struct {
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
		IsFork        bool   `json:"isFork"`
	} `json:"repository"`
	Contributions struct {
		TotalCount int `json:"totalCount"`
	} `json:"contributions"`
}

const yearsQuery = `#people
query { viewer { login contributionsCollection { contributionYears } } }`

const yearQuery = `#people
query($from: DateTime!, $to: DateTime!) { viewer { contributionsCollection(from: $from, to: $to) {
  commitContributionsByRepository(maxRepositories: 100) { repository { nameWithOwner isFork } contributions { totalCount } }
  pullRequestContributionsByRepository(maxRepositories: 100) { repository { nameWithOwner isFork } contributions { totalCount } }
  pullRequestReviewContributionsByRepository(maxRepositories: 100) { repository { nameWithOwner isFork } contributions { totalCount } }
} } }`

// yearsState keeps each contribution year's repositories, so a year read again replaces itself.
type yearsState struct {
	ReposState
	Years map[string]map[string]*RepoInfo `json:"years,omitempty"`
	Own   map[string]*RepoInfo            `json:"own,omitempty"`
}

func (a *Account) stepRepos(ctx context.Context) error {
	var ys yearsState
	if err := a.load(ctx, reposKey, &ys); err != nil {
		return err
	}
	if ys.Years == nil {
		ys.Years = map[string]map[string]*RepoInfo{}
	}
	var yr struct {
		Viewer struct {
			ContributionsCollection struct {
				ContributionYears []int `json:"contributionYears"`
			} `json:"contributionsCollection"`
		} `json:"viewer"`
	}
	if err := a.pgraphql(ctx, yearsQuery, nil, &yr); err != nil {
		return err
	}
	now := a.opts.Now()
	readPast := ys.YearsRead == 0 || now.Sub(time.UnixMilli(ys.YearsRead)) >= pastYearsEvery
	for _, year := range yr.Viewer.ContributionsCollection.ContributionYears {
		key := strconv.Itoa(year)
		if year != now.Year() && !readPast && ys.Years[key] != nil {
			continue
		}
		from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		to := from.AddDate(1, 0, 0).Add(-time.Second)
		var out struct {
			Viewer struct {
				ContributionsCollection struct {
					Commits []gqlRepoContrib `json:"commitContributionsByRepository"`
					PRs     []gqlRepoContrib `json:"pullRequestContributionsByRepository"`
					Reviews []gqlRepoContrib `json:"pullRequestReviewContributionsByRepository"`
				} `json:"contributionsCollection"`
			} `json:"viewer"`
		}
		if err := a.pgraphql(ctx, yearQuery, map[string]any{"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339)}, &out); err != nil {
			return err
		}
		repos := map[string]*RepoInfo{}
		add := func(list []gqlRepoContrib, set func(*Activity, int)) {
			for _, c := range list {
				name := lower(c.Repository.NameWithOwner)
				if name == "" {
					continue
				}
				r := repos[name]
				if r == nil {
					r = &RepoInfo{Name: name}
					repos[name] = r
				}
				r.Fork = r.Fork || c.Repository.IsFork
				set(&r.Mine, c.Contributions.TotalCount)
				r.Mine.date(from.UnixMilli())
				r.Mine.date(min(to.UnixMilli(), now.UnixMilli()))
			}
		}
		cc := out.Viewer.ContributionsCollection
		add(cc.Commits, func(m *Activity, n int) { m.Commits += n })
		add(cc.PRs, func(m *Activity, n int) { m.PRs += n })
		add(cc.Reviews, func(m *Activity, n int) { m.Reviews += n })
		ys.Years[key] = repos
	}
	if readPast {
		ys.YearsRead = now.UnixMilli()
	}
	// The user's own repositories.
	var own []ghRepoFull
	resp, err := a.pget(ctx, "/user/repos?affiliation=owner&per_page=100", ys.OwnETag, &own)
	switch {
	case err != nil && !skippable(err):
		return err
	case err == nil && !resp.NotModified:
		ys.OwnETag = resp.ETag
		ys.Own = map[string]*RepoInfo{}
		for _, r := range own {
			name := lower(r.FullName)
			ys.Own[name] = &RepoInfo{Name: name, Fork: r.Fork, Own: true}
		}
	}
	// Merge: every year's counts summed, the own flag, and fork wherever GitHub said so.
	all := map[string]*RepoInfo{}
	for _, repos := range ys.Years {
		for name, r := range repos {
			m := all[name]
			if m == nil {
				m = &RepoInfo{Name: name}
				all[name] = m
			}
			m.Fork = m.Fork || r.Fork
			m.Mine.Commits += r.Mine.Commits
			m.Mine.PRs += r.Mine.PRs
			m.Mine.Reviews += r.Mine.Reviews
			m.Mine.date(r.Mine.First)
			m.Mine.date(r.Mine.Last)
		}
	}
	for name, r := range ys.Own {
		m := all[name]
		if m == nil {
			m = &RepoInfo{Name: name}
			all[name] = m
		}
		m.Own = true
		m.Fork = m.Fork || r.Fork
	}
	ys.Repos = all
	forks := 0
	for name, r := range all {
		if r.Fork {
			// Forks are dropped entirely: nothing of theirs is kept (github.md "What it reads").
			forks++
			_ = a.opts.Store.SetSourceState(ctx, a.opts.AccountID, repoPrefix+name, "")
		}
	}
	a.log.Info().Int("repositories", len(all)-forks).Int("forks_ignored", forks).Msg("GitHub repositories read")
	return a.save(ctx, reposKey, &ys)
}

type ghRepoFull struct {
	FullName string `json:"full_name"`
	Fork     bool   `json:"fork"`
}

// activeRepos lists the non-fork repositories in organizations that are on, by name.
func (a *Account) activeRepos(ctx context.Context) ([]string, error) {
	var ys yearsState
	if err := a.load(ctx, reposKey, &ys); err != nil {
		return nil, err
	}
	settings := a.peopleSettings(ctx)
	var out []string
	for name, r := range ys.Repos {
		if r.Fork || !settings.orgOn(strings.Split(name, "/")[0]) {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// eachRepo runs f for each active repository from the saved index on, saving after each.
func (a *Account) eachRepo(ctx context.Context, p *passState, save func() error, f func(context.Context, string) error) error {
	repos, err := a.activeRepos(ctx)
	if err != nil {
		return err
	}
	for ; p.Index < len(repos); p.Index++ {
		name := repos[p.Index]
		if !a.peopleSettings(ctx).orgOn(strings.Split(name, "/")[0]) {
			continue
		}
		if err = f(ctx, name); err != nil {
			if skippable(err) {
				a.log.Info().Err(err).Msg("GitHub repository not readable; skipped")
				continue
			}
			return err
		}
		if err = save(); err != nil {
			return err
		}
	}
	return nil
}

func (a *Account) loadRepo(ctx context.Context, name string) (*RepoData, error) {
	d := &RepoData{Name: name}
	if err := a.load(ctx, repoPrefix+name, d); err != nil {
		return nil, err
	}
	d.Name = name
	if d.ETags == nil {
		d.ETags = map[string]string{}
	}
	return d, nil
}

func repoAPI(name string) string {
	owner, repo, _ := strings.Cut(name, "/")
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

// ---- step 2: contributors ----

type ghContributor struct {
	Login         string `json:"login"`
	Type          string `json:"type"`
	Contributions int    `json:"contributions"`
}

func (a *Account) stepContributors(ctx context.Context, name string) error {
	d, err := a.loadRepo(ctx, name)
	if err != nil {
		return err
	}
	if d.Pages == nil {
		d.Pages = map[string]map[string]int{}
	}
	changed := false
	next := repoAPI(name) + "/contributors?per_page=100"
	more := false
	for page := 1; next != "" && page <= contribPages; page++ {
		key := "contributors/" + strconv.Itoa(page)
		var list []ghContributor
		resp, err := a.pget(ctx, next, d.ETags[key], &list)
		if err != nil {
			return err
		}
		if resp.NotModified {
			// Unchanged: this page's contributors stand as stored.
			next = d.ETags[key+"/next"]
		} else {
			changed = true
			d.ETags[key] = resp.ETag
			counts := map[string]int{}
			for _, c := range list {
				login := lower(c.Login)
				if login == "" || isBot(login) || strings.EqualFold(c.Type, "Bot") {
					continue // bots and anonymous contributors never count
				}
				counts[login] += c.Contributions
			}
			d.Pages[strconv.Itoa(page)] = counts
			next = nextLink(resp.Header)
			d.ETags[key+"/next"] = next
		}
		if page == contribPages && next != "" {
			more = true
		}
		if next == "" {
			for p := page + 1; p <= contribPages; p++ {
				delete(d.Pages, strconv.Itoa(p))
			}
		}
	}
	if !changed {
		return nil
	}
	for _, act := range d.People {
		act.Commits = 0
	}
	n := 0
	for _, counts := range d.Pages {
		for login, c := range counts {
			n++
			d.person(login).Commits += c
		}
	}
	d.Contributors, d.Big = n, n > BigRepo || more
	return a.save(ctx, repoPrefix+name, d)
}

// ---- step 3: pull requests and reviews ----

type gqlPR struct {
	Number    int    `json:"number"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Author    *struct {
		Login string `json:"login"`
	} `json:"author"`
	Reviews struct {
		Nodes []struct {
			Author *struct {
				Login string `json:"login"`
			} `json:"author"`
			State       string `json:"state"`
			SubmittedAt string `json:"submittedAt"`
		} `json:"nodes"`
	} `json:"reviews"`
}

type gqlPage struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

const pullsQuery = `#people
query($owner: String!, $name: String!, $after: String) { repository(owner: $owner, name: $name) { isFork
  pullRequests(first: 50, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) { pageInfo { hasNextPage endCursor }
    nodes { number createdAt updatedAt author { login } reviews(first: 30) { nodes { author { login } state submittedAt } } } } } }`

const searchPullsQuery = `#people
query($q: String!, $after: String) { search(query: $q, type: ISSUE, first: 50, after: $after) { pageInfo { hasNextPage endCursor }
  nodes { ... on PullRequest { number createdAt updatedAt author { login } reviews(first: 30) { nodes { author { login } state submittedAt } } } } } }`

func msOf(ts string) int64 {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func (a *Account) stepPulls(ctx context.Context, name string) error {
	d, err := a.loadRepo(ctx, name)
	if err != nil {
		return err
	}
	owner, repo, _ := strings.Cut(name, "/")
	if d.SeenPRs == nil {
		d.SeenPRs = map[string]bool{}
	}
	newest := d.PRSince
	after := ""
	for {
		var prs []gqlPR
		var page gqlPage
		vars := map[string]any{"after": nil}
		if after != "" {
			vars["after"] = after
		}
		if d.Big {
			q := "repo:" + name + " is:pr involves:" + a.opts.Login
			if d.PRSince != "" {
				q += " updated:>=" + d.PRSince[:min(10, len(d.PRSince))]
			}
			vars["q"] = q
			var out struct {
				Search struct {
					PageInfo gqlPage `json:"pageInfo"`
					Nodes    []gqlPR `json:"nodes"`
				} `json:"search"`
			}
			if err = a.pgraphql(ctx, searchPullsQuery, vars, &out); err != nil {
				return err
			}
			prs, page = out.Search.Nodes, out.Search.PageInfo
		} else {
			vars["owner"], vars["name"] = owner, repo
			var out struct {
				Repository *struct {
					IsFork       bool `json:"isFork"`
					PullRequests struct {
						PageInfo gqlPage `json:"pageInfo"`
						Nodes    []gqlPR `json:"nodes"`
					} `json:"pullRequests"`
				} `json:"repository"`
			}
			if err = a.pgraphql(ctx, pullsQuery, vars, &out); err != nil {
				return err
			}
			if out.Repository == nil {
				return nil
			}
			if out.Repository.IsFork {
				// A fork after all: dropped entirely.
				return a.opts.Store.SetSourceState(ctx, a.opts.AccountID, repoPrefix+name, "")
			}
			prs, page = out.Repository.PullRequests.Nodes, out.Repository.PullRequests.PageInfo
		}
		stop := false
		for _, pr := range prs {
			if pr.Number == 0 {
				continue
			}
			if d.PRSince != "" && pr.UpdatedAt <= d.PRSince && !d.Big {
				stop = true
				break
			}
			newest = maxTime(newest, pr.UpdatedAt)
			author := ""
			if pr.Author != nil {
				author = lower(pr.Author.Login)
			}
			num := strconv.Itoa(pr.Number)
			if author != "" && !isBot(author) && !d.SeenPRs[num] {
				d.SeenPRs[num] = true
				act := d.person(author)
				act.PRs++
				act.date(msOf(pr.CreatedAt))
			}
			for _, rv := range pr.Reviews.Nodes {
				if rv.Author == nil {
					continue
				}
				by := lower(rv.Author.Login)
				switch rv.State {
				case "APPROVED", "CHANGES_REQUESTED", "COMMENTED":
				default:
					continue
				}
				if by == "" || by == author || isBot(by) || d.SeenPRs[num+"/"+by] {
					continue
				}
				d.SeenPRs[num+"/"+by] = true
				ts := msOf(rv.SubmittedAt)
				act := d.person(by)
				act.Reviews++
				act.date(ts)
				if author != "" && !isBot(author) {
					d.addReview(by, author, ts)
				}
			}
		}
		if stop || !page.HasNextPage || page.EndCursor == "" {
			break
		}
		after = page.EndCursor
	}
	d.PRSince = newest
	return a.save(ctx, repoPrefix+name, d)
}

// ---- step 4: organizations, members and teams ----

type ghOrg struct {
	Login string `json:"login"`
}

func (a *Account) stepOrgs(ctx context.Context, p *passState, save func() error) error {
	var os OrgsState
	if err := a.load(ctx, orgsKey, &os); err != nil {
		return err
	}
	if missing := a.MissingScopes(); len(missing) > 0 && containsStr(missing, "read:org") {
		// Without read:org, the organizations are only the owners of the user's repositories, and
		// none of them is read (github.md "New permissions").
		repos, _ := a.activeRepos(ctx)
		seen := map[string]bool{}
		os.Orgs, os.Error = nil, "needs_read_org"
		for _, name := range repos {
			owner := strings.Split(name, "/")[0]
			if owner != a.opts.Login && !seen[owner] {
				seen[owner] = true
				os.Orgs = append(os.Orgs, OrgInfo{Login: owner, Error: "needs_read_org"})
			}
		}
		return a.save(ctx, orgsKey, &os)
	}
	if p.Index == 0 {
		var list []ghOrg
		resp, err := a.pget(ctx, "/user/orgs?per_page=100", os.ETag, &list)
		if err != nil && !skippable(err) {
			return err
		}
		if err != nil {
			os.Error = err.Error()
		} else if !resp.NotModified {
			os.ETag, os.Error = resp.ETag, ""
			prev := map[string]OrgInfo{}
			for _, o := range os.Orgs {
				prev[o.Login] = o
			}
			os.Orgs = nil
			for _, o := range list {
				login := lower(o.Login)
				info := prev[login]
				info.Login = login
				if info.Error == "needs_read_org" {
					info.Error = ""
				}
				os.Orgs = append(os.Orgs, info)
			}
		}
		if err = a.save(ctx, orgsKey, &os); err != nil {
			return err
		}
		p.Index = 1
		if err = save(); err != nil {
			return err
		}
	}
	if p.Index == 1 {
		if _, err := a.myTeams(ctx, &os); err != nil {
			return err
		}
		p.Index = 2
		if err := save(); err != nil {
			return err
		}
	}
	teams := os.Teams
	// Index 0 is the list, 1 the user's teams; organization i is index i+2.
	for ; p.Index-2 < len(os.Orgs); p.Index++ {
		info := &os.Orgs[p.Index-2]
		if !a.peopleSettings(ctx).orgOn(info.Login) {
			continue
		}
		if err := a.readOrg(ctx, info, teams); err != nil {
			return err
		}
		if err := a.save(ctx, orgsKey, &os); err != nil {
			return err
		}
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}

// myTeams lists the user's teams for the pass, paced and conditional; the team-mention settings
// keep their own list (github.md "Team mentions").
func (a *Account) myTeams(ctx context.Context, os *OrgsState) ([]Team, error) {
	var list []apiTeam
	resp, err := a.pget(ctx, "/user/teams?per_page=100", os.TeamsETag, &list)
	switch {
	case err != nil && skippable(err):
		return nil, nil
	case err != nil:
		return nil, err
	case resp.NotModified:
		return os.Teams, nil
	}
	os.TeamsETag, os.Teams = resp.ETag, nil
	for _, t := range list {
		if t.Slug != "" && t.Organization.Login != "" {
			os.Teams = append(os.Teams, Team{Org: lower(t.Organization.Login), Slug: lower(t.Slug), Name: t.Name})
		}
	}
	return os.Teams, a.save(ctx, orgsKey, os)
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var ssoRe = regexp.MustCompile(`url=(\S+)`)

// readOrg reads an organization's members (up to maxOrgMembers) and the user's teams in it.
func (a *Account) readOrg(ctx context.Context, info *OrgInfo, myTeams []Team) error {
	org := info.Login
	d := &OrgData{Login: org}
	if err := a.load(ctx, orgPrefix+org, d); err != nil {
		return err
	}
	d.Login = org
	if d.ETags == nil {
		d.ETags = map[string]string{}
	}
	var members []string
	changed := false
	next := "/orgs/" + url.PathEscape(org) + "/members?per_page=100"
	tooBig := false
	for page := 1; next != ""; page++ {
		if page > orgMemberPages {
			tooBig = true
			break
		}
		key := "members/" + strconv.Itoa(page)
		var list []ghUser
		resp, err := a.pget(ctx, next, d.ETags[key], &list)
		if err != nil {
			if skippable(err) {
				info.Error = err.Error()
				if strings.Contains(strings.ToLower(err.Error()), "sso") || strings.Contains(strings.ToLower(err.Error()), "single sign-on") {
					info.Error = "sso"
				}
				return a.save(ctx, orgPrefix+org, d)
			}
			return err
		}
		if resp.NotModified {
			next = d.ETags[key+"/next"]
			continue
		}
		changed = true
		d.ETags[key] = resp.ETag
		for _, u := range list {
			if l := lower(u.Login); l != "" && !isBot(l) && !strings.EqualFold(u.Type, "Bot") {
				members = append(members, l)
			}
		}
		next = nextLink(resp.Header)
		d.ETags[key+"/next"] = next
	}
	if changed {
		sort.Strings(members)
		d.Members, d.TooBig = members, tooBig
		if tooBig {
			d.Members = nil
		}
	}
	info.Error = ""
	info.Members = len(d.Members)
	if d.TooBig {
		info.Members = maxOrgMembers + 1
	}
	// Saved before the teams, so a pause there does not read the members again.
	if err := a.save(ctx, orgPrefix+org, d); err != nil {
		return err
	}
	// The user's teams in this organization, with their members.
	prev := map[string]TeamData{}
	for _, t := range d.Teams {
		prev[t.Slug] = t
	}
	d.Teams = nil
	for _, t := range myTeams {
		if t.Org != org {
			continue
		}
		td := prev[t.Slug]
		td.Slug, td.Name = t.Slug, t.Name
		var list []ghUser
		resp, err := a.pget(ctx, "/orgs/"+url.PathEscape(org)+"/teams/"+url.PathEscape(t.Slug)+"/members?per_page=100", td.ETag, &list)
		switch {
		case err != nil && skippable(err):
		case err != nil:
			return err
		case !resp.NotModified:
			td.ETag = resp.ETag
			defer func() { _ = a.save(ctx, orgPrefix+org, d) }()
			td.Members = nil
			for _, u := range list {
				if l := lower(u.Login); l != "" && !isBot(l) {
					td.Members = append(td.Members, l)
				}
			}
			sort.Strings(td.Members)
			td.TooBig = nextLink(resp.Header) != "" || len(td.Members) > maxTeamMembers
		}
		d.Teams = append(d.Teams, td)
	}
	return a.save(ctx, orgPrefix+org, d)
}

// ---- step 5: identities ----

// ownPeople is this account's people state.
func (a *Account) ownPeople(ctx context.Context) (*PeopleState, error) {
	all, err := LoadPeople(ctx, a.opts.Store.DB)
	if err != nil {
		return nil, err
	}
	for _, ps := range all {
		if ps.AccountID == a.opts.AccountID {
			return ps, nil
		}
	}
	return &PeopleState{AccountID: a.opts.AccountID, Login: a.opts.Login, RepoInfo: map[string]*RepoInfo{}}, nil
}

// importIdentities writes every person the state relates to the user as a github directory
// identity with generation gen, then removes the account's directory rows of earlier generations
// (github.md "Who becomes an identity"). It reports how many people there are.
func (a *Account) importIdentities(ctx context.Context, gen int64) (int, error) {
	ps, err := a.ownPeople(ctx)
	if err != nil {
		return 0, err
	}
	// Generations only grow, so rows of an earlier import are always older than this one's.
	var last int64
	if err = a.opts.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_gen), 0) FROM most_identity_source WHERE account_id = ? AND origin = ?`,
		a.opts.AccountID, store.OriginDirectory).Scan(&last); err != nil {
		return 0, err
	}
	gen = max(gen, last+1)
	rel := ps.Relations()
	logins := make([]string, 0, len(rel))
	for l := range rel {
		logins = append(logins, l)
	}
	sort.Strings(logins)
	for i := 0; i < len(logins); i += 200 {
		var entries []store.DirectoryEntry
		for _, l := range logins[i:min(i+200, len(logins))] {
			entries = append(entries, store.DirectoryEntry{Network: Network, NativeID: l, Name: l,
				Keys: [][2]string{{"github", l}}, Relation: rel[l]})
		}
		if _, err = a.opts.Store.ImportIdentities(ctx, a.opts.AccountID, store.OriginDirectory, gen, entries); err != nil {
			return 0, err
		}
	}
	if _, err = a.opts.Store.FinishDirectoryPass(ctx, a.opts.AccountID, gen); err != nil {
		return 0, err
	}
	return len(rel), nil
}

// ---- step 6: profiles ----

var loginRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38})$`)

type gqlUser struct {
	Login           string `json:"login"`
	Name            string `json:"name"`
	Email           string `json:"email"`
	AvatarURL       string `json:"avatarUrl"`
	Company         string `json:"company"`
	Location        string `json:"location"`
	WebsiteURL      string `json:"websiteUrl"`
	Bio             string `json:"bio"`
	TwitterUsername string `json:"twitterUsername"`
	CreatedAt       string `json:"createdAt"`
	SocialAccounts  struct {
		Nodes []Social `json:"nodes"`
	} `json:"socialAccounts"`
}

const userFields = `login name email avatarUrl company location websiteUrl bio twitterUsername createdAt socialAccounts(first: 10) { nodes { provider url } }`

// profilesDue lists the people whose profile is older than a week, sorted.
func (a *Account) profilesDue(ctx context.Context) ([]string, error) {
	ps, err := a.ownPeople(ctx)
	if err != nil {
		return nil, err
	}
	now := a.opts.Now()
	var out []string
	for login := range ps.Relations() {
		if !loginRe.MatchString(login) {
			continue
		}
		v, _ := a.opts.Store.SourceState(ctx, a.opts.AccountID, "gh/user/"+login)
		if last, _ := strconv.ParseInt(v, 10, 64); last > 0 && now.Sub(time.UnixMilli(last)) < userEvery {
			continue
		}
		out = append(out, login)
	}
	sort.Strings(out)
	return out, nil
}

func (a *Account) stepProfiles(ctx context.Context, p *passState, save func() error) error {
	due, err := a.profilesDue(ctx)
	if err != nil {
		return err
	}
	for len(due) > 0 {
		batch := due[:min(profileBatch, len(due))]
		due = due[len(batch):]
		var q strings.Builder
		q.WriteString("#people\nquery {")
		for i, l := range batch {
			fmt.Fprintf(&q, " u%d: user(login: %q) { %s }", i, l, userFields)
		}
		q.WriteString(" }")
		out := map[string]*gqlUser{}
		if err = a.pgraphql(ctx, q.String(), nil, &out); err != nil {
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				return err
			}
			// A login that no longer exists fails its alias; the rest still answered.
		}
		now := strconv.FormatInt(a.opts.Now().UnixMilli(), 10)
		for i, l := range batch {
			u := out["u"+strconv.Itoa(i)]
			_ = a.opts.Store.SetSourceState(ctx, a.opts.AccountID, "gh/user/"+l, now)
			if u == nil {
				continue
			}
			prof := &Profile{Login: l, Name: u.Name, Company: u.Company, Location: u.Location, Blog: u.WebsiteURL, Bio: u.Bio,
				Twitter: u.TwitterUsername, Social: u.SocialAccounts.Nodes, CreatedAt: u.CreatedAt, AvatarURL: u.AvatarURL, Email: u.Email}
			if err := a.applyProfile(ctx, prof); err != nil {
				return err
			}
		}
		p.Index++
		if err = save(); err != nil {
			return err
		}
	}
	return nil
}

// ---- step 7: commit emails ----

type ghCommit struct {
	Author *struct {
		Login string `json:"login"`
	} `json:"author"`
	Commit struct {
		Author struct {
			Email string `json:"email"`
		} `json:"author"`
	} `json:"commit"`
}

// stepCommits reads, once per co-contributor and small repository, the emails GitHub linked to
// their commits (github.md "Matching").
func (a *Account) stepCommits(ctx context.Context, p *passState, save func() error) error {
	ps, err := a.ownPeople(ctx)
	if err != nil {
		return err
	}
	done := map[string]int64{}
	if err = a.load(ctx, commitsKey, &done); err != nil {
		return err
	}
	rel := ps.Relations()
	type job struct{ repo, login string }
	var jobs []job
	for _, d := range ps.Repos {
		mine := ps.MyActivity(d)
		if d.Big || mine.Commits+mine.PRs == 0 {
			continue
		}
		for login, act := range d.People {
			if act.Commits > 0 && rel[login] == RelCollaborator && done[d.Name+"|"+login] == 0 {
				jobs = append(jobs, job{d.Name, login})
			}
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].repo != jobs[j].repo {
			return jobs[i].repo < jobs[j].repo
		}
		return jobs[i].login < jobs[j].login
	})
	for _, j := range jobs {
		var list []ghCommit
		_, err := a.pget(ctx, repoAPI(j.repo)+"/commits?author="+url.QueryEscape(j.login)+"&per_page=100", "", &list)
		if err != nil && !skippable(err) {
			return err
		}
		id, _, ierr := a.opts.Store.EnsureIdentity(ctx, Network, j.login, "")
		if ierr != nil {
			return ierr
		}
		seen := map[string]bool{}
		for _, c := range list {
			// Only a commit GitHub linked to this login says the email is theirs.
			if c.Author == nil || lower(c.Author.Login) != j.login {
				continue
			}
			email := usableEmail(c.Commit.Author.Email)
			if email == "" || seen[email] {
				continue
			}
			seen[email] = true
			if err := a.addEmailKey(ctx, id, j.login, email); err != nil {
				return err
			}
		}
		done[j.repo+"|"+j.login] = a.opts.Now().UnixMilli()
		if err = a.save(ctx, commitsKey, done); err != nil {
			return err
		}
		p.Index++
		if err = save(); err != nil {
			return err
		}
	}
	return nil
}
