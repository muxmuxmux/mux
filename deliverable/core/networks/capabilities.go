package networks

// Capability is one optional per-network feature the core decides (networks.md "Capabilities"):
// supported, or not with the reason. Reason says how when it is supported and why not when it is
// not; an unsupported broadcast's reason is shown to the user.
type Capability struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

// Yes is a supported capability; how says what makes it work, for the docs and tests.
func Yes(how string) Capability { return Capability{Supported: true, Reason: how} }

// No is an unsupported capability with its documented reason.
func No(reason string) Capability { return Capability{Reason: reason} }

// Capabilities declares, for one network, every per-network feature the core decides. Every
// field must be set, Yes or No with a reason: TestEveryNetworkDeclaresEveryCapability fails on a
// network that leaves one out, so a new network can't silently miss a surface. networks.list
// passes them to the app.
type Capabilities struct {
	// GatewayFriendStatus is currently supplied by Discord's linked friend gateway.
	GatewayFriendStatus Capability `json:"gateway_friend_status,omitzero"`
	// Broadcasts: whether a broadcast may send on the network (outbound.md "Ban safety"). The
	// reason of a refusal is what the review shows for its chats.
	Broadcasts Capability `json:"broadcasts"`
	// Requests: whether the network's pending requests reach the Requests view (requests.md),
	// from the connector's message-request flag, a polled list (Requests) or "Not in contacts".
	Requests Capability `json:"requests"`
	// Wake: whether the core checks the connection after the phone wakes (Wake, battery.md), or
	// why the connector needs none.
	Wake Capability `json:"wake"`
	// Directory: whether the account's contacts or a user search feed the directory
	// (directory.md "Directory sources").
	Directory Capability `json:"directory"`
	// LiveLocationReceive: whether a received live location keeps moving in the chat and on the
	// Map (location-sharing.md "What each connector does"), or why it shows only its start.
	LiveLocationReceive Capability `json:"live_location_receive"`
	// LiveLocationSend: whether Share live location is offered (Network.LiveLocation), or why
	// only a one-time location is (location-sharing.md "Sending").
	LiveLocationSend Capability `json:"live_location_send"`
	// StartByEmail: whether an email address starts a 1:1 through the connector's ResolveIdentifier,
	// so Connect offers "Message on <network>" for a scanned email (views.md "Connect").
	// The app's emailChatNetworks (Connect.kt) lists the same networks.
	StartByEmail Capability `json:"start_by_email"`
	// CustomStatus is automatic custom text and emoji from the connected provider.
	CustomStatus Capability `json:"realtime_custom_status"`
	Stories      Capability `json:"stories"`
	// PresenceReceive is how others' online presence reaches mux (chat-networks.md "Contact
	// presence"): passive, only while the user broadcasts their own, or not at all.
	PresenceReceive PresenceReceive `json:"presence_receive"`
	// PresenceBroadcast is whether mux ever sends the user's own presence on the network, always
	// through presence.MayBroadcast (safety.md "Incognito and presence").
	PresenceBroadcast Capability `json:"presence_broadcast"`
	// IncomingCalls: whether a 1:1 call ringing on the network raises the incoming-call alert
	// (chat-networks.md "Incoming calls"), or why the connector surfaces no ringing call.
	IncomingCalls Capability `json:"incoming_calls"`
	// ChatCustomization: which chat customizations (theme or colour, quick reaction, nicknames,
	// custom emoji and stickers) reach mux, or why none do (chat-networks.md "Chat customizations").
	ChatCustomization Capability `json:"chat_customization"`
}

// PresenceMode is how a network delivers others' presence.
type PresenceMode string

const (
	PresenceModePassive              PresenceMode = "passive"
	PresenceModeRequiresOwnBroadcast PresenceMode = "requires_own_broadcast"
	PresenceModeNone                 PresenceMode = "no"
)

// PresenceReceive is a network's presence mode with how or why not.
type PresenceReceive struct {
	Mode   PresenceMode `json:"mode"`
	Reason string       `json:"reason"`
}

// PresencePassive: the session receives presence without any broadcast of ours.
func PresencePassive(how string) PresenceReceive {
	return PresenceReceive{Mode: PresenceModePassive, Reason: how}
}

