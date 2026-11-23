// Package gmail is the Gmail native source (email.md): IMAP with Gmail's extensions for sync and
// push, SMTP for replies. Each X-GM-THRID is one email_thread conversation and each message one
// email item.
package gmail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/rs/zerolog"

	"most/core/people"
	"most/core/sources"
	"most/core/store"
)

const (
	Network         = "gmail"
	DefaultIMAPAddr = "imap.gmail.com:993"
	DefaultSMTPAddr = "smtp.gmail.com:465"

	// initialMessages is how many of the newest All Mail messages a new account fetches.
	initialMessages = 200
	// flagWindow is how far back flags and labels are refreshed at each full sync.
	flagWindow = 30 * 24 * time.Hour
	// Messages above largeMessage are fetched as their header and the first partialBytes of their body.
	largeMessage = 2 << 20
	partialBytes = 256 << 10
	bodyBatch    = 20
	idleRestart  = 9 * time.Minute
	fullRefresh  = 15 * time.Minute
)

// AccountID is the most account ID of a Gmail address.
func AccountID(address string) string {
	return Network + ":" + people.NormalizeEmail(address)
}

// Options configures one Gmail account.
type Options struct {
	AccountID string
	Address   string
	Auth      Auth
	Store     *store.Store
	Blobs     sources.BlobStore
	Sink      sources.Sink
	Log       zerolog.Logger

	// IMAPAddr and SMTPAddr default to Gmail's servers. Plain turns TLS off, for tests against
	// local fake servers only.
	IMAPAddr string
	SMTPAddr string
	Plain    bool
}

// Account syncs one Gmail account and sends its replies.
type Account struct {
	opts Options
	log  zerolog.Logger
	kick chan struct{}

	mu          sync.Mutex
	uidValidity uint32
	pendingSeen []uint32
	newMail     bool
	flagSeqs    []uint32
	lastState   string

	// synced, when set, is called after each sync pass (tests).
	synced func()
}

func New(opts Options) *Account {
	if opts.IMAPAddr == "" {
		opts.IMAPAddr = DefaultIMAPAddr
	}
	if opts.SMTPAddr == "" {
		opts.SMTPAddr = DefaultSMTPAddr
	}
	opts.Address = people.NormalizeEmail(opts.Address)
	if opts.AccountID == "" {
		opts.AccountID = AccountID(opts.Address)
	}
	return &Account{
		opts: opts,
		log:  opts.Log.With().Str("source", Network).Str("account", opts.AccountID).Logger(),
		kick: make(chan struct{}, 1),
	}
}

func (a *Account) ID() string      { return a.opts.AccountID }
func (a *Account) Address() string { return a.opts.Address }

// Kick wakes the account from IDLE to run pending work (flag changes) and sync.
func (a *Account) Kick() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

func dialIMAP(addr string, plain bool) (*client.Client, error) {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: time.Minute}
	if plain {
		return client.DialWithDialer(d, addr)
	}
	host, _, _ := net.SplitHostPort(addr)
	return client.DialWithDialerTLS(d, addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
}

// Verify checks an address and credential against IMAP without saving anything. A rejected login
// returns ErrBadCredentials.
func Verify(opts Options) error {
	if opts.IMAPAddr == "" {
		opts.IMAPAddr = DefaultIMAPAddr
	}
	c, err := dialIMAP(opts.IMAPAddr, opts.Plain)
	if err != nil {
		return fmt.Errorf("could not reach Gmail: %w", err)
	}
	defer func() { _ = c.Logout() }()
	c.Timeout = time.Minute
	if err = opts.Auth.LoginIMAP(c); err != nil {
		if isNetworkError(err) {
			return fmt.Errorf("could not reach Gmail: %w", err)
		}
		return fmt.Errorf("%w: %v", ErrBadCredentials, err)
	}
	return nil
}

func (a *Account) setState(ctx context.Context, state, msg string) {
	a.mu.Lock()
	same := a.lastState == state+"\x00"+msg
	a.lastState = state + "\x00" + msg
	a.mu.Unlock()
	if same {
		return
	}
	if a.opts.Sink != nil {
		a.opts.Sink.AccountState(ctx, a.opts.AccountID, state, msg)
	}
}

