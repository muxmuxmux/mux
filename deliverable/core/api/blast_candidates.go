package api

import (
	"errors"
	"strings"

	"most/core/store"
)

type blastCandidateParams struct {
	ThreadIDs []string         `json:"thread_ids"`
	Channels  map[string]int64 `json:"channels"`
}

// blastCandidates resolves selectable lanes without saving any membership or send review.
func (c *Core) blastCandidates(p blastCandidateParams) (map[string]any, error) {
	rows := []*broadcastPreviewRecipient{}
	seen := map[string]int64{}
	for _, input := range p.ThreadIDs {
		kind, threadID, err := store.ParseThreadID(input)
		if err != nil || threadID <= 0 {
			return nil, errors.New("choose an existing person or group")
		}
		tid, chosen := input, p.Channels[input]
		if kind == 'c' {
			conv, err := c.Store.GetConversation(c.ctx, threadID)
			if err != nil {
				return nil, err
			}
			if conv != nil && conv.Kind == "group" && conv.ThreadGroupID != nil {
				tid = store.ConversationThreadID(*conv.ThreadGroupID)
				if chosen == 0 {
					chosen = p.Channels[tid]
				}
			}
		}
		if old, duplicate := seen[tid]; duplicate {
			if old != chosen && chosen != 0 {
				return nil, errors.New("choose one route for each Blast destination")
			}
			continue
		}
		seen[tid] = chosen
		row, err := c.blastRouteOptions(tid, chosen)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return map[string]any{"recipients": rows}, nil
}

func (c *Core) blastRouteOptions(tid string, chosen int64) (*broadcastPreviewRecipient, error) {
	row, err := c.blastRecipient(c.ctx, tid, chosen, false)
	if err != nil {
		return nil, err
	}
	unverified := row.Channels
	row.Channels = []broadcastChannel{}
	var selected broadcastChannel
	name, avatar := row.Name, row.Avatar
	for _, ch := range unverified {
		candidate := *row
		candidate.ConversationID, candidate.Network, candidate.AccountID = ch.ConversationID, ch.Network, ch.AccountID
		lane, err := c.blastLane(c.ctx, &candidate, "")
		if err != nil {
			return nil, err
		}
		if lane == nil {
			if ch.ConversationID == row.ConversationID {
				row.Reason = candidate.Reason
			}
			continue
		}
		row.Channels = append(row.Channels, ch)
		if ch.ConversationID == chosen || chosen == 0 &&
			(selected.ConversationID == 0 || ch.LastSentTS > selected.LastSentTS ||
				ch.LastSentTS == selected.LastSentTS && ch.LastActivityTS > selected.LastActivityTS) {
			selected = ch
			name, avatar = candidate.Name, candidate.Avatar
		}
	}
	row.ConversationID, row.Network, row.AccountID = selected.ConversationID, selected.Network, selected.AccountID
	row.Eligible = selected.ConversationID != 0
	if row.Eligible {
		row.Reason, row.Name, row.Avatar = "", name, avatar
	} else if row.Reason == "" {
		row.Reason = "No verified existing Blast route"
	}
	return row, nil
}

type blastTemplateExample struct {
	AvailableTokens []string              `json:"available_tokens"`
	Example         *blastRenderedExample `json:"example,omitempty"`
	Reason          string                `json:"reason,omitempty"`
}

type blastRenderedExample struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

func (c *Core) exampleBlast(p blastPreviewParams) (*blastTemplateExample, error) {
	group, err := c.readBlastGroup(p.ID)
	if err != nil {
		return nil, err
	}
	rows, lanes, err := c.blastMemberRows(group, p.Channels)
	if err != nil {
		return nil, err
	}
	out := &blastTemplateExample{AvailableTokens: []string{}}
	if len(rows) == 0 {
		out.Reason = "This Blast has no destinations"
		return out, nil
	}
	keys := map[string]int{}
	var sample map[string]string
	// Resolve legacy fields only when a template actually refers to one. The current composer
	// offers Greeting, Recipient and Network.
	legacy := false
	for _, token := range blastToken.FindAllStringSubmatch(p.Body, -1) {
		legacy = legacy || !inlineBlastField(token[1])
	}
	for i, lane := range lanes {
		if lane == nil {
			out.Reason = rows[i].Reason
			return out, nil
		}
		fields := blastDisplayFields(lane)
		if legacy {
			fields, err = c.blastFields(lane)
			if err != nil {
				return nil, err
			}
		}
		if i == 0 {
			sample = fields
		}
		for field := range fields {
			keys[field]++
		}
	}
	for _, field := range blastTokenOrder {
		if inlineBlastField(field) && keys[field] == len(lanes) {
			out.AvailableTokens = append(out.AvailableTokens, field)
		}
	}
	for _, token := range blastToken.FindAllStringSubmatch(p.Body, -1) {
		if keys[token[1]] != len(lanes) {
			out.Reason = token[0] + " is not available for every destination"
			return out, nil
		}
	}
	if strings.TrimSpace(p.Body) != "" {
		text := blastToken.ReplaceAllStringFunc(p.Body, func(raw string) string { return sample[raw[1:len(raw)-1]] })
		out.Example = &blastRenderedExample{Name: rows[0].Name, Text: text}
	}
	return out, nil
}

func inlineBlastField(field string) bool {
	return field == "greeting_name" || field == "recipient_name" || field == "network_name"
}
