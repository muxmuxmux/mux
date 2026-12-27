package api

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"most/core/store"
)

func (c *Core) followupTriggerVisible(ctx context.Context, profile string, t store.InboxFollowupTrigger) bool {
	if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
		return false
	}
	if t.ConversationID != 0 {
		cv, err := c.reads.GetConversation(ctx, t.ConversationID)
		members, merr := c.reads.LoadMembership(ctx)
		if err != nil || merr != nil || !c.followupConversationAllowed(cv, members, profile) || cv.AccountID != t.AccountID ||
			cv.NativeID == "" || cv.NativeID != t.ConversationNative {
			return false
		}
	} else if t.AccountID != "" {
		visible, all, err := c.reads.ProfileAccounts(ctx, profile)
		if err != nil || (!all && !visible[t.AccountID]) {
			return false
		}
	}
	if t.AccountID != "" {
		a, err := c.reads.GetAccount(ctx, t.AccountID)
		if err != nil || a == nil {
			return false
		}
	}
	if t.CalendarEventID != 0 {
		anchor, at, err := c.followupCalendarOccurrence(ctx, profile, t.CalendarEventID)
		if err != nil || anchor != t.CalendarAnchor || at != t.AlarmAt {
			return false
		}
	}
	return true
}

func (c *Core) validateFollowupTrigger(ctx context.Context, profile string, t *store.InboxFollowupTrigger) error {
	if t.ID < 0 || (t.ID == 0 && t.Revision != 0) || (t.ID > 0 && t.Revision <= 0) ||
		t.StartsAt < 0 || t.ExpiresAt < 0 || (t.ExpiresAt > 0 && t.ExpiresAt <= t.StartsAt) ||
		t.AlarmAt < 0 || t.ConversationID < 0 || t.CalendarEventID < 0 {
		return errors.New("invalid follow-up trigger bounds")
	}
	hasPattern := false
	for _, p := range []*store.InboxFollowupPattern{t.From, t.To, t.CC, t.Subject, t.Body} {
		if p == nil {
			continue
		}
		hasPattern = true
		if strings.TrimSpace(p.Value) == "" || len(p.Value) > 512 {
			return errors.New("invalid follow-up trigger pattern")
		}
		switch p.Kind {
		case "literal":
		case "regex":
			if _, err := regexp.Compile(p.Value); err != nil {
				return errors.New("invalid follow-up trigger regex")
			}
		default:
			return errors.New("invalid follow-up trigger pattern kind")
		}
	}
	switch t.Kind {
	case "arrival":
		if t.AlarmAt != 0 || t.CalendarEventID != 0 || (t.ConversationID == 0 && t.AccountID == "" && !hasPattern) {
			return errors.New("configure an arrival trigger condition")
		}
	case "alarm":
		if hasPattern || t.ConversationID != 0 || t.AccountID != "" || (t.AlarmAt == 0 && t.CalendarEventID == 0) {
			return errors.New("select one exact alarm occurrence")
		}
	case "manual":
		if hasPattern || t.ConversationID != 0 || t.AccountID != "" || t.AlarmAt != 0 || t.CalendarEventID != 0 {
			return errors.New("manual triggers do not take arrival or alarm conditions")
		}
	default:
		return errors.New("invalid follow-up trigger kind")
	}
	if t.ConversationID != 0 {
		cv, err := c.reads.GetConversation(ctx, t.ConversationID)
		if err != nil {
			return err
		}
		if cv == nil || cv.NativeID == "" || t.AccountID != "" && t.AccountID != cv.AccountID {
			return errInboxFollowupSource
		}
		t.AccountID, t.ConversationNative = cv.AccountID, cv.NativeID
	}
	if t.CalendarEventID > 0 {
		anchor, at, err := c.followupCalendarOccurrence(ctx, profile, t.CalendarEventID)
		if err != nil {
			return err
		}
		if t.AlarmAt != 0 && at != t.AlarmAt {
			return errors.New("calendar occurrence changed")
		}
		t.CalendarAnchor, t.AlarmAt = anchor, at
	}
	if t.AlarmAt > 0 && (t.AlarmAt < t.StartsAt || t.ExpiresAt > 0 && t.AlarmAt >= t.ExpiresAt) {
		return errors.New("alarm is outside trigger bounds")
	}
	if !c.followupTriggerVisible(ctx, profile, *t) {
		return errInboxFollowupSource
	}
	return nil
}

func (c *Core) handleFollowupTriggers(ctx context.Context, profile, method string, p inboxFollowupParams) (any, error) {
	f, err := c.reads.InboxFollowup(ctx, profile, p.ID)
	if err != nil {
		return nil, err
	}
	if method == "followups.triggers" {
		triggers, err := c.reads.InboxFollowupTriggers(ctx, profile, p.ID)
		if err != nil {
			return nil, err
		}
		return slicesVisibleTriggers(c, ctx, profile, triggers), nil
	}
	if f.Revision != p.ExpectedRevision {
		return nil, store.ErrInboxFollowupRevision
	}
	var t store.InboxFollowupTrigger
	remove := method == "followups.remove_trigger"
	if remove {
		if p.TriggerID <= 0 {
			return nil, store.ErrInboxFollowupMissing
		}
		t.ID = p.TriggerID
	} else {
		if p.Trigger == nil {
			return nil, errors.New("provide a trigger configuration")
		}
		t = *p.Trigger
		if err := c.validateFollowupTrigger(ctx, profile, &t); err != nil {
			return nil, err
		}
	}
	t, err = c.Store.SaveInboxFollowupTrigger(ctx, profile, f.ID, f.Revision, c.now().UnixMilli(), t, remove)
	if err != nil {
		return nil, err
	}
	c.publishFollowupChanged(profile, f.ID, f.Revision+1)
	c.publishNextTimer()
	return t, nil
}

func slicesVisibleTriggers(c *Core, ctx context.Context, profile string, triggers []store.InboxFollowupTrigger) []store.InboxFollowupTrigger {
	out := make([]store.InboxFollowupTrigger, 0, len(triggers))
	for _, t := range triggers {
		if c.followupTriggerVisible(ctx, profile, t) {
			out = append(out, t)
		}
	}
	return out
}
