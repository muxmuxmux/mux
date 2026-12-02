package api

import (
	"strconv"
	"sync"
	"time"

	tb "most/core/toolbroker"
)

// Limits on sends that run without the user's tap (mux-ai.md "Background turns"). They bound a
// runaway rule or follow-up; a person sending by hand never meets them.
const (
	autoSendPerChatHour = 3
	autoSendPerChatDay  = 10
	autoSendPerDay      = 30
)

// autoSendLimiter counts allowed sends that ran without a tap, per source kind: interactive turns
// and MCP clients share one budget, background turns have their own.
type autoSendLimiter struct {
	mu   sync.Mutex
	sent map[string][]time.Time // "bg|<chat>" or "bg|*" -> send times in the last day
}

func limiterKey(src tb.Source, chat string) string {
	kind := "fg"
	if src == tb.SourceMuxAIBackground {
		kind = "bg"
	}
	return kind + "|" + chat
}

// take records one send to every chat in chats if all of them are under the limits, and otherwise
// returns why not without recording anything.
func (l *autoSendLimiter) take(now time.Time, src tb.Source, chats []string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sent == nil {
		l.sent = map[string][]time.Time{}
	}
	dayAgo, hourAgo := now.Add(-24*time.Hour), now.Add(-time.Hour)
	recent := func(key string) (hour, day int) {
		ts := l.sent[key]
		keep := ts[:0]
		for _, t := range ts {
			if t.After(dayAgo) {
				keep = append(keep, t)
				day++
				if t.After(hourAgo) {
					hour++
				}
			}
		}
		if len(keep) == 0 {
			delete(l.sent, key)
		} else {
			l.sent[key] = keep
		}
		return hour, day
	}
	total := limiterKey(src, "*")
	if _, day := recent(total); day+len(chats) > autoSendPerDay {
		return strconv.Itoa(autoSendPerDay) + " sends without a tap in the last day is the limit"
	}
	for _, chat := range chats {
		hour, day := recent(limiterKey(src, chat))
		if hour >= autoSendPerChatHour {
			return strconv.Itoa(autoSendPerChatHour) + " sends to this chat without a tap in the last hour is the limit"
		}
		if day >= autoSendPerChatDay {
			return strconv.Itoa(autoSendPerChatDay) + " sends to this chat without a tap in the last day is the limit"
		}
	}
	for _, chat := range chats {
		l.sent[limiterKey(src, chat)] = append(l.sent[limiterKey(src, chat)], now)
	}
	for range chats {
		l.sent[total] = append(l.sent[total], now)
	}
	return ""
}

// autoLimit is the broker's AutoLimit hook: it counts sends that are about to run without a tap.
// A new email with no chat counts against its recipients' line in the review summary.
func (c *Core) autoLimit(src tb.Source, _ string, group tb.Group, rv *tb.Review) string {
	if group != tb.GroupSend {
		return ""
	}
	chats := rv.Conversations
	if len(chats) == 0 {
		chats = []string{"new:" + rv.Summary}
	}
	return c.autoSends.take(c.now(), src, chats)
}
