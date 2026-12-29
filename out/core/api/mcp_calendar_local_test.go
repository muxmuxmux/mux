package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/sources/devicecalendar"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAICalendarToolCatalogMatchesNativeHostAndPolicy(t *testing.T) {
	fixture := newMCPFixture(t)
	for _, tc := range []struct {
		name    string
		cfg     Config
		present bool
	}{
		{"Android with Steam", Config{AndroidHost: true, SteamAndroid: true}, true},
		{"Android without Steam", Config{AndroidHost: true}, true},
		{"Mac", Config{MacHost: true}, false},
		{"headless", Config{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture.c.cfg = tc.cfg
			broker := fixture.c.newBroker()
			for _, test := range []struct {
				source       tb.Source
				decision     tb.Decision
				event, local bool
				missingScope bool
			}{
				{tb.SourceMuxAI, tb.DecisionAllow, tc.present, tc.present, false},
				{tb.SourceMuxAI, tb.DecisionAsk, tc.present, tc.present, false},
				{tb.SourceMuxAI, tb.DecisionNever, tc.present, tc.present, false},
				{tb.SourceMuxAI, tb.DecisionAllow, false, false, true},
				{tb.SourceMuxAIBackground, tb.DecisionAllow, tc.present, false, false},
				{tb.SourceMuxAIBackground, tb.DecisionNever, false, false, false},
				{tb.SourceMCPClient, tb.DecisionAllow, true, false, false},
				{tb.SourceMCPClient, tb.DecisionNever, false, false, false},
			} {
				scopes := []tb.Scope{tb.ScopeCalendar}
				if !test.missingScope {
					scopes = append(scopes, tb.ScopeCalendarCreate, muxai.ScopeCalendarCreateLocal)
				}
				principal, err := broker.Open(tb.Session{Source: test.source, ID: t.Name(),
					Grant: tb.Grant{Profiles: []string{store.GlobalProfile}, Scopes: scopes,
						Policy: tb.Policy{tb.GroupCalendar: test.decision}}})
				if err != nil {
					t.Fatal(err)
				}
				tools, err := broker.List(context.Background(), principal)
				if err != nil {
					t.Fatal(err)
				}
				event := slices.ContainsFunc(tools, func(d tb.Descriptor) bool { return d.Name == "mux.calendar_create" })
				local := slices.ContainsFunc(tools, func(d tb.Descriptor) bool { return d.Name == "mux.calendar_create_local" })
				if event != test.event || local != test.local {
					t.Fatalf("%+v: event = %t, local = %t", test, event, local)
				}
				if tc.present && test.source == tb.SourceMuxAI && test.decision == tb.DecisionNever {
					for _, name := range []string{"mux.calendar_create", "mux.calendar_create_local"} {
						r := broker.Propose(context.Background(), principal, name, json.RawMessage(`{"profile_id":"global"}`))
						if r.Error == nil || !r.Error.PolicyBlocked || r.Proposal != nil {
							t.Fatalf("blocked %s was not refused by policy: %+v", name, r)
						}
					}
				}
			}
		})
	}
}

