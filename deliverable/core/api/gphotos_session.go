package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"most/core/secrets"
	"most/core/sources/gphotos"
)

// The stored Google session and automatic downloads (google-photos.md "The stored Google
// session"): every Takeout sign-in is kept encrypted under gphotos.SessionKey until the export
// schedule ends, and each new export email starts its download with it. A refused session or a
// re-authentication prompt waits for the user to sign in again in the browser. Never logged.

// gphotosAutoPrefix keys an export's automatic start in the gphotos preferences.
const gphotosAutoPrefix = gphotos.AutoPrefix

// gphotosScheduleEnded is the preference holding when the schedule ended, until a new Setup.
const gphotosScheduleEnded = "schedule_ended"

// gphotosAutoDelay debounces new emails before exports are looked at.
var gphotosAutoDelay = 5 * time.Second

// gphotosSessionInfo is what the app sees of the stored session: never a cookie.
type gphotosSessionInfo struct {
	Account string `json:"account"`
	EndsTS  int64  `json:"ends_ts"`
}

// gphotosSession is the stored session, or nil.
func (c *Core) gphotosSession() *gphotos.Session {
	if c.secrets == nil {
		return nil
	}
	raw, err := c.secrets.Get(gphotos.SessionKey)
	if err != nil {
		return nil
	}
	var s gphotos.Session
	if json.Unmarshal([]byte(raw), &s) != nil || len(s.Cookies) == 0 {
		return nil
	}
	return &s
}

// gphotosSaveSession stores the browser's session; setup starts a new year-long schedule.
func (c *Core) gphotosSaveSession(cookies map[string]string, authuser *int, userAgent, account string, setup bool) error {
	if c.secrets == nil || len(cookies) == 0 {
		return nil
	}
	now := c.now()
	old := c.gphotosSession()
	s := gphotos.Session{Cookies: cookies, AuthUser: -1, UserAgent: userAgent, Account: account, SavedTS: now.UnixMilli(),
		EndsTS: gphotos.SessionEnds(old, now, setup)}
	if authuser != nil {
		s.AuthUser = *authuser
	} else if old != nil {
		s.AuthUser = old.AuthUser
	}
	if s.Account == "" && old != nil {
		s.Account = old.Account
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err = c.secrets.Put(gphotos.SessionKey, string(data)); err != nil {
		return err
	}
	if setup {
		_ = c.Store.SetPref(c.ctx, gphotosScope, gphotosScheduleEnded, "")
	}
	return nil
}

// gphotosSignOut deletes the stored session: new exports wait until the next sign-in.
func (c *Core) gphotosSignOut() {
	if c.secrets == nil {
		return
	}
	if err := c.secrets.Delete(gphotos.SessionKey); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		c.log.Warn().Str("error", "secret_delete").Msg("Couldn't delete the Google Photos sign-in")
	}
}

// gphotosSessionSweep deletes the session once its export schedule has ended, and remembers that
// for the app's notice.
func (c *Core) gphotosSessionSweep() {
	s := c.gphotosSession()
	if s == nil || !s.Ended(c.now()) {
		return
	}
	c.gphotosSignOut()
	_ = c.Store.SetPref(c.ctx, gphotosScope, gphotosScheduleEnded, strconv.FormatInt(s.EndsTS, 10))
	c.log.Info().Msg("Google Photos export schedule ended; deleted its sign-in")
	c.publish(map[string]any{"type": "gphotos.changed"})
}

// gphotosStatusExtras are the session, the schedule's end and each export's automatic start, for
// gphotos.status.
func (c *Core) gphotosStatusExtras() map[string]any {
	out := map[string]any{}
	if s := c.gphotosSession(); s != nil {
		out["session"] = gphotosSessionInfo{Account: s.Account, EndsTS: s.EndsTS}
	}
	prefs, _ := c.Store.Prefs(c.ctx, gphotosScope)
	auto := map[string]string{}
	for k, v := range prefs {
		if id, ok := strings.CutPrefix(k, gphotosAutoPrefix); ok {
			auto[id] = v
		}
	}
	out["auto"] = auto
	if v, err := strconv.ParseInt(prefs[gphotosScheduleEnded], 10, 64); err == nil {
		out["schedule_ended"] = v
	}
	out["tgz_tip"] = prefs[gphotos.TgzTipKey] == "show"
	return out
}

// gphotosKickAuto looks at exports a moment after a new email.
func (c *Core) gphotosKickAuto() {
	c.gphotos.mu.Lock()
	if c.gphotos.autoPending {
		c.gphotos.mu.Unlock()
		return
	}
	c.gphotos.autoPending = true
	c.gphotos.mu.Unlock()
	// Waited for at shutdown, so it never writes after the store closes.
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		t := time.NewTimer(gphotosAutoDelay)
		defer t.Stop()
		select {
		case <-t.C:
		case <-c.ctx.Done():
		}
		c.gphotos.mu.Lock()
		c.gphotos.autoPending = false
		c.gphotos.mu.Unlock()
		if c.ctx.Err() == nil {
			c.gphotosAutoStart()
		}
	}()
}

