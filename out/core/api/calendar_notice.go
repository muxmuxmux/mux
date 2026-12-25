package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

const calendarNoticeScope = "calendar.pending_reminders"

type calendarNotice struct {
	ID      int64 `json:"item_id"`
	Start   int64 `json:"start_ts"`
	Minutes int   `json:"minutes"`
}

type calendarReminderAvatarKey struct {
	ItemID     int64  `json:"item_id"`
	ProfileID  string `json:"profile_id"`
	Revision   string `json:"revision"`
	Generation uint64 `json:"generation"`
}

func (c *Core) reminderAvatarKey(item *store.Item, profileID string) calendarReminderAvatarKey {
	digest := sha256.Sum256(item.Payload)
	return calendarReminderAvatarKey{item.ID, profileID, hex.EncodeToString(digest[:]), c.calendarReminderAvatarGeneration.Load()}
}

// calendarReminderAvatarCandidates supplies ahead-of-time Android artwork preparation. Limit
// both the event scan and returned candidates, independently of the reminder timer or replay.
func (c *Core) calendarReminderAvatarCandidates() ([]calendarReminderAvatarKey, error) {
	out := []calendarReminderAvatarKey{}
	now := c.now().UnixMilli()
	on, prefs, _ := c.calendarRemindersOn()
	if !on {
		return out, nil
	}
	const (
		maxScanned  = 64
		maxPrepared = 12
	)
	from := now - time.Minute.Milliseconds()
	through := now + (30 * time.Minute).Milliseconds()
	entries, err := c.Store.EventsBetween(c.ctx, from, now+reminderLead.Milliseconds(), maxScanned)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		var p devicecalendar.Payload
		if item := entry.Item; json.Unmarshal(item.Payload, &p) != nil || p.Cancelled ||
			p.SelfStatus == "declined" || !notifies(prefs, p.CalendarID) || max(p.End, item.TS+1) <= now {
			continue
		}
		for _, minutes := range p.Reminders {
			due := entry.Item.TS - int64(minutes)*time.Minute.Milliseconds()
			if minutes < 0 || due < from || due > through {
				continue
			}
			owner := &store.Conversation{AccountID: entry.Item.AccountID, Kind: store.ConversationKindEvent}
			delivery, _, err := c.deliveryOf(c.ctx, owner, time.UnixMilli(due), false)
			if err != nil {
				return nil, err
			}
			if delivery.Level < store.LevelSilent {
				continue
			}
			out = append(out, c.reminderAvatarKey(entry.Item, delivery.ProfileID))
			break
		}
		if len(out) == maxPrepared {
			break
		}
	}
	return out, nil
}

func (n calendarNotice) key() string {
	return fmt.Sprintf("%d/%d/%d", n.ID, n.Start, n.Minutes)
}

func (c *Core) calendarNoticeEvent(item *store.Item, p *devicecalendar.Payload, n calendarNotice, now int64) (map[string]any, error) {
	if item.TS != n.Start || p.Cancelled || p.SelfStatus == "declined" || max(p.End, item.TS+1) <= now {
		return nil, nil
	}
	// Alerts follow the calendar account. Assigning an attendee's chat to another profile
	// does not change the work calendar's schedule.
	owner := &store.Conversation{AccountID: item.AccountID, Kind: store.ConversationKindEvent}
	delivery, _, err := c.deliveryOf(c.ctx, owner, time.UnixMilli(now), false)
	if err != nil || delivery.Level < store.LevelSilent {
		return nil, err
	}
	event := map[string]any{
		"type": "event.reminder", "category": "calendar", "notice_key": n.key(),
		"item_id": item.ID, "delivery": delivery.Level.String(), "profile_id": delivery.ProfileID,
		"due_ts":          n.Start - int64(n.Minutes)*time.Minute.Milliseconds(),
		"conversation_id": item.ConversationID, "title": p.Title, "start_ts": item.TS, "end_ts": p.End,
		"all_day": p.AllDay, "location": p.Location, "join_url": p.JoinURL, "join_kind": p.JoinKind,
		"minutes": n.Minutes, "avatar_key": c.reminderAvatarKey(item, delivery.ProfileID),
	}
	if account, err := c.Store.GetAccount(c.ctx, item.AccountID); err == nil && account != nil {
		event["network"] = account.Network
	}
	return event, nil
}

// pendingCalendarNotices recovers notices emitted while Android's foreground service was starting.
func (c *Core) pendingCalendarNotices() ([]map[string]any, error) {
	calendarFireMu.Lock()
	defer calendarFireMu.Unlock()
	pending, err := c.Store.Prefs(c.ctx, calendarNoticeScope)
	if err != nil {
		return nil, err
	}
	prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
	if err != nil {
		return nil, err
	}
	now := c.now().UnixMilli()
	out := []map[string]any{}
	for key, raw := range pending {
		var n calendarNotice
		var event map[string]any
		if json.Unmarshal([]byte(raw), &n) == nil && key == n.key() {
			it, err := c.Store.GetItem(c.ctx, n.ID)
			if err != nil {
				return nil, err
			}
			var p devicecalendar.Payload
			if it != nil && it.Kind == "event" && json.Unmarshal(it.Payload, &p) == nil &&
				notifies(prefs, p.CalendarID) && slices.Contains(p.Reminders, n.Minutes) {
				event, err = c.calendarNoticeEvent(it, &p, n, now)
				if err != nil {
					return nil, err
				}
			}
		}
		if event != nil {
			out = append(out, event)
		} else if err = c.Store.SetPref(c.ctx, calendarNoticeScope, key, ""); err != nil {
			return nil, err
		}
	}
	return out, nil
}
