# Networks catalogue (2026-11-23)

A living catalogue of every account and network type `most` has, plans, or could support, with
implementation notes, to pick what comes next. This is research in `plan/`, not the contract: the
root docs ([roadmap.md](../roadmap.md), [chat-networks.md](../chat-networks.md),
[email.md](../email.md), [contacts.md](../contacts.md)) decide behaviour.

**How this was checked.** The "what we have" columns come from the root docs, `deliverable/deps.lock`
and `deliverable/core/networks` / `deliverable/core/sources` on `main` at 4863fe1. Everything about
third-party networks comes from earlier research in [RESEARCH.md](RESEARCH.md) and
[beeper-chesly-features.md](beeper-chesly-features.md), plus general knowledge as of late 2026.
None of it was re-fetched for this document. Anything not confirmed in a primary source is marked
**[unverified]**, and should be checked (repo activity, licence, API terms) before code depends on
it. Repo activity in particular moves monthly.

Legend:

- **Status:** `shipped` (code on main), `P1-wip` (P1, being built), `P1`, `P2`, `P3`, `—` (not
  planned).
- **Path:** `bv2` an existing bridgev2 connector, embeddable in-process; `legacy` a pre-bridgev2 bridge
  to port; `go-lib` a native Go library as a `Source`; `api` an official API; `helper` Kotlin or Swift
  code feeding `ingest`; `NL` Android NotificationListener only.
- **Effort:** S (days), M (1–2 weeks), L (3–6 weeks), XL (more, or research-grade).
- **Server?** Whether it needs a server, webhook or cloud resource, which conflicts with the no-server
  rule. "user app" means the user must register their own API app or OAuth client (allowed, per
  [safety.md](../safety.md), with instructions shipped).

## 1. Status table

### What `most` has or plans

