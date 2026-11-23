// Package google holds the Google OAuth sign-in shared by the Gmail and Google Contacts sources
// (email.md, OAuth): the authorization-code flow with PKCE and a loopback redirect, token refresh,
// and the XOAUTH2 SASL mechanism.
package google

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Scopes (email.md, contacts.md).
const (
	ScopeMail     = "https://mail.google.com/"
	ScopeContacts = "https://www.googleapis.com/auth/contacts.readonly"
	ScopeOpenID   = "openid"
	ScopeEmail    = "email"
)

// Endpoints are Google's OAuth endpoints; tests replace them with local fakes.
type Endpoints struct {
	Auth  string
	Token string
}

var DefaultEndpoints = Endpoints{
	Auth:  "https://accounts.google.com/o/oauth2/v2/auth",
	Token: "https://oauth2.googleapis.com/token",
}

// Client is the user's own OAuth client (type Desktop app).
type Client struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}

// ErrInvalidGrant means Google no longer accepts the refresh token: the user must sign in again.
var ErrInvalidGrant = errors.New("google rejected the sign-in; sign in again")

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// PKCE is one code verifier and its S256 challenge.
type PKCE struct {
	Verifier  string
	Challenge string
}

func NewPKCE() PKCE {
	v := randomString(48)
	sum := sha256.Sum256([]byte(v))
	return PKCE{Verifier: v, Challenge: base64.RawURLEncoding.EncodeToString(sum[:])}
}

// AuthURL is the consent page for scopes, asking for a refresh token and keeping earlier grants.
func AuthURL(ep Endpoints, c Client, redirect, state string, pkce PKCE, scopes []string, loginHint string) string {
	q := url.Values{
		"client_id":              {c.ID},
		"redirect_uri":           {redirect},
		"response_type":          {"code"},
		"scope":                  {strings.Join(scopes, " ")},
		"state":                  {state},
		"code_challenge":         {pkce.Challenge},
		"code_challenge_method":  {"S256"},
		"access_type":            {"offline"},
		"prompt":                 {"consent"},
		"include_granted_scopes": {"true"},
	}
	if loginHint != "" {
		q.Set("login_hint", loginHint)
	}
	return ep.Auth + "?" + q.Encode()
}

// Token is the token endpoint's answer.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	IDToken      string    `json:"id_token"`
	Scope        string    `json:"scope"`
	ExpiresIn    int       `json:"expires_in"`
	Expiry       time.Time `json:"-"`
}

func postToken(ctx context.Context, ep Endpoints, form url.Values) (*Token, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach Google: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error == "invalid_grant" {
			return nil, ErrInvalidGrant
		}
		return nil, fmt.Errorf("google token endpoint: %s %s (HTTP %d)", e.Error, e.Description, resp.StatusCode)
	}
	var t Token
	if err = json.Unmarshal(body, &t); err != nil {
		return nil, err
	}
	if t.AccessToken == "" {
		return nil, errors.New("google returned no access token")
	}
	t.Expiry = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	return &t, nil
}

// Exchange trades an authorization code for tokens.
func Exchange(ctx context.Context, ep Endpoints, c Client, code, redirect string, pkce PKCE) (*Token, error) {
	return postToken(ctx, ep, url.Values{
		"client_id": {c.ID}, "client_secret": {c.Secret}, "code": {code}, "code_verifier": {pkce.Verifier},
		"grant_type": {"authorization_code"}, "redirect_uri": {redirect},
	})
}

// Refresh gets a new access token.
func Refresh(ctx context.Context, ep Endpoints, c Client, refreshToken string) (*Token, error) {
	return postToken(ctx, ep, url.Values{
		"client_id": {c.ID}, "client_secret": {c.Secret}, "refresh_token": {refreshToken}, "grant_type": {"refresh_token"},
	})
}

// EmailFromIDToken reads the address from an ID token that came straight from the token endpoint
// over TLS, so its signature needs no check here.
func EmailFromIDToken(idToken string) (string, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return "", errors.New("google returned no ID token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", err
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err = json.Unmarshal(raw, &claims); err != nil {
		return "", err
	}
	if claims.Email == "" {
		return "", errors.New("the ID token has no address")
	}
	return claims.Email, nil
}

// TokenSource hands out access tokens for one Google account, refreshing them when needed.
type TokenSource struct {
	Endpoints    Endpoints
	Client       Client
	RefreshToken string

	mu  sync.Mutex
	tok *Token
}

func (ts *TokenSource) Token(ctx context.Context) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.tok != nil && time.Until(ts.tok.Expiry) > 2*time.Minute {
		return ts.tok.AccessToken, nil
	}
	t, err := Refresh(ctx, ts.Endpoints, ts.Client, ts.RefreshToken)
	if err != nil {
		return "", err
	}
	ts.tok = t
	return t.AccessToken, nil
}

// Loopback receives the redirect of one sign-in on 127.0.0.1.
type Loopback struct {
	RedirectURI string
	state       string
	ln          net.Listener
	srv         *http.Server
	result      chan loopbackResult
	once        sync.Once
}

type loopbackResult struct {
	code string
	err  error
}

// ListenLoopback starts the listener for a sign-in with the given state.
func ListenLoopback(state string) (*Loopback, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	l := &Loopback{RedirectURI: fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port), state: state, ln: ln,
		result: make(chan loopbackResult, 1)}
	l.srv = &http.Server{Handler: http.HandlerFunc(l.handle), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = l.srv.Serve(ln) }()
	return l, nil
}

func (l *Loopback) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	var res loopbackResult
	switch {
	case q.Get("state") != l.state:
		http.Error(w, "This sign-in link does not belong to the current sign-in.", http.StatusBadRequest)
		return
	case q.Get("error") != "":
		res.err = fmt.Errorf("google sign-in was not completed: %s", q.Get("error"))
	case q.Get("code") == "":
		http.Error(w, "No code in the redirect.", http.StatusBadRequest)
		return
	default:
		res.code = q.Get("code")
	}
	msg := "Signed in. You can close this page and return to most."
	if res.err != nil {
		msg = "Sign-in was not completed: " + q.Get("error") + ". Return to most to try again."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, "<!doctype html><meta name=viewport content='width=device-width'><title>most</title><p style='font:18px sans-serif;margin:2em'>%s</p>", html.EscapeString(msg))
	l.once.Do(func() { l.result <- res })
}

// Wait returns the authorization code, or an error when the user declined or ctx ended.
func (l *Loopback) Wait(ctx context.Context) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-l.result:
		return r.code, r.err
	}
}

func (l *Loopback) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = l.srv.Shutdown(ctx)
}

// XOAuth2 is the XOAUTH2 SASL mechanism Gmail's IMAP and SMTP take.
type XOAuth2 struct {
	Username, Token string
}

func (x *XOAuth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.Username + "\x01auth=Bearer " + x.Token + "\x01\x01"), nil
}

// Next answers the error challenge with an empty response, after which the server fails the login.
func (x *XOAuth2) Next([]byte) ([]byte, error) { return []byte{}, nil }

// SetRefreshToken replaces the refresh token after a new sign-in and drops the cached access token.
func (ts *TokenSource) SetRefreshToken(refreshToken string, client Client) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.RefreshToken, ts.Client, ts.tok = refreshToken, client, nil
}
