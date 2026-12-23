package api

import (
	"context"
	"slices"
	"strconv"
	"time"

	"most/core/store"
	tb "most/core/toolbroker"
)

// These are read-only app destinations, including the shell of a settings page.
// The dispatcher cannot use this catalog to invoke a control on any page.
var muxAINavigationPages = []string{
	"inbox", "drafts", "matters", "send_later", "snoozed", "archived", "muted", "mentions", "requests",
	"calendar", "map", "graph", "photos", "browser", "accounts", "people", "merge_suggestions",
	"labels", "broadcasts", "logs", "diagnostics", "mcp_activity", "live_shares",
	"assistant_profile", "data_archive", "voice_settings", "talk_settings", "changelog", "licences",
}

// Section keys are the actual app SettingsSection keys, not arbitrary deep links.
var muxAINavigationSettings = []string{
	"accounts", "mux-ai", "mcp-server", "device-sync", "notifications", "messaging", "people", "profiles",
	"graph", "storage", "tracking", "privacy", "battery", "appearance", "developer", "about", "logs",
	"app-health", "account-global-settings", "mux-ai-accounts", "mux-ai-approvals", "mux-ai-rules",
	"mux-ai-scheduled", "mux-ai-background", "mux-ai-device-tools", "mux-ai-analyzer", "codes", "replies",
	"google-photos", "my-addresses", "hidden-people", "graph-history",
}

type muxAINavigationTarget struct {
	Kind        string `json:"destination"`
	ID          string `json:"destination_id"`
	CalendarRef string `json:"calendar_ref,omitempty"`
}

type muxAINavigationEvent struct {
	AccountID      string `json:"account_id"`
	CalendarID     string `json:"calendar_id"`
	EventID        string `json:"event_id"`
	ConversationID int64  `json:"conversation_id"`
	Timestamp      int64  `json:"timestamp"`
	Start          int64  `json:"start"`
	End            int64  `json:"end"`
	AllDay         bool   `json:"all_day,omitempty"`
	UID            string `json:"uid,omitempty"`
	Surfaced       bool   `json:"surfaced,omitempty"`
}