func TestMuxAICreateLocalCalendarRequiresExactIntentAndScopedReadback(t *testing.T) {
	f := newMCPFixture(t)
	f.c.cfg.AndroidHost = true
	f.c.cfg.SteamAndroid = true
	f.c.broker = f.c.newBroker()
	ctx := context.Background()
	profile, err := f.s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetPref(ctx, "", "profile.active", profile.ID); err != nil {
		t.Fatal(err)
	}
	g := tb.Grant{Profiles: []string{profile.ID}, AllAccounts: true,
		Scopes: []tb.Scope{tb.ScopeCalendar, tb.ScopeCalendarCreate, muxai.ScopeCalendarCreateLocal},
		Policy: tb.Policy{tb.GroupCalendar: tb.DecisionAllow}}
	open := func(intent string) tb.Principal {
		p, err := f.c.broker.Open(tb.Session{Source: tb.SourceMuxAI, ID: intent, Grant: g})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.c.broker.SetIntent(p, muxai.DeriveIntent(intent).BrokerScopes()); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const tool = "mux.calendar_create_local"
	args := map[string]any{"profile_id": profile.ID, "title": "Project Work"}
	for _, text := range []string{"Create an event on my calendar", "Create a calendar event", "Add a planning event", "Create a Google calendar",
		"Create a calendar named Project Work in Google Calendar", "How do I create a local calendar?"} {
		r := f.call(t, open(text), tool, args)
		if r.Error == nil || r.Error.Class != tb.ErrApprovalRequired {
			t.Fatalf("%q allowed a local calendar: %+v", text, r)
		}
	}
	if intent := muxai.DeriveIntent("Add a calendar event called Planning"); !intent.Allows(string(tb.ScopeCalendarCreate)) ||
		intent.Allows(string(muxai.ScopeCalendarCreateLocal)) {
		t.Fatalf("adding an event requires only event intent: %+v", intent)
	}
	if r := f.call(t, f.open(t, g), tool, args); r.Error == nil || r.Error.Class != tb.ErrNotFound {
		t.Fatalf("external MCP saw the local calendar tool: %+v", r)
	}
	accountID := ownedLocalCalendarAccount(profile.ID)
	var received calendarWrite
	var hostCalls int
	f.c.mcp.calendarWrite = func(w calendarWrite) (calendarWriteDone, error) {
		hostCalls++
		received = w
		scoped, _, err := f.s.ProfileAccounts(ctx, profile.ID)
		if err != nil || !scoped[accountID] {
			t.Fatalf("profile claim missing before the host wrote: %v", err)
		}
		done := calendarWriteDone{OperationID: w.OperationID, OK: true, CalendarID: "7", AccountID: accountID}
		if hostCalls == 1 {
			// A provider acknowledgement alone cannot confirm the calendar in Mux.
			return done, nil
		}
		accountName := strings.TrimPrefix(accountID, "androidcalendar:LOCAL/")
		calendars := []devicecalendar.Calendar{{ID: "7", Name: w.Title, Visible: true, Access: 700,
			AccountName: accountName, Owner: accountName, AccountType: "LOCAL"}}
		now := time.Now()
		req := devicecalendar.Request{Network: devicecalendar.NetworkAndroid, Calendars: calendars,
			WindowStart: now.Add(-time.Hour).UnixMilli(), WindowEnd: now.Add(time.Hour).UnixMilli()}
		raw, _ := json.Marshal(req)
		if _, _, err := f.c.handleCalendar("calendar.device_sync", raw); err != nil {
			t.Fatal(err)
		}
		return done, nil
	}
	p := open("Please create a device-local calendar named Project Work")
	eventArgs := map[string]any{"profile_id": profile.ID, "title": "Project Work", "calendar_ref": "account|7",
		"start": "2026-12-12T09:00:00-05:00", "end": "2026-12-12T09:30:00-05:00", "timezone": "America/Toronto"}
	if r := f.call(t, p, tool, eventArgs); r.Error == nil || r.Error.Class != tb.ErrInvalidArgument || hostCalls != 0 {
		t.Fatalf("collection action accepted event arguments: %+v, host calls=%d", r, hostCalls)
	}
	if r := f.call(t, p, tool, args); r.Error != nil || !strings.Contains(string(r.Data), `"status":"unknown"`) {
		t.Fatalf("unverified provider write = %+v %s", r.Error, r.Data)
	}
	p = open("Create a calendar named Project Work")
	r := f.call(t, p, tool, args)
	if r.Error != nil || r.Proposal != nil || hostCalls != 2 || received.Action != "create_local_calendar" ||
		received.ProfileID != profile.ID || received.Title != "Project Work" || received.OperationID == "" ||
		!strings.Contains(string(r.Data), calendarRef(accountID, "7")) {
		t.Fatalf("explicit local calendar = %+v %s host calls=%d write=%+v", r.Error, r.Data, hostCalls, received)
	}
	global, err := f.c.calendarWorkspace(store.GlobalProfile)
	if err != nil || len(global.Calendars) != 0 {
		t.Fatalf("unrelated Global calendar workspace: %+v %v", global, err)
	}
}

func TestMuxAICreateLocalCalendarAskDispatchesOnlyAfterApproval(t *testing.T) {
	f := newMCPFixture(t)
	f.c.cfg.AndroidHost, f.c.cfg.SteamAndroid = true, true
	f.c.broker = f.c.newBroker()
	ctx := context.Background()
	p, err := f.c.broker.Open(tb.Session{Source: tb.SourceMuxAI, ID: "ask-local-calendar", Grant: tb.Grant{
		Profiles: []string{store.GlobalProfile}, AllAccounts: true,
		Scopes: []tb.Scope{tb.ScopeCalendar, muxai.ScopeCalendarCreateLocal},
		Policy: tb.Policy{tb.GroupCalendar: tb.DecisionAsk},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.c.broker.SetIntent(p, muxai.DeriveIntent("Create a calendar named Planning").BrokerScopes()); err != nil {
		t.Fatal(err)
	}
	var writes []calendarWrite
	f.c.mcp.calendarWrite = func(w calendarWrite) (calendarWriteDone, error) {
		writes = append(writes, w)
		return calendarWriteDone{OperationID: w.OperationID, Error: "unknown"}, nil
	}
	const tool = "mux.calendar_create_local"
	args, _ := json.Marshal(map[string]string{"profile_id": store.GlobalProfile, "title": "Planning"})
	r := f.c.broker.Propose(ctx, p, tool, args)
	if r.Error != nil || r.Proposal == nil || len(writes) != 0 {
		t.Fatalf("Calendar Ask did not wait for an approval: %+v, writes=%d", r, len(writes))
	}
	proposal, ok := f.c.broker.Proposal(r.Proposal.ID)
	if !ok || proposal.Group != tb.GroupCalendar ||
		!strings.Contains(string(proposal.Review.Detail), `"title":"Planning"`) {
		t.Fatalf("review does not show the exact calendar: %+v", proposal)
	}
	ref, approveErr := f.c.broker.Approve(r.Proposal.ID)
	if approveErr != nil {
		t.Fatal(approveErr)
	}
	if out := f.c.broker.Invoke(ctx, p, tool, args, ref); out.Error != nil || len(writes) != 1 ||
		writes[0].Title != "Planning" || writes[0].Action != "create_local_calendar" || writes[0].ProfileID != store.GlobalProfile {
		t.Fatalf("approved Calendar did not dispatch exactly once: %+v, writes=%d", out, len(writes))
	}
	f.c.broker.Invoke(ctx, p, tool, args, ref)
	if len(writes) != 1 {
		t.Fatalf("replayed approval dispatched %d writes", len(writes))
	}
}
