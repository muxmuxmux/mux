package api

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/otp"
	"most/core/prompts"
	"most/core/sources/gmail"
	"most/core/store"
	tb "most/core/toolbroker"
)

// MuxAINetwork is the mux assistant network's ID (mux-ai plan). Its chat is excluded from every MCP and
// mux assistant tool query and route (mcp-server.md "Boundaries").
const MuxAINetwork = muxai.Network

// mcpExcludedNetworks never appear in mux.* results: the phone's call history stays on the phone
// (safety.md), and the mux assistant chat is excluded to prevent recursive ingestion.
var mcpExcludedNetworks = []string{store.PhoneHistoryNetwork, MuxAINetwork}

const mcpBodyMax = 4000

// Broker returns Core's shared tool broker (mcp-server.md "Broker").
func (c *Core) Broker() *tb.Broker { return c.broker }

func (c *Core) newBroker() *tb.Broker {
	b := tb.New(tb.Options{Now: c.now, Audit: c.mcpAuditSink(), Observer: c.mcpObserve,
		ProfileGate: c.mcpProfileGate, AutoBlock: c.autoBlockLogged, AutoLimit: c.autoLimit})
	c.registerMuxReadTools(b)
	c.registerMuxWriteTools(b)
	c.registerMuxDraftTools(b)
	c.registerMuxChatActionTools(b)
	c.registerMuxEmailWriteTools(b)
	c.registerMuxMessageActionTools(b)
	c.registerMuxBlastReadTools(b)
	c.registerMuxCalendarReadTools(b)
	c.registerMuxStoryReadTools(b)
	c.registerMuxGraphReadTools(b)
	c.registerMuxBlastWriteTools(b)
	c.registerMuxCalendarWriteTools(b)
	if c.cfg.AndroidHost && !c.cfg.MacHost {
		c.registerMuxLocalCalendarTool(b)
	}
	c.registerMuxBlastSaveTools(b)
	c.registerMuxFeedbackTool(b)
	return b
}

// mcpProfileGate rejects profiles that no longer exist.
func (c *Core) mcpProfileGate(id string) error {
	if id == store.EverythingProfile {
		return nil
	}
	profiles, err := c.reads.ListProfiles(c.ctx)
	if err != nil {
		return mcpToolFailure("shared/profile", tb.ErrTemporarilyUnavailable, "profiles_are_unavailable", nil)
	}
	for _, p := range profiles {
		if p.ID == id {
			return nil
		}
	}
	return mcpToolFailure("shared/profile", tb.ErrNotFound, "no_such_profile", nil)
}

var readOnly = tb.Annotations{ReadOnly: true, Idempotent: true}

// ---- scope helpers ----

type mcpScope struct {
	c       *Core
	call    *tb.Call
	members *store.Membership
}

func (c *Core) mcpScopeFor(ctx context.Context, call *tb.Call) (*mcpScope, error) {
	m, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, mcpToolFailure("shared/profile", tb.ErrTemporarilyUnavailable, "profiles_are_unavailable", nil)
	}
	return &mcpScope{c: c, call: call, members: m}, nil
}

// chatDomain is the read domain a conversation belongs to, or "" when MCP never exposes it.
func chatDomain(conv *store.Conversation) tb.Scope {
	switch {
	case conv == nil, conv.Kind == store.KindStoryFeed, conv.Kind == store.ConversationKindEvent,
		slices.Contains(mcpExcludedNetworks, conv.Network), conv.Network == store.CalendarFeedNetwork:
		return ""
	case conv.Kind == "email_thread":
		return tb.ScopeEmail
	}
	return tb.ScopeChats
}

// conv reports whether a conversation is visible under the call's profile, account and domain
// grants. Callers turn a false into not_found.
func (s *mcpScope) conv(conv *store.Conversation, domains ...tb.Scope) bool {
	d := chatDomain(conv)
	if d == "" || !s.call.Grant.HasScope(d) || (len(domains) > 0 && !slices.Contains(domains, d)) {
		return false
	}
	if !s.call.AccountAllowed(conv.Network, conv.AccountID) {
		return false
	}
	return s.members.In(conv, s.call.Profile)
}

// route reports whether a conversation is an exposable route inside the profile and account
// grants, whatever read domains are granted (Blast audiences, which their own grant covers).
func (s *mcpScope) route(conv *store.Conversation) bool {
	return chatDomain(conv) != "" && s.call.AccountAllowed(conv.Network, conv.AccountID) && s.members.In(conv, s.call.Profile)
}

func (s *mcpScope) accountFilter(ids []string) func(*store.Conversation) bool {
	if len(ids) == 0 {
		return func(*store.Conversation) bool { return true }
	}
	return func(cv *store.Conversation) bool { return slices.Contains(ids, cv.AccountID) }
}

func parseID(s, what string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, mcpToolFailure("shared/lookup", tb.ErrNotFound, "not_found", map[string]any{"kind": what})
	}
	return id, nil
}

func idStr(id int64) string { return strconv.FormatInt(id, 10) }

type timeRange struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// millis reads the range; dates and times without an offset are read in loc, the device's zone.
func (t *timeRange) millis(loc *time.Location) (since, until int64, err error) {
	if t == nil {
		return 0, 0, nil
	}
	parse := func(s string) (int64, error) {
		if s == "" {
			return 0, nil
		}
		// RFC 3339, or a bare date or local date-time, read in the device's time zone.
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
			var v time.Time
			var err error
			if layout == time.RFC3339 {
				v, err = time.Parse(layout, s)
			} else {
				v, err = time.ParseInLocation(layout, s, loc)
			}
			if err == nil {
				return v.UnixMilli(), nil
			}
		}
		return 0, mcpToolFailure("shared/date_range", tb.ErrInvalidArgument, "time_range_takes_rfc_3339", nil)
	}
	if since, err = parse(t.Start); err != nil {
		return
	}
	if until, err = parse(t.End); err != nil {
		return
	}
	if since > 0 && until > 0 && until <= since {
		err = mcpToolFailure("shared/date_range", tb.ErrInvalidArgument, "time_range_end_must_follow", nil)
	}
	return
}

// ---- projections ----

