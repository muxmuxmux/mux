//go:build !no_instagram

package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/responses"

	"most/core/graph"
	"most/core/networks"
	"most/core/people"
	"most/core/store"
)

const instagramTrayLimit = 100

func (c *Core) instagramStoriesEnabled(ctx context.Context) bool {
	return c.graph != nil && c.graph.State() == graph.StateOn && c.graph.SourceOn(ctx, graph.SourceInstagramStories)
}

func (c *Core) pollGraphInstagram(allowed bool) {
	if allowed {
		c.requestInstagramStoryRefresh(graph.InstagramRefreshPoll)
	}
}

func (c *Core) requestInstagramStoryRefresh(trigger graph.InstagramRefreshTrigger) {
	if !c.instagramStoriesEnabled(c.ctx) || !c.graphInstagramRefresh.TryLock() {
		return
	}
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		defer c.graphInstagramRefresh.Unlock()
		if err := c.refreshInstagramAccounts(c.ctx, trigger); err != nil {
			c.log.Debug().Msg("Instagram Stories refresh unavailable")
		}
	}()
}

func (c *Core) refreshInstagramStories(ctx context.Context) error {
	if !c.instagramStoriesEnabled(ctx) || !c.graphInstagramRefresh.TryLock() {
		return nil
	}
	defer c.graphInstagramRefresh.Unlock()
	return c.refreshInstagramAccounts(ctx, graph.InstagramRefreshManual)
}

func (c *Core) refreshInstagramAccounts(ctx context.Context, trigger graph.InstagramRefreshTrigger) error {
	accounts, err := c.Store.ListAccountsByNetwork(ctx, "instagram")
	if err != nil {
		return err
	}
	var result error
	for _, account := range accounts {
		if ctx.Err() != nil || !c.instagramStoriesEnabled(ctx) || (trigger == graph.InstagramRefreshForeground && !c.appVisible()) {
			break
		}
		result = errors.Join(result, c.refreshInstagramAccount(ctx, account, trigger))
	}
	return result
}

