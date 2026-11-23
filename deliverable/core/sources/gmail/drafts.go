package gmail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
)

// Gmail drafts (email.md, Drafts): read and written on a connection of their own, so the IDLE
// connection is not disturbed. Drafts are text only.

// Draft is one message in Gmail's Drafts mailbox.
type Draft struct {
	UID        uint32
	ThrID      string
	MessageID  string
	InReplyTo  string
	References []string
	To, Cc     []Address
	Subject    string
	Text       string
	Date       time.Time
}

// DraftOut is a draft to save: a reply in a thread (InReplyTo set) or a new email.
type DraftOut struct {
	To, Cc     []Address
	Subject    string
	InReplyTo  string
	References []string
	Text       string
}

// draftSession opens a connection with the Drafts mailbox selected.
func (a *Account) draftSession(ctx context.Context) (*client.Client, mailboxes, *imap.MailboxStatus, func(), error) {
	c, err := dialIMAP(a.opts.IMAPAddr, a.opts.Plain)
	if err != nil {
		return nil, mailboxes{}, nil, nil, fmt.Errorf("could not reach Gmail: %w", err)
	}
	c.Timeout = 2 * time.Minute
	stop := context.AfterFunc(ctx, func() { _ = c.Terminate() })
	closeFn := func() { stop(); _ = c.Logout() }
	if err = a.opts.Auth.LoginIMAP(c); err != nil {
		closeFn()
		return nil, mailboxes{}, nil, nil, fmt.Errorf("gmail login: %w", err)
	}
	boxes, err := listMailboxes(c)
	if err != nil {
		closeFn()
		return nil, boxes, nil, nil, err
	}
	if boxes.drafts == "" {
		closeFn()
		return nil, boxes, nil, nil, errors.New("this Gmail account has no Drafts mailbox")
	}
	mb, err := c.Select(boxes.drafts, false)
	if err != nil {
		closeFn()
		return nil, boxes, nil, nil, fmt.Errorf("select %s: %w", boxes.drafts, err)
	}
	return c, boxes, mb, closeFn, nil
}

// ListDrafts reads every draft, with the Drafts mailbox's UIDVALIDITY.
func (a *Account) ListDrafts(ctx context.Context) ([]Draft, uint32, error) {
	c, _, mb, closeFn, err := a.draftSession(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer closeFn()
	if mb.Messages == 0 {
		return nil, mb.UidValidity, nil
	}
	set := new(imap.SeqSet)
	set.AddRange(1, mb.Messages)
	whole := &imap.BodySectionName{Peek: true}
	ch := make(chan *imap.Message, 32)
	errc := make(chan error, 1)
	go func() {
		errc <- c.Fetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchInternalDate, "X-GM-THRID", whole.FetchItem()}, ch)
	}()
	var out []Draft
	for m := range ch {
		lit := m.GetBody(whole)
		if lit == nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(lit, maxPartBytes))
		p, err := Parse(raw)
		if err != nil {
			continue
		}
		text, _ := Strip(p.PlainText, p.HTML)
		if p.PlainText != "" && !looksLikeHTML(p.PlainText) {
			// A draft is the user's own text: keep it whole, without reply-parser stripping.
			text = tidy(p.PlainText)
		}
		out = append(out, Draft{
			UID: m.Uid, ThrID: rawString(m.Items["X-GM-THRID"]), MessageID: p.MessageID, InReplyTo: p.InReplyTo,
			References: p.References, To: p.To, Cc: p.Cc, Subject: p.Subject, Text: text, Date: m.InternalDate,
		})
	}
	if err = <-errc; err != nil {
		return nil, 0, fmt.Errorf("fetch drafts: %w", err)
	}
	return out, mb.UidValidity, nil
}

// SaveDraft appends a draft with \Draft and moves the version it replaces (replaceUID, when its
// UIDVALIDITY still holds) to Trash. It returns the new draft's UID and thread.
func (a *Account) SaveDraft(ctx context.Context, d DraftOut, replaceUID, validity uint32) (uint32, string, uint32, error) {
	out, err := a.buildMessage(d.To, d.Cc, d.Subject, d.InReplyTo, d.References, d.Text, time.Now())
	if err != nil {
		return 0, "", 0, err
	}
	c, boxes, mb, closeFn, err := a.draftSession(ctx)
	if err != nil {
		return 0, "", 0, err
	}
	defer closeFn()
	if err = c.Append(boxes.drafts, []string{imap.DraftFlag, imap.SeenFlag}, time.Now(), bytes.NewBuffer(out.Raw)); err != nil {
		return 0, "", 0, fmt.Errorf("save draft: %w", err)
	}
	// Find the new draft's UID by its Message-ID.
	crit := imap.NewSearchCriteria()
	crit.Header.Add("Message-Id", "<"+out.MessageID+">")
	uids, err := c.UidSearch(crit)
	if err != nil || len(uids) == 0 {
		return 0, "", 0, fmt.Errorf("find the saved draft: %v", err)
	}
	newUID := uids[len(uids)-1]
	thrid := ""
	set := new(imap.SeqSet)
	set.AddNum(newUID)
	ch := make(chan *imap.Message, 1)
	if err = c.UidFetch(set, []imap.FetchItem{imap.FetchUid, "X-GM-THRID"}, ch); err == nil {
		for m := range ch {
			thrid = rawString(m.Items["X-GM-THRID"])
		}
	}
	if replaceUID != 0 && replaceUID != newUID && validity == mb.UidValidity {
		if err = a.discardDraft(c, boxes, replaceUID); err != nil {
			a.log.Warn().Err(err).Msg("Failed to remove the previous draft version")
		}
	}
	return newUID, thrid, mb.UidValidity, nil
}

// DeleteDraft removes a draft from Gmail (to Trash).
func (a *Account) DeleteDraft(ctx context.Context, uid, validity uint32) error {
	c, boxes, mb, closeFn, err := a.draftSession(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	if validity != mb.UidValidity {
		return nil // renumbered: the old UID names nothing reliable any more
	}
	return a.discardDraft(c, boxes, uid)
}

func (a *Account) discardDraft(c *client.Client, boxes mailboxes, uid uint32) error {
	set := new(imap.SeqSet)
	set.AddNum(uid)
	if boxes.trash != "" {
		return c.UidMove(set, boxes.trash)
	}
	if err := c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil); err != nil {
		return err
	}
	return c.Expunge(nil)
}

// DraftThread is the native ID the conversation of a draft's Gmail thread has (or would have).
func (a *Account) DraftThread(d Draft) string {
	if d.ThrID == "" {
		return ""
	}
	return a.convNativeID(d.ThrID)
}

// ReplyDraft builds the draft of a reply-all to the latest email of a conversation.
func (a *Account) ReplyDraft(ctx context.Context, convID int64, text string) (DraftOut, error) {
	items, err := a.opts.Store.ConversationItems(ctx, convID)
	if err != nil {
		return DraftOut{}, err
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind != "email" {
			continue
		}
		p, err := DecodePayload(it.Payload)
		if err != nil {
			return DraftOut{}, err
		}
		out, err := a.buildReplyTo(p, it.FromMe, true, text, time.Now())
		if err != nil {
			return DraftOut{}, err
		}
		return DraftOut{To: out.To, Cc: out.Cc, Subject: out.Subject, InReplyTo: out.InReplyTo, References: out.References, Text: text}, nil
	}
	return DraftOut{}, errors.New("this thread has no email to reply to")
}

// UIDString formats a UID for sync state.
func UIDString(uid uint32) string { return strconv.FormatUint(uint64(uid), 10) }
