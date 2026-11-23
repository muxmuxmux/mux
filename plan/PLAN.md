# most: plan

*most* (Slovak for "bridge"): a personal unified inbox for Android and macOS. Every connection runs
on the device. Chats, several email accounts, calendars and Zoom meetings appear in one list, grouped
by **person**, like the BlackBerry Hub.

Companion docs:
- [DATA-MODEL.md](DATA-MODEL.md): storage, contact grouping, deduplication. **Read it before writing core code.**
- [RESEARCH.md](RESEARCH.md): evidence behind every decision (network scorecard, licensing, Android builds).
- [spikes/](spikes/): verified build recipes.

## Decisions

1. **Reuse the mautrix bridgev2 network connectors unchanged, and replace the Matrix side.**
   - We implement our own `bridgev2.MatrixConnector` / `MatrixAPI` (`localmx`). It writes into the
     local store instead of a homeserver.
   - User actions go back in through `Bridge.QueueMatrixEvent`.
   - This is what Beeper's closed in-app connector does. whyyor/tuimessenger is public prior art.
   - The connectors stay byte-for-byte upstream, so protocol fixes arrive with each monthly release.
2. **One Go core, one process, every connector linked in.** It ships as a c-shared library
   (`libmost.so` / `libmost.dylib`). Spike: 4 connectors = 79 MB stripped on Android, and it runs.
3. **Two ingestion paths feed one store.**
   - Chat networks come through bridgev2 → `localmx` → store.
   - Everything else implements a small native `Source` interface (connect, sync, send, and an event
     callback) that writes into the store directly: email (Gmail, IMAP, POP3), Google Calendar, Zoom,
     Google Contacts, and the platform-native sources (iMessage on Mac) through the
     `ingest` API.
   - Email isn't squeezed into Matrix event shapes. The store is the unification layer.
4. **The data model is person-centric** (person → identities → conversations → items → activities),
   with cross-source deduplication. See [DATA-MODEL.md](DATA-MODEL.md).
   - **Contact grouping depends on address books.** Linking a WhatsApp phone number to a Gmail
     address takes a contact card holding both, so Google Contacts is P1.
5. **The UI is a thin client over a tiny C ABI using JSON messages:**
   - `most_init(config_json)`
   - `most_call(request_json) → response_json`
   - `most_set_event_callback(fn)`
   - `most_shutdown()`

   Android uses JNI; macOS uses JNA or Swift.
6. **UI: Kotlin Compose Multiplatform** (Android plus Compose Desktop on macOS). *Decided.*
   - One UI codebase means every screen (hub, person view, merge UI, blasts) is built and tested once.
     SwiftUI would mean writing and maintaining the whole UI twice.
   - The Go core talks to the JVM the same way on both platforms (JNI on Android, JNA on desktop).
   - Mac-native pieces stay in a small Swift helper: iMessage, Contacts.framework, menu bar, login item.
   - Mac polish: native menus via Compose Desktop's MenuBar, a native window title bar, notifications
     through the helper.
7. **Each device fetches from every source itself, like Beeper. No server.**
   - Read state syncs through the networks themselves (IMAP `\Seen` for email).
   - User-curated state (manual merges, pins, archive) syncs later as encrypted op logs (P2).
8. **One Google Cloud project with an OAuth client** covers Gmail (restricted scope), Contacts and
   Calendar (both sensitive scopes).
   - Publishing status is "In production", unverified, under 100 users: a one-time warning screen
     and no 7-day token expiry.
   - Scopes are added incrementally per feature.
9. **License: AGPL-3.0**, because we link AGPL bridges.

## Architecture

