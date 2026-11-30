package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"most/core/logos"
	"most/core/sources/gmail"
	"most/core/store"
)

// Sender logos (sender-logos.md): the background lookups, the settings and the photo picker's
// options.

const (
	// logoCacheMS is how long a domain's lookup of one kind is kept, "no logo" included.
	logoCacheMS = 24 * 60 * 60 * 1000
	// logosEvery is how often the lookup poll runs; each domain is still looked up at most daily.
	logosEvery = time.Hour
	// logosFirst is the first poll's delay after the core starts.
	logosFirst = 2 * time.Minute
	// logosPerPass bounds the lookups of one pass; the rest follow at the next, soon after.
	logosPerPass = 20
	logosSoon    = 2 * time.Minute
	// logoBackfillMeta marks the one-time read of the cached messages' verdicts and bulk markers;
	// logoBackfillDone is its value once done. A database read before bulk markers were kept is read
	// again.
	logoBackfillMeta = "logos.backfill"
	logoBackfillDone = "2"
	// logoIconRulesMeta marks the one-time re-check after sender icon selection or rendering changes.
	logoIconRulesMeta = "logos.icon_rules"
	logoIconRulesDone = "5"
	// logosOnDelay is how soon a pass runs after a source is turned on.
	logosOnDelay = 5 * time.Second
)

type logosRuntime struct {
	mu      sync.Mutex
	running bool
	// again asks for another pass right after the running one: a source was turned on meanwhile.
	again bool
	next  time.Time
	last  time.Time
	// fetcher is replaced in tests by one with fake DNS and HTTP.
	fetcher *logos.Fetcher
	// inflight holds the lookups running now, by kind and domain, so the picker and the poll never
	// fetch one domain twice at once, while lookups of other domains go on.
	inflight map[string]chan struct{}
}

func (c *Core) logoFetcher() *logos.Fetcher {
	r := &c.logos
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fetcher == nil {
		r.fetcher = &logos.Fetcher{}
	}
	return r.fetcher
}

// nextLogosDue is when the lookup poll runs next (battery.md "Polls").
func (c *Core) nextLogosDue() int64 {
	r := &c.logos
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.next.IsZero() {
		r.next = c.now().Add(logosFirst)
	}
	return r.next.UnixMilli()
}

// runLogos runs the lookup poll when it is due, off the caller's goroutine.
func (c *Core) runLogos() {
	r := &c.logos
	r.mu.Lock()
	if r.running || (!r.next.IsZero() && c.now().Before(r.next)) {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.next = c.now().Add(logosEvery)
	r.mu.Unlock()
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		more := c.logosPass(c.ctx)
		r.mu.Lock()
		r.running = false
		r.last = c.now()
		if more {
			r.next = c.now().Add(logosSoon)
		}
		if r.again {
			r.again = false
			r.next = c.now().Add(logosOnDelay)
		}
		r.mu.Unlock()
		c.publishNextTimer()
	}()
}

// logosPass reads the cached messages' verdicts once, then looks up every due domain, up to
// logosPerPass. It reports whether lookups are left for a next pass.
func (c *Core) logosPass(ctx context.Context) bool {
	// Each pass also looks at the email thread mosaics, so existing threads get theirs after an update.
	defer c.kickEmailMosaics()
	c.recheckLogoImages(ctx)
	changed := c.reframeCachedLogos(ctx)
	changed = c.backfillSenderAuth(ctx) || changed
	if changed {
		c.recomputeForLogos(ctx)
		c.publish(map[string]any{"type": "email.recipient_icons_changed"})
	}
	set, err := c.Store.LogoSettings(ctx)
	if err != nil {
		return false
	}
	t := c.people.LogoTargets()
	// Tracking chats' stores, for their fallback picture (shopping.md "Chat pictures").
	var shops []string
	if c.tracking != nil {
		c.fetchTrackingPictures(ctx)
		for _, d := range c.tracking.StoreDomains(ctx) {
			shops = append(shops, logos.OrgDomain(d))
		}
	}
	type job struct{ domain, kind string }
	var jobs []job
	if set.BIMI {
		for _, d := range append(append([]string{}, t.BIMI...), shops...) {
			jobs = append(jobs, job{d, store.LogoBIMI})
		}
	}
	if set.Favicon {
		for _, d := range append(append([]string{}, t.Favicon...), shops...) {
			jobs = append(jobs, job{d, store.LogoFavicon})
		}
	}
	done, stored := 0, false
	for _, j := range jobs {
		if ctx.Err() != nil {
			return false
		}
		if !c.logoDue(ctx, j.domain, j.kind) {
			continue
		}
		if done >= logosPerPass {
			if stored {
				c.recomputeForLogos(ctx)
			}
			return true
		}
		done++
		if c.lookUpLogo(ctx, j.domain, j.kind) {
			stored = true
		}
	}
	if stored {
		c.recomputeForLogos(ctx)
	}
	return false
}

