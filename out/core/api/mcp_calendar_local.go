package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/sources/devicecalendar"
	"most/core/store"
	tb "most/core/toolbroker"
)

func ownedLocalCalendarAccount(profile string) string {
	return devicecalendar.AccountID(devicecalendar.NetworkAndroid, "LOCAL", devicecalendar.MuxLocalAccountName(profile))
}

func (c *Core) reviewLocalCalendar(ctx context.Context, call *tb.Call) (*tb.Review, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		Title     string `json:"title"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 120 || strings.ContainsFunc(in.Title, unicode.IsControl) {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrInvalidArgument, "give_a_calendar_name_of", nil)
	}
	if call.Profile == store.EverythingProfile {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrInvalidArgument, "switch_to_global_or_a", nil)
	}
	prefs, err := c.reads.Prefs(ctx, "")
	if err != nil {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrTemporarilyUnavailable, "active_profile_is_unavailable", nil)
	}
	active := prefs["profile.active"]
	if active == "" {
		active = store.GlobalProfile
	}
	if call.Profile != active {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrStaleReview, "switch_back_to_the_profile", nil)
	}
	profile, err := c.reads.GetProfile(ctx, call.Profile)
	if err != nil || profile == nil {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrNotFound, "calendar_profile_is_unavailable", nil)
	}
	accountID := ownedLocalCalendarAccount(profile.ID)
	if !call.AccountAllowed(devicecalendar.NetworkAndroid, accountID) {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrNotFound, "local_calendar_account_is_unavailable", nil)
	}
	detail, _ := json.Marshal(map[string]string{"action": "create_local_calendar", "title": in.Title,
		"profile": profile.Name, "destination": "On this Android phone"})
	summary := mcpToolReview("mux__calendar_create", map[string]any{"title": in.Title})
	return &tb.Review{Summary: summary, Detail: detail,
		Binding: accountID, Networks: []string{devicecalendar.NetworkAndroid}}, nil
}

func (c *Core) registerMuxLocalCalendarTool(b *tb.Broker) {
	calendarCreatePrompt := prompts.MustTool("mux__calendar_create")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.calendar_create_local", Group: tb.GroupCalendar, Title: "Create a calendar on this phone",
		Description: calendarCreatePrompt.Description,
		Input:       calendarCreatePrompt.Input,
		Scopes:      []tb.Scope{tb.ScopeCalendar, muxai.ScopeCalendarCreateLocal}, Interactive: true,
		Approval: tb.ApprovalAlways, Annotations: tb.Annotations{OpenWorld: true}, ShowWhenBlocked: true,
		Prepare: c.reviewLocalCalendar,
		Execute: c.createLocalCalendar,
	})
}

func (c *Core) createLocalCalendar(ctx context.Context, call *tb.Call, reviewed *tb.Review) (*tb.Result, error) {
	if !call.Approved || call.Source != tb.SourceMuxAI {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrApprovalRequired, "approval_required", nil)
	}
	current, err := c.reviewLocalCalendar(ctx, call)
	if err != nil {
		return nil, err
	}
	if reviewed == nil || reviewed.Binding != current.Binding || !bytes.Equal(reviewed.Detail, current.Detail) {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrStaleReview, "calendar_destination_changed_since_review", nil)
	}
	var detail struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(current.Detail, &detail); err != nil {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrInternal, "calendar_review_is_invalid", nil)
	}
	account, err := c.reads.GetAccount(ctx, current.Binding)
	if err != nil {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrTemporarilyUnavailable, "the_local_calendar_account_is_unavailable", nil)
	}
	accounts, _, err := c.reads.ProfileAccounts(ctx, call.Profile)
	if err != nil {
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrTemporarilyUnavailable, "calendar_profile_is_unavailable", nil)
	}
	switch {
	case account != nil && !accounts[current.Binding]:
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrNotFound, "local_calendar_account_is_no", nil)
	case account == nil && call.Profile != store.GlobalProfile && !accounts[current.Binding]:
		// Establish the custom profile claim before the native sync publishes the new provider
		// account. A lost reply can still be followed by a sync, so the claim stays in place.
		if err := c.Store.SetAccountMember(ctx, call.Profile, current.Binding, true); err != nil {
			return nil, mcpToolFailure("mux__calendar_create", tb.ErrTemporarilyUnavailable, "local_calendar_account_could_not", nil)
		}
	}
	done, err := c.mcpCalendarWrite(ctx, call.Source, calendarWrite{OperationID: call.OperationID,
		Action: "create_local_calendar", ProfileID: call.Profile, Title: detail.Title})
	r := &tb.Result{}
	unknown := func() (*tb.Result, error) {
		return r, mcpToolData(r, "mux__calendar_create", "unknown", nil)
	}
	switch {
	case err != nil || done.Error == "unknown":
		return unknown()
	case done.Error == "read_required":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrPermissionMissing, "calendar_read_required", nil)
	case done.Error == "permission_denied":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrPermissionMissing, "calendar_edit_permission_required", nil)
	case done.Error == "expired":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrStaleReview, "calendar_request_expired_ask_again", nil)
	case done.Error == "cancelled":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrCancelled, "calendar_cancelled", nil)
	case done.Error == "profile_changed":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrStaleReview, "profile_changed", nil)
	case done.Error == "unsupported":
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrUnsupported, "device_cannot_create_a_local", nil)
	case !done.OK:
		return nil, mcpToolFailure("mux__calendar_create", tb.ErrUnsupported, "device_rejected", nil)
	case done.CalendarID == "" || done.AccountID != current.Binding:
		return unknown()
	}
	account, err = c.reads.GetAccount(ctx, done.AccountID)
	if err != nil || account == nil || account.Network != devicecalendar.NetworkAndroid ||
		account.LoginID != devicecalendar.MuxLocalAccountName(call.Profile) {
		return unknown()
	}
	calendars, _, err := c.scopedDeviceCalendars(call)
	if err != nil {
		return unknown()
	}
	for _, cal := range calendars {
		if cal.ID == done.CalendarID && cal.AccountID == done.AccountID && cal.Name == detail.Title &&
			cal.AccountType == "LOCAL" && cal.Owner == cal.AccountName && cal.Shown && cal.Writable {
			return r, mcpToolData(r, "mux__calendar_create", "success", map[string]any{"calendar_ref": calendarRef(cal.AccountID, cal.ID), "title": detail.Title})
		}
	}
	return unknown()
}
