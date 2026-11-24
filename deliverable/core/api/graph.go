package api

import (
	"encoding/json"
	"strings"

	"most/core/graph"
)

// Graph (graph.md): the optional layer of facts about people and the Today feed. The API only asks
// Graph for things when the UI does, and hands it the extra card fields while it is on; nothing
// else in the core consults it.

// openGraph opens Graph beside the main store. A Graph that fails to open is left off: chat never
// depends on it.
func (c *Core) openGraph() {
	g, err := graph.New(c.cfg.DataDir, c.db.RawDB)
	if err != nil {
		c.log.Err(err).Msg("Failed to open Graph; it stays off")
	}
	if g != nil {
		g.Location = c.location
	}
	c.graph = g
}

func (c *Core) graphChanged() { c.publish(map[string]any{"type": "graph.changed"}) }

// graphCards hands the address book's Graph fields to Graph while it is on (graph.md "Card
// facts"); while it is off they are discarded.
func (c *Core) graphCards(network string, params json.RawMessage) {
	if c.graph == nil || !c.graph.On() {
		return
	}
	p, err := parse[struct {
		Contacts []struct {
			Key       string              `json:"key"`
			Events    []graph.CardEvent   `json:"events"`
			Addresses []graph.CardAddress `json:"addresses"`
			Company   string              `json:"company"`
			Title     string              `json:"title"`
		} `json:"contacts"`
	}](params)
	if err != nil {
		return
	}
	cards := make([]graph.ContactCard, 0, len(p.Contacts))
	for _, ct := range p.Contacts {
		if strings.TrimSpace(ct.Key) == "" {
			continue
		}
		cards = append(cards, graph.ContactCard{NativeID: "device/" + ct.Key, Events: ct.Events, Addresses: ct.Addresses,
			Company: ct.Company, Title: ct.Title})
	}
	res, err := c.graph.IngestCards(c.ctx, network, network+":device", cards)
	if err != nil {
		c.log.Err(err).Msg("Graph failed to read contact cards")
		return
	}
	if res.Changed > 0 || res.Removed > 0 {
		c.log.Info().Int("cards", res.Cards).Int("changed", res.Changed).Int("removed", res.Removed).Msg("Graph read contact cards")
		c.graphChanged()
	}
}

// graphStatus is Graph's settings screen.
type graphStatus struct {
	State   string               `json:"state"`
	HasData bool                 `json:"has_data"`
	Sources []graph.Source       `json:"sources"`
	Hidden  []graph.HiddenPerson `json:"hidden"`
}

func (c *Core) graphStatus() (*graphStatus, error) {
	st := &graphStatus{State: c.graph.State(), HasData: c.graph.HasData(), Sources: c.graph.SourceList(c.ctx)}
	hidden, err := c.graph.HiddenPeople(c.ctx)
	if err != nil {
		return nil, err
	}
	st.Hidden = hidden
	return st, nil
}

func (c *Core) handleGraph(method string, params json.RawMessage) (result any, ok bool, err error) {
	if !strings.HasPrefix(method, "graph.") {
		return nil, false, nil
	}
	ok = true
	if c.graph == nil {
		if method == "graph.status" {
			return &graphStatus{State: graph.StateOff, Sources: []graph.Source{}, Hidden: []graph.HiddenPerson{}}, ok, nil
		}
		return nil, ok, graph.ErrOff
	}
	ctx := c.ctx
	switch method {
	case "graph.status":
		st, err := c.graphStatus()
		return st, ok, err

	case "graph.set_state":
		p, err := parse[struct {
			State string `json:"state"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		was := c.graph.State()
		if err = c.graph.SetState(ctx, p.State); err != nil {
			return nil, ok, err
		}
		c.log.Info().Str("from", was).Str("to", c.graph.State()).Msg("Graph state changed")
		if p.State == graph.StateOn && was != graph.StateOn {
			// Card facts arrive at once instead of at the next address-book change (graph.md "On and off").
			c.publish(map[string]any{"type": "graph.reread_contacts"})
		}
		c.graphChanged()
		st, err := c.graphStatus()
		return st, ok, err

	case "graph.source.set":
		p, err := parse[struct {
			ID string `json:"id"`
			On bool   `json:"on"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.SetSourceOn(ctx, p.ID, p.On); err != nil {
			return nil, ok, err
		}
		if p.On && p.ID == graph.SourceContacts {
			c.publish(map[string]any{"type": "graph.reread_contacts"})
		}
		c.graphChanged()
		st, err := c.graphStatus()
		return st, ok, err

	case "graph.forget":
		p, err := parse[struct {
			Source string `json:"source"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.Forget(ctx, p.Source); err != nil {
			return nil, ok, err
		}
		c.log.Info().Str("source", p.Source).Msg("Graph forgot a source")
		c.graphChanged()
		st, err := c.graphStatus()
		return st, ok, err

	case "graph.today":
		feed, err := c.graph.Today(ctx)
		return feed, ok, err

	case "graph.seen":
		p, err := parse[struct {
			Keys []string `json:"keys"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.Seen(ctx, p.Keys); err != nil {
			return nil, ok, err
		}
		c.graphChanged()
		return nil, ok, nil

	case "graph.act":
		p, err := parse[struct {
			Key    string `json:"key"`
			Action string `json:"action"`
			LastTS int64  `json:"last_ts"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.Act(ctx, p.Key, p.Action, p.LastTS); err != nil {
			return nil, ok, err
		}
		c.graphChanged()
		return nil, ok, nil

	case "graph.hide_person":
		p, err := parse[struct {
			PersonID int64 `json:"person_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.HidePerson(ctx, p.PersonID); err != nil {
			return nil, ok, err
		}
		c.graphChanged()
		return nil, ok, nil

	case "graph.show_person":
		p, err := parse[struct {
			Identities []string `json:"identities"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.graph.ShowPerson(ctx, p.Identities); err != nil {
			return nil, ok, err
		}
		c.graphChanged()
		st, err := c.graphStatus()
		return st, ok, err

	case "graph.places":
		p, err := parse[struct {
			Query string `json:"query"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		places, err := c.graph.Places(ctx, p.Query)
		return places, ok, err

	case "graph.facts":
		p, err := parse[struct {
			PersonID int64 `json:"person_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		facts, err := c.graph.PersonFacts(ctx, p.PersonID)
		return facts, ok, err
	}
	return nil, false, nil
}
