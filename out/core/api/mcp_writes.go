package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/prompts"
	"most/core/sources/gmail"
	"most/core/store"
	tb "most/core/toolbroker"
)

// Action tools (mcp-server.md "Actions and approvals"). An action tool's Prepare resolves the exact
// route and content without side effects; Execute runs only after the user's fresh approval in
// Mux, through the same send path as the composer.

const mcpMessageMax = 4000

// mcpSend is the composer's send path; tests replace it.
func (c *Core) mcpSend(conv *store.Conversation, profileID, text, replyTo string) (*store.Item, error) {
	c.mcp.mu.Lock()
	f := c.mcp.sendText
	c.mcp.mu.Unlock()
	if f != nil {
		return f(conv.ID, profileID, text, replyTo)
	}
	return c.sendComposerTextOnRoute(conv.ID, profileID, text, replyTo, true, "", conv)
}

func (c *Core) registerMuxWriteTools(b *tb.Broker) {
	sendMessagePrompt := prompts.MustTool("mux__send_message")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.send_message", Group: tb.GroupSend, Title: "Send a message",
		Description: sendMessagePrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeChats, tb.ScopeChatSend},
		Approval:    tb.ApprovalAlways,
		Annotations: tb.Annotations{OpenWorld: true},
		Input:       sendMessagePrompt.Input,
		Prepare:     c.prepareSendMessage,
		Execute:     c.executeSendMessage,
	})
}

type sendMessageArgs struct {
	ProfileID string `json:"profile_id"`
	RouteRef  string `json:"route_ref"`
	PersonID  string `json:"person_id"`
	AccountID string `json:"account_id"`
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
	binding     string
}

func (c *Core) resolveSendMessage(ctx context.Context, call *tb.Call) (*sendMessageDetail, *store.Conversation, error) {
	var in sendMessageArgs
	if err := call.Decode(&in); err != nil {
		return nil, nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || !utf8.ValidString(body) || len([]rune(body)) > mcpMessageMax {
		return nil, nil, mcpToolFailure("mux__send_message", tb.ErrInvalidArgument, "body_length", map[string]any{"limit": mcpMessageMax})
	}
	if (in.RouteRef == "") == (in.PersonID == "") || (in.PersonID == "" && in.AccountID != "") {
		return nil, nil, contactRouteFailure(tb.ErrInvalidArgument, "choose_one_message_destination")
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, nil, err
	}
	var conv *store.Conversation
	var peer string
	if in.PersonID != "" {
		if call.Source != tb.SourceMCPClient {
			return nil, nil, contactRouteFailure(tb.ErrInvalidArgument, "exact_route_required")
		}
		conv, peer, err = c.mcpContactSendChat(ctx, s, in.PersonID, in.AccountID)
	} else {
		chat, ok := strings.CutPrefix(in.RouteRef, "chat:")
		if !ok {
			return nil, nil, contactRouteFailure(tb.ErrInvalidArgument, "invalid_route_reference")
		}
		conv, err = c.scopedConv(ctx, s, chat, tb.ScopeChats)
	}
	if err != nil {
		return nil, nil, err
	}
	if conv.Request {
		return nil, nil, mcpToolFailure("mux__send_message", tb.ErrUnsupported, "chat_is_a_pending_request", nil)
	}
	if err := c.chatSendAccess(conv, chatSendProfile(call.Profile)); err != nil {
		return nil, nil, mcpToolFailure("mux__send_message", tb.ErrUnsupported, "mux_cannot_send_to_this", nil)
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
			return nil, nil, mcpToolFailure("mux__send_message", tb.ErrNotFound, "no_such_message", nil)
		}
		rec, ok := c.itemRecord(ctx, conv, it, call.Profile)
		if !ok {
			return nil, nil, mcpToolFailure("mux__send_message", tb.ErrNotFound, "no_such_message", nil)
		}
		d.ReplyToID, d.replyNative = idStr(it.ID), it.NativeID
		d.ReplyTo, _ = clip(rec.Body, 140)
	}
	routeHash := sha256.Sum256([]byte(conv.NativeID + "\x00" + peer + "\x00" + d.replyNative))
	d.binding = hex.EncodeToString(routeHash[:])
	return d, conv, nil
}

