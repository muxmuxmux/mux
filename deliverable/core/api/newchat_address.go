package api

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"

	"maunium.net/go/mautrix/bridgev2"

	"most/core/localmx"
	"most/core/networks"
	"most/core/people"
	"most/core/sources/androidsms"
	"most/core/store"
)

const (
	directPhone   = "phone"
	directEmail   = "email"
	directHandoff = "handoff"
)

// DirectAddressRoute is the exact new-chat destination a locally available account can prepare.
type DirectAddressRoute struct {
	Network    string
	AccountID  string
	Address    string
	Kind       string
	IdentityID int64
	Action     string
}

type directAddress struct {
	kind, value string
	identityID  int64
}

// directAddressRoutes enumerates routes without querying or modifying any provider. A caller
// supplies either a canonical person, or the destination explicitly entered in the chooser.
func (c *Core) directAddressRoutes(profileID string, personID int64, phone, email string) ([]DirectAddressRoute, error) {
	if personID != 0 && (phone != "" || email != "") || phone != "" && email != "" {
		return nil, errors.New("choose one direct recipient")
	}
	ctx := c.ctx
	allowed, all, err := c.reads.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	var addresses []directAddress
	switch {
	case personID != 0:
		person, err := c.people.Person(ctx, personID)
		if err != nil || person == nil {
			return nil, err
		}
		addresses, err = c.directPersonAddresses(ctx, person, profileID, allowed, all)
		if err != nil {
			return nil, err
		}
	case phone != "":
		if n := people.NormalizePhone(phone, ""); n != "" {
			addresses = []directAddress{{kind: directPhone, value: n}}
		}
	case email != "":
		if a := composeAddress(email); a != "" {
			addresses = []directAddress{{kind: directEmail, value: a}}
		}
	}
	return c.addressRoutesFor(profileID, allowed, all, addresses)
}

func (c *Core) directPersonAddresses(ctx context.Context, person *people.PersonDetail, profileID string, allowed map[string]bool, all bool) ([]directAddress, error) {
	if person == nil {
		return nil, nil
	}
	explicit, err := c.chatPhoneRecipients(ctx, profileID, person.PersonSummary)
	if err != nil {
		return nil, err
	}
	if !all {
		_, persons, err := c.reads.ProfileScope(ctx, profileID)
		if err != nil || !visibleDirectPerson(person.PersonSummary, persons, allowed) && len(explicit) == 0 {
			return nil, err
		}
	}
	var out []directAddress
	seen := map[[2]string]bool{}
	add := func(kind, value string, identity int64) {
		key := [2]string{kind, value}
		if value != "" && !seen[key] {
			seen[key] = true
			out = append(out, directAddress{kind, value, identity})
		}
	}
	for _, phone := range explicit {
		add(directPhone, phone, 0)
	}
	for _, identity := range person.Identities {
		if !all && !identityAddressInAccounts(identity, allowed) {
			continue
		}
		for _, phone := range identity.Phones {
			add(directPhone, people.NormalizePhone(phone, ""), identity.ID)
		}
		for _, key := range people.KeysFromNativeID(identity.Network, identity.NativeID) {
			if key[0] == directPhone {
				add(directPhone, key[1], identity.ID)
			}
		}
		for _, email := range identity.Emails {
			add(directEmail, composeAddress(email), identity.ID)
		}
	}
	return out, nil
}

func visibleDirectPerson(person *people.PersonSummary, persons map[int64]bool, allowed map[string]bool) bool {
	return persons[person.ID] || slices.ContainsFunc(person.Identities, func(i *people.IdentityInfo) bool {
		return identityAddressInAccounts(i, allowed)
	})
}

func identityAddressInAccounts(identity *people.IdentityInfo, accounts map[string]bool) bool {
	// Device contacts are local address-book entries. Other networks must be known to an
	// account in this profile before providing addresses.
	if identity.Network == "androidcontacts" || identity.Network == "maccontacts" || identity.Network == "qrcontacts" {
		return true
	}
	return slices.ContainsFunc(identity.Sources, func(source *store.IdentitySource) bool {
		return accounts[source.AccountID] && source.Origin != store.OriginSearch && source.Origin != store.OriginLookup
	})
}

func (c *Core) addressRoutesFor(profileID string, allowed map[string]bool, all bool, addresses []directAddress) ([]DirectAddressRoute, error) {
	var routes []DirectAddressRoute
	havePhone := slices.ContainsFunc(addresses, func(a directAddress) bool { return a.kind == directPhone })
	haveEmail := slices.ContainsFunc(addresses, func(a directAddress) bool { return a.kind == directEmail })
	add := func(address directAddress, network, account, action string) {
		routes = append(routes, DirectAddressRoute{Network: network, AccountID: account,
			Address: address.value, Kind: address.kind, IdentityID: address.identityID, Action: action})
	}
	bridgeAccounts := func(network, kind string) {
		for _, account := range c.chatCaps(network).Accounts {
			if !account.StartChat || (!all && !allowed[account.AccountID]) {
				continue
			}
			for _, address := range addresses {
				if address.kind == kind {
					add(address, network, account.AccountID, "")
				}
			}
		}
	}
	if havePhone {
		bridgeAccounts("gmessages", directPhone)
		nativeProfile := all || profileID == store.GlobalProfile
		if runtime.GOOS == "android" && !nativeProfile {
			// This is an explicit handoff to the device composer. It has no most account and
			// can be used from a real custom profile without granting SMS history permission.
			p, err := c.reads.GetProfile(c.ctx, profileID)
			if err != nil {
				return nil, err
			}
			nativeProfile = p != nil
		}
		if runtime.GOOS == "android" && nativeProfile {
			for _, address := range addresses {
				if address.kind == directPhone {
					add(address, androidsms.Network, androidsms.AccountID, directHandoff)
				}
			}
		}
	}
	if haveEmail {
		bridgeAccounts("googlechat", directEmail)
		accounts, err := c.emailComposeAccounts(profileID)
		if err != nil {
			return nil, err
		}
		for _, account := range accounts {
			network, _, _ := strings.Cut(account.ID, ":")
			for _, address := range addresses {
				if address.kind == directEmail {
					add(address, network, account.ID, "")
				}
			}
		}
	}
	return routes, nil
}