func (c *Core) refreshInstagramAccount(ctx context.Context, account *store.Account, trigger graph.InstagramRefreshTrigger) error {
	ctx, stop, enabled := c.storyAccountContext(ctx, account.ID)
	if !enabled {
		return nil
	}
	defer stop()
	request, started := c.instagramStories.start(ctx, account.ID, "")
	if !started {
		return nil
	}
	defer c.instagramStories.finish(account.ID, request, nil)
	ctx = request.run
	if !c.graph.InstagramReadAllowed(ctx, account.ID) {
		return nil
	}
	account, err := c.Store.GetAccount(ctx, account.ID)
	if err != nil || account == nil {
		return err
	}
	if account.LoggedOutLocally() {
		return nil
	}
	if instagramStoryAuthenticationRejected(account) {
		instagramTrayOutcome{stage: "preflight"}.log(c, networks.ErrInstagramStorySession)
		c.holdInstagramStoryRefresh(trigger)
		return nil
	}
	login, err := c.bridgeLogin(account)
	if err != nil {
		instagramTrayOutcome{stage: "preflight"}.log(c, err)
		c.holdInstagramStoryRefresh(trigger)
		return nil
	}
	ownID := networks.InstagramStoryOwnID(login)
	if ownID == "" {
		instagramTrayOutcome{stage: "preflight"}.log(c, networks.ErrInstagramStorySession)
		c.holdInstagramStoryRefresh(trigger)
		return nil
	}
	allowed, err := c.graph.InstagramRefreshStart(ctx, account.ID, trigger)
	if err != nil {
		instagramTrayOutcome{stage: "preflight"}.log(c, err)
	}
	if err != nil || !allowed {
		return err
	}
	tray, stage, status, err := networks.InstagramStoryTray(ctx, login)
	outcome := instagramTrayOutcome{stage: stage, status: status, parseReason: tray.ParseReason, headerNames: tray.HeaderNames, contentType: tray.ContentType}
	if err != nil {
		outcome.log(c, err)
		return c.instagramStoryFailed(ctx, account.ID, err)
	}
	if ctx.Err() != nil || !c.instagramStoriesEnabled(ctx) {
		return nil
	}
	identities := make(map[string]string)
	complete := tray.Returned <= instagramTrayLimit && tray.Malformed == 0
	stories := make([]graph.InstagramStory, 0, len(tray.Reels))
	outcome.stage, outcome.trays = "project", tray.Returned
	outcome.items, outcome.malformed = tray.Items, tray.Malformed
	now := time.Now().UnixMilli()
	for i, reel := range tray.Reels {
		count := max(1, len(reel.Items))
		if i >= instagramTrayLimit || (reel.ReelType != "" && reel.ReelType != "user_reel") {
			outcome.ineligible += count
			continue
		}
		author := instagramStoryAuthor(reel.User)
		if author == "" {
			outcome.unmapped += count
			continue
		}
		identity := networks.InstagramStoryIdentity(ctx, login, author, instagramStoryID(reel.User.FbidV2))
		if author == ownID || identity == account.LoginID {
			outcome.ineligible += count
			continue
		}
		identity = instagramTrayIdentity(author, identity)
		identities[author] = identity
		items := instagramReelStories(account.ID, author, &reel)
		if len(reel.Items) == 0 {
			id := instagramStoryID(fmt.Sprint(reel.ID))
			if id != "" && reel.LatestReelMedia > 0 && reel.ExpiringAt > reel.LatestReelMedia {
				items = append(items, instagramStory(account.ID, author, id, "", int64(reel.LatestReelMedia), int64(reel.ExpiringAt), reel.Seen))
			}
		}
		outcome.malformed += min(count, instagramTrayLimit) - len(items)
		outcome.ineligible += max(0, count-instagramTrayLimit)
		start := len(stories)
		for _, item := range items {
			if item.Expire <= now {
				outcome.expired++
				continue
			}
			item.Identity = identity
			stories = append(stories, item)
		}
		if len(stories) > start {
			if err := c.ensureInstagramStoryAuthor(ctx, account.ID, identity, reel.User.FullName, reel.User.Username); err != nil {
				outcome.log(c, err)
				return err
			}
		}
	}
	if err = c.graph.SaveInstagramStories(ctx, account.ID, stories, complete && outcome.malformed == 0); err != nil {
		outcome.log(c, err)
		return err
	}
	outcome.stored = len(stories)
	outcome.log(c, nil)
	c.storiesChanged()
	if ctx.Err() != nil || !c.instagramStoriesEnabled(ctx) || (trigger == graph.InstagramRefreshForeground && !c.appVisible()) {
		return nil
	}
	allowed, err = c.graph.InstagramNotesStart(ctx, account.ID)
	if err != nil || !allowed {
		return err
	}
	notes, status, err := networks.InstagramNotes(ctx, login)
	c.log.Info().Str("result", instagramStoryOutcome(err)).Str("http_class", instagramHTTPClass(status)).
		Int("items_returned", len(notes)).Msg("Instagram story Notes outcome")
	if err != nil {
		return c.instagramStoryFailed(ctx, account.ID, err)
	}
	updates := make([]graph.InstagramStory, 0, len(notes))
	for _, note := range notes[:min(len(notes), instagramTrayLimit)] {
		author := instagramStoryID(note.Author)
		id := instagramStoryID(note.ID)
		if author == "" || id == "" || author == ownID || note.Expires <= time.Now().Unix() {
			continue
		}
		fbid := identities[author]
		if fbid == "" {
			fbid = networks.InstagramStoryIdentity(ctx, login, author, "")
		}
		if fbid == "" || fbid == account.LoginID {
			continue
		}
		if err := c.ensureInstagramStoryAuthor(ctx, account.ID, fbid, "", ""); err != nil {
			return err
		}
		updates = append(updates, graph.InstagramStory{Author: author, Identity: fbid, Audience: note.Audience, Story: graph.Story{
			Key: fmt.Sprintf("ig:%s:%s:note:%s", account.ID, author, id), Network: "instagram",
			Kind: "text", Text: note.Text, TS: note.Created * 1000, Expire: note.Expires * 1000,
		}})
	}
	if err = c.graph.SaveInstagramStories(ctx, account.ID, updates, false); err != nil {
		return err
	}
	if len(updates) != 0 {
		c.storiesChanged()
	}
	return nil
}

