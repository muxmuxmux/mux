# Contact directories and people search

Chats and contacts are separate. A chat network's conversations come from its chat sync (see
[chat-networks.md](chat-networks.md)); its **directory** is the people the account knows: the
address book WhatsApp synced, Telegram contacts, Messenger friends, LinkedIn connections, Slack
workspace members, the phone's contacts, and the people the user emails. `mux` imports directories
as identities without creating any conversation, so everyone can be searched, merged into persons and
messaged, chat or no chat. Nothing is started or sent until the user taps.

How directory identities group into persons is in [people.md](people.md); where provenance and sync
state are stored is in [data-model.md](data-model.md); the screens are in [views.md](views.md).

## Provenance

Every identity records, per account, how `mux` knows it (`identity_source`, see
[data-model.md](data-model.md#identity-sources)):

| Origin | Meaning | Shown as |
|---|---|---|
| `chat` | a participant of a conversation of that account | "Chatted on WhatsApp" |
| `directory` | returned by the account's directory sync, with the network's relation | "In your LinkedIn connections", "Messenger friend", "In your Telegram contacts", "In your WhatsApp contacts", "Member of Acme (Slack)", "In your phone's contacts", "Named in your Google Photos", "Shared an issue or pull request on GitHub" |
| `email` | an address the user has sent email to, from an email account | "You emailed them 14 times" |
| `search` | returned by a live search | "Found by search" |
| `lookup` | resolved by an explicit action: a typed phone number or username, a tapped search result, a refreshed profile | "Looked up by you" |
| `card` | a contact card | "In your contacts" |

- Provenance only explains how an identity is known. How it is linked to its person stays
  `person_identity.source` (see [people.md](people.md#contact-profile)).
- Knowledge accumulates: what chats, searches, lookups and partial directory passes learn stays in
  the store.
- Only a completed, authoritative directory pass removes that account's `directory` rows it did
  not see. A partial list, a safety cap, a failed fetch or a failed finalization keeps existing
  contacts. Contacts observed in a partial or capped list may still be added.
- A `search` row that has no other origin and was never used (tapped, merged, messaged) expires
  after 90 days.
- An identity is deleted only when it has no provenance, no conversation and no item. Merge ops
  name identities by `(network, native_id)`, so an identity imported again rejoins its manual
  grouping.

## Directory sources

| Network | Directory | How it is read | Network cost | Relation |
|---|---|---|---|---|
| WhatsApp | The phone's address book as WhatsApp synced it, with push names | The connector's `GetContactList`, which reads whatsmeow's local contact store | none | `address_book` |
| Telegram | The user's Telegram contacts | `GetContactList`: one `contacts.getContacts` call with a hash, which answers "not modified" when nothing changed | 1 request | `contact` |
| Google Messages | The paired phone's contacts | `GetContactList`, relayed through the phone in one response | 1 relayed request | `address_book` |
| Steam | Confirmed Friends | The Steam session delivers a complete roster and relationship changes, with persona names as they arrive (see [Steam](steam.md#friends-in-graph)) | No separate directory request | `friend` |
| Slack | Workspace members | Slack's `users.list` through the connector's Slack client, 200 per page | 1 request per page | `member` |
| Signal | The Signal contacts the linked device synced from Signal's storage service | The connector's `GetContactList`, read on the device | none | `contact` |
| Discord | Friends | The connector's `GetContactList`, from the friends the login's session already holds, when the user triggers it | 1 request per friend the connector has not cached | `friend` |
| Messenger | Friends | Live search while typing, and the user's Facebook friends export (see [File imports](#file-imports)). Active paging of the friends list is not done (see [safety.md](safety.md)) | none | `friend` (export) |
| LinkedIn | Connections | Live typeahead search while typing, and the user's `Connections.csv` export. The selected LinkedIn account owns the export's connections and archive history. See [File imports](#file-imports) and [safety.md](safety.md). | none | `connection` |
| GitHub | Participants in issues or pull requests the authenticated user also took part in | Saved Inbox activity for the exact account. Only qualifying people can use the existing paced profile refresh. | No new roster requests | `discussion` |
| Email | Frequent correspondents | Local: the addresses the user has sent mail to, counted from stored items | none | `correspondent` |
| Phone contacts (including the Google contacts the phone syncs) | Cards | The existing source ([contacts.md](contacts.md)) | existing | `card` |

- Directory results reach the store the way the connector's own ghosts do: bridgev2 updates each
  result's ghost and `localmx` writes the identity, its name and its keys. Telegram contacts and
  WhatsApp address-book entries carry phone keys, so they auto-merge with phone contacts and other
  networks by phone (see [people.md](people.md#merge-rules)).
- A shared background worker fills missing pictures for known identities and conversations.
  Visible rows can move their existing person or conversation to the front of the queue, including
  rows in merge suggestions. The worker continues with saved account-scoped progress when those
  rows close. It reuses local connector pictures first, and only uses existing profile reads under
  the account's lookup budget, backoff and per-identity cooldown. Background reads respect directory
  sync mode and the chat-first rule. An identity shared by multiple accounts keeps the connector's
  normal sync picture; background profile reads do not write account-private photos to that shared
  identity. The worker does not search for new people or import contacts.
- Google Chat can supply a portrait in its authenticated profile result. Gmail messages do not
  supply a sender's Google profile photo. Mux shows a saved portrait when available and applies
  the existing exact-sender authentication and logo settings to domain artwork. Remote message
  image consent is separate.
- LinkedIn photos come from the connector's messaging and live-search results. Opening a current
  result can save the photo returned by the same account, subject to the existing refresh cooldown.
  There is no generic LinkedIn profile picture read for archive-only contacts. The existing
  public-slug lookup and matching rules are unchanged (see [data-exports.md](data-exports.md#file-imports)).
- Conversation pictures use the connector's room avatar from initial sync and later state
  updates. The worker can restore a missing conversation projection from its saved room state.
  Where a connector supplies no picture, mux keeps the existing placeholder.
- Large Slack workspaces: above 2,000 members, a pass keeps only members the user shares a
  conversation with; everyone else is found through live search.
- Google Messages is skipped on the device that also reads the phone's contacts directly, because it
  is the same address book.
- LINE has no directory sync and is never searched live: its connector looks every search query up
  as a LINE ID and reloads the whole friends list, and LINE limits ID searches (see
  [chat-networks.md](chat-networks.md#line-p1)). LINE friends become identities as their chats sync.
  Its group members are read as a roster (see [Rosters](#rosters)), which is not a search.
- Google Chat has no directory sync and no live search: its connector lists no contacts and has no
  user search (see [chat-networks.md](chat-networks.md#google-chat-p1)). Google Chat users become
  identities, with their email, as their chats sync.

## Sync modes

Each chat account has **Sync contacts**: **Off**, **On demand** or **Weekly**.

- **Off:** no directory requests. Chat participants and the user's own searches still add
  identities.
- **On demand:** no scheduled pass; only triggered steps and live search.
- **Weekly:** a full pass about every 7 days, jittered by up to 12 hours so accounts do not align,
  plus triggered steps.
- Defaults: Weekly for WhatsApp, Telegram, Google Messages and Slack; On demand for Messenger and
  LinkedIn. Email correspondents are always on, because they are counted locally.
- A pass is resumable: its cursor and generation are saved after every page, so a pass that spans
  days continues across restarts.

## Rate limits

Slow is fine. Directory steps trickle in, stop at the first sign of trouble, and never compete with
chat sync. These are `mux`'s own limits, below anything the networks are known to enforce.

| Network | Pass page | Pause between pages | Directory requests per day | Triggered step: minimum interval | Live search: min characters, debounce | Live search per minute, per day | Lookups per day |
|---|---|---|---|---|---|---|---|
| WhatsApp | whole list (local) | — | unlimited (local) | 10 min | 1, 150 ms (local) | unlimited (local) | 20, at least 10 s apart |
| Telegram | whole list | — | 4 | 6 h | 3, 500 ms | 10, 150 | 30 |
| Google Messages | whole list | — | 2 | 24 h | no search | — | 20 |
| Slack | 200 | 10 s | 50 per workspace | 6 h | 2, 400 ms | 10, 200 | 50 |
| Messenger | no paging | — | 0 | — | 3, 900 ms | 4, 40 | 20 |
| LinkedIn | no paging | — | 0 | — | 3, 1,000 ms | 3, 25 | 10 |
| GitHub | the people pass | paced | at most a tenth of GitHub's limits | — | no search | — | — |

GitHub logins come from the threads the user is notified about and from the people pass, which has its own pacing (see [github.md](github.md#pacing)).

Rules for every network:

- **Backoff.** A rate-limit answer (HTTP 429, Telegram `FLOOD_WAIT`, Slack `ratelimited`), a
  challenge or checkpoint, or an authentication error stops all directory and live-search requests of
  that account. It waits the time the network states, otherwise 1 hour, doubling on each repeat up to
  7 days. A challenge or checkpoint also switches the account to **On demand** and shows a notice in
  its health; it is never switched back automatically.
- **Chat first.** No directory request runs while the account is connecting, backfilling or
  unhealthy, nor within 2 minutes of its connect or of the user's last send on it.
- **One at a time.** At most one directory request is in flight per network.
- **Budgets** count per account per local day, in the device's time zone.
- Each account's settings show its directory: its mode, count, last full pass, the next step,
  today's budget use and the last error. Settings → People & contacts shows one status line per account.

## Rosters

Besides the contact directory, some accounts read their **roster**: the groups the account is in
with their members, and which address-book numbers have an account. The user approved these reads on
2026-12-03 (see [safety.md](safety.md)). They follow every rule above (chat first, one request in
flight per network, backoff, budgets per account per local day) and run in the directory scheduler
while the account's **Sync contacts** is not **Off**.

| Network | Roster read | When | Budget |
|---|---|---|---|
| WhatsApp | The groups the account is in, with their members and member count, in one request (whatsmeow `GetJoinedGroups`) | Once chat sync settles after pairing, then with each weekly pass | 1 a day |
| WhatsApp | Which address-book numbers have WhatsApp (whatsmeow `IsOnWhatsApp`, which also records each found account's privacy ID), only for card numbers no WhatsApp identity carries yet | Every 6 hours while such numbers are left | 20 numbers per request, at least 10 minutes apart, 60 numbers a day; each number asked at most once every 30 days |
| WhatsApp | Who wrote in each group and when: the sender and time of every message in the history WhatsApp sent when the phone was linked, which the WhatsApp bridge keeps for later backfill, read from its database without the message text | Daily | none (read locally) |
| Messenger | The friends list (messagix `GetContactsTask`), one request: first a test of 20, then the whole list (up to 2,000) an hour after the test succeeded | Once after login settles, then every 30 days | 2 requests a day |
| Telegram | Every dialog, 100 per `messages.getDialogs` page, past the 100 the login syncs; then the members of each basic group or supergroup with at most 50 members counting the user: `messages.getFullChat` for a basic group, one `channels.getParticipants` page for a supergroup. Broadcast channels, deactivated groups, groups the account left, and supergroups whose answer lists fewer members than their count (hidden members) get no member read. Never `contacts.importContacts` | Once after login settles, then weekly | One request at least 20 seconds apart, 100 a day |
| Signal | The members of each group whose key the account's storage sync saved and that has no chat in `mux` (signalmeow `RetrieveGroupByID`). Pending, requesting and banned people are not members. The list of groups is read on the device | Once after login settles, then weekly | One group at least 30 seconds apart, 50 a day |
| Slack | The account's joined channels, private channels and group DMs (`users.conversations`, 200 per page), then each one's members (`conversations.members`, one page of up to 51) when the channel has at most 50 members; a channel with more keeps only its count | Once after login settles, then weekly | One request at least 10 seconds apart, 100 a day per workspace |
| LINE | The account's groups (`getAllChatMids`), then the groups with their members (`getChats` with members), 20 groups per request. Members are kept for groups of at most 50; larger groups keep only their count. Never a search | Once after login settles, then weekly | One request at least 10 seconds apart, 50 a day |
| Matrix | The members of each joined group room (`/joined_members`), not of direct chats or spaces, when the members the client already knows of the room are at most 50 | Once after login settles, then weekly | One request at least 5 seconds apart, 200 a day |
| Discord | No request. Friends and the recipients of group DMs, from the session state the login already received | Once after login settles, then daily | Local only |
| Google Chat | None at this pin: the connector reads spaces and their members only inside its own sync and exposes no call `mux` can make for spaces without a chat. Members of synced spaces come with their chats | — | — |
| Instagram, X, LinkedIn | None. Followers, following and connections come only from the user's own data export (see [File imports](#file-imports)) | — | — |

- A roster group is stored whether or not it has a chat in `mux`: its name, its member count, its
  members, when each was first and last seen, and, from history, how many messages each wrote and
  when the first and last was (see [data-model.md](data-model.md#rosters)). A
  group the account has left keeps its rows, marked as left. No portal is created, nothing is
  joined, and no message is read.
- A roster group that has a chat in `mux` is linked to that conversation. The user's own account is
  never a member of their own roster.
- A run that lists every group the account is in (WhatsApp, Slack, LINE and Discord group DMs)
  marks a group it no longer lists as left. Telegram's dialog list, Signal's stored keys and Matrix
  rooms do not prove a group was left, so their groups are never marked left by a roster read.
- A failed member read of one group is skipped and the run continues; a rate-limit answer,
  challenge or sign-in error stops the run under the usual backoff, and it resumes at the same
  group. LINE token expiry and sign-out responses preserve the queued groups; a later read uses the
  current connected account session.
- Repeated runs are spread per account so accounts do not align: by up to 6 hours, and never by more
  than a quarter of the job's interval.
- Roster members become identities the way directory entries do, with an `identity_source` of origin
  `roster` and relation `member`; WhatsApp numbers found on WhatsApp get relation `address_book`, as
  the WhatsApp directory gives them. Messenger and Discord friends get relation `friend`, and
  Messenger friends count as first-degree connections.
- A member is known (see [people.md](people.md#tiers-and-directory-identities)) through a roster
  group of at most 50 people counting the user, the same limit as a group chat.

## History pass

On 2026-12-03 the user asked for the people graph to be built from all past chats and email, keeping
only who was where and who wrote to whom (see [safety.md](safety.md)). Each account with a history
source walks back through its past, newest first, and records metadata only: never a message body,
a subject or an attachment. It never creates a chat, an inbox item or a notification.

| Account | What it reads | Page | Pace |
|---|---|---|---|
| WhatsApp | The kept history (see [Rosters](#rosters)) | — | daily, read locally |
| Messenger | Every chat thread in the inbox, older and older, with its name and participants (messagix `FetchThreadsTask`), without messages | one page of threads | at least 30 minutes apart, 10 pages a day, only from 22:00 to 07:00 local time or while charging |
| Gmail | The From, To, Cc, Date and Message-ID headers and the bulk-mail headers (`List-Unsubscribe`, `List-Id`, `Precedence`) of every message in All Mail, over IMAP: a `UID FETCH` of those header fields only (`BODY.PEEK[HEADER.FIELDS (…)]`) | 100 messages | at least 1 minute apart, 5,000 messages a day |
| Outlook | The same fields of every message in every folder except Deleted Items, Junk Email and Drafts, over IMAP the same way | 100 messages | at least 1 minute apart, 5,000 messages a day |
| IMAP | The same fields of every message in every folder except Trash, Spam and Drafts, the same way | 200 messages | at least 1 minute apart, 5,000 messages a day |
| Android and Mac calendars | Every event instance on the device calendars `mux` reads (see [calendar-meetings.md](calendar-meetings.md)), using only the attendees' addresses, the organizer, the start and the statuses | 90 days of events, from the start of the pass back 3 years | one page with each device calendar sync, at most every 30 minutes |

- **What it keeps.** A Messenger group thread becomes a roster group with its name and members; a
  one-to-one thread becomes a roster group of kind `dm` with the other person. If a thread that had
  no chat in `mux` gets one after the first page is read, the Messenger pass stops for good, since
  these reads must never open a chat. Email becomes
  correspondents and co-recipients (see [data-model.md](data-model.md#email-correspondents)). Bulk
  mail and messages with more than 20 addresses are counted for no one.
  Gmail's history pass skips numeric `@unknown.email` aliases when counting correspondents.
  Existing history-only aliases stay in local history and are omitted from Contacts, people search
  and merge suggestions while they have no retained message, saved identity, or user edits.
  An exact address in a retained message or saved contact uses the normal mail rules. Phone identities
  come from the phone or chat provider's number fields, including paired Google Messages.
- **Calendar co-attendees.** A device calendar event counts the other attendees for the user and for
  each other in the same tables as email (see [data-model.md](data-model.md#email-correspondents)),
  keyed by the calendar account. An event that was cancelled, that the user declined, or that has
  more than 20 attendees is counted for no one, and so is an event that has not started yet. The
  pass covers the 3 years before it started, including the sync window, so the graph can take the
  larger of the stored events and the pass's count. Attendees it counts get no provenance: being on
  an invitation alone does not make someone a person the user knows (see
  [people.md](people.md#event-attendees)). Android and Mac calendar cursors advance independently.
- **Email over IMAP.** Gmail and Outlook are read over the same IMAP connection details as their
  normal sync (an app password, or the IMAP-scoped Outlook sign-in), so the pass needs no Gmail API
  project and no Microsoft Graph permission. Each page opens its own short IMAP session, examines
  one folder read-only, finds the next older messages by UID and fetches only the header fields
  above, never a body, a subject or a flag change. The cursor is the folder, its `UIDVALIDITY`, the
  UID reached, and the counts so far; a folder whose `UIDVALIDITY` changed is read again from its
  newest message, and the Message-ID seen set keeps it from counting twice. POP3 accounts run no
  history pass.
- **When it runs.** It follows every rule above (chat first, one request in flight per network,
  backoff, budgets) and runs only while the device allows background work: on Android while charging
  or not in use (screen off, not in Doze), on an unmetered network, with Battery Saver off and the
  battery above 20% or charging; on the Mac on an unmetered network with Low Power Mode off. Its
  steps are polls, never exact alarms (see [battery.md](battery.md#polls)).
- **Resuming.** The cursor is saved after each page, so it resumes where it stopped after a restart.
  An account is done when it reaches the start of its history or the provider's limit; new messages
  reach the graph through normal sync from then on.
- **Progress and controls.** Settings → People & contacts → **Graph history** shows one line,
  "Building your graph history: WhatsApp done, Messenger 40%, Gmail 12%", and a row per account with
  its state: Running, Waiting for charging or Wi-Fi, Paused, Done or the last error. The percentage
  is the messages read out of the account's total where the provider gives one (Gmail's message
  count, Outlook's folder totals, each IMAP folder's message count); Messenger shows the threads
  read and the year reached instead, and a device calendar account the part of its 3 years read
  and the year reached. **Build graph history** is on by default. **Pause** stops every
  history request until **Resume**; turning the switch off stops them and keeps what was recorded.
  An account whose **Sync contacts** is **Off** runs no history pass.
- **Core API.** `history.status` answers the switch, the pause, the device gate with its reason, and
  per account the source, state, read and total counts, the year reached and the last error.
  `history.set` takes `enabled` and `paused` and answers `history.status`.

## Triggers

User actions may run an earlier step. Each trigger runs one page (or one whole-list request), bounded
by the network's minimum interval and daily budget:

- a search that finds no person locally, for a query of the minimum length;
- opening New conversation;
- opening a contact profile, which refreshes the person's chat identities through the specific
  connected accounts that know them and belong to the active profile. An explicitly selected
  account limits the refresh to that account. Each account and identity has its own seven-day
  cooldown, including failed attempts. An out-of-scope or disconnected account is skipped.
  Incognito keeps these checks local. The profile shows one progress indicator for the
  account-scoped refresh and any existing exact LinkedIn profile check;
- a new login, once its chat sync has settled.

## Scheduler

- The core's directory scheduler runs on the core's timer loop. Its steps are polls, so they never
  set the exact wake-up alarm (see [architecture.md](architecture.md#timers-and-wake-ups)): a step
  that came due while the phone slept runs when the core is next awake.
- Each step runs one page, writes its identities in one transaction, saves the cursor, and computes
  the next due time from the pause and the budget. Person grouping is recomputed once per page.
  A source marks a terminal page as complete, partial, or capped. Only a completed pass whose
  finalization succeeds advances the last full sync. A failed finalization is retried locally
  using the saved generation and consumes no provider requests.
- Its state is kept per account in the source state (see [data-model.md](data-model.md)), so it
  survives restarts and is per device.
- Cached contact lists without proof of completeness can supply new observations. This includes a
  paired Google Messages phone that can no longer supply an updated address book. Slack's safety
  cap does not imply the workspace's list is exhausted.

## People search

Hub search, New conversation and the People directory search everyone, chat or no chat.
Merge contacts and the Edit screen search existing local people, including synced and imported
identities. Identities known only through a cached search or lookup do not qualify.

### Local search

- Persons and identities are searched instantly through the full-text index: person names, identity
  names and handles (usernames, email addresses, LinkedIn profile names), and phone digits when the
  query has at least 3 digits.
- A phone-only query ignores separators such as parentheses, spaces, and hyphens. Full numbers
  written with `+` or `00` use the international number. A full national number can match its
  normalized phone key when the configured phone region is available. Partial digit matches are
  search suggestions and do not identify a unique person or choose a calling route.
- When a local address-book card keeps a number as written because its country is unclear,
  searching for all of those digits can find the card in the profile that includes its address
  book. Every matching person stays separate. The literal lookup creates no phone key and changes
  no call or contact link. New syncs update the lookup immediately. Existing cards join the lookup
  in bounded passes after Core is ready.
- Local people pickers also match display names with a typing error. Exact names and name prefixes
  rank ahead of typo matches. Typo matching applies to names. Email addresses, phone numbers and
  provider account identifiers keep their existing literal lookup and exact routing.
- People pickers apply the current profile and the picker's contact eligibility before limiting
  their local results. An empty query starts with eligible conversations and saved contacts.

### Live search

While the user types in Hub search, New conversation or the People directory, `mux` also asks the
networks, for every logged-in account
whose network can search and that is in the search's profile scope (a custom profile's member
accounts; for Global, the accounts no custom profile claims; every account for Everything, see
[views.md](views.md#search-and-filters)):

- `SearchUsers` on WhatsApp (local), Telegram, Messenger, Instagram (on the strict default limits),
  LinkedIn and Slack;
- `ResolveIdentifier` when the query is a complete identifier: an international phone number
  (WhatsApp, Telegram, Google Messages, Signal, see
  [Signal contact discovery](#signal-contact-discovery)), a Telegram `@username` or `t.me/` link, or
  an email address (Slack). Google Messages only resolves phone numbers.
- Each request obeys its network's minimum length, debounce, per-minute cap and daily budget. A
  request whose query changed before it answered is cancelled. Changing or closing a search
  also prevents its pending local query from starting live requests later. LinkedIn searches each settled query
  within its budget and reuses responses for an identical query for up to five minutes. Its typeahead
  can return different results for a full name than for either word. Other networks with prefix
  reuse can filter the cached results of an earlier query for up to five minutes.
- When a network's budget is spent or it is backing off, its section shows **Search <network> for
  "<query>"**; tapping it runs one request outside the per-minute cap, within a hard daily ceiling
  of twice the budget.
- Every result is stored as an identity with `search` provenance, so the next search finds it
  locally; a tapped result becomes `lookup`.
- Live and cached network results can show an on-device avatar for the exact identity when the
  searching account already knows it from a chat or its directory. When an active typed search
  settles, results appear immediately. If the same connector login supplied pictures for these
  exact users, Mux can then show temporary thumbnails for up to four displayed results per account
  that lack a saved picture. Requests share the account's backoff, with 24 attempts per account per
  local day, two downloads at a time across the app, and a short deadline. Changing or closing the
  search cancels pending thumbnails. Search does not save these previews to contacts, photos or the
  Graph. An avatar remains optional when the connector supplies none or its download fails.
- Live search runs only in search fields, only for networks the user is logged in to, and never for
  message-text search. **Search networks while typing** (on by default) turns it off everywhere.

### Signal contact discovery

Signal finds out whether a phone number has a Signal account through its contact discovery service
(CDSI). `mux` asks it for one number at a time, only when the user asks: a tapped **Message on
Signal** for a scanned number (see [views.md](views.md#connect)), or a complete phone number typed
in a search field. It never sends the address book, a directory pass or any batch of numbers.

- **How it works.** The connector first looks the number up among the Signal contacts the device
  already synced; only when it is not there does signalmeow (the library inside the pinned
  mautrix-signal) open a websocket to `cdsi.signal.org` and send the number, encrypted, to a
  service running in a secure enclave whose code the client checks by its attestation before
  sending. Signal states that this design keeps the numbers queried hidden from Signal's own
  servers; `mux` relies on that claim and has not verified it. The answer is the account's IDs
  (ACI and PNI) or nothing.
- **Privacy.** A lookup reveals to Signal's service that this account asked about the number (the
  request is authenticated with the account's credentials), and a found number's account is saved
  as a Signal contact on the device. A number not on Signal leaves nothing behind.
- **Rate limits.** Signal meters lookups per account and answers an over-limit request by closing
  the connection with code 4008 and a wait. `mux` adds its own limits on top: at most 10 lookups a
  day per Signal account, at least 30 seconds apart. A rate-limit answer puts the account into the
  usual backoff (see [Rate limits](#rate-limits)), and **Message on Signal** says so.
- **Result.** A registered number starts the 1:1 and opens it. Otherwise the card says **Not on
  Signal**.

### Results

Hub search ranks everything in one list, live results from every network mixed into it below the
good local matches (see [views.md](views.md#hub-search)). Live search there follows the channel
rail: only the filtered network's or account's accounts are asked. The other search fields group their results in this order:

1. **Chats:** threads whose title or person matches.
2. **People:** persons matching locally, including directory-only ones, each with the glyphs of the
   networks they can be reached on and their strongest provenance line.
3. **More on <network>:** live results per network, without the identities already shown under
   People.
4. **Messages:** full-text matches in items.

Ranking within People: persons the user talks to, then persons with a contact card, then directory
friends and connections, then other directory members, then search results; within each, a match at
the start of a word before one inside it, then recency.

Starting a chat with any result goes through the existing start-chat request (see
[chat-networks.md](chat-networks.md#starting-chats-and-groups)), only after the tap.

## File imports

LinkedIn connections, Facebook friends and Instagram followers and following from the user's own
exports are directory identities. Instagram records whether an account follows the user, the user
follows it, or both. See [Data exports](data-exports.md) for account setup, supported
files and the data each import keeps. Google Photos names are directory identities on `gphotos`
with relation `photo` (see [Google Photos Takeout](google-photos.md)).
