# Roadmap

Phases 0–3 are the MVP and ship every P1 item. Only P1 is built until the MVP is done.

## Priorities

| Priority | Item | Kind |
|---|---|---|
| **P1** | Messenger | chat |
| **P1** | WhatsApp | chat |
| **P1** | Telegram | chat |
| **P1** | Gmail, several accounts | email |
| **P1** | Outlook (outlook.com and, where the tenant allows it, Microsoft 365), several accounts, with the user's own Entra app registration, at the user's request ([email.md](email.md#outlook-p1-at-the-users-request)) | email |
| **P1** | Person grouping and dedup | feature |
| **P1** | Google Messages: SMS, MMS and RCS | chat |
| **P1** | Hub, person view, contact profile and All activity | feature |
| **P1** | New conversation: start 1:1 chats and create groups | feature |
| **P1** | Merging the same group across networks (manual, with suggestions) | feature |
| **P1** | LinkedIn, pulled forward from P2 at the user's request | chat |
| **P1** | Slack, several workspaces, pulled forward from P2 at the user's request | chat |
| **P1** | Reddit chat and DMs, at the user's request ([chat-networks.md](chat-networks.md#reddit-p1)) | chat |
| **P1** | Matrix, several accounts on any homeserver, with end-to-end encryption and recovery-key verification, at the user's request ([matrix.md](matrix.md)) | chat |
| **P1** | Signal, as a linked device, pulled forward from P2 at the user's request | chat |
| **P1** | Discord, several accounts, pulled forward from P2 at the user's request | chat |
| **P1** | X (Twitter) DMs and X Chat, several accounts, pulled forward from P3 at the user's request ([chat-networks.md](chat-networks.md#x-p1)) | chat |
| **P1** | LINE through Beeper's connector, several accounts, pulled forward from P3 at the user's request ([chat-networks.md](chat-networks.md#line-p1)) | chat |
| **P1** | Google Chat through the community connector, several accounts, pulled forward from P3 at the user's request after the account risks were explained; cookies only in the secret store ([chat-networks.md](chat-networks.md#google-chat-p1)) | chat |
| **P1** | Instagram DMs, several accounts, pulled forward from P3 at the user's request ([chat-networks.md](chat-networks.md#instagram-p1)) | chat |
| **P1** | XMPP (Jabber), several accounts, at the user's request; unencrypted, OMEMO later ([xmpp.md](xmpp.md)) | chat |
| **P1** | Bonjour chat (link-local XMPP) with nearby clients on the same Wi-Fi, opt-in, at the user's request ([xmpp.md](xmpp.md#bonjour-chat)) | chat |
| **P1** | Incoming calls: notify and hand off to the network's app | feature |
| **P1** | Phone call history on Android, in each person's timeline (at the user's request) | calls |
| **P1** | Quick Share arrivals on Android (AirDrop too, through Quick Share's interoperability), a thread per sending device, at the user's request ([nearby-share.md](nearby-share.md)); AirDrop arrivals on the Mac later | files |
| **P1** | Send later, scheduled on the device | feature |
| **P1** | Requests: message requests, friend requests and invitations, at the user's request ([requests.md](requests.md)) | feature |
| **P1** | Several accounts per network (two WhatsApp numbers, two Telegram accounts) | feature |
| **P1** | Drafts in every composer, kept on the device | feature |
| **P1** | Chat snooze: hide a chat until a time, then notify | feature |
| **P1** | Archive and the Archived filter (local only) | feature |
| **P1** | User labels on chats and people, with label filters | feature |
| **P1** | Broadcasts, throttled, with review and confirm | feature |
| **P1** | Incognito: no read receipts or typing sent, on every network | feature |
| **P1** | Contact directories per account, people search with live network results, and the People directory ([directory.md](directory.md)) | feature |
| **P1** | Profiles (Work, Personal): switcher, ambiguity resolution and per-profile notifications, pulled forward at the user's request | feature |
| **P1** | GitHub, several accounts: notifications, issues, pull requests and discussions as threads, and repositories as profile members, at the user's request ([github.md](github.md)) | code |
| **P1** | IRC, direct (Libera.Chat, OFTC, other servers) or through the user's bouncer (soju, ZNC), at the user's request ([irc.md](irc.md)) | chat |
| **P1** | Bitchat nearby mesh, opt-in: public mesh chat and private messages over Bluetooth LE, at the user's request ([bitchat.md](bitchat.md)) | chat |
| **P1** | LocalSend, opt-in: receive files and text from devices on the same Wi-Fi after an Accept, and send files to them from a device's thread or the share sheet, at the user's request ([localsend.md](localsend.md)); Android first, macOS later | nearby |
| **P1** | KDE Connect on the local network, opt-in: pairing, shared files, links and text, pings and the computer's notifications, one conversation per paired computer, at the user's request ([kdeconnect.md](kdeconnect.md)) | chat |
| **P1** | Phone calendar on Android: events in the people's and groups' threads, surfacing an hour before, Join and optional event reminders, pulled forward at the user's request ([calendar-meetings.md](calendar-meetings.md)) | calendar |
| **P1** | Graph, on by default with every source on, at the user's request ([graph.md](graph.md)): facts with sources, the source registry, on, paused and delete; on the profile: stories and statuses (WhatsApp, Telegram) played in mux's viewer, About, life events, Keep in touch and a connections graph; birthday and in-town notifications; moments in threads, inbox lifts and story rings; the world map with zoom clustering; circles and Who do I know at… in hub search; facts from message and email text; network email pointers, event emails and calendar feeds; Telegram birthdays | feature |
| P2 | Graph's remaining steps ([plan/graph.md](plan/graph.md#12-rollout)): the Android notification listener as a pointer source, Telegram stories and birthdays (not reachable through the connector), metadata-only presence (amber, each network on the user's say-so), the LinkedIn DMA portability API (needs the user's own LinkedIn developer app), an offline vector basemap, a local model for extraction, and macOS | feature |
| **P1** | Tracking: deliveries, flights and bookings from emails (schema.org markup and known senders, DMARC-gated) and texts, one chat each with a status card, reminders, optional live updates with the user's own keys, past trips as archived chats, and a two-year backfill with a targeted server lookback, at the user's request ([tracking.md](tracking.md)) | tracking |
| **P1** | One-time codes from texts, emails and chats: a notification with Copy, an in-app banner and opt-in automatic copying, at the user's request ([views.md](views.md#one-time-codes)) | feature |
| **P1** | Connect: show and scan QR codes for every network, and share a contact's codes, at the user's request ([views.md](views.md#connect)) | feature |
| **P1** | The mux assistant, pulled forward at the user's request ([mux-ai.md](mux-ai.md)): the assistant as an account with one chat, ChatGPT sign-in and OpenAI-compatible keys, approvals in the chat, and device-local event rules with background turns (phases 0–2; endpoint OAuth is phase 3) | feature |
| P2 | Google Calendar API, several accounts (deferred: the phone calendar covers synced accounts) | calendar |
| P2 | Phone calendar on macOS (EventKit) | calendar |
| P2 | Zoom, several accounts | meetings |
| P2 | iMessage (macOS only) | chat |
| P2 | Generic IMAP and POP3 | email |
| P2 | Device contacts on macOS and Android | contacts |
| P2 | Cross-device sync of merges, pins and archive | feature |
| P2 | Per-conversation Incognito overrides, network-native send later | feature |
| P2 | Matrix: native OAuth 2.0 login (MAS), emoji and QR device verification, invites, spaces as labels | chat |
| P2 | On-device voice-note transcription and translation | feature |
| P3 | Google Voice, Teams | chat |
| P3 | Native SMS read fallback (Android) | chat |
| P3 | NotificationListener fallback (Android) | chat |

## Phase 0: de-risk spike (1–2 weeks), a go/no-go gate

1. Write a minimal `localmx` that logs every MatrixAPI call and writes rooms and messages to SQLite.
2. Build the headless host `cmd/mostd` on macOS. Log in to Telegram, then WhatsApp; receive, send
   and backfill.
3. Package it as an APK running in a `specialUse` foreground service with a battery exemption, on
   the test phone, for 48 hours. Measure latency after Doze, battery per day, RAM and APK size.
4. Add Messenger last, as one new session left alone for days.
5. With the user's go-ahead only, run the Google Messages pairing test: pair `mostd` on the Mac and
   check whether Beeper's session stays active alongside it.

The measurements are reported to the user before any later phase starts.

**Exit criteria**, measured on the test phone, a Samsung Galaxy S23 Ultra:

- Messages arrive within seconds with the screen off for hours.
- The three chat networks together cost under about 5% battery per day.
- There are no crash loops over 48 hours.

## Phase 1: core (4–5 weeks)

- The store and the model exactly as in [data-model.md](data-model.md), with FTS5 and blobs.
- `localmx` complete, as in [chat-networks.md](chat-networks.md).
- The `gmail` and `github` sources, with Outlook in the `gmail` source.
- The `people` component.
- The schema-first API with its event stream and required queries.
- Login flows and account health.
- `deps.lock` and the bump script.

## Phase 2: macOS app (3 weeks)

The Compose Desktop UI with every shared screen and notifications, and the core in a login-item
helper (see [apps.md](apps.md)).

## Phase 3: Android app (3 weeks)

The same Compose UI with the core in the foreground service, MessagingStyle notifications,
battery onboarding, the background checks, and Google Messages on the phone where it runs there.

## Pulled forward

The user pulled LinkedIn and Slack forward from P2, so they are built now, beside the MVP networks.
They need no measurement gate of their own: each is one more pure Go connector on the shared
release set, logged in by the user on the phone (see
[chat-networks.md](chat-networks.md#linkedin-p1) and [chat-networks.md](chat-networks.md#slack-p1)).

The user also asked for Reddit chat as P1. Reddit Chat is Matrix, so `mux` adds it with its own
small connector on mautrix-go's Matrix client, logged in by the user in the webview (see
[chat-networks.md](chat-networks.md#reddit-p1)). It needs no measurement gate of its own.

The user also asked for Matrix: the user's own accounts on any homeserver (see [matrix.md](matrix.md)).
It is `mux`'s own connector on mautrix-go's client, like Reddit's, plus mautrix-go's pure-Go
end-to-end encryption, so it adds no module and no measurement gate. The user signs in with a
password or single sign-on and verifies the device with the account's recovery key.

The user also pulled Signal forward from P2. It is one more connector on the shared release set,
logged in by the user as a linked device from the Signal app on the phone (see
[chat-networks.md](chat-networks.md#signal-p1)). Unlike the others it links the Rust
`libsignal-ffi`, built from source by the build scripts.

The user also pulled Instagram DMs forward from P3. Its connector, `igconnector`, is in the
mautrix-meta module Messenger already uses, so it adds no module and no measurement gate. The user
logs in on instagram.com in the webview, as one new Meta session added alone, days apart from the
others (see [chat-networks.md](chat-networks.md#instagram-p1) and [safety.md](safety.md)).

The user also asked for GitHub as P1. It is a native source that polls GitHub's REST API with the
user's own token (see [github.md](github.md)), so it needs no connector and no measurement gate.

The user also asked for calendar integration, so the phone's calendar on Android is built now (see
[calendar-meetings.md](calendar-meetings.md#phone-calendar-on-android-p1)). It reads the calendars
the phone already syncs, so it needs no sign-in, scope or cloud setup. Google Contacts is dropped:
phone contacts carry the Google contacts the phone syncs (see [contacts.md](contacts.md)). The Google
Calendar API is deferred indefinitely, since it would need an own OAuth client, and Zoom stays P2; [plan/zoom.md](plan/zoom.md) holds the Zoom plan, on hold.

The user also asked for Bitchat. It is a native peer on the Bluetooth mesh (see
[bitchat.md](bitchat.md)): a Go protocol core and a Kotlin radio helper, with no account, server or
cloud setup. It is opt-in and off by default; its battery cost in Always mode is measured on the
test phone before that mode is recommended. Couriers, the Nostr fallback, files and voice are phase 2.

The user also asked for LocalSend (see [localsend.md](localsend.md)): a Go peer of the open LocalSend
protocol v2 on the local network, with no account, server or cloud setup. It is opt-in and off by
default, and every incoming transfer waits for the user's Accept. Android comes first; the macOS app
gets it later from the same core.
The user also asked for KDE Connect. `mux` is its own KDE Connect device on the local network (see
[kdeconnect.md](kdeconnect.md)), beside the official Android app if that is installed: the protocol
runs in Go in the core, and the Android app only holds a Wi-Fi multicast lock while it runs. It is
opt-in and off by default. Clipboard sync, mDNS and the other plugins are phase 2.

The user also asked for IRC. IRC is simple and open, so `mux` adds it with its own small
connector on ergochat/irc-go (see [irc.md](irc.md)), with no account to create and no cloud setup.
Direct connections stay open only while `mux` is open, because IRC needs a live connection; the
user's own bouncer (soju or ZNC) is recommended for history while the phone sleeps. Its battery cost
with Always on is measured on the test phone before that choice is recommended for direct
connections.

The user also asked for XMPP and Bonjour chat (see [xmpp.md](xmpp.md)). XMPP is one more
connector, the community mautrix-xmpp on the shared release set, logged in with a JID and password;
it ships without OMEMO, which waits for a maintained Go implementation. Bonjour chat is `mux`'s own
small connector on the same XMPP stack, with no account or server; it reaches only the few clients
that still speak it, such as Pidgin, and says so. Neither needs a measurement gate; Bonjour's Always
mode is measured on the test phone before it is recommended.

The user also asked for Graph (see [graph.md](graph.md)), and for all of its green steps. They are
built now and shown where the person already is (the profile, the thread, the hub row, a
notification), with a world map in the rail and people found by city, employer, group and
circle in hub search. Graph and every source are on
by default, at the user's request; each has a switch. The only requests Graph adds are Telegram's
story and birthday calls on the existing Telegram connection, within Telegram's limits, map tiles
(as location messages already load them) and the calendar feeds the user adds. The steps that need the user's own developer app, an amber request or an
unreachable connector API stay in [plan/graph.md](plan/graph.md).

The user also asked for Connect, a LinkedIn-style QR screen that shows the user's code for one network
while it scans any code (see [views.md](views.md#connect)). It runs on the device: CameraX with ML
Kit's bundled barcode model, and QR codes drawn by the app.

## Phase 4: P2 wave

Every P2 item, plus a monthly routine that bumps the pinned upstream release set.

## Phase 5: P3

P3 items, only if wanted.
