package irc

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/ergochat/irc-go/ircmsg"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// FetchMessages backfills a conversation from the server's chathistory (irc.md "History"): the
// latest messages of a new conversation, the messages after the last stored one (catch-up), or
// older messages before a cursor or anchor.
func (c *IRCClient) FetchMessages(ctx context.Context, p bridgev2.FetchMessagesParams) (*bridgev2.FetchMessagesResponse, error) {
	resp := &bridgev2.FetchMessagesResponse{Forward: p.Forward}
	key, folded := splitPortalID(p.Portal.ID)
	l := c.linkByKey(key)
	if l == nil {
		return resp, nil
	}
	conn := l.connected()
	if conn == nil || !l.hasHistory(conn) {
		return resp, nil
	}
	_, _, target, err := c.target(p.Portal)
	if err != nil {
		return resp, nil
	}
	count := p.Count
	catchUp := p.Forward && p.AnchorMessage != nil
	switch {
	case catchUp && count > 100:
		count = 100 // the size of one page
	case count <= 0 || count > 100:
		count = 50
	}
	if most, err := strconv.Atoi(conn.ISupport()["CHATHISTORY"]); err == nil && most > 0 && count > most {
		count = most
	}
	n := strconv.Itoa(count)
	var params []string
	var after time.Time
	switch {
	case p.Forward && !catchUp:
		params = []string{"LATEST", target, "*", n}
	case catchUp:
		after = p.AnchorMessage.Timestamp
		params = []string{"AFTER", target, "timestamp=" + serverTime(after), n}
	default:
		ref := string(p.Cursor)
		if ref == "" && p.AnchorMessage != nil {
			ref = historyBefore(p.AnchorMessage.Timestamp)
		}
		if ref == "" {
			ref = "*"
			params = []string{"LATEST", target, ref, n}
		} else {
			params = []string{"BEFORE", target, ref, n}
		}
	}
	var lines []ircmsg.Message
	more := false
	for reached := after; ; {
		b, err := l.request(ctx, conn, "h:"+folded, "CHATHISTORY", params...)
		if err != nil && len(lines) == 0 {
			return nil, err
		} else if err != nil {
			l.log.Warn().Err(err).Msg("Catching up stopped before the end")
			break
		}
		page := flatten(b, nil)
		lines = append(lines, page...)
		more = len(page) >= count
		_, newest := timeRange(page)
		if !catchUp || !more || len(lines) >= p.Count || !newest.After(reached) {
			break
		}
		// The next page starts a millisecond early, as the page may have ended between two messages
		// of the same millisecond. The message ID leaves out the ones both pages carry.
		reached = newest
		params[2] = "timestamp=" + serverTime(newest.Add(-time.Millisecond))
	}
	byID := map[networkid.MessageID]*bridgev2.BackfillMessage{}
	for _, msg := range lines {
		pm := l.parse(conn, msg)
		if pm == nil || pm.folded != folded || pm.typing != "" {
			continue
		}
		if pm.react != "" && pm.replyTo != "" {
			if bm := byID[networkid.MessageID(pm.replyTo)]; bm != nil && !slices.ContainsFunc(bm.Reactions, func(r *bridgev2.BackfillReaction) bool {
				return r.EmojiID == networkid.EmojiID(pm.react) && r.Sender == l.sender(conn, pm.nick)
			}) {
				bm.Reactions = append(bm.Reactions, &bridgev2.BackfillReaction{
					Sender: l.sender(conn, pm.nick), Timestamp: pm.ts,
					EmojiID: networkid.EmojiID(pm.react), Emoji: pm.react,
				})
			}
			continue
		}
		if pm.body == "" || (!after.IsZero() && !pm.ts.After(after)) || byID[pm.id] != nil {
			continue
		}
		if !p.Forward && p.AnchorMessage != nil && pm.ts.UnixMilli() >= p.AnchorMessage.Timestamp.UnixMilli() {
			// Read again for the others of its millisecond.
			if known, err := c.ic.br.DB.Message.GetFirstPartByID(ctx, p.Portal.Receiver, pm.id); err == nil && known != nil {
				continue
			}
		}
		bm := &bridgev2.BackfillMessage{ConvertedMessage: convert(pm), Sender: l.sender(conn, pm.nick), ID: pm.id, Timestamp: pm.ts}
		byID[pm.id] = bm
		resp.Messages = append(resp.Messages, bm)
	}
	if !p.Forward {
		oldest, _ := timeRange(lines)
		resp.HasMore = more && !oldest.IsZero()
		if !oldest.IsZero() {
			next := historyBefore(oldest)
			if next == params[2] {
				// Nothing older than the page's own millisecond came: go on before it.
				next = "timestamp=" + serverTime(oldest)
			}
			resp.Cursor = networkid.PaginationCursor(next)
		}
	}
	return resp, nil
}

// historyBefore selects the history before a message, with the others of its millisecond: a page can
// begin between two of them.
func historyBefore(t time.Time) string { return "timestamp=" + serverTime(t.Add(time.Millisecond)) }

// timeRange is the earliest and latest server time of some history lines, zero when none has one.
func timeRange(lines []ircmsg.Message) (oldest, newest time.Time) {
	for _, msg := range lines {
		_, tag := msg.GetTag("time")
		ts := parseServerTime(tag)
		if ts.IsZero() {
			continue
		}
		if oldest.IsZero() || ts.Before(oldest) {
			oldest = ts
		}
		if ts.After(newest) {
			newest = ts
		}
	}
	return oldest, newest
}
