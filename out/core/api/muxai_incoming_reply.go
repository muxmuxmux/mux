package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/muxrules"
	"most/core/otp"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

const (
	incomingReplyTool   = "mux.suggest_incoming_reply"
	incomingReplyIntent = "incoming.reply_suggestion"
	incomingReplyMax    = 420
)

// This registry belongs to one incoming turn. It stages suggestions for the successful batch
// transaction. It exposes no send, external provider write, or general draft capability.
type incomingReplyRegistry struct {
	core     *Core
	batch    store.AnalyzerBatch
	turn     string
	account  string
	refs     []store.AnalyzerRef
	validate func(context.Context) error
	queued   []store.IncomingReplySuggestion
}

func (r *incomingReplyRegistry) permitted(p muxai.Principal) bool {
	return p.Background && !p.ReadOnly && p.Epoch == 1 && p.TurnID == r.turn && p.Profile == r.batch.Profile && p.Account == r.account &&
		p.Intent.Allows(incomingReplyIntent)
}

func (r *incomingReplyRegistry) List(ctx context.Context, p muxai.Principal) ([]muxai.ToolDescriptor, error) {
	if !r.permitted(p) || !r.core.incomingRepliesAllowed(ctx) {
		return nil, nil
	}
	prompt := prompts.MustTool("mux__suggest_incoming_reply")
	return []muxai.ToolDescriptor{{Name: incomingReplyTool, Description: prompt.Description, Schema: prompt.Input,
		Class: muxai.ClassDraft, Action: incomingReplyIntent, AutoApproved: true}}, nil
}

func (r *incomingReplyRegistry) Invoke(ctx context.Context, p muxai.Principal, name string, raw json.RawMessage, approval *muxai.ApprovalRef) (muxai.ToolResult, error) {
	denied := muxai.ToolResult{ErrorClass: string(toolbroker.ErrDenied)}
	if name != incomingReplyTool || approval != nil || !r.permitted(p) || !r.core.incomingRepliesAllowed(ctx) {
		return denied, nil
	}
	if err := r.validate(ctx); err != nil {
		return muxai.ToolResult{}, err
	}
	var args struct {
		ConversationID int64  `json:"conversation_id"`
		ItemID         int64  `json:"item_id"`
		Text           string `json:"text"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || dec.Decode(&args) != nil || args.ItemID <= 0 || args.ConversationID <= 0 {
		return muxai.ToolResult{ErrorClass: string(toolbroker.ErrInvalidArgument)}, nil
	}
	text := strings.TrimSpace(args.Text)
	if text == "" || utf8.RuneCountInString(text) > incomingReplyMax || !utf8.ValidString(text) ||
		strings.ContainsFunc(text, func(ch rune) bool { return unicode.IsControl(ch) && ch != '\n' }) ||
		otp.Score(otp.Input{Text: text}) != nil {
		return muxai.ToolResult{ErrorClass: string(toolbroker.ErrInvalidArgument)}, nil
	}
	var ref store.AnalyzerRef
	for _, candidate := range r.refs {
		if candidate.ItemID == args.ItemID && candidate.ConversationID == args.ConversationID {
			ref = candidate
			break
		}
	}
	if ref.ItemID == 0 {
		return denied, nil
	}
	chat, position, err := r.core.incomingReplySource(ctx, p.Profile, ref)
	if err != nil {
		return muxai.ToolResult{}, err
	}
	if position == 0 {
		return denied, nil
	}
	if err = r.validate(ctx); err != nil {
		return muxai.ToolResult{}, err
	}
	for _, pending := range r.queued {
		if pending.Ref.ConversationID == ref.ConversationID {
			return muxai.ToolResult{Data: json.RawMessage(`{"queued":true,"already_queued":true}`)}, nil
		}
	}
	r.queued = append(r.queued, store.IncomingReplySuggestion{Ref: ref, Chat: chat, Position: position,
		Generation: r.batch.Generation, Text: text})
	return muxai.ToolResult{Data: json.RawMessage(`{"queued":true}`)}, nil
}

// incomingReplySource rechecks batch evidence and the exact local chat that can send typed text.
func (c *Core) incomingReplySource(ctx context.Context, profile string, ref store.AnalyzerRef) (store.AnalyzerChat, int64, error) {
	var none store.AnalyzerChat
	if c.receiptPolicy().Incognito {
		return none, 0, nil
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return none, 0, err
	}
	item, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
	if err != nil || item == nil || item.Kind != "message" || strings.TrimSpace(item.Summary) == "" || incomingSourceExcluded(item) {
		return none, 0, err
	}
	conv, err := c.reads.GetConversation(ctx, ref.ConversationID)
	if err != nil || conv == nil || conv.AccountID != item.AccountID || conv.Network == store.GitHubNetwork ||
		(conv.Kind != "dm" && conv.Kind != "group") {
		return none, 0, err
	}
	position, err := c.reads.IncomingReplyPosition(ctx, conv.ID, ref.ItemID)
	if err != nil || position == 0 {
		return none, 0, err
	}
	features, err := c.features(conv.ID)
	if err != nil || !features.Send || features.Incognito {
		return none, 0, err
	}
	return analyzerChat(conv), position, nil
}

type incomingReplyView struct {
	Text      string `json:"text"`
	ExpiresAt int64  `json:"expires_at"`
}

func (c *Core) incomingRepliesAllowed(ctx context.Context) bool {
	return c.replySettings(ctx).Chats && assistantApprovalPolicy(ctx, c.reads).Decide(toolbroker.GroupLocal) != toolbroker.DecisionNever
}

func (c *Core) readIncomingReply(ctx context.Context, profile string, conversationID, itemID int64) (*incomingReplyView, error) {
	if profile == "" || conversationID <= 0 || itemID <= 0 || c.receiptPolicy().Incognito ||
		!c.incomingRepliesAllowed(ctx) || c.muxAIBackground(ctx).Mode == muxrules.ModeOff {
		return nil, nil
	}
	if _, err := c.activeAnalyzerProfile(ctx, profile); err != nil {
		return nil, nil
	}
	reply, expires, err := c.reads.IncomingReply(ctx, profile, conversationID, c.now().UnixMilli())
	if err != nil || reply == nil || reply.Ref.ConversationID != conversationID || reply.Ref.ItemID != itemID {
		return nil, err
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil || !scope.Enabled || scope.Generation != reply.Generation {
		return nil, err
	}
	chat, position, err := c.incomingReplySource(ctx, profile, reply.Ref)
	if err != nil || position == 0 || position != reply.Position || chat != reply.Chat {
		return nil, err
	}
	if _, err := c.activeAnalyzerProfile(ctx, profile); err != nil || c.receiptPolicy().Incognito {
		return nil, nil
	}
	return &incomingReplyView{Text: reply.Text, ExpiresAt: expires}, nil
}