// logoDue reports whether a domain's cached lookup of a kind is missing or older than a day.
func (c *Core) logoDue(ctx context.Context, domain, kind string) bool {
	l, err := c.Store.SenderLogo(ctx, domain, kind)
	if err != nil {
		return false
	}
	return l == nil || time.Now().UnixMilli()-l.CheckedTS >= logoCacheMS
}

// lookUpLogo looks one domain up and stores the result; it reports whether what a person may show
// changed.
func (c *Core) lookUpLogo(ctx context.Context, domain, kind string) bool {
	r := &c.logos
	key := kind + "/" + domain
	for {
		r.mu.Lock()
		wait, busy := r.inflight[key]
		if !busy {
			if r.inflight == nil {
				r.inflight = map[string]chan struct{}{}
			}
			done := make(chan struct{})
			r.inflight[key] = done
			r.mu.Unlock()
			defer func() {
				r.mu.Lock()
				delete(r.inflight, key)
				r.mu.Unlock()
				close(done)
			}()
			break
		}
		r.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return false
		}
	}
	if !c.logoDue(ctx, domain, kind) {
		return false // looked up meanwhile
	}
	prev, _ := c.Store.SenderLogo(ctx, domain, kind)
	f := c.logoFetcher()
	var res logos.Result
	if kind == store.LogoBIMI {
		res = f.BIMI(ctx, domain)
	} else {
		res = f.Favicon(ctx, domain)
	}
	if ctx.Err() != nil {
		return false
	}
	l := &store.SenderLogo{OrgDomain: domain, Kind: kind, Status: res.Status, Verified: res.Verified,
		Detail: res.Detail, CheckedTS: time.Now().UnixMilli()}
	if res.Status == store.LogoOK {
		hash, err := c.blobs.Put(res.PNG)
		if err != nil {
			c.log.Warn().Err(err).Msg("Failed to keep a sender logo")
			return false
		}
		l.Blob = string(c.blobs.URI(hash))
	}
	if err := c.Store.SetSenderLogo(ctx, l); err != nil {
		c.log.Warn().Err(err).Msg("Failed to store a sender logo lookup")
		return false
	}
	// Domains are never logged: a log line names the kind and outcome only.
	c.log.Debug().Str("kind", kind).Str("status", res.Status).Msg("Sender logo looked up")
	return prev == nil || prev.Status != l.Status || prev.Blob != l.Blob || prev.Verified != l.Verified
}

func (c *Core) recomputeForLogos(ctx context.Context) {
	if c.tracking != nil && c.tracking.RefreshAllPictures(ctx) > 0 {
		c.publish(map[string]any{"type": "hub.changed"})
	}
	change, err := c.people.Recompute(ctx)
	if err != nil {
		c.log.Warn().Err(err).Msg("Failed to apply sender logos")
		return
	}
	c.publishPeopleChange(change)
}

// recheckLogoImages makes cached logo lookups due once per renderer revision. The current pictures
// stay available until each normal policy-eligible lookup finishes.
func (c *Core) recheckLogoImages(ctx context.Context) {
	if done, err := c.Store.Meta(ctx, logoIconRulesMeta); err != nil || done == logoIconRulesDone {
		return
	}
	for _, kind := range []string{store.LogoBIMI, store.LogoFavicon} {
		if err := c.Store.ExpireSenderLogos(ctx, kind); err != nil {
			c.log.Warn().Err(err).Str("kind", kind).Msg("Failed to expire cached sender logos")
			return
		}
	}
	_ = c.Store.SetMeta(ctx, logoIconRulesMeta, logoIconRulesDone)
}

