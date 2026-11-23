// Package gcontacts is the Google Contacts source (contacts.md): it reads a Google account's People
// API connections and keeps each one as a contact card, an identity on network gcontacts whose phones
// and emails are identity keys. Cards glue identities into persons (people.md); they never take part
// in a conversation.
package gcontacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"most/core/people"
	"most/core/sources"
	"most/core/sources/google"
	"most/core/store"
)

const (
	Network        = "gcontacts"
	DefaultBaseURL = "https://people.googleapis.com"
	syncInterval   = 30 * time.Minute
	personFields   = "names,emailAddresses,phoneNumbers,photos,metadata"
	maxPhotoBytes  = 2 << 20
)

// AccountID is the most account of one Google account's contacts.
func AccountID(address string) string { return Network + ":" + people.NormalizeEmail(address) }

// TokenProvider hands out OAuth access tokens with the contacts.readonly scope.
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
}

// Options configures one account.
type Options struct {
	AccountID string
	Address   string
	Tokens    TokenProvider
	Store     *store.Store
	Blobs     sources.BlobStore
	// AvatarURI turns a blob hash into the URI identities store as their avatar.
	AvatarURI func(hash string) string
	Sink      sources.Sink
	Log       zerolog.Logger
	BaseURL   string
	HTTP      *http.Client
}

// Account syncs one Google account's contacts.
type Account struct {
	opts Options
	log  zerolog.Logger
	kick chan struct{}
}

func New(opts Options) *Account {
	opts.Address = people.NormalizeEmail(opts.Address)
	if opts.AccountID == "" {
		opts.AccountID = AccountID(opts.Address)
	}
	if opts.BaseURL == "" {
		opts.BaseURL = DefaultBaseURL
	}
	if opts.HTTP == nil {
		opts.HTTP = &http.Client{Timeout: time.Minute}
	}
	return &Account{opts: opts, log: opts.Log.With().Str("source", Network).Str("account", opts.AccountID).Logger(),
		kick: make(chan struct{}, 1)}
}

// Kick asks for a sync now.
func (a *Account) Kick() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

func (a *Account) setState(ctx context.Context, state, msg string) {
	if a.opts.Sink != nil {
		a.opts.Sink.AccountState(ctx, a.opts.AccountID, state, msg)
	}
}

// Run syncs at start and every 30 minutes until ctx ends.
func (a *Account) Run(ctx context.Context) {
	for ctx.Err() == nil {
		wait := syncInterval
		a.setState(ctx, sources.StateBackfilling, "")
		n, err := a.Sync(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, google.ErrInvalidGrant):
			a.setState(ctx, sources.StateBadCreds, "Google rejected the sign-in; sign in again")
			a.log.Warn().Err(err).Msg("Google Contacts sign-in rejected")
		case err != nil:
			a.setState(ctx, sources.StateTransient, err.Error())
			a.log.Warn().Err(err).Msg("Google Contacts sync failed")
			wait = 5 * time.Minute
		default:
			a.setState(ctx, sources.StateConnected, "")
			a.log.Info().Int("changed", n).Msg("Google Contacts synced")
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-a.kick:
			t.Stop()
		case <-t.C:
		}
	}
}

type person struct {
	ResourceName string `json:"resourceName"`
	Metadata     struct {
		Deleted bool `json:"deleted"`
	} `json:"metadata"`
	Names []struct {
		DisplayName string `json:"displayName"`
		Metadata    struct {
			Primary bool `json:"primary"`
		} `json:"metadata"`
	} `json:"names"`
	EmailAddresses []struct {
		Value string `json:"value"`
	} `json:"emailAddresses"`
	PhoneNumbers []struct {
		Value         string `json:"value"`
		CanonicalForm string `json:"canonicalForm"`
	} `json:"phoneNumbers"`
	Photos []struct {
		URL      string `json:"url"`
		Default  bool   `json:"default"`
		Metadata struct {
			Primary bool `json:"primary"`
		} `json:"metadata"`
	} `json:"photos"`
}

type page struct {
	Connections   []person `json:"connections"`
	NextPageToken string   `json:"nextPageToken"`
	NextSyncToken string   `json:"nextSyncToken"`
}

var errExpiredToken = errors.New("sync token expired")

func (a *Account) get(ctx context.Context, q url.Values) (*page, error) {
	tok, err := a.opts.Tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.opts.BaseURL+"/v1/people/me/connections?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.opts.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusGone || (resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "EXPIRED_SYNC_TOKEN")):
		return nil, errExpiredToken
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, google.ErrInvalidGrant
	case resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("Google refused the contacts (HTTP 403); is the People API enabled in the Google Cloud project?")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("People API: HTTP %d", resp.StatusCode)
	}
	var p page
	if err = json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (a *Account) cardID(resourceName string) string { return a.opts.AccountID + "/" + resourceName }

// Sync reads all changes since the last sync (everything on the first one or after the sync token
// expired) and returns how many cards changed.
func (a *Account) Sync(ctx context.Context) (int, error) {
	st := a.opts.Store
	syncToken, err := st.SourceState(ctx, a.opts.AccountID, "sync_token")
	if err != nil {
		return 0, err
	}
	n, err := a.syncFrom(ctx, syncToken)
	if errors.Is(err, errExpiredToken) {
		a.log.Info().Msg("Contacts sync token expired; reading all contacts again")
		n, err = a.syncFrom(ctx, "")
	}
	if n > 0 {
		st.MarkThreadsDirty()
	}
	return n, err
}

