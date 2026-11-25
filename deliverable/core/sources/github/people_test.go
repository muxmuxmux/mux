package github

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/sources/github/githubtest"
	"most/core/store"
)

// identiconPNG draws GitHub's default identicon: a light grey background with a padding of 1/12
// and a mirrored 5 × 5 block pattern in one colour.
func identiconPNG(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	bg, fg := color.RGBA{240, 240, 240, 255}, color.RGBA{90, 160, 60, 255}
	pattern := [5][3]bool{{true, false, true}, {false, true, true}, {true, true, false}, {false, false, true}, {true, false, false}}
	pad := float64(size) / 12
	cell := (float64(size) - 2*pad) / 5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := bg
			col := int((float64(x) - pad) / cell)
			row := int((float64(y) - pad) / cell)
			if float64(x) >= pad && float64(y) >= pad && col < 5 && row < 5 {
				mc := col
				if mc > 2 {
					mc = 4 - col
				}
				if pattern[row][mc] {
					c = fg
				}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// photoPNG draws something that is not an identicon: a gradient.
func photoPNG(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / size), uint8(y * 255 / size), 128, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestIdenticonDetection(t *testing.T) {
	for _, size := range []int{420, 192, 96} {
		img, _ := png.Decode(bytes.NewReader(identiconPNG(size)))
		if !IsIdenticon(img) {
			t.Errorf("identicon of %d px not detected", size)
		}
	}
	img, _ := png.Decode(bytes.NewReader(photoPNG(192)))
	if IsIdenticon(img) {
		t.Error("a photo was taken for an identicon")
	}
}

// peopleFixture is alice's account with a GitHub of fictional repositories, organizations and
// people, and a pass whose waits move the fake clock.
type peopleFixture struct {
	*fixture
	peopleOn bool
	avatars  int
	slept    time.Duration
}

func newPeopleFixture(t *testing.T) *peopleFixture {
	t.Helper()
	f := newAliceFixture(t)
	pf := &peopleFixture{fixture: f, peopleOn: true}
	f.acc = New(Options{Login: "alice", Token: token, Store: f.s, Sink: f.sink, Log: zerolog.Nop(), API: f.gh.URL,
		Now:      func() time.Time { return f.now },
		PeopleOn: func() bool { return pf.peopleOn },
		Avatar: func(_ context.Context, data []byte) (string, error) {
			pf.avatars++
			return fmt.Sprintf("mxc://most.local/avatar%d", len(data)), nil
		}})
	f.acc.sleep = func(_ context.Context, d time.Duration) error {
		f.now = f.now.Add(d)
		pf.slept += d
		return nil
	}
	year := f.now.Year()
	var upstream []githubtest.Contrib
	for i := 0; i < 300; i++ {
		upstream = append(upstream, githubtest.Contrib{Login: fmt.Sprintf("upstream%d", i), Commits: 300 - i})
	}
	var crowd []githubtest.Contrib
	for i := 0; i < 150; i++ {
		crowd = append(crowd, githubtest.Contrib{Login: fmt.Sprintf("crowd%d", i), Commits: 200 - i})
	}
	crowd = append(crowd, githubtest.Contrib{Login: "alice", Commits: 3}, githubtest.Contrib{Login: "dave", Commits: 2})
	old := time.Date(year-6, 3, 1, 0, 0, 0, 0, time.UTC)
	recent := f.now.Add(-30 * 24 * time.Hour)
	f.gh.People = &githubtest.PeopleData{
		Repos: map[string]*githubtest.Repo{
			"example-org/api": {Contributors: []githubtest.Contrib{{Login: "bob", Commits: 34}, {Login: "alice", Commits: 12}, {Login: "carol", Commits: 3}, {Login: "dependabot[bot]", Commits: 50}},
				PRs: []*githubtest.PR{
					{Number: 1, Author: "bob", Created: recent, Updated: recent, Reviews: []githubtest.PRReview{{By: "alice", State: "APPROVED", At: recent}}},
					{Number: 2, Author: "alice", Created: recent, Updated: recent.Add(time.Hour), Reviews: []githubtest.PRReview{{By: "bob", State: "CHANGES_REQUESTED", At: recent}}},
					{Number: 3, Author: "carol", Created: old, Updated: old},
				},
				Commits: map[string][]githubtest.CommitEmail{
					"bob":   {{Email: "bob@example.com", Linked: true}, {Email: "1234+bob@users.noreply.github.com", Linked: true}},
					"carol": {{Email: "carol.work@example.com", Linked: false}},
				}},
			// A fork in the user's organization with 300 upstream authors: ignored entirely.
			"example-org/tool": {Fork: true, Contributors: append(upstream, githubtest.Contrib{Login: "alice", Commits: 1}),
				PRs: []*githubtest.PR{{Number: 9, Author: "upstream1", Created: recent, Updated: recent, Reviews: []githubtest.PRReview{{By: "alice", State: "APPROVED", At: recent}}}}},
			"alice/dotfiles":   {Own: true, Contributors: []githubtest.Contrib{{Login: "alice", Commits: 40}}},
			"alice/forked-lib": {Own: true, Fork: true, Contributors: []githubtest.Contrib{{Login: "alice", Commits: 1}, {Login: "stranger", Commits: 99}}},
			// A big repository: only the review links alice to anyone.
			"big-org/monorepo": {Contributors: crowd, PRs: []*githubtest.PR{
				{Number: 77, Author: "dave", Created: recent, Updated: recent, Reviews: []githubtest.PRReview{{By: "alice", State: "COMMENTED", At: recent}}},
				{Number: 78, Author: "crowd5", Created: recent, Updated: recent}}},
		},
		Contributions: map[int][]githubtest.Contribution{
			year - 1: {{Repo: "example-org/api", Commits: 10, PRs: 1, Reviews: 1}, {Repo: "example-org/tool", Commits: 1}},
			year:     {{Repo: "example-org/api", Commits: 2}, {Repo: "big-org/monorepo", Commits: 3, Reviews: 1}},
		},
		Orgs: map[string]*githubtest.Org{
			"example-org": {Members: []string{"alice", "bob", "carol", "erin", "frank"}, Teams: map[string][]string{"platform": {"alice", "bob", "erin"}}},
		},
		Profiles: map[string]*githubtest.Person{
			"bob":   {Name: "Bob Example", Company: "@example-org", Location: "Lisbon", Twitter: "bob_example", Avatar: photoPNG(192)},
			"carol": {Name: "Carol Example", Email: "carol@example.com"},
			"erin":  {Name: "Erin Example", Avatar: identiconPNG(192)},
			"dave":  {Name: "Dave Example", Email: "noreply@github.com"},
		},
	}
	f.gh.Teams = []string{"example-org/platform"}
	return pf
}

func (pf *peopleFixture) relationOf(t *testing.T, login string) string {
	t.Helper()
	var rel string
	err := pf.s.DB.QueryRowContext(context.Background(), `SELECT src.relation FROM most_identity_source src JOIN most_identity i ON i.id = src.identity_id
		WHERE i.network = 'github' AND i.native_id = ? AND src.origin = 'directory'`, login).Scan(&rel)
	if err != nil {
		return ""
	}
	return rel
}

func (pf *peopleFixture) identity(t *testing.T, login string) *store.Identity {
	t.Helper()
	var id int64
	if err := pf.s.DB.QueryRowContext(context.Background(), `SELECT id FROM most_identity WHERE network = 'github' AND native_id = ?`, login).Scan(&id); err != nil {
		t.Fatalf("no identity for %s", login)
	}
	ident, _ := pf.s.GetIdentity(context.Background(), id)
	return ident
}

func (pf *peopleFixture) requests(prefix string) int {
	n := 0
	pf.gh.Lock(func() {
		for _, r := range pf.gh.Requests {
			if strings.HasPrefix(r, prefix) {
				n++
			}
		}
	})
	return n
}

// TestPeoplePass (github.md "People from GitHub"): co-contributors in non-fork repositories,
// reviewers either way and teammates become identities with their relation; forks are ignored
// entirely, a big repository links only by review, bots are never people, and org members who never
// contributed come in only with the include setting.
func TestPeoplePass(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"bob": RelCollaborator, "carol": RelCollaborator, "dave": RelCollaborator, "erin": RelTeam,
		"frank": "", "dependabot[bot]": "", "upstream1": "", "stranger": "", "crowd5": "", "alice": ""}
	for login, rel := range want {
		if got := pf.relationOf(t, login); got != rel {
			t.Errorf("%s: relation %q, want %q", login, got, rel)
		}
	}
	// Forks: never a request about them, nothing stored.
	if n := pf.requests("GET /repos/example-org/tool") + pf.requests("GET /repos/alice/forked-lib"); n != 0 {
		t.Fatalf("%d requests about forks", n)
	}
	if v, _ := pf.s.SourceState(ctx, pf.acc.ID(), repoPrefix+"example-org/tool"); v != "" {
		t.Fatalf("a fork's data was kept: %s", v)
	}
	var n int
	_ = pf.s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_identity WHERE native_id LIKE 'upstream%' OR native_id LIKE 'crowd%' OR native_id LIKE '%[bot]'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d identities from forks, crowds or bots", n)
	}
	// Profiles: the name, an avatar for bob, none for erin's identicon.
	bob := pf.identity(t, "bob")
	if bob.DisplayName != "Bob Example" || bob.Avatar == "" {
		t.Fatalf("bob = %+v", bob)
	}
	if erin := pf.identity(t, "erin"); erin.Avatar != "" {
		t.Fatalf("erin's identicon became a picture: %q", erin.Avatar)
	}
	var prof Profile
	_ = pf.s.IdentityExtraField(ctx, bob.ID, ProfileExtra, &prof)
	if prof.Company != "@example-org" || prof.Location != "Lisbon" || prof.Twitter != "bob_example" {
		t.Fatalf("bob's profile = %+v", prof)
	}
	// Matching: the commit email GitHub linked is a key; the noreply one and an unlinked one are not;
	// a public profile email is; a noreply public email is not.
	keys := func(login string) []string {
		ks, _ := pf.s.IdentityKeys(ctx, pf.identity(t, login).ID)
		var out []string
		for _, k := range ks {
			if k[0] == "email" {
				out = append(out, k[1])
			}
		}
		return out
	}
	if k := keys("bob"); len(k) != 1 || k[0] != "bob@example.com" {
		t.Fatalf("bob's email keys = %v", k)
	}
	if k := keys("carol"); len(k) != 1 || k[0] != "carol@example.com" {
		t.Fatalf("carol's email keys = %v", k)
	}
	if k := keys("dave"); len(k) != 0 {
		t.Fatalf("dave's email keys = %v", k)
	}
	// The include setting adds the member who never contributed.
	include := true
	if err := pf.acc.SetPeople(ctx, nil, &include); err != nil {
		t.Fatal(err)
	}
	if got := pf.relationOf(t, "frank"); got != RelOrgMember {
		t.Fatalf("frank = %q with include on", got)
	}
	include = false
	_ = pf.acc.SetPeople(ctx, nil, &include)
	if got := pf.relationOf(t, "frank"); got != "" {
		t.Fatalf("frank = %q with include off again", got)
	}
}

