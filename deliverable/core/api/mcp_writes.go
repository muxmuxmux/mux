package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/store"
	tb "most/core/toolbroker"
)

// Reviewed writes (mcp-server.md "Reviewed writes"). A review tool's Prepare resolves the exact
// route and content without side effects; Execute runs only after the user's fresh approval in
// Mux, through the same send path as the composer.

const mcpMessageMax = 4000

// mcpSend is the composer's send path; tests replace it.
func (c *Core) mcpSend(convID int64, profileID, text, replyTo string) (*store.Item, error) {
	c.mcp.mu.Lock()
	f := c.mcp.sendText
	c.mcp.mu.Unlock()
	if f != nil {
		return f(convID, profileID, text, replyTo)
	}
	return c.sendDirectText(convID, profileID, text, replyTo)
}

func (c *Core) registerMuxWriteTools(b *tb.Broker) {
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.review_send_message", Title: "Propose a message",
		Description: "Proposes sending one message on an exact route (route_ref from mux_list_routes or a chat). " +
			"Nothing is sent until the user approves it in Mux. Pass a stable request_id; check mux_get_operation for the outcome.",
		Scopes:      []tb.Scope{tb.ScopeChats, tb.ScopeChatSend},
		Approval:    tb.ApprovalAlways,
		Annotations: tb.Annotations{OpenWorld: true},
		Input: schema(pProfile+`,"route_ref":{"type":"string"},"body":{"type":"string","minLength":1,"maxLength":4000},`+
			`"reply_to_id":{"type":"string","description":"Message ID in the same chat to reply to."},`+
			`"request_id":{"type":"string","description":"Stable ID; repeating the same request returns the same operation."}`,
			"profile_id", "route_ref", "body"),
		Prepare: c.prepareSendMessage,
		Execute: c.executeSendMessage,
	})
}

type sendMessageArgs struct {
	ProfileID string `json:"profile_id"`
	RouteRef  string `json:"route_ref"`
	Body      string `json:"body"`
	ReplyToID string `json:"reply_to_id"`
	RequestID string `json:"request_id"`
}

type sendMessageDetail struct {
	Action    string `json:"action"`
	Network   string `json:"network"`
	AccountID string `json:"account_id"`
	Account   string `json:"account"`
	ChatID    string `json:"chat_id"`
	Chat      string `json:"chat"`
	Body      string `json:"body"`
	ReplyToID string `json:"reply_to_id,omitempty"`
	ReplyTo   string `json:"reply_to,omitempty"` // excerpt of the replied message
	// replyNative is the provider event ID, resolved again on execution.
	replyNative string
}

func (c *Core) resolveSendMessage(ctx context.Context, call *tb.Call) (*sendMessageDetail, *store.Conversation, error) {
	var in sendMessageArgs
	if err := call.Decode(&in); err != nil {
		return nil, nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || !utf8.ValidString(body) || len([]rune(body)) > mcpMessageMax {
		return nil, nil, tb.Errorf(tb.ErrInvalidArgument, "body must be 1 to %d characters", mcpMessageMax)
	}
	chat, ok := strings.CutPrefix(in.RouteRef, "chat:")
	if !ok {
		return nil, nil, tb.Errorf(tb.ErrInvalidArgument, "route_ref must come from a chat or mux_list_routes")
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, nil, err
	}
	conv, err := c.scopedConv(ctx, s, chat, tb.ScopeChats)
	if err != nil {
		return nil, nil, err
	}
	if conv.Request {
		return nil, nil, tb.Errorf(tb.ErrUnsupported, "this chat is a pending request; accept it in Mux first")
	}
	if err := c.chatSendAccess(conv, chatSendProfile(call.Profile)); err != nil {
		return nil, nil, tb.Errorf(tb.ErrUnsupported, "Mux cannot send to this chat now")
	}
	label := conv.AccountID
	if a, err := c.reads.GetAccount(ctx, conv.AccountID); err == nil && a != nil {
		if l := accountPrefsIn(ctx, c.reads, a.ID).Label; l != "" {
			label = l
		} else if a.RemoteName != "" {
			label = a.RemoteName
		}
	}
	d := &sendMessageDetail{Action: "send_message", Network: conv.Network, AccountID: conv.AccountID, Account: label,
		ChatID: idStr(conv.ID), Chat: conv.Title, Body: body}
	if in.ReplyToID != "" {
		id, err := parseID(in.ReplyToID, "message")
		if err != nil {
			return nil, nil, err
		}
		it, err := c.reads.GetItem(ctx, id)
		if err != nil || it == nil || it.ConversationID != conv.ID || it.NativeID == "" {
			return nil, nil, tb.Errorf(tb.ErrNotFound, "no such message")
		}
		rec, ok := c.itemRecord(ctx, conv, it, call.Profile)
		if !ok {
			return nil, nil, tb.Errorf(tb.ErrNotFound, "no such message")
		}
		d.ReplyToID, d.replyNative = idStr(it.ID), it.NativeID
		d.ReplyTo, _ = clip(rec.Body, 140)
	}
	return d, conv, nil
}

func (c *Core) prepareSendMessage(ctx context.Context, call *tb.Call) (*tb.Review, error) {
	d, conv, err := c.resolveSendMessage(ctx, call)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(d)
	where := conv.Title
	if where == "" {
		where = "this chat"
	}
	return &tb.Review{Summary: "Send a message to " + where + " on " + networkTitle(conv.Network), Detail: raw,
		ResultClass: "send_status", TTL: 10 * time.Minute}, nil
}

func (c *Core) executeSendMessage(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
	if !call.Approved {
		return nil, tb.Errorf(tb.ErrApprovalRequired, "the user has not approved this")
	}
	d, conv, err := c.resolveSendMessage(ctx, call)
	if err != nil {
		return nil, err
	}
	item, err := c.mcpSend(conv.ID, call.Profile, d.Body, d.replyNative)
	r := &tb.Result{}
	if err != nil {
		// The send path reported a failure before handing the message to the network.
		return nil, tb.Errorf(tb.ErrTemporarilyUnavailable, "the message was not sent")
	}
	status := "queued"
	if item != nil && item.SendStatus != "" {
		status = item.SendStatus
	}
	data := map[string]any{"status": status, "chat_id": idStr(conv.ID),
		"note": "Queued is not delivered. Check mux_get_operation or the chat for the provider's result."}
	if item != nil {
		data["message_id"] = idStr(item.ID)
	}
	return r, r.SetData(data)
}

// networkTitle is the network's display name for review text.
func networkTitle(network string) string {
	if network == "" {
		return "its network"
	}
	return strings.ToUpper(network[:1]) + network[1:]
}
