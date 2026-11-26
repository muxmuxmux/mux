package api

import (
	"encoding/json"
	"errors"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

type workspaceCalendar struct {
	devicecalendar.Calendar
	AccountID string `json:"account_id"`
	Shown     bool   `json:"shown"`
	Writable  bool   `json:"writable"`
}

type calendarWorkspace struct {
	Calendars []workspaceCalendar `json:"calendars"`
	DefaultID string              `json:"default_id"`
}

func (c *Core) handleCalendarWorkspace(method string, params json.RawMessage) (*calendarWorkspace, error) {
	p, err := parse[struct {
		ProfileID string `json:"profile_id"`
		ID        string `json:"id"`
		On        bool   `json:"on"`
	}](params)
	if err != nil {
		return nil, err
	}
	scope := p.ProfileID
	if scope == "" {
		scope = store.EverythingProfile
	}
	out, err := c.calendarWorkspace(scope)
	if err != nil || method == "calendar.workspace" {
		return out, err
	}
	for _, cal := range out.Calendars {
		if cal.ID != p.ID {
			continue
		}
		prefScope := "calendar.workspace/" + scope
		switch method {
		case "calendar.workspace_visibility":
			v := "off"
			if p.On {
				v = "on"
			}
			err = c.Store.SetPref(c.ctx, prefScope, "show/"+cal.ID, v)
		case "calendar.workspace_default":
			if !cal.Writable || !cal.Shown {
				return nil, errors.New("choose a visible writable calendar")
			}
			err = c.Store.SetPref(c.ctx, prefScope, "default", cal.ID)
		}
		if err != nil {
			return nil, err
		}
		return c.calendarWorkspace(scope)
	}
	return nil, errors.New("calendar is unavailable in this profile")
}

func (c *Core) calendarWorkspace(profileID string) (*calendarWorkspace, error) {
	ctx := c.ctx
	accounts, all, err := c.Store.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	sourcePrefs, err := c.Store.Prefs(ctx, devicecalendar.PrefScope)
	if err != nil {
		return nil, err
	}
	profilePrefs, err := c.Store.Prefs(ctx, "calendar.workspace/"+profileID)
	if err != nil {
		return nil, err
	}
	const network = devicecalendar.NetworkAndroid
	var calendars []devicecalendar.Calendar
	if _, err := c.Store.SourceStateJSON(ctx, network, "calendars", &calendars); err != nil {
		return nil, err
	}
	out := &calendarWorkspace{Calendars: []workspaceCalendar{}}
	for _, cal := range calendars {
		accountID := devicecalendar.AccountID(network, cal.AccountType, cal.AccountName)
		if !all && !accounts[accountID] {
			continue
		}
		shown := devicecalendar.Included(cal, sourcePrefs)
		if v := profilePrefs["show/"+cal.ID]; v != "" {
			shown = v == "on"
		}
		writable := cal.Access >= 500
		out.Calendars = append(out.Calendars, workspaceCalendar{cal, accountID, shown, writable})
		if shown && writable && (out.DefaultID == "" || cal.ID == profilePrefs["default"]) {
			out.DefaultID = cal.ID
		}
	}
	return out, nil
}
