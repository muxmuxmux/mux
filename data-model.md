# Data model

The store is person-centric: person → identities → conversations → items → activities. One SQLite
database per device holds it, and it is the same on Android and macOS. How identities become persons
is in [people.md](people.md); how items become activities is in [dedup.md](dedup.md); the views over
this model are in [views.md](views.md).

```
                ┌──────────────┐
                │   person     │  user-facing contact ("Nadja")
                └──────┬───────┘
                       │ 1..n
                ┌──────▼───────┐
                │   identity   │  one handle on one network (WA JID, email address, Zoom user…)
                └──────┬───────┘
                       │ participates in
┌──────────┐    ┌──────▼───────┐     ┌────────────┐
│ account  │───►│ conversation │◄────│ item       │  message | email | event | meeting | call
└──────────┘    └──────────────┘     └─────┬──────┘
                                           │ n..1
                                     ┌─────▼──────┐
                                     │ activity   │  dedup cluster: event + zoom + invite email
                                     └────────────┘
```

## Account

An account is one login.

- Its `kind` is one of `chat`, `email`, `contacts`, `calendar`, `meetings`, `code`, `calls`,
  `files` or `tracking`.
- Its `network` is one of the bridge networks (`whatsapp`, `messenger`, `telegram`, …), `gmail`,
  `outlook`, `imap`, `pop3`, `androidcontacts`, `androidcalendar`, `maccalendar`, `gcal`, `zoom`,
  `imessage`, `github`, `androidcalllog`, `quickshare` or `tracking` (see [tracking.md](tracking.md)).
