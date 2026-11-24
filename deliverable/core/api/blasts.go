package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/outbound"
	"most/core/store"
)

// Message blasts (outbound.md "Message blasts"). The UI previews a blast, shows the review, and
// creates it only with the user's explicit confirmation; the core then sends the queue itself,
// throttled by the outbound runner.

type blastPick struct {
	PersonIDs []int64  `json:"person_ids"`
	LabelIDs  []int64  `json:"label_ids"`
	ThreadIDs []string `json:"thread_ids"`
}

type blastPreviewParams struct {
	blastPick
	Body string `json:"body"`
	// Channels holds the user's channel choice per recipient thread.
	Channels map[string]int64 `json:"channels"`
}

type blastChannel struct {
	ConversationID int64  `json:"conversation_id"`
	Network        string `json:"network"`
	AccountID      string `json:"account_id"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	LastActivityTS int64  `json:"last_activity_ts"`
	LastSentTS     int64  `json:"last_sent_ts,omitempty"`
}

type blastPreviewRecipient struct {
	ThreadID       string         `json:"thread_id"`
	Kind           string         `json:"kind"` // "person" or "group"
	PersonID       *int64         `json:"person_id,omitempty"`
	Name           string         `json:"name"`
	Avatar         string         `json:"avatar,omitempty"`
	Channels       []blastChannel `json:"channels"`
	ConversationID int64          `json:"conversation_id,omitempty"`
	Network        string         `json:"network,omitempty"`
	AccountID      string         `json:"account_id,omitempty"`
	Text           string         `json:"text"`
	Eligible       bool           `json:"eligible"`
	Reason         string         `json:"reason,omitempty"`
}

type blastPreview struct {
	Recipients       []*blastPreviewRecipient `json:"recipients"`
	Eligible         int                      `json:"eligible"`
	MetaCount        int                      `json:"meta_count"`
	Warnings         []string                 `json:"warnings"`
	EstimatedSeconds int                      `json:"estimated_seconds"`
}

// metaWarnAbove is the Meta recipient count above which the review warns (outbound.md).
const metaWarnAbove = 20

// firstName is {first_name}: the first word of a person's name.
func firstName(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return ""
}

func (c *Core) previewBlast(p blastPreviewParams) (*blastPreview, error) {
	ctx := c.ctx
	if strings.TrimSpace(p.Body) == "" {
		return nil, errors.New("the blast has no text")
	}
	threads, err := c.Store.ListThreads(ctx, store.HubFilter{IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	byID := map[string]*store.Thread{}
	for _, t := range threads {
		byID[t.ID] = t
	}
	// The recipient threads in pick order, each once.
	var tids []string
	seen := map[string]bool{}
	add := func(tid string) {
		if !seen[tid] {
			seen[tid] = true
			tids = append(tids, tid)
		}
	}
	for _, pid := range p.PersonIDs {
		add(store.PersonThreadID(pid))
	}
	for _, lid := range p.LabelIDs {
		labelled, err := c.Store.ListThreads(ctx, store.HubFilter{IncludeArchived: true, LabelIDs: []int64{lid}})
		if err != nil {
			return nil, err
		}
		for _, t := range labelled {
			add(t.ID)
		}
	}
	for _, tid := range p.ThreadIDs {
		if _, _, err := store.ParseThreadID(tid); err != nil {
			return nil, err
		}
		add(tid)
	}
	out := &blastPreview{Recipients: []*blastPreviewRecipient{}, Warnings: []string{}}
	perNetwork := map[string]int{}
	for _, tid := range tids {
		r, err := c.blastRecipient(ctx, tid, byID[tid], p.Body, p.Channels[tid])
		if err != nil {
			return nil, err
		}
		out.Recipients = append(out.Recipients, r)
		if r.Eligible {
			out.Eligible++
			perNetwork[r.Network]++
			if outbound.MetaNetworks[r.Network] {
				out.MetaCount++
			}
		}
	}
	if out.MetaCount > metaWarnAbove {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"%d recipients are on WhatsApp, Messenger or Instagram. Meta flags accounts that send in bulk; consider a smaller blast.", out.MetaCount))
	}
	// Networks send in parallel; each waits about 40 s between sends and pauses at its hourly cap.
	for network, n := range perNetwork {
		secs := (n - 1) * int((outbound.MinDelay+outbound.MaxDelay)/2/time.Second)
		if cap := outbound.HourlyCap(network); n > cap {
			secs += (n - 1) / cap * 3600
		}
		out.EstimatedSeconds = max(out.EstimatedSeconds, secs)
	}
	return out, nil
}

// noBlastNetworks never get blasts, each with the reason shown (outbound.md "Ban safety"): Discord
// treats bulk messages from a user account as self-bot use, and X suspends accounts for bulk or
// automated DMs (safety.md); on IRC repeated text gets the user banned (irc.md "Safety").
var noBlastNetworks = map[string]string{
	"discord": "Discord chats never get blasts",
	"x":       "X chats never get blasts",
	"irc":     "IRC chats never get blasts",
}

func networkOf(cv *store.Conversation) string {
	if cv == nil {
		return ""
	}
	return cv.Network
}

// blastRecipient resolves one recipient thread: its channels, the chosen one, the text, and
// whether a blast may go there (outbound.md "Recipients and channels", "Ban safety").
func (c *Core) blastRecipient(ctx context.Context, tid string, t *store.Thread, body string, chosen int64) (*blastPreviewRecipient, error) {
	r := &blastPreviewRecipient{ThreadID: tid, Channels: []blastChannel{}}
	kind, id, _ := store.ParseThreadID(tid)
	var convs []*store.Conversation
	var lastSent map[int64]int64
	var err error
	if t != nil {
		r.Name, r.Avatar = t.Title, t.Avatar
	}
	if kind == 'p' {
		r.Kind, r.PersonID = "person", &id
		var self bool
		err = c.Store.DB.QueryRowContext(ctx, `SELECT is_self, display_name FROM most_person WHERE id = ?`, id).Scan(&self, &r.Name)
		if errors.Is(err, sql.ErrNoRows) {
			r.Reason = "This person no longer exists"
			return r, nil
		} else if err != nil {
			return nil, err
		}
		if self {
			r.Reason = "This is you"
			return r, nil
		}
		all, sent, err := c.Store.PersonConversations(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, cv := range all {
			if cv.Kind == "dm" || cv.Kind == "email_thread" {
				convs = append(convs, cv)
			}
		}
		lastSent = sent
		r.Text = strings.ReplaceAll(body, "{first_name}", firstName(r.Name))
	} else {
		r.Kind = "group"
		conv, err := c.Store.GetConversation(ctx, id)
		if err != nil {
			return nil, err
		}
		switch {
		case conv == nil:
			r.Reason = "This chat no longer exists"
			return r, nil
		case conv.ThreadKind == "marketplace":
			r.Reason = "Marketplace chats never get blasts"
			return r, nil
		case conv.ThreadKind != "group":
			r.Reason = "Only people and group chats get blasts"
			return r, nil
		case conv.Kind != "group":
			r.Reason = "Group email threads never get blasts; each person gets their own email"
			return r, nil
		}
		if r.Name == "" {
			r.Name = conv.Title
		}
		if convs, lastSent, err = c.Store.GroupConversations(ctx, id); err != nil {
			return nil, err
		}
		r.Text = strings.ReplaceAll(body, "{first_name}", "everyone")
	}
	var def *store.Conversation
	noBlast := "" // the reason of the first chat on a network that never gets blasts
	for _, cv := range convs {
		r.Channels = append(r.Channels, blastChannel{ConversationID: cv.ID, Network: cv.Network, AccountID: cv.AccountID,
			Kind: cv.Kind, Title: cv.Title, LastActivityTS: cv.LastActivityTS, LastSentTS: lastSent[cv.ID]})
		if reason, ok := noBlastNetworks[cv.Network]; ok {
			if noBlast == "" {
				noBlast = reason
			}
			continue
		}
		if def == nil || lastSent[cv.ID] > lastSent[def.ID] {
			def = cv // the last sent on; with none, the most recently active (convs are newest first)
		}
	}
	pick := def
	if chosen != 0 {
		pick = nil
		for _, cv := range convs {
			if cv.ID == chosen {
				pick = cv
			}
		}
		if pick == nil {
			r.Reason = "That channel is not one of this recipient's chats"
			return r, nil
		}
	}
	if reason, ok := noBlastNetworks[networkOf(pick)]; ok && pick != nil {
		r.Reason = reason
		return r, nil
	} else if pick == nil && noBlast != "" {
		r.Reason = noBlast
		return r, nil
	}
	if pick == nil {
		r.Reason = "No existing chat; a blast never starts a new one"
		return r, nil
	}
	r.ConversationID, r.Network, r.AccountID = pick.ID, pick.Network, pick.AccountID
	n, err := c.Store.MessageCount(ctx, pick.ID)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		r.Reason = "No messages in this chat yet; a blast only goes to existing conversations"
		return r, nil
	}
	r.Eligible = true
	return r, nil
}

type blastCreateParams struct {
	Body       string `json:"body"`
	Recipients []struct {
		ThreadID       string `json:"thread_id"`
		ConversationID int64  `json:"conversation_id"`
	} `json:"recipients"`
	// Confirmed is set only by the review's confirmation (outbound.md "Review and confirm").
	Confirmed bool `json:"confirmed"`
}

// createBlast stores a reviewed and confirmed blast. Every recipient is checked again; any that may
// not be sent to refuses the whole blast.
func (c *Core) createBlast(p blastCreateParams) (*store.Blast, error) {
	if !p.Confirmed {
		return nil, errors.New("a blast is created only after the review is confirmed")
	}
	if len(p.Recipients) == 0 {
		return nil, errors.New("the blast has no recipients")
	}
	pp := blastPreviewParams{Body: p.Body, Channels: map[string]int64{}}
	for _, r := range p.Recipients {
		if r.ConversationID == 0 {
			return nil, fmt.Errorf("recipient %s has no channel", r.ThreadID)
		}
		pp.ThreadIDs = append(pp.ThreadIDs, r.ThreadID)
		pp.Channels[r.ThreadID] = r.ConversationID
	}
	preview, err := c.previewBlast(pp)
	if err != nil {
		return nil, err
	}
	if len(preview.Recipients) != len(p.Recipients) {
		return nil, errors.New("a recipient is listed twice")
	}
	rows := make([]*store.BlastRecipient, 0, len(preview.Recipients))
	for _, r := range preview.Recipients {
		if !r.Eligible {
			return nil, fmt.Errorf("%s cannot get this blast: %s", r.Name, r.Reason)
		}
		key, err := c.Store.ThreadKeyFor(c.ctx, r.ThreadID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, &store.BlastRecipient{ThreadKey: key, PersonID: r.PersonID, ConversationID: r.ConversationID,
			Network: r.Network, Name: r.Name, Text: r.Text})
	}
	id, err := c.Store.CreateBlast(c.ctx, p.Body, rows)
	if err != nil {
		return nil, err
	}
	c.log.Info().Int64("blast_id", id).Int("recipients", len(rows)).Msg("Blast confirmed")
	c.wakeBlasts()
	return c.Store.GetBlast(c.ctx, id)
}

// ---- sending ----

// blastSender sends through the composer's path, without touching the chat's draft.
type blastSender Core

func (s *blastSender) Ready(ctx context.Context, conv *store.Conversation) error {
	c := (*Core)(s)
	if conv.Network == "gmail" {
		if c.gmailAccount(conv) == nil {
			return fmt.Errorf("gmail: %w", outbound.ErrOffline)
		}
		return nil
	}
	bridgeID, _, ok := localmx.ParseRoomID(id.RoomID(conv.NativeID))
	if !ok {
		return errors.New("this conversation cannot be sent to")
	}
	if _, err := c.bridge(bridgeID); err != nil {
		return fmt.Errorf("%v: %w", err, outbound.ErrOffline)
	}
	acc, err := c.Store.GetAccount(ctx, conv.AccountID)
	if err != nil {
		return err
	}
	if acc == nil || (acc.State != "CONNECTED" && acc.State != "BACKFILLING") {
		return fmt.Errorf("%s: %w", conv.AccountID, outbound.ErrOffline)
	}
	return nil
}

func (s *blastSender) Send(ctx context.Context, conv *store.Conversation, text string) (string, error) {
	it, err := (*Core)(s).sendMessage(conv.ID, text, "", false)
	if err != nil {
		if it != nil {
			return it.NativeID, err
		}
		return "", err
	}
	if it.SendStatus == "failed" {
		return it.NativeID, errors.New(it.SendError)
	}
	return it.NativeID, nil
}

func (c *Core) wakeBlasts() {
	select {
	case c.blastWake <- struct{}{}:
	default:
	}
}

// blastLoop sends confirmed blasts' queues, throttled (outbound.md "Ban safety").
func (c *Core) blastLoop() {
	defer c.peopleWG.Done()
	if n, err := c.blasts.Start(c.ctx); err != nil {
		c.log.Warn().Err(err).Msg("Failed to recover blast sends")
	} else if n > 0 {
		c.log.Warn().Int64("recipients", n).Msg("Blast sends were interrupted; marked failed, not resent")
		c.publish(map[string]any{"type": "blasts.changed"})
	}
	for {
		next, err := c.blasts.Step(c.ctx)
		if err != nil && c.ctx.Err() == nil {
			c.log.Warn().Err(err).Msg("Blast step failed")
		}
		wait := time.Minute
		if !next.IsZero() {
			c.publish(map[string]any{"type": "blasts.changed"})
			wait = min(wait, max(time.Second, time.Until(next)))
		}
		timer := time.NewTimer(wait)
		select {
		case <-c.ctx.Done():
			timer.Stop()
			return
		case <-c.blastWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// handleBlasts answers the blast methods; ok is false for any other.
func (c *Core) handleBlasts(method string, params json.RawMessage) (result any, ok bool, err error) {
	ok = true
	switch method {
	case "blast.preview":
		p, err := parse[blastPreviewParams](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := c.previewBlast(p)
		return res, ok, err

	case "blast.create":
		p, err := parse[blastCreateParams](params)
		if err != nil {
			return nil, ok, err
		}
		b, err := c.createBlast(p)
		if err == nil {
			c.publish(map[string]any{"type": "blasts.changed"})
		}
		return b, ok, err

	case "blast.list":
		res, err := c.Store.ListBlasts(c.ctx)
		return res, ok, err

	case "blast.get", "blast.retry", "blast.stop":
		p, err := parse[struct {
			BlastID int64 `json:"blast_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		switch method {
		case "blast.retry":
			_, err = c.Store.RetryFailed(c.ctx, p.BlastID)
		case "blast.stop":
			_, err = c.Store.StopBlast(c.ctx, p.BlastID)
		}
		if err != nil {
			return nil, ok, err
		}
		if method != "blast.get" {
			c.wakeBlasts()
			c.publish(map[string]any{"type": "blasts.changed"})
		}
		b, err := c.Store.GetBlast(c.ctx, p.BlastID)
		if err == nil && b == nil {
			err = errors.New("no such blast")
		}
		return b, ok, err
	}
	return nil, false, nil
}
