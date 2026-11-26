package gmail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/emersion/go-imap"
)

// FetchPart downloads one MIME part of a stored message over IMAP (email.md, Attachments), on a
// connection of its own so the IDLE connection is not disturbed, and writes its decoded content to w,
// up to limit bytes.
func (a *Account) FetchPart(ctx context.Context, uid, validity uint32, part string, w io.Writer, limit int64) error {
	if a.opts.Provider.Network == POP3Network {
		return errors.New("this attachment is not in the locally cached POP3 message")
	}
	if uid == 0 {
		return errors.New("this email is not on the server yet")
	}
	c, err := dialAccountIMAP(ctx, a.opts)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", a.opts.Provider.Name, err)
	}
	defer func() { _ = c.Logout() }()
	c.Timeout = 5 * time.Minute
	stop := context.AfterFunc(ctx, func() { _ = c.Terminate() })
	defer stop()
	if err = a.opts.Auth.LoginIMAP(c); err != nil {
		return fmt.Errorf("gmail login: %w", err)
	}
	boxes, err := a.listMailboxes(c)
	if err != nil {
		return err
	}
	mb, err := c.Select(boxes.all, true)
	if err != nil {
		return fmt.Errorf("select %s: %w", boxes.all, err)
	}
	if validity != 0 && mb.UidValidity != validity {
		return errors.New("the mailbox was renumbered; try again after the next sync")
	}
	mimeSec := &imap.BodySectionName{BodyPartName: imap.BodyPartName{Specifier: imap.MIMESpecifier, Path: partPath(part)}, Peek: true}
	bodySec := &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: partPath(part)}, Peek: true}
	set := new(imap.SeqSet)
	set.AddNum(uid)
	ch := make(chan *imap.Message, 1)
	errc := make(chan error, 1)
	go func() {
		errc <- c.UidFetch(set, []imap.FetchItem{imap.FetchUid, mimeSec.FetchItem(), bodySec.FetchItem()}, ch)
	}()
	var decodeErr error
	found := false
	for msg := range ch {
		if found {
			continue
		}
		found = true
		var header []byte
		if lit := msg.GetBody(mimeSec); lit != nil {
			header, _ = io.ReadAll(lit)
		}
		body := msg.GetBody(bodySec)
		if body == nil {
			decodeErr = fmt.Errorf("gmail returned no part %s", part)
			continue
		}
		decodeErr = DecodePart(header, body, w, limit)
	}
	if err = <-errc; err != nil {
		return fmt.Errorf("fetch part %s: %w", part, err)
	}
	if !found {
		return fmt.Errorf("the email is no longer on %s", a.opts.Provider.Name)
	}
	return decodeErr
}

func partPath(part string) []int {
	var out []int
	for _, s := range bytes.Split([]byte(part), []byte(".")) {
		n := 0
		for _, c := range s {
			if c < '0' || c > '9' {
				return []int{1}
			}
			n = n*10 + int(c-'0')
		}
		out = append(out, n)
	}
	return out
}