```
┌──────────────── UI (Compose MP: Android / macOS) ────────────────┐
│ hub list · person timeline · channel view · agenda · login/merge  │
└───────────────▲──────────────────────────────┬───────────────────┘
        events  │        (JSON over C ABI)      │ calls
┌───────────────┴──────────────────────────────▼───────────────────┐
│ libmost (Go)                                                      │
│  api/        request router, event bus, `ingest` for native srcs  │
│  store/      SQLite: person, identity, conversation, item,        │
│              activity, FTS5 (+ bridgev2's own tables)              │
│  people/     contact grouping: auto-merge on phone/email keys,    │
│              suggestions, manual merge-op log                     │
│  dedup/      activity keys (iCalUID, zoom id+start, meet code)    │
│  localmx/    MatrixConnector+MatrixAPI → store                    │
│  bridgev2 connectors: whatsapp · messenger · telegram · signal ·  │
│                       discord · linkedin · slack · …              │
│  sources/    gmail · imap · pop3 · gcontacts · gcal · zoom        │
└───────────────────────────────────────────────────────────────────┘
 macOS Swift helper → ingest: iMessage (beeper/platform-imessage or chat.db), Contacts.framework
 Android Kotlin     → ingest: ContactsContract, SMS read fallback (P3), NotificationListener (P3)
```

## Priorities

P1 = MVP, built now. P2 = second wave. P3 = not important, only if wanted.

| Priority | Source | Kind | Active chats (30 d) | Built for Android in the spike? | Notes |
|---|---|---|---|---|---|
| **P1** | Messenger | chat | ~13 | ✅ | Busiest network, highest checkpoint risk |
| **P1** | WhatsApp | chat | ~12 | ✅ | Uses 1 of the 4 linked-device slots per install |
| **P1** | Telegram | chat | 2 | ✅ | Safest network, the debug target. It is also the VocalCord channel |
| **P1** | Gmail ×N | email | — | own source | IMAP + XOAUTH2 + X-GM-*, IDLE push |
| **P1** | Google Contacts | contacts | — | own source | **My addition:** required for person grouping (phone ↔ email). Rides the Gmail grant |
| **P1** | Person grouping + dedup | feature | — | — | Core of the data model, not an add-on |
| **P1** | Google Messages: SMS + MMS + RCS | chat | ~10 | ✅ | mautrix-gmessages. The only way to reach RCS. See "Google Messages" below |
| **P1** | Hub + person view with the 1:1 / groups toggle | feature | — | — | See DATA-MODEL.md "Views" |
| P2 | Google Calendar ×N | calendar | — | own source | syncToken polling. Events become activities |
| P2 | Zoom ×N | meetings | — | own source | Deduplicated against calendar events. One unpublished OAuth app per Zoom account |
| P2 | iMessage (**macOS only**) | chat | — | n/a | beeper/platform-imessage (MIT) or chat.db + AppleScript |
| P2 | Generic IMAP / POP3 | email | — | own source | POP3 is polling-only with local read state |
| P2 | Signal | chat | 0 | ✅ (Rust libsignal) | Cross-build already proven |
| P2 | Discord | chat | 2 | ❌ | `megadiscord` bridgev2 port is WIP. ToS risk |
| P2 | LinkedIn | chat | 2 | not built, pure Go | Beeper already runs it on-device |
| P2 | Slack | chat | 0 | not built, pure Go | Token/cookie login |
| P2 | Device contacts (macOS, Android) | contacts | — | native | Extra glue for grouping |
| P2 | Cross-device sync of merges/pins | feature | — | — | Encrypted op logs over any blob store |
| P2 | Message blasts | feature | — | — | One message to many persons, each on their preferred channel. See "P2 features" |
| P2 | Incognito mode | feature | — | — | No read receipts or typing indicators go out |
| P2 | Send later | feature | — | — | Scheduled sends. Uses network-native scheduling where it exists |
| P3 | Instagram | chat | 0 | not built, pure Go | High breakage, no E2EE |
| P3 | LINE | chat | 0 | not built | Single session |
| P3 | X | chat | — | not built, pure Go | mautrix-twitter, XChat E2EE supported |
| P3 | Google Voice | chat | — | ❌ | Needs Electron. Mac-only might be possible with bundled Electron/Node |
| P3 | Native SMS read fallback (Android) | chat | — | native Kotlin | Read-only from Android's SMS database, for when gmessages is down. `most` never becomes the default SMS app |
| P3 | Google Chat | chat | — | ❌ | Bridge is stale Python; Go fork is pre-alpha |
| P3 | Teams | chat | — | not built | beeper/teams covers personal accounts only |
| P3 | NotificationListener fallback | chat | — | native | Read and reply for long-tail apps, no history |
| P2 | Cross-network group merging | feature | — | — | e.g. "Fords Adam Nadja Eve" exists on both WhatsApp and Messenger. Manual merge into one hub row |