type mcpChat struct {
	ChatID       string `json:"chat_id"`
	Network      string `json:"network"`
	AccountID    string `json:"account_id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	LastActivity int64  `json:"last_activity_ms"`
	Unread       int    `json:"unread_count"`
	Muted        bool   `json:"muted,omitempty"`
	Archived     bool   `json:"archived,omitempty"`
	Request      bool   `json:"request,omitempty"`
	PersonID     string `json:"person_id,omitempty"`
	IsDefault    bool   `json:"is_default,omitempty"`
	// RouteRef is the exact route an action tool such as send_message takes to write to this chat.
	RouteRef string `json:"route_ref"`
}

func projectChat(cv *store.Conversation) mcpChat {
	out := mcpChat{ChatID: idStr(cv.ID), Network: cv.Network, AccountID: cv.AccountID, Kind: cv.Kind,
		Title: cv.Title, LastActivity: cv.LastActivityTS, Unread: cv.UnreadCount, Muted: cv.Muted,
		Archived: cv.Archived, Request: cv.Request, RouteRef: "chat:" + idStr(cv.ID)}
	if cv.ThreadKind == "person" && cv.ThreadPersonID != nil {
		out.PersonID = idStr(*cv.ThreadPersonID)
	}
	return out
}

// chatRecord carries a chat title, which other people can set, as untrusted data.
func chatRecord(cv *store.Conversation, profile string) tb.Record {
	return tb.Record{Trust: tb.TrustUntrusted, Kind: "chat", NetworkID: cv.Network, SourceAccountID: cv.AccountID,
		ProfileID: profile, ConversationID: idStr(cv.ID), Subject: cv.Title, Time: cv.LastActivityTS}
}

func clip(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// codeCharacters keeps the letters and digits of s in upper case, so a one-time code is found
// however it is grouped ("482 913", "482-913").
func codeCharacters(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
}

// itemRecord projects one item, or returns false for items MCP never exposes (calls, pending,
// reaction activity). One-time codes and deleted content are withheld.
func (c *Core) itemRecord(ctx context.Context, cv *store.Conversation, it *store.Item, profile string) (tb.Record, bool) {
	switch it.Kind {
	case "call", store.KindPending, store.KindReactionActivity, store.KindStory:
		return tb.Record{}, false
	}
	r := tb.Record{Trust: tb.TrustUntrusted, Kind: it.Kind, NetworkID: cv.Network, SourceAccountID: cv.AccountID,
		ProfileID: profile, ConversationID: idStr(cv.ID), ItemID: idStr(it.ID), Time: it.TS}
	snd := &tb.Sender{Name: it.SenderName, Self: it.FromMe}
	if it.SenderIdentityID != nil {
		if ident, err := c.reads.GetIdentity(ctx, *it.SenderIdentityID); err == nil && ident != nil {
			snd.ID = ident.NativeID
			if snd.Name == "" {
				snd.Name = ident.DisplayName
			}
		}
	}
	body := it.Summary
	fields := map[string]any{}
	if it.Kind == "email" {
		if p, err := gmail.DecodePayload(it.Payload); err == nil {
			r.Subject, body = p.Subject, p.Text
			if p.From.Addr != "" {
				snd.Address = p.From.Addr
			}
			if p.From.Name != "" {
				snd.Name = p.From.Name
			}
			if len(p.Attachments) > 0 {
				fields["attachment_count"] = len(p.Attachments)
			}
		}
	} else if b := messageBody(it.Payload); b != "" {
		body = b
	}
	r.Sender = snd
	switch {
	case it.Redacted:
		body = ""
		fields["deleted"] = true
	case it.Kind == "message" || it.Kind == "email":
		in := otp.Input{Network: cv.Network, Title: cv.Title, Text: body, Subject: r.Subject, SenderName: snd.Name, Sender: snd.ID}
		if it.Kind == "email" {
			in.Sender = snd.Address
		}
		if code := otp.Score(in); code != nil {
			body = ""
			if strings.Contains(codeCharacters(r.Subject), codeCharacters(code.Value)) {
				r.Subject = ""
			}
			fields["withheld"] = "one_time_code"
		}
	}
	if it.Edited {
		fields["edited"] = true
	}
	if it.SendStatus != "" {
		fields["send_status"] = it.SendStatus
	}
	r.Body, r.BodyTruncated = clip(body, mcpBodyMax)
	if len(fields) > 0 {
		r.Fields, _ = json.Marshal(fields)
	}
	return r, true
}

// ---- tools ----

func (c *Core) registerMuxReadTools(b *tb.Broker) {
	listProfilesPrompt := prompts.MustTool("mux__list_profiles")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_profiles", Group: tb.GroupRead, Title: "List profiles", Profile: tb.ProfileNone, Annotations: readOnly,
		Description: listProfilesPrompt.Description,
		Input:       listProfilesPrompt.Input,
		Run:         c.mcpListProfiles,
	})
	listAccountsPrompt := prompts.MustTool("mux__list_accounts")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_accounts", Group: tb.GroupRead, Title: "List accounts", Scopes: []tb.Scope{tb.ScopeAccounts}, Annotations: readOnly,
		Description: listAccountsPrompt.Description,
		Input:       listAccountsPrompt.Input,
		Run:         c.mcpListAccounts,
	})
	getCapabilitiesPrompt := prompts.MustTool("mux__get_capabilities")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_capabilities", Group: tb.GroupRead, Title: "Get capabilities", Scopes: []tb.Scope{tb.ScopeAccounts}, Annotations: readOnly,
		Description: getCapabilitiesPrompt.Description,
		Input:       getCapabilitiesPrompt.Input,
		Run:         c.mcpGetCapabilities,
	})
	searchChatsPrompt := prompts.MustTool("mux__search_chats")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search_chats", Group: tb.GroupRead, Title: "Search chats", Scopes: []tb.Scope{tb.ScopeChats}, Annotations: readOnly,
		Description: searchChatsPrompt.Description,
		Input:       searchChatsPrompt.Input,
		Run:         c.mcpSearchChats,
	})
	getChatPrompt := prompts.MustTool("mux__get_chat")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_chat", Group: tb.GroupRead, Title: "Get chat", Scopes: []tb.Scope{tb.ScopeChats}, Annotations: readOnly,
		Description: getChatPrompt.Description,
		Input:       getChatPrompt.Input,
		Run:         c.mcpGetChat,
	})
	listChatMembersPrompt := prompts.MustTool("mux__list_chat_members")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_chat_members", Group: tb.GroupRead, Title: "List chat members", Scopes: []tb.Scope{tb.ScopeChats, tb.ScopePeople}, Annotations: readOnly,
		Description: listChatMembersPrompt.Description,
		Input:       listChatMembersPrompt.Input,
		Run:         c.mcpListChatMembers,
	})
	listMessagesPrompt := prompts.MustTool("mux__list_messages")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_messages", Group: tb.GroupRead, Title: "List messages", Scopes: []tb.Scope{tb.ScopeMessages}, Annotations: readOnly,
		Description: listMessagesPrompt.Description,
		Input:       listMessagesPrompt.Input,
		Run:         c.mcpListMessages,
	})
	getMessagePrompt := prompts.MustTool("mux__get_message")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_message", Group: tb.GroupRead, Title: "Get message", Scopes: []tb.Scope{tb.ScopeMessages}, Annotations: readOnly,
		Description: getMessagePrompt.Description,
		Input:       getMessagePrompt.Input,
		Run:         c.mcpGetMessage,
	})
	searchMessagesPrompt := prompts.MustTool("mux__search_messages")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search_messages", Group: tb.GroupRead, Title: "Search messages", Scopes: []tb.Scope{tb.ScopeMessages}, Annotations: readOnly,
		Description: searchMessagesPrompt.Description,
		Input:       searchMessagesPrompt.Input,
		Run:         c.mcpSearchMessages,
	})
	searchEmailPrompt := prompts.MustTool("mux__search_email")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search_email", Group: tb.GroupRead, Title: "Search email", Scopes: []tb.Scope{tb.ScopeEmail}, Annotations: readOnly,
		Description: searchEmailPrompt.Description,
		Input:       searchEmailPrompt.Input,
		Run:         c.mcpSearchEmail,
	})
	getEmailPrompt := prompts.MustTool("mux__get_email")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_email", Group: tb.GroupRead, Title: "Get email", Scopes: []tb.Scope{tb.ScopeEmail}, Annotations: readOnly,
		Description: getEmailPrompt.Description,
		Input:       getEmailPrompt.Input,
		Run:         c.mcpGetEmail,
	})
	searchContactsPrompt := prompts.MustTool("mux__search_contacts")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search_contacts", Group: tb.GroupRead, Title: "Search contacts", Scopes: []tb.Scope{tb.ScopePeople}, Annotations: readOnly,
		Description: searchContactsPrompt.Description,
		Input:       searchContactsPrompt.Input,
		Run:         c.mcpSearchContacts,
	})
	getPersonPrompt := prompts.MustTool("mux__get_person")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_person", Group: tb.GroupRead, Title: "Get person", Scopes: []tb.Scope{tb.ScopePeople}, Annotations: readOnly,
		Description: getPersonPrompt.Description,
		Input:       getPersonPrompt.Input,
		Run:         c.mcpGetPerson,
	})
	listRoutesPrompt := prompts.MustTool("mux__list_routes")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_routes", Group: tb.GroupRead, Title: "List routes", Scopes: []tb.Scope{tb.ScopePeople, tb.ScopeAccounts}, Annotations: readOnly,
		Description: listRoutesPrompt.Description,
		Input:       listRoutesPrompt.Input,
		Run:         c.mcpListRoutes,
	})
	searchPrompt := prompts.MustTool("mux__search")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search", Group: tb.GroupRead, Title: "Search", Annotations: readOnly,
		Description: searchPrompt.Description,
		Input:       searchPrompt.Input,
		Run:         c.mcpSearch,
	})
	getOperationPrompt := prompts.MustTool("mux__get_operation")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_operation", Group: tb.GroupRead, Title: "Get operation", Annotations: readOnly, Profile: tb.ProfileNone,
		Description: getOperationPrompt.Description,
		Input:       getOperationPrompt.Input,
		Run:         c.mcpGetOperation,
	})
	searchDocsPrompt := prompts.MustTool("mux__search_docs")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.search_docs", Group: tb.GroupRead, Title: "Search Mux tool docs", Annotations: readOnly, Profile: tb.ProfileNone,
		Description: searchDocsPrompt.Description,
		Input:       searchDocsPrompt.Input,
		Run:         c.mcpSearchDocs,
	})
}

func (c *Core) mcpListProfiles(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in tb.Page
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	profiles, err := c.reads.ListProfiles(ctx)
	if err != nil {
		return nil, mcpToolFailure("mux__list_profiles", tb.ErrTemporarilyUnavailable, "profiles_are_unavailable", nil)
	}
	type prof struct {
		ID   string `json:"profile_id"`
		Name string `json:"name"`
	}
	out := []prof{}
	if call.Grant.HasProfile(store.EverythingProfile) {
		out = append(out, prof{ID: store.EverythingProfile, Name: "Everything"})
	}
	for _, p := range profiles {
		if call.Grant.HasProfile(p.ID) {
			out = append(out, prof{ID: p.ID, Name: p.Name})
		}
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__list_profiles", "success", map[string]any{"profiles": out})
}

func (c *Core) mcpListAccounts(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		Network   string `json:"network"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return nil, mcpToolFailure("mux__list_accounts", tb.ErrTemporarilyUnavailable, "accounts_are_unavailable", nil)
	}
	type acct struct {
		ID      string `json:"account_id"`
		Network string `json:"network"`
		Label   string `json:"label"`
		State   string `json:"state,omitempty"`
	}
	out := []acct{}
	for _, a := range accounts {
		if slices.Contains(mcpExcludedNetworks, a.Network) || !call.AccountAllowed(a.Network, a.ID) ||
			(in.Network != "" && a.Network != in.Network) || (a.Network == macPhotosNetwork && !c.cfg.MacHost) {
			continue
		}
		label := accountPrefsIn(ctx, c.reads, a.ID).Label
		if label == "" {
			label = a.RemoteName
		}
		out = append(out, acct{ID: a.ID, Network: a.Network, Label: label, State: a.State})
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__list_accounts", "success", map[string]any{"accounts": out})
}

