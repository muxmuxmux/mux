package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/people"
	"most/core/secrets"
	"most/core/sources"
	"most/core/sources/gcontacts"
	"most/core/sources/gmail"
	"most/core/sources/google"
	"most/core/store"
)

// Google sign-in (email.md, OAuth; contacts.md): the user's own Desktop-app OAuth client, PKCE with a
// loopback redirect, one refresh token per Google account shared by its Gmail and Contacts accounts.

const googleClientKey = "google/oauth_client"

func googleRefreshKey(address string) string { return "google/" + address + "/refresh_token" }

// testGoogle, when set by a test before New, replaces Google's endpoints.
var testGoogle struct {
	endpoints google.Endpoints
	peopleURL string
}

func (c *Core) googleEndpoints() google.Endpoints {
	if testGoogle.endpoints.Token != "" {
		return testGoogle.endpoints
	}
	return google.DefaultEndpoints
}

func (c *Core) googleClient() (google.Client, bool) {
	raw, err := c.secrets.Get(googleClientKey)
	if err != nil {
		return google.Client{}, false
	}
	var cl google.Client
	if json.Unmarshal([]byte(raw), &cl) != nil || cl.ID == "" {
		return google.Client{}, false
	}
	return cl, true
}

// googleTokens returns the shared token source of a Google account, or an error when it never signed
// in with OAuth.
func (c *Core) googleTokens(address string) (*google.TokenSource, error) {
	c.mu.Lock()
	ts := c.googleTS[address]
	c.mu.Unlock()
	if ts != nil {
		return ts, nil
	}
	cl, ok := c.googleClient()
	if !ok {
		return nil, errors.New("no Google OAuth client saved; sign in with Google again")
	}
	refresh, err := c.secrets.Get(googleRefreshKey(address))
	if err != nil {
		return nil, errors.New("no Google sign-in saved; sign in with Google again")
	}
	ts = &google.TokenSource{Endpoints: c.googleEndpoints(), Client: cl, RefreshToken: refresh}
	c.mu.Lock()
	if cur := c.googleTS[address]; cur != nil {
		ts = cur
	} else {
		c.googleTS[address] = ts
	}
	c.mu.Unlock()
	return ts, nil
}

// gmailAuth picks how a stored Gmail account logs in.
func (c *Core) gmailAuth(acc *store.Account) (gmail.Auth, error) {
	method, err := c.Store.SourceState(c.ctx, acc.ID, "auth")
	if err != nil {
		return nil, err
	}
	if method == "oauth" {
		ts, err := c.googleTokens(acc.LoginID)
		if err != nil {
			return nil, err
		}
		return gmail.OAuth{Username: acc.LoginID, Tokens: ts}, nil
	}
	pass, err := c.secrets.Get(gmailSecretKey(acc.ID))
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return nil, errors.New("no saved app password; log in again")
		}
		return nil, err
	}
	return gmail.AppPassword{Username: acc.LoginID, Password: pass}, nil
}

type contactsHandle struct {
	acc    *gcontacts.Account
	cancel context.CancelFunc
	done   chan struct{}
}

func (c *Core) startContacts(accountID, address string) error {
	ts, err := c.googleTokens(address)
	if err != nil {
		return err
	}
	c.mu.Lock()
	old := c.contacts[accountID]
	delete(c.contacts, accountID)
	c.mu.Unlock()
	if old != nil {
		old.cancel()
		<-old.done
	}
	ctx, cancel := context.WithCancel(c.ctx)
	h := &contactsHandle{cancel: cancel, done: make(chan struct{}), acc: gcontacts.New(gcontacts.Options{
		AccountID: accountID, Address: address, Tokens: ts, Store: c.Store, Blobs: c.blobs,
		AvatarURI: func(hash string) string { return string(c.blobs.URI(hash)) },
		Sink:      (*sink)(c), Log: c.log, BaseURL: testGoogle.peopleURL,
	})}
	c.mu.Lock()
	c.contacts[accountID] = h
	c.mu.Unlock()
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		defer close(h.done)
		h.acc.Run(ctx)
	}()
	return nil
}