func (c *Core) prepareSendMessage(ctx context.Context, call *tb.Call) (*tb.Review, error) {
	d, conv, err := c.resolveSendMessage(ctx, call)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(d)
	summary := mcpToolReview("mux__send_message", map[string]any{
		"has_chat": conv.Title != "", "chat": conv.Title, "network": networkTitle(conv.Network)})
	return &tb.Review{Summary: summary, Detail: raw,
		ResultClass: "send_status", TTL: 10 * time.Minute, Binding: d.binding,
		Networks: []string{conv.Network}, Conversations: []string{idStr(conv.ID)}}, nil
}

func (c *Core) executeSendMessage(ctx context.Context, call *tb.Call, review *tb.Review) (*tb.Result, error) {
	if !call.Approved {
		return nil, mcpToolFailure("mux__send_message", tb.ErrApprovalRequired, "approval_required", nil)
	}
	d, conv, err := c.resolveSendMessage(ctx, call)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(d)
	if review == nil || d.binding != review.Binding || !bytes.Equal(raw, review.Detail) {
		return nil, contactRouteFailure(tb.ErrStaleReview, "message_destination_changed")
	}
	item, err := c.mcpSend(conv, call.Profile, d.Body, d.replyNative)
	r := &tb.Result{}
	if err != nil {
		// The send path reported a failure before handing the message to the network.
		return nil, mcpToolFailure("mux__send_message", tb.ErrTemporarilyUnavailable, "message_was_not_sent", nil)
	}
	status := "queued"
	if item != nil && item.SendStatus != "" {
		status = item.SendStatus
	}
	data := map[string]any{"status": status, "chat_id": idStr(conv.ID), "network": conv.Network, "account_id": conv.AccountID}
	if item != nil {
		data["message_id"] = idStr(item.ID)
	}
	// Whether the sender can take it back with mux.message_action delete, for an Undo.
	if feat, err := c.mcpFeatures(conv.ID); err == nil && feat != nil {
		data["can_delete"] = feat.Delete
	}
	r.ReceiptSources = c.muxAIActionSources(ctx, call, conv.ID, item)
	return r, mcpToolData(r, "mux__send_message", "success", data)
}

// muxAIActionSources uses the exact visible chat and, when already indexed, the action's item.
// The record has no message body, and the receiving client must resolve its signed link again.
func (c *Core) muxAIActionSources(ctx context.Context, call *tb.Call, chatID int64, item *store.Item) []tb.Record {
	if call.Source != tb.SourceMuxAI {
		return nil
	}
	scope, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil
	}
	conv, err := c.scopedConv(ctx, scope, idStr(chatID), tb.ScopeChats, tb.ScopeEmail)
	if err != nil {
		return nil
	}
	if item != nil && item.ID > 0 && (item.Kind == "message" || item.Kind == "email") {
		indexed, err := c.reads.GetItem(ctx, item.ID)
		if err == nil && muxAILinkItemMatches(conv, indexed, item.Kind) && indexed.NativeID == item.NativeID {
			return []tb.Record{c.muxAIItemLink(ctx, call, tb.Record{Trust: tb.TrustUntrusted, Kind: item.Kind,
				NetworkID: conv.Network, ProfileID: call.Profile, ItemID: idStr(item.ID), Subject: conv.Title}, conv, indexed)}
		}
	}
	if chatDomain(conv) == tb.ScopeChats {
		return []tb.Record{c.muxAILinkRecord(ctx, call, tb.Record{Trust: tb.TrustUntrusted, Kind: "chat",
			NetworkID: conv.Network, ProfileID: call.Profile, Subject: conv.Title}, conv)}
	}
	return nil
}

// networkTitle is the network's display name for review text.
func networkTitle(network string) string {
	if network == "" {
		return "its network"
	}
	return strings.ToUpper(network[:1]) + network[1:]
}