func (c *Core) muxAINavigationDestination(ctx context.Context, profile string, target muxAINavigationTarget) (muxAINavigationDestination, string, error) {
	badTarget := tb.Errorf(tb.ErrInvalidArgument, "Choose an exact in-app destination. Use a scoped lookup for an entity ID.")
	unavailable := tb.Errorf(tb.ErrNotFound, "That screen is unavailable in the active profile.")
	dst := muxAINavigationDestination{Kind: target.Kind}
	if !c.muxAINavigationAvailable(ctx, profile) {
		return dst, "", unavailable
	}
	if target.Kind != "calendar_event" && target.CalendarRef != "" {
		return dst, "", badTarget
	}
	if slices.Contains(muxAINavigationPages, target.Kind) {
		if target.ID != "" {
			return dst, "", badTarget
		}
		if target.Kind == "graph" && (c.graph == nil || !c.graph.On()) {
			return dst, "", tb.Errorf(tb.ErrNotFound, "Graph is off. Open Graph settings to turn it on.")
		}
		return dst, "", nil
	}
	switch target.Kind {
	case "settings":
		if target.ID != "" && !slices.Contains(muxAINavigationSettings, target.ID) {
			return dst, "", tb.Errorf(tb.ErrNotFound, "That Settings section doesn’t exist. Choose a named Mux Settings section.")
		}
		dst.Key = target.ID
		return dst, "", nil
	case "calendar_date":
		date, err := time.Parse(time.DateOnly, target.ID)
		if err != nil || date.Year() < 1 {
			return dst, "", tb.Errorf(tb.ErrInvalidArgument, "Use the Calendar date in YYYY-MM-DD format.")
		}
		day := date.Unix() / int64((24*time.Hour)/time.Second)
		dst.Day = &day
		return dst, "", nil
	case "account":
		account, err := c.reads.GetAccount(ctx, target.ID)
		if err != nil || account == nil {
			return dst, "", unavailable
		}
		accounts, all, err := c.reads.ProfileAccounts(ctx, profile)
		if err != nil || (!all && !accounts[account.ID]) {
			return dst, "", unavailable
		}
		dst.Key = account.ID
		return dst, followupSourceFingerprint(account.Network+":"+account.ID, strconv.FormatInt(account.CreatedTS, 10)), nil
	}

	id, err := parseID(target.ID, "destination")
	if err != nil {
		return dst, "", badTarget
	}
	dst.ID = id
	if target.Kind == "calendar_event" {
		return c.muxAINavigationCalendarEvent(ctx, profile, target.CalendarRef, dst)
	}
	if target.Kind == "matter" {
		matter, err := c.getScopedFollowup(ctx, profile, id)
		if err != nil {
			return dst, "", unavailable
		}
		dst.Title, _ = clip(matter.Title, 240)
		// An edit between request and open should require a fresh lookup.
		return dst, strconv.FormatInt(matter.Revision, 10), nil
	}

	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return dst, "", unavailable
	}
	switch target.Kind {
	case "conversation", "group_profile", "thread_profile":
		cv, err := c.reads.GetConversation(ctx, id)
		if err != nil || cv == nil || !members.In(cv, profile) || cv.Request || muxAIConversation(cv) || chatDomain(cv) == "" {
			return dst, "", unavailable
		}
		if cv.ArchiveReadOnly && !c.archiveProfileAllows(ctx, profile, cv.ArchiveProfile) {
			return dst, "", unavailable
		}
		if policy, _ := c.chatPrivacy(cv); policy.Incognito {
			return dst, "", unavailable
		}
		if target.Kind == "group_profile" && cv.Kind != "group" && cv.ThreadKind != "group" ||
			target.Kind == "thread_profile" && cv.Kind != "thread" {
			return dst, "", unavailable
		}
		dst.Title, _ = clip(cv.Title, 240)
		return dst, followupSourceFingerprint(cv.Network+":"+cv.AccountID, cv.NativeID), nil
	case "person", "person_activity", "person_map", "person_photos":
		owner, err := c.reads.ArchivePersonScope(ctx, id)
		if err != nil || (owner != "" && !c.archiveProfileAllows(ctx, profile, owner)) {
			return dst, "", unavailable
		}
		link, view, err := c.resolveFollowupLink(ctx, members, profile, store.InboxFollowupLink{Kind: "person", ID: id})
		if err != nil || link.Anchor == "" {
			return dst, "", unavailable
		}
		dst.Title, _ = clip(view.Title, 240)
		return dst, link.Anchor, nil
	}
	return dst, "", badTarget
}

func (c *Core) muxAINavigationCalendarEvent(ctx context.Context, profile, calendar string, dst muxAINavigationDestination) (muxAINavigationDestination, string, error) {
	unavailable := tb.Errorf(tb.ErrNotFound, "That event is unavailable. Look it up in a shown calendar in the active profile.")
	if calendar == "" || len(calendar) > 512 {
		return dst, "", tb.Errorf(tb.ErrInvalidArgument, "Use both the event and calendar references from Calendar search.")
	}
	anchor, _, err := c.followupCalendarOccurrence(ctx, profile, dst.ID)
	if err != nil {
		return dst, "", unavailable
	}
	item, err := c.reads.AnalyzerUnredactedItem(ctx, dst.ID)
	event, ok := eventPayload(item)
	if err != nil || !ok || calendarRef(item.AccountID, event.CalendarID) != calendar {
		return dst, "", unavailable
	}
	workspace, err := c.calendarWorkspace(profile)
	if err != nil || !slices.ContainsFunc(workspace.Calendars, func(cal workspaceCalendar) bool {
		return cal.Shown && cal.AccountID == item.AccountID && cal.ID == event.CalendarID
	}) {
		return dst, "", unavailable
	}
	dst.Event = &muxAINavigationEvent{
		AccountID: item.AccountID, CalendarID: event.CalendarID, EventID: event.EventID,
		ConversationID: item.ConversationID, Timestamp: item.TS, Start: event.Start, End: max(event.Start, event.End),
		AllDay: event.AllDay, UID: event.UID, Surfaced: c.muxAILinkEventSurfaced(ctx, item),
	}
	return dst, anchor, nil
}