// TestPeoplePassIsIncremental (github.md "Schedule"): a second pass answers 304 for every REST read
// and reads no pull request it already counted.
func TestPeoplePassIsIncremental(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	first := pf.acc.loadPass(ctx)
	d, _ := pf.acc.loadRepo(ctx, "example-org/api")
	if d.People["bob"].Commits != 34 || d.People["bob"].PRs != 1 || len(d.Reviews) != 2 {
		t.Fatalf("api = %+v %+v", d.People["bob"], d.Reviews)
	}
	pf.gh.Lock(func() { pf.gh.NotModified = 0 })
	if err := pf.acc.SyncPeopleNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	second := pf.acc.loadPass(ctx)
	if second.NotModified == 0 || second.Requests >= first.Requests {
		t.Fatalf("second pass: %d requests, %d not modified (first %d)", second.Requests, second.NotModified, first.Requests)
	}
	d2, _ := pf.acc.loadRepo(ctx, "example-org/api")
	if d2.People["bob"].PRs != 1 || len(d2.Reviews) != 2 || d2.Reviews[0].Count != 1 {
		t.Fatalf("a re-read counted twice: %+v %+v", d2.People["bob"], d2.Reviews)
	}
	if second.Requested || second.Running {
		t.Fatalf("pass state = %+v", second)
	}
}

