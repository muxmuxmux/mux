# most: unified data model

Requirements this model must satisfy:

1. **Person-centric view.** Clicking "Nadja" shows her WhatsApp, Messenger, emails, iMessages,
   calendar events and Zoom meetings in one timeline. Per-channel chats stay reachable underneath.
2. **One hub list** mixing chats, email threads and (P2) calendar/meeting items.
3. **No duplicates across sources.** A Google Calendar event with a Zoom link, the Zoom meeting
   itself and the calendar invite email are *one* item, not three.
4. Everything stays local (SQLite on each device), and the model works the same on Android and macOS.

## Layers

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

### `account`
A login. `kind` is one of `chat`, `email`, `calendar` or `meetings`.

`network` values:
- `whatsapp`, `messenger`, `telegram`, …
- `gmail`, `imap`, `pop3`
- `gcal`
- `zoom`
- `imessage`

For bridge networks, this row maps 1:1 to a bridgev2 `UserLogin`. Gmail and Google Calendar for the
same Google account are **two accounts sharing one OAuth grant**, with scopes added incrementally.

### `identity`
One handle on one network: `(network, native_id)` → display name, avatar, plus normalized keys:

| Network | native_id | Normalized keys it can yield |
|---|---|---|
| WhatsApp | JID / LID | phone (E.164) when known |
| Signal / Telegram | UUID / user id | phone if shared |
| iMessage / SMS | handle | phone **or** email |
| Messenger / Instagram / Discord / LinkedIn / Slack / X | user id | usually none (Slack: work email) |
| Email | address | email (lowercased; Gmail dots and `+tags` folded for matching only) |
| Google Calendar attendee | email | email |
| Zoom participant / host | email or Zoom user id | email |

Store normalized keys in `identity_key(identity_id, type ∈ {phone,email}, value)`.

### `person`
A user-facing contact. `person_identity(person_id, identity_id, source ∈ {auto, contacts, manual},
confidence)`.

**Contact sources are essential**, not optional. A WhatsApp identity only carries a phone number and
an email only carries an address. Linking Nadja's WhatsApp to Nadja's Gmail requires something that
knows both, namely an address book:

- **Google Contacts (People API, `contacts.readonly`)**, per Google account. This is the primary seed,
  because one contact holds phones and emails together. P1, since it rides the Gmail OAuth grant.
- **macOS Contacts (`CNContactStore`)** and **Android `ContactsContract`**: device address books. P2.
- Network-provided contact names (WhatsApp push names, Telegram contacts): weak signal, used only for suggestions.

Merge rules, applied in order:
1. **Auto-merge on a strong key.** Any two identities sharing a normalized phone or email collapse
   into one person. Contact cards act as glue: a card with phone P and email E links every identity
   carrying P or E.
2. **Suggest** (never auto) on display-name similarity across networks without keys, such as
   Messenger "Nadia Nadja" vs WhatsApp "Nadja". One tap accepts.
3. **Manual** merges and splits always win. They are stored as an append-only log of
   `merge_op(op_id, ts, kind ∈ {merge,split,rename}, args)`, so they can be replayed and later synced
   between devices (see Sync).

Groups are not persons. A group conversation lists its participant identities. A person's view
includes the groups they're in when its "include groups" toggle is on, which is the default
(see Views).

### `conversation`
A container for items, always within one account:
- a chat room (1:1 or group)
- an email thread (Gmail `X-GM-THRID`; for generic IMAP, the `References` chain)
- a calendar (one per subscribed calendar)
- a Zoom account's meeting list

Fields: `account_id`, `native_id`, `kind ∈ {dm, group, email_thread, calendar, meetings}`, title,
avatar, `last_activity_ts`, unread count, mute, archive, pin.

For bridge networks this maps 1:1 to a bridgev2 portal. `localmx` creates it when the connector calls
`CreateRoom`.

### `item`
One row per thing that happened, polymorphic by `kind`:

| kind | Source | Key fields |
|---|---|---|
| `message` | bridges, iMessage | Matrix event content (JSON) as emitted by bridgev2; edits, reactions and redactions are separate rows linked by `relates_to` |
| `email` | Gmail / IMAP / POP3 | Message-ID, X-GM-MSGID, from/to/cc identities, subject, stripped text, `blob_ref` to raw MIME |
| `event` | Google Calendar | iCalUID, recurringEventId + originalStartTime, start/end/tz, attendees + RSVP, location, description, conferenceData |
| `meeting` | Zoom | meeting id, occurrence id/start, topic, join_url, host, start/duration |
| `call` | bridges (WA/Messenger call notices) | Treated like messages |

Common columns:
- `id`, `account_id`, `conversation_id`, `kind`
- `sender_identity_id`
- `ts`: send or receive time. For events and meetings this is the **start time**, so they sort
  into the timeline where they happen.