func supportedDirectAddress(network, kind string) bool {
	if network == "gmessages" {
		return kind == directPhone
	}
	return kind == directEmail && networks.StartsByEmail(network)
}

// openAddressRoute opens the reviewed DM through exactly the listed provider login. A failure
// from this operation is never a signal to substitute another destination or sending account.
func (c *Core) openAddressRoute(ctx context.Context, route DirectAddressRoute) (*store.Conversation, error) {
	if route.Action != "" || route.AccountID == "" || !supportedDirectAddress(route.Network, route.Kind) {
		return nil, errors.New("this route can't open an in-app chat")
	}
	if route.Kind == directPhone && (route.Address == "" || people.NormalizePhone(route.Address, "") != route.Address) ||
		route.Kind == directEmail && (route.Address == "" || composeAddress(route.Address) != route.Address) {
		return nil, errors.New("invalid chat destination")
	}
	h, logins, err := c.chatLogins(route.Network)
	if err != nil {
		return nil, err
	}
	for _, login := range logins {
		if localmx.AccountID(route.Network, login.ID) == route.AccountID {
			if _, ok := login.Client.(bridgev2.IdentifierResolvingNetworkAPI); ok && h.br.Network.GetCapabilities().Provisioning.ResolveIdentifier.CreateDM {
				conv, err := c.openDMContext(ctx, route.Network, login, route.Address)
				if err != nil {
					return nil, err
				}
				if conv == nil || conv.Network != route.Network || conv.AccountID != route.AccountID || conv.Kind != "dm" || conv.Request {
					return nil, errors.New("the network did not return a chat on the selected account")
				}
				return conv, nil
			}
			break
		}
	}
	return nil, errors.New("the selected account can't start this chat")
}

// scopedNewChatOptions adds address-backed routes to identity-backed routes. Phone and mail
// addresses continue to belong to the source identity even when another network delivers them.
func (c *Core) scopedNewChatOptions(ctx context.Context, person *people.PersonDetail, profileID string) []*NewChatOption {
	allowed, all, err := c.reads.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil
	}
	addresses, err := c.directPersonAddresses(ctx, person, profileID, allowed, all)
	if err != nil {
		return nil
	}
	routes, err := c.addressRoutesFor(profileID, allowed, all, addresses)
	if err != nil {
		return nil
	}
	byKind := map[string]int{}
	for _, address := range addresses {
		byKind[address.kind]++
	}
	scoped := *person
	if !all {
		summary := *scoped.PersonSummary
		summary.Identities = slices.DeleteFunc(slices.Clone(summary.Identities), func(i *people.IdentityInfo) bool {
			return !identityAddressInAccounts(i, allowed)
		})
		scoped.PersonSummary = &summary
	}
	out := []*NewChatOption{}
	for _, option := range c.newChatOptions(&scoped) {
		if !all && (option.AccountID == "" || !allowed[option.AccountID]) {
			continue
		}
		if option.Network == "gmessages" && slices.ContainsFunc(routes, func(r DirectAddressRoute) bool {
			return r.Network == option.Network && r.AccountID == option.AccountID
		}) {
			continue
		}
		out = append(out, option)
	}
	for _, route := range routes {
		if route.Action != directHandoff && !supportedDirectAddress(route.Network, route.Kind) {
			continue // SMTP is offered in the email composer, which has a subject line.
		}
		if byKind[route.Kind] == 1 && slices.ContainsFunc(person.Channels, func(ch *people.Channel) bool {
			return ch.AccountID == route.AccountID && ch.Kind == "dm" && !ch.Request
		}) && route.Action != directHandoff {
			continue
		}
		option := &NewChatOption{Network: route.Network, DisplayName: networkDisplayName(route.Network),
			AccountID: route.AccountID, IdentityID: route.IdentityID, Handle: route.Address, Available: true,
			Address: route.Address}
		if route.Action == directHandoff {
			option.OpenURL = "smsto:" + route.Address
		} else if h, login, err := c.chatLogin(route.Network, route.AccountID); err == nil {
			option.Media = c.dmMediaOf(h, login)
		}
		out = append(out, option)
	}
	return out
}

func (c *Core) scopedPersonEmailAddresses(ctx context.Context, person *people.PersonDetail, profileID string) ([]emailAddress, error) {
	allowed, all, err := c.reads.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	addresses, err := c.directPersonAddresses(ctx, person, profileID, allowed, all)
	if err != nil {
		return nil, err
	}
	accounts, err := c.emailComposeAccounts(profileID)
	if err != nil {
		return nil, err
	}
	out := []emailAddress{}
	for _, address := range addresses {
		if address.kind != directEmail || len(accounts) == 0 {
			continue
		}
		a := emailAddress{Address: address.value, Accounts: accounts, DefaultAccountID: c.defaultEmailAccountFrom(address.value, accounts)}
		for _, acc := range accounts {
			if a.DefaultAccountID == acc.ID {
				a.DefaultAccount = acc.Address
				break
			}
		}
		out = append(out, a)
	}
	return out, nil
}
