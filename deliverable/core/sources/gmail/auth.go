package gmail

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-sasl"

	"most/core/sources/google"
)

// Auth logs an account in to IMAP and SMTP (email.md, Login).
type Auth interface {
	LoginIMAP(c *client.Client) error
	SMTP() (sasl.Client, error)
}

// AppPassword logs in with the address and a Google app password.
type AppPassword struct {
	Username string
	Password string
}

// CleanAppPassword removes the spaces Google shows between the four groups of an app password.
func CleanAppPassword(p string) string {
	return strings.Join(strings.Fields(p), "")
}

func (a AppPassword) LoginIMAP(c *client.Client) error {
	return c.Login(a.Username, a.Password)
}

func (a AppPassword) SMTP() (sasl.Client, error) {
	return sasl.NewPlainClient("", a.Username, a.Password), nil
}

// ErrBadCredentials marks a login the server rejected; retrying soon will not help.
var ErrBadCredentials = errors.New("gmail rejected the login")

// isNetworkError tells a dropped or unreachable connection apart from a server's NO to a login.
func isNetworkError(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "connection closed") || strings.Contains(s, "connection reset") || strings.Contains(s, "broken pipe")
}

// TokenProvider hands out OAuth access tokens (google.TokenSource).
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
}

// OAuth logs in with XOAUTH2 and an access token from the account's Google grant (email.md, OAuth).
type OAuth struct {
	Username string
	Tokens   TokenProvider
}

func (o OAuth) token() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return o.Tokens.Token(ctx)
}

func (o OAuth) LoginIMAP(c *client.Client) error {
	tok, err := o.token()
	if err != nil {
		return err
	}
	return c.Authenticate(&google.XOAuth2{Username: o.Username, Token: tok})
}

func (o OAuth) SMTP() (sasl.Client, error) {
	tok, err := o.token()
	if err != nil {
		return nil, err
	}
	return &google.XOAuth2{Username: o.Username, Token: tok}, nil
}
