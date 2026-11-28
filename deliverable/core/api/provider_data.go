package api

import "encoding/json"

func (c *Core) handleProviderData(method string, params json.RawMessage) (any, error) {
	p, err := parse[struct {
		ProfileID  string `json:"profile_id"`
		AccountID  string `json:"account_id"`
		Collection string `json:"collection"`
		Scope      string `json:"scope"`
		After      string `json:"after"`
		Limit      int    `json:"limit"`
	}](params)
	if err != nil {
		return nil, err
	}
	if method == "data.source_coverage" {
		return c.reads.ProviderSourceCoverage(c.ctx, p.ProfileID, p.AccountID)
	}
	return c.reads.ProviderSourceRecords(c.ctx, p.ProfileID, p.AccountID, p.Collection, p.Scope, p.After, p.Limit)
}