type keysetCursor struct {
	TS int64 `json:"t"`
	ID int64 `json:"i"`
}

// collectChats pages conversations through the keyset query and keeps those in scope.
func (c *Core) collectChats(ctx context.Context, call *tb.Call, s *mcpScope, q store.ConversationPage, keep func(*store.Conversation) bool, size int) ([]*store.Conversation, *keysetCursor, error) {
	var out []*store.Conversation
	q.ExcludeNetworks = mcpExcludedNetworks
	const batch, maxScan = 200, 5000
	scanned := 0
	for scanned < maxScan {
		q.Limit = batch
		rows, err := c.reads.ConversationsKeyset(ctx, q)
		if err != nil {
			return nil, nil, mcpToolFailure("shared/chat", tb.ErrTemporarilyUnavailable, "chats_are_unavailable", nil)
		}
		for _, cv := range rows {
			q.BeforeTS, q.BeforeID = cv.LastActivityTS, cv.ID
			if s.conv(cv, tb.ScopeChats) && keep(cv) {
				out = append(out, cv)
				if len(out) == size {
					return out, &keysetCursor{TS: cv.LastActivityTS, ID: cv.ID}, nil
				}
			}
		}
		scanned += len(rows)
		if len(rows) < batch {
			return out, nil, nil
		}
	}
	// Scanned the bound without filling the page: continue from here next time.
	return out, &keysetCursor{TS: q.BeforeTS, ID: q.BeforeID}, nil
}

