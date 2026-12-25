# Mux MCP server

Mux can serve a bounded view of the user's library to MCP clients such as coding agents and desktop
assistants. It also carries out supported actions under the user's approval settings. The same in-process tool
broker serves [the mux assistant](#broker) and the private Phone and Mac device tools, which are never
reachable over the network.

## At a glance

- **Turn it on in Settings → MCP server** on Android or Mac. It starts off after a clean install
  or restore. Turning it off
  disconnects every client and cancels outstanding approvals.
- **Connect a client.** Add a named client and pick its profiles, accounts and allowed actions.
  Then enter the Mux URL and credential in the MCP client. Mux uses standard MCP Streamable HTTP
  over TLS with bearer or OAuth authentication, so no Mux-specific adapter is required.
- **See each client as a chat.** A client's chat appears with its first tool activity or pending review. It shows a live
  log of each tool call's name, arguments, result and approval status. From that chat the user
  approves or declines an action waiting for approval, or revokes the client.
  The user sees the exact destination, account and content and sends it from that chat.
- **Choose when it is reachable.** By default the server listens on loopback only, and only while
  Mux is open in the foreground with the screen on and unlocked. **LAN access** binds the selected
  Wi-Fi interface. On Android, **Background access** keeps the server running behind a persistent
  notification with a **Stop** action.
- **Choose what it can access.** A client reads only the data granted to it: chats, messages,
  People, email, stories, Calendar, Graph and drafts. Client chats and the mux assistant chat never appear
  in MCP results.

## Boundaries

Account setup, raw Core RPC, database and file access, provider credentials, remote sync controls,
call history, one-time codes, bulk export, automated scheduling and unattended provider writes stay
outside MCP. Existing [data export](data-exports.md) restrictions apply to reads and joined
results. Call history is never exposed through timelines or Graph results.

Client activity chats are a separate local source. They are excluded from every MCP and mux assistant
query, attachment, preview, citation and route. The mux assistant chat is likewise excluded from MCP
search and routing. Search inside Mux still finds it.

Calendar events and curated People belong to Mux. Live location, OS-selected raw contacts and other
device facts belong to the device tools of [the mux assistant](#broker). Device tools have no network grant,
discovery, invocation or proxy path.

Settings explains that a remote client can retain or forward any data it reads.

## Tool catalog

Every domain call takes an explicit `profile_id`. Brackets mark optional arguments. `page` means
optional `limit` (default 20, maximum 50) and `cursor`. IDs are opaque. Every reference and returned
field is checked against the client's profile, network and account grants. An out-of-scope ID is
`not_found`. A limited account grant never reveals another account through a merged person,
timeline, graph edge, attendee or count. Allowed action tools return the outcome of the action.
When a safety rule requires review, the call waits for the user’s decision
(see [Actions and approvals](#actions-and-approvals)).

| Tool | Parameters beyond profile | Grant | Result or effect |
|---|---|---|---|
| `list_profiles` | page; no profile | discovery | Granted profiles only |
| `list_accounts` | [network], page | accounts | Granted account IDs, labels and readiness |
| `get_capabilities` | account_id, [chat_id] | accounts | Current route features and unsupported reasons |
| `search` | query, [kinds, account_ids, time_range] | each requested domain | Bounded chat, people, message and email hits; continue with the dedicated tools |
| `search_chats` | [query, account_ids, archived, kind], page | chats | Canonical and exact-channel references, with the eligible default marked |
| `get_chat` | chat_id | chats | Details, granted participant summary, route ID and default marker |
| `list_chat_members` | chat_id, page | chats + people | Scoped roster |
| `list_messages` | chat_id, [time_range], page | messages | Local history, read without receipts |
| `search_messages` | [query, account_ids, chat_ids, time_range], page | messages | Local results for a few keywords; request words such as "the" or "email" are ignored, and when no message has every word, messages with some of them are returned and marked so |
| `get_message` | chat_id, message_id | messages | One message and its permitted metadata |
| `search_contacts` | query, [account_ids], page | people | Local identities and People with their current default chat status |
| `get_person` | person_id | people | Scoped identities, chat IDs and the current default chat status |
| `list_routes` | person_id, [account_id, purpose], page | people + accounts | The person's granted chat routes and the current default chat status |
| `list_stories` | [account_ids, person_id], page | stories | Captions and metadata of stories cached in the last 48 hours; a local read with no view receipt |
| `get_story` | account_id, story_id | stories | One cached story's caption and metadata, without media |
| `list_calendars` | [account_id], page | calendar | Granted calendars with events from 30 days ago to a year ahead plus visible synced device calendars, including empty ones. Each returns its `calendar_ref` and device write capability. Paged with a cursor |
| `list_calendar_events` | [calendar_ref], start and end or when, [query], page | calendar | Occurrences starting in a range of at most 92 days; attendee counts only. Without `calendar_ref`, every granted calendar in the profile, merged and sorted by start, each occurrence naming its calendar and calendar account. `when` is `today`, `tomorrow` or `this_week` (Monday to Monday), computed in the device's time zone from local midnight, and cannot be combined with `start` or `end`. `start` and `end` carry the device's UTC offset. A `calendar_ref` that `list_calendars` would not list for this grant is `invalid_argument`, never an empty result |
| `get_calendar_event` | calendar_ref, event_ref | calendar | One occurrence; attendee names and addresses only with the People grant |
| `calendar_create` | calendar_ref, title, start, end, timezone, [all_day, location, notes] | calendar + calendar.create | Adds an event without guests to an existing writable, visible synced calendar. On approval, the app's calendar adapter writes it and returns the provider's event ID. An unconfirmed write reports `unknown`. Guests and direct notices come later |
| `search_email` | [query, from, to, subject, account_ids, folders, time_range], page | email | Stored email, newest first. Every filter is optional; with none it lists the newest email. `from` and `to` match a name, address or domain; `query` keywords match the subject, the whole body and the sender and recipients; Gmail-style operators in `query` (`from:`, `to:`, `subject:`, `newer_than:7d`, `older_than:`, `after:`, `before:`, `in:`) become filters, and one whose date or age cannot be read, or whose age is too long to be a date, is ignored. Dates take RFC 3339 or `YYYY-MM-DD`. Hits are previews of up to 400 characters with the IDs `get_email` takes |
| `get_email` | account_id, item_id | email | Local sanitized text and permitted headers; no remote images |
| `list_attachments` | item_ref, page | the item's domain | Cached attachment metadata, without provider download links |
| `download_attachment` | item_ref, attachment_id | the item's domain + attachments | Later phase: bounded cached content; no device paths or arbitrary URLs |
| `get_graph_state` | none | graph | Graph state and the views this client may query; Graph off returns no data |
| `query_graph` | view (`connections`), person_id, page | graph + people, and a grant of all accounts | A person's connected people with a strength and link kinds, without evidence, addresses, map locations or provenance |
| `list_drafts` / `get_draft` | [kind], page / draft_id | drafts | The client's own drafts |
| `save_draft` | kind, body, [route_ref, subject, draft_id, expected_revision] | drafts.write | A local draft owned by the client, kept in the server's own database (at most 50); no provider write |
| `delete_draft` | draft_id, expected_revision | drafts.write | Deletes a draft the client owns |
| `list_blasts` / `get_blast` | page / blast_id | blasts | Saved audiences with only the members inside the grant, without counting the others; no reply previews |
| `blast_save` | name, audience_route_refs, [blast_id, expected_revision] | blasts.write | Saves the Blast's audience |
| `blast_send` | blast_id, expected_revision, body | blasts.send + every route's grant | Sends to the exact audience under the existing throttles and ban limits |
| `send_message` | body, either route_ref or person_id with [account_id], [reply_to_id, request_id] | chat.send, plus people for person_id | Resolves and reviews one exact route; returns the message ID, chat, network and account |
| `send_email` | account_id, to, subject, body, [cc, bcc, reply_to_id] | email.send | Sends from a verified sending account to the given recipients |
| `start_chat` | route_ref | chats.start | Later: the existing exact chat, or a new chat on an eligible route |
| `message_action` | chat_id, message_id, action, [emoji, reaction_op, replacement_body] | chat.react, chat.edit or chat.delete | One supported provider action |
| `chat_action` | chat_id, action (`archive`, `unarchive` or `remind`), [remind_at] | chat.archive or chat.reminder | Mux's own archive or reminder state for the chat's thread, only when every chat merged into that thread is granted |
| `get_operation` | operation_id | the client's own operations | Review, approved, sent, failed, unknown or receipt-backed status |
| `search_docs` | query, page; no profile | discovery | Bundled tool usage and safety help |

Tool names carry a `mux.` prefix inside Mux. On the wire they are `mux_<name>`, for clients that
reject dots. A chat reference used for reading may stand for a merged chat. Writes need an exact
route. Upload tools and tools that open or focus Mux UI are not offered.

For a contact-addressed message, look up the exact `person_id` and use their saved Mux
chat default unless the user specifies an account or chat. Contact search, person detail and
route lists report `default_chat.status`. `available` includes the exact chat, route reference,
network and sending account. `unavailable` covers an unset default and a default outside the
current scope, filtered out, disconnected, ambiguous, or using email. Direct chat and route
rows mark the currently eligible default with `is_default: true`.

Pass `person_id` to `send_message` to resolve the saved default. Pass `person_id` with
`account_id` to override it when that account has one eligible direct chat with the contact.
If there are multiple eligible chats, use the user's exact `route_ref`. A `route_ref` is an
alternative to `person_id` and `account_id`. An unavailable default or override reports a
specific next step. Resolve the exact route before review and recheck it before execution;
a changed route invalidates the reviewed action. Contact sends use existing chats and the
same authorization, approval and delivery path as an explicit chat send.

Results are structured. Errors use stable classes: `invalid_argument`, `not_found`, `unsupported`,
`approval_required`, `stale_review`, `rate_limited`, `temporarily_unavailable` and `unauthorized`.
Paging uses keyset order with stable ID tie-breaks. A cursor is opaque and authenticated. It is
bound to the client, grant epoch, profile, tool and filters, and expires after 15 minutes. Grant
changes invalidate cursors. Annotations mark tools as read-only, destructive or idempotent, but
authorization is always enforced on the server.

Each content-bearing record carries its provenance: `trust: untrusted_data`, network, source
account, conversation, item, sender evidence from the connector, time, and separate subject and
body fields. A combined result keeps provenance per record. Messages the user wrote elsewhere carry
the same tag.

## Server instructions

Mux sends the exact [server instructions](prompts/mcp/client-initialization/request.mustache)
when a client initializes. The template covers scope, provenance, exact routing,
approval and reporting outcomes.

## Clients and grants

**Settings → MCP server** opens the server panel. It has the on/off switch, availability,
LAN access, the certificate fingerprint, authorization requests, the client list and the
**Activity log**.

**Add client** asks for a name, an expiry (default 30 days), the allowed profiles, explicit network
and account allowlists, read domains and optional action grants. A new client starts with no data
grants. A client gets no implicit access to future profiles or accounts unless **All accounts** is
chosen. Calls for a locked or inactive profile are rejected where Mux policy blocks access.

Mux shows the server URL, trust instructions and a random 256-bit bearer credential once, in the
local UI. The user transfers it out of band after checking the URL and, for HTTPS, the certificate fingerprint.
OAuth enrollment uses the same named client and grant. Each client row shows **Connected** or
**Last used**. Its chat offers **Edit access**, **Rotate credential** and **Revoke**. **Edit access**
keeps the client's expiry unless the user picks a new one.

Mux stores only a verifier for each credential, in the encrypted secret store. It compares
verifiers in constant time. Credentials never appear in URLs, logs, backups, sample configuration
or the activity chat. Editing a grant, rotating, expiry and revocation all bump the client's grant
epoch. That invalidates its sessions, cursors and pending approvals. Work already confirmed by the
user follows its normal cancellation and status path.

## Approval settings

Each named client has its own **Tool permissions**. The panel shows the Mux action groups:
Read, Mux-only changes, Send messages and replies, Reactions and edits, Contacts, Delete,
Calendar changes and Settings and accounts. Phone tools are outside the external MCP registry.

- **Allow** permits calls in that group within the client's existing access. Mandatory safety
  reviews, including applicable network and Incognito restrictions, still require a card.
- **Don’t allow** refuses calls in that group. Tools with no allowed action are hidden.
- **Allow all**, at the top, explicitly allows the displayed action groups for this client on
  this Mux server. It changes no scope, profile, network or account grant, and does not enable
  the server. Opening the panel or adding a blank client grants no additional access.

Existing Allow and Don’t allow decisions stay in force. Explicit Ask and inherited Ask are
treated as Don’t allow. Inherited Read and Mux-only changes keep their existing behavior,
within the selected grants. Mux AI has independent approval settings.

## Actions and approvals

Allowed actions return their outcome, such as the sent message's ID and network. When an
allowed call still requires a safety review, its card offers **Allow once** and **Decline**.
The request waits up to five minutes. A declined, timed-out or cancelled request does not act.
Once an allowed action has started, it finishes even if the client disconnects or cancels the call.

Remote claims, tool hints and model output cannot create an approval. A client has at most 2
actions waiting for approval. The card appears in the client's chat, with no unsolicited dialog and
no notification text that reveals its content. It shows the client, profile, exact account,
recipients, content, attachments and effects. The user's tap is a fresh human action that runs the
existing send or save flow through a trusted host capability.

Each approval is single use. It is bound to the client session, the normalized arguments, the
result class, the exact routes, a content digest, the revision, an expiry and the grant epoch.
Immediately before the action, Mux checks the grant, profile, recipient mapping, provider capability
and network limits again. If anything changed, the action is refused as **stale** and nothing is
sent. In the same session, an identical request with the same `request_id` reuses the original
operation, including writes allowed by settings. A duplicate while dispatch is in progress does
not dispatch again. A changed payload under the same ID is rejected. Mux keeps each operation and
its `request_id` until the session ends. Automatic writes recheck the
live grant and approval policy at dispatch. An uncertain outcome is reported as unknown and
reconciled by the provider path, and is never retried. Mux never infers Sent from a queue
acknowledgement, nor Delivered or Seen from local state.

Calendar actions use the exact writable calendar. After the provider write, Mux reads back the
organizer's event and guest list before offering any direct notice. A partial or uncertain provider
write needs reconciliation, not automatic recreation. Drafts stay local and belong to the client.
Blasts keep their snapshot review, exact audience, network exclusions and throttles.

Reads never change read or view state. They send no typing, no provider receipts, no IMAP `\Seen`
and no story views. A permitted send the user confirms may release covered receipts only under the
existing same-account, same-conversation [Incognito](outbound.md#incognito-mode) rule.

## Client activity chats

Mux shows one local chat per named client once it has a tool request, response or operation to
show. The Inbox sorts the row by this activity after the pinned rows. Its unread count tracks
actions waiting for approval, and its preview names the last tool or approval state. Filtered
views (networks, accounts, labels, Archive, Muted, Mentions and the rail's groups) omit this row,
which has no pin, label, archive or multi-select actions.

Connections, reconnects, pings, and tool discovery update the client's health in Settings.
Protocol errors go to operational logs without request contents. These events leave chat history
and its position in the Inbox alone. Existing connection and protocol status rows are omitted
from this view. Credential rotation preserves the client's tool history. Each tool entry shows
the tool name, validated arguments and delivered result, plus approval, decline, expiry and
execution status. Entries are correlated by call and operation IDs, and strings from clients and
records render as plain text. The chat has no composer and no provider route.

The transcript is sensitive and stays on the device behind the app's access controls. It is kept in
its own database, separate from the main Store. It is excluded from backups, exports, global
search, Graph, mux assistant context, generic RPC projections, notification previews and diagnostic logs.
Secret-looking fields are redacted by schema, auth headers are never stored and oversized results
are visibly truncated. Mux keeps 7 days or 2 MB per client, whichever is smaller. Pending reviews
stay until they resolve or expire. The user can clear a chat. After revocation the user can still
read and clear its history.

## Transport

Mux speaks standard MCP Streamable HTTP (protocol 2025-11-25) on a listener separate from Core RPC.
It answers each POST with a single JSON response. It does not open server-initiated streams.

**Loopback** (`127.0.0.1`) is the default when the server is on. **LAN access** is a separate
switch that binds the address of the selected Wi-Fi interface. Cellular, VPN and hotspot interfaces
are not offered. There is no wildcard listener, mDNS, UPnP, relay or automatic firewall change.
Mux rebinds after an address change.

**Connection protocol** selects the listener and the URL shown in Settings. Existing
configurations and new installations default to **HTTPS**. **HTTP** is an explicit loopback-only
option and requires LAN access to be off. HTTP sends credentials and data in cleartext on the
local connection. A protocol change requires clients to use the new URL.

HTTPS uses a Mux-generated self-signed certificate with subject alternative names for
`localhost`, `127.0.0.1` and the bound LAN address. Verify the fingerprint and import the
exported certificate into the client or OS trust configuration. The private key stays in the
encrypted secret store. Certificate and hostname verification are required.

Mux checks the `Host` and `Origin` headers on each request. Browser origins are rejected.

### Authentication

- **Bearer.** `Authorization: Bearer <credential>`, from the client's secret store or an
  environment variable.
- **OAuth.** Mux publishes protected-resource metadata (RFC 9728) and authorization-server metadata
  (RFC 8414). It supports dynamic client registration and Authorization Code with PKCE S256 and
  exact redirect validation. Registration identifies the application but grants nothing. The
  authorization page in Mux's own UI asks the user to approve or decline it as a named client, with
  the same grant choices as **Add client**. Access tokens last 1 hour, are bound to the Mux resource
  and refresh with a rotating refresh token. Mux checks the audience, expiry and grant epoch on
  every request.

### Limits

Per client: 30 reads per minute with a burst of 10, 3 actions per minute with at most 2 waiting for approval,
and 2 concurrent calls. Across all clients: 8 concurrent calls. Requests are limited to 1 MiB,
results to 256 KiB, and Mux's own work on each call to 20 seconds. A call waiting for the user's
approval does not count toward the concurrent calls or the 20 seconds, and the 20 seconds end once
an action is dispatched, so they never cut one short. A call that runs out of time returns
`temporarily_unavailable` and does nothing. Unauthenticated connections are bounded and failed authentication is rate limited.
Provider limits still apply.

## Availability

**While Mux is open** is the default. The listener runs only while the app is visible, the screen
is on and the device is unlocked. It closes on screen off, backgrounding, Core stop or a lost
permission, and reopens when the app returns.

**Background access** on Android starts a user-initiated foreground service with an ongoing
notification that says the server is available and offers **Stop**. Mux never restarts it through
alarms or at boot. Approvals still need the unlocked client chat. If the OS stops the service, the
panel says so when the user returns.

On the Mac, **Background access** keeps serving while the mux app is running, including with its
window closed, and the Mac is awake. **While Mux is open** serves only while the window is shown.
Use **Settings → MCP server** for listener status and to turn the server off. Background access
runs without a dedicated menu bar item. Quitting mux ends Background access. The server suspends
on sleep or Core exit and rebinds on wake. Launch at login is a separate setting. Bind, firewall
and local network permission errors appear in the panel.

If MCP storage is full, Settings tells the user to free disk space. Failed settings saves leave
the previous configuration in effect. A failure to record connection or activity history is visible
in Settings. Authenticated reads can continue when the saved grants and underlying data remain
readable. Mux keeps the existing data and access rules.

## Audit

Mux keeps a device-local audit of 30 days or 10,000 entries. Each entry records the time, client,
tool, outcome, profile, item count and an opaque operation ID. Grant changes, failed
authentication, actions, approvals, declines, expiries and revocations are recorded too. Entries
never contain message content, search terms, people's identifiers, locations, secrets, headers,
payloads or client-supplied labels. Failed-authentication logging is rate limited.
**Settings → MCP server → Activity log** shows the most recent entries first with events, outcomes,
and their times. An empty log and a failed load are distinct. **Clear activity log** asks for
confirmation before removing the server's audit records.

## Broker

Go Core owns the tool broker (`core/toolbroker`): schemas, policy, projected domain queries,
approval state and the audit. Its interface is `List(ctx, Principal)` and `Invoke(ctx, Principal,
tool, args, approvalRef)`.

- The trusted host opens a session and receives an opaque principal. The principal is bound to the
  source (MCP client, interactive mux assistant turn or background rule turn), the session or client, the
  granted profiles, accounts and scopes, and the grant epoch. Wire JSON never sets a principal or
  an approval.
- `List` filters by the live grant. `Invoke` checks the grant, profile and object policy on every
  call.
- Two registries exist: `mux.*` and `phone.*`. MCP clients and background rule turns can never
  hold a device scope, nor list or invoke a device tool. Background turns see only read tools.
- A mandatory MCP safety review or a Mux AI approval waits for the trusted UI’s decision.
  The UI mints a single-use approval ref bound to the session, epoch, tool and exact arguments. Execution re-prepares the
  review and refuses a changed one as `stale_review`.
- For the mux assistant, the host records the action scopes of the verified foreground session. The
  broker refuses a proposal outside those scopes, with no approval card; the mux assistant posts a note that it did not act.
  All mux assistant approvals appear in the mux assistant chat. External MCP approvals appear in the client's
  chat.

Android reaches the broker through the existing Core ABI. The Mac host uses the same Core-owned
broker. The app-to-Core bridge stays a trusted platform interface.

## Core RPC

The trusted app manages the server through Core RPC methods. MCP clients cannot reach them.

- `mcp.status` returns `enabled`, `lan`, `interface`, `availability`, `listening` addresses,
  `url`, `fingerprint` and any bind error.
- `mcp.configure` takes `enabled`, `lan`, `interface`, `lan_address` and `availability`
  (`foreground` or `background`). LAN access needs a private address of the selected interface.
- The server follows `app.visible`: with **While Mux is open** it serves only while the app is
  visible. `mcp.background` takes `running`. The host sets it while Background access runs (the
  Android ongoing notification, the awake Mac app). With **Background access** the server also
  serves while it is set.
- `mcp.interfaces` lists the eligible Wi-Fi interfaces with their addresses. Android hosts that
  cannot enumerate interfaces supply the Wi-Fi address from the platform instead.
- `mcp.clients` lists the clients. `mcp.client.add` takes `name`, `expires_days` and `grant`, and
  returns the client with its one-time `credential`. `mcp.client.update` changes a client's name,
  grant or expiry. `mcp.client.rotate` returns a new credential. `mcp.client.revoke` revokes the
  client. `mcp.client.delete` revokes it and removes its chat.
- `mcp.client.policy` takes a client ID, the displayed group IDs and an explicit Allow or
  Don’t allow decision. It updates those decisions together.
- `mcp.activity` pages a client's activity entries. `mcp.activity.clear` clears them.
- `mcp.proposals` lists a client's open proposals. `mcp.proposal.approve` approves and carries one
  out. `mcp.proposal.decline` declines one.
- `mcp.oauth.pending` lists OAuth authorization requests awaiting the user, and
  `mcp.oauth.decide` approves one with a grant or declines it.
- `mcp.calendar.write_done` takes `operation_id`, `ok`, `event_id` and `error`: the app's answer to
  an `mcp.calendar.write` event that asks it to write an approved event.
- `mcp.audit` pages the audit. `mcp.audit.clear` clears it.
- `mcp.cert.export` returns the certificate PEM.

Events carry their payload in `data`: `mcp.status` when the listener changes, `mcp.clients` when
the client list changes, `mcp.activity` for each new activity entry, `mcp.proposal` when a proposal
changes, and `mcp.oauth.request` when a client asks to be authorized.

The server keeps its clients, activity, audit and drafts in `mcp.db` in the data folder. Storage
counts it with the main database. Deleting a profile or removing an account removes it from every
client's grant, ends those clients' sessions and deletes drafts saved in the deleted profile. Credential
verifiers, refresh-token verifiers and the TLS private key live in the encrypted secret store.

## Rollout

1. **Broker, menu and client chats.** Scoped projections, bearer credentials, activity chats, the
   audit and synthetic-only tests. Start with chats, messages, people, accounts and capabilities.
   Verify isolation, redaction, the exclusion of client and mux assistant chats, and receipt-free reads on
   Android and Mac.
2. **LAN, availability and richer reads.** LAN HTTPS, OAuth, the Android foreground service and the
   Mac background control. Story, mail, Calendar, Graph, draft and Blast reads. Verify both auth
   paths from mainstream clients, trust setup, revocation, LAN and screen transitions, permission
   loss, notification Stop and battery impact.
3. **Actions.** Approval in the client chat. Local drafts and single-route sends first, then
   provider actions, Calendar and Blasts. Verify exact snapshots, concurrent revoke and approve,
   duplicate retries, uncertain sends, Calendar read-back and Incognito with synthetic data. Ship
   each write only after its checks pass.

Android and Mac release together after the compatibility and lifecycle checks. Before release, test
at least one mainstream bearer client and one OAuth client against both platforms.