// gphotosAutoStart starts the download of each new export with the stored session: its parts
// from the email's links, else from its Manage page. It returns how many parts it queued.
func (c *Core) gphotosAutoStart() int {
	c.gphotos.autoMu.Lock()
	defer c.gphotos.autoMu.Unlock()
	c.gphotosSessionSweep()
	s := c.gphotosSession()
	now := c.now()
	exports, err := gphotos.Exports(c.ctx, c.Store, now.In(c.location()), c.gphotosBlobs)
	if err != nil {
		return 0
	}
	parts, err := gphotos.Parts(c.ctx, c.Store)
	if err != nil {
		return 0
	}
	started := map[string]bool{}
	for _, p := range parts {
		if p.ExportID != "" {
			started[p.ExportID] = true
		}
	}
	prefs, _ := c.Store.Prefs(c.ctx, gphotosScope)
	// Exports from before the schedule began are the user's to start.
	var since int64
	if s != nil {
		since = s.EndsTS - gphotos.ScheduleLength.Milliseconds() - 24*time.Hour.Milliseconds()
	}
	queued := 0
	for _, e := range exports {
		if e.Expired || started[e.ID] || prefs[gphotosAutoPrefix+e.ID] != "" || e.TS < since {
			continue
		}
		// One line per export email seen: its ID, how many parts it lists, and whether a stored
		// sign-in can start it. Never a URL or an address.
		c.log.Info().Str("export", e.ID).Int("parts", e.Parts).Bool("manage_page", e.Manage != "").Bool("session", s != nil).
			Msg("Google Photos export email detected")
		if s == nil {
			// No stored sign-in (signed out, or from before it was kept): the account asks for one.
			_ = c.Store.SetPref(c.ctx, gphotosScope, gphotosAutoPrefix+e.ID, "sign_in")
			c.log.Info().Str("export", e.ID).Str("state", "sign_in").Msg("Google Photos export waits for a sign-in")
			continue
		}
		links := map[int]string{}
		if e.Manage == "" {
			for i, l := range e.Links {
				if _, kind, _, index, ok := gphotos.TakeoutLink(l); ok && kind == "download" {
					if index < 0 {
						index = i
					}
					links[index] = l
				}
			}
		}
		if len(links) == 0 && e.Manage != "" {
			links, err = gphotos.ManageParts(c.ctx, gphotos.SessionClient(s, c.gphotosTransport()), withAuthUser(e.Manage, s.AuthUser), s.UserAgent)
		}
		state := "started"
		switch {
		case errors.Is(err, gphotos.ErrSignIn):
			state = "sign_in"
		case errors.Is(err, gphotos.ErrNoPartLinks) || errors.Is(err, gphotos.ErrExpired) || (err == nil && len(links) == 0):
			state = "browser"
		case err != nil:
			// The network: tried again at the next email, start or hourly sweep.
			continue
		}
		_ = c.Store.SetPref(c.ctx, gphotosScope, gphotosAutoPrefix+e.ID, state)
		for index, link := range links {
			if state != "started" {
				break
			}
			link = withAuthUser(link, s.AuthUser)
			req := gphotos.Request{URL: link, SourceURL: link, ExportID: e.ID, Index: index, Cookies: s.Cookies, UserAgent: s.UserAgent}
			if s.AuthUser >= 0 {
				a := s.AuthUser
				req.AuthUser = &a
			}
			if err := c.gphotosStoreHandOver(req); err != nil {
				c.log.Warn().Str("error", "hand_over").Msg("Couldn't keep a Takeout part for a restart")
			}
			if c.gphotosQueueDownload(req) {
				queued++
			}
		}
		c.log.Info().Str("state", state).Int("parts", len(links)).Msg("Google Photos export started by itself")
	}
	// An export whose links expired while it waited for a sign-in no longer needs one.
	for _, e := range exports {
		if e.Expired {
			_ = gphotos.ExpireSignIn(c.ctx, c.Store, e.ID, now.UnixMilli())
		}
	}
	c.gphotosRefreshAccount()
	if queued > 0 {
		c.publish(map[string]any{"type": "gphotos.changed"})
	}
	return queued
}

// gphotosRefreshAccount updates the Accounts entry: its numbers, and "needs sign-in" while an
// export waits for one (login-and-health.md).
func (c *Core) gphotosRefreshAccount() {
	var exists int
	if err := c.Store.DB.QueryRowContext(c.ctx, `SELECT COUNT(*) FROM most_account WHERE id = ?`, gphotos.AccountID).Scan(&exists); err != nil {
		return
	}
	if exists == 0 && !gphotos.SignInNeeded(c.ctx, c.Store) {
		return
	}
	if gphotos.EnsureAccount(c.ctx, c.Store) == nil {
		c.publishAccount(gphotos.AccountID)
	}
}

// gphotosTransport is the download transport: the tests' fake, else nil for the default.
func (c *Core) gphotosTransport() http.RoundTripper {
	if c.gphotos.transport != nil {
		return c.gphotos.transport
	}
	return gphotosTestTransport
}

// withAuthUser adds the account's index to a Takeout link that has none.
func withAuthUser(link string, authuser int) string {
	if authuser < 0 {
		return link
	}
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("authuser") != "" || strings.Contains(u.Path, "/u/") {
		return link
	}
	q := u.Query()
	q.Set("authuser", strconv.Itoa(authuser))
	u.RawQuery = q.Encode()
	return u.String()
}