func (c *Core) registerMuxChatActionTools(b *tb.Broker) {
	chatActionPrompt := prompts.MustTool("mux__chat_action")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.chat_action", Group: tb.GroupLocal, Title: "Archive or remind",
		Description: chatActionPrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeChats},
		Approval:    tb.ApprovalAlways,
		Input:       chatActionPrompt.Input,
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
		return nil, mcpToolFailure("mux__chat_action", tb.ErrInvalidArgument, "action_must_be_archive_unarchive", nil)
	}
	if !call.Grant.HasScope(need) {
		return nil, mcpToolFailure("mux__chat_action", tb.ErrNotFound, "no_such_tool_action", nil)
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
			return nil, mcpToolFailure("mux__chat_action", tb.ErrTemporarilyUnavailable, "chat_is_unavailable", nil)
		}
		for _, cv := range convs {
			if !s.conv(cv) {
				return nil, mcpToolFailure("mux__chat_action", tb.ErrUnsupported, "inaccessible_merged_chat", nil)
			}
		}
	case id != conv.ID:
		return nil, mcpToolFailure("mux__chat_action", tb.ErrUnsupported, "merged_chat", nil)
	}
	a := &chatAction{args: in, threadID: tid, conv: conv}
	if in.Action == "remind" {
		t, err := time.Parse(time.RFC3339, in.RemindAt)
		if err != nil || !t.After(c.now()) {
			return nil, mcpToolFailure("mux__chat_action", tb.ErrInvalidArgument, "invalid_reminder_time", nil)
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
	summary := mcpToolReview("mux__chat_action", map[string]any{
		a.args.Action: true, "destination": strings.TrimSpace(a.conv.Title + " in Mux")})
	return &tb.Review{Summary: summary, Detail: d}, nil
}

func (c *Core) executeChatAction(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
	if !call.Approved {
		return nil, mcpToolFailure("mux__chat_action", tb.ErrApprovalRequired, "approval_required", nil)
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
		// This replaces any reminder the thread has, which stays if the new one cannot be saved.
		if err = c.Store.SetReminderAt(ctx, a.threadID, a.dueMS, true, true, now); err == nil {
			err = c.Store.ArchiveThreadAt(ctx, a.threadID, now)
		}
		if err == nil {
			c.remindersChanged()
		}
	}
	if err != nil {
		return nil, mcpToolFailure("mux__chat_action", tb.ErrTemporarilyUnavailable, "change_was_not_saved", nil)
	}
	c.publishHubChanged()
	r := &tb.Result{ReceiptSources: c.muxAIActionSources(ctx, call, a.conv.ID, nil)}
	return r, mcpToolData(r, "mux__chat_action", "success", map[string]any{"action": a.args.Action, "chat_id": idStr(a.conv.ID)})
}

// ---- email ----

const mcpMaxRecipients = 20

// mcpEmailSenders lists the profile's verified sending accounts; tests replace it.
func (c *Core) mcpEmailSenders(profileID string) ([]emailAccountInfo, error) {
	c.mcp.mu.Lock()
	f := c.mcp.emailSenders
	c.mcp.mu.Unlock()
	if f != nil {
		return f(profileID)
	}
	return c.emailComposeAccounts(profileID)
}

// mcpSendEmail runs the compose path; tests replace it.
func (c *Core) mcpSendEmail(ctx context.Context, e *emailDetail) (*store.Item, error) {
	c.mcp.mu.Lock()
	f := c.mcp.sendEmail
	c.mcp.mu.Unlock()
	if f != nil {
		return f(ctx, e)
	}
	acc := c.gmailByID(e.AccountID)
	if acc == nil {
		return nil, errors.New("the account is not connected")
	}
	if e.replyItem != 0 {
		return acc.ReplyTo(ctx, e.replyItem, false, e.Body)
	}
	addrs := func(list []string) []gmail.Address {
		out := make([]gmail.Address, 0, len(list))
		for _, a := range list {
			out = append(out, gmail.Address{Addr: a})
		}
		return out
	}
	return acc.SendNewWithBCC(ctx, addrs(e.To), addrs(e.Cc), addrs(e.Bcc), e.Subject, e.Body)
}

type emailDetail struct {
	Action    string   `json:"action"`
	AccountID string   `json:"account_id"`
	From      string   `json:"from"`
	To        []string `json:"to,omitempty"`
	Cc        []string `json:"cc,omitempty"`
	Bcc       []string `json:"bcc,omitempty"`
	Subject   string   `json:"subject,omitempty"`
	Body      string   `json:"body"`
	ReplyToID string   `json:"reply_to_id,omitempty"`
	ReplyTo   string   `json:"reply_to_sender,omitempty"`
	replyItem int64
}

func (c *Core) registerMuxEmailWriteTools(b *tb.Broker) {
	sendEmailPrompt := prompts.MustTool("mux__send_email")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.send_email", Group: tb.GroupSend, Title: "Send an email",
		Description: sendEmailPrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeEmailSend},
		Approval:    tb.ApprovalAlways,
		Annotations: tb.Annotations{OpenWorld: true},
		Input:       sendEmailPrompt.Input,
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			e, err := c.resolveEmail(ctx, call)
			if err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(e)
			to := strings.Join(e.To, ", ")
			reply := e.replyItem != 0
			if reply {
				to = e.ReplyTo
			}
			summary := mcpToolReview("mux__send_email", map[string]any{"reply": reply, "from": e.From, "to": to})
			rv := &tb.Review{Summary: summary, Detail: raw, ResultClass: "send_status"}
			if a, err := c.reads.GetAccount(ctx, e.AccountID); err == nil && a != nil {
				rv.Networks = []string{a.Network}
			}
			if e.replyItem != 0 {
				if it, err := c.reads.GetItem(ctx, e.replyItem); err == nil && it != nil {
					rv.Conversations = []string{idStr(it.ConversationID)}
				}
			}
			return rv, nil
		},
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			if !call.Approved {
				return nil, mcpToolFailure("mux__send_email", tb.ErrApprovalRequired, "approval_required", nil)
			}
			e, err := c.resolveEmail(ctx, call)
			if err != nil {
				return nil, err
			}
			it, err := c.mcpSendEmail(store.WithNativeSendProfile(c.ctx, chatSendProfile(call.Profile)), e)
			if err != nil {
				return nil, mcpToolFailure("mux__send_email", tb.ErrTemporarilyUnavailable, "email_was_not_sent", nil)
			}
			data := map[string]any{"status": "queued"}
			if a, err := c.reads.GetAccount(ctx, e.AccountID); err == nil && a != nil {
				data["network"] = a.Network
			}
			if it != nil {
				data["message_id"] = idStr(it.ID)
				data["chat_id"] = idStr(it.ConversationID)
				if it.SendStatus != "" {
					data["status"] = it.SendStatus
				}
			}
			r := &tb.Result{}
			if it != nil {
				r.ReceiptSources = c.muxAIActionSources(ctx, call, it.ConversationID, it)
			}
			return r, mcpToolData(r, "mux__send_email", "success", data)
		},
	})
}

