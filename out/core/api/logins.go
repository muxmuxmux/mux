package api

// The sign-in checklist: accounts this device was told it still needs to link or sign in to. An
// earlier version saved the rows; they stay listed until the user dismisses them (core-api.md).

import (
	"encoding/json"
	"errors"

	"most/core/loginbundle"
)

const loginsChecklistMeta = "logins.checklist"

// LoginItem is one checklist row. It holds no secret.
type LoginItem struct {
	Network   string                `json:"network"`
	Account   string                `json:"account,omitempty"`
	Label     string                `json:"label,omitempty"`
	Treatment loginbundle.Treatment `json:"treatment"`
	// Status: pending or done.
	Status string `json:"status"`
}

func (c *Core) handleLogins(method string, params json.RawMessage) (any, error) {
	switch method {
	case "logins.checklist":
		return c.loginChecklist(), nil
	case "logins.checklist_dismiss":
		p, err := parse[struct {
			Network string `json:"network"`
			Account string `json:"account"`
		}](params)
		if err != nil {
			return nil, err
		}
		return c.dismissLoginChecklist(p.Network, p.Account)
	}
	return nil, errors.New("unknown method")
}

func (c *Core) otherItem(o loginbundle.Other) LoginItem {
	// The table on this device decides, so a newer classification is never weakened by an older row.
	t, known := loginbundle.TreatmentOf(o.Network)
	if !known || t == loginbundle.Copy {
		t = o.Treatment
	}
	if t == loginbundle.Copy {
		t = loginbundle.Reauth
	}
	item := LoginItem{Network: o.Network, Account: o.Account, Label: o.Label, Treatment: t, Status: "pending"}
	if c.networkHasAccount(o.Network) {
		item.Status = "done"
	}
	return item
}

func (c *Core) networkHasAccount(network string) bool {
	list, err := c.Store.ListAccountsByNetwork(c.ctx, network)
	return err == nil && len(list) > 0
}

func (c *Core) savedChecklist() []loginbundle.Other {
	raw, err := c.Store.Meta(c.ctx, loginsChecklistMeta)
	var list []loginbundle.Other
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	return list
}

func (c *Core) loginChecklist() []LoginItem {
	out := []LoginItem{}
	for _, o := range c.savedChecklist() {
		out = append(out, c.otherItem(o))
	}
	return out
}

func (c *Core) dismissLoginChecklist(network, account string) ([]LoginItem, error) {
	list := c.savedChecklist()
	kept := list[:0]
	for _, o := range list {
		if o.Network != network || o.Account != account {
			kept = append(kept, o)
		}
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	if err = c.Store.SetMeta(c.ctx, loginsChecklistMeta, string(raw)); err != nil {
		return nil, err
	}
	return c.loginChecklist(), nil
}
