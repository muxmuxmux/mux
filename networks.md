# Networks

`mux` reaches people on many networks: bridge networks run through mautrix bridgev2 connectors
(see [chat-networks.md](chat-networks.md)), and sources the core runs itself (email, GitHub, the
phone's call history, the nearby exchanges). Every network appears on many surfaces, and each
surface either supports it or says why not. This document lists those surfaces, the one place each
is declared, and the test that fails when a network is missing from it, so a new network can't
quietly lack a feature the others have.

## The two tables

- **`NetworkSpecs`** (`out/app/shared/.../NetworkSpecs.kt`) is the app's table: one row
  per network with its ID, name, kind, accent colour, channel rail group, and every optional UI
  feature as `Feature.Yes(how)` or `Feature.No(reason)`: the Connect code, reading its scanned
  links, the Call option, the Incognito page's note, and what a live location card says where
  mux cannot follow one (`liveCard`). Every field is required, so a new row
  decides each one. The name (`networkLabel`), colour (`networkColor`), the Incognito note and the
  order of a person's identities on their profile are read from it. `NetworkSpecsTest` checks
  every row against the tables that stay in their own files: the glyph, the icon colours, the rail
  group, the Connect code and scan, and the Call options.
- **`Capabilities`** (`out/core/networks/capabilities.go`) is the core's table: one row
  per bridge network with every per-network feature the core decides, each `Yes(how)` or
  `No(reason)`. `networks.list` passes each row to the app as `capabilities`. Broadcast refusals
  are read from it, and for the nearby sources that are not bridge networks (Bitchat, LocalSend,
  KDE Connect) from `sourceBroadcasts` beside it (see [outbound.md](outbound.md#ban-safety)).
  `TestEveryNetworkDeclaresEveryCapability` fails on a network without a row, a capability
  without a reason, a row that disagrees with the hooks the network registers (a `Wake`,
  `Requests` or `Directory` hook), or a `Reset` without a `Wake`, which the core would never call. `TestAppNetworkSpecsListEveryNetwork` fails when the core runs
  a network or source that `NetworkSpecs` has no row for.

A per-network feature that is behaviour (what the core sends or refuses) belongs in
`Capabilities`; one that is presentation (how the app draws or links it) belongs in
`NetworkSpecs`. A feature read from the connector at run time (message actions, media, starting
chats and groups) needs neither: the core passes it with the conversation (`channel.features`) or
per network (`chat.capabilities`), see [core-api.md](core-api.md).

MCP clients see each network only through the [Mux MCP server](mcp-server.md)'s scoped tools.
`get_capabilities` reports the same `Capabilities` and connector features, and a network adds no
MCP-specific declaration. Client activity chats and the mux assistant chat are local sources, outside every
network's routes.

## Capabilities

The core's capabilities, per network (`networks.list` → `capabilities`):

| Capability | Meaning |
|---|---|
| `broadcasts` | A broadcast may send on the network; a refusal's reason is what the review shows (see [outbound.md](outbound.md#ban-safety)). |
| `requests` | The network's pending requests reach the Requests view (see [requests.md](requests.md)). |
| `wake` | The core checks the connection after the phone wakes, or the reason it needs none (see [battery.md](battery.md)). |
| `refresh` | What the hub's pull-to-refresh does for the network, or why it does nothing there (see [views.md](views.md#what-refresh-does)). A bridged network refreshes exactly when it has the `wake` check. |
| `directory` | The account's contacts or a user search feed the directory (see [directory.md](directory.md#directory-sources)). |
| `live_location_receive` | A received live location keeps moving in the chat and on the Map (see [location-sharing.md](location-sharing.md#what-each-connector-does)). |
| `live_location_send` | **Share live location** is offered: a start, updates and a stop (see [location-sharing.md](location-sharing.md#sending)). Where it is not, chats that take locations offer **Send current location**. |
| `start_by_email` | A scanned email address offers **Message on <network>** on Connect, and `connect.message` starts the 1:1 through the connector's `ResolveIdentifier` with the address (see [views.md](views.md#connect)). Only Google Chat's connector starts a DM from an email; no other pinned connector declares an email lookup. |
| `presence_receive` | How others' online presence reaches mux: `passive` (the session receives it without any broadcast of ours), `requires_own_broadcast` (the network sends it only while we announce our own availability), or `no`. The reason names the source (see [chat-networks.md](chat-networks.md#contact-presence)). |
| `incoming_calls` | A 1:1 call ringing on the network raises an incoming-call alert, or the reason it cannot: the connector surfaces no ringing call (see [chat-networks.md](chat-networks.md#incoming-calls-p1)). The account's **Incoming calls** switch is offered only where it is supported. |
| `presence_broadcast` | Whether mux ever sends the user's own presence on the network. It is allowed only through `presence.MayBroadcast`, outside Incognito and in the foreground (see [safety.md](safety.md#incognito-and-presence)). |
| `block` | **Block…** and **Unblock…** on a 1:1 chat reach the network (see [people.md](people.md#on-the-network)). |
| `report_spam` | **Block and report…** files the network's spam report together with the block. |
| `delete_chat` | **Delete chat…** deletes or closes the chat on the network, not only on this device. |
| `add_contact` | The profile's Connect row adds the person on the network: a friend request, a contact, a roster entry or a new chat (see [people.md](people.md#connect-and-add)). The reason names the call, or why the profile opens in the network's app instead. |
| `follow` | The Connect row follows the person on the network. No pinned connector follows; GitHub does where the account granted `user:follow`. |
| `remove_connection` | The network's remove action (**Remove friend**, **Remove from Telegram contacts**, **Remove from contacts**) removes the person from the account's friends or contacts. |
| `chat_customization` | Whether any chat customization (a theme or colour, the chat's quick reaction, nicknames, custom emoji or stickers) reaches mux, and which. The reason names them, or why none do (see [chat-networks.md](chat-networks.md#chat-customizations)). The app's `chatCustomization` column mirrors it. |

## Adding a network

[Mux messaging](mux-messaging.md) uses a local link between verified devices that grant direct messages. It has no provider login.

[Steam](steam.md) uses an on-device Android transport for Friends direct messages.

[Find devices](find-devices.md) supports Apple Find My accounts and preserves existing devices
saved under either Find provider. Apple Find My reads authorized devices while the app is open.
Find accounts do not supply a messaging route.

[The mux assistant](mux-ai.md) (`muxai`) is a network with one fixed contact and one conversation. Its rows
in `NetworkSpecs.kt` and the core's capabilities declare every optional feature No, with the
reasons in [mux-ai.md](mux-ai.md#network-declarations).

Google Photos (`gphotos`, see [google-photos.md](google-photos.md)) has a `NetworkSpecs.kt` row
(kind Photos, every feature No with its reason) but no row in the core's capabilities: it is not a
connector network, has no chats, and keeps no sign-in. [Apple Photos](apps.md#macos-app)
likewise has no connector capabilities. It uses an explicit macOS Photos grant and displays
metadata and local previews through its own account.

Do each step, or record why the network has no such feature. The test named in each row fails when
the step is forgotten.

| Surface | Where | Guarded by |
|---|---|---|
| Docs: the network's own section or doc, linked from [README.md](README.md) and listed here | `chat-networks.md` or `<network>.md` | review |
| Core registration, login flows, recommended flow | `out/core/networks/<network>.go` (`register`) | `api_test.go` `networks.list` |
| Person multi-send: declare the supported direct or configured-address transport, or explain the boundary. For a supported route, verify exact scope, attempt persistence and delivery with synthetic recipients. | `api/person_multi_routes.go` | `TestEveryNetworkDeclaresPersonMultiText` |
| Core capabilities: broadcasts, requests, wake, directory, live location, start by email | `networks/capabilities.go` `declared` | `TestEveryNetworkDeclaresEveryCapability` |
| Chat customizations: what the network's chats carry and what mux shows | `networks/capabilities.go` `ChatCustomization`; `NetworkSpecs.kt` `chatCustomization`; [chat customizations](chat-networks.md#chat-customizations) | `TestEveryNetworkDeclaresEveryCapability`, `TestAppChatCustomizationFollowsTheCore` |
| Declare presence: what is received passively, what requires broadcasting our own, and the Incognito behavior. Any send of presence, typing or receipts goes through `presence.MayBroadcast` | `networks/capabilities.go` `PresenceReceive`, `PresenceBroadcast`; `NetworkSpecs.kt` `presence`; [contact presence](chat-networks.md#contact-presence) | `TestEveryNetworkDeclaresEveryCapability`, `TestAppPresenceFollowsTheCore`, `NetworkSpecsTest`, `TestPresenceGate` |
| Typing: whether others' typing is received and whether the user's is sent; a send goes through `presence.MayBroadcast` | `networks/capabilities.go` `TypingReceive`, `TypingSend` (`typingWithoutRoomFeature` when the connector omits the room feature); [typing indicators](chat-networks.md#typing-indicators) | `TestEveryNetworkDeclaresEveryCapability`, `TestTypingWithoutRoomFeatureIsDeclared` |
| App row: name, kind, colour, rail group, Connect code and scan, Call option, Incognito note, live card note | `NetworkSpecs.kt` | `TestAppNetworkSpecsListEveryNetwork`, `NetworkSpecsTest` |
| Mark: the Simple Icons mark, or the app's own glyph | `BrandMarks.kt`, `Glyphs.kt` `networkGlyph` | `NetworkSpecsTest.everyNetworkHasItsNameColourMarkAndRailGroup` |
| Icon colours: brand colour, backdrop, official mark | `NetworkColours.kt` `networkColours` | same |
| Rail group (Chats, Social, Nearby…) | `RailGroups.kt` | same |
| Connect code: the profile link built from a phone, username, ID or (Google Chat) email | `Connect.kt` `profileLink`, `views.md` "Connect" | `NetworkSpecsTest.connectCodesFollowTheSpecs` |
| Connect scan: the network's profile links and invites | `Connect.kt` `parseWebLink`, `parseScan` | `NetworkSpecsTest.scannedLinksFollowTheSpecs` |
| Message on <network> from a scan | `Connect.kt` `messageTargets` (`emailChatNetworks` for an email), core `connect.message` | `ConnectTest`, `TestAppEmailNetworksFollowTheCore` |
| Incoming calls: whether a ringing call alerts, and the app Answer opens | `networks/capabilities.go` `IncomingCalls`; `NetworkSpecs.kt` `incomingCalls`; Android `Calls.kt` `nativeApps` | `TestEveryNetworkDeclaresEveryCapability`, `TestAppIncomingCallsFollowTheCore` |
| Call option | `CallOptions.kt` `callApps` | `NetworkSpecsTest.callOptionsFollowTheSpecs` |
| Notification channel and small icon | Android `Notifications.kt` (from `NetworkSpecs`), `NotificationIcons.kt` | review |
| Account settings and network settings sections | `AccountSettings.kt`, `login-and-health.md` "Network settings" | review |
| Own identifiers for Connect (`connect.self`), an `OwnHandle` when the connector lacks the handle | `api/connect.go`, `Network.OwnHandle` | `TestConnectSelfIdentifiers` |
| Requests: accept and decline calls, Open in app link | `api/requests.go`, `api/requestlinks.go`, `Network.Requests` | `requests_test.go` |
| Requests that are room invitations the user answers by joining or leaving (Google Chat spaces) | `Network.InvitesAsRequests`, and `BridgeMatrixLeave` in its `AdjustBridge` | `localmx` `TestInvitedRoomIsARequest`, `TestGoogleChatInvitesAreRequests` |
| Call option: a link that opens the chat to call from | `CallOptions.kt` (`chatCallApps`, `chatLinkCallApps`), `views.md` "Call" | `NetworkSpecsTest.callOptionsFollowTheSpecs`, `CallOptionsTest` |
| Starting chats with several accounts | `api/newchat.go` (`chatCaps`, `startAccounts`) | `TestChatCapsAcrossAccounts` |
| Supports export import: record what the provider offers and whether the import is supported when adding the network | [Data exports](data-exports.md), [network catalogue](plan/networks-catalogue.md) | review |
| Directory: listing, search, identifier lookup | `api/directorytargets.go` (`resolvable`, `noSearch`), `directory/policy.go` | `directory_test.go` |
| Edits: an age limit the connector doesn't report | `api/messages.go` `editPolicy` | `editcaps_test.go` |
| Secrets in logs: the network's cookie and token names (Meta, Google, LinkedIn, X, Slack, Reddit and GitHub are covered) | `api/redact.go` | `redact_test.go` `TestRedactNetworkSecrets` |
| Backfill limits | the connector's config in `networks/<network>.go` | review |
| Name in core errors for sources that are not bridge networks | `api/newchat.go` `networkDisplayName` | review |

## Audit

The state of every surface per network, read from the code. **Y** is implemented, **N** is
deliberately not supported with the reason in `NetworkSpecs`, `Capabilities` or the network's doc,
**gap** is listed under [Known gaps](#known-gaps), and **–** does not apply.

| Network | Mark, colour, rail | Connect code | Scan | Requests | Call option | Broadcasts | Wake check | Directory |
|---|---|---|---|---|---|---|---|---|
| WhatsApp | Y | Y | Y | Y (Not in contacts) | Y | Y | Y | Y |
| Messenger | Y | Y | Y | Y | Y | Y | Y | Y (search) |
| Instagram | Y | Y | Y | Y | Y (opens chat) | Y | N | Y (search) |
| Telegram | Y | Y | Y | Y (Not in contacts) | Y | Y | Y | Y |
| Google Messages | Y | N (phone chip) | N (phone) | N | N (phone) | Y | N | Y |
| Signal | Y | Y | Y | Y | Y | Y | Y | Y (phone lookup) |
| LinkedIn | Y | Y | Y | Y | N | Y | N | Y (search) |
| Slack | Y | N | N | N | Y (opens chat) | Y | N | Y |
| Reddit | Y | Y | Y | Y | N | Y | N | N |
| Matrix | Y | Y | Y | Y (room invitations, read-only) | Y (opens chat) | Y | Y | N |
| Discord | Y | Y | Y | Y | Y (opens chat) | N | N | N |
| X | Y | Y | Y | Y | Y (opens chat) | N | N | Y (lookup) |
| IRC | Y | N | N | N | N | N | Y | N |
| LINE | Y | N | N | Y | N | N | N | N |
| Google Chat | Y | Y (the account's email, no link) | N (an email offers Message on) | Y (space invitations) | N | N | N | N |
| XMPP | Y | Y | Y | N | N | Y | N | N |
| Bonjour | Y | N | N | N | N | N | N | N |
| Bitchat | Y | Y (verify code) | Y | – | N | N | – | – |
| LocalSend, KDE Connect | Y | N | N | – | N | N | – | – |
| Google Find Hub, Apple Find My | Y | N | N | N | N | N | N | N |
| Quick Share | Y | N | N | – | N | – | – | – |
| Gmail, Outlook | Y | N (email chip) | N (mailto) | – | – | Y | Y | Y (correspondents) |
| IMAP, POP3 | Y | N (email chip) | N (mailto) | N (email only) | N | N (individual email only) | Y | Y (correspondents) |
| GitHub | Y | Y | Y | Y | – | – | – | Y (people pass) |
| Phone (call history) | Y | N (phone chip) | N (tel) | – | N (its numbers are the Phone options: the dialer, or `mux`'s dial pad when it is the phone app) | – | – | – |
| Phone SMS | Y | N (phone chip) | N (sms number) | N | N | N | N (device provider) | N |
| mux | Y | N | N | N | N | N | N | N |

Message actions (replies, reactions, edits, deletes, typing, receipts, attachments, voice notes)
come from each connector's room features at run time (see
[chat-networks.md](chat-networks.md#message-features)), so they need no table; the Open in app links
come from the core with the conversation (see [requests.md](requests.md#open-in-app)).

### Delivery and read on local device networks

The local device networks have no server to confirm a send, so each states what its own protocol
proves. `networks.LocalDelivery` (`out/core/networks/delivery.go`) holds the same rows,
checked by `TestLocalNetworksDeclareDeliveryAndRead`.

| Network | Delivered | Seen |
|---|---|---|
| LocalSend | Yes: each `upload` answered with 200 (see [localsend.md](localsend.md#acknowledgement)) | Yes for a lone text message, answered only after a person's tap, and for files to a `mux` receiver; No for files to stock LocalSend, which may Quick Save |
| KDE Connect | Yes for files: the device fetched the whole payload and closed the connection; No for text and pings, which have no acknowledgement (see [kdeconnect.md](kdeconnect.md#what-the-user-sees)) | No: the share and ping plugins send nothing back |
| Bonjour | Yes: XEP-0184 receipts, when the peer's client sends them (see [xmpp.md](xmpp.md#bonjour-chat)) | Yes: XEP-0333 displayed markers, when the peer's client sends them |
| Bitchat | Yes: Bitchat delivery receipts for private messages (see [bitchat.md](bitchat.md)) | Yes: Bitchat read receipts, unless the peer suppresses them |
| Quick Share | No: `mux` never sends over Quick Share (see [nearby-share.md](nearby-share.md)) | No: nothing is sent |

## Known gaps

Found by the audit and not yet fixed:

- **No network documents a link that starts a call.** Every app Call option opens the chat, whose
  header calls in one tap; Google Chat and LINE have no chat link `mux` can build, and LinkedIn,
  Reddit, IRC, XMPP and Bonjour have no calls (see [views.md](views.md#call)).
- **A new group** is created through the first account that can create groups; only 1:1 chats let
  the user pick the account.

The macOS iMessage source imports direct and group history. Its local source declares no broadcasts,
requests, connector wake, separate directory, live location receive or send, or start-by-email.
