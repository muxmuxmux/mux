package api

import (
	"unicode/utf8"

	"most/core/localmx"
	"most/core/networks"
)

func (c *Core) onProfileAbout(e networks.ProfileAboutEvent) {
	if e.Login == nil || e.Network == "" || !utf8.ValidString(e.Text) || len(e.Text) > 4096 {
		return
	}
	accountID := localmx.AccountID(e.Network, e.Login.ID)
	changed, err := c.Store.RecordProfileAbout(c.ctx, accountID, e.Network, e.NativeIDs, e.Text, e.Updated.UnixMilli())
	if err == nil && changed {
		c.publish(map[string]any{"type": "profile.about.changed"})
	}
}
