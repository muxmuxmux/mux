package api

import (
	"encoding/json"
	"errors"
	"time"
)

func (c *Core) handleCalendarDeliveries(method string, params json.RawMessage) (any, error) {
	p, err := parse[struct {
		ProfileID      string `json:"profile_id"`
		From           int64  `json:"from"`
		To             int64  `json:"to"`
		Zone           string `json:"zone"`
		ConversationID int64  `json:"conversation_id"`
	}](params)
	if err != nil {
		return nil, err
	}
	zone, err := time.LoadLocation(p.Zone)
	if p.Zone == "" || err != nil {
		return nil, errors.New("invalid Calendar display time zone")
	}
	if method == "calendar.delivery_estimates" {
		if p.ConversationID != 0 || p.From < 0 || p.To <= p.From || p.To-p.From > (734*24*time.Hour).Milliseconds() {
			return nil, errors.New("invalid delivery estimate interval")
		}
	}
	if method == "calendar.delivery_estimate" && p.ConversationID <= 0 {
		return nil, errors.New("invalid delivery conversation")
	}

	estimates, err := c.reads.CalendarDeliveryEstimates(c.ctx, p.ProfileID, p.From, p.To, c.now(), c.location(), zone)
	if err != nil {
		return nil, err
	}
	if method == "calendar.delivery_estimate" {
		for _, entry := range estimates {
			if entry.ConversationID == p.ConversationID {
				return entry, nil
			}
		}
		return nil, nil
	}
	return estimates, nil
}