// PresenceRequiresOwnBroadcast: the network sends presence only while the user announces theirs.
func PresenceRequiresOwnBroadcast(how string) PresenceReceive {
	return PresenceReceive{Mode: PresenceModeRequiresOwnBroadcast, Reason: how}
}

// PresenceNone: mux receives no presence from the network.
func PresenceNone(why string) PresenceReceive {
	return PresenceReceive{Mode: PresenceModeNone, Reason: why}
}

// noPresenceBroadcast is the reason shared by every network mux sends no presence on.
const noPresenceBroadcast = "mux never sends the user's own presence on this network"

// fields lists the capabilities by name, for the tests and the docs.
func (c Capabilities) fields() map[string]Capability {
	return map[string]Capability{"broadcasts": c.Broadcasts, "requests": c.Requests, "wake": c.Wake, "directory": c.Directory,
		"live_location_receive": c.LiveLocationReceive, "live_location_send": c.LiveLocationSend, "start_by_email": c.StartByEmail, "realtime_custom_status": c.CustomStatus, "stories": c.Stories,
		"presence_broadcast": c.PresenceBroadcast, "incoming_calls": c.IncomingCalls, "chat_customization": c.ChatCustomization}
}

// BroadcastRefusal returns why broadcasts never send on a network, or "" when they may: a bridge
// network's Caps.Broadcasts, or a source's row in sourceBroadcasts.
func BroadcastRefusal(network string) string {
	c, ok := sourceBroadcasts[network]
	if caps, isSource := sourceCapabilities[network]; isSource {
		c, ok = caps.Broadcasts, true
	} else if n, isNet := registry[network]; isNet {
		c, ok = n.Caps.Broadcasts, true
	}
	if !ok || c.Supported {
		return ""
	}
	return c.Reason
}

// StartsByEmail reports whether a network's connector starts a 1:1 from an email address.
func StartsByEmail(network string) bool {
	n, ok := registry[network]
	return ok && n.Caps.StartByEmail.Supported
}

// sourceBroadcasts decides broadcasts for the chat sources that are not bridge networks, the
// nearby exchanges (outbound.md "Ban safety"): a broadcast is a throttled, queued send over hours,
// and these reach only devices in range or on the same Wi-Fi at the moment of sending. Email and
// GitHub are absent: email takes broadcasts, GitHub threads are not chats.
var sourceBroadcasts = map[string]Capability{
	"bitchat":    No("Bitchat chats never get broadcasts"),
	"localsend":  No("LocalSend chats never get broadcasts"),
	"kdeconnect": No("KDE Connect chats never get broadcasts"),
	"imap":       IncomingMailCapabilities.Broadcasts,
	"pop3":       IncomingMailCapabilities.Broadcasts,
}

// IncomingMailCapabilities describes the native IMAP and POP3 sources with optional SMTP.
var IncomingMailCapabilities = Capabilities{
	Broadcasts:          No("SMTP is available for individual email only"),
	Requests:            No("native email has no message requests"),
	Wake:                Yes("recheck the connection or poll after device wake (email.md)"),
	Directory:           Yes("correspondents appear as messages sync (email.md)"),
	LiveLocationReceive: No("the email protocols do not carry live locations"),
	LiveLocationSend:    No("the email protocols do not carry live locations"),
	StartByEmail:        No("email addresses open Email Compose, using SMTP when configured"),
	CustomStatus:        No("automatic custom text and emoji are unavailable"),
	Stories:             No("no story viewer source in mux"),
	PresenceReceive:     PresenceNone("email has no presence"),
	PresenceBroadcast:   No(noPresenceBroadcast),
	IncomingCalls:       No("email has no calls"),
	ChatCustomization:   No("email has no chat customizations"),
}