func (a *Account) syncFrom(ctx context.Context, syncToken string) (int, error) {
	st := a.opts.Store
	full := syncToken == ""
	seen := map[string]bool{}
	changed := 0
	pageToken, next := "", ""
	for {
		q := url.Values{"personFields": {personFields}, "pageSize": {"1000"}, "requestSyncToken": {"true"}}
		if syncToken != "" {
			q.Set("syncToken", syncToken)
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		p, err := a.get(ctx, q)
		if err != nil {
			return changed, err
		}
		for i := range p.Connections {
			c := &p.Connections[i]
			if c.ResourceName == "" {
				continue
			}
			seen[a.cardID(c.ResourceName)] = true
			ch, err := a.apply(ctx, c)
			if err != nil {
				return changed, err
			}
			if ch {
				changed++
			}
		}
		if p.NextSyncToken != "" {
			next = p.NextSyncToken
		}
		if p.NextPageToken == "" {
			break
		}
		pageToken = p.NextPageToken
	}
	if full {
		// A card no longer returned was deleted while no sync token covered it.
		cards, err := st.IdentitiesWithPrefix(ctx, Network, a.opts.AccountID+"/")
		if err != nil {
			return changed, err
		}
		for _, card := range cards {
			if !seen[card.NativeID] {
				if err = a.deleteCard(ctx, card); err != nil {
					return changed, err
				}
				changed++
			}
		}
	}
	if next != "" {
		if err := st.SetSourceState(ctx, a.opts.AccountID, "sync_token", next); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

func (a *Account) deleteCard(ctx context.Context, card *store.Identity) error {
	st := a.opts.Store
	if err := st.DeleteIdentity(ctx, card.ID); err != nil {
		return err
	}
	resource := strings.TrimPrefix(card.NativeID, a.opts.AccountID+"/")
	return st.SetSourceState(ctx, a.opts.AccountID, "photo/"+resource, "")
}

// apply writes one contact as a card and reports whether anything changed.
func (a *Account) apply(ctx context.Context, c *person) (bool, error) {
	st := a.opts.Store
	native := a.cardID(c.ResourceName)
	if c.Metadata.Deleted {
		cards, err := st.IdentitiesWithPrefix(ctx, Network, native)
		if err != nil {
			return false, err
		}
		for _, card := range cards {
			if card.NativeID == native {
				return true, a.deleteCard(ctx, card)
			}
		}
		return false, nil
	}
	id, created, err := st.EnsureIdentity(ctx, Network, native, "")
	if err != nil {
		return false, err
	}
	cur, err := st.GetIdentity(ctx, id)
	if err != nil || cur == nil {
		return false, err
	}
	changed := created
	name := ""
	for _, n := range c.Names {
		if n.DisplayName != "" && (name == "" || n.Metadata.Primary) {
			name = n.DisplayName
		}
	}
	if name != cur.DisplayName {
		if err = st.SetIdentityName(ctx, id, name); err != nil {
			return false, err
		}
		changed = true
	}
	want := map[[2]string]bool{}
	for _, ph := range c.PhoneNumbers {
		v := ph.CanonicalForm
		if v == "" {
			v = ph.Value
		}
		if norm := people.NormalizePhone(v, ""); norm != "" {
			want[[2]string{"phone", norm}] = true
		}
	}
	for _, e := range c.EmailAddresses {
		if norm := people.NormalizeEmail(e.Value); norm != "" {
			want[[2]string{"email", norm}] = true
		}
	}
	have, err := st.IdentityKeys(ctx, id)
	if err != nil {
		return false, err
	}
	for _, k := range have {
		if !want[k] {
			if err = st.RemoveIdentityKey(ctx, id, k[0], k[1]); err != nil {
				return false, err
			}
			changed = true
		}
		delete(want, k)
	}
	for k := range want {
		if err = st.AddIdentityKey(ctx, id, k[0], k[1]); err != nil {
			return false, err
		}
		changed = true
	}
	photoChanged, err := a.applyPhoto(ctx, c, id, cur.Avatar)
	if err != nil {
		a.log.Warn().Err(err).Msg("Failed to fetch a contact photo")
	}
	return changed || photoChanged, nil
}

// applyPhoto keeps the card's photo as a blob, downloading it only when its URL changed.
func (a *Account) applyPhoto(ctx context.Context, c *person, id int64, curAvatar string) (bool, error) {
	st := a.opts.Store
	photoURL := ""
	for _, ph := range c.Photos {
		if !ph.Default && ph.URL != "" && (photoURL == "" || ph.Metadata.Primary) {
			photoURL = ph.URL
		}
	}
	key := "photo/" + c.ResourceName
	if photoURL == "" {
		if curAvatar == "" {
			return false, nil
		}
		_ = st.SetSourceState(ctx, a.opts.AccountID, key, "")
		return true, st.SetIdentityAvatar(ctx, id, "")
	}
	prev, err := st.SourceState(ctx, a.opts.AccountID, key)
	if err != nil {
		return false, err
	}
	if prev == photoURL && curAvatar != "" {
		return false, nil
	}
	if a.opts.Blobs == nil || a.opts.AvatarURI == nil {
		return false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, photoURL, nil)
	if err != nil {
		return false, err
	}
	resp, err := a.opts.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("photo: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPhotoBytes))
	if err != nil {
		return false, err
	}
	hash, err := a.opts.Blobs.Put(data)
	if err != nil {
		return false, err
	}
	if err = st.SetIdentityAvatar(ctx, id, a.opts.AvatarURI(hash)); err != nil {
		return false, err
	}
	return true, st.SetSourceState(ctx, a.opts.AccountID, key, photoURL)
}