func (c *Core) mcpSearchChats(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID  string   `json:"profile_id"`
		Query      string   `json:"query"`
		AccountIDs []string `json:"account_ids"`
		Archived   *bool    `json:"archived"`
		Kind       string   `json:"kind"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	q := store.ConversationPage{Query: strings.TrimSpace(in.Query), Archived: in.Archived, Kind: in.Kind}
	if in.Cursor != "" {
		var cur keysetCursor
		if err := call.OpenCursor(in.Cursor, &cur); err != nil {
			return nil, err
		}
		q.BeforeTS, q.BeforeID = cur.TS, cur.ID
	}
	convs, next, err := c.collectChats(ctx, call, s, q, s.accountFilter(in.AccountIDs), in.Size())
	if err != nil {
		return nil, err
	}
	r := &tb.Result{}
	chats := make([]mcpChat, 0, len(convs))
	defaults := make(map[int64]mcpDefaultChat)
	for _, cv := range convs {
		chat := projectChat(cv)
		if cv.Kind == "dm" && cv.ThreadKind == "person" && cv.ThreadPersonID != nil {
			personID := *cv.ThreadPersonID
			preferred, found := defaults[personID]
			if !found {
				preferred, err = c.mcpPreferredChat(ctx, s, personID, in.AccountIDs)
				if err != nil {
					return nil, mcpToolFailure("shared/chat", tb.ErrTemporarilyUnavailable, "chats_are_unavailable", nil)
				}
				defaults[personID] = preferred
			}
			chat.IsDefault = preferred.Route != nil && preferred.Route.ChatID == chat.ChatID
		}
		chats = append(chats, chat)
		r.Records = append(r.Records, c.muxAILinkRecord(ctx, call, chatRecord(cv, call.Profile), cv))
	}
	if next != nil {
		if r.NextCursor, err = call.SealCursor(next); err != nil {
			return nil, err
		}
	}
	return r, mcpToolData(r, "mux__search_chats", "success", map[string]any{"chats": chats})
}

// scopedConv loads a chat by its opaque ID and checks it; anything else is not_found.
func (c *Core) scopedConv(ctx context.Context, s *mcpScope, chatID string, domains ...tb.Scope) (*store.Conversation, error) {
	id, err := parseID(chatID, "chat")
	if err != nil {
		return nil, err
	}
	cv, err := c.reads.GetConversation(ctx, id)
	if err != nil {
		return nil, mcpToolFailure("shared/chat", tb.ErrTemporarilyUnavailable, "chat_is_unavailable", nil)
	}
	if cv == nil || !s.conv(cv, domains...) {
		return nil, mcpToolFailure("shared/chat", tb.ErrNotFound, "no_such_chat", nil)
	}
	return cv, nil
}

func (c *Core) mcpGetChat(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		ChatID    string `json:"chat_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	cv, err := c.scopedConv(ctx, s, in.ChatID, tb.ScopeChats)
	if err != nil {
		return nil, err
	}
	r := &tb.Result{Records: []tb.Record{c.muxAILinkRecord(ctx, call, chatRecord(cv, call.Profile), cv)}}
	chat := projectChat(cv)
	if cv.Kind == "dm" && cv.ThreadKind == "person" && cv.ThreadPersonID != nil {
		preferred, err := c.mcpPreferredChat(ctx, s, *cv.ThreadPersonID, nil)
		if err != nil {
			return nil, mcpToolFailure("shared/chat", tb.ErrTemporarilyUnavailable, "chat_is_unavailable", nil)
		}
		chat.IsDefault = preferred.Route != nil && preferred.Route.ChatID == chat.ChatID
	}
	return r, mcpToolData(r, "mux__get_chat", "success", map[string]any{"chat": chat})
}

