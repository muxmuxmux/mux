package networks

import (
	"context"
	"errors"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// Network-side person actions that bridgev2 has no event for (people.md "On the network"):
// closing a DM where the connector has no delete-chat handler, and removing a connection.

// ErrPersonActionUnsupported reports a person action the login's connector cannot make.
var ErrPersonActionUnsupported = errors.New("this network can't do that from mux")

// connectionRemover is the method the muxmuxmux forks add for Remove connection (Telegram
// contacts.deleteContacts, an XMPP roster removal).
type connectionRemover interface {
	RemoveConnection(ctx context.Context, userID networkid.UserID) error
}

// directDM closes a 1:1 chat through the connector's own session, for a connector with no
// delete-chat handler (Discord). Nil when no linked connector needs it.
var directDM = map[string]func(ctx context.Context, login *bridgev2.UserLogin, portal networkid.PortalKey) error{}

// directRemover removes a connection through the connector's own session (Discord's friends).
var directRemover = map[string]func(ctx context.Context, login *bridgev2.UserLogin, userID networkid.UserID) error{}

// CanCloseDM reports whether network closes a DM through the connector's session.
func CanCloseDM(network string) bool { return directDM[network] != nil }

// CloseDM closes a 1:1 chat on the network through the connector's session.
func CloseDM(ctx context.Context, network string, login *bridgev2.UserLogin, portal networkid.PortalKey) error {
	f := directDM[network]
	if f == nil || login == nil {
		return ErrPersonActionUnsupported
	}
	return f(ctx, login, portal)
}

// CanRemoveConnection reports whether the login can remove a connection: its network declares it
// and the connector has a way to make the call.
func CanRemoveConnection(network string, login *bridgev2.UserLogin) bool {
	n, err := Get(network)
	if err != nil || !n.Caps.RemoveConnection.Supported || login == nil || login.Client == nil {
		return false
	}
	if _, ok := login.Client.(connectionRemover); ok {
		return true
	}
	return directRemover[network] != nil
}

// RemoveConnection removes the user from the account's contacts or friends on the network.
func RemoveConnection(ctx context.Context, network string, login *bridgev2.UserLogin, userID networkid.UserID) error {
	if !CanRemoveConnection(network, login) {
		return ErrPersonActionUnsupported
	}
	if r, ok := login.Client.(connectionRemover); ok {
		return r.RemoveConnection(ctx, userID)
	}
	return directRemover[network](ctx, login, userID)
}

// PersonCaps returns a network's person-action capabilities, all No for an unknown network.
func PersonCaps(network string) (block, report, deleteChat, remove Capability) {
	n, err := Get(network)
	if err != nil {
		return
	}
	return n.Caps.Block, n.Caps.ReportSpam, n.Caps.DeleteChat, n.Caps.RemoveConnection
}
