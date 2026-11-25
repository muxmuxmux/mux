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
	stepRetry
	stepDone
)

// stepNames name the steps in the log and the settings (github.md "Pass log"): the organizations
// step reads teams and members too, and profiles fetch avatars; matching is the commit emails.
var stepNames = []string{"repos", "contributors", "reviews", "orgs", "identities", "profiles", "matching", "retry", "done"}

// computeRetryAfter is how long after a 202 the contributors of a repository are asked for again.
const computeRetryAfter = time.Minute

// errComputing is GitHub's 202: it is still computing the repository's contributors.
var errComputing = errors.New("GitHub is computing the contributors")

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
	New         int `json:"new,omitempty"`
	Updated     int `json:"updated,omitempty"`
	// Trigger is why the running pass started, or why one is asked for (github.md "Pass log").
	Trigger string `json:"trigger,omitempty"`
	// Total is how many items the running step goes through (Index counts them).
	Total int `json:"total,omitempty"`
	// Steps are the running pass's step summaries; Last is the last finished pass.
	Steps []StepStat   `json:"steps,omitempty"`
	Last  *PassSummary `json:"last,omitempty"`
	// Retry lists repositories GitHub answered 202 for, with when (ms); RetryAt asks for a pass
	// after a retry that still got 202.
	Retry   map[string]int64 `json:"retry,omitempty"`
	RetryAt int64            `json:"retry_at,omitempty"`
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
	return a.requestPass(ctx, TriggerManual)
}