func (c *Core) mcpListChatMembers(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		ChatID    string `json:"chat_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	cv, err := c.scopedConv(ctx, s, in.ChatID, tb.ScopeChats)
	if err != nil {
		return nil, err
	}
	members, err := c.reads.ThreadParticipants(ctx, cv.ID, call.Profile)
	if err != nil {
		return nil, mcpToolFailure("mux__list_chat_members", tb.ErrTemporarilyUnavailable, "members_are_unavailable", nil)
	}
	start := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &start); err != nil {
			return nil, err
		}
	}
	r := &tb.Result{}
	type member struct {
		PersonID string `json:"person_id"`
	}
	out := []member{}
	end := min(len(members), start+in.Size())
	for _, m := range members[min(start, len(members)):end] {
		out = append(out, member{PersonID: idStr(m.PersonID)})
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "person", NetworkID: cv.Network,
			SourceAccountID: cv.AccountID, ProfileID: call.Profile, ConversationID: idStr(cv.ID),
			ItemID: idStr(m.PersonID), Sender: &tb.Sender{Name: m.Name}})
	}
	if end < len(members) {
		if r.NextCursor, err = call.SealCursor(end); err != nil {
			return nil, err
		}
	}
	return r, mcpToolData(r, "mux__list_chat_members", "success", map[string]any{"members": out})
}

func (c *Core) mcpListMessages(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string     `json:"profile_id"`
		ChatID    string     `json:"chat_id"`
		TimeRange *timeRange `json:"time_range"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	cv, err := c.scopedConv(ctx, s, in.ChatID, tb.ScopeChats)
	if err != nil {
		return nil, err
	}
	since, until, err := in.TimeRange.millis(c.location())
	if err != nil {
		return nil, err
	}
	q := store.ItemPage{ConversationID: cv.ID, SinceTS: since, UntilTS: until}
	if in.Cursor != "" {
		var cur keysetCursor
		if err := call.OpenCursor(in.Cursor, &cur); err != nil {
			return nil, err
		}
		q.BeforeTS, q.BeforeID = cur.TS, cur.ID
	}
	size := in.Size()
	r := &tb.Result{}
	var last *store.Item
	for len(r.Records) < size {
		q.Limit = size + 1
		items, err := c.reads.ItemsKeyset(ctx, q)
		if err != nil {
			return nil, mcpToolFailure("mux__list_messages", tb.ErrTemporarilyUnavailable, "messages_are_unavailable", nil)
		}
		leftover := false
		for _, it := range items {
			if len(r.Records) == size {
				leftover = true
				break
			}
			q.BeforeTS, q.BeforeID, last = it.TS, it.ID, it
			if rec, ok := c.itemRecord(ctx, cv, it, call.Profile); ok {
				r.Records = append(r.Records, c.muxAIItemLink(ctx, call, rec, cv, it))
			}
		}
		// A short batch ends the chat only when the page took all of it.
		if !leftover && len(items) < q.Limit {
			last = nil // exhausted
			break
		}
	}
	if last != nil {
		if r.NextCursor, err = call.SealCursor(keysetCursor{TS: last.TS, ID: last.ID}); err != nil {
			return nil, err
		}
	}
	return r, mcpToolData(r, "mux__list_messages", "success", map[string]any{"chat_id": idStr(cv.ID), "count": len(r.Records)})
}

func (c *Core) mcpGetMessage(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		ChatID    string `json:"chat_id"`
		MessageID string `json:"message_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	cv, err := c.scopedConv(ctx, s, in.ChatID, tb.ScopeChats)
	if err != nil {
		return nil, err
	}
	id, err := parseID(in.MessageID, "message")
	if err != nil {
		return nil, err
	}
	it, err := c.reads.GetItem(ctx, id)
	if err != nil {
		return nil, mcpToolFailure("mux__get_message", tb.ErrTemporarilyUnavailable, "message_is_unavailable", nil)
	}
	if it == nil || it.ConversationID != cv.ID || it.RelationType != "" {
		return nil, mcpToolFailure("mux__get_message", tb.ErrNotFound, "no_such_message", nil)
	}
	rec, ok := c.itemRecord(ctx, cv, it, call.Profile)
	if !ok {
		return nil, mcpToolFailure("mux__get_message", tb.ErrNotFound, "no_such_message", nil)
	}
	return &tb.Result{Records: []tb.Record{c.muxAIItemLink(ctx, call, rec, cv, it)}}, nil
}

const mcpSearchCap = 500

func (c *Core) mcpSearchMessages(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	return c.mcpSearchItems(ctx, call, tb.ScopeChats)
}

// emailPreviewMax bounds an email's text in search results; get_email returns the rest.
const emailPreviewMax = 400

// mcpEmailCursor continues an email search. AnyWord records that the list's first hits matched only
// some of the words, so its later pages stay with that list.
type mcpEmailCursor struct {
	keysetCursor
	AnyWord bool `json:"a,omitempty"`
}

// mcpSearchEmail finds email by sender, recipient, subject, keywords and dates (store.SearchEmail),
// keeping each hit to a preview with the IDs get_email takes.
func (c *Core) mcpSearchEmail(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID  string     `json:"profile_id"`
		Query      string     `json:"query"`
		From       string     `json:"from"`
		To         string     `json:"to"`
		Subject    string     `json:"subject"`
		AccountIDs []string   `json:"account_ids"`
		Folders    []string   `json:"folders"`
		TimeRange  *timeRange `json:"time_range"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	since, until, err := in.TimeRange.millis(c.location())
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	// Gmail-style operators in the query become filters; explicit fields win.
	op := parseEmailOperators(in.Query, c.now().In(c.location()))
	pick := func(explicit, fromOp string) string {
		if strings.TrimSpace(explicit) != "" {
			return explicit
		}
		return fromOp
	}
	if since == 0 {
		since = op.SinceTS
	}
	if until == 0 {
		until = op.UntilTS
	}
	if len(in.Folders) == 0 {
		in.Folders = op.Folders
	}
	q := store.EmailQuery{Words: op.Words, From: pick(in.From, op.From), To: pick(in.To, op.To),
		Subject: pick(in.Subject, op.Subject), AccountIDs: in.AccountIDs, SinceTS: since, UntilTS: until}
	var cur mcpEmailCursor
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &cur); err != nil {
			return nil, err
		}
		q.BeforeTS, q.BeforeID = cur.TS, cur.ID
	}
	size := in.Size()
	keepAcct := s.accountFilter(in.AccountIDs)
	convs := map[int64]*store.Conversation{}
	r := &tb.Result{}
	anyWord := false
	// A list keeps the matching of its first hits: every word, or some words when no email had
	// them all. The store retries with any word whenever every-word matching finds nothing, which
	// on a later read only means those matches ran out.
	settled, someWords := in.Cursor != "", cur.AnyWord
	var last *store.Item
	more, unscanned := false, false
	// Hits outside the grant or folders are skipped, so fetch pages until this one is full.
	for range 10 {
		q.Limit = size * 2
		hits, err := c.reads.SearchEmail(ctx, q)
		if err != nil {
			return nil, mcpToolFailure("mux__search_email", tb.ErrTemporarilyUnavailable, "search_is_unavailable", nil)
		}
		if settled && !someWords && hits.AnyWord {
			unscanned = false
			break
		}
		if len(hits.IDs) > 0 {
			settled, someWords = true, someWords || hits.AnyWord
		}
		anyWord = anyWord || hits.AnyWord
		for _, id := range hits.IDs {
			it, err := c.reads.GetItem(ctx, id)
			if err != nil || it == nil {
				continue
			}
			q.BeforeTS, q.BeforeID = it.TS, it.ID
			if len(r.Records) == size {
				more = true
				break
			}
			cv, seen := convs[it.ConversationID]
			if !seen {
				cv, _ = c.reads.GetConversation(ctx, it.ConversationID)
				if cv != nil && !(s.conv(cv, tb.ScopeEmail) && keepAcct(cv)) {
					cv = nil
				}
				convs[it.ConversationID] = cv
			}
			if cv == nil || (len(in.Folders) > 0 && !inFolders(it, in.Folders)) {
				continue
			}
			rec, ok := c.itemRecord(ctx, cv, it, call.Profile)
			if !ok {
				continue
			}
			rec.Body, rec.BodyTruncated = clip(rec.Body, emailPreviewMax)
			r.Records = append(r.Records, c.muxAIItemLink(ctx, call, rec, cv, it))
			last = it
		}
		unscanned = !more && len(hits.IDs) == q.Limit
		if !unscanned {
			break
		}
	}
	var next *keysetCursor
	if more && last != nil {
		next = &keysetCursor{TS: last.TS, ID: last.ID}
	} else if unscanned && q.BeforeID != 0 {
		// Scanned the bound without filling the page: continue from here next time.
		next = &keysetCursor{TS: q.BeforeTS, ID: q.BeforeID}
	}
	if next != nil {
		if r.NextCursor, err = call.SealCursor(mcpEmailCursor{keysetCursor: *next, AnyWord: someWords}); err != nil {
			return nil, err
		}
	}
	data := map[string]any{"count": len(r.Records)}
	if anyWord {
		data["some_words"] = true
	}
	if len(r.Records) == 0 && next == nil {
		data["no_matches"] = true
	}
	return r, mcpToolData(r, "mux__search_email", "success", data)
}

