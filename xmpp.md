# XMPP and Bonjour chat

`mux` speaks XMPP twice: as a client of the user's own XMPP (Jabber) accounts, and as a serverless
Bonjour chat peer on the local network (link-local XMPP, XEP-0174). Both are **P1** at the user's
request (see [roadmap.md](roadmap.md#pulled-forward)), and both are built on the same XMPP stack:
mellium.im/xmpp and the stanza types of the XMPP connector.

## XMPP

### Why this path

| Option | Verdict |
|---|---|
| **keplersj/mautrix-xmpp** (bridgev2, MIT, v0.2.1, 2026-11-12) | **Chosen.** A bridgev2 connector on mellium.im/xmpp v0.23.0 that covers every XEP `mux` needs (below), builds unmodified on the release set's mautrix-go v0.33.0, and is tested upstream against Prosody. `mux` embeds it like the other connectors and adapts only its config |
| A connector of `mux`'s own on mellium.im/xmpp | More code for the same features; kept for if the community connector stalls |
| xmppo/go-xmpp (BSD-3) | A single client file with no IQ correlation and no MUC, MAM or bookmark helpers |

mautrix-xmpp is a young, single-maintainer project (first release 2026-10-20) **[unverified long-term
maintenance]**. It is pinned in `deliverable/deps.lock` and moved only with its own build and tests.
mellium.im/xmpp (BSD-2) is maintained and fixes security issues in its releases.

### Login

One flow, **JID and password**, through the generic login UI (see
[login-and-health.md](login-and-health.md)):

- The step asks for the XMPP address (`user@example.org`), the password, and an optional server
  address (`host:port` for STARTTLS or `tls://host:port` for direct TLS) for servers without DNS SRV
  records. Its instructions say that `mux` connects as one more client of the account and that
  messages are not end-to-end encrypted in `mux`.
- The connector finds the server through `_xmpps-client._tcp` and `_xmpp-client._tcp` SRV records,
  else the domain on port 5222. TLS is mandatory, and the certificate must match the JID's domain
  under the system's roots; there is no plaintext or unverified fallback. Authentication is SASL
  SCRAM-SHA-256 or SCRAM-SHA-1 (with channel binding where offered), and PLAIN only over TLS.
- Before the account is saved, the connector logs in once with a throwaway session; a wrong password,
  an untrusted certificate or an unreachable server is reported on the step.
- The account is `xmpp:<bare JID>`, named by the JID. Several accounts work at once. The password is
  kept in the login's metadata in the core's database, like other connectors' session tokens, and is
  sent only to the server during SASL; it is never logged.
- `mux` binds its own resource, `most.<random>`, so the user's other clients see it as one more
  device. Removing the account in `mux` never changes anything on the server.

### What is bridged

| Feature | XEP | In | Out |
|---|---|---|---|
| Contacts (names, avatars) | roster, XEP-0054 | yes | — |
| 1:1 chats | RFC 6121 | yes | yes |
| Group chats, from the bookmarks set to autojoin | XEP-0045, XEP-0402 (XEP-0048 fallback) | yes | yes |
| History on first sight and catch-up after a reconnect | XEP-0313 MAM | yes | — |
| Copies of messages sent from the user's other clients | XEP-0280 Carbons | yes | — |
| Acks and re-sending of unacknowledged messages | XEP-0198 Stream Management | yes | yes |
| Delivery receipts | XEP-0184 | yes | 1:1 |
| Read markers | XEP-0333 | yes | yes |
| Typing | XEP-0085 | yes | 1:1 |
| Corrections | XEP-0308 | yes | yes |
| Reactions | XEP-0444 | yes | yes |
| Replies, retractions | XEP-0461, XEP-0424 | yes | yes |
| Files and images | XEP-0363 HTTP Upload, XEP-0066 links | yes | yes |

- Each 1:1 chat is a `dm` conversation with the contact's bare JID; each group chat is a group.
- Contacts are identities on network `xmpp`, keyed by the bare JID. A JID looks like an email address
  but is not a mailbox, so it yields no `email` key; contacts join persons by name suggestion or a
  manual merge (see [people.md](people.md#merge-rules)).
- XEP-0198 session resumption is not done: a reconnect binds a new session, re-sends unacknowledged
  messages and catches up from MAM. Without MAM on the server there is no history and no catch-up.
- Not bridged: group private messages, joining or creating group chats from `mux`, contacts'
  status text, answering subscription requests, PEP avatars, voice or video (Jingle), and XEP-0080 user
  location in either direction (see [location-sharing.md](location-sharing.md#xmpp)).

### Encryption (OMEMO)

`mux` ships XMPP **unencrypted between the server and `mux`**, and says so on the login step:

- OMEMO-encrypted messages (`eu.siacs.conversations.axolotl`, `urn:xmpp:omemo:2`) and OpenPGP
  messages are not decrypted. Each shows a notice to read it in the user's XMPP app.
- No Go OMEMO is viable now (November 2026). codeberg.org/mellium/omemo has had no commit since
  2023-08; meszmate/xmpp-go's `crypto/omemo` (OMEMO v2) and jim-ww/omemo-go (v0.1.4) are young and
  unaudited, and most clients (Conversations, Monal, Gajim) still speak legacy OMEMO 0.3, so both
  versions would be needed **[unverified interoperability]**. libomemo-c through cgo is GPL-3 C code
  **[unverified licence fit]**. `mux` hand-rolls no cryptography.
- OMEMO is a follow-up (see [Follow-ups](#follow-ups)). It needs a maintained Go library, a device
  list and bundle publication over PEP, and trust UI.

### Receipts, typing and Incognito

- Read markers and typing go out only when `localmx` hands them to the connector, which follows the
  receipt and typing controls. A confirmed post can release its earlier read marker while
  Incognito is active. See [Incognito](chat-networks.md#incognito).
- Delivery receipts (XEP-0184) are answered when a contact asks, except in Incognito or in a chat
  kept in Incognito (see [Incognito and presence](safety.md#incognito-and-presence)).
- Outside Incognito the session sends available presence and joins the bookmarked group chats,
  in the background too: the server delivers 1:1 messages only to an available session. Roster
  contacts' presence then feeds the online tier (see
  [Contact presence](chat-networks.md#contact-presence)).
- In Incognito the session is quiet. It sends no presence, joins no group chats and answers no
  receipt requests. Where the server advertises XEP-0186, the session sends the invisible command
  (`probe='false'`), so the server routes 1:1 messages to it without broadcasting presence.
  Otherwise the server keeps new 1:1 messages for later. In both cases `mux` reads the account's
  archive and each bookmarked room's archive (MAM) every minute; without invisibility messages
  arrive up to a minute late. A room without MAM delivers nothing until Incognito ends. Turning
  Incognito on or off replaces the session. Ending the old one tells contacts and joined rooms
  the user went offline or left; the new one catches up from the archives as after a reconnect.
- The `mux` fork of the connector (`github.com/muxmuxmux/mautrix-xmpp`) adds the quiet session,
  the receipt gate and contact presence. Everything else is upstream v0.2.1.

### Connection and battery

- The connector holds one TCP connection per account in the foreground service. It pings the server
  every 4 minutes (the connector's default is 60 seconds); Stream Management acks and the MAM catch-up
  cover what a dead connection missed. Push (XEP-0357) needs an app server, so it is not used.
- Reconnects back off from 2 seconds to 5 minutes. A rejected password turns the account red with
  "log in again" and stops reconnecting; network and TLS errors keep it amber and retry.

### What the user needs to log in

An XMPP account on any server, its JID and its password. Servers that need an app password for
third-party clients take that instead. Nothing is created on the server.

## Bonjour chat

### Feasibility

- **Protocol:** XEP-0174, serverless messaging. Each client advertises a `_presence._tcp` DNS-SD
  service over mDNS with TXT records for its name and status, and peers open plain XML streams to
  each other over TCP, with no server, no TLS and no authentication.
- **Who still speaks it:** Apple's Messages app no longer does. iChat introduced Bonjour chat and
  Messages kept a Bonjour account for a while, but Messages dropped Bonjour, AIM and Jabber accounts
  by macOS Mojave (10.14, 2018); one report places the Bonjour removal at High Sierra (10.13)
  **[unverified exact version]**. Pidgin 2 still ships its Bonjour protocol (with Avahi on Linux and
  Apple's Bonjour service on Windows), and Adium's last release (1.5.10.4) still has one
  **[unverified on current macOS]**. Few people run either now.
- **Verdict:** almost nobody is reachable this way, which `mux` says on the setup step. It is built
  anyway because it is cheap on top of the XMPP stack: under two thousand lines, no new module, and no
  account, server or cloud setup.
- **Android:** feasible. Multicast needs a `WifiManager.MulticastLock` and the
  `CHANGE_WIFI_MULTICAST_STATE` permission (a normal permission, granted at install). Go's
  `net.Interfaces` fails on Android 11 and later (golang/go#40569), so the app hands the core the
  Wi-Fi interface and its addresses. Sharing port 5353 with Android's own mDNS responder through
  `SO_REUSEADDR` and `SO_REUSEPORT` is **[unverified on the test phone]**; without it Bonjour can
  browse but not advertise, and the log says so.

### What the user sees

- **Accounts** lists Bonjour under **Add a network**. Its setup step explains what it reaches, its
  privacy cost and its battery cost (below), then asks for the name people on the Wi-Fi will see (up
  to 32 characters) and **When**: **Only while mux is open** (the default) or **Always, also in the
  background**.
- Bonjour has at most one account, `bonjour:local`, named by that name. Setting it up again changes
  the name or the mode and keeps this device's instance name.
- Each peer that writes, or that the user writes to, is a `dm` conversation, titled with the peer's
  nickname, else its first and last name, else the user part of its instance name. Peers are
  identities on network `bonjour` keyed by their instance name, with no keys, so they join persons
  only by name suggestion or a manual merge.
- New conversation finds peers nearby now by name or instance name; a peer that is not nearby
  cannot be written to, and the send fails with "not nearby".
- Bonjour has no Connect code: its instance names are local and change with the device.
- **Icon:** with colour icons on, Bonjour shows Apple's Bonjour mark, a bitmap the project owner
  supplied, bundled unaltered on white (Wikipedia lists the file as non-free; its source and checksum
  are in `deliverable/deps.lock` and NOTICE). The one-colour icons and the notification icon keep
  `mux`'s own glyph, a speech bubble with two radio arcs. Its network colour is amber #F57C00, clear
  of Reddit's orange.

### Protocol

- **This device's instance** is `<name>@most-<6 hex>`: the name in lowercase letters, digits and
  dashes, and a random host label made once. Its records are the PTR of `_presence._tcp.local.`,
  the SRV (the listening port, host `most-<hex>.local.`), the TXT (`txtvers=1`, `1st`, `last`,
  `nick`, `status`, `msg`, `port.p2pj`, `node=most`, `ver`) and the A records of the Wi-Fi
  addresses. TTLs are 120 seconds for the SRV and A records and 75 minutes for the others.
  `status` is `avail`, or `away` in Incognito; turning Incognito on or off announces the changed
  record at once (see [Incognito and presence](safety.md#incognito-and-presence)).
- **mDNS** is `mux`'s own small responder and browser on golang.org/x/net's DNS codec and multicast
  sockets, for this one service. The Go mDNS libraries (hashicorp/mdns, grandcat/zeroconf) list
  interfaces through netlink, which Android refuses. It announces at once, after 1 and 3 seconds,
  queries for `_presence._tcp` at the same times and then every minute, asks for a peer's missing SRV,
  TXT or address, answers questions about its own records (with known-answer suppression for the PTR,
  unicast answers when asked, and legacy unicast answers to one-shot queries from other ports), drops
  peers whose records expire, and sends a goodbye (TTL 0) when it stops. It does not probe for name
  conflicts; the random host label makes one unlikely. IPv4 only.
- **Streams:** a peer that connects sends its stream header; `mux` answers with its own (and empty
  stream features when the peer speaks XMPP 1.0). A peer is known by its header's `from` when that
  names a peer seen on mDNS, else by its address when only one peer is there. `mux` opens a stream
  itself when it writes first, and both sides send on whichever stream is open. One stanza is capped
  at 256 KiB; a stream idle for 10 minutes closes.
- **Stanzas** are the XMPP connector's own types: text messages (with `/me` as an emote), delivery
  receipts (XEP-0184, answered when asked outside Incognito), chat markers (XEP-0333), typing (XEP-0085, sent only on an
  open stream), corrections (XEP-0308) and reactions (XEP-0444). Pidgin's XHTML-IM copy and legacy
  `jabber:x:event` elements are ignored. Files, images and group chats are not supported.
- Read markers and typing follow the receipt policy, as on every network.

### Running only while it is needed

- The app's local-network hook asks the core whether a network wants the Wi-Fi link
  (`lan.status`; see [core-api.md](core-api.md)) at start and whenever an account changes. While
  Bonjour has an account, the phone is on Wi-Fi, and the app is on screen or within the grace period
  after leaving it (see [battery.md](battery.md#nearby-features-after-leaving-the-app)), or the mode is Always, it
  holds the multicast lock and hands the core the Wi-Fi interface, its index and its IPv4 addresses
  (`lan.link`). Otherwise it takes the link away and releases the lock.
- With the link, the connector listens on a free TCP port, advertises and browses. Without it,
  Bonjour sends its goodbye, closes every stream and the listener, and the account reads "Paused until
  mux is open on Wi-Fi".
- **Battery:** the default mode costs nothing while `mux` is closed. Always mode keeps the multicast
  lock held in the background, which keeps the Wi-Fi radio receiving multicast traffic; its cost is
  measured on the test phone before it is recommended.
- On macOS the same `lan.link` call will come from the Mac app (later).

### Privacy

The setup step states these before Bonjour is turned on:

- Everyone on the Wi-Fi can see the chosen name, this phone's address and that it runs `mux`.
- Messages travel unencrypted over the local network, and a peer's name is only a claim: anyone on
  the network can advertise any name.

## Tests

- `core/networks/xmpp_test.go`: the XMPP network's registration and config, its login step, and a
  login through the bridge against an in-process fake XMPP server that offers STARTTLS with an
  untrusted certificate: the connector refuses it and saves no account. A full fake-server session
  needs the connector to trust a test CA, which it reads only from the system roots
  (`SSL_CERT_FILE`, which macOS ignores), so the message flows rely on the connector's own tests and
  its Prosody integration test.
- `core/networks/bonjour`: mDNS discovery, TXT parsing, goodbyes and legacy queries on an in-memory
  multicast network; a real mDNS round trip on the loopback interface where the machine allows it; and
  the connector in a bridge with a Pidgin-like peer: a raw-XML message with XHTML and legacy events,
  the delivery receipt, a reply on the same stream, a correction and a reaction, dialling a peer,
  "not nearby", and stopping when the link goes.
- `core/api`: `lan.status` and `lan.link` with no Bonjour account.
- Shared UI tests: when the app hands over the link, and XMPP's Connect code.

## Follow-ups

- OMEMO, once a maintained Go implementation of both OMEMO 0.3 and v2 exists.
- XEP-0198 resumption, group chats joined from `mux`, presence.
- Bonjour on macOS through the Mac app, IPv6, and file transfer.