// requestPass asks for a pass with a trigger. A running pass serves the request itself.
func (a *Account) requestPass(ctx context.Context, trigger string) error {
	a.stateMu.Lock()
	p := a.loadPass(ctx)
	if p.Running {
		a.stateMu.Unlock()
		step := ""
		if p.Step < len(stepNames) {
			step = stepNames[p.Step]
		}
		a.log.Info().Str("trigger", trigger).Str("step", step).Msg("GitHub people pass already running; it serves the request")
		a.KickPeople()
		return nil
	}
	p.Requested, p.Trigger = true, trigger
	err := a.save(ctx, passKey, &p)
	a.stateMu.Unlock()
	a.log.Info().Str("trigger", trigger).Msg("GitHub people pass queued")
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
	retry := time.Time{}
	if p.RetryAt > 0 {
		retry = time.UnixMilli(p.RetryAt) // repositories GitHub was still computing
	}
	switch {
	case every == EveryManual:
		return retry
	case p.LastFinished == 0:
		return now
	}
	due := time.UnixMilli(p.LastFinished).Add(everyDuration(every))
	if !retry.IsZero() && retry.Before(due) {
		return retry
	}
	return due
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
	// Not in the startup burst: the bridges write their databases then, and a resumed or due pass
	// would contend with them (github.md "Schedule").
	if peopleStartDelay > 0 {
		a.log.Debug().Dur("delay", peopleStartDelay).Msg("GitHub people pass waits for the startup to settle")
		t := time.NewTimer(peopleStartDelay)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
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
			// Only the class and a short message: an error text may name a repository (github.md
			// "Pass log"). A local failure is tried again soon, anything else in an hour.
			class, msg := errClass(err)
			retry = recheckEvery
			if class == ErrClassDBLocked {
				retry = localRetryAfter
			}
			a.log.Warn().Int("status", statusOf(err)).Str("class", class).Str("error", msg).Dur("retry_in", retry).
				Msg("GitHub people pass failed; trying again later")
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
		trigger := TriggerScheduled
		switch {
		case p.Requested && p.Trigger != "":
			trigger = p.Trigger
		case p.Requested:
			trigger = TriggerManual
		case p.LastFinished == 0:
			trigger = TriggerFirstTime
		case p.RetryAt > 0 && a.opts.Now().UnixMilli() >= p.RetryAt:
			trigger = TriggerRetry
		}
		now := a.opts.Now().UnixMilli()
		p = passState{Running: true, Started: now, Gen: now, LastFinished: p.LastFinished, Last: p.Last, Trigger: trigger}
		ev := a.log.Info().Str("trigger", trigger).Str("steps", strings.Join(stepNames[:stepDone], ","))
		for _, b := range a.pacer.Status() {
			ev = ev.Int(b.Resource+"_per_hour", b.PerHour).Int(b.Resource+"_tokens", int(b.Tokens))
			if b.Allowance > 0 {
				ev = ev.Int(b.Resource+"_window_left", b.Allowance-b.Used)
			}
		}
		ev.Msg("GitHub people pass started")
	} else if !a.passSeen {
		step := ""
		if p.Step < len(stepNames) {
			step = stepNames[p.Step]
		}
		a.log.Info().Str("trigger", p.Trigger).Str("step", step).Int("index", p.Index).Msg("GitHub people pass resumed after a restart")
	}
	a.passSeen = true
	err := a.retryLocal(ctx, func() error { return a.save(ctx, passKey, &p) })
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
		return a.retryLocal(ctx, func() error { return a.save(ctx, passKey, &p) })
	}
	for p.Step < stepDone {
		if s := a.cur(); s == nil || s.Step != stepNames[p.Step] {
			p.Steps = append(p.Steps, StepStat{Step: stepNames[p.Step], Started: a.opts.Now().UnixMilli()})
			a.log.Info().Str("step", stepNames[p.Step]).Msg("GitHub people pass step started")
		}
		var err error
		for attempt := 0; ; attempt++ {
			err = a.runStep(ctx, &p, saveProgress)
			if serr := saveProgress(); serr != nil && err == nil {
				err = serr
			}
			// The local database busy (bridges writing at startup): the step continues from its
			// saved index after a short wait, a few times, before the pass gives up for now.
			if !isDBLocked(err) || attempt >= len(localRetries) {
				break
			}
			wait := localRetries[attempt]
			a.log.Info().Str("step", stepNames[p.Step]).Str("class", ErrClassDBLocked).Int("attempt", attempt+1).Dur("retry_in", wait).
				Msg("GitHub people pass step hit a busy database; retrying")
			a.setWait("the database is busy", a.opts.Now().Add(wait))
			if serr := a.sleepFor(ctx, wait); serr != nil {
				err = serr
				break
			}
		}
		s := a.cur()
		if err != nil {
			if errors.Is(err, errPaused) || isStop(err) {
				a.log.Info().Str("step", s.Step).Int("index", p.Index).Int("total", p.Total).Int("requests", s.Requests).
					Str("reason", a.waitState().Reason).Msg("GitHub people pass paused; continues where it stopped")
			} else if ctx.Err() == nil {
				class, msg := errClass(err)
				a.log.Warn().Str("step", s.Step).Int("index", p.Index).Int("status", statusOf(err)).Str("class", class).Str("error", msg).
					Str("retry", retryPlan(err)).Msg("GitHub people pass step failed")
			}
			return err
		}
		s.Ended = a.opts.Now().UnixMilli()
		ev := a.log.Info().Str("step", s.Step).Int("in", s.In).Int("out", s.Out).Int("requests", s.Requests).
			Int("not_modified", s.NotModified).Int("errors", s.Errors).Int("waits", s.Waits).Dur("waited", time.Duration(s.WaitedMS)*time.Millisecond).
			Dur("took", time.Duration(s.Ended-s.Started)*time.Millisecond)
		for k, v := range s.Skips {
			ev = ev.Int("skip_"+strings.ReplaceAll(k, " ", "_"), v)
		}
		for k, v := range s.Counts {
			ev = ev.Int(k, v)
		}
		ev.Msg("GitHub people pass step done")
		p.Step++
		p.Index, p.Total = 0, 0
	}
	now := a.opts.Now().UnixMilli()
	sum := &PassSummary{Trigger: p.Trigger, Started: p.Started, Ended: now, Steps: p.Steps, Requests: p.Requests, NotModified: p.NotModified,
		People: p.People, New: p.New, Updated: p.Updated}
	for _, s := range p.Steps {
		sum.Errors += s.Errors
	}
	if ps, err := a.ownPeople(ctx); err == nil {
		sum.Links = ps.LinkCount()
	}
	p.Running, p.Requested, p.Trigger = false, false, ""
	p.LastFinished, p.Last, p.Steps = now, sum, nil
	a.setWait("", time.Time{})
	a.log.Info().Str("trigger", sum.Trigger).Int("requests", sum.Requests).Int("not_modified", sum.NotModified).Int("people", sum.People).
		Int("new", sum.New).Int("updated", sum.Updated).Int("links", sum.Links).Int("errors", sum.Errors).Int("retry_repos", len(p.Retry)).
		Dur("took", time.Duration(sum.Ended-sum.Started)*time.Millisecond).Msg("GitHub people pass finished")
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
	case stepRetry:
		return a.stepRetry(ctx, p, save)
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
		reason := ""
		var until time.Time
		switch {
		case stopped:
			reason = "GitHub rejected the token"
		case a.opts.PeopleOn == nil || !a.opts.PeopleOn():
			reason = "Graph or its GitHub people source is off"
		case !a.client.BlockedUntil().IsZero():
			reason, until = "GitHub rate limit", a.client.BlockedUntil()
		case a.client.Low():
			_, reset := a.client.Remaining()
			reason, until = "the inbox's GitHub budget is low", reset
		}
		if reason != "" {
			a.setWait(reason, until)
			return errPaused
		}
		wait, why, used := a.pacer.TakeWhy(resource, cost)
		if wait == 0 {
			a.setWait("", time.Time{})
			return nil
		}
		what := "REST"
		if resource == ResourceGraphQL {
			what = "GraphQL"
		}
		reason = "GitHub rate budget (" + what + ")"
		if why == WaitWindow {
			reason = "GitHub rate budget (" + what + ", a tenth of what is left this hour)"
		}
		a.setWait(reason, a.opts.Now().Add(wait))
		if s := a.cur(); s != nil {
			s.Waits++
			s.WaitedMS += wait.Milliseconds()
		}
		if wait >= 10*time.Second {
			step := ""
			if s := a.cur(); s != nil {
				step = s.Step
			}
			a.log.Info().Str("step", step).Str("resource", resource).Str("why", why).Int("used_pct", used).Dur("wait", wait).
				Bool("pausing", wait > pausedRetry).Msg("GitHub people pass waiting for budget")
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
	if s := a.cur(); s != nil {
		s.Requests++
		if notModified {
			s.NotModified++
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
		if ctx.Err() == nil {
			a.requestFailed(endpointKind(path), err)
		}
		return nil, err
	}
	a.count(resp.NotModified)
	if resp.NotModified {
		a.pacer.Refund(ResourceREST, 1)
		return resp, nil
	}
	if resp.Status == 202 {
		// GitHub is computing the answer (the contributors of a repository it has no statistics
		// for yet): nothing to decode; the caller asks again later.
		return resp, nil
	}
	if v != nil && resp.Status != 204 && len(strings.TrimSpace(string(resp.Body))) > 0 {
		if err = json.Unmarshal(resp.Body, v); err != nil {
			return nil, fmt.Errorf("decode %s: %w", endpointKind(path), err)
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
	err := a.client.GraphQL(ctx, query, vars, v)
	if err != nil && ctx.Err() == nil {
		a.requestFailed("graphql", err)
	}
	return err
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
	settings := a.peopleSettings(ctx)
	out := 0
	for name, r := range all {
		switch {
		case r.Fork:
			// Forks are dropped entirely: nothing of theirs is kept (github.md "What it reads").
			a.skipped(SkipFork, 1)
			_ = a.opts.Store.SetSourceState(ctx, a.opts.AccountID, repoPrefix+name, "")
		case !settings.orgOn(strings.Split(name, "/")[0]):
			a.skipped(SkipOrgOff, 1)
		default:
			out++
		}
	}
	a.items(len(all), out)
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
	p.Total = len(repos)
	if p.Index == 0 {
		a.items(len(repos), 0)
	}
	lastLog := a.opts.Now()
	for ; p.Index < len(repos); p.Index++ {
		name := repos[p.Index]
		if !a.peopleSettings(ctx).orgOn(strings.Split(name, "/")[0]) {
			a.skipped(SkipOrgOff, 1)
			continue
		}
		if err = f(ctx, name); err != nil {
			switch {
			case errors.Is(err, errComputing):
				// GitHub answered 202: asked again at the end of the pass (github.md "Pass log").
				a.skipped(SkipComputing, 1)
				if p.Retry == nil {
					p.Retry = map[string]int64{}
				}
				p.Retry[name] = a.opts.Now().UnixMilli()
				a.log.Info().Str("repo", hid(name)).Msg("GitHub is computing a repository's contributors; asking again later in this pass")
			case skippable(err):
				switch statusOf(err) {
				case 404:
					a.skipped(SkipNotFound, 1)
				case 403:
					a.skipped(SkipForbidden, 1)
				default:
					a.skipped(fmt.Sprint(statusOf(err)), 1)
				}
				continue
			default:
				return err
			}
		} else {
			a.items(0, 1)
		}
		if err = save(); err != nil {
			return err
		}
		if now := a.opts.Now(); now.Sub(lastLog) >= time.Minute || (p.Index+1)%10 == 0 {
			lastLog = now
			s := a.cur()
			a.log.Info().Str("step", s.Step).Int("done", p.Index+1).Int("total", len(repos)).Int("requests", s.Requests).
				Int("not_modified", s.NotModified).Msg("GitHub people pass progress")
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
		if resp.Status == 202 {
			// Still computing: what was stored stands, and nothing is saved from this answer.
			return errComputing
		}
		if resp.NotModified {
			// Unchanged: this page's contributors stand as stored.
			next = d.ETags[key+"/next"]
		} else {
			changed = true
			d.ETags[key] = resp.ETag
			if resp.Status == 204 {
				a.skipped(SkipEmpty, 1) // an empty repository: no contributors
			}
			counts := map[string]int{}
			for _, c := range list {
				login := lower(c.Login)
				switch {
				case login == "":
					a.skipped(SkipAnonymous, 1)
					continue
				case isBot(login) || strings.EqualFold(c.Type, "Bot"):
					a.skipped(SkipBot, 1)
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
	a.counted("contributors", n)
	if d.Big {
		a.skipped(SkipBig, 1)
	}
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
				a.skipped(SkipNotFound, 1)
				return nil
			}
			if out.Repository.IsFork {
				// A fork after all: dropped entirely.
				a.skipped(SkipFork, 1)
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
			if isBot(author) {
				a.skipped(SkipBot, 1)
			}
			if !d.SeenPRs[num] {
				a.counted("pull requests", 1)
			}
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
					a.counted("reviews", 1)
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
		a.items(len(os.Orgs), 0)
		a.skipped(SkipNoReadOrg, len(os.Orgs))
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
		a.items(len(os.Orgs), 0)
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
	p.Total = len(os.Orgs) + 2
	// Index 0 is the list, 1 the user's teams; organization i is index i+2.
	for ; p.Index-2 < len(os.Orgs); p.Index++ {
		info := &os.Orgs[p.Index-2]
		if !a.peopleSettings(ctx).orgOn(info.Login) {
			a.skipped(SkipOrgOff, 1)
			continue
		}
		if err := a.readOrg(ctx, info, teams); err != nil {
			return err
		}
		switch info.Error {
		case "":
			a.items(0, 1)
		case "sso":
			a.skipped(SkipSSO, 1)
		default:
			a.skipped("unreadable", 1)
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
	a.counted("teams", len(os.Teams))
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
				info.Error = fmt.Sprintf("GitHub answered %d", statusOf(err))
				if strings.Contains(strings.ToLower(err.Error()), "sso") || strings.Contains(strings.ToLower(err.Error()), "single sign-on") {
					info.Error = "sso"
				}
				a.log.Info().Str("org", hid(org)).Int("status", statusOf(err)).Msg("GitHub organization's members not readable; skipped")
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
		a.skipped("organization over 1,000 members", 1)
	}
	a.counted("members", len(d.Members))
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
		if td.TooBig {
			a.skipped("team over 100 members", 1)
		}
		a.counted("team members", len(td.Members))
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
	before := map[string]string{}
	rows, err := a.opts.Store.DB.QueryContext(ctx, `SELECT i.native_id, src.relation FROM most_identity_source src
		JOIN most_identity i ON i.id = src.identity_id WHERE src.account_id = ? AND src.origin = ?`, a.opts.AccountID, store.OriginDirectory)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var l, r string
		if rows.Scan(&l, &r) == nil {
			before[l] = r
		}
	}
	rows.Close()
	rel := ps.Relations()
	created, updated := 0, 0
	for l, r := range rel {
		switch old, ok := before[l]; {
		case !ok:
			created++
		case old != r:
			updated++
		}
	}
	if a.pass != nil {
		a.pass.New += created
		a.pass.Updated += updated
	}
	if s := a.cur(); s != nil && s.Step == stepNames[stepIdentities] {
		a.items(len(before), len(rel))
		a.counted("new", created)
		a.counted("updated", updated)
		a.counted("removed", max(0, len(before)-(len(rel)-created)))
	}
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
	if p.Index == 0 {
		a.items(len(due), 0)
	}
	p.Total = p.Index + (len(due)+profileBatch-1)/profileBatch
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
				a.skipped(SkipNoProfile, 1)
				continue
			}
			a.items(0, 1)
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
	p.Total = p.Index + len(jobs)
	a.items(len(jobs), 0)
	for _, j := range jobs {
		var list []ghCommit
		_, err := a.pget(ctx, repoAPI(j.repo)+"/commits?author="+url.QueryEscape(j.login)+"&per_page=100", "", &list)
		if err != nil && !skippable(err) {
			return err
		}
		if err != nil {
			a.skipped(fmt.Sprint(statusOf(err)), 1)
		}
		var id int64
		if ierr := a.retryLocal(ctx, func() (err error) {
			id, _, err = a.opts.Store.EnsureIdentity(ctx, Network, j.login, "")
			return err
		}); ierr != nil {
			return ierr
		}
		seen := map[string]bool{}
		for _, c := range list {
			// Only a commit GitHub linked to this login says the email is theirs.
			if c.Author == nil || lower(c.Author.Login) != j.login {
				if c.Commit.Author.Email != "" && !seen["unlinked:"+c.Commit.Author.Email] {
					seen["unlinked:"+c.Commit.Author.Email] = true
					a.skipped(SkipUnlinked, 1)
				}
				continue
			}
			email := usableEmail(c.Commit.Author.Email)
			if seen[email] || seen["raw:"+c.Commit.Author.Email] {
				continue
			}
			seen["raw:"+c.Commit.Author.Email] = true
			if email == "" {
				a.skipped(SkipNoreply, 1)
				continue
			}
			seen[email] = true
			var linked bool
			if err := a.retryLocal(ctx, func() (err error) {
				linked, err = a.addEmailKey(ctx, id, j.login, email)
				return err
			}); err != nil {
				return err
			}
			if linked {
				a.counted("emails", 1)
			} else {
				a.skipped(SkipShared, 1)
			}
		}
		a.items(0, 1)
		done[j.repo+"|"+j.login] = a.opts.Now().UnixMilli()
		p.Index++
		// Progress is written in batches: fewer, shorter transactions beside the bridges' writes.
		if p.Index%matchingBatch == 0 {
			if err = a.saveMatching(ctx, done, save); err != nil {
				return err
			}
		}
	}
	return a.saveMatching(ctx, done, save)
}

// matchingBatch is how many commit-email reads the matching step does between saves.
const matchingBatch = 20

func (a *Account) saveMatching(ctx context.Context, done map[string]int64, save func() error) error {
	return a.retryLocal(ctx, func() error {
		if err := a.save(ctx, commitsKey, done); err != nil {
			return err
		}
		return save()
	})
}

// retryLocal runs a local write again when the database is busy, with a short backoff (100 ms
// doubling to 3 s, about 10 s in all), on top of the store's busy timeout.
func (a *Account) retryLocal(ctx context.Context, f func() error) error {
	wait := 100 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := f()
		if !isDBLocked(err) || attempt >= 6 {
			return err
		}
		if serr := a.sleepFor(ctx, wait); serr != nil {
			return serr
		}
		wait = min(2*wait, 3*time.Second)
	}
}

// ---- step 8: repositories GitHub was still computing ----

// stepRetry asks again, once, for the contributors of the repositories GitHub answered 202 for,
// at least computeRetryAfter after the 202. Those still computing are left as they were stored and
// a short pass is asked for later (github.md "Pass log").
func (a *Account) stepRetry(ctx context.Context, p *passState, save func() error) error {
	if len(p.Retry) == 0 {
		p.RetryAt = 0
		return nil
	}
	names := make([]string, 0, len(p.Retry))
	for name := range p.Retry {
		names = append(names, name)
	}
	sort.Strings(names)
	a.items(len(names), 0)
	p.Total = len(names)
	changed := false
	still := map[string]int64{}
	for _, name := range names {
		if wait := time.UnixMilli(p.Retry[name]).Add(computeRetryAfter).Sub(a.opts.Now()); wait > 0 {
			a.setWait("GitHub computing contributors", a.opts.Now().Add(wait))
			if err := a.sleepFor(ctx, wait); err != nil {
				return err
			}
		}
		err := a.stepContributors(ctx, name)
		switch {
		case errors.Is(err, errComputing):
			a.skipped(SkipComputing, 1)
			still[name] = a.opts.Now().UnixMilli()
		case err != nil && skippable(err):
			a.skipped(fmt.Sprint(statusOf(err)), 1)
		case err != nil:
			return err
		default:
			a.items(0, 1)
			changed = true
		}
		p.Index++
		if err := save(); err != nil {
			return err
		}
	}
	p.Retry = nil
	if len(still) > 0 {
		p.RetryAt = a.opts.Now().Add(15 * time.Minute).UnixMilli()
		a.log.Info().Int("repos", len(still)).Time("retry_at", time.UnixMilli(p.RetryAt)).
			Msg("GitHub still computing some repositories' contributors; a short pass is due later")
	} else {
		p.RetryAt = 0
	}
	if changed {
		n, err := a.importIdentities(ctx, p.Gen)
		if err != nil {
			return err
		}
		p.People = n
	}
	return nil
}