func (c *Core) startContactsAccounts() {
	accounts, err := c.Store.ListAccountsByNetwork(c.ctx, gcontacts.Network)
	if err != nil {
		c.log.Err(err).Msg("Failed to list Google Contacts accounts")
		return
	}
	for _, acc := range accounts {
		if err = c.startContacts(acc.ID, acc.LoginID); err != nil {
			(*sink)(c).AccountState(c.ctx, acc.ID, sources.StateBadCreds, err.Error())
		}
	}
}

func gcontactsNetworkInfo() *NetworkInfo {
	return &NetworkInfo{
		ID: gcontacts.Network, DisplayName: "Google Contacts", Running: true, State: "RUNNING",
		Flows: []LoginFlow{{ID: "oauth", Name: "Sign in with Google", Recommended: true, Reason: "The only way to read Google Contacts",
			Description: "Reads your Google contacts so their phones and emails link people across networks. Needs your own Google OAuth client."}},
	}
}

// googleSetupInstructions tell the user how to create the OAuth client most needs (safety.md: most
// never creates cloud resources).
const googleSetupInstructions = `most signs in to Google with an OAuth client that you create in your own Google Cloud project. You do this once; later Google sign-ins reuse it.

1. Open console.cloud.google.com, sign in, and create a project (for example "most").
2. In "APIs & Services" → "Library", enable the Gmail API and the People API.
3. Open "Google Auth Platform" (the OAuth consent screen). Choose "Get started", give the app a name and your email, choose audience "External", and finish.
4. Under "Audience", choose "Publish app" so the status is "In production". The app stays unverified; Google shows a one-time warning, which you accept with "Advanced" → "Go to most (unsafe)". (In "Testing", sign-ins expire after 7 days.)
5. Under "Data access", add the scopes https://mail.google.com/, .../auth/contacts.readonly, openid and email.
6. Under "Clients", choose "Create client", application type "Desktop app", any name, then "Create".
7. Copy the client ID and the client secret into the fields below. They stay on this device.

For a Google Workspace domain you administer: in the Admin console, Security → API controls → App access control, mark this client as Trusted.`

// googleLogin is Google sign-in as generic login steps (login-and-health.md): the OAuth client, then a
// wait step whose data is the consent page URL, which the app opens in the system browser.
type googleLogin struct {
	c       *Core
	feature string // gmail.Network or gcontacts.Network
	client  google.Client
	pkce    google.PKCE
	loop    *google.Loopback
}

func (l *googleLogin) clientStep(problem string) *bridgev2.LoginStep {
	instructions := googleSetupInstructions
	if problem != "" {
		instructions = problem + "\n\n" + instructions
	}
	saved, ok := l.c.googleClient()
	secretField := bridgev2.LoginInputDataField{Type: bridgev2.LoginInputFieldTypePassword, ID: "client_secret", Name: "Client secret"}
	if ok {
		instructions = "Your saved OAuth client is filled in; continue to sign in.\n\n" + instructions
		secretField.Optional = true
		secretField.Description = "Leave empty to keep the saved secret"
	}
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeUserInput, StepID: "most.google.client", Instructions: instructions,
		UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{
			{Type: bridgev2.LoginInputFieldTypeToken, ID: "client_id", Name: "Client ID", DefaultValue: saved.ID,
				Description: "Ends in .apps.googleusercontent.com"},
			secretField,
		}},
	}
}

func (l *googleLogin) scopes() []string {
	if l.feature == gcontacts.Network {
		return []string{google.ScopeContacts, google.ScopeOpenID, google.ScopeEmail}
	}
	return []string{google.ScopeMail, google.ScopeOpenID, google.ScopeEmail}
}

func (l *googleLogin) Start(context.Context) (*bridgev2.LoginStep, error) {
	return l.clientStep(""), nil
}

func (l *googleLogin) Cancel() {
	if l.loop != nil {
		l.loop.Close()
	}
}