| Network / source | Kind | Status | Path | Login | Notes |
|---|---|---|---|---|---|
| WhatsApp | chat | shipped (P1) | bv2 mautrix-whatsapp | QR / pair code, linked device | 4 linked-device slots; Meta ban risk |
| Telegram | chat | shipped (P1) | bv2 mautrix-telegram (Go) | phone + code / QR, own API ID | Own keepalive for Doze |
| Messenger | chat | shipped (P1) | bv2 mautrix-meta | cookies (webview) | Highest checkpoint risk; Marketplace threads handled |
| Google Messages (SMS/MMS/RCS) | chat | shipped (P1) | bv2 mautrix-gmessages | Google cookies + emoji confirm | Phone relays everything; pairing test pending user approval |
| LinkedIn | chat | shipped (P1, pulled forward) | bv2 mautrix-linkedin | email+password (may fail) or cookies | No identity keys |
| Slack | chat | P1-wip (docs on a worktree branch, commit 8bbd432; no code on main) | bv2 mautrix-slack | browser cookie step, email code | Several workspaces = several logins |
| Gmail, several accounts | email | shipped (P1) | go-lib IMAP/SMTP (`sources/gmail`) | app password or OAuth (user's GCP client) | IDLE on All Mail |
| Google Contacts | contacts | shipped (P1) | api People API (`sources/gcontacts`) | OAuth, same grant | 30-min poll with sync token |
| Android phone contacts | contacts | shipped (P1 in contacts.md, `sources/devicecontacts`) | helper ContactsContract | permission | roadmap.md still lists device contacts as P2 (it means macOS) |
| Google Calendar | calendar | P2 | api Calendar API | OAuth, same grant | Poll with syncToken |
| Zoom | meetings | P2 | api Zoom REST | user's own unpublished OAuth app per account | Polling |
| iMessage | chat | P2 (macOS only) | helper beeper/platform-imessage (Swift, MIT) | the user's Mac | Full Disk Access + Accessibility |
| Generic IMAP, POP3 | email | P2 | go-lib (same code as Gmail) | password / app password | Threads from References |
| Signal | chat | P2 | bv2 mautrix-signal | linked-device QR | Rust libsignal-ffi; Android build verified |
| Discord | chat | P2 | legacy mautrix-discord / bv2 `megadiscord` branch | token / QR | Self-bot ToS risk |
| macOS contacts | contacts | P2 | helper CNContactStore | permission | |
| Instagram | chat | P3 | bv2 mautrix-instagram | cookies | Meta risk |
| LINE | chat | P3 | bv2 beeper/line | email / QR | Single session |
| X / Twitter | chat | P3 | bv2 mautrix-twitter | cookies | XChat E2EE supported |
| Google Voice | chat | P3 | bv2 mautrix-gvoice | cookies | Shells out to Electron for signatures |
| Google Chat | chat | P3 | legacy mautrix-googlechat (Python) | cookies | Stale |
| Microsoft Teams | chat | P3 | bv2 beeper/teams | device code | Personal accounts only |
| Native SMS read fallback | chat | P3 (Android) | helper Telephony provider | READ_SMS | Read-only, no RCS |
| NotificationListener fallback | chat (any app) | P3 (Android) | NL | notification access | No history, no media |

### What Beeper and Chesly support that `most` does not plan

| Network | Beeper | Chesly | Best path for `most` | Effort |
|---|---|---|---|---|
| Tumblr | on-device | — | bv2 (Beeper's connector, public?) **[unverified]** | M |
| WeChat | on-device | beta | no open on-device path; NL | NL: S, native: XL |
| Snapchat | Cloud only | beta | NL | S (NL) |
| GroupMe | Cloud only | — | api (token) or Beeper's bridge **[unverified]** | M |
| Reddit | Cloud only | GA (Oct 2026) | Matrix client against Reddit's homeserver **[unverified]**, or API | M–L |
| Viber | listed | — | NL | S (NL) |
| TikTok | — | listed | NL | S (NL) |
| Outlook / Microsoft 365 mail | — (no email) | GA, Microsoft OAuth | IMAP + XOAUTH2 with the user's Entra app | M |
| iCloud, Yahoo, Proton, other IMAP | — | GA | generic IMAP (P2) | S–M on top of P2 |
| iMessage on non-Mac devices | — | via a Mac + Chesly servers | conflicts with no-server; skip | — |
| AI bots (ChatGPT Dots, Grok, Muse) | listed | beta | skip (cloud, low value) | — |

### Everything else, at a glance

| Network | Category | Best path | Server? | Effort | Verdict |
|---|---|---|---|---|---|
| Matrix (native client) | chat | go-lib mautrix-go client + goolm crypto | no (uses existing homeservers) | M–L | Worth it; unlocks Element, Beeper users, possibly Reddit chat |
| IRC | chat | go-lib (ergochat/irc-go, girc) | no; a bouncer (soju) helps | S–M | Cheap; low inbox value |
| XMPP / Jabber | chat | go-lib mellium.im/xmpp | no | M (L with OMEMO) | Niche |
| Bluesky DMs | chat | bv2 mautrix-bluesky **[unverified]** or go-lib indigo | no | S–M | Cheap, low risk |
| Mastodon DMs | social DM | go-lib go-mastodon | no | S | Cheap; DMs are just direct-visibility posts |
| Nostr DMs (NIP-17) | chat | go-lib go-nostr | no (public relays) | S–M | Also Bitchat's internet path |
| Steam chat | gaming chat | go-lib (go-steam is stale) or port SteamKit2 logic; NL meanwhile | no | M–L | See section; NL first |
| Bitchat | local mesh | helper (Kotlin, reuse bitchat-android) + Nostr | no | L | See section |
| Briar / Berty / Meshtastic / Reticulum | local mesh | see section 5 | no | M–XL | Meshtastic is the most practical |
| Reddit | social chat | see section | API needs user app | M–L | Unclear terms |
| Microsoft Teams (work/school) | work chat | api Graph, user's Entra app | user app; tenant consent | L | Depends on employer tenant |
| Skype | — | retired 5 May 2025 (moved to Teams Free) | — | — | Dead |
| Google Chat | work chat | legacy Python bridge, or Chat API (needs GCP + Workspace) | user app | L | Low |
| Mattermost | work chat | go-lib (official Go client) | no | M | Only if Matus uses one |
| Rocket.Chat, Zulip, Nextcloud Talk | work chat | api with personal token | no | M each | Only if used |
| Webex, Zoom Team Chat | work chat | api; Zoom Chat needs a Zoom app | user app | L | Low |
| Signal-likes: Session, SimpleX, Threema, Wire, Jami, Tox, Delta Chat | E2EE chat | see section 6 | no | M–XL | Delta Chat is effectively free (email) |
| Viber, WeChat, KakaoTalk, Zalo, Snapchat, TikTok, Threads, Kik | consumer chat | NL | no | S | No safe native path |
| Instagram, Threads | social | bv2 mautrix-instagram (Threads has no DM API) | no | S | P3 already |
| WhatsApp Business app | chat | same as WhatsApp (whatsmeow) | no | 0 | Already works |
| WhatsApp Business Cloud API, Facebook Pages inbox | business | api, needs webhook | **yes** | — | Conflicts with no-server |
| Twitch chat and whispers | gaming | IRC for chat; Helix for whispers (send only **[unverified]**) | user app | S–M | Niche |
| Xbox, PlayStation messages | gaming | no public API; NL | no | S (NL) | NL only |
| GitHub notifications | dev | api REST, personal token, polling | no | S | Notification source, not chat |
| Keybase | chat | local `keybase chat api` JSON (desktop only) | no | M | Dying network |
| Farcaster direct casts | social | Warpcast API **[unverified]** | no | M | Niche |
| Outlook / Microsoft 365 | email | IMAP+SMTP XOAUTH2 or Graph | user app | M | High value for many |
| iCloud Mail | email | IMAP + app-specific password | no | S on generic IMAP | |
| Fastmail | email | JMAP (or IMAP) | no | M (JMAP) / S (IMAP) | |
| Proton Mail | email | Proton Mail Bridge (desktop, local IMAP) on Mac; nothing on Android | no | S (Mac) | Mac only |
| Slovak providers (Azet, Zoznam, Centrum, Seznam) | email | generic IMAP **[unverified per provider]** | no | S | |
| Android NotificationListener | fallback | helper | no | M | Universal long tail |

## 2. Candidates: next up

Ranked by value to a personal unified inbox (how many of Matus's real conversations it brings in,
how safe it is) against effort. Slack is excluded because it is already P1 in progress.

| # | Candidate | Effort | Why |
|---|---|---|---|
| 1 | **Signal** | M | A bv2 connector exists and the Android build is already verified (RESEARCH.md §3). Lowest ban risk of any network, phone-number identities that auto-merge, 5 linked devices. The work is the Rust `libsignal-ffi` cross-build in the release script, not code. |
| 2 | **Generic IMAP with presets** (iCloud, Outlook.com via XOAUTH2, Yahoo, Fastmail, Slovak providers) | M | Reuses the Gmail code. Every extra mailbox is high-volume, person-keyed (email) traffic. Outlook needs the user's own Entra app registration for XOAUTH2, since Microsoft turned off basic auth for Outlook.com **[unverified exact date]**. |
| 3 | **Instagram** | S | Pure Go bv2, same family as mautrix-meta, so the build is one more import. Instagram DMs are a major channel in Canada. Carries the same Meta checkpoint rules: add it alone, days apart. |
| 4 | **NotificationListener fallback** (Android) | M | One feature covers Viber, WeChat, Snapchat, KakaoTalk, Steam, Xbox, PlayStation, TikTok and every long-tail app, with zero ban risk. Read live and reply through RemoteInput, but with no history or media. Best value per line of code for the long tail. |
| 5 | **iMessage on macOS** | M–L | Already P2 and important in Canada. The MIT Swift code exists. Mac-only by design. |
| 6 | **Google Calendar** | M | Already P2; it reuses the OAuth grant, and activities and dedup are designed. Completes the "BlackBerry Hub" picture. |
| 7 | **Discord** | M | The bv2 port (`megadiscord`) exists but is unfinished. High value if Matus uses Discord DMs, but self-bot use breaks Discord's ToS (bans are rare for passive clients **[unverified]**). |
| 8 | **X / Twitter** | S | Pure Go bv2, cookie login, XChat E2EE supported. Low volume for most people, but nearly free. |
| 9 | **Bluesky DMs** | S | Cheap, official API with app passwords that allow DM access, low risk. A bv2 connector exists **[unverified]**; otherwise a small native source on `indigo`. |
| 10 | **Matrix as a native client** | M–L | Brings Element users, Matrix-based communities and possibly Reddit chat (Reddit Chat runs on Matrix **[unverified whether third-party clients can log in]**). mautrix-go already ships the client and goolm crypto, so it is a new `Source`, not a bridge. |

Honourable mentions:

- **Steam chat**: Matus asked for it. Use NL now (S); a native client is M–L because the only Go
  library is stale (section 4).
- **Bitchat / local mesh**: a fun, differentiating L project with no ban risk, but low day-to-day
  inbox value (section 5).
- **Reddit**: blocked on unclear API and Matrix-login terms; check before investing (section 4).
- **LINE**: free with bv2, but a single session, so it would kick out the phone's desktop login.
  Only if Matus uses LINE.

## 3. Bridges: the mautrix family and other Matrix bridges

"In-process?" means the bridge could be linked into the Go core, like the shipped connectors.

| Bridge | Lang | bridgev2? | Licence | Activity | In-process? | Notes |
|---|---|---|---|---|---|---|
| mautrix-whatsapp | Go | yes | AGPL | monthly | yes (shipped) | whatsmeow (MPL) |
| mautrix-telegram | Go | yes (since v26.04) | AGPL | monthly | yes (shipped) | gotd; the Python version is legacy |
| mautrix-meta | Go | yes | AGPL | monthly | yes (shipped) | Needs the `beeper/req` replace directive |
| mautrix-gmessages | Go | yes | AGPL | monthly | yes (shipped) | |
| mautrix-linkedin | Go | yes | AGPL | monthly | yes (shipped) | |
| mautrix-slack | Go | yes | AGPL | monthly | yes (P1-wip) | |
| mautrix-signal | Go + Rust FFI | yes | AGPL | monthly | yes, with `libsignal-ffi` and `libc++_shared.so` | Verified on the emulator |
| mautrix-instagram | Go | yes (split from meta in v26.07 per RESEARCH.md) | AGPL | monthly | yes | Not built yet |
| mautrix-twitter | Go | yes | AGPL | monthly | yes | XChat |
| mautrix-gvoice | Go | yes | AGPL | monthly | not on Android: shells out to Electron for request signing | Mac-only with a bundled runtime, or port the JS to a JS engine (goja) **[unverified feasibility]** |
| mautrix-discord | Go | `main` legacy (v0.7.x); bv2 on the `megadiscord` branch | AGPL | slow | yes once ported | Port is unfinished |
| mautrix-bluesky | Go | yes **[unverified]** | AGPL | young | yes | DMs only |
| mautrix-googlechat | Python | legacy | AGPL | stale | no | Would need a Go rewrite (XL) |
| mautrix-imessage | Go | legacy **[unverified]** | AGPL | slow | Mac only; its modes need a Mac or BlueBubbles | `most` uses platform-imessage instead |
| beeper/line | Go | yes | MIT | young | yes | Single session |
| beeper/teams | Go | yes **[unverified]** | **[unverified]** | young | yes | Personal accounts only |
| Beeper's Tumblr, WeChat, Snapchat, GroupMe, Reddit connectors | ? | ? | ? | ? | unknown: public repos not confirmed **[unverified]** | Check github.com/beeper before planning |
| matrix-appservice-irc | TypeScript | n/a (appservice) | Apache-2.0 | maintained | no | Server-side bridge for networks |
| heisenbridge | Python | n/a | MIT | maintained **[unverified]** | no | Bouncer-style IRC bridge; use a Go IRC library instead |
| matrix-appservice-discord, -slack | TypeScript | n/a | Apache-2.0 | slow | no | Bot-style, not puppeting |
| mx-puppet-* (steam, skype, twitch, groupme, instagram, discord, slack) | TypeScript | n/a | **[unverified]** | unmaintained since ~2021–22 | no | Useful only as protocol reference (e.g. mx-puppet-steam uses node-steam-user) |
| slidge and gateways (slidgnal, slidge-whatsapp, matridge, messlidger, slidcord, sleamdge for Steam, skidge for Skype) | Python (slidge-whatsapp wraps whatsmeow in Go) | n/a (XMPP components) | AGPL | maintained | no | Server-side XMPP; sleamdge is a reference for Steam |
| matrix-hookshot | TypeScript/Rust | n/a | Apache-2.0 | maintained | no | GitHub/GitLab/RSS/webhooks into Matrix; not needed |

Rule of thumb: anything bridgev2 in Go is S to add (an import, a `networks/<id>.go`, login-flow
labels, and the release-set bump). Anything legacy Go is M (port). Anything in Python or TypeScript is
XL, unless a Go library for the protocol exists, in which case write a native `Source` instead.

## 4. Per-network notes

### Signal (P2)

- **Path:** bv2 mautrix-signal (signalmeow + Rust `libsignal-ffi`). Builds and runs on the emulator
  (RESEARCH.md §3).
- **Login:** linked-device QR scanned from the phone; up to 5 linked devices.
- **Risk:** low. E2EE is preserved because the device itself holds the keys.
- **Features:** DMs, groups, media, reactions, edits, deletes, read receipts, typing, disappearing
  messages, stories ignored.
- **Effort M:** a release-script step to build libsignal for `aarch64-linux-android` and darwin,
  pinned to the exact version mautrix-signal needs; size grows by about 30 MB.
- Username-only Signal accounts need a phone link like any other; Beeper limits them to Cloud
  (beeper-chesly-features.md).

### Discord (P2)

- **Path:** mautrix-discord `megadiscord` branch (bv2), unfinished. The legacy `main` would need a port.
- **Login:** QR from the Discord mobile app or a user token.
- **Risk:** user-account automation ("self-bots") breaks Discord's ToS; passive clients are rarely
  banned **[unverified]**. https://support.discord.com/hc/articles/115002192352
- **Features:** DMs, group DMs, guild channels (noisy: subscribe selectively), reactions, edits,
  deletes, typing; no read receipts exist.
- **Effort M** if `megadiscord` lands upstream; L to finish it ourselves (but we never modify upstream
  bridge code, so we would wait or vendor a fork).

### Instagram (P3)

- **Path:** bv2 mautrix-instagram, pure Go. **Login:** cookies in the webview, like Messenger.
- **Risk:** medium-high Meta checkpoints. Add alone, days after any other Meta session.
- **E2EE:** Instagram DMs are not E2EE by default **[unverified as of late 2026]**.
- The official Instagram Messaging API is for business and creator accounts and needs a webhook, so
  it conflicts with no-server.
- **Effort S.**

### X / Twitter (P3)

- **Path:** bv2 mautrix-twitter, pure Go; supports XChat (E2EE DMs). **Login:** cookies.
- **Risk:** medium; X rate-limits and locks accounts that look automated.
- The paid X API is not useful for personal DMs at reasonable cost **[unverified pricing]**.
- **Effort S.**

### LINE (P3)

- **Path:** bv2 beeper/line (MIT). **Login:** email + password or QR.
- **Single session:** LINE allows one desktop-class session, so `most` would replace LINE desktop or
  iPad logins. Popular in Japan, Taiwan and Thailand, not in Matus's regions.
- **Effort S.**

### Google Voice (P3)

- bv2 mautrix-gvoice needs an Electron binary to compute request signatures, so it cannot run on
  Android as-is. Mac-only with a bundled runtime, or port the signing JS to goja **[unverified]**.
  US-only service; low value outside the US. **Effort M (Mac) / L (Android).**

### Google Chat (P3)

- The mautrix bridge is legacy Python and stale. The official Chat API needs a GCP project, a Chat
  app configuration and, for user auth, a Workspace account **[unverified for consumer accounts]**.
- **Effort L–XL.** Only if Matus's Workspace uses Chat heavily.

### Microsoft Teams (P3) and Skype

- **Personal Teams (Teams Free):** bv2 beeper/teams, device-code login **[unverified details]**.
  **Effort S–M.**
- **Work or school Teams:** Microsoft Graph chat APIs (`Chat.ReadWrite`, delegated) with an app
  registration the user creates in Entra. Many tenants block user consent to third-party apps, so
  it needs admin approval **[unverified per tenant]**. Change notifications need a webhook, so `most`
  would poll. **Effort L.**
- **Skype** was retired on 5 May 2025; accounts moved to Teams Free. Nothing to build.
  https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472

### Matrix, as a native client

- **Path:** mautrix-go's own client (`maunium.net/go/mautrix`) with `crypto/cryptohelper` on goolm,
  already in the dependency tree. Simplified sliding sync is optional; plain `/sync` with a long-poll
  works on a foreground service.
- **Login:** homeserver + password or SSO (OAuth2/OIDC via MAS on matrix.org **[unverified flow]**).
- **E2EE:** cross-signing and key backup need a recovery key, so the user enters theirs. Device
  verification UI is the bulk of the work.
- **Features:** everything (DMs, groups, media, reactions, receipts, typing, edits, threads).
- **Fit:** it is a native `Source` writing Matrix rooms into the store, not a bridge, and must not be
  confused with `localmx`. Identities are MXIDs and carry no phone or email keys.
- **Effort M** without E2EE, **L** with verification and backup.
- **Bonus:** Reddit Chat runs on Matrix (`matrix.redditspace.com`) **[unverified whether it accepts
  third-party clients]**.

### Reddit

- **Chat:** Reddit's chat moved to a Matrix homeserver in 2023 **[unverified current state]**. Login
  there is through Reddit's own token exchange, not open registration, so a Matrix client would need
  Reddit's session token, like a cookie login **[unverified]**. Beeper's Reddit bridge is
  Cloud-only and its repo is not confirmed public **[unverified]**. Chesly added Reddit in Oct 2026.
- **Private messages (legacy inbox):** the Data API (`/message/inbox`, `/api/compose`) with an OAuth
  "script" app the user creates. Since 2023, the free tier is 100 queries per minute per OAuth client
  for non-commercial use, and paid access is $0.24 per 1,000 calls. Reddit restricted new API access
  further around late 2025 (pre-approval, "Responsible Builder Policy") **[unverified]**.
  https://support.reddithelp.com/hc/en-us/articles/16160319875092-Reddit-Data-API-Wiki
- **Risk:** medium; the API terms forbid unapproved clients, and cookie access is grey.
- **Effort:** M via the API for PMs (polling); L for chat via Matrix plus the token exchange. Check
  the terms first.

### Steam chat (asked for specifically)

- **Protocol:** Steam's client talks to Connection Manager (CM) servers over a WebSocket (or TCP)
  carrying protobuf messages. Friend chat uses the unified-service methods
  `FriendMessages.SendMessage#1` and the notification `FriendMessagesClient.IncomingMessage#1`, plus
  `ChatRoom.*` for group chats. Login uses `IAuthenticationService` (credentials plus a Steam Guard
  code or mobile confirmation, or a QR code scanned in the Steam app) and yields a refresh token.
- **Libraries:**
  - SteamKit2 (C#, LGPL-2.1, very active) is the reference implementation.
    https://github.com/SteamRE/SteamKit
  - node-steam-user (JavaScript, MIT, active) is the most complete client.
    https://github.com/DoctorMcKay/node-steam-user
  - go-steam (Go, BSD-3) is stale: it predates `IAuthenticationService` and the new chat services
    **[unverified exact last commit]**. https://github.com/Philipp15b/go-steam
  - sleamdge (slidge gateway, Python, wraps the `steam` Python lib) and mx-puppet-steam (unmaintained)
    show the mapping to a chat model.
- **Android/Go:** a native Go source is feasible: generate Go from SteamKit2's `.proto` files (the
  SteamDatabase/Protobufs repo tracks them), and port the login and chat-service calls from SteamKit2.
  Nothing needs a server.
- **Risk:** low. Third-party clients that use SteamKit (ArchiSteamFarm, bots) are widespread; Valve
  does not ban for chat clients **[unverified, no official statement]**. A new login triggers a Steam
  Guard confirmation, and a session from `most` may show as "playing on another device" conflicts only
  for games, not chat.
- **Features:** 1:1 friend chat with history (`GetRecentMessages`), group chats, images (uploaded to
  Steam's UFS), emoticons and stickers, reactions (2023+) **[unverified]**, typing; read state via
  `AckMessage`. No E2EE.
- **Effort:** NL first (S, live messages only). Native: **L** (proto generation, auth, chat services,
  history), or **M** if a maintained Go fork with the new auth exists **[unverified, check forks]**.

### IRC

- **Path:** go-lib. `ergochat/irc-go` (MIT, maintained, from the Ergo server authors) or
  `lrstanley/girc` (MIT). Both handle SASL and IRCv3 capabilities.
- **No bridge needed.** But a phone client misses everything while disconnected. With a bouncer
  (soju, ZNC) that supports `draft/chathistory` and `draft/read-marker`, `most` gets backfill and
  read sync; soju supports both. A bouncer is a server the user runs, which is allowed but not
  `most`'s own.
- **Features:** channels, DMs, no media, no reactions (IRCv3 `+draft/react` client tags exist
  **[unverified support]**), read markers via the bouncer.
- **Effort S–M.**

### XMPP / Jabber

- **Path:** go-lib `mellium.im/xmpp` (BSD-2, maintained) or `xmppo/go-xmpp` (BSD-3, simpler).
- **E2EE:** OMEMO has no mature Go implementation **[unverified]**; without it, encrypted chats from
  Conversations users cannot be read. Implementing OMEMO (Signal double ratchet over XMPP) is L.
- **Features:** MAM history (XEP-0313), carbons, receipts (XEP-0184/0333), reactions (XEP-0444),
  HTTP upload for media.
- **Effort M** (no OMEMO), **L** with OMEMO. Niche for Matus.

### Bluesky DMs

- **API:** `chat.bsky.convo.*` (getLog, getMessages, sendMessage, reactions), proxied through the
  user's PDS to the chat service. **Login:** handle + app password created with "allow access to
  your direct messages". https://docs.bsky.app/docs/api/chat-bsky-convo-send-message
- **Go:** `bluesky-social/indigo` (MIT/Apache) has generated `chat.bsky` clients **[unverified
  completeness]**. A bv2 mautrix-bluesky exists **[unverified status]**.
- **No E2EE.** Polling `getLog` is fine. **Effort S.**

### Mastodon DMs

- DMs are statuses with `direct` visibility; `GET /api/v1/conversations` lists them, and the
  streaming API pushes `direct` events. go-lib `mattn/go-mastodon` (MIT). Login with OAuth on the
  user's instance (app registration via the API, no cloud resource). No E2EE. **Effort S.**

### Threads

- The Threads API has no DM endpoints **[unverified]**; Threads messages go through Instagram DMs.
  Covered by Instagram.

### Nostr DMs

- NIP-17 (gift-wrapped private DMs, replacing NIP-04) over public relays. go-lib `nbd-wtf/go-nostr`
  (MIT). **Login:** an nsec key or a NIP-46 remote signer. No server of our own.
  https://github.com/nostr-protocol/nips/blob/master/17.md
- **Effort S–M.** It doubles as Bitchat's internet path (section 5).

### Farcaster direct casts

- Direct casts are off-protocol and run through Warpcast's servers; a public API for them exists for
  developers **[unverified]**. Niche. **Effort M.**

### Twitch chat and whispers

- Chat is IRC (`irc.chat.twitch.tv`) with OAuth tokens, so the IRC library covers it. Whispers moved
  to the Helix API (`POST /whispers`), which can send but whose receiving goes through EventSub,
  needing a webhook or a WebSocket transport (WebSocket EventSub needs no server) **[unverified]**.
  User app registration needed. **Effort S–M.**

### Xbox and PlayStation messages

- No public messaging API for either. Unofficial Xbox Live REST endpoints exist **[unverified]**.
  NL only. **Effort S (NL).**

### GitHub notifications and discussions

- REST `GET /notifications` with a fine-grained personal token, polled (respect `X-Poll-Interval`).
  A notification source, not chat: each thread is an item linking to the web. **Effort S.**

### Keybase

- The `keybase chat api` JSON interface talks to a local Keybase service, which exists on desktop
  only. Keybase has been in maintenance since the Zoom acquisition (2020). **Effort M, low value.**

### Tox

- c-toxcore (C, GPL-3) with Go bindings (`TokTok/go-toxcore-c` **[unverified]**). Peer-to-peer, no
  server, E2EE by design. Tiny user base. **Effort M–L.**

### Work chat: Mattermost, Rocket.Chat, Zulip, Nextcloud Talk, Webex, Zoom Team Chat

- **Mattermost:** official Go client (`mattermost/server/public/model`), personal access token or
  password, WebSocket events. **M.**
- **Rocket.Chat:** REST + realtime (DDP over WebSocket), personal access token. **M.**
- **Zulip:** REST + long-poll event queue, API key; maintained Go clients exist **[unverified]**.
  Topic model maps to threads. **M.**
- **Nextcloud Talk:** OCS REST with an app password; long-poll for messages. **M.**
- **Webex:** REST with a personal access token that expires after 12 hours, or an OAuth integration
  the user creates. Real-time needs a webhook or the undocumented Mercury WebSocket **[unverified]**;
  polling works. **L.**
- **Zoom Team Chat:** the Chat API needs a Zoom OAuth app (the user already creates one for Zoom
  meetings, P2), and events need a webhook, so `most` would poll. **M–L.**
- Value depends entirely on whether Matus uses these; none is in his current Beeper set.

### Consumer apps with no safe native path

| App | Popularity | Why not native | Path |
|---|---|---|---|
| Viber | Strong in Eastern Europe (Slovakia, Ukraine), the Balkans, Philippines; used in Mongolia **[unverified share]** | No open protocol; the Bot API is for public bots only | NL |
| WeChat | China | Unofficial protocols (iPad/web) get accounts banned; Beeper's on-device connector is closed **[unverified]** | NL |
| KakaoTalk | Korea | Unofficial LOCO clients (node-kakao, archived) risk bans | NL |
| Zalo | Vietnam | Unofficial zca-js only | NL |
| Snapchat | Canada (young users) | No API; ephemeral model | NL |
| TikTok DMs | | No API | NL |
| Threema | Switzerland, Germany | The Gateway API is paid and for businesses; consumer IDs cannot be driven by third parties | NL |
| GroupMe | US campuses | A public token-based API exists (polling + Faye push) **[unverified current state]** | api M, or NL |
| Kik, Pokec (Slovakia) | declining | No API | NL |

### WhatsApp Business, Facebook Pages

- **WhatsApp Business app:** a normal WhatsApp account to whatsmeow, so it already works.
- **WhatsApp Cloud API and Facebook Page inboxes:** Meta's platform APIs deliver messages only by
  webhook to a public HTTPS server, so they conflict with no-server. mautrix-meta does not cover Page
  inboxes **[unverified]**. Skip.

### Email beyond Gmail

- **Generic IMAP/SMTP (P2):** the same `go-imap` v1 code without the `X-GM-*` items. Threading from
  `References`/`In-Reply-To`. IDLE on INBOX plus a periodic pass over Sent. Presets per provider
  (server, port, auth) make it feel native. **M** for the generic source, **S** per preset after.
- **Outlook.com and Microsoft 365:** basic auth is off; IMAP and SMTP need OAuth2 (`XOAUTH2`) with
  `IMAP.AccessAsUser.All` and `SMTP.Send`. The user creates an Entra app registration (personal and
  work accounts, public client, loopback redirect), mirroring the Google flow. Microsoft 365
  tenants may block user consent. Graph mail is an alternative, but its push needs a webhook. EWS is
  being retired for Exchange Online (from 1 Oct 2026 **[unverified exact date]**), so don't use it.
  **M.**
- **iCloud Mail:** IMAP `imap.mail.me.com:993` and SMTP `smtp.mail.me.com:587` with an app-specific
  password from appleid.apple.com. IDLE works. **S** on top of generic IMAP.
- **Yahoo, AOL:** IMAP with app passwords. **S.**
- **Fastmail:** IMAP with an app password (**S**), or JMAP (RFC 8620/8621) with an API token and
  EventSource push, which needs no server. Go: `git.sr.ht/~rockorager/go-jmap` (MIT)
  **[unverified activity]**. JMAP gives real thread IDs, like Gmail. **M.**
- **Proton Mail:** Proton Mail Bridge (desktop app) exposes IMAP/SMTP on 127.0.0.1, so on the Mac
  the generic source works (**S**). Android has no bridge. `hydroxide` (Go, unofficial, MIT) and
  Proton's own `go-proton-api` could run in-core **[unverified licence and ToS]**: **L**, with
  account-flag risk.
- **Tuta:** no IMAP. Skip.
- **Slovak and Czech providers:** Azet.sk / Post.sk, Zoznam.sk, Centrum.sk and Seznam.cz offer IMAP
  **[unverified per provider, some may need it enabled in settings]**. **S** each as presets.
- **POP3 (P2):** polls, local read state. Low value; keep it last.

### Android NotificationListener (P3)

- **What it gets:** every posted notification. `MessagingStyle` notifications carry the conversation
  title, sender `Person`s and the last several messages in `EXTRA_MESSAGES`, so it gets more than the
  one visible line. Conversation shortcuts give stable chat IDs and avatars.
- **Replies:** through the notification's `RemoteInput` action, only while that notification is
  posted. Many apps also offer a "Mark as read" action that `most` could trigger.
- **Limits:** no history before install, no media (thumbnails at best), nothing for muted chats or
  when the app is open, truncated long messages, and an app that hides content on the lock screen
  still passes it to listeners. Android 15 redacts sensitive notifications (OTPs) for untrusted
  listeners. On Android 13+, sideloaded apps face "restricted settings": the user must allow them in
  App info before granting notification access.
- **Risk:** none with networks. **Effort M** for a generic adapter (dedup against bridged networks:
  ignore packages `most` already bridges).
- Covers Viber, WeChat, Snapchat, KakaoTalk, Steam, Xbox, PlayStation, Discord before its connector,
  and SMS when gmessages is off.

### SMS, RCS and iMessage on Android

- **SMS/MMS:** P1 via Google Messages pairing; P3 native read fallback via the Telephony provider.
  Taking the default-SMS role would give send, but breaks Google Messages' RCS, so it stays a
  non-goal.
- **RCS:** no public client API on Android; RCS Business Messaging is for businesses. gmessages is
  the only path.
- **iMessage on Android:** Beeper Mini (pypush) was shut down by Apple in Dec 2023–2024.
  OpenBubbles (rustpush, SSPL) works but is fragile and risky; BlueBubbles needs an always-on Mac
  server; Chesly relays through a Mac and its servers. `imessage.md` rules all of them out. Apple's RCS
  support (iOS 18+) means iPhone users already reach Android through Google Messages' RCS.

### Regional relevance (Matus: Slovakia, Canada, Mongolia)

- **Slovakia:** WhatsApp, Messenger and Viber lead; Telegram is growing **[unverified shares]**.
  Pokec (Azet) chat is a legacy, declining channel. Email on Azet/Zoznam/Centrum/Seznam.
- **Canada:** Messenger, WhatsApp, iMessage, Instagram DMs and Snapchat; Discord among younger
  users **[unverified shares]**.
- **Mongolia:** Facebook Messenger is dominant (Facebook reaches most of the online population);
  Viber, Telegram and WhatsApp follow **[unverified shares]**. No widely used local messenger is
  known **[unverified]**.
- Sources to confirm: DataReportal "Digital 2026" country reports
  (https://datareportal.com/reports/digital-2026-slovakia, …-canada, …-mongolia) **[unverified URLs]**.

## 5. Local-network and offline messaging (Bitchat and friends)

### Bitchat (asked for specifically)

- **What it is:** a Bluetooth Low Energy mesh messenger released by Jack Dorsey in July 2025, with
  iOS/macOS (Swift) and Android (Kotlin) apps. No accounts, no phone numbers, no servers.
  - iOS/macOS: https://github.com/permissionlesstech/bitchat
  - Android: https://github.com/permissionlesstech/bitchat-android
  - Licence: public domain (Unlicense) **[unverified for the Android repo]**.
- **Protocol:**
  - Transport: BLE GATT, every device both central and peripheral. Packets are relayed hop by hop
    with a TTL (max 7 hops) and deduplicated by ID; large messages are fragmented to fit BLE MTUs;
    store-and-forward caches messages for peers that come online later.
  - Crypto: the Noise protocol (XX pattern, Curve25519, ChaCha20-Poly1305, SHA-256) for private
    messages between peers; Ed25519 identity keys with fingerprints verified in person.
  - Format: a compact binary packet (version, type, TTL, timestamp, sender ID, optional recipient,
    payload, optional signature), padded to standard sizes against traffic analysis.
  - Public "channels" are local broadcast rooms; earlier password-protected channels were removed
    **[unverified]**.
- **Internet fallback:** Nostr. Location channels keyed by geohash post to public Nostr relays; private
  messages to mutual favourites travel as NIP-17 gift-wrapped DMs when the peer is out of Bluetooth
  range.
- **Security:** an early independent review (summer 2025) found impersonation and identity-binding
  issues, and the project warned it was not yet audited **[unverified current audit status]**.
- **Interoperability:** the protocol is open and documented in the repos, and the iOS and Android
  apps interoperate, so a third-party client can legitimately join. There is no Go implementation
  **[unverified]**.
- **How `most` could take part:**
  1. **Simplest (M):** Bitchat's private DMs to favourites already go over Nostr NIP-17. A Nostr
     source in the Go core (section 4) with the user's Bitchat Nostr key **[unverified whether the key
     is exportable]** receives those when the peer is online anywhere.
  2. **Full mesh (L):** embed bitchat-android's BLE mesh and Noise layers as a Kotlin module in the
     Android helper, feeding messages through `ingest` and sending through a helper call. The Mac
     helper would do the same with the Swift code over CoreBluetooth (which supports both roles).
     Each `most` device becomes a relay node.
  3. **Go port (XL):** reimplement the packet format and Noise XX in Go (flynn/noise exists, BSD), with
     only the BLE radio in Kotlin/Swift. Cleaner, but duplicates moving upstream code.
- **Android cost:** `BLUETOOTH_SCAN`, `BLUETOOTH_ADVERTISE`, `BLUETOOTH_CONNECT` (no location needed
  with `neverForLocation`), and a `connectedDevice` foreground-service type next to the existing
  one. Continuous BLE scan and advertise costs noticeable battery **[unverified, measure]**; Bitchat
  itself offers a low-power mode.
- **Features:** DMs, local public rooms, receipts (delivered/read) **[unverified]**, no media beyond
  small files **[unverified]**.
- **Value:** low for day-to-day inbox volume (few contacts use it), high for festivals, outages and
  travel (Mongolian countryside). Zero ban risk.

### Similar mesh and offline systems

| System | Transport | Implementations | Go / Android? | Licence | Third-party clients? | Effort for `most` |
|---|---|---|---|---|---|---|
| **Briar** | Tor over internet; Bluetooth and Wi-Fi locally; Bramble protocols | Java (Android), briar-desktop (Kotlin), `briar-headless` with a REST API | Android yes (Java); Go no | GPL-3 | Yes, via briar-headless on the Mac **[unverified maturity]**; embedding Bramble on Android is heavy | L |
| **Berty** | Wesh protocol on libp2p/IPFS; BLE, mDNS, multipeer drivers | **Go core** (`berty.tech/weshnet`), React Native app | **Go yes**; native BLE drivers in Kotlin/Swift | Apache-2.0 / MIT | Yes: weshnet is a library meant for embedding | M–L (best fit for a Go core) |
| **Meshtastic** | LoRa radios (long range, km); the phone talks to a radio over BLE, serial or TCP with protobufs | Firmware (C++), Android (Kotlin), Python CLI; Go libs exist (e.g. `lmatte7/gomesh`) **[unverified activity]** | Android yes; Go protobufs straightforward | GPL-3 | Yes: any client may drive a radio | M (needs a ~$30 radio) |
| **Reticulum / LXMF** (Sideband, NomadNet) | Any medium: LoRa (RNode), packet radio, TCP, I2P | Python only | Android via Sideband (Python on Android); no Go **[unverified]** | Reticulum License (MIT-like with restrictions) | Yes | XL |
| **Bridgefy** | BLE mesh | Proprietary SDK; several academic breaks (2020–2022) of its crypto | Android SDK, closed | proprietary | No | skip |
| **Nearby Share / Quick Share** | BLE + Wi-Fi Direct; file transfer, not messaging | Google Nearby Connections API (Android); open reimplementations NearDrop (macOS receive) and rquickshare | — | — | Files only | skip (not chat) |
| **Apple local** | iMessage needs internet; AirDrop is file transfer; Messages via satellite is Apple-only | — | — | — | No | skip |
| **Bonjour / link-local XMPP (XEP-0174)** | mDNS + direct TCP on the LAN, no server (iChat Bonjour, Pidgin, Adium) | Go mDNS: `hashicorp/mdns`, `grandcat/zeroconf` (MIT) + an XMPP stream library | Go yes | — | Yes, open standard; almost no users left | M |
| **LAN XMPP** | a local XMPP server | any server | — | — | — | needs a server: skip |
| **Delta Chat** | email (IMAP/SMTP), Autocrypt/OpenPGP; chatmail relays | Rust core (MPL-2.0) | — | MPL | Yes: messages are emails | **S**: they already arrive in a generic IMAP inbox; a "chat-looking email" view (`Chat-Version` header) is a small add |
| **Serval, FireChat, Manyverse/SSB** | various | dead or dormant | — | — | — | skip |

**Recommendation for local mesh:** if Matus wants one, start with **Bitchat via Nostr** (no radio
work, M), then the Bitchat BLE mesh in the Android helper (L). **Berty** is the cleanest fit for a Go
core but has few users. **Meshtastic** is the practical choice for real off-grid range (e.g. rural
Mongolia), driving a cheap LoRa radio over BLE.

## 6. Privacy-focused E2EE messengers

| App | Protocol and stack | Third-party clients? | Path for `most` | Effort |
|---|---|---|---|---|
| Signal | Signal protocol; libsignal (Rust) | Tolerated for linked devices | bv2 mautrix-signal | M |
| Session | Session protocol over the Oxen/Session onion network; `libsession-util` (C++) | Open, no accounts | No Go library; C++ via cgo | L–XL |
| SimpleX | SMP over SimpleX relays; Haskell core with a CLI and WebSocket JSON API | Yes, via the CLI's bot API | Run the Haskell core: not embeddable in Go; on the Mac the CLI could run as a sidecar | L (Mac), XL (Android) |
| Threema | NaCl; proprietary servers | Consumer IDs: no (the Gateway is paid and business-only) | NL | S (NL) |
| Wire | MLS (core-crypto, Rust) and Proteus; open client and server | Third-party clients are technically possible **[unverified ToS]** | Port, Rust FFI | XL |
| Jami | OpenDHT, peer-to-peer (C++) | Yes | cgo to libjami | XL |
| Tox | c-toxcore | Yes | cgo bindings | M–L |
| Cwtch | Tor, Go library (`cwtch.im/cwtch`) **[unverified]** | Yes | Go library | M |
| Element / Matrix | Olm/Megolm | Yes | native Matrix client (section 4) | M–L |
| Delta Chat | Autocrypt email | Yes | via IMAP | S |

## 7. Notable surprises

- Skype is gone (May 2025), so it drops from every list.
- Chesly is fully server-side and Beeper still runs 8 networks only in its cloud, so `most` is the
  only on-device option for Slack, Discord, Google Messages, Google Chat, LINE and Reddit with
  several accounts.
- Delta Chat users are already reachable through any IMAP account; no bridge needed.
- Bitchat's internet fallback is plain Nostr, so a small Nostr source gets halfway to Bitchat
  without any Bluetooth work.
- Steam has no maintained Go client; the practical native route is generating Go from Valve's
  protobufs and porting SteamKit2's auth and chat calls.
- Reddit chat is (reportedly) Matrix underneath, so a native Matrix client may reach it, if
  Reddit's token exchange allows it **[unverified]**.
- The cheapest wins left are imports of bv2 connectors already on the release set: Instagram, X,
  LINE, Bluesky; Signal adds a Rust build step.

## 8. Sources

Project:

- [README.md](../README.md), [roadmap.md](../roadmap.md), [chat-networks.md](../chat-networks.md),
  [email.md](../email.md), [contacts.md](../contacts.md),
  [calendar-meetings.md](../calendar-meetings.md), [imessage.md](../imessage.md),
  [safety.md](../safety.md), [architecture.md](../architecture.md)
- [RESEARCH.md](RESEARCH.md), [beeper-chesly-features.md](beeper-chesly-features.md),
  [protocol-features.md](protocol-features.md), `deliverable/deps.lock`
- Code on main: `deliverable/core/networks/{whatsapp,telegram,messenger,gmessages,linkedin}.go`,
  `deliverable/core/sources/{gmail,gcontacts,devicecontacts,google}`

Bridges:

- https://docs.mau.fi/bridges/ · https://github.com/mautrix · https://github.com/beeper
- https://github.com/mautrix/signal · https://github.com/mautrix/discord (branch `megadiscord`) ·
  https://github.com/mautrix/slack · https://github.com/mautrix/twitter ·
  https://github.com/mautrix/gvoice · https://github.com/mautrix/googlechat ·
  https://github.com/mautrix/imessage · https://github.com/beeper/line
- https://github.com/matrix-org/matrix-appservice-irc · https://github.com/hifi/heisenbridge ·
  https://codeberg.org/slidge · https://gitlab.com/mx-puppet
- https://github.com/whyyor/tuimessenger (prior art for an in-process Matrix side)

Networks and APIs:

- Discord self-bots: https://support.discord.com/hc/articles/115002192352
- Skype retirement: https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472
- Reddit Data API: https://support.reddithelp.com/hc/en-us/articles/16160319875092-Reddit-Data-API-Wiki
- Bluesky chat API: https://docs.bsky.app/docs/api/chat-bsky-convo-send-message ·
  https://github.com/bluesky-social/indigo
- Mastodon: https://docs.joinmastodon.org/methods/conversations/ · https://github.com/mattn/go-mastodon
- Nostr NIP-17: https://github.com/nostr-protocol/nips/blob/master/17.md · https://github.com/nbd-wtf/go-nostr
- Steam: https://github.com/SteamRE/SteamKit · https://github.com/DoctorMcKay/node-steam-user ·
  https://github.com/Philipp15b/go-steam · https://github.com/SteamDatabase/Protobufs
- IRC: https://github.com/ergochat/irc-go · https://github.com/lrstanley/girc ·
  https://soju.im · https://ircv3.net/specs/extensions/chathistory
- XMPP: https://mellium.im/xmpp · https://github.com/xmppo/go-xmpp ·
  https://xmpp.org/extensions/xep-0174.html
- Matrix client: https://github.com/mautrix/go
- JMAP: https://jmap.io · https://git.sr.ht/~rockorager/go-jmap
- Microsoft OAuth for IMAP: https://learn.microsoft.com/en-us/exchange/client-developer/legacy-protocols/how-to-authenticate-an-imap-pop-smtp-application-by-using-oauth
- iCloud Mail settings: https://support.apple.com/en-us/102525
- Proton Mail Bridge: https://proton.me/mail/bridge · https://github.com/emersion/hydroxide
- Android NotificationListener: https://developer.android.com/reference/android/service/notification/NotificationListenerService
- Mesh: https://github.com/permissionlesstech/bitchat ·
  https://github.com/permissionlesstech/bitchat-android · https://briarproject.org ·
  https://github.com/berty/weshnet · https://meshtastic.org · https://reticulum.network ·
  https://delta.chat
- Beeper and Chesly: see the sources in [beeper-chesly-features.md](beeper-chesly-features.md).
