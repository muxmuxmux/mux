package api

import (
	"context"

	"most/core/people"
	"most/core/store"
	tb "most/core/toolbroker"
)

// A single unavailable state avoids leaking whether a contact's saved default uses a hidden account.
type mcpDefaultChat struct {
	Status string          `json:"status"`
	Route  *mcpPersonRoute `json:"route,omitempty"`
}

type mcpPersonRoute struct {
	RouteRef  string `json:"route_ref"`
	ChatID    string `json:"chat_id"`
	Network   string `json:"network"`
	AccountID string `json:"account_id"`
	IsDefault bool   `json:"is_default,omitempty"`
}

func projectPersonRoute(cv *store.Conversation, isDefault bool) mcpPersonRoute {
	return mcpPersonRoute{RouteRef: "chat:" + idStr(cv.ID), ChatID: idStr(cv.ID), Network: cv.Network, AccountID: cv.AccountID, IsDefault: isDefault}
}

func (c *Core) mcpPreferredChat(ctx context.Context, scope *mcpScope, personID int64, filter []string) (mcpDefaultChat, error) {
	unavailable := mcpDefaultChat{Status: "unavailable"}
	cv, _, err := c.mcpDefaultContactChat(ctx, scope, personID, filter)
	if err != nil || cv == nil {
		return unavailable, err
	}
	route := projectPersonRoute(cv, true)
	return mcpDefaultChat{Status: "available", Route: &route}, nil
}

func (c *Core) mcpDefaultContactChat(ctx context.Context, scope *mcpScope, personID int64, filter []string) (*store.Conversation, string, error) {
	want, err := c.reads.PersonDefaultChannel(ctx, personID)
	if err != nil || want == nil || want.ConversationID == 0 {
		return nil, "", err
	}
	cv, err := c.reads.GetConversation(ctx, want.ConversationID)
	if err != nil || !scope.contactChat(cv, personID, filter) {
		return nil, "", err
	}
	person, err := c.mcpRoutePerson(ctx, personID)
	if err != nil || person == nil {
		return nil, "", err
	}
	route, err := c.mcpValidContactRoute(ctx, person, cv)
	if err != nil || route == nil || selectPersonDefault(want, []personDefaultRoute{*route}) == nil {
		return nil, "", err
	}
	return cv, route.Peer, nil
}

func (s *mcpScope) contactChat(cv *store.Conversation, personID int64, filter []string) bool {
	return s.conv(cv, tb.ScopeChats) && cv.Kind == "dm" && !cv.Request && !cv.ArchiveReadOnly &&
		cv.ThreadKind == "person" && cv.ThreadPersonID != nil && *cv.ThreadPersonID == personID &&
		s.accountFilter(filter)(cv) && s.call.Grant.ConversationsAllowed([]string{idStr(cv.ID)})
}

func (c *Core) mcpRoutePerson(ctx context.Context, personID int64) (*people.PersonDetail, error) {
	peopleByID, err := c.people.Summaries(ctx, []int64{personID})
	if err != nil || peopleByID[personID] == nil {
		return nil, err
	}
	return &people.PersonDetail{PersonSummary: peopleByID[personID]}, nil
}

func (c *Core) mcpValidContactRoute(ctx context.Context, person *people.PersonDetail, cv *store.Conversation) (*personDefaultRoute, error) {
	route, err := c.personChatDefaultRoute(ctx, person, cv)
	if err != nil || route == nil {
		return nil, err
	}
	if _, err = c.directBridgeRoute(cv); err != nil {
		return nil, nil
	}
	return route, nil
}

func (c *Core) mcpContactSendChat(ctx context.Context, scope *mcpScope, person, account string) (*store.Conversation, string, error) {
	personID, err := parseID(person, "person")
	if err != nil {
		return nil, "", err
	}
	if !scope.call.Grant.HasScope(tb.ScopePeople) {
		return nil, "", contactRouteFailure(tb.ErrUnauthorized, "person_scope_required")
	}
	convs, err := c.personScope(ctx, scope, personID, nil)
	if err != nil {
		return nil, "", err
	}
	if len(convs) == 0 {
		return nil, "", contactRouteFailure(tb.ErrNotFound, "no_such_contact")
	}
	if account == "" {
		cv, peer, err := c.mcpDefaultContactChat(ctx, scope, personID, nil)
		switch {
		case err != nil:
			return nil, "", contactRouteFailure(tb.ErrTemporarilyUnavailable, "contact_routes_unavailable")
		case cv == nil:
			return nil, "", contactRouteFailure(tb.ErrUnsupported, "default_chat_unavailable")
		default:
			return cv, peer, nil
		}
	}
	contact, err := c.mcpRoutePerson(ctx, personID)
	if err != nil {
		return nil, "", contactRouteFailure(tb.ErrTemporarilyUnavailable, "contact_routes_unavailable")
	}
	if contact == nil {
		return nil, "", contactRouteFailure(tb.ErrNotFound, "no_such_contact")
	}
	var selected *store.Conversation
	var peer string
	for _, cv := range convs {
		if cv.AccountID != account || !scope.contactChat(cv, personID, nil) {
			continue
		}
		route, err := c.mcpValidContactRoute(ctx, contact, cv)
		if err != nil {
			return nil, "", contactRouteFailure(tb.ErrTemporarilyUnavailable, "contact_routes_unavailable")
		}
		if route == nil {
			continue
		}
		if selected != nil {
			return nil, "", contactRouteFailure(tb.ErrInvalidArgument, "account_chats_ambiguous")
		}
		selected, peer = cv, route.Peer
	}
	if selected == nil {
		return nil, "", contactRouteFailure(tb.ErrUnsupported, "account_chat_unavailable")
	}
	return selected, peer, nil
}

func contactRouteFailure(class tb.ErrorClass, outcome string) error {
	return mcpToolFailure("mux__send_message", class, outcome, nil)
}