func (l *googleLogin) SubmitUserInput(ctx context.Context, input map[string]string) (*bridgev2.LoginStep, error) {
	c := l.c
	id := strings.TrimSpace(input["client_id"])
	secret := strings.TrimSpace(input["client_secret"])
	if saved, ok := c.googleClient(); ok && secret == "" && saved.ID == id {
		secret = saved.Secret
	}
	if !strings.HasSuffix(id, ".apps.googleusercontent.com") {
		return l.clientStep("That client ID does not look right: it ends in .apps.googleusercontent.com."), nil
	}
	if secret == "" {
		return l.clientStep("Enter the client secret shown next to the client ID."), nil
	}
	l.client = google.Client{ID: id, Secret: secret}
	raw, _ := json.Marshal(l.client)
	if err := c.secrets.Put(googleClientKey, string(raw)); err != nil {
		return nil, fmt.Errorf("save the OAuth client: %w", err)
	}
	state := google.NewPKCE().Verifier[:24]
	l.pkce = google.NewPKCE()
	if l.loop != nil {
		l.loop.Close()
	}
	loop, err := google.ListenLoopback(state)
	if err != nil {
		return nil, err
	}
	l.loop = loop
	authURL := google.AuthURL(c.googleEndpoints(), l.client, loop.RedirectURI, state, l.pkce, l.scopes(), "")
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeDisplayAndWait, StepID: "most.google.consent",
		Instructions: "Open Google sign-in, choose your account and allow access. Google warns that the app is unverified: it is your own client, so choose \"Advanced\" and continue. Then come back here.",
		DisplayAndWaitParams: &bridgev2.LoginDisplayAndWaitParams{
			Type: bridgev2.LoginDisplayTypeNothing, Data: authURL,
		},
	}, nil
}

func (l *googleLogin) Wait(ctx context.Context) (*bridgev2.LoginStep, error) {
	c := l.c
	if l.loop == nil {
		return nil, errors.New("the sign-in has not started")
	}
	code, err := l.loop.Wait(ctx)
	l.loop.Close()
	if err != nil {
		return nil, err
	}
	tok, err := google.Exchange(ctx, c.googleEndpoints(), l.client, code, l.loop.RedirectURI, l.pkce)
	if err != nil {
		return nil, err
	}
	raw, err := google.EmailFromIDToken(tok.IDToken)
	if err != nil {
		return nil, err
	}
	address := people.NormalizeEmail(raw)
	if tok.RefreshToken == "" {
		return nil, errors.New("google did not return a refresh token; remove most at myaccount.google.com/permissions and sign in again")
	}
	if want := l.scopes()[0]; !strings.Contains(" "+tok.Scope+" ", " "+want+" ") {
		return nil, fmt.Errorf("google did not grant %s; sign in again and allow it", want)
	}
	if err = c.secrets.Put(googleRefreshKey(address), tok.RefreshToken); err != nil {
		return nil, fmt.Errorf("save the sign-in: %w", err)
	}
	c.mu.Lock()
	ts := c.googleTS[address]
	c.mu.Unlock()
	if ts != nil {
		ts.SetRefreshToken(tok.RefreshToken, l.client)
	}
	var accountID string
	switch l.feature {
	case gcontacts.Network:
		accountID = gcontacts.AccountID(address)
		if err = c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Kind: "contacts", Network: gcontacts.Network, LoginID: address, RemoteName: address}); err != nil {
			return nil, err
		}
		if err = c.startContacts(accountID, address); err != nil {
			return nil, err
		}
	default:
		accountID = gmail.AccountID(address)
		if err = c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Kind: "email", Network: gmail.Network, LoginID: address, RemoteName: address}); err != nil {
			return nil, err
		}
		if err = c.Store.SetSourceState(c.ctx, accountID, "auth", "oauth"); err != nil {
			return nil, err
		}
		tokens, err := c.googleTokens(address)
		if err != nil {
			return nil, err
		}
		c.startGmail(accountID, address, gmail.OAuth{Username: address, Tokens: tokens})
	}
	c.publishAccount(accountID)
	c.log.Info().Str("account", accountID).Msg("Google sign-in completed")
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeComplete, StepID: "most.google.complete", Instructions: "Signed in to Google.",
		CompleteParams: &bridgev2.LoginCompleteParams{UserLoginID: networkid.UserLoginID(address)},
	}, nil
}