- `summary` (one-line text for list rows)
- `activity_id` (nullable)
- `payload` (JSON)
- `blob_ref`

Participant links go in `item_identity(item_id, identity_id, role ∈ {from,to,cc,bcc,attendee,host,participant})`.
That table is what makes "everything with Nadja" a single indexed query.

### `activity`: deduplication across sources
A cluster of items that are the same real-world thing. The UI shows one row per activity, which
expands to show its sources.

Match keys, all stored in `activity_key(activity_id, type, value)`:

| Key | Extracted from |
|---|---|
| `ical_uid` (+ recurrence instance start) | Google Calendar `iCalUID`; the `UID` in `.ics` attachments of invitation, update and cancel emails |
| `zoom_id` + occurrence start (rounded to 1 min) | Zoom API `id` + `occurrences[].start_time`; calendar `conferenceData.conferenceId` / `entryPoints[].uri`, or a regex over location+description (`zoom.us/(j\|w\|s)/(\d{9,11})`, `zoommtg://…confno=(\d+)`); Zoom notification emails |
| `meet_code` | Google Meet `conferenceData` (for completeness) |

Rules:
- **Always pair `zoom_id` with the occurrence start time.** Personal Meeting IDs (PMIs) and recurring
  meetings reuse one id for many meetings. Matching on id alone would merge unrelated meetings.
- When an item arrives, compute its keys. Any key hit attaches it to the existing activity, and a
  hit on two different activities merges them.
- The **canonical display** prefers the calendar event (it has attendees and RSVP), enriched with
  the Zoom join URL and host. Invite and update emails show as "source: email" chips, not as
  separate hub rows.
- Cancelled events or deleted Zoom meetings mark the activity cancelled but keep it in history.

Example: a "Coffee with Nadja" Google Calendar event that has a Zoom link, the matching Zoom
meeting, and the Gmail invitation email become **one activity**, shown once in the hub and once in
Nadja's timeline, with a Join button.

### Outbound features (P2)
- `blast(id, body_template, created_ts)` and `blast_recipient(blast_id, person_id,
  channel_identity_id, item_id NULL, status ∈ {queued,sent,delivered,read,failed}, error)`.
- `scheduled_send(id, conversation_id | blast_id, draft_payload, due_ts, mode ∈ {native,local},
  status ∈ {pending,sent,sent_late,cancelled,failed})`.
- `privacy_override(conversation_id NULL, incognito BOOL)`: a NULL conversation means the global
  setting. `pending_receipt(conversation_id, up_to_item_id)` holds reads withheld while incognito.

## Views (all are queries; nothing is stored twice)

### Core concept: the *thread*

The hub is a list of **threads**. A thread is the unit the user thinks in: "Nadja", "Fords group
chat", "that email thread", "dentist appointment". Every conversation and every activity resolves to
exactly one hub thread:

| What | Hub thread | Example |
|---|---|---|
| 1:1 chat on any network, 1:1 email thread, event or meeting with exactly one other person | **person thread** for that person; all channels merged into one row | "Nadja" (her WhatsApp + Messenger + emails + 1:1 calls/events) |
| Group chat (more than one other participant) | **group thread**, one per group (cross-network group merge is P2) | "Fords Adam Nadja Eve" |
| Email thread with more than one other participant | **group thread** | "Re: Christmas plans" (Nadja, Marta, you) |
| Event or meeting with more than one other attendee | **group thread** for that activity | "Team sync" |
| Email thread whose counterpart isn't a known person | **standalone thread** | newsletters, receipts, notifications |
| Event or meeting with no other attendees | **standalone thread** | "Dentist appointment" |

"Other participants" means participant identities, after resolving them to persons, excluding your
own accounts. Compute it once per conversation/activity and store it as
`thread_kind ∈ {person, group, standalone}` plus `thread_person_id` (for person threads).

### Hub list (first screen)

- One row per thread, sorted by **last activity**. For events and meetings, the sort key is the
  **start time** once it is in the past; upcoming ones also show in a pinned **Agenda** strip
  (today + next 24 h) at the top.
- Each row shows the icons of the channels it spans, the latest item's preview, and an unread count.
- Filters: source/network, account, Gmail label, unread only, kind (people / groups / standalone).

### Person view (clicking "Nadja")

Everything involving any of her identities, collapsed by `activity_id`, sorted by `ts`:

- her **1:1** chats on every network, her 1:1 emails, 1:1 events and meetings
- **plus, when the groups toggle is ON:** group chats she is in, group email threads that include
  her, and group events and meetings where she is an attendee

**The "1:1 only / include groups" toggle**: a segmented control at the top of the person view.

- **OFF (1:1 only):** hides all group chats, group email threads and group calendar events. What's
  left is exactly the items inside her person thread.
