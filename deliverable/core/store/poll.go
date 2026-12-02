package store

import (
	"bytes"
	"encoding/json"
	"slices"
)

// Relation types of poll votes and poll ends (chat-networks.md "Polls").
const (
	RelationVote    = "vote"
	RelationPollEnd = "poll_end"
)

// Poll is a poll message's question, options and the live results the network delivered
// (chat-networks.md "Polls"). Results come only from votes that arrived; mux never votes.
type Poll struct {
	Question      string       `json:"question"`
	Options       []PollOption `json:"options"`
	MaxSelections int          `json:"max_selections,omitempty"`
	// Undisclosed polls hide results until they close.
	Undisclosed bool `json:"undisclosed,omitempty"`
	// Voters counts the people whose latest vote selects at least one option.
	Voters int  `json:"voters"`
	Closed bool `json:"closed,omitempty"`
}

type PollOption struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Votes int    `json:"votes"`
	// Mine marks the user's own current choice, voted from the network's own app.
	Mine bool `json:"mine,omitempty"`
}

type pollStartContent struct {
	Poll *struct {
		Kind          string `json:"kind"`
		MaxSelections int    `json:"max_selections"`
		Question      struct {
			Text string `json:"org.matrix.msc1767.text"`
			Body string `json:"body"`
		} `json:"question"`
		Answers []struct {
			ID   string `json:"id"`
			Text string `json:"org.matrix.msc1767.text"`
			Body string `json:"body"`
		} `json:"answers"`
	} `json:"org.matrix.msc3381.poll.start"`
	NewContent json.RawMessage `json:"m.new_content"`
}

// PollOf reads a poll start from event content, an edit's m.new_content included, or nil.
// Bridges put it on m.room.message events too (WhatsApp and Signal) or on their own poll.start type.
func PollOf(content []byte) *Poll {
	if !bytes.Contains(content, []byte("org.matrix.msc3381.poll.start")) {
		return nil
	}
	var c pollStartContent
	if json.Unmarshal(content, &c) != nil {
		return nil
	}
	if len(c.NewContent) > 0 {
		if p := PollOf(c.NewContent); p != nil {
			return p
		}
	}
	if c.Poll == nil {
		return nil
	}
	p := &Poll{Question: c.Poll.Question.Text, MaxSelections: c.Poll.MaxSelections, Options: []PollOption{},
		Undisclosed: c.Poll.Kind == "org.matrix.msc3381.poll.undisclosed" || c.Poll.Kind == "m.poll.undisclosed"}
	if p.Question == "" {
		p.Question = c.Poll.Question.Body
	}
	for _, a := range c.Poll.Answers {
		text := a.Text
		if text == "" {
			text = a.Body
		}
		if a.ID != "" {
			p.Options = append(p.Options, PollOption{ID: a.ID, Text: text})
		}
	}
	if p.Question == "" && len(p.Options) == 0 {
		return nil
	}
	return p
}

// PollAnswers reads a poll response's selected option IDs. An empty list withdraws the vote.
func PollAnswers(content []byte) ([]string, bool) {
	var c struct {
		Unstable *struct {
			Answers []string `json:"answers"`
		} `json:"org.matrix.msc3381.poll.response"`
		Stable *struct {
			Answers []string `json:"answers"`
		} `json:"m.selections"`
	}
	if json.Unmarshal(content, &c) != nil {
		return nil, false
	}
	switch {
	case c.Unstable != nil:
		return c.Unstable.Answers, true
	case c.Stable != nil:
		return c.Stable.Answers, true
	}
	return nil, false
}

// pollTally collects each voter's latest selection for one poll, in arrival order.
type pollTally struct {
	order []string
	votes map[string][]string
	mine  string
}

func (t *pollTally) add(voter string, fromMe bool, answers []string) {
	if t.votes == nil {
		t.votes = map[string][]string{}
	}
	if _, seen := t.votes[voter]; !seen {
		t.order = append(t.order, voter)
	}
	t.votes[voter] = answers
	if fromMe {
		t.mine = voter
	}
}

// apply counts the votes into the poll's options. Answers naming no known option are ignored, as
// are repeats of one option in one vote; a vote is capped at the poll's max selections.
func (t *pollTally) apply(p *Poll) {
	for i := range p.Options {
		p.Options[i].Votes, p.Options[i].Mine = 0, false
	}
	p.Voters = 0
	for _, voter := range t.order {
		var counted []string
		for _, a := range t.votes[voter] {
			if slices.Contains(counted, a) || p.MaxSelections > 0 && len(counted) >= p.MaxSelections {
				continue
			}
			i := slices.IndexFunc(p.Options, func(o PollOption) bool { return o.ID == a })
			if i < 0 {
				continue
			}
			counted = append(counted, a)
			p.Options[i].Votes++
			if voter == t.mine {
				p.Options[i].Mine = true
			}
		}
		if len(counted) > 0 {
			p.Voters++
		}
	}
}