// mcpSearchItems is full-text search over the items of one domain's conversations.
func (c *Core) mcpSearchItems(ctx context.Context, call *tb.Call, domain tb.Scope) (*tb.Result, error) {
	var in struct {
		ProfileID  string     `json:"profile_id"`
		Query      string     `json:"query"`
		AccountIDs []string   `json:"account_ids"`
		ChatIDs    []string   `json:"chat_ids"`
		Folders    []string   `json:"folders"`
		TimeRange  *timeRange `json:"time_range"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, mcpToolFailure("mux__search_messages", tb.ErrInvalidArgument, "query_is_required", nil)
	}
	since, until, err := in.TimeRange.millis(c.location())
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	start := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &start); err != nil {
			return nil, err
		}
	}
	// Requests arrive as sentences: drop the words that never help, match every remaining word,
	// and when that finds nothing match any of them.
	words := store.EmailWords(in.Query)
	if len(words) == 0 {
		words = strings.Fields(in.Query)
	}
	hits, err := c.reads.Search(ctx, strings.Join(words, " "), mcpSearchCap)
	anyWord := false
	// A chat or person named by every word is no message.
	isItem := func(h *store.SearchHit) bool { return h.Kind == "item" }
	if err == nil && len(words) > 1 && !slices.ContainsFunc(hits, isItem) {
		hits, err = c.reads.SearchAnyWord(ctx, words, mcpSearchCap)
		anyWord = slices.ContainsFunc(hits, isItem)
	}
	if err != nil {
		return nil, mcpToolFailure("mux__search_messages", tb.ErrTemporarilyUnavailable, "search_is_unavailable", nil)
	}
	keepAcct := s.accountFilter(in.AccountIDs)
	convs := map[int64]*store.Conversation{}
	r := &tb.Result{}
	size := in.Size()
	next := -1
	for i, h := range hits {
		if h.Kind != "item" || i < start {
			continue
		}
		it, err := c.reads.GetItem(ctx, h.Ref)
		if err != nil || it == nil || it.RelationType != "" || (since > 0 && it.TS < since) || (until > 0 && it.TS >= until) {
			continue
		}
		if len(in.ChatIDs) > 0 && !slices.Contains(in.ChatIDs, idStr(it.ConversationID)) {
			continue
		}
		cv, seen := convs[it.ConversationID]
		if !seen {
			cv, _ = c.reads.GetConversation(ctx, it.ConversationID)
			if cv != nil && !(s.conv(cv, domain) && keepAcct(cv)) {
				cv = nil
			}
			convs[it.ConversationID] = cv
		}
		if cv == nil {
			continue
		}
		if len(in.Folders) > 0 && !inFolders(it, in.Folders) {
			continue
		}
		rec, ok := c.itemRecord(ctx, cv, it, call.Profile)
		if !ok || rec.Body == "" {
			continue // withheld or deleted content cannot match visibly
		}
		if len(r.Records) == size {
			next = i
			break
		}
		r.Records = append(r.Records, c.muxAIItemLink(ctx, call, rec, cv, it))
	}
	if next >= 0 {
		if r.NextCursor, err = call.SealCursor(next); err != nil {
			return nil, err
		}
	}
	r.Truncated = len(hits) == mcpSearchCap && next < 0
	data := map[string]any{"count": len(r.Records)}
	if anyWord {
		data["some_words"] = true
	}
	if len(r.Records) == 0 {
		data["no_matches"] = true
	}
	return r, mcpToolData(r, "mux__search_messages", "success", data)
}

// personScope returns a person's chats that are visible to the call.
func (c *Core) personScope(ctx context.Context, s *mcpScope, personID int64, accountIDs []string) ([]*store.Conversation, error) {
	convs, _, err := c.reads.PersonConversations(ctx, personID)
	if err != nil {
		return nil, mcpToolFailure("shared/people", tb.ErrTemporarilyUnavailable, "people_are_unavailable", nil)
	}
	keep := s.accountFilter(accountIDs)
	var out []*store.Conversation
	for _, cv := range convs {
		if s.conv(cv) && keep(cv) {
			out = append(out, cv)
		}
	}
	return out, nil
}

type mcpPersonHit struct {
	PersonID    string         `json:"person_id"`
	DefaultChat mcpDefaultChat `json:"default_chat"`
}

func (c *Core) mcpSearchContacts(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID  string   `json:"profile_id"`
		Query      string   `json:"query"`
		AccountIDs []string `json:"account_ids"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	start := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &start); err != nil {
			return nil, err
		}
	}
	hits, err := c.reads.Search(ctx, in.Query, mcpSearchCap)
	if err != nil {
		return nil, mcpToolFailure("mux__search_contacts", tb.ErrTemporarilyUnavailable, "search_is_unavailable", nil)
	}
	r := &tb.Result{}
	out := []mcpPersonHit{}
	next := -1
	for i, h := range hits {
		if h.Kind != "person" || i < start {
			continue
		}
		convs, err := c.personScope(ctx, s, h.Ref, in.AccountIDs)
		if err != nil {
			return nil, err
		}
		if len(convs) == 0 {
			continue
		}
		if len(out) == in.Size() {
			next = i
			break
		}
		preferred, err := c.mcpPreferredChat(ctx, s, h.Ref, in.AccountIDs)
		if err != nil {
			return nil, mcpToolFailure("mux__search_contacts", tb.ErrTemporarilyUnavailable, "search_is_unavailable", nil)
		}
		out = append(out, mcpPersonHit{PersonID: idStr(h.Ref), DefaultChat: preferred})
		r.Records = append(r.Records, c.muxAILinkRecord(ctx, call, tb.Record{Trust: tb.TrustUntrusted, Kind: "person", ProfileID: call.Profile,
			ItemID: idStr(h.Ref), Sender: &tb.Sender{Name: h.Text}}, convs[0]))
	}
	if next >= 0 {
		if r.NextCursor, err = call.SealCursor(next); err != nil {
			return nil, err
		}
	}
	return r, mcpToolData(r, "mux__search_contacts", "success", map[string]any{"people": out})
}

