# People graph: contacts separate from chats (plan, 2026-11-23)

Research and design in `plan/`, not the contract. Nothing here is intended behavior until it moves
into the root docs ([people.md](../people.md), [contacts.md](../contacts.md),
[data-model.md](../data-model.md), [views.md](../views.md), [core-api.md](../core-api.md),
[safety.md](../safety.md)). Two parts need Matus's explicit decision before any doc changes: the
LinkedIn rule in safety.md (see [Open questions](#9-open-questions)) and the default sync mode for
Meta accounts.

**What Matus asked for.** Treat chats separately from contacts. Pull each network's whole contact
list (Messenger friends, LinkedIn connections, and the rest), not only the people we already chat
with. Search has to find everyone, chat or no chat: typing "Nadja" offers "LinkedIn · Message" even
with no LinkedIn conversation. Respect rate limits; slow is fine. Everything learned along the way
(from chats, searches, lookups and partial syncs) accumulates in the local contact database. A full
directory refresh runs about weekly per account, and some user actions can trigger an earlier,
bounded refresh.

**How this was checked.** Root docs and code on `main` (`deliverable/core/people`, `store`,
`localmx`, `api/newchat.go`, `sources/*`), and the pinned connectors in the Go module cache at
release set `v0.2611.0` (mautrix-go `v0.33.0`, whatsmeow `19d61352436f`, mautrix-slack `v0.2611.0`,
which is in the cache but not yet in `go.mod`). Nothing was logged in to and no network was
contacted. File references below are to those module versions. Behavior that only a live account
can confirm is marked **[unverified]**.

---

## 1. How it works today

### 1.1 Where identities come from

An identity is `most_identity(network, native_id, display_name, avatar)` with `most_identity_key`
rows (`phone`, `email`). It has no account column: one LinkedIn member is one identity whichever
account saw it. Every identity is put in a person by `people.Engine.Recompute`, so the number of
persons grows with the number of identities.

Identities are created in three places:

1. **Bridge ghosts, through `localmx`.** `Connector.ensureIdentity` calls `Store.EnsureIdentity`
   whenever the bridge touches a ghost through its intent: a message or reaction sender, a room
   member (`CreateRoom` and member events), typing, and **`SetDisplayName`, `SetAvatarURL` and
   `SetExtraProfileMeta`**, which bridgev2's `Ghost.UpdateInfo` calls. The last part matters: any
   connector code path that calls `ghost.UpdateInfo` creates an identity, whether or not a chat
   exists. Identifiers in `com.beeper.bridge.identifiers` (`tel:`, `mailto:`) become keys through
   `people.KeysFromIdentifiers`.
2. **Native email.** `sources/gmail` calls `EnsureIdentity` for every From, To and Cc address of
   every synced message. Every correspondent, newsletters included, is already an identity.
3. **Contact cards.** `sources/gcontacts` (People API connections, 30-minute poll with a sync token)
   and `sources/devicecontacts` (`contacts.device_sync` from Android `ContactsContract`) write one
   identity per card on `gcontacts` / `androidcontacts`, with its phones and emails as keys.

In practice, then, a chat network's identities are the participants of the conversations the
connector synced, plus whatever other ghosts the connector happens to update.

### 1.2 What each network gives today

| Network | Identity native_id | Keys today | Which ghosts get created without a chat |
|---|---|---|---|
| WhatsApp | phone JID or LID | phone (`tel:` identifier, plus the read-only `whatsmeow_lid_map` lookup) | Only ghosts the connector re-syncs on `events.Contact`, `events.PushName` and `events.BusinessName` (`handlewhatsapp.go:169-174` → `syncGhost` → `UpdateInfo`). Contacts from the initial app-state full sync land in whatsmeow's `whatsmeow_contacts` table, but whatsmeow does not emit per-contact events for a full sync by default, so most of the address book never becomes identities **[unverified at runtime]** |
| Telegram | user id | phone when the user shares it with us (`tel:+…`), usernames as `telegram:` identifiers (not keys) | Users the connector meets in updates and chats |
| Messenger | FBID | none (phone and email fields exist in `LSDeleteThenInsertContact`, but `wrapUserInfo` does not put them in identifiers) | Every contact row Meta pushes in LightSpeed tables: `handleParsedTable` calls `syncGhost` → `UpdateInfo` for each `LSDeleteThenInsertContact` and `LSVerifyContactRowExists` (`handlemeta.go:225-237`). These rows mostly describe thread participants; how many non-chat friends Meta includes is **[unverified]** |
| Google Messages | participant id | phone or email of the handle | Participants of synced conversations |
| LinkedIn | member id (`ACoAA…`, 39 chars) | none, by design | Participants of the 10 most recently active conversations synced at login |
| Slack (P1-wip) | `<team>-<user>` | none: `wrapUserInfo` emits only `slack-internal:<id>` (`chatinfo.go:523`) | Members of synced channels and DMs |
| Gmail | address | email | Every correspondent |
| Google Contacts, phone contacts | card id | phones, emails | Every card |

### 1.3 Why Nadja on LinkedIn is invisible

- LinkedIn's chat sync creates conversations for only the 10 most recently active threads, and
  ghosts only for their participants. Nadja, a LinkedIn connection with no recent thread, never
  becomes a ghost, so never an identity.
- mautrix-linkedin has no contact-list API (`ContactListingNetworkAPI` is commented out in
  `client.go:68`), and `most` never calls `SearchUsers` on any network.
- New conversation and hub search search only local persons (`people.Engine.Search`, a substring
  scan of every person summary in Go). With no identity there is nothing to find, and the
  "LinkedIn · new chat" row in the reply-channel dropdown needs an identity on LinkedIn.
- Even if the identity existed, it would carry no keys, so it would join Nadja's WhatsApp person
  only by a name suggestion or a manual merge.

The same gap exists for every network: Telegram contacts we never wrote to, Messenger friends,
Slack colleagues, and WhatsApp address-book entries we never chatted with.

---

## 2. Connector capabilities (verified in the pinned sources)

| Network | `ContactListingNetworkAPI` (`GetContactList`) | `UserSearchingNetworkAPI` (`SearchUsers`) | `IdentifierResolvingNetworkAPI` | What a listed or found user carries |
|---|---|---|---|---|
| WhatsApp | **Yes**, local only: reads `whatsmeow_contacts` from whatsmeow's store, keeps entries with a FirstName or FullName (that is, the phone's address book), no network call (`startchat.go:192-250`) | **Yes**, local only: the same table filtered by push name, full name or number | Yes; `ResolveIdentifier(phone)` does a usync lookup (network). Also `GhostDMCreatingNetworkAPI` | Phone JID or LID, address-book full name and first name, push name, business name, phone (`tel:`). Avatars are not fetched for list results |
| Telegram | **Yes**: `contacts.getContacts` with a hash (one request returns the whole list, or "not modified"); the connector caches it for 10 minutes (`startchat.go:237-275`) | **Yes**: `contacts.search` (the user's contacts first, then global username matches) | Yes: `+phone` (only numbers already in the connector's store), user id, `@username` or `t.me/` link | User id, name, usernames, phone when visible, avatar |
| Messenger (mautrix-meta) | **No.** messagix has an unused `GetContactsTask{Limit}` (task label 452, queue `search_contacts`, `socket/contacts.go:14`) that looks like the web client's contact list fetch; what it returns, and whether it pages, is **[unverified]** | **Yes**: `SearchUserTask` over contacts, non-contacts, pages and groups (two socket tasks per search) | Yes, by FBID | FBID, name, first name, username, avatar; the contact row also has `ContactViewerRelationship` (`FACEBOOK_FRIEND`, `CONTACT_OF_VIEWER`, `SOFT_CONTACT`, `NOT_CONTACT`), phone, email and work fields, which the connector drops |
| Google Messages | **Yes**: `ListContacts` relayed through the paired phone, the whole list in one response, cached 5 minutes (`startchat.go:272-301`) | **No** | Yes, by phone number or email | Participant id, name, phone or email (the phone's own address book) |
| LinkedIn | **No** (commented out) | **Yes**: the messaging typeahead GraphQL query with `types: CONNECTIONS, GROUP_THREADS, PEOPLE, COWORKERS` (`linkedingo/search.go:48`); each result is resolved without a network call | Yes, by member id only; `GhostDMCreatingNetworkAPI` | Member id, first and last name, avatar. Search results do not say whether a person is a connection **[unverified]**: the code reads only `Profile` entities and drops their type mix |
| Slack | **No** | **Yes**: `SearchUsersCacheContext` (Slack's client-side user search) | Yes | Team-scoped user id, real and display name, avatar, time zone; profile email exists in Slack's user object but is not emitted as an identifier **[unverified whether visible for the user's workspaces]** |
| Gmail | n/a (native source) | n/a | n/a | Correspondents are already identities |

bridgev2's `provisionutil.GetContactList` and `provisionutil.SearchUsers` call `Ghost.UpdateInfo`
for each result in the background (`listcontacts.go:90`). Calling them from the core therefore makes
`localmx` create identities and keys with no `localmx` change, which is the cheapest way in. The
connector code itself stays untouched (AGENTS.md).

---

## 3. The proposed model

### 3.1 Two layers

- **Chats** stay as they are: conversations from the connectors' chat sync, with their
  participants.
- **Contacts** are a new layer: the people directory of each account. Its *directory sync* imports
  people as identities without creating any conversation, portal or room. A person found in the
  directory can be searched, merged and messaged; nothing is started until the user taps.

An identity can be reached by either layer, or both. What ties them together is **provenance**:
per account, how `most` knows this identity (see [3.3](#33-provenance)).

### 3.2 Directory sources, per network

| Network | Directory | How `most` reads it | Size (typical) | Paging | Network cost | Ban or ToS risk |
|---|---|---|---|---|---|---|
| WhatsApp | The phone's address book as WhatsApp synced it, plus push names | `GetContactList` through `provisionutil`, or a read-only query of `whatsmeow_contacts` (the same way `people` reads `whatsmeow_lid_map`) | 200–2,000 | none (local table) | **None**: whatsmeow already holds it | None for the listing. `ResolveIdentifier(phone)` is a usync query: never in bulk |
| Telegram | The user's contacts | `GetContactList` | 100–1,000 | none (one call with a hash) | 1 request | Low. FLOOD_WAIT is explicit and the connector surfaces it |
| Messenger | Friends and contacts | Passive: LightSpeed contact rows already arrive. Active: `GetContactsTask` via the connector's messagix client, a native call `most` would add in `networks/messenger.go` **[unverified]**. Safest: the user's Facebook "Download your information" friends export, imported from a file | 300–5,000 | unknown for the task; none for the file | unknown | **High.** Meta checkpoints unusual activity; a contact-list fetch the web client does not normally run at that rate is a signal |
| Google Messages | The phone's contacts | `GetContactList` (relayed through the phone) | same as the phone | none | 1 relayed request, wakes the phone | Low. Redundant with phone contacts when `most` runs on that phone |
| LinkedIn | Connections | No connector API. Options: (a) the messaging typeahead, on demand only; (b) a native Voyager connections request (`relationships/dash/connections`, `start`/`count`, sorted by recently added) made with the login's cookies from `networks/linkedin.go` **[unverified endpoint and parameters]**; (c) the user's LinkedIn data export `Connections.csv` (first name, last name, profile URL, email when the connection shares it, company, position, connected-on date), imported from a file | 500–5,000 (cap 30,000) | (b) offset paging, 10–40 per page **[unverified]** | (b) 1 request per page | **Highest.** The User Agreement forbids scraping and third-party automation, and safety.md currently says `most` reads only what the connector needs. (b) needs a safety.md change; (a) and (c) do not scrape |
| Slack | Workspace members | `users.list` via the connector's Slack client (cursor paging, up to 200 per page; Tier 2, about 20 requests per minute **[unverified for cookie tokens]**), a native call in the future `networks/slack.go`; `SearchUsers` for on-demand | 10–50,000 per workspace | cursor | 1 request per 200 | Low for normal workspaces; large enterprise workspaces get capped (see [3.5](#35-flood-control)) |
| Gmail | Frequent correspondents | Local: the addresses the user has sent mail to, ranked by count and recency, from items already stored. Optional later: People API `otherContacts.list` (scope `contacts.other.readonly`, an incremental grant) **[unverified for the user's OAuth client]** | 200–3,000 | none (local) | **None** | None |
| Google Contacts, phone contacts | Cards | Existing sources, unchanged | 500–3,000 | existing | existing | None |

### 3.3 Provenance

A new table records, per account, why an identity is known:

```
most_identity_source(
  identity_id  INTEGER NOT NULL REFERENCES most_identity(id) ON DELETE CASCADE,
  account_id   TEXT    NOT NULL,
  origin       TEXT    NOT NULL,  -- chat | directory | search | lookup | card | email
  relation     TEXT    NOT NULL DEFAULT '',  -- friend | connection | contact | member |
                                             -- address_book | correspondent | none
  first_seen   INTEGER NOT NULL,
  last_seen    INTEGER NOT NULL,
  sync_gen     INTEGER NOT NULL DEFAULT 0,   -- directory generation that last saw it
  PRIMARY KEY (identity_id, account_id, origin)
)
```

- `chat`: a participant of a conversation of that account (backfilled from
  `most_conversation_identity` joined to the conversation's account).
- `directory`: returned by the account's directory sync, with the network's relation.
- `search`: returned by a live search. Kept, so knowledge accumulates, but ranked low and never
  suggested.
- `lookup`: resolved by an explicit lookup (a typed phone number, a tapped search result, an opened
  profile). Promotes a `search` hit the user cared about.
- `card` and `email`: written by the existing sources, for a uniform query.

The UI turns provenance into plain words: "Chatted on WhatsApp", "In your LinkedIn connections",
"Messenger friend", "In your Telegram contacts", "Member of Acme Slack", "You emailed them 14
times", "Found by search". `person_identity.source` stays what it is: it explains the *link*, while
provenance explains the *identity*.

**Removal.** A full directory pass bumps `sync_gen`; `directory` rows of that account not seen in
the finished pass are deleted. An identity is deleted only when it has no provenance row, no
conversation membership and no item reference. A `search` row with no other provenance expires
after 90 days unless the user used it. Merge-op log entries name identities by
`(network, native_id)`, so a deleted and later re-imported identity re-joins its manual grouping.

### 3.4 Clustering, unchanged at its core

The merge rules in people.md stay; directory identities feed them like any other identity:

1. **Exact keys auto-merge.** Telegram contacts bring phones, WhatsApp address-book entries bring
   phones, Google Messages brings phones and emails, Slack may bring work emails, the LinkedIn
   export brings some emails. This is where directory sync pays off most: a Telegram contact's
   phone links it to WhatsApp and the phone card without any name matching.
2. **Contact cards are glue.** Unchanged.
3. **Unique full name links to a card.** Directory identities are chat-network identities, so the
   current rule already applies to them. One fix is needed first: `addNameKeys` drops the whole
   card match when *any* network has two identities with the name. With thousands of directory
   identities that becomes common, and importing a LinkedIn directory with a second "Peter Novak"
   would silently unlink an existing WhatsApp "Peter Novak" from his card. The rule should drop only
   the ambiguous network's identities, keeping the unique ones linked.
4. **Suggestions** need flood control (next section).
5. **Manual merges and splits win.** Unchanged.

Determinism holds: the grouping is still a function of the identities, cards and ops present.

### 3.5 Flood control

Directory sync can add 10,000+ identities. Rules to keep suggestions, search and lists useful:

- **Engagement tiers**, computed per person on recompute and stored on `most_person`:
  - `engaged`: has a conversation, an email thread, or an item with the user;
  - `card`: has a contact card but no conversation;
  - `directory`: only directory, search or lookup provenance.
- **Suggestions.** Directory identities count as networks (for "different networks" and
  disjointness) but not as "has chat". So:
  - a pair of two `directory` persons is never suggested (like two card-only persons today);
  - a `directory` person is suggested only against an `engaged` or `card` person;
  - against a `directory` person, a one-word name ("Nadja") must match exactly one directory identity
    on that network, otherwise the match is too weak and is dropped;
  - each person shows at most 3 open suggestions, ranked (below).
- **Suggestion ranking** (highest first): full-name equality over word subset; a card on either
  side; the directory relation (`friend`, `connection`, `address_book` over `member` over `search`);
  shared groups on a third network; the same email domain or company (Slack workspace and LinkedIn
  company); the engaged person's recency. The Suggestions screen sorts by this score instead of by
  person id.
- **Hub.** The hub lists threads, so directory-only persons never appear there.
- **New conversation's empty state** lists `engaged` persons by recency, as today. Directory
  persons appear when searched, or in the People directory.
- **Search ranking:** `engaged` > `card` > `directory` (friend or connection) > `directory`
  (member) > `search`, then match quality (prefix of a word over substring), then recency.
- **Large Slack workspaces.** Above 2,000 members, Slack directory sync keeps only members the user
  shares a channel or DM with, plus anyone found by search; the rest is reached through live search.
  The threshold is a preference.

### 3.6 Reachable channels

The reply-channel dropdown, New conversation's contact row and the contact profile all list a
person's channels from one core query (an extension of today's reply-channel request):

- each existing 1:1 conversation ("WhatsApp", or "WhatsApp · +421…" with several accounts);
- each identity on a chat network where the user has a logged-in account that can start chats, and
  no 1:1 exists yet: "LinkedIn · no conversation yet · **Message**", with the provenance underneath
  ("In your LinkedIn connections");
- a disabled row with a reason when it cannot be used ("Not logged in to LinkedIn", "Messenger
  can't start new chats from most").

Per account matters: an identity seen only through account A's directory is offered on account A
first. Starting goes through the existing `chat.start` (`provisionutil.ResolveIdentifier` with
`createChat`, or `CreateChatWithGhost`), only after a tap.

---

## 4. Search across contacts (first-class)

Hub search and New conversation must find every person in every network's directory, even with no
chat. Typing "Nadja" offers "Nadja Ford · LinkedIn · Message" although they never chatted there.

### 4.1 Two tiers

1. **Local search** over persons and identities, always, instantly:
   - Index identity rows in FTS: a new `most_fts` row kind `identity` holding the display name,
     handle words (username, email local part, LinkedIn slug), and the folded form. Person rows stay
     as today. Phone digits match through `most_identity_key` with a `LIKE` on the digits when the
     query has 3+ digits.
   - Replace `people.Engine.Search`'s full scan (which loads every person summary per keystroke)
     with an FTS query that returns person ids, then loads summaries only for the page shown. At
     30,000 identities the scan is too slow on a phone; FTS stays in single-digit milliseconds.
2. **Live lookups**, only while the user types in a search field (hub search or New conversation),
   for accounts whose directory is not fully synced, or when local results are thin:
   - `SearchUsers` on accounts that implement it (Telegram, Messenger, LinkedIn, Slack; WhatsApp's
     is local and free, so it always runs);
   - `ResolveIdentifier` when the query is a complete identifier: an E.164 phone number (WhatsApp,
     Telegram, Google Messages), `@username` or a `t.me/` link (Telegram), an email (Google
     Messages RCS, Slack).
   - Each live request obeys the per-network table in [5.2](#52-rate-limit-table): minimum query
     length, debounce, per-minute cap and daily budget. A request whose query was extended or
     changed before it returned is cancelled. A query that is a prefix of a recent query (within 5
     minutes) is filtered from the cached results instead of asking again.
   - Every result is written as an identity with `search` provenance (through `UpdateInfo`), so the
     next search finds it locally. A tapped result gets `lookup` provenance.
   - When a network's budget is spent or it is backing off, its section shows "Search LinkedIn for
     "Nadja"" as a row; tapping it runs one request outside the per-minute cap (still inside a hard
     daily ceiling).

### 4.2 Results

Grouped, in this order:

1. **Chats**: threads (person, group, standalone) whose title or person matches, as today.
2. **People**: persons matching locally, including directory-only ones. Each row shows the name,
   avatar, network glyphs of the channels it can be reached on, and its strongest provenance line.
   Tapping opens the reachable-channel list (as New conversation does today); a long-press offers
   the contact profile.
3. **More on <network>**: live results per network, de-duplicated against the People section by
   identity (a live result that is already a local identity is shown there, not twice). Each row
   offers **Message** (goes through `chat.start`) and **Add to…** (merge into an existing person,
   opening the Edit screen with the identity checked).
4. **Messages**: full-text item matches, as today.

The core streams sections as they complete: local sections first, live sections as each network
answers, with a small spinner per pending network and a quiet "LinkedIn is rate-limited, try later"
when it backs off.

### 4.3 API

- `search.query { query, scope: hub|new_conversation|merge, live: bool }` returns local sections at
  once and a `search_id`; live results arrive as `search.results { search_id, network, account_id,
  results[], state: done|limited|error }` events.
- `search.cancel { search_id }` when the field changes or closes.
- `search.network { search_id, account_id }` is the explicit "Search LinkedIn for …" tap.
- The Merge contacts and Edit screens use the same request with `scope: merge` (local plus live).

---

## 5. Sync strategy: slow, budgeted and accumulating

The core principle: **slow is fine**. Directory sync trickles in small pages with long pauses, stops
at the first sign of trouble, and never competes with chat sync. Whatever it learns (from chats,
searches, lookups and partial syncs) stays in the local database, so a sync that only got halfway
still made search better.

### 5.1 Modes and cadence

Each chat account gets **Sync contacts: Off / On demand / Weekly** (per account, in Accounts →
the account → Contacts).

- **Off**: no directory requests at all. Chat participants and explicit searches still add
  identities (that is how chat works today).
- **On demand**: no scheduled sync; only triggered refreshes (5.3) and live search.
- **Weekly**: a full pass about every 7 days (with ±12 h jitter, so accounts don't align), plus
  triggered refreshes.

Defaults: **Weekly** for local or near-free directories (WhatsApp, Telegram, Google Messages, Slack,
Gmail correspondents); **On demand** for Messenger and LinkedIn until Matus decides otherwise (see
[Open questions](#9-open-questions)). Native contact sources keep their own cadence (Google Contacts
every 30 minutes with a sync token; phone contacts on change).

A full pass is **resumable**: its cursor and generation are stored after every page, so a pass that
spans days (LinkedIn at 10 pages a day) continues where it stopped across restarts. Removal (3.3)
happens only when a pass finishes.

Where the source can sort by recency (LinkedIn connections by date added, **[unverified]**), the
weekly pass is incremental: it pages from the newest until a whole page is already known, and does a
complete pass (with removal) only every fourth week.

### 5.2 Rate-limit table

Our own limits, deliberately below anything the networks are known to enforce. Network-side limits
are **[unverified]** unless the column says otherwise. "Request" means one network round trip.

| Network | Directory pass: page size | Pause between pages | Max directory requests per day | Triggered refresh: min interval | Live search: min chars / debounce | Live search: per minute / per day | Lookup (`ResolveIdentifier`) per day |
|---|---|---|---|---|---|---|---|
| WhatsApp | whole table (local) | n/a | unlimited (local) | 10 min | 1 / 150 ms (local) | unlimited (local) | 20, at least 10 s apart (usync) |
| Telegram | whole list (hash; "not modified" when unchanged) | n/a | 4 | 6 h | 3 / 500 ms | 10 / 150 | 30 |
| Messenger | 50 per `GetContactsTask` **[unverified]** | 3 min ± 1 min | 10 | 24 h | 3 / 900 ms | 4 / 40 | 20 |
| Google Messages | whole list (relayed by phone) | n/a | 2 | 24 h | — (no search) | — | 20 (phone or email typed in full) |
| LinkedIn | 20 per page **[unverified]** | 90 s ± 30 s | 10 (≈200 connections a day) | 24 h | 3 / 1,000 ms | 3 / 25 | 10 |
| Slack | 200 per `users.list` page | 10 s | 50 per workspace | 6 h | 2 / 400 ms | 10 / 200 | 50 |
| Gmail correspondents | local query | n/a | unlimited (local) | 1 h | local | local | n/a |

Rules that apply to every network:

- **Backoff.** On HTTP 429, Telegram `FLOOD_WAIT_n`, Slack `ratelimited`, a Meta or LinkedIn
  challenge or checkpoint, or any auth error: stop all directory and live-search requests for that
  account. Wait the server's stated time when given, otherwise 1 h, doubling up to 7 days. A
  checkpoint or challenge (Meta, LinkedIn) additionally switches the account's mode to **On demand**
  and shows a one-line notice in the account's health; it is never switched back automatically.
- **Chat first.** A directory request never runs while the account is connecting, backfilling or
  unhealthy, nor within 2 minutes of the account's last outgoing message or connect.
- **One at a time.** At most one directory request in flight per network across all accounts.
- **Human hours** for Meta and LinkedIn: directory pages only between 08:00 and 23:00 device time.
- **Budgets** are counted per account per local day in `most_source_state` and shown in the
  connection doctor ("LinkedIn: 7 of 10 directory requests today, next page at 14:32").

### 5.3 Triggers

User actions may pull a refresh earlier than the weekly schedule. Each trigger is bounded by the
network's triggered-refresh minimum interval and the daily budget, and runs **one page** (or one
whole-list request), not a full pass:

- a search that finds nothing locally for a query of the minimum length → one live search (4.1), and,
  if the account is in Weekly or On demand mode and the last full pass is older than the minimum
  interval, one directory page;
- opening a contact profile of a person with an identity on the network → refresh that identity's
  info (`GetUserInfo` path through `UpdateInfo`), at most once per identity per 7 days;
- opening New conversation → one page for each account whose directory pass is older than the
  minimum interval;
- logging in an account → one first page after the initial chat sync settles (WhatsApp, Telegram,
  Google Messages and Slack only; Messenger and LinkedIn wait for the user's mode choice).

### 5.4 Scheduler

One `dirsync` scheduler in the core, built on the timers the core already has:

- `nextTimerDue` (`api/curated.go`) gains a fourth source, `nextDirectorySyncDue()`: the earliest
  `next_ts` of all accounts that are allowed to run (mode, budget, backoff, human hours). The
  reminder loop and Android's exact alarm (`timers.tick`) therefore wake it, with no new alarm.
- Each due account runs one step: one page (or one whole-list call), writes identities in one
  store transaction, records the cursor, and computes its own next due time from the pause column.
  Pages are tiny, so a wake never runs long; Android Doze can simply delay steps.
- People recompute runs once per page, not once per identity. Imports go through a batch path that
  suppresses the per-identity `people.RefreshName` recompute until the page commits.
- The scheduler state lives in `most_source_state` (5.5), so it survives restarts and is per device.

### 5.5 Storage

`most_source_state(account_id, key, value)` holds, per account:

| key | value |
|---|---|
| `dir/mode` | `off`, `on_demand` or `weekly` |
| `dir/gen` | generation of the pass in progress |
| `dir/cursor` | the source's cursor or offset; empty when no pass is open |
| `dir/pass_started`, `dir/last_full` | timestamps |
| `dir/next_ts` | when the next step may run |
| `dir/backoff_until`, `dir/backoff_s` | backoff state |
| `dir/budget/<yyyy-mm-dd>` | `directory=7,search=12,lookup=1` |
| `dir/count` | identities seen in the last full pass |
| `dir/last_error` | last error text, for the connection doctor |
| `dir/trigger/<kind>` | last time each trigger fired |

Schema additions (a new migration, only new tables, columns and indexes):

- `most_identity_source` (3.3), with an index on `(account_id, origin)`.
- `most_identity` gains `extra TEXT NOT NULL DEFAULT '{}'`: handle, profile URL, company, title,
  relation details, for display and ranking. Keys stay in `most_identity_key`.
- `most_person` gains `tier TEXT NOT NULL DEFAULT 'engaged'` (3.5) and `rank_ts INTEGER`.
- `most_fts` rows of kind `identity` with triggers on `most_identity`, like the person rows.
- A file-import account kind for exports (`linkedinexport`, `fbexport`), stored as contact cards on
  their own contacts networks, so they glue by name and email exactly like Google Contacts.

### 5.6 Scale

A heavy user: 2,000 phone cards, 1,500 WhatsApp, 800 Telegram, 3,000 Messenger, 2,000 LinkedIn,
10,000 Slack (capped), 3,000 email correspondents: about 22,000 identities and a similar number of
persons, plus keys and provenance rows. SQLite handles that size easily. The costs to watch:

- `people.Engine.Recompute` loads every identity, key and op and rebuilds the grouping on each call.
  It must be measured with a synthetic 30,000-identity store on the Pixel before directory sync
  ships; target under 500 ms. If it misses, recompute only the connected components touched by the
  changed identities.
- Suggestions build a word index over all names; the tier rules shrink the candidate pairs, since
  directory-only persons never pair with each other.
- `writePersons` reads all persons and links each run; it should write only changed rows (verify).
- Avatars of directory identities are fetched lazily, when a row is first shown, never during sync.

---

## 6. The UI

### 6.1 People directory

A **People** screen, separate from the chat hub, opened from the hub's overflow menu (next to Merge
contacts and Suggestions) and from New conversation's "Browse all people".

- A search field (the same search as 4, local first, live results in **More on <network>**).
- Filter chips: network, account, source (Chats, Address book, Friends and connections, Workspace,
  Email, Search results), and tier ("People you talk to", "Everyone").
- Each row: avatar, name, network glyphs of reachable channels, the strongest provenance line, and a
  small "2 suggestions" badge when it has open suggestions.
- Sorted by tier, then recency, then name; an A–Z fast scroller in "Everyone".
- Tapping opens the contact profile. Long-press or a checkbox switches into selection: **Merge**
  (writes one `merge` op) or **Message** (starts a group on a network all selected people share,
  the existing group flow).
- A header line per account with a directory: "LinkedIn · 1,240 connections · updated 3 days ago ·
  next page in 2 h", tapping into the account's contact settings.

### 6.2 Contact profile

- Each identity row adds its provenance in plain words, under the link label: "In your LinkedIn
  connections", "Messenger friend", "Member of Acme Slack", "Found by search".
- Identities on networks with no conversation show **Message** ("LinkedIn · no conversation yet").
- A **Refresh** action re-reads the person's identities from their networks (the trigger in 5.3).

### 6.3 Merge contacts and Edit

- Their search uses the unified search with `scope: merge`, so a LinkedIn connection never chatted
  with can be added to a person. A live result added there is first written as an identity, then
  merged.
- Each candidate row shows its provenance, so the user can tell "Nadja (LinkedIn, connection)" from
  "Nadja (LinkedIn, found by search)".

### 6.4 Suggestions

- Sorted by the score in 3.5; each shows its reason, now with the directory evidence: "Similar
  names · LinkedIn connection · both in Acme Slack".

### 6.5 Account settings

Per chat account, a **Contacts** section:

- **Sync contacts:** Off / On demand / Weekly, with a one-line risk note for Messenger and LinkedIn
  ("LinkedIn may restrict accounts that fetch many profiles; most fetches about 200 a day").
- **Import from a file** for LinkedIn (`Connections.csv`) and Messenger (Facebook friends export),
  with the step-by-step instructions to request the export.
- Status: count, last full pass, next step, today's budget use, last error, and **Remove synced
  contacts** (drops `directory` provenance for the account and garbage-collects).

The connection doctor gains a **Contacts** row per account with the same status.

---

## 7. Rollout order and effort

Ordered so the safest, most valuable sources land first. Effort: S = days, M = 1–2 weeks.

1. **Foundations (M).** `most_identity_source` with backfill, person tiers, the per-network
   `addNameKeys` uniqueness fix, batch import with one recompute per page, and the
   30,000-identity recompute benchmark on the Pixel. No network calls.
2. **Unified local search (S–M).** Identity FTS, `search.query` with Chats / People / Messages
   sections, ranking by tier, People rows with reachable channels and **Message** through
   `chat.start`. Hub search and New conversation switch to it.
3. **Free directories (S).** WhatsApp address book (`GetContactList`, local), Gmail correspondents
   (local), provenance lines in the profile. Also the reachable-channel query with "no conversation
   yet · Message".
4. **Scheduler and settings (M).** `dirsync` on `nextTimerDue`, `most_source_state` keys, budgets,
   backoff, the per-account Contacts settings and connection-doctor row.
5. **Cheap remote directories (S).** Telegram contacts (one hashed call), Google Messages contacts
   (skipped on the phone that also feeds phone contacts), Slack members once Slack lands.
6. **Live search (M).** `SearchUsers` and `ResolveIdentifier` with debounce, caps, cancellation,
   prefix caching, "More on <network>" sections, `search` and `lookup` provenance. WhatsApp
   (local), Telegram and Slack first; then Messenger and LinkedIn with their stricter budgets. This
   alone makes "Nadja → LinkedIn · Message" work without any LinkedIn directory sync.
7. **People directory screen and suggestion ranking (M).** 6.1 and 6.4, flood-control rules.
8. **File imports (S).** LinkedIn `Connections.csv` and the Facebook friends export as contact-card
   networks.
9. **Risky active directories, only with explicit approval (M each).** Messenger `GetContactsTask`
   and LinkedIn Voyager connections paging, each first as a read-only spike of a single page on
   Matus's say-so, with its rate limits confirmed before the scheduler may use it.

Docs to change first when this becomes intended behavior: people.md (provenance, tiers, suggestion
rules, the uniqueness fix), contacts.md (directory sync per network, file imports), data-model.md
(tables), views.md (Search, People directory, profile, settings), core-api.md (search and directory
requests and events), safety.md (directory sync rules, budgets, the LinkedIn sentence),
login-and-health.md (Contacts row), roadmap.md (priority).

---

## 8. Risks

| Risk | Mitigation |
|---|---|
| Meta or LinkedIn restricts the account for bulk profile reads | Live search and file imports first; active directory paging only after approval, at tens of requests a day, human hours, stop and drop to On demand on the first challenge |
| WhatsApp usync lookups in bulk look like contact scraping | `ResolveIdentifier(phone)` only for a number the user typed in full, 20 a day |
| Suggestion flood | Tier rules: directory-only persons are suggested only against people the user talks to, never with each other; ranking and a per-person cap |
| A directory import silently breaks existing name links | Fix `addNameKeys` uniqueness per network before importing (3.4) |
| Recompute too slow at 20,000+ identities | Benchmark first; component-scoped recompute if needed; one recompute per page |
| Stale strangers from live search | `search` provenance expires after 90 days unless used; ranked last |
| Privacy: live search sends the typed text to the network | Only in search fields, only to networks the user is logged in to, never for message-text search; can be turned off globally (**Search networks while typing**, on by default) |

---

## 9. Open questions

1. **LinkedIn directory.** safety.md says `most` "reads from LinkedIn only what the connector needs
   for the conversations it syncs". Live typeahead search (used by LinkedIn's own message composer)
   and the `Connections.csv` import fit its spirit; paging the connections endpoint does not.
   *Recommendation:* amend safety.md to allow typeahead search while typing and file import; keep
   connection paging out until a single-page spike is approved.
2. **Messenger directory.** *Recommendation:* rely on the contact rows Meta already pushes, live
   search, and the Facebook export import. Spike `GetContactsTask` once, with approval, before
   deciding on active sync.
3. **Default mode.** *Recommendation:* Weekly for WhatsApp, Telegram, Google Messages, Slack and
   Gmail correspondents; On demand for Messenger and LinkedIn.
4. **Should "daily" exist?** Matus's brief mentioned daily; the later direction is weekly with
   bounded triggers. *Recommendation:* Off / On demand / Weekly only; triggers cover freshness.
5. **Keep live-search strangers?** Accumulating everything means non-connections found by search
   are stored. *Recommendation:* keep them with `search` provenance, hidden from "People you talk
   to", expiring after 90 days unless used.
6. **Large Slack workspaces.** *Recommendation:* sync all members up to 2,000; above that only
   people the user shares a conversation with, plus live search.
7. **Unique-name auto-link for directory identities.** The current rule already auto-links a
   directory identity with a unique matching card. *Recommendation:* keep it (it is what makes a
   LinkedIn connection join the right person), with the per-network uniqueness fix.
8. **Gmail "Other contacts".** *Recommendation:* skip `otherContacts.list` for now; the local
   sent-to correspondents give the same signal with no new scope.
9. **Live search in hub search too, or only New conversation?** *Recommendation:* both, as Matus
   asked, but in hub search only after the local results show fewer than 3 People matches, to save
   budget.
10. **Priority.** Directory sync is not in the P1 list. *Recommendation:* treat steps 1–3 and 6
    (foundations, local search, free directories, live search) as P1 additions to "Person grouping"
    and "New conversation"; the rest P2.
