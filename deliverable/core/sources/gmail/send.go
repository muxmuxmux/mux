package gmail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-smtp"

	"most/core/people"
	"most/core/store"
)

// Outgoing is a reply ready for SMTP.
type Outgoing struct {
	MessageID  string
	Subject    string
	To, Cc     []Address
	InReplyTo  string
	References []string
	Raw        []byte
}

// replyRecipients picks a reply-all's recipients from the message replied to (email.md, Sending):
// its Reply-To or sender, plus everyone else on it except the user. A reply to the user's own
// message goes to that message's recipients again.
func (a *Account) replyRecipients(p *Payload, fromMe bool) (to, cc []Address) {
	seen := map[string]bool{}
	add := func(list *[]Address, addrs ...Address) {
		for _, x := range addrs {
			k := people.MatchEmail(x.Addr)
			if k == "" || seen[k] || a.isMe(x.Addr) {
				continue
			}
			seen[k] = true
			*list = append(*list, x)
		}
	}
	if fromMe {
		add(&to, p.To...)
		add(&cc, p.Cc...)
		return to, cc
	}
	if len(p.ReplyTo) > 0 {
		add(&to, p.ReplyTo...)
	} else {
		add(&to, p.From)
	}
	add(&cc, p.To...)
	add(&cc, p.Cc...)
	return to, cc
}

func newMessageID(address string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	domain := "most.local"
	if at := strings.LastIndexByte(address, '@'); at >= 0 && at < len(address)-1 {
		domain = address[at+1:]
	}
	return "most." + hex.EncodeToString(b[:]) + "@" + domain
}

// BuildReply composes a plain-text reply to the latest message of a thread.
func (a *Account) BuildReply(latest *Payload, latestFromMe bool, text string, now time.Time) (*Outgoing, error) {
	to, cc := a.replyRecipients(latest, latestFromMe)
	if len(to) == 0 {
		to, cc = cc, nil
	}
	if len(to) == 0 {
		return nil, errors.New("this thread has nobody to reply to")
	}
	out := &Outgoing{MessageID: newMessageID(a.opts.Address), To: to, Cc: cc}
	base := BaseSubject(latest.Subject)
	out.Subject = "Re: " + base
	if base == "" {
		out.Subject = "Re:"
	}
	if latest.MessageID != "" {
		out.InReplyTo = latest.MessageID
		out.References = append(append([]string(nil), latest.References...), latest.MessageID)
		if len(out.References) > 20 {
			// Keep the thread root and the most recent ancestors, as RFC 5322 suggests.
			out.References = append(out.References[:1], out.References[len(out.References)-19:]...)
		}
	}
	var h mail.Header
	h.SetDate(now)
	h.SetAddressList("From", []*mail.Address{{Address: a.opts.Address}})
	h.SetAddressList("To", mailAddrs(to))
	if len(cc) > 0 {
		h.SetAddressList("Cc", mailAddrs(cc))
	}
	h.SetSubject(out.Subject)
	h.SetMessageID(out.MessageID)
	if out.InReplyTo != "" {
		h.SetMsgIDList("In-Reply-To", []string{out.InReplyTo})
		h.SetMsgIDList("References", out.References)
	}
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	out.Raw = buf.Bytes()
	return out, nil
}

func mailAddrs(list []Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(list))
	for _, x := range list {
		out = append(out, &mail.Address{Name: x.Name, Address: x.Addr})
	}
	return out
}