// mcpHiddenIdentities are the person's identities that only chats outside the call's grant show, so
// a merged person never reveals another account of a granted network.
func (c *Core) mcpHiddenIdentities(ctx context.Context, s *mcpScope, personID int64) (map[int64]bool, error) {
	convs, _, err := c.reads.PersonConversations(ctx, personID)
	if err != nil {
		return nil, err
	}
	hidden, shown := map[int64]bool{}, map[int64]bool{}
	for _, cv := range convs {
		ids, err := c.reads.ConversationIdentities(ctx, cv.ID)
		if err != nil {
			return nil, err
		}
		seen := hidden
		if s.conv(cv) {
			seen = shown
		}
		for _, id := range ids {
			seen[id] = true
		}
	}
	for id := range shown {
		delete(hidden, id)
	}
	return hidden, nil
}

func (c *Core) mcpGetPerson(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		PersonID  string `json:"person_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	id, err := parseID(in.PersonID, "person")
	if err != nil {
		return nil, err
	}
	convs, err := c.personScope(ctx, s, id, nil)
	if err != nil {
		return nil, err
	}
	name, ok, err := c.reads.PersonDisplayName(ctx, id)
	if err != nil || !ok || len(convs) == 0 {
		return nil, mcpToolFailure("mux__get_person", tb.ErrNotFound, "no_such_person", nil)
	}
	nets := map[string]bool{}
	for _, cv := range convs {
		nets[cv.Network] = true
	}
	idents, err := c.reads.PersonIdentities(ctx, id)
	if err != nil {
		return nil, mcpToolFailure("mux__get_person", tb.ErrTemporarilyUnavailable, "people_are_unavailable", nil)
	}
	hidden, err := c.mcpHiddenIdentities(ctx, s, id)
	if err != nil {
		return nil, mcpToolFailure("mux__get_person", tb.ErrTemporarilyUnavailable, "people_are_unavailable", nil)
	}
	r := &tb.Result{Records: []tb.Record{c.muxAILinkRecord(ctx, call, tb.Record{Trust: tb.TrustUntrusted, Kind: "person", ProfileID: call.Profile,
		ItemID: idStr(id), Sender: &tb.Sender{Name: name}}, convs[0])}}
	for _, ident := range idents {
		if !nets[ident.Network] || hidden[ident.ID] {
			continue // only networks the grant already shows for this person
		}
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "identity", NetworkID: ident.Network,
			ProfileID: call.Profile, ItemID: idStr(ident.ID), Sender: &tb.Sender{ID: ident.NativeID, Name: ident.DisplayName}})
	}
	chats := make([]string, 0, len(convs))
	for _, cv := range convs {
		chats = append(chats, idStr(cv.ID))
	}
	preferred, err := c.mcpPreferredChat(ctx, s, id, nil)
	if err != nil {
		return nil, mcpToolFailure("mux__get_person", tb.ErrTemporarilyUnavailable, "people_are_unavailable", nil)
	}
	return r, mcpToolData(r, "mux__get_person", "success", map[string]any{"chat_ids": chats, "person_id": idStr(id), "default_chat": preferred})
}

func (c *Core) mcpListRoutes(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		PersonID  string `json:"person_id"`
		AccountID string `json:"account_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	id, err := parseID(in.PersonID, "person")
	if err != nil {
		return nil, err
	}
	var accts []string
	if in.AccountID != "" {
		accts = []string{in.AccountID}
	}
	convs, err := c.personScope(ctx, s, id, accts)
	if err != nil {
		return nil, err
	}
	if len(convs) == 0 {
		var visible []*store.Conversation
		if in.AccountID != "" {
			visible, err = c.personScope(ctx, s, id, nil)
			if err != nil {
				return nil, err
			}
		}
		if len(visible) == 0 {
			return nil, mcpToolFailure("mux__list_routes", tb.ErrNotFound, "no_such_person", nil)
		}
	}
	preferred, err := c.mcpPreferredChat(ctx, s, id, accts)
	if err != nil {
		return nil, mcpToolFailure("shared/people", tb.ErrTemporarilyUnavailable, "people_are_unavailable", nil)
	}
	var cur keysetCursor
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &cur); err != nil {
			return nil, err
		}
	}
	r := &tb.Result{}
	out := []mcpPersonRoute{}
	var last keysetCursor
	for _, cv := range convs { // newest activity first
		if in.Cursor != "" && (cv.LastActivityTS > cur.TS || (cv.LastActivityTS == cur.TS && cv.ID >= cur.ID)) {
			continue
		}
		if len(out) == in.Size() {
			if r.NextCursor, err = call.SealCursor(last); err != nil {
				return nil, err
			}
			break
		}
		last = keysetCursor{TS: cv.LastActivityTS, ID: cv.ID}
		out = append(out, projectPersonRoute(cv, preferred.Route != nil && preferred.Route.ChatID == idStr(cv.ID)))
	}
	return r, mcpToolData(r, "mux__list_routes", "success", map[string]any{"person_id": idStr(id), "routes": out, "default_chat": preferred})
}

