package github

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"most/core/store"
)

// Team mentions (github.md "Team mentions"): per organisation, the user can ignore notifications
// whose only reason is that one of their teams was @-mentioned. Such a thread still arrives and
// keeps its unread state, but its new items never notify, like a muted account's. A direct
// @-mention of the user, or a thread the user wrote in, still notifies.

const (
	teamRulesKey = "gh/team_mentions"
	teamsKey     = "gh/teams"
	teamsEvery   = time.Hour
	teamPages    = 5
)

// TeamRule is one organisation's choice. All ignores team-only mentions of every team in the
// organisation; otherwise only those of Teams (team slugs, lowercased).
type TeamRule struct {
	All   bool     `json:"all,omitempty"`
	Teams []string `json:"teams,omitempty"`
}

func (r TeamRule) empty() bool { return !r.All && len(r.Teams) == 0 }

func (r TeamRule) ignores(slug string) bool {
	if r.All {
		return true
	}
	for _, t := range r.Teams {
		if t == slug {
			return true
		}
	}
	return false
}

// Team is one of the user's teams.
type Team struct {
	Org  string `json:"org"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type teamsState struct {
	Teams   []Team `json:"teams,omitempty"`
	Checked int64  `json:"checked,omitempty"`
	Error   string `json:"error,omitempty"`
}

// TeamOrg is one organisation in the account's team-mention settings.
type TeamOrg struct {
	Org   string       `json:"org"`
	All   bool         `json:"all"`
	Teams []TeamChoice `json:"teams"`
}

// TeamChoice is one of the user's teams in an organisation and whether its mentions are ignored.
type TeamChoice struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Ignored bool   `json:"ignored"`
}

// TeamMentions is the account's team-mention settings: one entry per organisation, from the
// user's teams when GitHub lists them, else from the repository owners seen so far.
type TeamMentions struct {
	Orgs []TeamOrg `json:"orgs"`
	// TeamsError says why the teams could not be listed ("" when they were).
	TeamsError string `json:"teams_error,omitempty"`
}

func (a *Account) teamRules(ctx context.Context) (map[string]TeamRule, error) {
	rules := map[string]TeamRule{}
	_, err := a.opts.Store.SourceStateJSON(ctx, a.opts.AccountID, teamRulesKey, &rules)
	return rules, err
}

// SetTeamMention changes one organisation's rule: team "" is the organisation's switch, any other
// value one team's checkbox. It takes effect at the next item.
func (a *Account) SetTeamMention(ctx context.Context, org, team string, ignored bool) error {
	org, team = lower(org), lower(team)
	if org == "" {
		return errors.New("no organisation")
	}
	rules, err := a.teamRules(ctx)
	if err != nil {
		return err
	}
	r := rules[org]
	if team == "" {
		r.All = ignored
	} else {
		var keep []string
		for _, t := range r.Teams {
			if t != team {
				keep = append(keep, t)
			}
		}
		if ignored {
			keep = append(keep, team)
			sort.Strings(keep)
		}
		r.Teams = keep
	}
	if r.empty() {
		delete(rules, org)
	} else {
		rules[org] = r
	}
	a.log.Info().Str("org", org).Str("team", team).Bool("ignored", ignored).Msg("GitHub team mentions changed")
	return a.opts.Store.SetSourceStateJSON(ctx, a.opts.AccountID, teamRulesKey, rules)
}

type apiTeam struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Organization struct {
		Login string `json:"login"`
	} `json:"organization"`
}

// teams lists the user's teams (GET /user/teams), at most once an hour unless refresh. A token
// that may not list them keeps the error, and the settings fall back to repository owners.
func (a *Account) teams(ctx context.Context, refresh bool) (teamsState, error) {
	st := a.opts.Store
	var in teamsState
	if _, err := st.SourceStateJSON(ctx, a.opts.AccountID, teamsKey, &in); err != nil {
		return in, err
	}
	now := a.opts.Now()
	if !refresh && in.Checked != 0 && now.Sub(time.UnixMilli(in.Checked)) < teamsEvery {
		return in, nil
	}
	if a.client.Low() || !a.client.BlockedUntil().IsZero() {
		return in, nil
	}
	var teams []Team
	next := "/user/teams?per_page=100"
	var err error
	for page := 0; next != "" && page < teamPages; page++ {
		var list []apiTeam
		var resp *Response
		if resp, err = a.client.GetJSON(ctx, next, "", &list); err != nil {
			break
		}
		for _, t := range list {
			if t.Slug != "" && t.Organization.Login != "" {
				teams = append(teams, Team{Org: lower(t.Organization.Login), Slug: lower(t.Slug), Name: t.Name})
			}
		}
		next = nextLink(resp.Header)
	}
	in.Checked = now.UnixMilli()
	if err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			return in, err // network or rate limit: keep what was read before
		}
		in.Error = "GitHub did not list your teams (" + apiErr.Error() + "). A token with the repo or read:org scope can."
		a.log.Info().Int("status", apiErr.Status).Msg("GitHub teams not listed; team mentions are per organisation only")
	} else {
		in.Teams, in.Error = teams, ""
	}
	return in, st.SetSourceStateJSON(ctx, a.opts.AccountID, teamsKey, &in)
}

// TeamMentions answers the account's team-mention settings, listing the user's teams again when
// refresh is set or an hour has passed.
func (a *Account) TeamMentions(ctx context.Context, refresh bool) (*TeamMentions, error) {
	in, err := a.teams(ctx, refresh)
	if err != nil {
		return nil, err
	}
	rules, err := a.teamRules(ctx)
	if err != nil {
		return nil, err
	}
	byOrg := map[string]*TeamOrg{}
	var order []string
	add := func(org string) *TeamOrg {
		if o := byOrg[org]; o != nil {
			return o
		}
		o := &TeamOrg{Org: org, All: rules[org].All, Teams: []TeamChoice{}}
		byOrg[org] = o
		order = append(order, org)
		return o
	}
	for _, t := range in.Teams {
		o := add(t.Org)
		o.Teams = append(o.Teams, TeamChoice{Slug: t.Slug, Name: t.Name, Ignored: rules[t.Org].ignores(t.Slug)})
	}
	if len(in.Teams) == 0 {
		// Without the teams, any organisation whose repositories were seen (never the user's own).
		repos, err := a.opts.Store.GitHubRepos(ctx, a.opts.AccountID, "")
		if err != nil {
			return nil, err
		}
		for _, r := range repos {
			if owner := lower(r.Owner); owner != a.opts.Login {
				add(owner)
			}
		}
	}
	for org, r := range rules {
		o := add(org) // a rule set earlier stays visible, so it can be turned off
		for _, slug := range r.Teams {
			found := false
			for _, c := range o.Teams {
				found = found || c.Slug == slug
			}
			if !found {
				o.Teams = append(o.Teams, TeamChoice{Slug: slug, Name: slug, Ignored: true})
			}
		}
	}
	sort.Strings(order)
	out := &TeamMentions{Orgs: []TeamOrg{}, TeamsError: in.Error}
	for _, org := range order {
		o := byOrg[org]
		sort.Slice(o.Teams, func(i, j int) bool { return o.Teams[i].Slug < o.Teams[j].Slug })
		out.Orgs = append(out.Orgs, *o)
	}
	return out, nil
}

// teamMentionRe finds @org/team mentions; mentionRe finds @login mentions.
var teamMentionRe = regexp.MustCompile(`(?i)(?:^|[^\w@/.-])@([a-z0-9][a-z0-9-]*)/([a-z0-9][a-z0-9_.-]*)`)

func mentionsLogin(body, login string) bool {
	if login == "" {
		return false
	}
	re := regexp.MustCompile(`(?i)(?:^|[^\w@/.-])@` + regexp.QuoteMeta(login) + `(?:$|[^\w/-])`)
	return re.MatchString(body)
}

// mentionedTeams lists the team slugs of org @-mentioned in body.
func mentionedTeams(body, org string) []string {
	var out []string
	for _, m := range teamMentionRe.FindAllStringSubmatch(body, -1) {
		if lower(m[1]) == org {
			out = append(out, strings.TrimRight(lower(m[2]), ".-"))
		}
	}
	return out
}

// quietTeamMention reports whether a thread whose notification reason is team_mention is quiet
// under the user's rules: the repository's owner has a rule, the user neither wrote in the thread
// nor is @-mentioned in it, and every one of the user's teams mentioned in it is ignored. With a
// per-team rule and no mention of an ignored team found, the thread notifies.
func (a *Account) quietTeamMention(ctx context.Context, convID int64, r store.GitHubThreadRef) (bool, error) {
	org := lower(r.Owner)
	rules, err := a.teamRules(ctx)
	if err != nil {
		return false, err
	}
	rule, ok := rules[org]
	if !ok || rule.empty() {
		return false, nil
	}
	items, err := a.opts.Store.ConversationItems(ctx, convID)
	if err != nil {
		return false, err
	}
	var mentioned []string
	for _, it := range items {
		if it.FromMe {
			return false, nil
		}
		p, err := DecodePayload(it.Payload)
		if err != nil {
			continue
		}
		if lower(p.Author) == a.opts.Login || mentionsLogin(p.Body, a.opts.Login) {
			return false, nil
		}
		mentioned = append(mentioned, mentionedTeams(p.Body, org)...)
	}
	if rule.All {
		return true, nil
	}
	// Only the user's own teams count when they are known.
	var mine map[string]bool
	if in, err := a.teams(ctx, false); err == nil && len(in.Teams) > 0 {
		mine = map[string]bool{}
		for _, t := range in.Teams {
			if t.Org == org {
				mine[t.Slug] = true
			}
		}
	}
	found := false
	for _, slug := range mentioned {
		if mine != nil && !mine[slug] {
			continue
		}
		if !rule.ignores(slug) {
			return false, nil
		}
		found = true
	}
	return found, nil
}
