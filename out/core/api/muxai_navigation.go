package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"most/core/prompts"
	"most/core/store"
	tb "most/core/toolbroker"
)

const muxAINavigationScope tb.Scope = "app.navigation"
const muxAINavigationLifetime = 15 * time.Second

type muxAINavigationKey struct {
	TurnID         string `json:"turn_id"`
	ProfileID      string `json:"profile_id"`
	ConversationID int64  `json:"conversation_id"`
}

type muxAINavigationDestination struct {
	Kind  string `json:"kind"`
	ID    int64  `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
}

type muxAINavigationRequest struct {
	key         muxAINavigationKey
	destination muxAINavigationDestination
	anchor      string
	expires     time.Time
}

// Only an affirmative opening request in the current composer text can grant
// navigation. A result, attached page, earlier turn, or quoted block cannot grant it.
func muxAIDirectNavigation(text string) bool {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.Join(strings.Fields(strings.ToLower(line)), " ")
	line = strings.TrimPrefix(line, "please ")
	for _, phrase := range []string{"can you ", "could you ", "would you ", "will you ", "i want you to ", "i'd like you to ", "i would like you to "} {
		if next, ok := strings.CutPrefix(line, phrase); ok {
			line = strings.TrimPrefix(next, "please ")
			break
		}
	}
	for _, verb := range []string{"open ", "show me ", "show ", "go to ", "take me to ", "bring up ", "pull up ", "view ", "switch to "} {
		if target, ok := strings.CutPrefix(line, verb); ok {
			return strings.Trim(target, " .?!") != ""
		}
	}
	return false
}

func (c *Core) registerMuxAINavigationTool() {
	prompt := prompts.MustTool("mux__open_screen")
	c.muxAIBroker().MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.open_screen", Title: "Open screen", Group: tb.GroupRead,
		Interactive: true, Scopes: []tb.Scope{muxAINavigationScope},
		Annotations: tb.Annotations{ReadOnly: true, Idempotent: true},
		Description: prompt.Description, Input: prompt.Input, Run: c.requestMuxAINavigation,
	})
}

func (c *Core) muxAINavigationAvailable(ctx context.Context, profile string) bool {
	return c.appVisible() && !c.receiptPolicy().Incognito && c.checkCompareProfile(ctx, profile) == nil &&
		c.AssistantApprovalPolicy().Decide(tb.GroupRead) == tb.DecisionAllow
}

func (c *Core) muxAINavigationDestination(ctx context.Context, profile, kind string, id int64) (muxAINavigationDestination, string, error) {
	unavailable := tb.Errorf(tb.ErrNotFound, "That screen is unavailable in the active profile.")
	if !c.muxAINavigationAvailable(ctx, profile) {
		return muxAINavigationDestination{}, "", unavailable
	}
	dst := muxAINavigationDestination{Kind: kind, ID: id}
	if kind == "map" && id == 0 {
		return dst, "", nil
	}
	if id <= 0 || (kind != "conversation" && kind != "person") {
		return dst, "", unavailable
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return dst, "", unavailable
	}
	if kind == "conversation" {
		cv, err := c.reads.GetConversation(ctx, id)
		if err != nil || cv == nil || !members.In(cv, profile) || cv.Request || muxAIConversation(cv) || chatDomain(cv) == "" {
			return dst, "", unavailable
		}
		if cv.ArchiveReadOnly && !c.archiveProfileAllows(ctx, profile, cv.ArchiveProfile) {
			return dst, "", unavailable
		}
		policy, _ := c.chatPrivacy(cv)
		if policy.Incognito {
			return dst, "", unavailable
		}
		dst.Title, _ = clip(cv.Title, 240)
		return dst, followupSourceFingerprint(cv.Network+":"+cv.AccountID, cv.NativeID), nil
	}
	owner, err := c.reads.ArchivePersonScope(ctx, id)
	if err != nil || (owner != "" && !c.archiveProfileAllows(ctx, profile, owner)) {
		return dst, "", unavailable
	}
	link, view, err := c.resolveFollowupLink(ctx, members, profile, store.InboxFollowupLink{Kind: "person", ID: id})
	if err != nil || link.Anchor == "" {
		return dst, "", unavailable
	}
	dst.Title, _ = clip(view.Title, 240)
	return dst, link.Anchor, nil
}

func (c *Core) requestMuxAINavigation(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID   string `json:"profile_id"`
		Destination string `json:"destination"`
		ID          string `json:"destination_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	notAllowed := tb.Errorf(tb.ErrDenied, "Ask to open this screen directly in the current Mux AI chat.")
	s := &c.muxai
	s.mu.Lock()
	run := s.running
	allowed := call.Source == tb.SourceMuxAI &&
		call.Grant.HasScope(muxAINavigationScope) && run != nil && run.navigation.ProfileID == call.Profile &&
		run.navigation.TurnID == call.SessionID && run.navigation.ConversationID > 0 && !run.navigationUsed
	s.mu.Unlock()
	if !allowed || in.ProfileID != call.Profile {
		return nil, notAllowed
	}
	var id int64
	if in.Destination != "map" || in.ID != "" {
		var err error
		id, err = parseID(in.ID, "destination")
		if err != nil || in.Destination == "map" {
			return nil, tb.Errorf(tb.ErrInvalidArgument, "Use an exact conversation or person ID, or an empty ID for Map.")
		}
	}
	destination, anchor, err := c.muxAINavigationDestination(ctx, call.Profile, in.Destination, id)
	if err != nil {
		return nil, err
	}
	result := &tb.Result{}
	if err := mcpToolData(result, "mux__open_screen", "success", nil); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.running != run || run.navigation.TurnID == "" || run.navigationUsed || ctx.Err() != nil {
		s.mu.Unlock()
		return nil, notAllowed
	}
	run.navigationUsed = true
	key := run.navigation
	s.navigation = &muxAINavigationRequest{key: key, destination: destination, anchor: anchor, expires: c.now().Add(muxAINavigationLifetime)}
	s.mu.Unlock()
	c.publish(map[string]any{"type": "muxai.navigation", "turn_id": key.TurnID, "profile_id": key.ProfileID,
		"conversation_id": key.ConversationID})
	return result, nil
}

func (c *Core) takeMuxAINavigation(ctx context.Context, raw json.RawMessage) (any, error) {
	var key muxAINavigationKey
	if err := json.Unmarshal(raw, &key); err != nil {
		return nil, err
	}
	s := &c.muxai
	s.mu.Lock()
	r := s.navigation
	if r == nil || r.key != key {
		s.mu.Unlock()
		return nil, nil
	}
	s.navigation = nil
	s.mu.Unlock()
	if !c.now().Before(r.expires) {
		return nil, nil
	}
	dst, anchor, err := c.muxAINavigationDestination(ctx, key.ProfileID, r.destination.Kind, r.destination.ID)
	if err != nil || anchor != r.anchor {
		return nil, nil
	}
	return dst, nil
}

// A turn cannot gain back a navigation grant by returning to a prior profile or window.
func (c *Core) invalidateMuxAINavigation() {
	s := &c.muxai
	s.mu.Lock()
	s.navigation = nil
	if s.running != nil {
		s.running.navigation = muxAINavigationKey{}
	}
	s.mu.Unlock()
}