// TestPeoplePassWaitsForTheInbox (github.md "Pacing"): with the inbox's budget low the pass pauses
// and continues later from where it stopped.
func TestPeoplePassWaitsForTheInbox(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	pf.gh.Remaining = 50
	pf.poll(t) // the inbox sees 50 left
	if err := pf.acc.PeoplePass(ctx); err != errPaused {
		t.Fatalf("pass with 50 requests left = %v", err)
	}
	if !pf.acc.loadPass(ctx).Running {
		t.Fatal("the paused pass did not keep its progress")
	}
	// A new rate-limit window with plenty left.
	pf.gh.Lock(func() { pf.gh.Remaining = 4000; pf.gh.Reset = pf.gh.Reset.Add(time.Hour) })
	pf.gh.Touch()
	pf.now = pf.now.Add(2 * time.Minute)
	pf.poll(t)
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	if pf.relationOf(t, "bob") != RelCollaborator {
		t.Fatal("the resumed pass did not finish")
	}
	pf.peopleOn = false
	if err := pf.acc.SyncPeopleNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pf.acc.PeoplePass(ctx); err != errPaused {
		t.Fatalf("pass with Graph off = %v", err)
	}
}

// TestPeopleSchedule (github.md "Schedule"): the first pass is due at once, then weekly by default,
// daily or monthly when chosen, never by itself when manual, and Sync now makes one due at once.
func TestPeopleSchedule(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	if due := pf.acc.PeopleDue(ctx); !due.Equal(pf.now) {
		t.Fatalf("first pass due %v", due)
	}
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	finished := time.UnixMilli(pf.acc.loadPass(ctx).LastFinished)
	for every, want := range map[string]time.Duration{EveryWeekly: 7 * 24 * time.Hour, EveryDaily: 24 * time.Hour, EveryMonthly: 30 * 24 * time.Hour} {
		e := every
		if err := pf.acc.SetPeople(ctx, &e, nil); err != nil {
			t.Fatal(err)
		}
		if due := pf.acc.PeopleDue(ctx); !due.Equal(finished.Add(want)) {
			t.Fatalf("%s: due %v, want %v", every, due, finished.Add(want))
		}
	}
	manual := EveryManual
	_ = pf.acc.SetPeople(ctx, &manual, nil)
	if due := pf.acc.PeopleDue(ctx); !due.IsZero() {
		t.Fatalf("manual: due %v", due)
	}
	if w := pf.acc.peopleWait(ctx); w != recheckEvery {
		t.Fatalf("manual wait %v", w)
	}
	_ = pf.acc.SyncPeopleNow(ctx)
	if due := pf.acc.PeopleDue(ctx); !due.Equal(pf.now) {
		t.Fatalf("sync now: due %v", due)
	}
	bad := "hourly"
	if err := pf.acc.SetPeople(ctx, &bad, nil); err == nil {
		t.Fatal("an unknown interval was accepted")
	}
}

