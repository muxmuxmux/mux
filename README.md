# mux

*mux* is a personal unified inbox for Android and macOS. Chats, several email
accounts, address books, calendars and Zoom meetings appear in one list, grouped by **person**, like
the BlackBerry Hub. Clicking a person shows everything that involves them, across every network, in
one timeline.

Website and downloads are at [getmux.app](https://getmux.app).

Every connection runs on the device. There is no `mux` server and no Matrix homeserver. Each device
fetches from every source itself, the way Beeper's on-device mode does.

## Goals

- One hub list that mixes chats, email threads, GitHub threads, tracked deliveries and flights and,
  later, calendar events and meetings.
- A person-centric view: one person's WhatsApp, Messenger, SMS/RCS, Telegram, emails, iMessages,
  events and meetings in one timeline, with each per-channel conversation still reachable.
- No duplicates across sources. A calendar event, its Zoom meeting and the invitation email are one
  item.
- Everything is stored locally on each device, and the model behaves the same on Android and macOS.
- `mux` at least matches Beeper's cross-network merging of one person's chats.

## Non-goals

- No hosted backend and no relay in v1.
- `mux` never becomes Android's default SMS app.
- No automated or bulk sending outside the throttled, user-initiated broadcast feature.

## Documents

- [architecture.md](architecture.md): the Go core, the two ingestion paths, components and
  repository layout.
- [core-api.md](core-api.md): the C ABI and the JSON request/event API between the UI and the core.
- [data-model.md](data-model.md): the local store: accounts, identities, persons, conversations,
  items, activities, storage and secrets.
- [people.md](people.md): grouping identities into persons: auto-merge, suggestions, manual
  merge and split.
- [dedup.md](dedup.md): activities, the cross-source deduplication of events, meetings and invites.
- [views.md](views.md): threads, the hub list, the person view and the channel view.
- [talk-mode.md](talk-mode.md): hands-free Talk mode: hold to talk, replies read aloud.
- [chat-networks.md](chat-networks.md): bridge networks through mautrix bridgev2 and `localmx`,
  including Google Messages.
- [steam.md](steam.md): Android Steam Friends direct messages and Steam Guard QR sign-in.
- [networks.md](networks.md): every network's surfaces and capabilities, the two tables that
  declare them, the checklist for adding a network, the audit and its known gaps.
- [email.md](email.md): Gmail and Outlook, and later generic IMAP and POP3.
- [sender-logos.md](sender-logos.md): company logos as email senders' pictures: Gmail's DMARC
  verdict, BIMI with mark certificates, opt-in website icons and the domain heuristic.
- [outlook-setup.md](outlook-setup.md): registering the Microsoft Entra app that Outlook's sign-in
  needs.
- [contacts.md](contacts.md): device address books, which also carry Google contacts.
- [phone.md](phone.md): the phone's own call history on Android, in each person's timeline.
- [nearby-share.md](nearby-share.md): files received by Quick Share (and AirDrop through Quick Share)
  as threads per sending device; AirDrop arrivals on the Mac later.
- [google-photos.md](google-photos.md): Google Photos Takeout exports, downloaded and read as a
  stream for their metadata only: people's names, when and where, for suggestions and Graph.
- [data-exports.md](data-exports.md): optional account import setup and the data read from a provider export.
- [directory.md](directory.md): each chat account's contact directory, provenance, sync limits and
  people search across networks.
- [calendar-meetings.md](calendar-meetings.md): Google Calendar and Zoom.
- [shopping.md](shopping.md): orders, returns and refunds, store and marketplace messages and
  price watches, from emails and texts, built on Tracking.
- [github.md](github.md): GitHub notifications, issues, pull requests and discussions as threads.
- [tracking.md](tracking.md): deliveries, flights and other bookings found in emails and texts, one
  chat each with a status card, optional live updates, reminders, past trips and a two-year backfill.
- [requests.md](requests.md): message requests, friend requests and invitations per network, and
  the Requests view.
- [imessage.md](imessage.md): iMessage on macOS.
- [matrix.md](matrix.md): the user's own Matrix accounts on any homeserver, with end-to-end
  encryption and verification by recovery key.
- [bitchat.md](bitchat.md): Bitchat, the opt-in Bluetooth mesh for nearby chats without internet.
- [xmpp.md](xmpp.md): XMPP (Jabber) accounts, and Bonjour chat with nearby clients on the same Wi-Fi.
- [localsend.md](localsend.md): LocalSend, opt-in file and text sharing with devices on the same Wi-Fi.
- [kdeconnect.md](kdeconnect.md): KDE Connect, the opt-in local-network link to the user's computers.
- [irc.md](irc.md): IRC servers and bouncers (soju, ZNC): channels and queries, history and the
  battery cost of a live connection.
- [login-and-health.md](login-and-health.md): login flows and per-account health.
- [apps.md](apps.md): the Compose Multiplatform UI, the macOS app and the Android app.
- [website.md](website.md) describes the public website, downloads and hosting.
- [battery.md](battery.md): the wake policy (how often the phone wakes, and why), Settings → Battery &
  background and the wake history.
- [diagnostics.md](diagnostics.md): the on-device health recorder (slow calls, slow frames, crashes,
  reconnects, battery drain) and Settings → Developer → Performance & battery.
- [graph.md](graph.md): Graph, the optional on-device layer of facts about people, their sources,
  shown on each person's profile (stories and statuses, facts, life events, connections), as
  birthday notifications, and on a world map.
- [outbound.md](outbound.md): broadcasts, incognito mode and send later.
- [location-sharing.md](location-sharing.md): live locations: what each connector bridges, the
  live card in chats, live positions on the Map, and sharing a live location where the network
  keeps it moving (Telegram, Matrix), with one-time locations elsewhere.
- [suggested-replies.md](suggested-replies.md): Android's smart replies on notifications, and the
  replies learned on the device from the user's own short messages (on by default), shown in chats
  and notifications only when the model is confident.
- [sync.md](sync.md): syncing user-curated state between devices.
- [links.md](links.md): opening links, the long-press link sheet, the on-device checks for
  suspicious links and the optional Google Safe Browsing check.
- [mux-ai.md](mux-ai.md): the mux assistant, added as an account: one contact and one chat,
  ChatGPT sign-in or an OpenAI-compatible key, private Mux tools with approvals in the chat,
  prompt-injection rules, and device-local event rules with background turns.
- [phone-tools.md](phone-tools.md): device facts and user-approved device actions for the on-device
  mux assistant, through a private registry that never reaches the network.
- [safety.md](safety.md): account safety, session limits and running beside Beeper.
- [mcp-server.md](mcp-server.md): the optional Mux MCP server: scoped tools for MCP clients over
  local HTTPS, reviewed writes, client activity chats and the shared tool broker.
- [roadmap.md](roadmap.md): priorities, phases and exit criteria.

## Priorities

Every feature carries a priority:

- **P1** is the MVP and is built first.
- **P2** is the second wave.
- **P3** is built only if wanted.

[roadmap.md](roadmap.md) lists every source and feature with its priority.

## License

Mux original code: Copyright (C) 2026 Matus Faro. See [COPYRIGHT](out/COPYRIGHT).

`mux` is licensed under **AGPL-3.0**, because it links the AGPL-licensed mautrix bridges.
mautrix-go and whatsmeow are MPL-2.0, and beeper/platform-imessage is MIT; all are compatible.
Settings → About links the source code and lists every bundled component with its licence (see
[views.md](views.md#about)); `out/NOTICE` holds the same list in text.