- A phone calendar account (`androidcalendar`) is one account the phone syncs calendars for (see
  [calendar-meetings.md](calendar-meetings.md#phone-calendar-on-android-p1)).
- For a bridge network, an account maps 1:1 to a bridgev2 `UserLogin`.
- Gmail accounts log in with app passwords; there is no Google OAuth grant. Outlook accounts log in
  with OAuth through the user's own Entra app registration (see [email.md](email.md)).

## Identity

An identity is one handle on one network, keyed by `(network, native_id)`, with a display name and
an avatar.

Each identity can yield normalized keys, stored as `identity_key(identity_id, type, value)` where
`type` is `phone` or `email`:

| Network | native_id | Normalized keys it can yield |
|---|---|---|
| WhatsApp | JID / LID | phone (E.164) when known |
| Signal / Telegram | UUID / user id | phone if shared |
| iMessage / SMS / RCS | handle | phone **or** email |
| Messenger / Instagram / Discord / LinkedIn / Slack / X | user id | usually none (Slack: none at the pinned connector, see [people.md](people.md)) |
| Email | address | email |
| Google Calendar attendee | email | email |
| Zoom participant / host | email or Zoom user id | email |
| GitHub | lowercased login | `github` (the login), and email when the profile shows a public one |

- Phone keys are normalized to E.164.
- Email keys are lowercased. For Gmail addresses, dots and `+tags` are folded when matching; the
  stored address itself is never rewritten.

### Contact cards

A contact card is an identity on a contacts network: `androidcontacts` (P1) or
`maccontacts` (P2).

- Its `native_id` is `<account_id>/<card id>`, for example the People API `resourceName`.
- Its display name and avatar are the card's name and photo.
- Its identity keys are the card's phones (E.164) and emails.
- A card is never a participant in a conversation.
- Codes saved from [Connect](views.md#connect) are cards on the contacts network `qrcontacts` (see
  [people.md](people.md#connect-codes)).
- Provider file imports are directory identities scoped to the owner of the export. They keep
  dates and profile fields on the imported identity, with the import as their source (see
  [Data exports](data-exports.md)). A LinkedIn import stores receipts under its exact account.
  A receipt can record an opaque digest of a verified provider archive identity, and it also
  records a digest of the exact supported CSV contents. It is written with the successful
  import, so a ready archive whose provider receipt exists can be skipped before downloading
  and a repeated file with identical supported contents can be skipped on import. Forgetting
  the import or removing the account clears its receipts.

### Rosters

Group membership an account reads from its network (see [directory.md](directory.md#rosters)),
whether or not the group has a chat in `mux`, with when it was seen. It never holds message text.

- `roster_group(id, account_id, native_id, kind, title, size, complete, first_seen, last_seen,
  left_at, conversation_id)`: one group, channel or space of one account. `native_id` is the
  network's group ID; `conversation_id` is the group's chat in `mux` when it has one, so a group
  with a chat is linked once, through its chat. `size` is the
  network's member count; `complete` says the members below are all of them. `left_at` is set when a
  roster read that lists every group of the account no longer lists the group. A group known only
  from history has no title and counts as left at its last message until a roster read lists it;
  the graph calls it "A group".
- `roster_member(group_id, identity_id, first_seen, last_seen, left_at, messages, first_ts,
  last_ts)`: one member, seen in roster reads (`first_seen`, `last_seen`, `left_at` when a complete
  read no longer lists them) and, from history, their message count and first and last message time.
- `roster_title(group_id, title, first_seen, last_seen)`: the group's names over time.

### Email correspondents

What the history pass (see [directory.md](directory.md#history-pass)) records from email headers,
never a body or a subject:

- `mail_correspondent(account_id, identity_id, received, sent, first_ts, last_ts)`: one address the
  account exchanged mail with: how many messages they sent the user, how many the user sent them
  (To or Cc), and the first and last message time.
- `mail_pair(account_id, a, b, messages, first_ts, last_ts)`: two addresses other than the user's
  that were both on one message (From, To or Cc, at most 20 addresses), with `a < b`.
- Each message is counted once, by its Message-ID, across folders and across the newest messages
  normal sync also stores; bulk mail is counted for no one.
- `mail_seen(account_id, hash)`: the account's compact seen set, a 64-bit hash of each counted
  message's Message-ID (of its From, To, Cc and Date when it has none), so a message in two folders
  or read again after a `UIDVALIDITY` change counts once. It holds no address or header text.
- Bulk mail is a message with a `List-Unsubscribe` or `List-Id` header, or `Precedence` `bulk`,
  `list` or `junk`.
- Every correspondent identity also gets `email` provenance with the relation `correspondent` from
  its account (see [Identity sources](#identity-sources)). Co-recipients get an identity for their
  address and no provenance.
- A calendar account's rows count device calendar events instead (see
  [directory.md](directory.md#history-pass)): `mail_correspondent` is an attendee the user met,
  with `sent` the events the user organized and `received` the others; `mail_pair` is two other
  attendees of one event; `mail_seen` holds a hash of each counted instance (its event ID and
  start). The first and last times are event starts. These rows add no provenance.

### Identity sources

`identity_source(identity_id, account_id, origin, relation, first_seen, last_seen, sync_gen, uses)`
records how each account knows an identity (see [directory.md](directory.md#provenance)):

- `origin` is `chat`, `directory`, `roster`, `email`, `search`, `lookup` or `card`; one row per identity,
  account and origin.
- `relation` is the directory's relation (`address_book`, `contact`, `friend`, `connection`,
  `member`, `correspondent`, `photo`), empty for other origins.
- `sync_gen` is the directory pass that last saw the row; `uses` counts the user's taps, merges and
  messages that kept a `search` row alive.
- An identity also keeps `extra`, a JSON object with its handle, profile URL, company and title, for
  display and search. A contact card's `extra.raw_phones` lists its numbers that are not E.164, as
  written; they are shown with the card's phones but are not keys. Its `extra.phone_country_hint`
  maps each phone key read in a hinted country to the hint (`address` or `identity`, see
  [contacts.md](contacts.md#phone-contacts-on-android-p1)).

### Provider records and evidence

The Store keeps a provider stream per account and collection. A stream identifies the provider's
record schema version, what the last committed batch covered, the committed cursor when the
provider supplies one, and a monotonic revision. Provider records use source-native keys within
the stream and refer to existing identities or archive rows. Typed facts hold values from that
record, using the same predicate and value types across providers. A provider record supplies
evidence for a fact. Sharing an email value, belonging to the same person and having permission to
send are separate. Existing identity keys, merge decisions and send routes keep their meaning.

A batch commits its records, facts, revision and any cursor in one Store transaction. A complete
collection replaces the previous snapshot. Partial or incremental input updates only the records
and fields it covers. A previously captured field retains the revision that observed it if a
partial update leaves it out. A missing collection leaves its previous revision and evidence in
place. An identical
LinkedIn archive receipt does not advance a revision. Forgetting an import removes its streams and
facts while leaving independent conversations intact.

LinkedIn archive connections, messages and invitations are the first streams. Connection evidence
uses names, profile URLs, connection dates and the email, company and title when present. Archive
history retains its existing bodies and participant records. Its evidence points back to those rows
by position within the committed section, since the export supplies no stable per-message or
per-invitation ID. Invitations remain historical evidence. Existing imports are backfilled from
their saved rows with legacy coverage, because their fetch and parser version are unknown. A
diagnostic read can compare captured records and distinct
grouped people within the selected account and profile. Graph and inbox views still read their
existing projections while this path is verified. Provider records belong to the Store and remain
available when optional Graph enrichment is paused or deleted.

Steam contributes a complete friend roster and an independently complete incoming-request list.
Its account-scoped roster records retain provider-supplied names and avatar references across
incomplete persona updates. These records follow the lifetime of their directory membership.

The shared account-people read derives membership from persisted chat, directory, card and
email provenance. It maps file-import evidence to the exact archive owner. It excludes the
user's own identities and search-only or lookup-only entries. It applies the profile and
account or network filter before counting or paging. A person linked to several identities
counts once per account and once across all selected accounts. The diagnostic result includes
the exact source rows for each returned person so Graph and Search membership can be compared
without changing their presentation rules.

The Go `knowledge` boundary defines provider batches, revision and coverage states, scoped read
requests and returned records. Callers use the typed reader and the existing provider capture
methods. The Store owns the SQLite tables, transactions and migrations. An adapter reports source
records and coverage through that boundary, and never opens the Graph or Store database. Identity
decisions continue to use People operations, so changes to identity tables stay inside the core.

## Person

A person is a user-facing contact. Identities belong to persons through
`person_identity(person_id, identity_id, source, confidence)`, where `source` is `auto`,
`contacts` or `manual`.

Groups are not persons. A group conversation lists its participant identities instead.

- The manual grouping log is `merge_op(op_id, ts, kind, args)`; [people.md](people.md) defines its
  kinds and arguments.
- The person holding the user's own identities is marked `is_self` (see [people.md](people.md)).
  The identities the user marked as their own, and the candidates they dismissed, are user-curated
  state in `self_identity(network, native_id, state, ts)` (see
  [people.md](people.md#marking-yourself)). The email items whose direction comes only from such a
  mark are listed in `self_mail(item_native_id)`, so unmarking restores exactly those.
- Each person stores its `tier` (`engaged`, `card` or `directory`, see
  [people.md](people.md#tiers-and-directory-identities)), recomputed with the grouping.

### Person marks

Hide and Block in mux (see [people.md](people.md#hiding-blocking-and-forgetting)) are user-curated
state keyed by identity, so they follow merges and splits and can later sync:

- `person_mark(network, native_id, mark, ts)`, one row per identity and mark, where `mark` is
  `hidden` or `blocked`. A person carries a mark while any of its identities does. Undoing deletes
  the rows of every identity of the person.
- `forgotten_identity(network, native_id, ts)`: identities the user forgot. Live search leaves them
  out and stores nothing for them. An explicit lookup, a chat or a message that stores the identity
  again deletes the row.
- `person_action(id, ts, kind, network, account_id, identities, detail)`: the person's action
  history: every Hide, Unhide, Block in mux, Unblock, Forget and network-side action, with the
  identities it named as JSON and a short result. Forget keeps its row, with the counts removed and
  kept and no names. The contact profile's **All activity** lists a person's entries.

## Conversation

A conversation is a container for items, always within one account. It is one of:

- a chat room, 1:1 or group
- an email thread: one Gmail `X-GM-THRID`, or for Outlook and generic IMAP, one `References` chain
- a calendar event series: one single or recurring event, whose instances are its items
- a Zoom account's meeting list
- a GitHub issue, pull request or discussion, or a repository's events (see [github.md](github.md))
- a tracked delivery, flight or booking (see [tracking.md](tracking.md))

Each conversation has `account_id`, `native_id`, `kind` (`dm`, `group`, `email_thread`, `event`,
`meetings` or `thread`), title, avatar, `last_activity_ts`, unread count, and mute, archive and pin flags.
The pin flag is the network's own pinned or favourite mark; hub pins are stored separately (see
[Pins](#pins)). The archive flag is the network's own state (a Gmail thread out of the Inbox, a
chat the network removed); the user's archive in `mux` is stored separately (see
[Archive, reminders and labels](#archive-reminders-and-labels)).

For a bridge network, a conversation maps 1:1 to a bridgev2 portal. `localmx` creates it when the
connector calls `CreateRoom`. A verified story feed is a private container of kind `story_feed`.
The exact portal and source event IDs preserve deduplication and optional explicit receipts.
Story feeds are outside chat lists, search, activity, normal unread state and notifications.
A person's story follows the current canonical membership of the sender identity. Local views
are keyed by the story's source key and expire with the story.

`profile_about` holds the latest provider-supplied About for a known identity and receiving
account, including the timestamp of a cleared value. It is separate from story content and
follows the matching identity when people are merged or split.

`request_chat(conversation_id)` lists the chat conversations that are pending message requests
(see [requests.md](requests.md)). `localmx` keeps it equal to the message-request flag of each
portal's `m.bridge` state, which bridgev2 updates whenever the connector reports a change; the v11
upgrade fills it from the stored `m.bridge` state.

`request(id, account_id, kind, native_id, name, handle, avatar, context, url, ts, notified)` holds
the requests that are not chats, as last read from their network: `kind` is `friend` (Discord),
`chat` (Reddit), `repo_invite` or `org_invite` (GitHub). `native_id` is the network's key (user ID,
room ID, invitation ID or organization), unique per account and kind; a read replaces the account's
rows of that kind. `notified` is set once the request was announced (or seeded on the first read).

## Item

An item is one thing that happened. Items are polymorphic by `kind`:

| kind | Source | Key fields |
|---|---|---|
| `message` | bridges, iMessage | the Matrix event content (JSON) as emitted by bridgev2 |
| `email` | Gmail / Outlook / IMAP / POP3 | Message-ID, X-GM-MSGID, from/to/cc identities, subject, stripped text, `blob_ref` to the raw MIME |
| `event` | phone calendar, Google Calendar | one instance: iCalUID, recurringEventId + originalStartTime, start/end/tz, attendees + RSVP, location, description, conferenceData |
| `meeting` | Zoom | meeting id, occurrence id/start, topic, join_url, host, start/duration |
| `call` | bridges (WhatsApp/Messenger/Telegram call notices), the phone's call log ([phone.md](phone.md)) | the call's state and type; phone calls add direction, duration, SIM and the number |
| `pending` | WhatsApp (a message not decrypted yet) | the placeholder's Matrix content; silent until the real message replaces it and turns it into a `message` (see [chat-networks.md](chat-networks.md#whatsapp-messages-waiting-for-decryption)) |
| `github` | GitHub | type (`opening`, `comment`, `review`, `review_comment`, and for a repository's events `ci_failed`, `security_alert`, `release`), GitHub id and node id, markdown body, author login, `html_url`, review state, path and line, reaction counts and the user's own reactions |
| `tracking` | Tracking ([tracking.md](tracking.md)) | what it is (`source`: `email`, `sms`, `service` or `reminder`), the source item's ID, native ID, conversation and network, sender name, subject, whether it was authenticated, `markup` or `rules`, the stage or change it brought, and a service checkpoint's time, text and place |

- Edits, reactions and redactions of a message are separate item rows linked to it by `relates_to`.
  One that the network rejected keeps `send_status = failed` and is not applied.
- Confirmed message redactions clear canonical text, media references and derived text. On a
  supported explicit deletion, the local kept content lives in a private table linked to the deleted
  item. Only the conversation's explicit reveal can read it. Hub previews, search, notifications,
  exports, ordinary media listings and sharing use the canonical item. Removing the item also
  removes its kept content.
- A live location's newest point is one row of relation type `live` per live location (native ID
  `most.live:<target>`), replaced by each update, so earlier points are not kept (see
  [location-sharing.md](location-sharing.md#telegram-updates)).
- A reply keeps its target in the Matrix content (`m.relates_to.m.in_reply_to`); the channel view
  reads the target's sender and summary from the store when it lists the reply.
- The user's own messages carry a `send_status`: `pending`, `retrying`, `failed`, `sent`,
  `delivered` or `read`. Status only moves forward from `sent`: a late "sent" never undoes
  `delivered` or `read`.
- Every item has the common columns `id`, `account_id`, `conversation_id`, `kind`,
  `sender_identity_id`, `ts`, `summary`, `activity_id` (nullable), `payload` (JSON) and `blob_ref`.
- `blob_ref` names a file in the blob store, except for Quick Share arrivals (see
  [nearby-share.md](nearby-share.md)), whose `blob_ref` is the file's Android content URI
  (`content://…`): the file stays where Quick Share saved it and is never copied.
- `ts` is the send or receive time. For events and meetings, `ts` is the **start time**, so they sort
  into the timeline where they happen. An event conversation's `last_activity_ts` is the surface
  time of its latest surfaced instance, or 0 while none has surfaced (see
  [calendar-meetings.md](calendar-meetings.md#surfacing)).
- `summary` is the one-line text shown in list rows.

### Participants

Participant links are stored in `item_identity(item_id, identity_id, role)`, where `role` is one of
`from`, `to`, `cc`, `bcc`, `attendee`, `host` or `participant`. This table makes "everything with
one person" a single indexed query.

## Activity

An activity is a cluster of items that are the same real-world thing, such as a calendar event, its
Zoom meeting and the invitation email. Its match keys are stored in
`activity_key(activity_id, type, value)`. [dedup.md](dedup.md) defines the keys and rules.

## Thread classification

Every conversation and every activity stores `thread_kind` (`person`, `group`, `marketplace` or
`standalone`) and, for person threads, `thread_person_id`. [views.md](views.md) defines how they are
computed; `marketplace` applies only to Messenger Marketplace chats.

A group conversation that belongs to a merged group (see [views.md](views.md#merged-groups)) also
stores `thread_group_id`: the local ID of the merged group's anchor, its member with the lowest
row ID. It is NULL for every other conversation. Like `thread_kind`, it is derived: replaying the
`group_merge` and `group_split` ops of the merge-op log (see [people.md](people.md#group-merging))
recomputes it, so it is never synced.

## Default send channel

A person's default send channel (see [views.md](views.md#reply-channel)) is a preference in
`most_pref`, scope `person:<network>/<native_id>` (the same stable anchor form as a person pin, so it
survives merges and splits and can sync), key `default_channel`. Its value names the channel without
local row IDs: a 1:1 conversation by its native ID, or an email address with its sending account.
When the anchor's person holds several such preferences after a merge, the most recently set wins.

## Chosen photo

A person's chosen photo (see [people.md](people.md#person-name-and-picture)) is a preference in
`most_pref`, scope `person:<network>/<native_id>` like the default send channel, key `photo`. A
group thread's is under scope `conv:<native_id>` of one of its conversations, key `photo`. The
value is JSON with no local row IDs: `{"identity":"<network>/<native_id>"}` names an identity's
picture (`{"conversation":"<native_id>"}` a conversation's, for a group), `{"blob":"<mxc uri>"}`
a photo of the user's own in the local blob store, and `{"logo":"bimi"}`, `{"logo":"favicon"}` or
`{"logo":"initials"}` a person's sender logo or initials (see
[sender-logos.md](sender-logos.md#picture-priority)). For a group, `{"members":true}` chooses the current
members’ collage. No value means Automatic. The people engine applies a person's choice when it
computes `person.avatar`. The hub applies a group's choice.

## Local group name

A group's chosen name is a preference in `most_pref`, scope `conv:<native_id>` of the anchor
conversation, key `group_name`. An absent preference uses the automatic title. The original
conversation title remains available for network updates and in the original channel of a linked
group.

## Pins

Hub pins (see [views.md](views.md)) are stored in `pin(thread_key, pinned, position, updated_ts)`,
one row per thread the user ever pinned.

- `thread_key` names the thread without local row IDs, so it means the same on every device:
  - `conv:<native_id>` for a group or standalone thread, the conversation's native ID; for a
    merged group, the anchor conversation's;
  - `person:<network>/<native_id>` for a person thread, one of the person's identities (the
    anchor). The pin follows the person that holds the anchor identity.
- `position` orders the pinned rows, lowest first.
- Unpinning keeps the row with `pinned = 0`, so a later sync can resolve conflicts
  last-writer-wins per `thread_key` by `updated_ts`.
- When a split moves a pin's anchor identity off the person, the pin is re-anchored to an identity
  that stayed.

## Drafts

Composer drafts (see [views.md](views.md#drafts)) are stored in `draft(thread_key, text,
updated_ts)`, one row per draft.

- `thread_key` uses the pin keys (see [Pins](#pins)): `conv:<native_id>` for a channel view's
  draft, which is also a group or standalone thread's, and `person:<network>/<native_id>` for a
  person view's.
- An empty draft deletes its row.

## Archive, reminders and labels

These are user-curated state keyed by the same stable thread keys as pins, so they can later sync
between devices (see [sync.md](sync.md)). A key names a whole thread: archiving or labelling a
person thread covers all of the person's 1:1 channels.

- `archive(thread_key, archived, archived_ts, updated_ts)`: a thread is archived while `archived =
  1` and it has no activity after `archived_ts`. A newer message unarchives it with no write, and
  unarchiving keeps the row with `archived = 0`. This is separate from the conversation's own
  archive flag, which holds what the network reports (see [Conversation](#conversation)).
- `reminder(thread_key, due_ts, notify, archive, created_ts, fired_ts)`: one per thread, a snooze
  (see [views.md](views.md#reminders-and-snooze)). New snoozes have `notify = 1` and `archive = 1`:
  they notify and hide the thread until they fire. `archive = 0` rows come from the earlier Remind
  me without archiving and still fire; the v10 upgrade turned the old notification-less snoozes
  (`notify = 0`) into `notify = 1`.
  `fired_ts` is NULL until it fires; a fired row stays, so the hub keeps the row at the top, until
  the user opens the thread or clears it.
- `label(id, name, color, created_ts, updated_ts)` and `label_thread(label_id, thread_key,
  added_ts)`: user labels (see [views.md](views.md#labels)) and the threads that carry them.
  Deleting a label deletes its `label_thread` rows.
## Sender logos

The sender-logo state of [sender-logos.md](sender-logos.md) is a local cache, never synced:

- `sender_auth(address, domain, org_domain, result, ts)`: the latest Gmail DMARC verdict per sender
  address (lowercased), by message date. `result` is `pass` (DMARC passed and `header.from` is the
  `From` domain or a registrable parent of it), `fail`, or another verdict (`none`, `unaligned`, …).
- `domain_auth(org_domain, result, ts, last_fail_ts)`: the latest verdict per organisational domain,
  and the time of its latest DMARC fail.
- `sender_bulk(address, bulk, ts)`: whether the latest message with a Gmail verdict per sender
  address (lowercased), by message date, was bulk mail (`1`) or not (`0`) (see
  [sender-logos.md](sender-logos.md#automated-senders)).
- `sender_logo(org_domain, kind, status, blob, verified, detail, checked_ts)`: one row per domain and
  kind (`bimi` or `favicon`). `status` is `ok`, `none` (no record, no icon) or `invalid` (a check
  failed; `detail` says which); `blob` is the PNG's mxc URI in the blob store when `ok`; `verified`
  marks a VMC. `checked_ts` drives the daily cache.
- Global preferences (see [Preferences](#preferences)): `logos.bimi` (`0` turns BIMI off; absent
  means on) and `logos.favicon` (`0` turns website icons off; absent or an earlier `1` means on).

## Email signatures

Derived data per sender address (email.md "Signatures"), deleted when Email signatures is turned
off, and the user's decisions, which are kept:

| Table | Holds |
|---|---|
| `most_signature_sender(address, name, messages, signed, confidence, last_ts)` | Emails read and emails with a signature kept, the best signature confidence |
| `most_signature_print(address, fingerprint, count, confidence, last_ts)` | Each signature fingerprint and how many emails had it |
| `most_signature_line(address, hash, count, last_ts)` | Hashes of the lines that ended the sender's emails and how many emails ended with each, at most 200 per sender |
| `most_signature_field(address, type, value, label, hash, base, count, first_ts, last_ts)` | Each field read, its one-signature confidence and how many emails' signatures held it |
| `most_signature_decision(address, type, value, state, ts)` | User-curated: `accepted` (Link, Correct) or `rejected` (Not right) |

The `emailsig` identities (people.md "Email signatures") are ordinary identities, rebuilt from these
tables. Reading progress is in `most_meta` (`signatures/live`, `signatures/back`).

## Unsubscribed senders

Unsubscribing (see [email.md](email.md#unsubscribe)) is user-curated state, keyed by the sender's
lowercased address so it can later sync between devices:

- `unsubscribe(address, account_id, method, ts, muted)`: one row per sender the user unsubscribed
  from. `account_id` is the account that received the email; `method` is `one_click`, `mailto` or
  `browser` (the way used, see [email.md](email.md#the-ways-in-order)); `ts` is when; `muted = 1`
  while the sender's new emails do not notify. Unsubscribing again replaces the row and keeps
  `muted` unless the user checks Mute.
- No unsubscribe URI or address is stored: they are read from the cached email when needed.

## Tracking

Tracking (see [tracking.md](tracking.md)) keeps what it derived in three tables, all removable by
deleting the Tracking account:

- `tracking(id, conversation_id, kind, status, start_ts, end_ts, done_ts, card, archived_ts,
  service, service_ref, next_poll_ts, poll_error, created_ts, updated_ts)`: one row per tracked
  parcel, flight or booking, with its conversation (unique). `kind` is `delivery`, `flight`,
  `lodging`, `car`, `train`, `bus`, `event` or `restaurant`; `status` the stage or flight status;
  `start_ts` and `end_ts` the departure and arrival, stay or expected window; `done_ts` when it was
  delivered or landed; `card` the folded status card as JSON; `archived_ts` when it was archived
  automatically (0 until then). `service` and `service_ref` name its registration with a live
  service; `next_poll_ts` is its next poll.
- `tracking_key(tracking_id, type, value)`: its match keys (`tn`, `order`, `flight`, `res`, `pnr`),
  unique per type, value and row.
- `tracking_source(tracking_id, item_native_id, ts, authenticated, method, finding)`: each email,
  text or service checkpoint that said something about it, with the finding as JSON. The card is
  the fold of the authenticated rows in time order, so it can always be rebuilt.

`tracking_folded(conversation_id)` lists the email threads and text chats folded into tracking
chats in the hub. `tracking_trip(conversation_id, trip_conversation_id)` records which item chats each trip's own
conversation gathers; the hub lists the trip in their place, and the trip's preview is its items'
newest. It is derived and rebuilt after every change.

An email item's payload keeps `auth`, the result of the topmost `Authentication-Results` header
(`dmarc` and `domain`), when it is fetched. The source's own state (backfill version, scan cursor,
results, the services' monthly usage and backoff) is in `most_source_state` under the account
`tracking:device`; its settings are preferences of scope `tracking`.

## Google Photos

The photo index of [google-photos.md](google-photos.md#the-photo-index):

- `gphotos_photo(id, photo_key, title, taken_ts, size, media_path, city, region, country, lat1,
  lon1, local_id, local_uri, updated_ts)`: one row per photo. `photo_key` is the folded title and
  the taken time in seconds; `media_path` is the media entry the sidecar names, for its size; `lat1` and `lon1` are the location rounded to 0.1°, null without one;
  `local_id` and `local_uri` are the matched MediaStore image, empty when none.
- `gphotos_tag(photo_id, name_key)`: the names tagged in a photo; `name_key` is the `gphotos`
  identity's native ID.
- `gphotos_media(path, size)`: the media entries seen in any part (folder and file name), to give a
  photo its size when its sidecar was in another part.
- `gphotos_part(id, name, size, origin, export_id, part_index, state, bytes, sidecars, photos,
  error, attempts, updated_ts, done_ts)`: each archive part's progress, one per name and size;
  `origin` is `download`, `folder` or `file`, and a downloaded part keeps its export's ID and its
  index among the export's links.

## The phone's own photos

The index of [google-photos.md](google-photos.md#the-phones-own-photos):

- `device_photo(id, media_id, uri, taken_ts, mime, folder, city, region, country, lat2, lon2,
  scanned_ts)`: one row per MediaStore item (`media_id` is `i<id>` for a picture, `v<id>` for a
  video). `lat2` and `lon2` are the EXIF location rounded to 0.01°, null without one.
- `device_photo_geo_read(photo_id)`: the phone photos whose location was read with
  `ACCESS_MEDIA_LOCATION` granted; the others are read again once it is.
- `device_photo_person(photo_id, network, native_id, state, decided_ts)`: the user's Accept
  (`accepted`) or Not right (`dismissed`) for a phone photo and a person, by one of the person's
  identities.

## One-time codes

[One-time code](views.md#one-time-codes) state is user-curated and local, in two tables:

- `otp_rule(id, kind, value, label, created_ts)`: the user's **Not a code** rules, unique per kind
  and value. `kind` is `sender` (a lowercased email address or sender ID), `domain` (a lowercased
  registrable domain), `subject` (a normalised subject start: folded, lower case, without
  `Re:`/`Fwd:`, cut before the first `:`, `@`, `-` separator or digit) or `chat` (a conversation's
  native ID). `label` is what the settings list shows (the chat's title).
- `otp_detection(id, item_id, conversation_id, network, sender, sender_name, subject, masked, why,
  score, ts)`: the last 20 codes offered, for Settings → Notifications → One-time codes. `masked` is the code with
  all but its last two characters hidden; the code itself is never stored here. Older rows are
  deleted as new ones arrive.

## Item texts

Text the device derives from an item, for voice-note transcription and translation (see
[views.md](views.md#voice-notes-and-translation)), is stored in
`item_text(item_native_id, kind, lang, source_lang, text, engine, updated_ts)`, one row per item and
kind.

- `kind` is one of:
  - `transcript`: a voice note's transcript; `lang` is the language it was heard in;
  - `translation`: a received message (or its transcript) translated; `lang` is the target and
    `source_lang` the detected source language;
  - `original`: the user's own text before translate-and-send; `lang` is its language and
    `source_lang` is empty. The item itself holds the translation that was sent.
  - `transliteration`: the Cyrillic text a Mongolian message written in Latin letters was read as
    before it was translated; `lang` is `mn`.
- `engine` names the engine and model that produced it, for example `whisper/ggml-small-q5_1` or
  `mlkit`.
- Rows are keyed by the item's native ID, not its local row ID, so they mean the same on every
  device. A new transcript or translation of the same kind replaces the old one.
- These rows are local caches of on-device work, except `original`, which only this device has.
  They are never sent to a network or a cloud service.

## Preferences

Small user settings are stored in `pref(scope, key, value, updated_ts)`.

- `scope` is empty for a global setting, or `conv:<native_id>` for a per-conversation one.
- Global keys: `transcribe.auto` (`1` or `0`), `transcribe.model` (the installed speech model),
  `talk.voice` (Talk mode's voice: `mux:kristin`, `mux:john`, `system`, a system voice's name, or
  unset for Kristin once the mux voices are downloaded and the system voice before; see
  [talk-mode.md](talk-mode.md#talk-settings)),
  `translate.target` (the translation language, a BCP-47 code), `logos.bimi` and `logos.favicon`
(see [Sender logos](#sender-logos)), `hub.rail_open` (`1` while the
  channel rail is left open), `hub.rail_labels` (`1` while the open rail is at its labels stage), `hub.channel` (the selected rail channel: `group:<group>`,
  `net:<network>`, `acct:<account id>`, `trk:<tracking type>`, `kind:<thread kind>`, a top entry's
  key such as `archived`, or `label:<label id>`; absent for Inbox), `hub.rail_layout` (the rail's
  order, hidden entries and grouping overrides, as JSON: `order`, the top entries', group headers',
  ungrouped networks' and labels' keys in the user's order; `members`, each group's members' keys
  in order; `hidden`, the hidden keys; `grouping`, group keys with a Group or Ungroup override.
  The optional `pageOrder` records the unified order of sidebar page keys. A layout without it
  retains the relative order of each old section. The `homePages` list keeps the keys placed above
  the Home divider. When absent it defaults to Inbox and Calendar. An explicit empty list keeps
  Home empty in the saved layout. Hidden or unavailable pages keep their saved placements.
  Groups with no stored override use Automatic. The Developer header retains `group:github`. See
  [views.md](views.md#channel-rail)), `hub.rail_expanded` (the keys of the rail's expanded groups,
  `group:<group>`, separated by commas; absent when every group is folded),
  `hub.pin_preferences` (the device's pin layout, shortcut order and visibility, and strip avatar
  size), `hub.pinned_chats_in_inbox` (`1` to also show Avatar strip pins in Inbox activity order;
  absent by default), `profile.active` (the active
  profile's ID, or `everything`; absent for Global), `notify.quiet` (quiet hours, see
  [Profiles](#profiles)) and `device.zone` (the last time zone the app reported, an IANA name).
- Per-conversation keys: `translate.incoming` (`1` while Always translate incoming is on),
  `translate.incoming_from` (the incoming source language; absent means Detect; an older
  `mn-Latn` value is read as `mn` and rewritten), `translate.incoming_to` (the incoming target; absent means the
  translation language),
  `translate.send` (the target language while Always for this conversation is on),
  `translate.contact_auto_target` (marks a matching outgoing target as adopted from contact
  inference), and
  `translate.send_last` and `translate.send_from` (the target and source language last picked
  for translate-and-send there).
- The `replies` scope holds the suggested-reply settings (see
  [suggested-replies.md](suggested-replies.md)): `system`, `learned`, `chats` and `notifications`
  (`0` when off; absent means on), `candidates` (10, 20 or 30), `half_life_days`
  (7 to 365), `min_confidence` (the threshold in percent, 5 to 80; absent means 40), `built_ts`
  (when the backfill or the last Rebuild finished) and `model_version` (the bank's layout at that
  build; an older one is rebuilt at start).
- Removing a setting deletes its row.

## Reply bank

The learned suggested replies (see [suggested-replies.md](suggested-replies.md)) are user-curated
state in seven tables. They hold raw text only for eligible short replies, never whole messages,
and no foreign key to conversations or accounts, so deleting a chat or account leaves them intact.

- `reply_group(id, norm, intent, lang, uses, score, score_ts, last_ts, pinned, pin_text,
  suppressed, updated_ts)`: one row per group. `norm` is the normalised form that names it
  (unique); `score` is the decayed score as of `score_ts`; `pin_text` is the pinned phrase as the
  user typed it; `suppressed` is set by Delete.
- `reply_variant(group_id, text, uses, last_ts)`: each exact form the user sent, for the display
  form and the Settings page.
- `reply_stat(group_id, kind, key, uses)`: counts per group, of kind `lang` (per detected
  language), `contact` (per conversation key, `conv:<native_id>`), `feature` (per feature of the
  message it answered) and `pair` (key empty: how often it answered someone's message).
- `reply_use(item_native_id, group_id, ts)`: each counted sent message, by native ID and time
  only, so a message counts once and a half-life change can recompute the scores.
- `reply_context(key, uses)`: the baseline over every message the user answered, whatever the
  reply: key `""` is how many, and each other key a feature with its count (the contact features
  name a conversation key). No text.
- `reply_shown(item_native_id, surface, ts)`: each incoming message learned suggestions showed
  for, by native ID, where (`chat` or `notification`) and when; rows older than 30 days are
  dropped. No text. It feeds "Shown N times this week" on the Settings page.
- `reply_vector(item_native_id, label, contact, features, model, vec, ts)`: one row per message
  the user answered, keyed by the native ID of his reply: the vector of the message he answered
  (`vec`, little-endian float32; `model` names how it was made: `lex1` for the built-in lexical
  vectors, `lex1*0.70+blink64m-1` for them joined with the language model's), the group norm he answered it with (`label`, "" for something else), the
  conversation key, the message's features (a JSON list) and the time. No text. It feeds the
  similar messages (see [suggested-replies.md](suggested-replies.md#similar-messages)); Rebuild
  rewrites it, and only the rows of the embedder in use are read. The language model itself is a
  file beside the database, `models/blink-multilingual-64M.most`, not a table (see
  [suggested-replies.md](suggested-replies.md#language-model)).
- Clear all learned data deletes every row of the seven tables. The settings stay in `pref`.

## Profiles

Profiles (see [views.md](views.md#profiles)) are user-curated state keyed by stable IDs and keys, so
they can later sync between devices (see [sync.md](sync.md)).

- `profile(id, name, icon, color, position, notify, muted_until, schedule, outside, summary_ts,
  created_ts, updated_ts)`: one row per profile.
  - `id` is `global` for Global, which always exists, or a random 16-hex-digit ID.
  - `notify` is `on`, `silent` or `off`. `muted_until` is a time in ms, `-1` for "until turned back
    on", or 0.
  - `schedule` is JSON, a list of weekly windows: `[{"days":[1,2,3,4,5],"start":"09:00",
    "end":"17:00"}]`, days 1 (Monday) to 7, an `end` at or before `start` crossing midnight. Empty
    means no schedule. `outside` is `mute`, `silent` or `summary`.
  - `summary_ts` is the end of the last held period a summary was announced for.
- `profile_member(profile_id, member_key, mode, added_ts)`, one row per profile, key and mode:
  - `acct:<account id>` with mode `include`: an account member;
  - `person:<network>/<native_id>` with mode `include`: a person member, anchored at one of the
    person's identities like a pin;
  - a thread key (see [Pins](#pins)) with mode `assign`: the thread is assigned to this profile. A
    thread key is assigned to at most one profile; Global's assignments use `profile_id = global`;
  - a thread key with mode `exclude`: the thread is excluded from this profile. Assigning a thread
    removes its exclusions, and excluding it from its assigned profile removes the assignment;
  - `repo:<account id>/<owner>/<name>` with mode `include`: a repository member, the GitHub
    conversations of that repository on that account (see [github.md](github.md#repositories));
    `repo:<account id>/<owner>/*` covers every repository of the owner. Owner and name are
    lowercased.
- Several keys can name one thread after persons merge; the earliest assignment row wins.
- When a split moves a person member's or a thread key's anchor identity off the person, the row is
  re-anchored to an identity that stayed, as pins are.
- Deleting a profile deletes its member rows. Removing an account keeps its `acct:` rows.
- Quiet hours are the global preference `notify.quiet`, JSON: `{"windows":[{"days":[1,…,7],
  "start":"22:00","end":"07:00"}],"mode":"silent","summary_ts":0}` with `mode` `silent`, `summary`
  or `mute`.

## Outbound tables (P2)

- `blast(id, body_template, created_ts, confirmed_ts, status)` and `blast_recipient(id, blast_id,
  position, thread_key, person_id, conversation_id, network, name, text, status, error,
  item_native_id, attempts, sent_ts)`: one row per recipient, in review order, with the resolved
  text and the conversation it goes to. `item_native_id` is empty until sent; `status` is `queued`,
  `sending`, `sent`, `failed` or `cancelled`. Delivery and read come from the sent item. These
  are the [broadcasts](outbound.md#broadcasts)' tables. A saved Blast uses a group ID and
  review ID on each confirmed send. The send freezes its destination, text and optional email
  address. Saved membership refers to stable person and conversation keys, independently of
  confirmed sends. A Blast's timeline links to source items, preserving the original messages.
  Its seen marker is local. Templates store a name and body. Earlier sends keep their existing
  status and remain in Broadcast history.
- `scheduled_send(id, conversation_id, text, reply_to, due_ts, status, error, item_id, sent_ts,
  created_ts, updated_ts)` holds send-later messages (P1, on the device). `status` is `pending`,
  `sending`, `sent`, `sent_late`, `cancelled` or `failed`; `item_id` is the sent item.
  `scheduled_original(scheduled_id, original)` keeps the draft a translated scheduled message was
  translated from; a message without a row was not translated. A broadcast's
  scheduled sends (P2) will add a nullable `blast_id`, and network-native scheduling (P2) a `mode`.
- A conversation's unread start, set by Mark unread from a message, is a `most_pref` row: scope
  `unread_from`, key the conversation id, value the message's native id. Marking the conversation
  read removes it.
- Per-chat Incognito and read receipt positions use local `most_pref` entries bound to the
  conversation's native identity and owning account. A covered position records the exact incoming
  item. Receipt position updates for the same conversation cannot move backward. Global Incognito
  options are in the core settings. Existing receipt overrides do not set provider receipts or
  typing under the new policy.
- `group_read_position(conversation_id, reader_identity_id, item_native_id, item_id, item_ts)`
  keeps one provider-confirmed position per reader in each native group. A newer message by
  timeline order replaces the position. A missing or removed message hides the position while
  the saved order prevents an older receipt from moving it back. Removing the conversation or
  identity clears its positions. The aggregate send status of older messages provides no
  initial positions.

[outbound.md](outbound.md) describes these features.

## Graph database

Graph (see [graph.md](graph.md)) keeps everything it holds in its own SQLite file, `graph.db`,
beside `most.db`. It is not part of the main store's schema or its upgrades: the main store has no
Graph table, and deleting `graph.db` is a complete "off". It names identities by
`<network>/<native_id>` and items by native ID, never by a row ID of `most.db`, and has no foreign
key into it.

- `g_meta(key, value)`: Graph's own schema version, its state (`on` or `paused`), each source's
  switch (`source/<id>` = `on` or `off`), the notification switches, the user's city, the ICS feeds,
  each scanning source's cursor and the Telegram poll times.
- `graph.disabled`, a marker file beside `graph.db`, means Graph was turned off; without it and
  without `graph.db`, Graph starts on.
- `g_entity(id, type, key, label, attrs)`: one row per entity, unique by type and key (see
  [graph.md](graph.md#entities)).
- `g_observation(id, source, account_id, source_ref, pointer_url, handling, observed_ts, extractor,
  extractor_version, raw, raw_hash)`: one row per sighting; `raw` is the minimal extracted fields as
  JSON, never media. Unique by source, `source_ref`, extractor and `raw_hash`.
- `g_claim(id, subject, predicate, object, value, qualifiers, valid_from, valid_to, method,
  confidence, status, created_ts)`: `subject` and `object` are `g_entity` rows; `value` and
  `qualifiers` are JSON.
- `g_claim_evidence(claim_id, observation_id, role)`, `role` `supports` or `contradicts`, and
  `g_claim_link(from_claim, to_claim, kind)`, `kind` `supersedes`, `derived_from`, `contradicts`,
  `corroborates` or `part_of`.
- `g_user_op(op_id, ts, kind, args)`: the user's decisions, append-only (see
  [graph.md](graph.md#the-users-word)).
- `g_signal(key, kind, subject, state, until_ts, ref_ts, updated_ts)`: the state of one card the
  user saw or acted on, keyed by a stable signal key such as
  `birthday:<network>/<native_id>:<year>`. `state` is `seen`, `dismissed`, `snoozed` or `fine`.

## Storage layout

Each device has one SQLite database in WAL mode, plus a blob directory:

- `most.db` holds:
  - bridgev2's own tables (portal, ghost, message, user_login, …), which `mux` leaves untouched
  - mautrix-go's `crypto_*` and `mx_*` tables of the Matrix network's end-to-end encryption, with
    their own version tables (see [matrix.md](matrix.md#end-to-end-encryption))
  - the `most_*` tables for the model above
  - an FTS5 index over item summaries, stripped bodies, voice-note transcripts (`item_text` rows
    of kind `transcript`), person names, and identity names and handles. The item index keeps the
    latest confirmed message edit and drops postings for confirmed redactions. Item and transcript
    writes update their postings in the same transaction. Search still applies profile,
    conversation and visibility filters when reading results.
  - Message index maintenance looks up only the source items and index entries for the current
    page. It saves progress with each committed page and resumes after an interruption. It fills
    missing entries, replaces
    stale text and prunes orphaned postings. Valid older messages remain searchable. A repair
    changes derived index rows without deleting messages, media or transcripts. It reuses free
    SQLite pages within the database and can leave the file length unchanged.
  - `most_source_state(account_id, key, value)`, each native source's sync state, such as an email
    account's UIDVALIDITY, last seen UID, the retry list of messages not stored yet and the actions not sent yet. A chat account's directory sync keeps its state there
    too, under `dir/` keys: the mode, the open pass's generation and cursor, the next due time, the
    backoff, the day's budget use, the last full pass, the count and the last error. A GitHub account
    keeps its inbox cursor (`Last-Modified`, poll interval, rate-limit state) under `gh/inbox` and
    each thread's notification ID, reason, read state, state, CI, ETags and comment cursor under
    `gh/thread/<owner>/<repo>/<type>/<number>`
- `graph.db` holds Graph's data, only while Graph is on or paused (see [Graph database](#graph-database)).
- `mcp.db` holds the [MCP server](mcp-server.md)'s clients, their activity chats, the audit and
  client-owned drafts, only after the server was first set up. It is outside portable backups and
  exports. Deleting a profile removes it from every client's grant and deletes the drafts saved in
  it; removing an account removes it from every client's account allowlist. Both end the affected
  clients' sessions.
- `blobs/` holds retained media and raw MIME content-addressed by SHA-256. Older decoded email
  attachments in `blobs/files/` stay retained. Recoverable decoded email attachments use a
  separate Android cache, with a key bound to the account, message and exact MIME part.
  The original raw MIME and unproved local copies are outside this cache.
  When a blob is saved again from its original bytes, a truncated file at the same content
  address is replaced atomically. WhatsApp Status media shares this store with other sources.
  At startup Core acquires an exclusive advisory `core.lock` in the data root and keeps
  it until shutdown. Before starting workers, it removes a WhatsApp Status blob only if the
  Status has been expired for at least 48 hours, the regular file is at least 48 hours old, a
  complete reference scan finds no other owner, and all scanned stores can be classified. The scan
  ends at the first store or value it cannot classify, because nothing is removed then; a dry run
  always scans everything.
  The sweep preserves bridge event IDs and reports only aggregate counts and bytes.
  A private `story-media-dry-run` marker reports candidates without removing files. A
  `.disable-story-media-reclaim` marker skips the sweep entirely.

Every view is a query over these tables. Nothing is stored twice.

### Indexes

The store has at least these indexes:

- `item(conversation_id, ts)`
- `item_identity(identity_id, item_id)`
- `item(activity_id)`
- `identity_key(type, value)`
- `person_identity(identity_id)`

## Secrets

- OAuth refresh tokens and bridge session keys are encrypted with a key protected by the Android
  Keystore or the macOS Keychain.
- Native sources keep their credentials (email app passwords, GitHub tokens) in a secret store
  outside the database, keyed by account. The user's Telegram `api_hash` is kept there too, under
  `telegram/api_hash`; `settings.json` keeps only the `api_id`, which is not secret. GitHub tokens
  are kept under `github/<login>/token`, and the client ID of the user's own GitHub OAuth App under
  `github/oauth_client_id`. The key that encrypts the Matrix crypto store at rest is kept under
  `matrix/pickle_key`. Outlook refresh tokens are kept under `<account>/refresh_token`, and the
  client ID of the user's own Entra app registration under `outlook/oauth_client_id`.
- Google Chat's session cookies are kept under `googlechat/<login ID>/cookies`, never in the
  database: the core's database connection takes them out of every write of a Google Chat login's
  bridgev2 metadata and puts them back when the login loads (see
  [chat-networks.md](chat-networks.md#google-chat-p1)). Deleting the login deletes the entry.
- KDE Connect's device identity (its device ID, private key and certificate) is kept under
  `kdeconnect/identity`. Its settings and the paired devices' pinned certificates, which are not
  secret, are the `kdeconnect.config` meta value (see [kdeconnect.md](kdeconnect.md)).
- The mux assistant's ChatGPT sign-in keeps each account's refresh token, issued client ID and last ID token
  under `muxai/chatgpt/<account>`, and the per-install host key under `muxai/chatgpt/host` (see
  [mux-ai.md](mux-ai.md#storage)). Access tokens stay in memory.
- Tracking's live-update services keep the user's API keys under `tracking/<service>/key`
  (`aftership`, `ship24`, `aviationstack`, `aeroapi`).
- On Android, the secret store is `secrets.enc` in the app's private data directory, encrypted with
  AES-256-GCM under a random data key. The data key is stored only wrapped by an AES key that lives
  in the Android Keystore and never leaves it (`secrets.key`). The app unwraps the data key at start
  and hands it to the core in memory; it is never written in the clear or logged.
- On the Mac, the secret store is the same `secrets.enc`, in the Mac data directory. Its random
  32-byte data key is a generic-password item in the user's login Keychain (service
  `io.most.desktop`, account `core-wrapping-key`) that stays on this Mac. The Mac helper creates it
  with the system's secure random generator on the first start, reads it through Security.framework
  at each start, and hands it to the core in memory. The key never appears in a file, a command
  line, a pipe or the log.
  - The Keychain item is the key's only protected copy, so no wrapped key file sits beside the store.
    The login Keychain is already encrypted under the user's login password and asks before another
    app reads the item. Wrapping the data key with a second Keychain key would add a file without
    adding protection.
  - `/usr/bin/security` is not used: its `-w` and `-X` options put the key in the process arguments,
    and reading through it passes the key through a pipe.
- The development host (`mostd`) and tests start the core without a key. They use the plaintext
  `secrets.json`, a file only the app can read, relying on the operating system's file encryption.
  `mostd` is a development tool only and keeps its own data directory; no shipped app uses the
  plaintext store on purpose.
- Moving to the encrypted store keeps every secret:
  - At a start with a key, the secrets in a plaintext `secrets.json` are merged into `secrets.enc`
    in one atomic write. So are entries found only in a leftover `secrets.json.tmp`, the trace of an
    unfinished plaintext write. A plaintext value replaces an older encrypted one, because a
    keyless start wrote it later.
  - The new file is decrypted again from disk and every key and value is compared. Only then is each
    plaintext file overwritten with zeros, synced and deleted. On a copy-on-write disk the overwrite
    may not reach the old blocks, so FileVault remains their protection.
  - If any step fails, the plaintext files and the previous `secrets.enc` stay as they were, the log
    notes the failure without any value, and the next start tries again.
  - A `secrets.json` that is not valid JSON stops the core from starting, and stays in place for
    recovery. Nothing in it is guessed at, moved or deleted. Repairing or removing it by hand lets
    the next start continue.
  - A repeated start finds no plaintext file and changes nothing.
  - An `api_hash` found in `settings.json` is moved to the secret store the same way: it is written
    and read back first, and only then removed from `settings.json`. Telegram's login lives in the
    database and is not touched.
- Losing the key never logs anyone out:
  - On Android, if the Keystore key that wrapped `secrets.key` is gone, the app keeps that file
    aside as `secrets.key.unreadable-<time>` and creates a new data key.
  - On the Mac, the helper creates a data key by itself only on a fresh install: the Keychain item
    is absent and there is no `secrets.enc`.
  - If the item is absent but `secrets.enc` exists, the helper neither creates a key nor touches
    the store. A Keychain problem that passes, or a change of the app's signing identity, must not
    silently cost every account its saved logins. The core does not start. The app shows a
    blocking screen, "mux can't read its saved logins (Keychain item missing)", with two buttons:
    - **Retry** looks up the Keychain item again. If it is back, mux starts normally with it.
    - **Start fresh** asks for confirmation first. Then the helper creates a new key, renames the
      old file to `secrets.enc.unreadable-<time>` and starts the core with an empty store. If the
      item reappears before the new key is saved, the helper uses it instead and keeps the store.
    Nothing is set aside or replaced without that confirmed tap.
  - A locked Keychain, denied access, any other Keychain error, or an item that is not 32 bytes
    stops the helper without replacing the item; the app asks the user to unlock the login
    Keychain, and the next start tries again.
  - When `secrets.enc` cannot be decrypted with the key it receives (on Android after a new data
    key), the core renames it to `secrets.enc.unreadable-<time>` and starts an empty store.
  - Neither the app nor the core ever deletes a kept file. Accounts stay in the database and
    nothing is logged out, but the user must sign in again wherever a saved login was lost.
  - To recover, quit mux and restore the old key: on the Mac, the original Keychain item from a
    Keychain or Time Machine backup in place of the new one. Then move the current `secrets.enc`
    aside and rename the kept file back to `secrets.enc`.
- The store's file format (`most-secrets-v1`) is shared by every build, so an older or newer build
  that receives the same key reads the same store. Every Mac build has passed its Keychain key to
  the core, so a downgraded Mac build keeps reading the store. A Mac build without the blocking
  screen refuses to start, rather than create a key, when the item is absent and the data
  directory is not empty; it shows only the waiting message. A build or tool that starts the core without a key leaves `secrets.enc`
  untouched and keeps new secrets in `secrets.json`; the next start with a key moves them in.
- Mux archive account descriptors omit secrets. Prior sign-in-file receipts may remain in
  the local store for compatibility.
- bridgev2 keeps its session data in its own tables. For the MVP, the database file relies on the
  operating system's file encryption. Encrypting the whole file with SQLCipher is the alternative,
  decided during Phase 1.

## Inbox Follow-ups

The device-local Store holds profile-scoped Follow-ups, ordered by meaningful
activity when active and closure when done or dismissed. Each revision has a
manual state snapshot and committed history entry. Exact evidence stores a chat
ID, optional item ID and account identity. Display metadata is resolved from
the authorized live source. History and the current revision are written in one
transaction. Undo restores the previous manual state as a new revision.
These records are outside portable archives.

### Analyzer batch state

The device-local Store keeps an enabled setting and permission revision for
each Inbox profile, exact queued source revisions, the most recent eligible
arrival and next batch timing, model reservations and review proposals.
Completed references deduplicate replays. A new revision can supersede the
queued one. The default is enabled and existing profiles need no chat list.
Pausing removes queued work while preserving completed reviews. Finalization
rechecks the active profile, permission revision, source, and any target
Follow-up revision in the commit transaction.