func cleanAddresses(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	for _, a := range list {
		addr, err := mail.ParseAddress(strings.TrimSpace(a))
		if err != nil || strings.ContainsAny(addr.Address, "\r\n") {
			return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "invalid_email_address", nil)
		}
		out = append(out, strings.ToLower(addr.Address))
	}
	return out, nil
}

func (c *Core) resolveEmail(ctx context.Context, call *tb.Call) (*emailDetail, error) {
	var in struct {
		ProfileID string   `json:"profile_id"`
		AccountID string   `json:"account_id"`
		To        []string `json:"to"`
		Cc        []string `json:"cc"`
		Bcc       []string `json:"bcc"`
		Subject   string   `json:"subject"`
		Body      string   `json:"body"`
		ReplyToID string   `json:"reply_to_id"`
		RequestID string   `json:"request_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || !utf8.ValidString(body) || len([]rune(body)) > mcpDraftMax {
		return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "body_length", map[string]any{"limit": mcpDraftMax})
	}
	a, err := c.reads.GetAccount(ctx, in.AccountID)
	if err != nil || a == nil || !call.AccountAllowed(a.Network, a.ID) {
		return nil, mcpToolFailure("mux__send_email", tb.ErrNotFound, "no_such_account", nil)
	}
	senders, err := c.mcpEmailSenders(chatSendProfile(call.Profile))
	if err != nil {
		return nil, mcpToolFailure("mux__send_email", tb.ErrTemporarilyUnavailable, "email_accounts_are_unavailable", nil)
	}
	from := ""
	for _, s := range senders {
		if s.ID == a.ID {
			from = s.Address
		}
	}
	if from == "" {
		return nil, mcpToolFailure("mux__send_email", tb.ErrUnsupported, "account_cannot_send", nil)
	}
	e := &emailDetail{Action: "send_email", AccountID: a.ID, From: from, Body: body}
	if in.ReplyToID != "" {
		if len(in.To)+len(in.Cc)+len(in.Bcc) > 0 || in.Subject != "" {
			return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "reply_takes_only_reply_to", nil)
		}
		id, err := parseID(in.ReplyToID, "email")
		if err != nil {
			return nil, err
		}
		it, err := c.reads.GetItem(ctx, id)
		if err != nil || it == nil || it.Kind != "email" || it.AccountID != a.ID {
			return nil, mcpToolFailure("mux__send_email", tb.ErrNotFound, "no_such_email", nil)
		}
		s, err := c.mcpScopeFor(ctx, call)
		if err != nil {
			return nil, err
		}
		cv, err := c.reads.GetConversation(ctx, it.ConversationID)
		if err != nil || cv == nil || !s.conv(cv, tb.ScopeEmail) {
			return nil, mcpToolFailure("mux__send_email", tb.ErrNotFound, "no_such_email", nil)
		}
		p, err := gmail.DecodePayload(it.Payload)
		if err != nil || p.From.Addr == "" {
			return nil, mcpToolFailure("mux__send_email", tb.ErrUnsupported, "email_has_no_sender_to", nil)
		}
		e.ReplyToID, e.replyItem, e.ReplyTo = idStr(it.ID), it.ID, strings.ToLower(p.From.Addr)
		return e, nil
	}
	if len(in.To) == 0 {
		return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "add_a_recipient", nil)
	}
	if len(in.To)+len(in.Cc)+len(in.Bcc) > mcpMaxRecipients {
		return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "recipient_limit", map[string]any{"limit": mcpMaxRecipients})
	}
	if e.To, err = cleanAddresses(in.To); err != nil {
		return nil, err
	}
	if e.Cc, err = cleanAddresses(in.Cc); err != nil {
		return nil, err
	}
	if e.Bcc, err = cleanAddresses(in.Bcc); err != nil {
		return nil, err
	}
	e.Subject = strings.TrimSpace(in.Subject)
	if strings.ContainsAny(e.Subject, "\r\n") || len([]rune(e.Subject)) > 300 {
		return nil, mcpToolFailure("mux__send_email", tb.ErrInvalidArgument, "invalid_subject", nil)
	}
	return e, nil
}

// ---- message actions ----

// mcpMessageAction runs the composer's react, edit or delete path; tests replace it.
func (c *Core) mcpMessageAction(action string, convID int64, nativeID, value string) error {
	c.mcp.mu.Lock()
	f := c.mcp.messageAction
	c.mcp.mu.Unlock()
	if f != nil {
		return f(action, convID, nativeID, value)
	}
	var err error
	switch action {
	case "react":
		_, err = c.react(convID, nativeID, value)
	case "edit":
		_, err = c.editMessage(convID, nativeID, value)
	case "delete":
		err = c.deleteMessage(convID, nativeID)
	}
	return err
}

// mcpFeatures reads the chat's message features; tests replace it.
func (c *Core) mcpFeatures(convID int64) (*Features, error) {
	c.mcp.mu.Lock()
	f := c.mcp.features
	c.mcp.mu.Unlock()
	if f != nil {
		return f(convID)
	}
	return c.features(convID)
}

var messageActionScope = map[string]tb.Scope{"react": tb.ScopeChatReact, "edit": tb.ScopeChatEdit, "delete": tb.ScopeChatDelete}

func (c *Core) registerMuxMessageActionTools(b *tb.Broker) {
	messageActionPrompt := prompts.MustTool("mux__message_action")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.message_action", Group: tb.GroupOrganize, OtherGroups: []tb.Group{tb.GroupDelete},
		Title: "React, edit or delete a message",
		// Deleting for everyone is a Delete; reactions and edits organize (mux-ai.md "Approval settings").
		GroupOf: func(call *tb.Call) tb.Group {
			var in struct {
				Action string `json:"action"`
			}
			_ = json.Unmarshal(call.Args, &in)
			if in.Action == "delete" {
				return tb.GroupDelete
			}
			return tb.GroupOrganize
		},
		Description: messageActionPrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeChats},
		Approval:    tb.ApprovalAlways,
		Annotations: tb.Annotations{OpenWorld: true, Destructive: true},
		Input:       messageActionPrompt.Input,
		ActionScopes: func(call *tb.Call) []tb.Scope {
			var in struct {
				Action string `json:"action"`
			}
			_ = json.Unmarshal(call.Args, &in)
			if sc, ok := messageActionScope[in.Action]; ok {
				return []tb.Scope{sc}
			}
			return nil
		},
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			a, err := c.resolveMessageAction(ctx, call)
			if err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(a)
			summary := mcpToolReview("mux__message_action", map[string]any{a.Action: true, "emoji": a.Emoji,
				"destination": strings.TrimSpace(a.Chat + " on " + networkTitle(a.Network))})
			return &tb.Review{Summary: summary, Detail: raw,
				Networks: []string{a.Network}, Conversations: []string{a.ChatID}}, nil
		},
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			if !call.Approved {
				return nil, mcpToolFailure("mux__message_action", tb.ErrApprovalRequired, "approval_required", nil)
			}
			a, err := c.resolveMessageAction(ctx, call)
			if err != nil {
				return nil, err
			}
			value := a.Emoji
			if a.Action == "edit" {
				value = a.Replacement
			}
			if err := c.mcpMessageAction(a.Action, a.convID, a.nativeID, value); err != nil {
				return nil, mcpToolFailure("mux__message_action", tb.ErrTemporarilyUnavailable, "provider_action_rejected", nil)
			}
			r := &tb.Result{ReceiptSources: c.muxAIActionSources(ctx, call, a.convID, nil)}
			return r, mcpToolData(r, "mux__message_action", "success", map[string]any{"action": a.Action})
		},
	})
}

type messageAction struct {
	Action      string `json:"action"`
	Network     string `json:"network"`
	AccountID   string `json:"account_id"`
	ChatID      string `json:"chat_id"`
	Chat        string `json:"chat"`
	MessageID   string `json:"message_id"`
	Message     string `json:"message"` // excerpt of the target message
	Emoji       string `json:"emoji,omitempty"`
	Replacement string `json:"replacement_body,omitempty"`
	convID      int64
	nativeID    string
}

func (c *Core) resolveMessageAction(ctx context.Context, call *tb.Call) (*messageAction, error) {
	var in struct {
		ProfileID       string `json:"profile_id"`
		ChatID          string `json:"chat_id"`
		MessageID       string `json:"message_id"`
		Action          string `json:"action"`
		Emoji           string `json:"emoji"`
		ReplacementBody string `json:"replacement_body"`
		RequestID       string `json:"request_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	if _, ok := messageActionScope[in.Action]; !ok {
		return nil, mcpToolFailure("mux__message_action", tb.ErrInvalidArgument, "action_must_be_react_edit", nil)
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	conv, err := c.scopedConv(ctx, s, in.ChatID, tb.ScopeChats)
	if err != nil {
		return nil, err
	}
	id, err := parseID(in.MessageID, "message")
	if err != nil {
		return nil, err
	}
	it, err := c.reads.GetItem(ctx, id)
	if err != nil || it == nil || it.ConversationID != conv.ID || it.NativeID == "" || it.RelationType != "" {
		return nil, mcpToolFailure("mux__message_action", tb.ErrNotFound, "no_such_message", nil)
	}
	rec, ok := c.itemRecord(ctx, conv, it, call.Profile)
	if !ok {
		return nil, mcpToolFailure("mux__message_action", tb.ErrNotFound, "no_such_message", nil)
	}
	feat, err := c.mcpFeatures(conv.ID)
	if err != nil {
		return nil, mcpToolFailure("mux__message_action", tb.ErrTemporarilyUnavailable, "chat_is_unavailable", nil)
	}
	a := &messageAction{Action: in.Action, Network: conv.Network, AccountID: conv.AccountID, ChatID: idStr(conv.ID),
		Chat: conv.Title, MessageID: idStr(it.ID), convID: conv.ID, nativeID: it.NativeID}
	a.Message, _ = clip(rec.Body, 140)
	age := c.now().UnixMilli() - it.TS
	switch in.Action {
	case "react":
		e := strings.TrimSpace(in.Emoji)
		if !feat.React || e == "" || utf8.RuneCountInString(e) > 16 {
			return nil, mcpToolFailure("mux__message_action", tb.ErrUnsupported, "reactions_unavailable", nil)
		}
		if len(feat.AllowedReactions) > 0 && !slices.Contains(feat.AllowedReactions, e) {
			return nil, mcpToolFailure("mux__message_action", tb.ErrUnsupported, "reaction_rejected", nil)
		}
		a.Emoji = e
	case "edit":
		body := strings.TrimSpace(in.ReplacementBody)
		if !it.FromMe || !feat.Edit || (feat.EditMaxAgeMS > 0 && age > feat.EditMaxAgeMS) ||
			(feat.EditMaxCount > 0 && it.EditCount >= feat.EditMaxCount) {
			return nil, mcpToolFailure("mux__message_action", tb.ErrUnsupported, "message_cannot_be_edited", nil)
		}
		if body == "" || len([]rune(body)) > mcpMessageMax {
			return nil, mcpToolFailure("mux__message_action", tb.ErrInvalidArgument, "replacement_length", map[string]any{"limit": mcpMessageMax})
		}
		a.Replacement = body
	case "delete":
		if !it.FromMe || !feat.Delete || (feat.DeleteMaxAgeMS > 0 && age > feat.DeleteMaxAgeMS) {
			return nil, mcpToolFailure("mux__message_action", tb.ErrUnsupported, "delete_everyone_unavailable", nil)
		}
	}
	return a, nil
}