// Reply sends text as a reply-all in a thread. It is only ever called for a message the user typed
// and sent (safety.md). The item is stored at once as pending; SMTP runs in the background and the
// copy Gmail files in All Mail later merges into the same item by Message-ID.
func (a *Account) Reply(ctx context.Context, convID int64, text string) (*store.Item, error) {
	st := a.opts.Store
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty message")
	}
	items, err := st.ConversationItems(ctx, convID)
	if err != nil {
		return nil, err
	}
	var latest *store.Item
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == "email" {
			latest = items[i]
			break
		}
	}
	if latest == nil {
		return nil, errors.New("this thread has no email to reply to")
	}
	lp, err := DecodePayload(latest.Payload)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out, err := a.BuildReply(lp, latest.FromMe, text, now)
	if err != nil {
		return nil, err
	}
	p := &Payload{
		MessageID: out.MessageID, GmThrID: lp.GmThrID, Subject: out.Subject,
		From: Address{Addr: a.opts.Address}, To: out.To, Cc: out.Cc,
		InReplyTo: out.InReplyTo, References: out.References, Text: text, Seen: true,
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	ids := identityCache{}
	self, err := a.identity(ctx, ids, Address{Addr: a.opts.Address})
	if err != nil {
		return nil, err
	}
	it := &store.Item{
		AccountID: a.opts.AccountID, ConversationID: convID, Kind: "email",
		NativeID: a.itemNativeID(out.MessageID, ""), FromMe: true, TS: now.UnixMilli(),
		Summary: Summary(text, 600), Payload: payload, SendStatus: "pending",
	}
	if self != 0 {
		it.SenderIdentityID = &self
	}
	if _, err = st.InsertItem(ctx, it, false); err != nil {
		return nil, err
	}
	for role, list := range map[string][]Address{"to": out.To, "cc": out.Cc} {
		for _, addr := range list {
			if id, err := a.identity(ctx, ids, addr); err == nil && id != 0 {
				_ = st.AddItemIdentity(ctx, it.ID, id, role)
			}
		}
	}
	st.MarkThreadsDirty()
	if a.opts.Sink != nil {
		a.opts.Sink.ItemAdded(ctx, it, false)
	}
	go a.deliver(context.WithoutCancel(ctx), it, out)
	return it, nil
}

func (a *Account) deliver(ctx context.Context, it *store.Item, out *Outgoing) {
	st := a.opts.Store
	err := a.sendSMTP(out)
	status, msg := "sent", ""
	if err != nil {
		status, msg = "failed", err.Error()
		a.log.Warn().Err(err).Msg("Failed to send an email")
	} else {
		a.log.Info().Msg("Sent an email")
	}
	// The IMAP copy may already have marked it sent.
	if cur, gerr := st.ItemByNativeID(ctx, it.NativeID); gerr == nil && cur != nil && cur.SendStatus == "sent" {
		return
	}
	if _, err = st.SetItemSendStatus(ctx, it.NativeID, status, msg); err != nil {
		a.log.Err(err).Msg("Failed to save send status")
		return
	}
	if a.opts.Sink != nil {
		a.opts.Sink.ItemChanged(ctx, it.ConversationID, it.NativeID)
	}
	a.Kick() // pick the sent copy up from All Mail soon
}

func (a *Account) sendSMTP(out *Outgoing) error {
	d := &net.Dialer{Timeout: 30 * time.Second}
	var conn net.Conn
	var err error
	if a.opts.Plain {
		conn, err = d.Dial("tcp", a.opts.SMTPAddr)
	} else {
		host, _, _ := net.SplitHostPort(a.opts.SMTPAddr)
		conn, err = tls.DialWithDialer(d, "tcp", a.opts.SMTPAddr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	}
	if err != nil {
		return fmt.Errorf("could not reach Gmail SMTP: %w", err)
	}
	c := smtp.NewClient(conn)
	c.CommandTimeout = time.Minute
	c.SubmissionTimeout = 2 * time.Minute
	defer c.Close()
	if err = c.Hello("localhost"); err != nil {
		return err
	}
	auth, err := a.opts.Auth.SMTP()
	if err != nil {
		return err
	}
	if err = c.Auth(auth); err != nil {
		return fmt.Errorf("smtp login: %w", err)
	}
	rcpts := make([]string, 0, len(out.To)+len(out.Cc))
	for _, x := range append(append([]Address(nil), out.To...), out.Cc...) {
		rcpts = append(rcpts, x.Addr)
	}
	if err = c.SendMail(a.opts.Address, rcpts, bytes.NewReader(out.Raw)); err != nil {
		return err
	}
	return c.Quit()
}
