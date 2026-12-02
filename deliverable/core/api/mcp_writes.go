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

func (c *Core) registerMuxChatActionTools(b *tb.Broker) {
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.review_chat_action", Title: "Propose a chat action",
		Description: "Proposes archiving, unarchiving or setting a reminder on a chat in Mux. These are Mux's own " +
			"chat states, not provider actions. Nothing changes until the user approves it.",
		Scopes:   []tb.Scope{tb.ScopeChats},
		Approval: tb.ApprovalAlways,
		Input: schema(pProfile+`,`+pChat+`,"action":{"type":"string","enum":["archive","unarchive","remind"]},`+
			`"remind_at":{"type":"string","format":"date-time","description":"RFC 3339 time for action remind."},`+
			`"request_id":{"type":"string"}`, "profile_id", "chat_id", "action"),
		ActionScopes: func(call *tb.Call) []tb.Scope {
			var in struct {
				Action string `json:"action"`
			}
			_ = json.Unmarshal(call.Args, &in)
			if in.Action == "remind" {
				return []tb.Scope{tb.ScopeChatReminder}
			}
			return []tb.Scope{tb.ScopeChatArchive}
		},
		Prepare: c.prepareChatAction,
		Execute: c.executeChatAction,
	})
}

type chatActionArgs struct {
	ProfileID string `json:"profile_id"`
	ChatID    string `json:"chat_id"`
	Action    string `json:"action"`
	RemindAt  string `json:"remind_at"`
	RequestID string `json:"request_id"`
}

type chatAction struct {
	args     chatActionArgs
	threadID string
	conv     *store.Conversation
	dueMS    int64
}

// resolveChatAction checks the action grant and that the whole Mux thread is inside the grant:
// archiving a merged thread changes every conversation in it.
func (c *Core) resolveChatAction(ctx context.Context, call *tb.Call) (*chatAction, error) {
	var in chatActionArgs
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	need := map[string]tb.Scope{"archive": tb.ScopeChatArchive, "unarchive": tb.ScopeChatArchive, "remind": tb.ScopeChatReminder}[in.Action]
	if need == "" {
		return nil, tb.Errorf(tb.ErrInvalidArgument, "action must be archive, unarchive or remind")
	}
	if !call.Grant.HasScope(need) {
		return nil, tb.Errorf(tb.ErrNotFound, "no such tool action")
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	conv, err := c.scopedConv(ctx, s, in.ChatID)
	if err != nil {
		return nil, err
	}
	tid := store.ThreadIDOf(conv)
	kind, id, _ := store.ParseThreadID(tid)
	switch {
	case kind == 'p':
		convs, _, err := c.reads.PersonConversations(ctx, id)
		if err != nil {
			return nil, tb.Errorf(tb.ErrTemporarilyUnavailable, "chat is unavailable")
		}
		for _, cv := range convs {
			if !s.conv(cv) {
				return nil, tb.Errorf(tb.ErrUnsupported, "this chat is merged with chats outside the client's access")
			}
		}
	case id != conv.ID:
		return nil, tb.Errorf(tb.ErrUnsupported, "this chat is merged with other chats")
	}
	a := &chatAction{args: in, threadID: tid, conv: conv}
	if in.Action == "remind" {
		t, err := time.Parse(time.RFC3339, in.RemindAt)
		if err != nil || !t.After(c.now()) {
			return nil, tb.Errorf(tb.ErrInvalidArgument, "remind_at must be a future RFC 3339 time")
		}
		a.dueMS = t.UnixMilli()
	}
	return a, nil
}

func (c *Core) prepareChatAction(ctx context.Context, call *tb.Call) (*tb.Review, error) {
	a, err := c.resolveChatAction(ctx, call)
	if err != nil {
		return nil, err
	}
	d, _ := json.Marshal(map[string]any{"action": a.args.Action, "chat_id": idStr(a.conv.ID), "chat": a.conv.Title,
		"network": a.conv.Network, "account_id": a.conv.AccountID, "remind_at": a.args.RemindAt})
	verb := map[string]string{"archive": "Archive", "unarchive": "Unarchive", "remind": "Set a reminder on"}[a.args.Action]
	return &tb.Review{Summary: verb + " " + strings.TrimSpace(a.conv.Title+" in Mux"), Detail: d}, nil
}

func (c *Core) executeChatAction(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
	if !call.Approved {
		return nil, tb.Errorf(tb.ErrApprovalRequired, "the user has not approved this")
	}
	a, err := c.resolveChatAction(ctx, call)
	if err != nil {
		return nil, err
	}
	now := c.now().UnixMilli()
	switch a.args.Action {
	case "archive":
		err = c.Store.ArchiveThreadAt(ctx, a.threadID, now)
	case "unarchive":
		err = c.Store.UnarchiveThread(ctx, a.threadID)
	case "remind":
		if _, err = c.Store.ClearReminder(ctx, a.threadID); err == nil {
			if err = c.Store.SetReminderAt(ctx, a.threadID, a.dueMS, true, true, now); err == nil {
				err = c.Store.ArchiveThreadAt(ctx, a.threadID, now)
			}
		}
		if err == nil {
			c.remindersChanged()
		}
	}
	if err != nil {
		return nil, tb.Errorf(tb.ErrTemporarilyUnavailable, "the change was not saved")
	}
	c.publishHubChanged()
	r := &tb.Result{}
	return r, r.SetData(map[string]any{"status": "done", "action": a.args.Action, "chat_id": idStr(a.conv.ID)})
}