// TestPeopleOrgSwitchAndForget (github.md "People settings"): organizations are on by default;
// Forget turns one off and removes what it gave at once.
func TestPeopleOrgSwitchAndForget(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := pf.acc.People(ctx)
	if err != nil || len(v.Orgs) != 1 || !v.Orgs[0].On || v.Orgs[0].Members != 5 || v.Every != EveryWeekly {
		t.Fatalf("view = %+v %v", v, err)
	}
	if err = pf.acc.ForgetOrg(ctx, "example-org"); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"bob", "carol", "erin"} {
		if rel := pf.relationOf(t, login); rel != "" {
			t.Fatalf("%s still %q after Forget", login, rel)
		}
	}
	if rel := pf.relationOf(t, "dave"); rel != RelCollaborator {
		t.Fatalf("dave (another organization) = %q", rel)
	}
	v, _ = pf.acc.People(ctx)
	if v.Orgs[0].On {
		t.Fatal("the forgotten organization is still on")
	}
	// A pass after Forget does not read it again.
	before := pf.requests("GET /repos/example-org/") + pf.requests("GET /orgs/example-org/")
	_ = pf.acc.SyncPeopleNow(ctx)
	if err = pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	if after := pf.requests("GET /repos/example-org/") + pf.requests("GET /orgs/example-org/"); after != before {
		t.Fatalf("a forgotten organization was read again (%d → %d)", before, after)
	}
}

// TestPeopleWithoutReadOrg (github.md "New permissions"): without read:org no organization is read,
// and the settings say what is missing.
func TestPeopleWithoutReadOrg(t *testing.T) {
	ctx := context.Background()
	pf := newPeopleFixture(t)
	pf.gh.Scopes = "notifications, repo"
	pf.poll(t)
	if err := pf.acc.PeoplePass(ctx); err != nil {
		t.Fatal(err)
	}
	if n := pf.requests("GET /orgs/") + pf.requests("GET /user/orgs"); n != 0 {
		t.Fatalf("%d organization requests without read:org", n)
	}
	v, _ := pf.acc.People(ctx)
	if len(v.MissingScopes) != 2 || len(v.Orgs) == 0 || v.Orgs[0].Note != "Needs read:org" {
		t.Fatalf("view = %+v", v)
	}
	if pf.relationOf(t, "bob") != RelCollaborator || pf.relationOf(t, "erin") != "" {
		t.Fatal("repositories should still give co-contributors, and no teammates without read:org")
	}
}