// SteamCapabilities describes the Android Steam Friends source.
var SteamCapabilities = Capabilities{
	Broadcasts:          No("Steam supports individual text replies only"),
	Requests:            Yes("incoming friend requests from the Android Friends roster"),
	Wake:                No("the Android Steam session reconnects itself"),
	Directory:           Yes("Steam delivers confirmed Friends, persona names and live activity through the logged-in session"),
	LiveLocationReceive: No("Steam Friends text has no live location"),
	LiveLocationSend:    No("Steam Friends text has no live location"),
	StartByEmail:        No("Steam Friends uses Steam account IDs"),
	CustomStatus:        No("automatic custom text and emoji are unavailable"),
	Stories:             No("no story viewer source in mux"),
	PresenceReceive:     PresencePassive("persona state from the connected friends session; Online only"),
	PresenceBroadcast:   No(noPresenceBroadcast),
	IncomingCalls:       No("Steam Friends voice chat is not bridged"),
	ChatCustomization:   No("Steam Friends text carries no chat customizations"),
}

var MacMessagesCapabilities = Capabilities{
	Broadcasts:          No("iMessage reads history from Messages"),
	Requests:            No("the Messages store supplies local history"),
	Wake:                No("the Mac host checks the local store"),
	Directory:           No("local chats supply their own participants"),
	LiveLocationReceive: No("the Mac source imports plain message content"),
	LiveLocationSend:    No("sending stays in Messages"),
	StartByEmail:        No("starting conversations stays in Messages"),
	CustomStatus:        No("automatic custom text and emoji are unavailable"),
	Stories:             No("no story viewer source in mux"),
	PresenceReceive:     PresenceNone("the Messages store carries no presence"),
	PresenceBroadcast:   No(noPresenceBroadcast),
	IncomingCalls:       No("FaceTime calls ring on the Mac itself"),
	ChatCustomization:   No("the Mac source imports plain message content"),
}

