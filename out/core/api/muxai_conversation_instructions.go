package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
)

const muxAIConversationInstructionLimit = 512

type muxAIConversationInstructionTarget struct {
	ConversationID int64 `json:"conversation_id"`
	GroupID        int64 `json:"group_id"`
	PersonID       int64 `json:"person_id"`
}

func (target muxAIConversationInstructionTarget) valid() bool {
	return target.ConversationID > 0 && target.GroupID == 0 && target.PersonID == 0 ||
		target.GroupID > 0 && target.ConversationID == 0 && target.PersonID == 0 ||
		target.PersonID > 0 && target.ConversationID == 0 && target.GroupID == 0
}

func muxAIConversationInstructionsScope(profile string) string {
	return "muxai.conversation_instruction:" + profile
}

func (target muxAIConversationInstructionTarget) key() string {
	if target.GroupID != 0 {
		return "group:" + idStr(target.GroupID)
	}
	if target.PersonID != 0 {
		return "person:" + idStr(target.PersonID)
	}
	return "conversation:" + idStr(target.ConversationID)
}

type muxAIConversationInstruction struct {
	Identity string `json:"identity"`
	Text     string `json:"text"`
}

type muxAIConversationInstructionContext struct {
	ConversationIDs []string `json:"conversation_ids"`
	GroupID         string   `json:"group_id,omitempty"`
	PersonID        string   `json:"person_id,omitempty"`
	Text            string   `json:"text"`
}

func muxAIInstructionConversationIdentity(ctx context.Context, reader *store.Store, members *store.Membership, profile string, cv *store.Conversation) (string, error) {
	if cv == nil || cv.NativeID == "" || chatDomain(cv) == "" ||
		(cv.Kind != "dm" && cv.Kind != "group" && cv.Kind != "email_thread") {
		return "", nil
	}
	allowed, err := analyzerSourceAllowed(ctx, reader, members, profile, cv)
	if err != nil || !allowed {
		return "", err
	}
	account, err := reader.GetAccount(ctx, cv.AccountID)
	if err != nil || account == nil {
		return "", err
	}
	// A new account in a recycled local row is a different route, even for the same room.
	accountKey := followupSourceFingerprint(account.ID, account.BridgeID+"\x00"+account.LoginID+"\x00"+idStr(account.CreatedTS))
	return followupSourceFingerprint(accountKey, cv.NativeID), nil
}

func (target muxAIConversationInstructionTarget) resolve(ctx context.Context, reader *store.Store, members *store.Membership, profile string) (string, []int64, error) {
	if target.ConversationID > 0 {
		cv, err := reader.GetConversation(ctx, target.ConversationID)
		if err != nil {
			return "", nil, err
		}
		identity, err := muxAIInstructionConversationIdentity(ctx, reader, members, profile, cv)
		if identity == "" || err != nil {
			return "", nil, err
		}
		return identity, []int64{cv.ID}, nil
	}
	var routes []*store.Conversation
	var err error
	if target.GroupID > 0 {
		anchor, err := reader.GetConversation(ctx, target.GroupID)
		if err != nil || anchor == nil || anchor.ThreadKind != "group" ||
			anchor.ThreadGroupID == nil || *anchor.ThreadGroupID != target.GroupID {
			return "", nil, err
		}
		routes, err = reader.GroupSourceConversations(ctx, target.GroupID)
	} else {
		routes, err = reader.PersonSourceConversations(ctx, target.PersonID)
	}
	if err != nil {
		return "", nil, err
	}
	var ids []int64
	var identities []string
	for _, cv := range routes {
		identity, err := muxAIInstructionConversationIdentity(ctx, reader, members, profile, cv)
		if err != nil {
			return "", nil, err
		}
		if identity != "" {
			identities = append(identities, identity)
			ids = append(ids, cv.ID)
		}
	}
	if len(ids) == 0 {
		return "", nil, nil
	}
	slices.Sort(identities)
	// Order changes as messages arrive. Only the actual membership determines the binding.
	return followupSourceFingerprint(target.key(), strings.Join(identities, ".")), ids, nil
}