func (c *Core) holdInstagramStoryRefresh(trigger graph.InstagramRefreshTrigger) {
	switch trigger {
	case graph.InstagramRefreshManual:
		c.storyRefreshWait.hold("instagram-manual")
	case graph.InstagramRefreshForeground:
		c.storyRefreshWait.hold("instagram")
	}
}

func instagramStoryAuthenticationRejected(account *store.Account) bool {
	return account.State == "BAD_CREDENTIALS" || account.State == "LOGGED_OUT"
}

type instagramTrayOutcome struct {
	stage                                                                  string
	status, trays, items, unmapped, ineligible, expired, malformed, stored int
	parseReason                                                            string
	headerNames                                                            []string
	contentType                                                            string
}

func instagramStoryOutcome(err error) string {
	switch {
	case errors.Is(err, networks.ErrInstagramStoryRateLimit):
		return "rate_limited"
	case errors.As(err, new(networks.InstagramStoryDenied)):
		return "session_denied"
	case errors.Is(err, networks.ErrInstagramStorySession):
		return "session_stopped"
	case err != nil:
		return "error"
	default:
		return "success"
	}
}

func (o instagramTrayOutcome) log(c *Core, err error) {
	result := instagramStoryOutcome(err)
	if err == nil && o.trays == 0 {
		result = "empty"
	}
	status, parseReason, contentType := instagramHTTPClass(o.status), orNone(o.parseReason), orNone(o.contentType)
	c.log.Info().Strs("header_names", o.headerNames).Str("content_type_class", contentType).Str("parse_reason", parseReason).Str("stage", o.stage).Str("result", result).Str("http_class", status).
		Int("trays_returned", o.trays).Int("items_returned", o.items).Int("items_stored", o.stored).
		Int("drop_no_identity", o.unmapped).Int("drop_ineligible", o.ineligible).
		Int("drop_expired", o.expired).Int("drop_parse_error", o.malformed).Msg("Instagram story tray outcome")
}

func instagramTrayIdentity(author, bridgeID string) string {
	if bridgeID != "" {
		return bridgeID
	}
	return store.InstagramStoryAuthorPrefix + author
}

func instagramHTTPClass(status int) string {
	switch status / 100 {
	case 2:
		return "2xx"
	case 3:
		return "3xx"
	case 4:
		return "4xx"
	case 5:
		return "5xx"
	}
	return "none"
}

func orNone(value string) string {
	if value == "" {
		return "none"
	}
	return value
}

// logInstagramMedia records one story media load with classes and counts only.
func (c *Core) logInstagramMedia(read networks.InstagramReelRead, stage string, items int, err error) {
	if stage == "" {
		stage = read.Stage
	}
	c.log.Info().Strs("header_names", read.HeaderNames).Str("content_type_class", orNone(read.ContentType)).
		Str("parse_reason", orNone(read.ParseReason)).Str("stage", stage).Str("result", instagramStoryOutcome(err)).
		Str("http_class", instagramHTTPClass(read.Status)).Int("items_returned", items).Msg("Instagram story media outcome")
}

func (c *Core) instagramStoryFailed(ctx context.Context, account string, err error) error {
	switch {
	case errors.As(err, new(networks.InstagramStoryDenied)):
		// A bare denial without a challenge body defers reads; only a challenge stops them.
		return errors.Join(err, c.graph.InstagramStop(ctx, account, 24*time.Hour))
	case errors.Is(err, networks.ErrInstagramStorySession):
		return errors.Join(err, c.graph.InstagramStop(ctx, account, 100*365*24*time.Hour))
	case errors.Is(err, networks.ErrInstagramStoryRateLimit):
		wait := 24 * time.Hour
		var backoff networks.InstagramStoryBackoff
		if errors.As(err, &backoff) {
			wait = max(wait, backoff.Wait)
		}
		return errors.Join(err, c.graph.InstagramStop(ctx, account, wait))
	default:
		return err
	}
}