## Phases

### Phase 0: de-risk spike (~1–2 weeks). Go or no-go.

1. Read tuimessenger's `matrixconn`, then write a minimal `localmx` that logs every MatrixAPI call
   and writes rooms and messages to SQLite.
2. Build a headless host (`cmd/mostd`) on macOS: log in to **Telegram** and then **WhatsApp**;
   receive, send and backfill.
3. Package it as an APK. Run it in a `specialUse` foreground service with a battery exemption on a
   real phone for 48 h. Measure latency after Doze, battery per day, RAM, and APK size.
4. Add **Messenger** last, as one new session left alone for days, because of Meta checkpoint risk.
5. **Google Messages pairing test**, only with the user's go-ahead, because it may disconnect
   Beeper's pairing. Pair `mostd` on the Mac and check whether Beeper's session stays active
   alongside it. The result decides where gmessages runs (see "Google Messages" under Phase 3).

**Exit criteria:**
- Messages arrive within seconds with the screen off for hours.
- The 3 chat networks cost under ~5% battery/day.
- No crash loops.

Plan B if Android background behaviour fails: push through the connectors' FCM hooks plus a tiny relay.

### Phase 1: core (~4–5 weeks)

- **Store and model** exactly as in DATA-MODEL.md:
  - person, identity, identity_key, conversation, item, item_identity, activity, activity_key, merge_op
  - FTS5
  - blobs
- `localmx` complete: reactions, edits, redactions, receipts, typing, media, backfill. Map portals to
  conversations, ghosts to identities, messages to items.
- **Sources:**
  - `gmail`, multi-account: XOAUTH2, IDLE, threads become conversations, SMTP send with correct
    threading headers, archive maps to removing the Inbox label. Also index `text/calendar` parts as
    activity keys, ready for P2.
  - `gcontacts`: People API connections → identity keys → auto-merge.
