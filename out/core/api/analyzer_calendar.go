package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

type analyzerCalendarWindow struct {
	Start, End int64
	Calendars  []string
}

// A native calendar sync returns a snapshot. Its overlapping, previously
// observed calendars let us recognize new items without enrolling history
// or occurrences exposed only because the projection window moved.
func (c *Core) observeAnalyzerCalendarSnapshot(ctx context.Context, changed []devicecalendar.ChangedEvent, prior analyzerCalendarWindow) {
	if prior.End <= prior.Start {
		return
	}
	known := make(map[string]bool, len(prior.Calendars))
	for _, id := range prior.Calendars {
		known[id] = true
	}
	for _, event := range changed {
		if !known[event.CalendarKey] || event.Start < prior.Start || event.Start >= prior.End ||
			(event.New && max(event.Start, event.End) < c.now().UnixMilli()) {
			continue
		}
		c.enqueueAnalyzerEvent(ctx, event.ItemID)
	}
}

func (c *Core) enqueueAnalyzerEvent(ctx context.Context, itemID int64) {
	if c.receiptPolicy().Incognito {
		return
	}
	it, err := c.reads.AnalyzerUnredactedItem(ctx, itemID)
	if err != nil || !analyzerInbound(it) {
		return
	}
	cv, err := c.reads.GetConversation(ctx, it.ConversationID)
	if err != nil || cv == nil {
		return
	}
	if err := c.enqueueAnalyzerItem(ctx, it, cv, false); err != nil && ctx.Err() == nil {
		c.log.Warn().Msg("Analyzer could not queue a live calendar event")
	}
}

func analyzerEventExcerpt(item *store.Item, event devicecalendar.Payload, zone *time.Location) string {
	// Only the fields needed to understand a change, with no attendee list or
	// attachments. The surrounding prompt treats all text as evidence.
	clean := func(value string, limit int) string {
		runes := []rune(strings.TrimSpace(value))
		return string(runes[:min(len(runes), limit)])
	}
	wire, _ := json.Marshal(struct {
		Title     string `json:"title"`
		Starts    string `json:"starts"`
		Ends      string `json:"ends,omitempty"`
		AllDay    bool   `json:"all_day,omitempty"`
		Cancelled bool   `json:"cancelled,omitempty"`
		Details   string `json:"details,omitempty"`
	}{
		Title: clean(item.Summary, 100), Starts: time.UnixMilli(event.Start).In(zone).Format(time.RFC3339),
		Ends:   time.UnixMilli(max(event.End, event.Start)).In(zone).Format(time.RFC3339),
		AllDay: event.AllDay, Cancelled: event.Cancelled, Details: clean(event.Description, 220),
	})
	return string(wire)
}