func instagramStoryID(id string) string {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func instagramStoryAuthor(user *responses.User) string {
	if user == nil {
		return ""
	}
	for _, id := range []string{user.Pk.String(), user.PkID, user.ID} {
		if id = instagramStoryID(id); id != "" {
			return id
		}
	}
	return ""
}

func (c *Core) ensureInstagramStoryAuthor(ctx context.Context, account, author, name, handle string) error {
	id, created, err := c.Store.EnsureIdentity(ctx, "instagram", author, "")
	if err != nil {
		return err
	}
	if created || store.IsInstagramStoryAuthor("instagram", author) {
		if name == "" {
			name = handle
		}
		if name != "" {
			if err = c.Store.SetIdentityName(ctx, id, name); err != nil {
				return err
			}
		}
	}
	if err := c.Store.AddIdentitySource(ctx, id, account, store.OriginLookup, "", 0); err != nil {
		return err
	}
	if store.IsInstagramStoryAuthor("instagram", author) {
		_, err = people.Resolve(ctx, c.Store, id)
	}
	return err
}

func instagramStory(account, author, reel, media string, taken, expiry int64, seen int) graph.InstagramStory {
	return graph.InstagramStory{Author: author, Reel: reel, Media: media, Story: graph.Story{
		Key: fmt.Sprintf("ig:%s:%s:%s:%s", account, author, reel, media), Network: "instagram",
		TS: taken * 1000, Expire: expiry * 1000, Stub: true, Kind: "text", Text: "Instagram story",
		Viewed: int64(seen) >= taken,
	}}
}

func instagramReelStories(account, author string, reel *responses.ReelInfo) []graph.InstagramStory {
	reelID := instagramStoryID(fmt.Sprint(reel.ID))
	if reelID == "" {
		return nil
	}
	var out []graph.InstagramStory
	for _, item := range reel.Items[:min(len(reel.Items), instagramTrayLimit)] {
		if item == nil {
			continue
		}
		media := instagramStoryID(item.Pk.String())
		if media == "" {
			media = instagramStoryID(strings.SplitN(item.ID, "_", 2)[0])
		}
		expiry := item.ExpiringAt
		if expiry <= 0 {
			expiry = reel.ExpiringAt
		}
		if media != "" && item.TakenAt > 0 && expiry > item.TakenAt {
			out = append(out, instagramStory(account, author, reelID, media, int64(item.TakenAt), int64(expiry), reel.Seen))
		}
	}
	return out
}

func (c *Core) loadInstagramStory(ctx context.Context, personID int64, key, activeProfile string) (err error) {
	if err := c.checkInstagramStoryViewer(ctx, activeProfile); err != nil {
		return err
	}
	accounts, err := c.storyProfileAccounts(ctx, activeProfile)
	if err != nil {
		return err
	}
	accountID, target, err := c.graph.InstagramStoryForLoad(ctx, personID, key, accounts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errInstagramStoryGone
		}
		return err
	}
	if !target.Stub {
		return nil
	}
	ctx, stop, enabled := c.storyAccountContext(ctx, accountID)
	if !enabled {
		return errInstagramStoryGone
	}
	defer stop()
	request, started, err := c.instagramStories.startCurrent(ctx, accountID, key)
	if err != nil {
		return err
	}
	if !started {
		if err := request.wait(ctx); err != nil {
			return err
		}
		return c.checkInstagramStoryViewer(ctx, activeProfile)
	}
	defer func() { c.instagramStories.finish(accountID, request, err) }()
	ctx = request.run
	if wait := c.graph.InstagramStoryMediaDelay(ctx, accountID); wait > 0 {
		if wait > 3*time.Second {
			return errInstagramStorySpaced
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	cached, err := c.checkInstagramStoryTarget(ctx, activeProfile, personID, accountID, target)
	if err != nil || cached {
		return err
	}
	if !c.graph.InstagramReadAllowed(ctx, accountID) {
		return errInstagramStoryPaused
	}
	account, err := c.Store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if account == nil || account.Network != "instagram" || instagramStoryAuthenticationRejected(account) {
		return networks.ErrInstagramStorySession
	}
	login, err := c.bridgeLogin(account)
	if err != nil {
		return err
	}
	if networks.InstagramStoryOwnID(login) == "" {
		return networks.ErrInstagramStorySession
	}
	allowed, err := c.graph.InstagramMediaReadStart(ctx, accountID, target.Key)
	if err != nil {
		return err
	}
	if !allowed {
		return errInstagramStorySpaced
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	reel, read, err := networks.InstagramStoryReel(ctx, login, target.Reel, target.Media)
	if err != nil {
		c.logInstagramMedia(read, "", 0, err)
		return c.instagramStoryFailed(c.ctx, accountID, err)
	}
	if instagramStoryAuthor(reel.User) != target.Author {
		c.logInstagramMedia(read, "author_mismatch", len(reel.Items), networks.ErrInstagramStoryResponse)
		return networks.ErrInstagramStoryResponse
	}
	items := instagramReelStories(accountID, target.Author, reel)
	var updates []graph.InstagramStory
	for _, item := range items {
		if item.Expire <= time.Now().UnixMilli() || (target.Media != "" && target.Media != item.Media) {
			continue
		}
		item.Identity = target.Identity
		updates = append(updates, item)
	}
	if len(updates) == 0 {
		c.logInstagramMedia(read, "no_active_item", len(reel.Items), networks.ErrInstagramStoryResponse)
		return networks.ErrInstagramStoryResponse
	}
	// Resolve only the active item.
	chosen := &updates[len(updates)-1]
	for _, item := range reel.Items {
		if item == nil || (item.Pk.String() != chosen.Media && strings.SplitN(item.ID, "_", 2)[0] != chosen.Media) {
			continue
		}
		cached, err := c.checkInstagramStoryTarget(ctx, activeProfile, personID, accountID, target)
		if err != nil || cached {
			return err
		}
		data, kind, mime, err := downloadInstagramStoryRendition(ctx, item, nil)
		if err != nil {
			c.logInstagramMedia(read, "download_"+orNone(kind), len(reel.Items), err)
			return c.instagramStoryFailed(c.ctx, accountID, err)
		}
		cached, err = c.checkInstagramStoryTarget(ctx, activeProfile, personID, accountID, target)
		if err != nil || cached {
			return err
		}
		chosen.BlobRef, err = c.blobs.Put(data)
		if err != nil {
			return err
		}
		chosen.Stub, chosen.Kind, chosen.Mime, chosen.Text = false, kind, mime, item.Caption.Text
		break
	}
	if chosen.Stub {
		c.logInstagramMedia(read, "no_media_version", len(reel.Items), networks.ErrInstagramStoryResponse)
		return networks.ErrInstagramStoryResponse
	}
	if err = c.graph.SaveInstagramStories(ctx, accountID, updates, false); err != nil {
		return err
	}
	if target.Media == "" {
		if err = c.graph.RemoveInstagramStoryStub(ctx, accountID, target.Key); err != nil {
			return err
		}
	}
	c.logInstagramMedia(read, "stored", len(reel.Items), nil)
	c.storiesChanged()
	return nil
}

func (c *Core) checkInstagramStoryViewer(ctx context.Context, activeProfile string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.appVisible() || !c.instagramStoriesEnabled(ctx) {
		return errors.New("Instagram Stories is paused outside the active viewer")
	}
	return c.checkCompareProfile(ctx, activeProfile)
}

func (c *Core) checkInstagramStoryTarget(ctx context.Context, activeProfile string, personID int64, account string, expected graph.InstagramStory) (cached bool, err error) {
	if err := c.checkInstagramStoryViewer(ctx, activeProfile); err != nil {
		return false, err
	}
	accounts, err := c.storyProfileAccounts(ctx, activeProfile)
	if err != nil {
		return false, err
	}
	currentAccount, current, err := c.graph.InstagramStoryForLoad(ctx, personID, expected.Key, accounts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, errInstagramStoryGone
		}
		return false, err
	}
	if currentAccount != account || current.Author != expected.Author || current.Identity != expected.Identity ||
		current.Reel != expected.Reel || current.Media != expected.Media || current.TS != expected.TS {
		return false, networks.ErrInstagramStoryResponse
	}
	if current.Stub && current.Expire != expected.Expire {
		return false, networks.ErrInstagramStoryResponse
	}
	return !current.Stub, nil
}

func downloadInstagramStoryRendition(ctx context.Context, item *responses.ReelItem, transport http.RoundTripper) ([]byte, string, string, error) {
	var kind string
	var urls []string
	switch item.MediaType {
	case 1:
		kind = "image"
		for _, candidate := range item.ImageVersions2.Candidates {
			urls = append(urls, candidate.URL)
		}
	case 2:
		kind = "video"
		for _, candidate := range item.VideoVersions {
			urls = append(urls, candidate.URL)
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	const maxRenditions = 3
	attempted := make(map[string]bool, maxRenditions)
	for _, rawURL := range urls {
		if len(attempted) == maxRenditions || ctx.Err() != nil {
			break
		}
		if rawURL == "" || attempted[rawURL] {
			continue
		}
		attempted[rawURL] = true
		data, mime, err := downloadInstagramStoryMedia(ctx, &client, rawURL, kind)
		if err == nil || errors.Is(err, networks.ErrInstagramStoryRateLimit) {
			return data, kind, mime, err
		}
	}
	return nil, kind, "", networks.ErrInstagramStoryResponse
}

func downloadInstagramStoryMedia(ctx context.Context, client *http.Client, rawURL, kind string) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" ||
		(!strings.HasSuffix(u.Hostname(), ".cdninstagram.com") && !strings.HasSuffix(u.Hostname(), ".fbcdn.net")) {
		return nil, "", networks.ErrInstagramStoryResponse
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", networks.ErrInstagramStoryResponse
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, "", networks.ErrInstagramStoryResponse
	}
	defer response.Body.Close()
	const limit = 20 << 20
	wait := networks.InstagramRetryAfter(response.Header.Get("Retry-After"), time.Now())
	if response.StatusCode == http.StatusTooManyRequests || (response.StatusCode == http.StatusServiceUnavailable && wait > 0) {
		return nil, "", networks.InstagramStoryBackoff{Wait: wait}
	}
	if response.StatusCode != http.StatusOK || response.ContentLength > limit {
		return nil, "", networks.ErrInstagramStoryResponse
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	mime := http.DetectContentType(data)
	if err != nil || len(data) > limit || !strings.HasPrefix(mime, kind+"/") || kind == "" {
		return nil, "", networks.ErrInstagramStoryResponse
	}
	return data, mime, nil
}

func (c *Core) markInstagramStorySeen(ctx context.Context, target *graph.SeenTarget, permit networks.StoryReceiptPermit) networks.WhatsAppStoryReceipt {
	var request *instagramStoryRequest
	for {
		if ctx.Err() != nil {
			return networks.WhatsAppReceiptUnavailable
		}
		active, started := c.instagramStories.start(ctx, target.AccountID, "")
		if started {
			request = active
			break
		}
		// Keep existing per-item receipt checks and claiming after the session becomes idle.
		select {
		case <-ctx.Done():
			return networks.WhatsAppReceiptUnavailable
		case <-active.done:
		}
	}
	defer c.instagramStories.finish(target.AccountID, request, nil)
	if !c.graph.InstagramReadAllowed(ctx, target.AccountID) {
		return networks.WhatsAppReceiptUnavailable
	}
	account, err := c.Store.GetAccount(ctx, target.AccountID)
	if err != nil || account == nil || account.Network != "instagram" {
		return networks.WhatsAppReceiptUnavailable
	}
	login, err := c.bridgeLogin(account)
	if err != nil {
		return networks.WhatsAppReceiptDisconnected
	}
	outcome, err := networks.InstagramMarkStorySeen(request.run, login, target.InstagramOwner,
		target.InstagramReel, target.ItemNativeID, time.UnixMilli(target.InstagramTaken), permit)
	if err != nil {
		_ = c.instagramStoryFailed(c.ctx, target.AccountID, err)
	}
	return outcome
}