// Run keeps the account connected until ctx ends, reconnecting with backoff.
func (a *Account) Run(ctx context.Context) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		a.setState(ctx, sources.StateConnecting, "")
		start := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 2*time.Minute {
			backoff = 5 * time.Second
		}
		wait := backoff
		if errors.Is(err, ErrBadCredentials) {
			// Google locks out logins that keep failing: wait long, or for a new login.
			a.setState(ctx, sources.StateBadCreds, "Gmail rejected the app password; log in again")
			a.log.Warn().Err(err).Msg("Gmail login rejected")
			wait = 30 * time.Minute
		} else {
			msg := "connection lost"
			if err != nil {
				msg = err.Error()
			}
			a.setState(ctx, sources.StateTransient, msg)
			a.log.Warn().Err(err).Dur("retry_in", wait).Msg("Gmail connection lost")
			backoff = min(backoff*2, 5*time.Minute)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// session is one IMAP connection: login, select All Mail, sync, then IDLE until something changes.
func (a *Account) session(ctx context.Context) error {
	c, err := dialIMAP(a.opts.IMAPAddr, a.opts.Plain)
	if err != nil {
		return err
	}
	// The client must never block on unilateral updates, so they are drained here and only
	// recorded as work to do.
	updates := make(chan client.Update, 256)
	c.Updates = updates
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case u := <-updates:
				a.mu.Lock()
				switch u := u.(type) {
				case *client.MailboxUpdate:
					a.newMail = true
				case *client.MessageUpdate:
					if u.Message != nil && u.Message.SeqNum > 0 {
						a.flagSeqs = append(a.flagSeqs, u.Message.SeqNum)
					}
				case *client.ExpungeUpdate:
					a.newMail = true
				}
				a.mu.Unlock()
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}()
	logoutDone := make(chan struct{})
	defer func() {
		go func() { _ = c.Logout(); close(logoutDone) }()
		select {
		case <-logoutDone:
		case <-time.After(5 * time.Second):
			_ = c.Terminate()
		}
	}()
	// Commands time out so a dead connection is noticed; IDLE restarts well within this.
	c.Timeout = idleRestart + time.Minute

	if err = a.opts.Auth.LoginIMAP(c); err != nil {
		if isNetworkError(err) {
			return err
		}
		return fmt.Errorf("%w: %v", ErrBadCredentials, err)
	}
	mailbox, err := findAllMail(c)
	if err != nil {
		return err
	}
	if _, err = c.Select(mailbox, false); err != nil {
		return fmt.Errorf("select %s: %w", mailbox, err)
	}
	a.log.Info().Str("mailbox", mailbox).Msg("Gmail connected")
	lastFull := time.Time{}
	for {
		// Flag changes arrive during IDLE; label changes (archiving elsewhere) do not, so recent
		// messages are refreshed on connect and every fullRefresh.
		full := time.Since(lastFull) > fullRefresh
		if err = a.sync(ctx, c, full); err != nil {
			return err
		}
		if full {
			lastFull = time.Now()
		}
		a.setState(ctx, sources.StateConnected, "")
		if a.synced != nil {
			a.synced()
		}
		if err = a.flushSeen(c); err != nil {
			return err
		}
		if err = a.idle(ctx, c, wake); err != nil {
			return err
		}
	}
}

// findAllMail returns the mailbox with the \All special-use attribute ("[Gmail]/All Mail" in English
// accounts), falling back to INBOX.
func findAllMail(c *client.Client) (string, error) {
	ch := make(chan *imap.MailboxInfo, 64)
	errc := make(chan error, 1)
	go func() { errc <- c.List("", "*", ch) }()
	found := ""
	for m := range ch {
		for _, attr := range m.Attributes {
			if strings.EqualFold(attr, `\All`) && found == "" {
				found = m.Name
			}
		}
	}
	if err := <-errc; err != nil {
		return "", fmt.Errorf("list mailboxes: %w", err)
	}
	if found == "" {
		return "INBOX", nil
	}
	return found, nil
}

func (a *Account) idle(ctx context.Context, c *client.Client, wake <-chan struct{}) error {
	a.mu.Lock()
	pending := a.newMail || len(a.flagSeqs) > 0 || len(a.pendingSeen) > 0
	a.mu.Unlock()
	if pending {
		return nil
	}
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- c.Idle(stop, &client.IdleOptions{LogoutTimeout: idleRestart}) }()
	select {
	case <-ctx.Done():
		close(stop)
		<-done
		return ctx.Err()
	case err := <-done:
		if err == nil {
			err = errors.New("idle ended")
		}
		return err
	case <-wake:
	case <-a.kick:
	}
	// Let a burst of updates (a new thread, a flag change on several messages) land first.
	t := time.NewTimer(300 * time.Millisecond)
	select {
	case <-ctx.Done():
	case <-t.C:
	}
	close(stop)
	if err := <-done; err != nil {
		return err
	}
	return ctx.Err()
}

func (a *Account) flushSeen(c *client.Client) error {
	a.mu.Lock()
	uids := a.pendingSeen
	a.pendingSeen = nil
	a.mu.Unlock()
	if len(uids) == 0 {
		return nil
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	err := c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.SeenFlag}, nil)
	if err != nil {
		a.mu.Lock()
		a.pendingSeen = append(uids, a.pendingSeen...)
		a.mu.Unlock()
		return fmt.Errorf("set \\Seen: %w", err)
	}
	a.log.Debug().Int("messages", len(uids)).Msg("Marked messages seen on Gmail")
	return nil
}