- **ON (include groups), the default:** group items appear interleaved in time, each labelled with its
  group name ("in Fords Adam Nadja Eve"). Tapping one opens that group's channel view.
- The choice is remembered per person.

Further details:
- For group chats, show only the messages *she* sent plus enough context, or the whole group
  conversation? MVP: a single row per group, "N new in Fords group", that expands inline. That keeps
  her timeline from drowning in busy groups.
- Every bubble has a source badge (WA, Messenger, Gmail account, SMS, calendar, Zoom).
- **Reply** defaults to the channel last used 1:1 with this person; the user can switch it.
- Emails render as stripped bubbles that expand to the full HTML.
- The person header lists her identities (phone, emails, network handles), with merge/split actions.

Query sketch:
`items JOIN item_identity ON identity_id IN (person's identities)`, filtered by `thread_kind = 'person'`
when the toggle is OFF.

### Channel view

A single conversation (one network chat, one email thread, one event), exactly like a normal chat
app. You reach it from a source badge, a group row, or a standalone row.

## Storage layout

One SQLite database per device (WAL mode), plus a blob directory:

- `most.db`
  - bridgev2's own tables (portal, ghost, message, user_login, …), left untouched
  - `most_*` tables for the model above
  - FTS5 index over `item.summary` + stripped bodies + person names
- `blobs/`: content-addressed (sha256) media and raw MIME, fetched lazily and evictable.
  Raw email stays on the server, so local MIME is only a cache.
- Secrets (OAuth refresh tokens, bridge session keys): Android Keystore / macOS Keychain-wrapped
  key, used to encrypt the sensitive columns. bridgev2 session data lives in its tables, so
  encrypt the DB file with SQLCipher **or** rely on OS file encryption. Decide in Phase 1;
  OS encryption is the default for the MVP.

Indexing essentials:
- `item(conversation_id, ts)`
- `item_identity(identity_id, item_id)`
- `item(activity_id)`
- `identity_key(type, value)`
- `person_identity(identity_id)`

## Sync between devices

Each device fetches the sources itself (see PLAN decision 6), so items are never synced. What
should match across Mac and phone is **user-curated state**:
- manual person merges and splits (the `merge_op` log)
- pins, archive, mute
- drafts (later)

MVP: it doesn't sync. Auto-merges are deterministic from the same contacts, so both devices mostly
agree. P2: sync the op logs as encrypted append-only files through any blob store (iCloud Drive, a
Google Drive app folder, or a self-hosted WebDAV). Last-writer-wins per key.

## Source-specific notes

**Google Calendar (P2)**
- Scope `calendar.readonly` (later `calendar.events` for RSVP) is **sensitive, not restricted**. An
  unverified "In production" app under 100 users works with a warning screen. It reuses the Gmail
  GCP project and grant.
- Sync with `events.list` + `syncToken`, polling every few minutes. Push (`events.watch`) needs a
  public HTTPS webhook, so it's not used on-device.
- Expand recurring events within a window (now −30 d … +90 d).

**Zoom (P2)**
- OAuth with a **General (user-managed) app, unpublished.**
  - Zoom only lets an unpublished app be authorized inside the developer's own Zoom account.
  - With several separate Zoom accounts, either create one unpublished app *in each account*, or use
    a Server-to-Server OAuth app per account (works if you own or admin that account).
  - Publishing to the Marketplace is not worth it for personal use.
  - Sources: https://devforum.zoom.us/t/app-authorization-sharing-outside-the-developer-account/9316 ,
    https://community.zoom.com/marketplace-10/oauth-app-works-for-my-zoom-account-but-not-for-external-users-60135
- Data: `GET /users/me/meetings?type=upcoming` plus meeting details (`occurrences`, `join_url`).
  Past meetings and participant lists may need a paid plan **[unverified]**.
- No push on-device; poll every few minutes.

**iMessage (P2, macOS only)**
- Source: beeper/platform-imessage (Swift, MIT).
  - It reads `~/Library/Messages/chat.db` and sends via Accessibility/AppleScript.
  - Needs Full Disk Access and Accessibility permission.
- It's not a bridgev2 connector. Run it in the Swift Mac helper and push items into the core through
  the `ingest` API.
- Handles are phone numbers or emails, so iMessage identities auto-merge well.
- Alternative if platform-imessage turns out impractical to embed: read chat.db directly (read-only
  SQLite) plus AppleScript for sending.

**Email**
- Gmail (P1): one conversation per `X-GM-THRID`.
- IMAP/POP3 (P2): thread by `References`/`In-Reply-To`, falling back to normalized subject plus participants.
- Calendar invites: emails with `text/calendar` parts produce activity keys and are hidden from the
  hub when the matching event exists.