// backfillSenderAuth reads, once per database, Gmail's verdicts of the messages whose raw MIME is
// cached (sender-logos.md "Authenticated senders"). It reports whether it ran.
func (c *Core) backfillSenderAuth(ctx context.Context) bool {
	if done, err := c.Store.Meta(ctx, logoBackfillMeta); err != nil || done == logoBackfillDone || c.blobs == nil {
		return false
	}
	n := 0
	err := c.Store.EmailItemBlobs(ctx, []string{gmail.Network}, func(ref string, ts int64) error {
		path, err := c.blobs.PathFor(c.blobs.URI(ref))
		if err != nil {
			return nil
		}
		raw, err := readHead(path, 256<<10)
		if err != nil {
			return nil
		}
		if from := gmail.SenderOf(raw); from != "" {
			if err = gmail.RecordSenderAuth(ctx, c.Store, raw, from, ts); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		c.log.Warn().Err(err).Msg("Failed to read cached senders' authentication results")
		return false
	}
	_ = c.Store.SetMeta(ctx, logoBackfillMeta, logoBackfillDone)
	c.log.Info().Int("messages", n).Msg("Read cached senders' authentication results")
	return true
}

func readHead(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// logoOption is one sender logo the photo picker offers.
type logoOption struct {
	Domain   string `json:"domain"`
	Avatar   string `json:"avatar,omitempty"`
	Verified bool   `json:"verified,omitempty"`
	// Status is "ok", "none" (looked up, nothing usable), "invalid" or "" (not looked up).
	Status string `json:"status,omitempty"`
}

// personLogos is person.logos's answer (views.md "Choose photo").
type personLogos struct {
	Settings store.LogoSettings `json:"settings"`
	// BIMI is the person's valid BIMI logo, absent with none or while BIMI is off.
	BIMI *logoOption `json:"bimi,omitempty"`
	// Favicon is the website icon option, absent when the person cannot have one.
	Favicon *logoOption `json:"favicon,omitempty"`
	// FaviconStatus says why there is no website icon option: logos.Favicon*.
	FaviconStatus string `json:"favicon_status"`
	// Verified is true when the person's current picture is a VMC logo (the profile's tick).
	Verified bool `json:"verified"`
}

func (c *Core) personLogos(ctx context.Context, personID int64, fetch bool) (*personLogos, error) {
	pl, set, err := c.people.PersonLogos(ctx, personID)
	if err != nil {
		return nil, err
	}
	if fetch && pl.FaviconStatus == logos.FaviconEligible && c.logoDue(ctx, pl.Domain, store.LogoFavicon) {
		// The picker fetches the icon on demand, even with website icons off (sender-logos.md).
		fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		changed := c.lookUpLogo(fctx, pl.Domain, store.LogoFavicon)
		cancel()
		if changed {
			c.recomputeForLogos(ctx)
		}
		if pl, set, err = c.people.PersonLogos(ctx, personID); err != nil {
			return nil, err
		}
	}
	out := &personLogos{Settings: set, FaviconStatus: pl.FaviconStatus}
	if set.BIMI && pl.BIMI.Usable() {
		out.BIMI = &logoOption{Domain: pl.BIMI.OrgDomain, Avatar: pl.BIMI.Blob, Verified: pl.BIMI.Verified, Status: pl.BIMI.Status}
	}
	if pl.FaviconStatus == logos.FaviconEligible {
		out.Favicon = &logoOption{Domain: pl.Domain}
		if pl.Favicon != nil {
			out.Favicon.Status = pl.Favicon.Status
			out.Favicon.Avatar = pl.Favicon.Blob
		}
	}
	if d, err := c.people.Person(ctx, personID); err == nil && d != nil {
		out.Verified, _ = c.Store.LogoVerifiedByBlob(ctx, d.Avatar)
	}
	return out, nil
}

// handleLogos answers the sender-logo methods; ok is false for any other.
func (c *Core) handleLogos(method string, params json.RawMessage) (result any, ok bool, err error) {
	ctx := c.ctx
	ok = true
	switch method {
	case "logos.settings":
		s, err := c.Store.LogoSettings(ctx)
		return s, ok, err

	case "logos.set_settings":
		p, err := parse[struct {
			BIMI    *bool `json:"bimi"`
			Favicon *bool `json:"favicon"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		s, err := c.Store.LogoSettings(ctx)
		if err != nil {
			return nil, ok, err
		}
		if p.BIMI != nil {
			s.BIMI = *p.BIMI
		}
		if p.Favicon != nil {
			s.Favicon = *p.Favicon
		}
		if err = c.Store.SetLogoSettings(ctx, s); err != nil {
			return nil, ok, err
		}
		c.recomputeForLogos(ctx)
		if (p.BIMI != nil && *p.BIMI) || (p.Favicon != nil && *p.Favicon) {
			// Turning a source on looks up what is due within seconds, not at the next hourly poll;
			// a pass running now is followed by another.
			c.logos.mu.Lock()
			if c.logos.running {
				c.logos.again = true
			} else {
				c.logos.next = c.now().Add(logosOnDelay)
			}
			c.logos.mu.Unlock()
			select {
			case c.reminderWake <- struct{}{}:
			default:
			}
		}
		return s, ok, nil

	case "person.logos":
		p, err := parse[struct {
			PersonID int64 `json:"person_id"`
			Fetch    bool  `json:"fetch"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if p.PersonID == 0 {
			return nil, ok, errors.New("no person")
		}
		r, err := c.personLogos(ctx, p.PersonID, p.Fetch)
		return r, ok, err
	}
	return nil, false, nil
}