// Source capabilities are declared separately from bridge registration and connector hooks.
var sourceCapabilities = map[string]Capabilities{
	"muxai":    MuxAICapabilities,
	"steam":    SteamCapabilities,
	"imessage": MacMessagesCapabilities,
	"androidsms": {
		Broadcasts:          No("Phone SMS reads device history; send from the default SMS app"),
		Requests:            No("the Android SMS provider holds sent and received messages"),
		Wake:                No("the Android provider reports changes locally"),
		Directory:           No("SMS rows supply only their correspondent"),
		LiveLocationReceive: No("plain SMS has no live location event"),
		LiveLocationSend:    No("Phone SMS opens the default SMS app to compose"),
		StartByEmail:        No("SMS is addressed to a telephone number"),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("SMS has no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("the phone's dialer rings for phone calls"),
		ChatCustomization:   No("SMS has no chat customizations"),
	},
}

// MuxAICapabilities describes the mux assistant (mux-ai.md "Network declarations"): one fixed contact, the
// assistant, and one conversation; provider accounts are credentials behind it.
var MuxAICapabilities = Capabilities{
	Broadcasts:          No("the one contact is the assistant, fixed at setup"),
	Requests:            No("the contact is fixed at setup; nobody can request a chat"),
	Wake:                No("the provider holds no connection; turns start from the composer or a rule"),
	Directory:           No("the only contact is mux"),
	LiveLocationReceive: No("the assistant has no location to share"),
	LiveLocationSend:    No("device location is a separate per-use tool, never a share"),
	StartByEmail:        No("the contact is fixed at setup"),
	CustomStatus:        No("the assistant has no status"),
	Stories:             No("the assistant shares no stories"),
	PresenceReceive:     PresenceNone("the assistant has no presence"),
	PresenceBroadcast:   No("mux never sends the user's presence to a model provider"),
	IncomingCalls:       No("the assistant never calls"),
	ChatCustomization:   No("the assistant chat has mux's own look"),
}

// Reasons shared by several networks.
const (
	ownKeepalive = "the connector keeps its connection alive and reconnects itself (chat-networks.md)"
	chatsOnly    = "no directory source: people become identities as their chats sync (directory.md)"
	// Live location reasons (location-sharing.md "What each connector does").
	noLiveNetwork = "the network has no live location"
	noLiveBridged = "the connector bridges no live location"
	noLiveSend    = "the connector sends only a one-time location, if any"
	// Start by email reasons: no pinned connector but Google Chat's declares an email lookup.
	noEmailPhone = "the connector starts chats from a phone number, not an email"
	noEmailID    = "the connector starts chats from a user ID or username, not an email"
)

// declared is every network's capabilities, in one table so a new network's row is reviewed
// beside the others (networks.md). register attaches each row to its network.
var declared = map[string]Capabilities{
	"whatsapp": {
		Broadcasts:          Yes("throttled, with the Meta hourly cap (outbound.md)"),
		Requests:            Yes(`"Not in contacts" chats (requests.md)`),
		Wake:                Yes("wakeWhatsApp"),
		Directory:           Yes("the address book WhatsApp synced, search, phone lookup"),
		LiveLocationReceive: No("the connector bridges only the start; mux follows later positions only if WhatsApp sends them to linked devices [unverified]"),
		LiveLocationSend:    No("how WhatsApp delivers updates is [unverified]; a one-time location is sent instead"),
		StartByEmail:        No(noEmailPhone),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             Yes("statuses delivered to the linked account"),
		PresenceReceive:     PresenceRequiresOwnBroadcast("WhatsApp delivers subscribed contacts' presence only while the user is available, and not when their own Last seen and online privacy hides them"),
		PresenceBroadcast:   Yes("available while the app is in the foreground outside Incognito, through presence.MayBroadcast"),
		IncomingCalls:       Yes("CallOffer becomes a ringing call item; whatsmeow CallTerminate and CallAccept end it"),
		ChatCustomization:   No("the per-chat wallpaper lives only in the history sync and the connector does not read it"),
	},
	"telegram": {
		Broadcasts:          Yes("throttled"),
		Requests:            Yes(`"Not in contacts" chats (requests.md)`),
		Wake:                Yes(`wakeTelegram (chat-networks.md "Telegram keepalive")`),
		Directory:           Yes("contacts, search, phone and username lookup"),
		LiveLocationReceive: Yes("mux reads the live location edits the connector drops, from the login's gotd updates"),
		LiveLocationSend:    Yes("telegramLive: inputMediaGeoLive, then editMessage updates and stopped"),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             Yes("stories from the linked account’s contacts"),
		PresenceReceive:     PresencePassive("updateUserStatus on the existing session; userStatusOnline until it expires"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       Yes("updatePhoneCall (requested) becomes a ringing call item for a 1:1 call"),
		ChatCustomization:   Yes("custom and premium emoji in text and reactions; group, channel and direct chat themes and wallpaper colours through the fork's ChatLookObserver and UserChatLook"),
	},
	"messenger": {
		Broadcasts:          Yes("throttled, with the Meta hourly cap (outbound.md)"),
		Requests:            Yes("message requests, accept and delete"),
		Wake:                Yes("wakeMessenger"),
		Directory:           Yes("search while typing, the friends export"),
		LiveLocationReceive: No("the connector bridges only the start, as a notice; updates stay in Messenger"),
		LiveLocationSend:    No(noLiveSend),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             Yes("Stories from the linked account"),
		PresenceReceive:     PresencePassive("LightSpeed contact presence rows on the existing socket [unverified status value]"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("Messenger's fb:call events are seen only as missed or ended; whether one arrives while a call rings is unverified, and the fork logs their types to find out"),
		ChatCustomization:   Yes("theme, bubble colour, chat emoji and nicknames through the Meta fork's chatcustom observer"),
	},
	"instagram": {
		Broadcasts:          Yes("throttled, with the Meta hourly cap (outbound.md)"),
		Requests:            Yes("message requests, accept and delete"),
		Wake:                No(ownKeepalive),
		Directory:           Yes("search while typing, on the strict default limits"),
		LiveLocationReceive: No("the connector bridges only the start, as a notice; updates stay in Instagram"),
		LiveLocationSend:    No(noLiveSend),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             Yes("stories from the linked account"),
		PresenceReceive:     PresenceNone("the Instagram connector receives no contact presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("Instagram delivers only a call record after a call ends, never a ringing call"),
		ChatCustomization:   Yes("nicknames from thread info; the connector's thread query carries no theme or chat emoji"),
	},
	"gmessages": {
		Broadcasts:          Yes("throttled"),
		Requests:            No("Google Messages has no request concept (requests.md)"),
		Wake:                No(ownKeepalive),
		Directory:           Yes("the paired phone's contacts, phone and email lookup"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveSend),
		StartByEmail:        No(noEmailPhone),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("SMS and RCS give the phone no contact presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("SMS and RCS carry no calls; the phone's dialer rings for phone calls"),
		ChatCustomization:   No("Google Messages has no per-chat theme the connector exposes"),
	},
	"signal": {
		Broadcasts:          Yes("throttled"),
		Requests:            Yes("message requests, accept and delete"),
		Wake:                Yes(`wakeSignal, one /v1/keepalive on the websocket (chat-networks.md "Signal")`),
		Directory:           Yes(`one phone lookup by contact discovery per scan or search; no listing or search (directory.md "Signal contact discovery")`),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No(noEmailPhone),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             Yes("linked-device personal and group stories"),
		PresenceReceive:     PresenceNone("Signal has no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       Yes("a 1:1 call offer becomes a ringing call item with its type; the fork's hangups end it"),
		ChatCustomization:   No("chat colours and wallpapers stay on the phone; linked devices do not receive them (contact nicknames name the contact)"),
	},
	"linkedin": {
		Broadcasts:          Yes("throttled"),
		Requests:            Yes("message requests, accepted by mux's own call"),
		Wake:                No(ownKeepalive),
		Directory:           Yes("typeahead search while typing, the Connections.csv export"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("the connector receives no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("LinkedIn messaging has no calls in the connector"),
		ChatCustomization:   No("LinkedIn messaging has no chat customizations"),
	},
	"slack": {
		Broadcasts:          Yes("throttled"),
		Requests:            No("the client library has no Slack Connect invitation call (requests.md)"),
		Wake:                No(ownKeepalive),
		Directory:           Yes("workspace members (Directory), email lookup"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No("the connector declares no email lookup (LookupEmail false)"),
		CustomStatus:        Yes("workspace RTM status for one-to-one DM peers"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("mux reads Slack custom status only; presence would need a subscription"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("the connector maps no huddle ring event; a huddle shows only as a notice"),
		ChatCustomization:   Yes("workspace custom emoji in text and reactions"),
	},
	"discord": {
		GatewayFriendStatus: Yes("friend custom status, presence and activity from the linked session"),
		Broadcasts:          No("Discord chats never get broadcasts"),
		Requests:            Yes("message and friend requests (Requests, AnswerRequest)"),
		Wake:                No(ownKeepalive),
		Directory:           No(chatsOnly),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresencePassive("friend PRESENCE_UPDATE on the linked gateway; online only"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       Yes("mux reads the user gateway's CALL_CREATE and CALL_UPDATE ringing list for DMs and group DMs, and stops on CALL_UPDATE or CALL_DELETE"),
		ChatCustomization:   Yes("server emoji, including animated ones, in text and reactions; stickers as images; server nicknames from per-message profiles"),
	},
	"reddit": {
		Broadcasts:          Yes("throttled"),
		Requests:            Yes("chat requests (Requests, AnswerRequest)"),
		Wake:                No(`the connector keeps a long-poll /sync running (chat-networks.md "Reddit")`),
		Directory:           No(chatsOnly),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("Reddit chat has no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("Reddit chat has no calls"),
		ChatCustomization:   No("Reddit chat has no chat customizations"),
	},
	"x": {
		Broadcasts:          No("X chats never get broadcasts"),
		Requests:            Yes("message requests, accept and delete"),
		Wake:                No(ownKeepalive),
		Directory:           Yes("@handle lookup"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("X DMs have no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("the fork bridges X Chat call events; whether AVCallStarted arrives while a call rings is unverified"),
		ChatCustomization:   No("X Chat has no chat customizations"),
	},
	"line": {
		Broadcasts:          No("LINE chats never get broadcasts"),
		Requests:            Yes(`group invitations arrive as message requests (chat-networks.md "LINE")`),
		Wake:                No(ownKeepalive),
		Directory:           No("no directory sync and no live search (directory.md)"),
		LiveLocationReceive: No(noLiveBridged + " [unverified]"),
		LiveLocationSend:    No(noLiveSend),
		StartByEmail:        No(noEmailID),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("the LINE connector receives no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("the connector bridges only the call record after a 1:1 call, never a ringing call"),
		ChatCustomization:   Yes("reactions as images with their shortcode; stickers as images"),
	},
	"googlechat": {
		Broadcasts:          No("Google Chat chats never get broadcasts"),
		Requests:            Yes(`space invitations, accepted by joining and declined by leaving (InvitesAsRequests, requests.md)`),
		Wake:                No(ownKeepalive),
		Directory:           No("the connector lists no contacts and has no user search (directory.md)"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        Yes(`ResolveIdentifier with the address and createChat: create_dm invites it; there is no lookup that only checks (chat-networks.md "Google Chat")`),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("the connector receives no presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("the connector bridges only Meet links, never a ringing call"),
		ChatCustomization:   No("custom emoji reactions are not rendered yet"),
	},
	"matrix": {
		Broadcasts:          Yes("throttled"),
		Requests:            Yes("room invitations from the sync, read-only: mux never accepts or declines them; Open in app (matrixRequests, requests.md)"),
		Wake:                Yes(`wakeMatrix (matrix.md "Sync and battery")`),
		Directory:           No("mux never queries an identity server (matrix.md)"),
		LiveLocationReceive: Yes("MSC3489 beacon_info and beacons, stable and unstable names, in mux's Matrix connector"),
		LiveLocationSend:    Yes("matrixLive: a beacon_info state event, beacons, and beacon_info with live false"),
		StartByEmail:        No("Matrix IDs, not emails; mux never queries an identity server (matrix.md)"),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresencePassive("m.presence in sync, which stays offline; online until a newer presence or 30 minutes"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       Yes("m.call.invite and MatrixRTC ring notifications become a ringing call item (matrix.md)"),
		ChatCustomization:   No("MSC2545 image packs are not read yet"),
	},
	"irc": {
		Broadcasts:          No("IRC chats never get broadcasts"),
		Requests:            No("a query from anyone opens as a chat; IRC has no requests"),
		Wake:                Yes("wakeIRC, while a connection is open (irc.md)"),
		Directory:           No(chatsOnly),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No("IRC has nicks, not emails"),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("IRC has no contact presence in mux"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("IRC has no calls"),
		ChatCustomization:   No("IRC has no chat customizations"),
	},
	"xmpp": {
		Broadcasts:          Yes("throttled"),
		Requests:            No("subscription requests are not answered (xmpp.md)"),
		Wake:                No(ownKeepalive),
		Directory:           No(chatsOnly),
		LiveLocationReceive: No("the connector drops pubsub events, which carry XEP-0080 positions"),
		LiveLocationSend:    No("a PEP publish reaches every presence subscriber, not one chat"),
		StartByEmail:        No("XMPP addresses look like emails but are JIDs; they are scanned as xmpp: codes"),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceRequiresOwnBroadcast("the server sends roster contacts' presence only to a session that sent available presence, so none arrives in Incognito"),
		PresenceBroadcast:   Yes("available presence outside Incognito, in the background too, because XMPP delivers messages only to an available session; none in Incognito, through presence.MayBroadcast"),
		IncomingCalls:       No("the connector has no Jingle call support"),
		ChatCustomization:   No("XMPP has no chat customizations"),
	},
	"bonjour": {
		Broadcasts:          No("Bonjour chats never get broadcasts"),
		Requests:            No("peers on the Wi-Fi have no requests"),
		Wake:                No(`runs on the Wi-Fi link only while the app wants it (xmpp.md "Bonjour chat")`),
		Directory:           No("peers appear as the Wi-Fi announces them"),
		LiveLocationReceive: No(noLiveNetwork),
		LiveLocationSend:    No(noLiveNetwork),
		StartByEmail:        No("names local to the Wi-Fi"),
		CustomStatus:        No("automatic custom text and emoji are unavailable"),
		Stories:             No("no story viewer source in mux"),
		PresenceReceive:     PresenceNone("a peer's mDNS record is shown as a nearby endpoint, not presence"),
		PresenceBroadcast:   No(noPresenceBroadcast),
		IncomingCalls:       No("Bonjour chat has no calls"),
		ChatCustomization:   No("Bonjour chat has no chat customizations"),
	},
}