- **people/**: auto-merge on phone/email keys, name-similarity suggestions, and a manual merge/split
  op log.
- **api/**: schema-first typed JSON (generate the Kotlin types), with an event stream. Required
  queries: hub list, person timeline, channel view, search.
- Login flows: map bridgev2 `LoginProcess` steps (QR, cookies, input, webview) and OAuth flows onto
  generic UI steps (`bridgev2/unorganized-docs/login-step.schema.json`).
- Health per account: BridgeState and source errors become badges.
- `deps.lock` pins one mautrix monthly release set. A bump script runs the combo build.

### Phase 2: macOS app (~3 weeks)

- Compose Desktop UI:
  - hub list
  - **person timeline** with a source badge on each bubble, and reply defaulting to the last-used channel
  - channel view
  - compose
  - filters
  - login screens
  - merge/split UI
  - notifications
- The core runs in a login-item helper, so connections survive closing the window.

### Phase 3: Android app (~3 weeks)

- The same Compose UI. The core runs in the foreground service.
- MessagingStyle notifications with inline reply and per-source channels.
- Battery-optimization onboarding and a "connection doctor" screen.
- Google Messages pairing on the phone (see below).

#### Google Messages (P1): SMS, MMS and RCS

**Decision:** Google Messages stays the phone's default SMS app, and `most` reaches all texting
(SMS, MMS and RCS) through **mautrix-gmessages**, which uses Google Messages' "Messages for Web"
pairing. `most` never takes the default-SMS role, so RCS keeps working normally.

Facts the implementation must respect:
- **The phone relays everything.** Google Messages on the phone must be online, and every message
  passes through it, even when `most` runs on the Mac.
- **Login:** Google account cookies, then confirm by tapping an emoji on the phone. QR login no
  longer works. Map this onto the generic login-step UI (cookies via an embedded webview).
- **Pairing limits are [unverified].** Google Messages for Web likely allows only one *active*
  session at a time. That determines where gmessages can run:
  - **Phase 0 test** (ask the user first, because it may disconnect Beeper's pairing): pair a second
    web session and check whether both stay active.
  - If both stay active: run gmessages on the Mac and the phone, the same as the other networks.
  - If only one is active: run it on **one device only**. The default is the Mac, because the phone
    already has Google Messages itself. The Android app then shows a deep link into Google Messages
    for those threads. Revisit if this feels wrong in daily use.
- **Running it on the phone itself is a loop but works:** `most` on Android talks to Google's relay,
  which talks to Google Messages on the same phone. It is the only way to show RCS inside `most` on Android.
- **Migration:** Beeper Cloud currently holds the pairing. Switch in one step: unpair Beeper, then
  pair `most`.
- SMS/RCS identities are E.164 phone numbers, so they auto-merge with WhatsApp, Signal and Telegram
  identities that share the number.

**Native SMS read fallback (P3, Android):** read `Telephony.Sms`/`Mms` (`READ_SMS` plus a
`ContentObserver`) to show plain SMS when gmessages is disconnected. It is read-only, with no sending
and no default-SMS role. RCS is never visible this way.

**Phases 0–3 are the MVP and ship all P1 items.**

### Phase 4: P2 wave

- **Google Calendar** (`gcal` source):
  - `events.list` + syncToken polling.
  - Expand recurrences over the window −30 d … +90 d.
  - Activities and dedup as in DATA-MODEL.md.
  - An agenda strip at the top of the hub; events appear in attendees' person timelines.
- **Zoom** (`zoom` source):
  - One unpublished General OAuth app per Zoom account, or Server-to-Server OAuth if you own the account.
  - Poll upcoming meetings and occurrences.
  - Dedupe against calendar events on (meeting id, occurrence start).
- **iMessage on macOS**: the Swift helper feeds `ingest`. Handles are phone numbers and emails, so
  they merge into persons automatically.
- **IMAP / POP3** through the same email code (threading from `References`; POP3 polls with local
  read state).
- **Chat networks:** Signal, Discord, LinkedIn, Slack.
- Device contacts on macOS and Android.
- Cross-device sync of the merge-op log, pins and archive.
- Monthly upstream bump routine.
- Message blasts, incognito mode and send later. Details below.

#### P2 features

**Message blasts**: compose once and send to a list of persons (or groups).
- Each recipient gets an **individual 1:1 message** on that person's reply channel (last used,
  or chosen per recipient). Never one group.
- Supports `{first_name}` personalization. A preview lists the channel and resolved text per recipient.
- A blast is stored as `blast(id, body, created)` plus `blast_recipient(blast_id, person_id,
  channel_identity_id, item_id, status)`. The UI shows per-recipient delivery and read status, and
  can retry failures.
- **Ban safety is mandatory**, because Meta's WhatsApp and Messenger detect bulk sends:
  - Sends are throttled per network: randomized delays of tens of seconds, with a hard cap per hour.
  - A warning appears above about 20 recipients on Meta networks.
  - Never send to identities you have no prior conversation with.
  - Email recipients get individual emails, not one email with everyone in To/BCC.

**Incognito mode**: a global toggle plus per-conversation overrides.
- While on, `most` never forwards read receipts (`m.read` → network) or typing notifications. Chats
  are marked read only locally.
- When it is switched off, the user picks whether pending reads get sent or stay unsent.
- Caveats to surface in the UI:
  - Sending a reply implicitly marks the chat read on most networks (WhatsApp, Messenger).
  - Some networks (Telegram) show "online/last seen" from any active session, regardless of receipts.
    Check per connector whether presence can be suppressed (bridgev2 presence settings, plus
    Telegram's privacy settings).
- Email: incognito also blocks remote images (tracking pixels). That is the default anyway.

**Send later**: a scheduled message per conversation or person, also usable for blasts.
- **Prefer network-native scheduling** where it exists, so the send happens even if the device is
  off. Telegram supports scheduled messages server-side. Check per connector whether bridgev2
  exposes it **[unverified]**.
- Otherwise, the core schedules locally:
  - Store it in `scheduled_send(item draft, due_at, status)`.
  - Android wakes the foreground service with `AlarmManager.setExactAndAllowWhileIdle`
    (needs the `SCHEDULE_EXACT_ALARM` / `USE_EXACT_ALARM` permission). macOS uses a timer in the
    login-item helper.
- If the device was off or offline at the due time, send on the next start and mark the message
  "sent late", or ask first (user setting).
- Scheduled items show in the conversation as pending bubbles that can be edited, sent now or cancelled.
- Email: plain SMTP at the due time. Gmail's native schedule-send isn't available over IMAP/SMTP.

### Phase 5: P3 (only if wanted)

Instagram, LINE, X, Google Voice (Mac), Google Chat, Teams, native SMS read fallback, NotificationListener fallback.

## Current Beeper usage (snapshot 2026-11-22, via Beeper Desktop MCP)

| Network | Hosted in Beeper | Active chats (30 d) |
|---|---|---|
| Messenger | Cloud | ~13 (family groups, Marketplace) |
| WhatsApp | Cloud | ~12 |
| Google Messages | Cloud | ~10 |
| Telegram | Cloud | 2 (mostly the VocalCord bot) |
| Discord | Cloud | 2 |
| LinkedIn | **On-device** | 2 |
| Signal, Instagram, Slack, LINE | Cloud | 0 |

Beeper already merges one person's chats across 7 networks into one thread. `most` must at least match that.

### Running Beeper and `most` side by side during migration

| Network | Both logged in? |
|---|---|
| Telegram, Signal | Yes. Generous limits (Signal allows 5 linked devices) |
| WhatsApp | Yes. Each install takes one of the 4 linked-device slots |
| Messenger, Instagram | Yes, but each new session raises checkpoint risk. Add one device at a time, days apart |
| Google Messages | Probably not; likely single-active web pairing **[unverified]**. Switch in one step: unpair Beeper, pair `most` |
| LINE | No, single session |
| LinkedIn | Probably yes |

Telegram is the VocalCord notification channel. Logging `most` in there is fine, but don't log out
other sessions while testing.

## Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Meta account flags or bans | Lose an account | Human-like use, never automate sends, 2FA on, add sessions slowly |
| Android kills the service | Missed messages | Foreground service plus exemption, measured in Phase 0. FCM-hook relay as plan B |
| bridgev2 API churn breaks `localmx` | Bump pain | Pin one monthly release set; `localmx` is small |
| Linked-device and session limits | Logins kick each other out | Decide per network which devices host it |
| Google OAuth policy | Email, contacts or calendar login breaks | Own GCP project, In production. App-password fallback for mail |
| Zoom: unpublished apps work only inside their own account | Extra setup per Zoom account | One app per account, or Server-to-Server OAuth |
| Wrong auto-merges (shared family phone or email) | Mixed timelines | Auto-merge only on exact keys; easy split; a split is remembered and never re-merged |
| Dedup false positives (PMI reuse) | Unrelated meetings merged | Always key on zoom id **plus** occurrence start |
| Blasts look like spam to Meta | Account flagged or banned | Mandatory throttle and cap, only existing conversations, warnings for large blasts |
| Send-later misses its time (device off, Doze) | Late message | Network-native scheduling first; exact alarms; "sent late" marker |
| Binary size and RAM | Large APK | Strip; build tags to drop connectors; measure |
| AGPL | Can't ship closed source | Personal use; license `most` as AGPL |
| Maintenance | Ongoing time | Connectors stay upstream; we own localmx, sources, store and UI |

## Repository layout (to create beside `plan/`)

```
most/
  plan/            this folder (read-only reference for implementers)
  core/            Go module: api/, store/, people/, dedup/, localmx/, sources/{gmail,imap,pop3,gcontacts,gcal,zoom}/, cmd/mostd
  app/             Compose Multiplatform: shared/, android/, desktop/
  mac/             Swift helper: iMessage ingest, Contacts, menu bar, login item
  deps.lock        pinned mautrix release set
```

## Open questions

None at the moment. Phase 0 answers the Google Messages pairing question.