func (c *Core) mcpSearch(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID  string   `json:"profile_id"`
		Query      string   `json:"query"`
		Kinds      []string `json:"kinds"`
		AccountIDs []string `json:"account_ids"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	want := func(k string, sc tb.Scope) bool {
		return call.Grant.HasScope(sc) && (len(in.Kinds) == 0 || slices.Contains(in.Kinds, k))
	}
	r := &tb.Result{}
	data := map[string]any{}
	sub := func(tool string, f func(context.Context, *tb.Call) (*tb.Result, error), args map[string]any) error {
		args["profile_id"] = call.Profile
		args["limit"] = 5
		if len(in.AccountIDs) > 0 {
			args["account_ids"] = in.AccountIDs
		}
		raw, _ := json.Marshal(args)
		sc := *call
		sc.Args = raw
		res, err := f(ctx, &sc)
		if err != nil {
			return err
		}
		r.Records = append(r.Records, res.Records...)
		var d map[string]any
		_ = json.Unmarshal(res.Data, &d)
		for k, v := range d {
			if k != "count" {
				data[k] = v
			}
		}
		r.Truncated = r.Truncated || res.Truncated || res.NextCursor != ""
		return nil
	}
	if want("chats", tb.ScopeChats) {
		if err := sub("chats", c.mcpSearchChats, map[string]any{"query": in.Query}); err != nil {
			return nil, err
		}
	}
	if want("people", tb.ScopePeople) {
		if err := sub("people", c.mcpSearchContacts, map[string]any{"query": in.Query}); err != nil {
			return nil, err
		}
	}
	if want("messages", tb.ScopeMessages) {
		if err := sub("messages", c.mcpSearchMessages, map[string]any{"query": in.Query}); err != nil {
			return nil, err
		}
	}
	if want("email", tb.ScopeEmail) {
		if err := sub("email", c.mcpSearchEmail, map[string]any{"query": in.Query}); err != nil {
			return nil, err
		}
	}
	if len(r.Records) > 0 {
		delete(data, "hint") // one domain found nothing, but the search as a whole did not
	}
	hasEarlierField := false
	for _, field := range []string{"chats", "hint", "matched", "note", "people"} {
		if _, present := data[field]; present {
			if hasEarlierField {
				data["before_"+field] = true
			}
			hasEarlierField = true
		}
	}
	return r, mcpToolData(r, "mux__search", "success", data)
}

func (c *Core) mcpGetOperation(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		OperationID string `json:"operation_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	op, err := call.Operation(in.OperationID)
	if err != nil {
		return nil, err
	}
	data := map[string]any{"operation_id": op.ID, "tool": op.Tool, "state": op.State, "summary": op.Review.Summary,
		"expires": op.Expires}
	if op.Outcome != nil {
		if op.Outcome.Error != nil {
			data["error"] = op.Outcome.Error
		} else if len(op.Outcome.Data) > 0 {
			data["result"] = op.Outcome.Data
		}
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__get_operation", "success", data)
}

func (c *Core) mcpGetEmail(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		AccountID string `json:"account_id"`
		ItemID    string `json:"item_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	id, err := parseID(in.ItemID, "email")
	if err != nil {
		return nil, err
	}
	it, err := c.reads.GetItem(ctx, id)
	if err != nil {
		return nil, mcpToolFailure("mux__get_email", tb.ErrTemporarilyUnavailable, "email_is_unavailable", nil)
	}
	if it == nil || it.Kind != "email" || it.AccountID != in.AccountID {
		return nil, mcpToolFailure("mux__get_email", tb.ErrNotFound, "no_such_email", nil)
	}
	cv, err := c.reads.GetConversation(ctx, it.ConversationID)
	if err != nil || cv == nil || !s.conv(cv, tb.ScopeEmail) {
		return nil, mcpToolFailure("mux__get_email", tb.ErrNotFound, "no_such_email", nil)
	}
	rec, ok := c.itemRecord(ctx, cv, it, call.Profile)
	if !ok {
		return nil, mcpToolFailure("mux__get_email", tb.ErrNotFound, "no_such_email", nil)
	}
	return &tb.Result{Records: []tb.Record{c.muxAIItemLink(ctx, call, rec, cv, it)}}, nil
}

// inFolders reports whether an email carries one of the provider labels or folders.
func inFolders(it *store.Item, folders []string) bool {
	if it.Kind != "email" {
		return false
	}
	p, err := gmail.DecodePayload(it.Payload)
	if err != nil {
		return false
	}
	for _, l := range p.Labels {
		for _, f := range folders {
			if strings.EqualFold(l, f) {
				return true
			}
		}
	}
	return false
}

func (c *Core) mcpGetCapabilities(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		AccountID string `json:"account_id"`
		ChatID    string `json:"chat_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	a, err := c.reads.GetAccount(ctx, in.AccountID)
	if err != nil {
		return nil, mcpToolFailure("mux__get_capabilities", tb.ErrTemporarilyUnavailable, "accounts_are_unavailable", nil)
	}
	if a == nil || slices.Contains(mcpExcludedNetworks, a.Network) || !call.AccountAllowed(a.Network, a.ID) {
		return nil, mcpToolFailure("mux__get_capabilities", tb.ErrNotFound, "no_such_account", nil)
	}
	data := map[string]any{"account_id": a.ID, "network": a.Network, "state": a.State}
	if info := c.networkInfo(a.Network); info != nil && info.Capabilities != nil {
		data["capabilities"] = info.Capabilities
		data["running"] = info.Running
	} else {
		data["capabilities"] = nil
		data["no_capability_table"] = true
	}
	if in.ChatID != "" {
		s, err := c.mcpScopeFor(ctx, call)
		if err != nil {
			return nil, err
		}
		cv, err := c.scopedConv(ctx, s, in.ChatID)
		if err != nil || cv.AccountID != a.ID {
			return nil, mcpToolFailure("mux__get_capabilities", tb.ErrNotFound, "no_such_chat", nil)
		}
		data["chat_id"] = idStr(cv.ID)
		data["can_send"] = false
		switch {
		case cv.Request:
			data["pending_request"] = true
		case c.chatSendAccess(cv, chatSendProfile(call.Profile)) != nil:
			data["outside_profile"] = true
		case !call.Grant.HasScope(tb.ScopeChatSend):
			data["no_send_grant"] = true
		default:
			data["can_send"] = true
		}
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__get_capabilities", "success", data)
}
