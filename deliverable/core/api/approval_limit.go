package api

import (
	"sync"
	"time"

	tb "most/core/toolbroker"
)

// Limits on sends a background turn makes without the user's tap (mux-ai.md "Sending from
// background turns"). They bound a runaway rule or follow-up; interactive turns and MCP clients
// never send without a tap on these terms, so they are not counted.
const (
	autoSendChatGap = 10 * time.Minute // one send per chat in this window
	autoSendPerDay  = 20               // across all chats in a rolling day
	// autoSendMetaGap spaces sends on WhatsApp and Messenger like a broadcast's widest throttle
	// (outbound.md "Ban safety").
	autoSendMetaGap = 60 * time.Second
)

var autoSendMetaNetworks = map[string]bool{"whatsapp": true, "messenger": true, "facebook": true}

// autoSendLimiter remembers recent background sends that ran without a tap.
type autoSendLimiter struct {
	mu      sync.Mutex
	chat    map[string]time.Time // chat ID or new-email key -> last send
	network map[string]time.Time // Meta network -> last send
	day     []time.Time          // every send in the last day
}

// take records one send to every chat in chats if none breaks a limit; otherwise it records
// nothing and returns why, with the time the next send may run.
func (l *autoSendLimiter) take(now time.Time, chats, nets []string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.chat == nil {
		l.chat, l.network = map[string]time.Time{}, map[string]time.Time{}
	}
	keep := l.day[:0]
	for _, t := range l.day {
		if now.Sub(t) < 24*time.Hour {
			keep = append(keep, t)
		}
	}
	l.day = keep
	var next time.Time
	why := ""
	later := func(t time.Time, reason string) {
		if t.After(next) {
			next, why = t, reason
		}
	}
	if len(chats) > autoSendPerDay {
		return "one background send cannot reach more than 20 chats"
	}
	if over := len(l.day) + len(chats) - autoSendPerDay; over > 0 {
		// Enough of the oldest sends must leave the day to make room.
		later(l.day[over-1].Add(24*time.Hour), "the daily limit of 20 background sends is reached")
	}
	for _, c := range chats {
		if last, ok := l.chat[c]; ok && now.Sub(last) < autoSendChatGap {
			later(last.Add(autoSendChatGap), "a background send already reached this chat in the last 10 minutes")
		}
	}
	for _, n := range nets {
		if last, ok := l.network[n]; ok && autoSendMetaNetworks[n] && now.Sub(last) < autoSendMetaGap {
			later(last.Add(autoSendMetaGap), "background sends on "+networkTitle(n)+" are spaced a minute apart")
		}
	}
	if why != "" {
		return why + "; next allowed at " + next.UTC().Format(time.RFC3339)
	}
	for _, c := range chats {
		l.chat[c] = now
		l.day = append(l.day, now)
	}
	for _, n := range nets {
		if autoSendMetaNetworks[n] {
			l.network[n] = now
		}
	}
	return ""
}

// autoLimit is the broker's AutoLimit hook. It limits background sends only; the broker refuses
// one over a limit as rate_limited and the run reports it, never retrying.
func (c *Core) autoLimit(src tb.Source, _ string, group tb.Group, rv *tb.Review) string {
	if src != tb.SourceMuxAIBackground || group != tb.GroupSend {
		return ""
	}
	chats := rv.Conversations
	if len(chats) == 0 {
		chats = []string{"new:" + rv.Summary}
	}
	return c.autoSends.take(c.now(), chats, rv.Networks)
}