func (c *Core) handleMuxAIConversationInstruction(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		Profile string `json:"profile_id"`
		muxAIConversationInstructionTarget
		Text     *string `json:"text"`
		Revision string  `json:"expected_revision"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if !p.muxAIConversationInstructionTarget.valid() {
		return nil, errors.New("choose one conversation, contact conversation or merged group")
	}
	if c.receiptPolicy().Incognito {
		return nil, errMuxAIPageUnavailable
	}
	if err := c.checkCompareProfile(ctx, p.Profile); err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	identity, _, err := p.resolve(ctx, c.reads, members, p.Profile)
	if err != nil {
		return nil, err
	}
	if identity == "" {
		return nil, errMuxAIPageUnavailable
	}
	scope, key := muxAIConversationInstructionsScope(p.Profile), p.key()
	if method == "muxai.conversation_instructions.get" {
		data, err := c.reads.Prefs(ctx, scope)
		if err != nil {
			return nil, err
		}
		if c.receiptPolicy().Incognito {
			return nil, errMuxAIPageUnavailable
		}
		if err := c.checkCompareProfile(ctx, p.Profile); err != nil {
			return nil, err
		}
		raw := data[key]
		return map[string]string{"text": matchingMuxAIConversationInstruction(raw, identity),
			"revision": followupSourceFingerprint(identity, raw)}, nil
	}
	if p.Text == nil || utf8.RuneCountInString(*p.Text) > muxAIConversationInstructionLimit {
		return nil, errors.New("enter up to 512 characters for this conversation")
	}
	text := strings.TrimSpace(*p.Text)
	var value string
	if text != "" {
		data, err := json.Marshal(muxAIConversationInstruction{Identity: identity, Text: text})
		if err != nil {
			return nil, err
		}
		value = string(data)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.receiptPolicyLocked().Incognito {
		return nil, errMuxAIPageUnavailable
	}
	err = c.Store.SaveMuxAIConversationInstruction(ctx, p.Profile, scope, key, value, func(reader *store.Store) error {
		members, err := reader.LoadMembership(ctx)
		if err != nil {
			return err
		}
		current, _, err := p.resolve(ctx, reader, members, p.Profile)
		if err != nil {
			return err
		}
		if current != identity {
			return errMuxAIPageUnavailable
		}
		data, err := reader.Prefs(ctx, scope)
		if err != nil {
			return err
		}
		if followupSourceFingerprint(current, data[key]) != p.Revision {
			return errors.New("the conversation or instruction changed. Reopen it before saving")
		}
		return nil
	})
	return map[string]string{"text": text, "revision": followupSourceFingerprint(identity, value)}, err
}

func matchingMuxAIConversationInstruction(raw, identity string) string {
	var stored muxAIConversationInstruction
	if identity == "" || json.Unmarshal([]byte(raw), &stored) != nil || stored.Identity != identity ||
		utf8.RuneCountInString(stored.Text) > muxAIConversationInstructionLimit {
		return ""
	}
	return stored.Text
}

func (c *Core) muxAIConversationInstructionContext(ctx context.Context, profile string, ids []int64, merged muxAIConversationInstructionTarget, incoming bool) ([]muxAIConversationInstructionContext, error) {
	if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
		return nil, nil
	}
	data, err := c.reads.Prefs(ctx, muxAIConversationInstructionsScope(profile))
	if err != nil || len(data) == 0 {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	var matchMerges bool
	if incoming {
		for key := range data {
			if strings.HasPrefix(key, "group:") || strings.HasPrefix(key, "person:") {
				matchMerges = true
				break
			}
		}
	}
	var targets []muxAIConversationInstructionTarget
	if merged.valid() {
		targets = append(targets, merged)
	}
	for _, id := range ids {
		targets = append(targets, muxAIConversationInstructionTarget{ConversationID: id})
		if !matchMerges {
			continue
		}
		cv, err := c.reads.GetConversation(ctx, id)
		if err != nil {
			return nil, err
		}
		if cv == nil {
			continue
		}
		var target muxAIConversationInstructionTarget
		switch {
		case cv.ThreadKind == "group" && cv.ThreadGroupID != nil:
			target.GroupID = *cv.ThreadGroupID
		case cv.ThreadKind == "person" && cv.ThreadPersonID != nil:
			target.PersonID = *cv.ThreadPersonID
		}
		if target.valid() && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	var rows []muxAIConversationInstructionContext
	for _, target := range targets {
		raw := data[target.key()]
		if raw == "" {
			continue
		}
		identity, routes, err := target.resolve(ctx, c.reads, members, profile)
		if err != nil {
			return nil, err
		}
		text := matchingMuxAIConversationInstruction(raw, identity)
		if text == "" {
			continue
		}
		row := muxAIConversationInstructionContext{Text: text}
		for _, id := range ids {
			if slices.Contains(routes, id) {
				row.ConversationIDs = append(row.ConversationIDs, idStr(id))
			}
		}
		if len(row.ConversationIDs) == 0 {
			continue
		}
		if target.GroupID > 0 {
			row.GroupID = idStr(target.GroupID)
		}
		if target.PersonID > 0 {
			row.PersonID = idStr(target.PersonID)
		}
		rows = append(rows, row)
	}
	if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
		return nil, nil
	}
	return rows, nil
}

func (c *Core) bindMuxAIConversationInstructions(turn *muxai.Turn, ids []int64, merged muxAIConversationInstructionTarget, incoming bool) {
	if len(ids) == 0 {
		return
	}
	prior := turn.ContextItems
	turn.ContextItems = func(ctx context.Context) ([]muxai.Item, error) {
		var items []muxai.Item
		if prior != nil {
			var err error
			items, err = prior(ctx)
			if err != nil {
				return nil, err
			}
		}
		rows, err := c.muxAIConversationInstructionContext(ctx, turn.Principal.Profile, ids, merged, incoming)
		if err != nil || len(rows) == 0 {
			return items, err
		}
		raw, err := json.Marshal(rows)
		if err != nil {
			return nil, err
		}
		note, err := prompts.Render("includes/muxai/conversation-instructions.mustache", map[string]any{"json": string(raw)})
		if err != nil {
			return nil, err
		}
		return append(items, muxai.Item{
			ID: turn.Principal.TurnID + "_conversation_preferences", Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: note,
		}), nil
	}
}
