# Networks catalogue (2026-11-23)

A living catalogue of every account and network type `most` has, plans, or could support, with
implementation notes, to pick what comes next. This is research in `plan/`, not the contract: the
root docs ([roadmap.md](../roadmap.md), [chat-networks.md](../chat-networks.md),
[email.md](../email.md), [contacts.md](../contacts.md)) decide behaviour.

**How this was checked.**

- The "what we have" columns come from the root docs, `deliverable/deps.lock` and
  `deliverable/core/networks` / `deliverable/core/sources` on `main`.
- Third-party facts come from [RESEARCH.md](RESEARCH.md), [beeper-chesly-features.md](beeper-chesly-features.md)
  and three web surveys of 2026-11-23: native protocols and APIs, mesh and E2EE messengers, and
  regional, work-chat and email. Repo stars, licences and last-push dates came from `gh api` that
  day.
- Anything not confirmed in a primary source is marked **[unverified]**. Repo activity moves
  monthly; recheck before code depends on it.

Legend:

- **Status:** `shipped` (code on main), `P1-wip` (P1, being built), `P1`, `P2`, `P3`, `—` (not
  planned).
- **Path:**
  - `bv2`: an existing bridgev2 connector, embeddable in-process.
  - `legacy`: a pre-bridgev2 bridge to port.
  - `go-lib`: a native Go library used as a `Source`.
  - `api`: an official API.
  - `helper`: Kotlin or Swift code feeding `ingest`.
  - `NL`: Android NotificationListener only.
- **Effort:** S (days), M (1–2 weeks), L (3–6 weeks), XL (more, or research-grade).
- **Server?** Whether it needs a server, webhook or cloud resource, which conflicts with the no-server
  rule. "user app" means the user must register their own API app or OAuth client. That is allowed
  per [safety.md](../safety.md), with instructions shipped.

## 1. Status table

### What `most` has or plans

| Network / source | Kind | Status | Path | Login | Notes |
|---|---|---|---|---|---|
| WhatsApp | chat | shipped (P1) | bv2 mautrix-whatsapp | QR / pair code, linked device | 4 linked-device slots; Meta ban risk. The WhatsApp Business app works the same way |
| Telegram | chat | shipped (P1) | bv2 mautrix-telegram (Go) | phone + code / QR, own API ID | Own keepalive for Doze |
| Messenger | chat | shipped (P1) | bv2 mautrix-meta | cookies (webview) | Highest checkpoint risk; Marketplace threads handled |
| Google Messages (SMS/MMS/RCS) | chat | shipped (P1) | bv2 mautrix-gmessages | Google cookies + emoji confirm | Phone relays everything; pairing test pending user approval |
| LinkedIn | chat | shipped (P1, pulled forward) | bv2 mautrix-linkedin | email+password (may fail) or cookies | No identity keys |
| Slack | chat | P1-wip (docs in commit 8bbd432 on a worktree branch; no code on main) | bv2 mautrix-slack | browser cookie step, email code | Several workspaces = several logins |
| Gmail, several accounts | email | shipped (P1) | go-lib IMAP/SMTP (`sources/gmail`) | app password or OAuth (user's GCP client) | IDLE on All Mail |
| Google Contacts | contacts | shipped (P1) | api People API (`sources/gcontacts`) | OAuth, same grant | 30-min poll with sync token |
| Android phone contacts | contacts | shipped (P1 in contacts.md, `sources/devicecontacts`) | helper ContactsContract | permission | roadmap.md still lists device contacts as P2 (it means macOS) |
| Google Calendar | calendar | P2 | api Calendar API | OAuth, same grant | Poll with syncToken |
| Zoom | meetings | P2 | api Zoom REST | user's own unpublished OAuth app per account | Polling |
| iMessage | chat | P2 (macOS only) | helper beeper/platform-imessage (Swift, MIT) | the user's Mac | Full Disk Access + Accessibility |
| Generic IMAP, POP3 | email | P2 | go-lib (same code as Gmail) | password / app password | Threads from References |
| Signal | chat | P2 | bv2 mautrix-signal | linked-device QR | Rust libsignal-ffi; Android build verified |
| Discord | chat | P2 | bv2/legacy mautrix-discord | QR / token | Self-bot ToS risk |
| macOS contacts | contacts | P2 | helper CNContactStore | permission | |
| Instagram | chat | P3 | bv2 (mautrix-meta Instagram mode, or mautrix-instagram) | cookies | Meta risk |
| LINE | chat | P3 | bv2 beeper/line | email + password | Single session |
| X / Twitter | chat | P3 | bv2 mautrix-twitter | cookies | XChat E2EE supported |
| Google Voice | chat | P3 | bv2 mautrix-gvoice | cookies | Needs a JS runtime for Google's challenge |
| Google Chat | chat | P3 | legacy mautrix-googlechat (Python) | cookies | Port needed |
| Microsoft Teams | chat | P3 | bv2 beeper/teams | device code | Personal accounts, internal web APIs |
| Native SMS read fallback | chat | P3 (Android) | helper Telephony provider | READ_SMS | Read-only, no RCS |
| NotificationListener fallback | chat (any app) | P3 (Android) | NL | notification access | No history, no media |

### What Beeper and Chesly support that `most` does not plan

| Network | Beeper | Chesly | Best path for `most` | Effort |
|---|---|---|---|---|
| Tumblr | on-device | — | bv2 beeper/tumblr-dms | S |
| GroupMe | Cloud only | — | bv2 beeper/groupme (in development) | S |
| Reddit | Cloud only | listed | bv2 beeper/reddit (Matrix client inside; **no licence file**) | M |
| WeChat | on-device | beta | no usable open path (matrix-wechat is stale and needs Windows); NL | NL: S |
| Snapchat | Cloud only | beta | NL | S (NL) |
| Viber | listed | — | NL | S (NL) |
| TikTok | — | listed | NL | S (NL) |
| Outlook / Microsoft 365 mail | — (no email) | GA, Microsoft OAuth | IMAP + XOAUTH2 with the user's Entra app | M |
| iCloud, Yahoo, Proton, other IMAP | — | GA | generic IMAP (P2) | S–M on top of P2 |
| iMessage on non-Mac devices | — | via a Mac + Chesly servers | conflicts with no-server; skip | — |
| AI bots (ChatGPT Dots, Grok, Muse) | listed | beta | skip (cloud, low value) | — |

### Everything else, at a glance

| Network | Category | Best path | Server? | Effort | Verdict |
|---|---|---|---|---|---|
| Matrix (native client) | chat | go-lib mautrix-go client + goolm crypto | no (uses existing homeservers) | M (no E2EE) / L | Unlocks Element users and is the base of the Reddit connector |
| IRC | chat | bv2 mautrix/irc; or go-lib ergochat/irc-go | no; a user bouncer (soju) helps | S (bv2) / M | Cheap; low inbox value |
| XMPP / Jabber | chat | go-lib xmppo/go-xmpp or mellium.im/xmpp | no | M, L–XL with OMEMO | Niche |
| Bluesky DMs | chat | bv2 mautrix/bluesky | no | S | Cheap, official API |
| Mastodon DMs | social DM | go-lib mattn/go-mastodon | no | S–M | DMs are direct-visibility posts |
| Nostr DMs (NIP-17) | chat | go-lib `fiatjaf.com/nostr` | no (public relays) | M | Not Bitchat-compatible (section 5) |
| Steam chat | gaming chat | Go client generated from Steam protobufs; NL meanwhile | no | L | Section 4 |
| Bitchat | local mesh | native peer: Kotlin GATT helper + Go protocol core | no | L (XL full) | Section 5 |
| Berty, Meshtastic, Delta Chat, Bonjour, Tox | local / offline | section 5 | no (Meshtastic needs a radio) | S–L | Section 5 |
| Reddit | social chat | bv2 beeper/reddit | no | M | Data API closed to personal use |
| Microsoft Teams (work/school) | work chat | api Graph, user's Entra app, polling | user app; tenant consent | L | Depends on employer tenant |
| Skype | — | retired 5 May 2025 (moved to Teams Free) | — | — | Dead |
| Google Chat | work chat | port mautrix-googlechat (Python, cookies) | no | L | Chat API needs Workspace + GCP |
| Zulip | work chat | bv2 mautrix/zulip (new) | no | S–M | Only if used |
| Mattermost, Rocket.Chat, Nextcloud Talk | work chat | go-lib / api with personal token | no | M each | Only if used |
| Webex, Zoom Team Chat | work chat | api with a user-created app, polling | user app | M–L | Low |
| Session, SimpleX, Threema, Wire, Jami | E2EE chat | section 6 | no | M–XL | SimpleX via its CLI API is the only practical one |
| Viber, WeChat, KakaoTalk, Zalo, Snapchat, TikTok, Threads, Pokec | consumer chat | NL | no | S | No safe native path |
| WhatsApp Business Cloud API, Facebook Pages inbox | business | api, needs webhook | **yes** | — | Conflicts with no-server |
| Twitch chat and whispers | gaming | IRC / EventSub WebSocket + Helix | user app (dev console) | S–M | Niche |
| Xbox, PlayStation messages | gaming | no public API; NL | no | S (NL) | NL only |
| GitHub notifications | dev | api REST, personal token, polling | no | S | Notification source, not chat |
| Keybase | chat | local Keybase daemon | no | L | Poor value |
| Farcaster direct casts | social | Warpcast API key, unstable | no | M | Low |
| Outlook / Microsoft 365 | email | IMAP+SMTP XOAUTH2 | user app | M | High value for many |
| iCloud, Yahoo, AOL, Zoho, GMX, Seznam, Azet, Centrum | email | generic IMAP presets | no | S each | |
| Fastmail | email | JMAP (go-jmap, EventSource push) or IMAP | no | M / S | |
| Proton Mail | email | Bridge on macOS (paid plan); unofficial go-proton-api on Android | no | S (Mac) / L | |
| Tuta | email | no IMAP | — | NL only | |
| Android NotificationListener | fallback | helper | no | M | Universal long tail |

## 2. Candidates: next up

Ranked by value to a personal unified inbox against effort. Value means how many of Matus's real
conversations it brings in (Slovakia, Canada and Mongolia) and how safe it is. Slack is excluded
because it is already P1 in progress.

| # | Candidate | Effort | Why |
|---|---|---|---|
| 1 | **Signal** | M | A bv2 connector exists and the Android build is verified (RESEARCH.md §3). It has the lowest ban risk of any network, and its phone-number identities auto-merge. The work is the Rust `libsignal-ffi` cross-build in the release script, not code. |
| 2 | **Generic IMAP with presets** (iCloud, Outlook via XOAUTH2, Yahoo, Fastmail, Azet, Centrum, Seznam, Zoho, GMX) | M, then S per preset | Reuses the Gmail code. Every extra mailbox is high-volume traffic keyed by email address. Outlook needs the user's own Entra app registration. |
| 3 | **Instagram** | S | Pure Go, in the Meta family already linked. Instagram DMs are a major channel in Canada. Same Meta checkpoint rules: add it alone, days apart. |
| 4 | **NotificationListener fallback** (Android) | M | One feature brings in **Viber**, which is big in Mongolia and mid-tier in Slovakia, plus Snapchat (Canada), WeChat, KakaoTalk, Threads, TikTok, Steam and Pokec. Zero ban risk; the cost is no history or media. |
| 5 | **iMessage on macOS** | M–L | Already P2; iMessage is big in Canada. The MIT Swift code exists. Mac-only by design. |
| 6 | **Discord** | S–M | mautrix/discord is active (pushed 2026-11-23). It breaks Discord's ToS on user accounts; risk is low for passive reading with human-paced sends. |
| 7 | **Google Calendar** | M | Already P2; it reuses the OAuth grant, and activities and dedup are designed. Completes the "BlackBerry Hub" picture. |
| 8 | **LINE** | S–M | beeper/line is MIT, active and pure Go, with email and password login and Letter Sealing E2EE. It is a single session (kicks out LINE desktop), and LINE is not big in Matus's regions; it moves up only because it is nearly free. |
| 9 | **X / Twitter** | S–M | mautrix-twitter already handles XChat E2EE (Juicebox passcode recovery). The official X Chat API is paid and webhook-based, so the bridge is the only fit. |
| 10 | **Bluesky DMs** | S | mautrix/bluesky is a bv2 DM bridge (pushed 2026-11-20) on the official chat API with an app password. Bluesky has group chats since June 2026; there is no media in DMs yet. |

Honourable mentions:

- **Reddit (M):** beeper/reddit is a working bv2 connector (Matrix client inside, captcha webview
  login). But its repo has no licence file, so ask the author or reimplement it. The official Data API
  is closed to personal scripts.
- **Native Matrix client (M–L):** the same mautrix-go client code underlies the Reddit connector.
- **IRC (S):** mautrix/irc is bv2 and ready, but IRC on a phone wants the user's own bouncer.
- **Tumblr, GroupMe, Zulip (S each):** bv2 connectors exist; only if Matus uses them.
- **Steam chat (L):** Matus asked for it. Use NL now (S); a native Go client is L (section 4).
- **Bitchat (L):** Matus asked for it. A differentiating project with no ban risk, but low day-to-day
  inbox volume (section 5).

## 3. Bridges: the mautrix family and other Matrix bridges

"In-process?" means the bridge could be linked into the Go core, like the shipped connectors.

| Bridge | Lang | bridgev2? | Licence | Activity | In-process? | Notes |
|---|---|---|---|---|---|---|
| mautrix-whatsapp, -telegram, -meta, -gmessages, -linkedin | Go | yes | AGPL | monthly | yes (shipped) | Release set v0.2611.0 |
| mautrix-slack | Go | yes | AGPL | monthly | yes (P1-wip) | |
| mautrix-signal | Go + Rust FFI | yes | AGPL | monthly | yes, with `libsignal-ffi` and `libc++_shared.so` | Verified on the emulator |
| Instagram (mautrix-meta's Instagram mode, or mautrix-instagram) | Go | yes | AGPL | monthly | yes | RESEARCH.md says Instagram was split into its own repo in v26.07 **[unverified, check which module holds it at v0.2611.0]** |
| mautrix-twitter | Go | yes | AGPL | active | yes | Handles XChat E2EE |
| mautrix/bluesky | Go | yes | AGPL | pushed 2026-11-20 | yes | DMs and groups |
| mautrix/irc | Go | yes | AGPL | pushed 2026-11-16 | yes | 18 stars |
| mautrix/zulip | Go | yes | AGPL | new | yes | |
| mautrix-discord | Go | bv2 work on the `megadiscord` branch; `main` was legacy v0.7.x per RESEARCH.md **[recheck]** | AGPL | pushed 2026-11-23 | yes | 515 stars |
| mautrix-gvoice | Go | yes | AGPL | pushed 2026-11-23 | not on Android as-is: needs a JS runtime (Electron) for Google's challenge | Mac with a bundled runtime, or port to goja **[unverified]** |
| mautrix-googlechat | Python | legacy | AGPL | stale | no | Community Go forks exist (e.g. Deniel9204/mautrix-googlechat) **[unverified quality]** |
| mautrix-imessage | Go | legacy **[unverified]** | AGPL | slow | Mac only | `most` uses platform-imessage instead |
| beeper/line | Go | yes | **MIT** | active | yes | Email+password, Letter Sealing |
| beeper/teams | Go | yes | AGPL | pushed 2026-09 | yes | Personal accounts, internal web APIs |
| beeper/reddit | Go | yes | **no licence file** | pushed 2026-11-23 | yes, once licensed | DMs, groups, media, replies, reactions, receipts, typing |
| beeper/groupme | Go | yes | AGPL | in development | yes | |
| beeper/tumblr-dms | Go | yes | **[unverified]** | active | yes | |
| jasonlaguidice/matrix-steam-bridge | Go + C# SteamKit2 sidecar over gRPC | yes | no licence file | pushed 2026-11-11 | no: .NET sidecar | Reference only |
| matrix-wechat | Go + Windows agent | legacy | — | stale | no | Needs a Windows WeChat client |
| matrix-appservice-irc | TypeScript | n/a (appservice) | Apache-2.0 | maintained | no | Server-side |
| heisenbridge | Python | n/a | MIT | maintained **[unverified]** | no | Bouncer-style IRC bridge |
| matrix-appservice-discord, -slack | TypeScript | n/a | Apache-2.0 | slow | no | Bot-style, not puppeting |
| mx-puppet-* (steam, skype, twitch, groupme, instagram, discord, slack) | TypeScript | n/a | — | deprecated | no | Protocol reference at most |
| slidge and gateways (slidgnal, slidge-whatsapp, matridge, messlidger, slidcord, sleamdge v0.5.0 for Steam) | Python | n/a (XMPP components) | AGPL | active | no | Server-side XMPP |
| matrix-hookshot | TypeScript/Rust | n/a | Apache-2.0 | maintained | no | Webhooks into Matrix; not needed |

Rule of thumb:

- A Go bridgev2 connector is S to add: an import, a `networks/<id>.go`, login-flow labels, and the
  release-set bump. It must share the release set's mautrix-go version.
- A connector outside the monthly release set (beeper/*, community) may lag mautrix-go and need a
  compatible commit **[check per bump]**.
- A legacy Go bridge is M (port).
- A bridge in Python or TypeScript is XL, unless a Go library for the protocol exists, in which case
  write a native `Source` instead.

## 4. Per-network notes

### Signal (P2)

- **Path:** bv2 mautrix-signal (signalmeow + Rust `libsignal-ffi`). Builds and runs on the emulator
  (RESEARCH.md §3).
- **Login:** linked-device QR from the phone; up to 5 linked devices.
- **Risk:** low. E2EE is preserved because the device holds the keys.
- **Features:** DMs, groups, media, reactions, edits, deletes, read receipts, typing, disappearing
  messages.
- **Effort M:** a release-script step that builds libsignal for `aarch64-linux-android` and darwin,
  pinned to the exact version mautrix-signal needs. The APK grows by about 30 MB.

### Discord (P2)

- **Path:** mautrix/discord (AGPL, 515 stars, pushed 2026-11-23), puppeting with QR remote-auth or a
  user token. bwmarrin/discordgo (BSD-3) is bot-oriented.
- **ToS:** self-bots and user-token automation are against Discord's ToS. The risk is medium, and low
  for passive reading with human-paced sends. https://support.discord.com/hc/articles/115002192352
- **E2EE:** none for text (DAVE covers only voice and video).
- **Features:** DMs, group DMs, guild channels (subscribe selectively), media, reactions, edits, read
  state through the undocumented ack endpoint.
- **Effort S–M**, depending on the state of the bv2 port at the pinned release.

### Instagram (P3)

- **Path:** bv2 in the Meta family, pure Go. **Login:** cookies in the webview, like Messenger.
- **Risk:** medium-high Meta checkpoints. Add alone, days after any other Meta session.
- The official Instagram Messaging API is for business and creator accounts and needs a webhook.
- **Effort S.**

### Threads

- Threads has its own DMs since 2025 (mobile July 2025, web May 2026). The Threads API (updated
  2026-07) has no DM endpoints, and mautrix-meta does not cover Threads DMs **[unverified]**. NL only.

### X / Twitter (P3)

- **Practical path:** mautrix-twitter, cookie login. It already handles XChat: Juicebox passcode key
  recovery, decryption, files, voice notes, edits and group renames. It handles Cloudflare 1015
  rate-limit bans.
- **Official path:** the X Chat API (launched about 2026-07-30 **[unverified date]**) is E2EE but needs
  a paid developer account plus webhooks or an activity stream, and costs about $0.01 per received
  event. It fails the no-server rule and costs money.
- **Risk:** medium. **Effort S–M.**

### LINE (P3)

- **Path:** bv2 beeper/line (MIT, active). **Login:** email and password, as the Chrome extension
  does. Supports Letter Sealing (E2EE).
- **Single session:** LINE allows one desktop-class session, so `most` replaces LINE desktop or the
  Chrome extension. Popular in Japan, Taiwan and Thailand, not in Matus's regions.
- **Effort S–M.**

### Google Voice (P3)

- mautrix/gvoice (AGPL, pushed 2026-11-23), cookie login. It needs a JS runtime to answer Google's
  challenge, so it can't run on Android as-is: Mac-only with a bundled runtime, or port to goja
  **[unverified]**. US-only service.
- **Features:** SMS DMs and groups, MMS media. **Effort M** (Mac), L (Android).

### Google Chat (P3)

- The official Chat API needs a Business or Enterprise Workspace account and a GCP project with an
  OAuth client (`chat.messages`, `chat.spaces`); consumer Gmail is not supported. Real-time delivery
  needs the Workspace Events API with Pub/Sub, or polling.
- mautrix-googlechat is Python with cookies; porting it is **L**. Community Go bridgev2 forks exist
  **[unverified]**.

### Microsoft Teams (P3) and Skype

- **Personal (Teams Free):** Graph's chat APIs are "not supported" for personal Microsoft accounts.
  beeper/teams (AGPL, 1 star, pushed 2026-09) uses Teams' internal web APIs, the only route; a grey
  area for ToS. **Effort S–M** to embed **[unverified feature set]**.
- **Work or school:** Graph `Chat.ReadWrite` and `ChatMessage.Send` (delegated) through an Entra app
  the user creates. Admin consent depends on the tenant's user-consent policy. Change notifications
  need a webhook, so `most` polls. **Effort L.**
- **Skype** was retired on 5 May 2025; accounts moved to Teams Free. Nothing to build.
  https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472

### Matrix, as a native client

- **Library:** mautrix-go (`maunium.net/go/mautrix`, MPL-2.0, v0.33.0, already pinned). It has the full
  client API plus `crypto` (Olm/Megolm, key backup, cross-signing, SAS and QR verification) and pure-Go
  goolm. gomuks is the reference client built on it.
- **Sync:** MSC4186 Simplified Sliding Sync was accepted in July 2026 and Synapse supports it, but
  mautrix-go has no MSC4186 client **[unverified]**. Classic `/sync` with a filter and lazy-loaded
  members works, as in gomuks.
- **Login:** password, SSO, or OAuth 2.0 via MAS (MSC3861; gomuks added OAuth in July 2026,
  https://mau.fi/blog/2026-07-mautrix-release/).
- **Fit:** wrap the client as a `matrix` network connector so rooms become portals; beeper/reddit is
  exactly that pattern. Identities are MXIDs with no phone or email keys.
- **Risk:** none. **Effort M** without E2EE, **L** with verification and key backup.

### Reddit

- **Chat is Matrix:** the homeserver is `https://matrix.redditspace.com`, with `t2_` user IDs, custom
  endpoints for pagination and threads, message requests through `rooms.peek`, and media from
  `/media/v3/download`.
- **Connector:** github.com/beeper/reddit, a bv2 connector using mautrix-go as the Matrix client (3 stars,
  pushed 2026-11-23, **no licence file**).
  - Login: username, then password inside a hidden captcha webview, then optional TOTP with a fresh
    captcha. The session cookies are exchanged for chat credentials and kept to renew the session.
  - Supports DMs, groups, new chats, text and media, replies, reactions, read receipts, typing, block
    and unblock. Its README says it is "not an official Reddit API integration".
- **Licence:** without a licence the code can't be reused. Ask the author, or reimplement on the
  native Matrix client (the same code).
- **Data API:** not viable.
  - The free tier is 100 queries per minute per OAuth client. The $0.24 per 1,000 calls rate dates
    from June 2023; commercial use is now negotiated.
  - The Responsible Builder Policy (Nov 2025) requires approval before any access. Self-service keys
    reportedly ended then, and personal scripts are reportedly denied.
  - It never exposed chat anyway.
  - https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/ ·
    https://data365.co/blog/reddit-api-pricing
- **Legacy private messages** were folded into chat in 2023–24 **[unverified that the old endpoints
  still accept writes]**.
- **Risk:** medium (an unofficial client behind a captcha login). **No E2EE. Effort M.**

### Steam chat (asked for specifically)

- **Protocol:** Steam CM servers over WebSocket (`wss://cmp1-*.steamserver.net`) carrying protobufs.
  - Modern chat uses unified service methods: `FriendMessages.SendMessage#1`, and `ChatRoom.*` for
    group chats.
  - Login uses `IAuthenticationService`. Either `BeginAuthSessionViaCredentials` (password plus a
    Steam Guard email/TOTP code or a mobile confirmation) or `BeginAuthSessionViaQR`. Then
    `PollAuthSessionStatus` returns a refresh token. https://steamapi.xpaw.me/IAuthenticationService
- **Libraries:**
  - Philipp15b/go-steam (432 stars, last push 2024-03, BSD-style) uses the legacy `CMsgClientFriendMsg`
    chat and the old login, with no `IAuthenticationService` or QR.
  - Small forks exist (keithah/go-steam, pushed 2026-10), and steam-proto-go generates Go from the
    protobufs (0 stars).
  - The references are SteamKit2 (C#, LGPL-2.1, 3,239 stars, active 2026-11) and node-steam-user
    (MIT, 1,126 stars, last push 2025-12).
- **Bridges:**
  - jasonlaguidice/matrix-steam-bridge: Go bridgev2 plus a C# SteamKit2 sidecar over gRPC, 28 stars,
    pushed 2026-11-11, no licence. It does QR and password login with Steam Guard, text, images,
    reactions and presence. A .NET sidecar can't ship on Android, so it is a reference only.
  - sleamdge (slidge, Python) is active, v0.5.0 released 2026-10-01.
  - mx-puppet-steam is deprecated.
- **Android/Go:** feasible as a native Go source: generate Go from SteamKit2's protobufs
  (SteamDatabase/Protobufs) and port the login and chat-service calls. No server needed.
- **Risk:** low to medium. The Subscriber Agreement forbids unauthorized automation, but chat-only
  clients (Pidgin and bitlbee plugins) have run for years with no known bans **[unverified]**.
- **Features:** friend DMs with history, group chats, images (HTTP UGC upload), emoticons and
  stickers, reactions (`UpdateMessageReaction`), read state (`AckMessage`), typing, presence. No E2EE.
- **Effort:** NL first (S, live messages only); native **L**.
- Sources: https://github.com/jasonlaguidice/matrix-steam-bridge · https://pypi.org/project/sleamdge/ ·
  https://github.com/SteamRE/SteamKit · https://github.com/DoctorMcKay/node-steam-user ·
  https://github.com/Philipp15b/go-steam

### IRC

- **Ready connector:** mautrix/irc (bv2, AGPL, pushed 2026-11-16).
- **Go libraries:**
  - ergochat/irc-go (ISC, from the Ergo authors, best IRCv3 support).
  - lrstanley/girc (MIT, active).
  - thoj/go-ircevent (BSD-3, simple).
- **IRCv3 to use:** SASL, `draft/chathistory` with `draft/read-marker` (soju and Ergo support both
  **[read-marker draft status unverified]**), `server-time`, `echo-message`, `+draft/react`,
  `+draft/reply`.
- **Mobile:** IRC needs a persistent connection, so in practice the user runs a bouncer (soju, ZNC)
  with chathistory, and the phone reconnects and backfills. The bouncer is a user-owned server.
- **Risk:** none. **No E2EE. Effort S** with mautrix/irc, **M** custom.

### XMPP / Jabber

- **Go libraries:** xmppo/go-xmpp (BSD-3, 555 stars, active, fewer XEPs) and mellium.im/xmpp (BSD-2,
  better designed, last push 2025-11).
- **OMEMO in Go is immature.**
  - Candidates: codeberg.org/mellium/omemo, meszmate/xmpp-go `crypto/omemo` (v2), jim-ww/omemo-go.
    None is audited.
  - Many contacts still use legacy OMEMO 0.3, so `most` would need both versions **[unverified gaps]**.
- **XEPs for Conversations parity:** MAM (0313), Carbons (0280), Stream Management (0198), HTTP Upload
  (0363), Reactions (0444), Chat Markers (0333), Retraction (0424), Corrections (0308), MUC (0045).
  Push (0357) needs an app server, so skip it.
- **Effort M** without OMEMO, **L–XL** with it.

### Bluesky DMs

- **Path:** mautrix/bluesky (bv2, AGPL, pushed 2026-11-20).
- **API:** `chat.bsky.convo.*`, proxied through the PDS with
  `atproto-proxy: did:web:api.bsky.chat#bsky_chat`. The library is indigo (Apache-2.0).
- **Login:** an app password with "Allow access to your direct messages" ticked.
- **Features:** DMs, group chats (launched 2026-06-11, up to 50 members), reactions, replies, read
  state. No media in DMs yet. No E2EE.
- **Risk:** none (official API). **Effort S.**
- Sources: https://techcrunch.com/2026/06/11/bluesky-launches-group-chats-as-company-shifts-focus-to-community-features/ ·
  https://atp.readthedocs.io/en/latest/dm.html

### Mastodon DMs

- Statuses with `visibility=direct`, read through `/api/v1/conversations` and the streaming `direct`
  channel. Library: mattn/go-mastodon (MIT, active).
- **Login:** OAuth app registration per instance through the API (no console), or a personal token.
- **Features:** DMs as mention threads, media, favourites. No E2EE. **Effort S–M.**

### Nostr DMs

- NIP-17: a gift-wrapped kind 14 inside a seal (kind 13), encrypted with NIP-44. NIP-04 is deprecated.
- nbd-wtf/go-nostr is archived; use its successor `fiatjaf.com/nostr`.
- **Login:** an nsec key, or a NIP-46 remote signer (Amber on Android). Relays are third-party.
- **Features:** DMs, small groups, reactions (kind 7), media by URL (Blossom). No read receipts.
- **Effort M.** It does **not** reach Bitchat DMs (section 5).

### Farcaster direct casts

- Not part of the protocol. The only routes are Warpcast's "Programmable DCs" API key (sending only,
  1024 characters, described as due for replacement **[unverified]**) or Neynar (paid). **M**, unstable.

### Twitch chat and whispers

- **Chat:** IRC at `irc.chat.twitch.tv`, or EventSub over WebSocket (`channel.chat.message`). Neither
  needs a webhook server.
- **Whispers:**
  - Receive through EventSub `user.whisper.message`.
  - Send through `POST /helix/whispers`. Sends are capped at 500 characters to new recipients, and
    Twitch may drop them silently.
- **Login:** OAuth device code, with a client ID the user registers in the Twitch dev console.
- **Features:** text only. **Effort S–M.**

### Xbox and PlayStation messages

- No public APIs. Reverse-engineered endpoints exist (Xbox `xblmessaging.xboxlive.com` with Microsoft
  account auth; PSN `gamingLoungeGroups` with an NPSSO cookie, as in psn-api) **[unverified]**.
- Ban risk is medium. Native would be L, so use NL instead.

### GitHub notifications

- REST `/notifications` with a personal token. Poll, honouring `X-Poll-Interval` and `Last-Modified`.
  Mark read with `PATCH /notifications/threads/{id}`. Library: google/go-github (BSD-3).
- Not chat: each thread is an item that links to the web. **Effort S.**

### Keybase

- `keybase chat api` talks JSON to the local Keybase daemon, which is impractical on Android. The
  product has been effectively unmaintained since Zoom's 2020 acqui-hire, though keybase/client is
  still pushed. **Effort L, poor value.**

### Tox

- c-toxcore with TokTok/go-toxcore-c (GPL-3.0, cgo + libsodium). Peer-to-peer over a DHT, and it also
  works offline on a LAN. There is no offline delivery: both ends must be online, which is bad on a
  phone. **Effort M–L**, low value.

### Work chat

- **Zulip:** mautrix/zulip (bv2, new). **S–M.**
- **Mattermost:** the official Go `Client4` plus its WebSocket, with a personal access token. **M.**
- **Rocket.Chat:** Go SDK, REST plus realtime, personal access token. **M.**
- **Nextcloud Talk:** OCS REST with an app password and long-polling. **M.**
- **Webex:** an integration the user creates (personal tokens last 12 hours); poll, because real time
  needs a webhook. **M–L.**
- **Zoom Team Chat:** a user-managed OAuth app (the user creates one for Zoom meetings anyway); poll,
  because events need a webhook. **M–L.**
- Teams and Google Chat are above. The value depends entirely on whether Matus uses these; none is
  in his current Beeper set.

### Consumer apps with no safe native path

| App | Popularity | Why not native | Path |
|---|---|---|---|
| Viber | Reportedly big in Mongolia; mid-tier in Slovakia | The Chat/Bot API is for public bots and needs a webhook | NL |
| WeChat | China | matrix-wechat is stale and needs a Windows WeChat client; unofficial protocols get accounts banned | NL |
| KakaoTalk | Korea | Kakao's policy forbids third-party clients; high ban risk (node-kakao is archived) | NL |
| Zalo | Vietnam | Only the unofficial zca-js (TypeScript); a port would be L | NL |
| Snapchat | Canada (young users) | No API | NL |
| TikTok DMs, Threads DMs | | No API | NL |
| Pokec.sk | Slovakia, still alive but declining | No API | NL |

### WhatsApp Business, Facebook Pages

- **WhatsApp Business app:** a normal WhatsApp account to whatsmeow, so it already works.
- **WhatsApp Cloud API and Facebook Page inboxes:** delivered only by webhook to a public HTTPS server,
  which conflicts with no-server. Out of scope.

### Email beyond Gmail

- **Generic IMAP/SMTP (P2):** the same code as Gmail without the `X-GM-*` items. emersion/go-imap v2
  is an option where Gmail's raw items aren't needed. Threads come from `References`/`In-Reply-To`.
  IDLE on INBOX plus a periodic pass over Sent. **M** for the source, then **S** per preset.
- **Outlook.com and Microsoft 365:** basic auth is off, so IMAP and SMTP need XOAUTH2
  (`IMAP.AccessAsUser.All`, `SMTP.Send`). The user creates an Entra public-client app with a loopback
  redirect, mirroring the Google flow; Microsoft 365 tenants may require admin consent. Graph mail
  pushes only by webhook. EWS retires for Exchange Online in October 2026, so avoid it. **M.**
- **iCloud Mail:** `imap.mail.me.com:993`, `smtp.mail.me.com:587`, with an app-specific password. **S.**
- **Yahoo, AOL, Zoho, GMX, Seznam:** IMAP with app passwords. **S** each.
- **Slovak providers:** azet.sk uses `imap.azet.sk:993` and `smtp.azet.sk:465`; centrum.sk uses
  `imap.centrum.sk:993`. Zoznam.sk **[unverified]**. **S** each.
- **Fastmail:** IMAP with an app password (**S**), or JMAP through rockorager/go-jmap with EventSource
  push, which needs no server and gives real thread IDs (**M**).
- **Proton Mail:** on macOS, Proton Mail Bridge (paid plans) exposes IMAP/SMTP on 127.0.0.1, so the
  generic source works (**S**). On Android only the unofficial go-proton-api or hydroxide would work
  (**L**, with account risk).
- **Tuta:** no IMAP, so NL only.
- **POP3 (P2):** polls, local read state. Lowest value; keep it last.

### Android NotificationListener (P3)

- **What it gets:** `MessagingStyle` notifications carry the conversation title, sender `Person`s and
  the last several messages (`EXTRA_MESSAGES`). Conversation shortcut IDs give stable chat IDs and
  avatars.
- **Actions:** inline replies through the notification's `RemoteInput`, and "Mark as read" where the
  app offers it, only while the notification is posted.
- **Limits:**
  - No history before install, no media, no edits, no receipts.
  - Nothing arrives while a chat is muted or the app is open; long messages are truncated.
  - Android 15 hides OTP content from listeners.
  - On Android 13+, a sideloaded app needs "Allow restricted settings" in App info before notification
    access can be granted.
- **Risk:** none with networks. **Effort M:** a generic adapter that ignores packages `most`
  already bridges.
- **Covers:** Viber, Snapchat, WeChat, KakaoTalk, Threads, TikTok, Steam, Xbox, PlayStation, Pokec and
  Tuta, at reduced fidelity.

### SMS, RCS and iMessage

- **SMS/MMS:** P1 through Google Messages pairing. P3 native fallback: READ_SMS read-only plus replies
  through the messaging app's notification (**M**). The default-SMS role stays a non-goal because it
  would break RCS in Google Messages.
- **RCS:** no public client API on Android; gmessages is the only path.
- **iMessage:**
  - On macOS: chat.db plus AppleScript (P2, platform-imessage).
  - On Android: Beeper Mini (pypush) is dead. The remaining routes need the user's Mac (a BlueBubbles
    server, or platform-imessage relaying), and Chesly relays through a Mac plus its servers.
    imessage.md rules out routes without a Mac.
  - Apple's RCS support means iPhone users already reach Android over RCS.

### Regional relevance (Matus: Slovakia, Canada, Mongolia)

- **Mongolia:** Messenger reaches about 80% of the population; Viber is reportedly big; Telegram and
  WhatsApp follow. That makes the NotificationListener (for Viber) worth more than its P3 slot.
- **Slovakia:** WhatsApp, Messenger, then Telegram; Viber is mid-tier. Pokec.sk is still alive with no
  API. Email on Azet, Centrum, Zoznam and Seznam.
- **Canada:** Messenger 79%; WhatsApp has the most monthly active users; iMessage is big; Instagram,
  Snapchat and Discord among younger users.
- Shares come from secondary sources (DataReportal-style country reports) **[unverified exact
  figures]**.

## 5. Local-network and offline messaging (Bitchat and friends)

### Bitchat (asked for specifically)

- **What it is:** a Bluetooth Low Energy mesh messenger released by Jack Dorsey in July 2025. No
  accounts, no phone numbers, no servers.
  - iOS/macOS (Swift): https://github.com/permissionlesstech/bitchat, licence **Unlicense**.
  - Android (Kotlin): https://github.com/permissionlesstech/bitchat-android. Its `LICENSE.md` is
    **GPL-3.0**, despite what its README says.
- **Protocol (open and documented):** WHITEPAPER.md v2.0, with golden test vectors in bitchat-android.
  - Packets use a compact `BinaryProtocol` format. Each node relays hop by hop with a TTL of 7, with
    dedup by packet ID and store-and-forward for peers that come back.
  - Private sessions use `Noise_XX_25519_ChaChaPoly_SHA256`, and packets carry Ed25519 signatures.
  - Large messages are split into fragments of about 469 bytes to fit BLE.
- **Internet fallback (Nostr), correction:** Bitchat reuses NIP-17/59 kind numbers, but its own
  SECURITY.md says it is **not** NIP-17/44/59 compatible. It encrypts with XChaCha20-Poly1305 using
  secp256k1 ECDH and HKDF. A generic Nostr source would **not** get Bitchat DMs. Private DMs over Nostr
  go only to mutual favourites.
- **No usable Go port:** prestonw/bitchatgo is stale.
- **Privacy caveats:** a fixed BLE service UUID makes Bitchat users detectable nearby, and the peer
  ID is stable.
- **Recommended path: a native Bitchat peer.**
  - A Kotlin GATT helper (scan, advertise, connect) passes raw frames over JNI to a Go protocol core:
    the packet codec, relay and dedup, fragments, and Noise XX through flynn/noise (BSD).
  - Validate the core against bitchat-android's golden vectors. Messages enter the store through
    `ingest`, like any source.
  - Each `most` device becomes a relay node.
  - On macOS, the Swift helper does the same over CoreBluetooth, which supports both the central and
    peripheral roles.
  - Writing the core from the whitepaper keeps `most` clear of the Android repo's GPL-3.0.
- **Effort:** **L** for text DMs and public local rooms; **XL** with files, voice, couriers
  (store-and-forward carriers), the Nostr fallback and Wi-Fi Aware.
- **Value:** low for day-to-day inbox volume, high for festivals, outages and travel. Zero ban risk.

### Android requirements for any BLE mesh

- `BLUETOOTH_SCAN` (with `neverForLocation`), `BLUETOOTH_ADVERTISE`, `BLUETOOTH_CONNECT`, and a
  `connectedDevice` foreground-service type beside the existing one.
- Continuous scanning and advertising costs noticeable battery, so the mesh must be **opt-in**, off
  by default, and measured on the test phone before it ships.

### Mesh and offline options, ranked

| # | System | Transport and stack | Go / Android | Licence | Effort | Notes |
|---|---|---|---|---|---|---|
| 1 | **Bitchat** | BLE mesh, Noise XX; documented binary protocol | Native peer: Kotlin GATT + Go core | Unlicense (iOS) / GPL-3.0 (Android) | L (XL full) | The one with real users and an interoperable, documented protocol |
| 2 | **Berty / Wesh** | libp2p with BLE, mDNS and multipeer drivers | **Pure Go** (`berty.tech/weshnet`, active), gomobile-ready | Apache-2.0 / MIT | M–L | The cleanest fit for a Go core; the network is small |
| 3 | **Meshtastic** | LoRa radios (kilometres of range); the phone drives a radio over BLE, serial or TCP with protobufs | Go protobuf bindings exist | GPL-3 | M | Needs a $20–60 LoRa radio, **a purchase that needs Matus's approval**. The practical off-grid option, for example in rural Mongolia |
| 4 | **Delta Chat** | Email (IMAP/SMTP), Autocrypt; chatmail relays | chatmail/core JSON-RPC server (Rust) | MPL-2.0 | M (S as plain email) | Messages already arrive in any IMAP inbox; full fidelity through the JSON-RPC core |
| 5 | **Bonjour / link-local XMPP (XEP-0174)** | mDNS + direct TCP on the LAN, no server | Go: hashicorp/mdns + an XMPP stream | — | S–M | Chats with Pidgin and similar clients on the same Wi-Fi; almost no users left |
| 6 | **Tox** | DHT P2P; also works over a LAN offline | go-toxcore-c (cgo) | GPL-3.0 | M–L | No offline delivery |
| 7 | **Quick Share** | BLE + Wi-Fi Direct, file transfer only; AirDrop interop since Nov 2025 | Open reimplementations NearDrop (macOS) and rquickshare | — | M | Files, not chat |
| 8 | **Briar** | Tor; Bluetooth and Wi-Fi locally (Bramble, Java) | Java; briar-headless REST | GPL-3 | L | **Maintenance mode since 2026-07-09** (https://briarproject.org/news/2026-maintenance-mode/). Not recommended |
| — | Reticulum / LXMF | Any medium, Python only | no Go | Reticulum licence | XL | Skip |
| — | Bridgefy | Closed SDK, crypto broken in published research | — | proprietary | — | Not recommended |
| — | FireChat, Serval | — | — | — | — | Dead |
| — | Apple local messaging | iMessage needs internet; AirDrop is files | — | — | — | Skip |

**Recommendation:**

- If Matus wants one, build the **Bitchat native peer** (L) first, behind an opt-in switch.
- Add **Meshtastic** for real off-grid range once he approves buying a radio.
- **Berty** is the cheapest to embed technically, but few people use it.
- Delta Chat comes for free as email once generic IMAP exists.

## 6. Privacy-focused E2EE messengers

| App | Protocol and stack | Third-party clients? | Path for `most` | Effort |
|---|---|---|---|---|
| Signal | Signal protocol; libsignal (Rust) | Tolerated for linked devices | bv2 mautrix-signal | M |
| SimpleX | SMP relays; AGPL Haskell core | Yes: its CLI WebSocket JSON API is meant to be driven | Run the CLI as a sidecar on macOS; on Android, embed the Haskell core | M (macOS), L (Android) |
| Session | Session protocol over the Oxen onion network; `libsession-util` (C++) | No official client API; no forward secrecy yet (V2 pending) | cgo to libsession | L–XL |
| Threema | NaCl; proprietary servers | No: the Gateway is paid and business-only; unofficial clients are dead or risky | NL | XL native / S NL |
| Wire | MLS (core-crypto, Rust) and Proteus | No third-party personal API | — | XL |
| Jami | OpenDHT, P2P (C++) | Yes | cgo to libjami | L–XL |
| Tox | c-toxcore | Yes | go-toxcore-c | M–L |
| Element / Matrix | Olm/Megolm | Yes | native Matrix client (section 4) | M–L |
| Delta Chat | Autocrypt email | Yes | IMAP, or chatmail/core JSON-RPC | S / M |

## 7. Notable surprises

- Skype is gone (May 2025), so it drops from every list.
- Ready Go bridgev2 connectors exist for more networks than the roadmap assumes: Reddit
  (beeper/reddit, though unlicensed), IRC (mautrix/irc), Zulip, Bluesky, GroupMe and Tumblr. Each is
  S, apart from the licence question.
- Reddit chat is Matrix (`matrix.redditspace.com`), and the Reddit Data API is closed to personal
  scripts since the Responsible Builder Policy (Nov 2025). The only path is the cookie and captcha
  login in beeper/reddit.
- Bitchat's Nostr fallback looks like NIP-17 but is deliberately incompatible, so a Nostr source does
  not get halfway to Bitchat. Its Android repo is GPL-3.0, not public domain.
- Briar went into maintenance mode on 2026-07-09.
- Viber, the reported runner-up in Mongolia and mid-tier in Slovakia, has no path but the
  NotificationListener, which raises that P3 item's value.
- Steam has no maintained Go client; the native route is generating Go from Valve's protobufs and
  porting SteamKit2's auth and chat calls.
- X now has an official E2EE Chat API, but it is paid and webhook-based. The cookie bridge already
  decrypts XChat.
- Chesly is fully server-side, and Beeper still runs 8 networks only in its cloud. So `most` is the
  only on-device option for Slack, Discord, Google Messages, Google Chat, LINE and Reddit with several
  accounts.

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
- https://github.com/mautrix/signal · https://github.com/mautrix/discord ·
  https://github.com/mautrix/slack · https://github.com/mautrix/twitter ·
  https://github.com/mautrix/gvoice · https://github.com/mautrix/googlechat ·
  https://github.com/mautrix/bluesky · https://github.com/mautrix/irc ·
  https://github.com/mautrix/zulip · https://github.com/mautrix/imessage
- https://github.com/beeper/line · https://github.com/beeper/teams · https://github.com/beeper/reddit ·
  https://github.com/beeper/groupme · https://github.com/beeper/tumblr-dms
- https://github.com/jasonlaguidice/matrix-steam-bridge · https://pypi.org/project/sleamdge/
- https://github.com/matrix-org/matrix-appservice-irc · https://github.com/hifi/heisenbridge ·
  https://codeberg.org/slidge · https://gitlab.com/mx-puppet
- https://github.com/whyyor/tuimessenger (prior art for an in-process Matrix side)
- https://mau.fi/blog/2026-07-mautrix-release/

Networks and APIs:

- Discord self-bots: https://support.discord.com/hc/articles/115002192352
- Skype retirement: https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472
- Reddit: https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/ ·
  https://data365.co/blog/reddit-api-pricing
- Bluesky: https://atp.readthedocs.io/en/latest/dm.html ·
  https://techcrunch.com/2026/06/11/bluesky-launches-group-chats-as-company-shifts-focus-to-community-features/ ·
  https://github.com/bluesky-social/indigo
- Mastodon: https://docs.joinmastodon.org/methods/conversations/ · https://github.com/mattn/go-mastodon
- Nostr: https://github.com/nostr-protocol/nips/blob/master/17.md
- Steam: https://steamapi.xpaw.me/IAuthenticationService · https://github.com/SteamRE/SteamKit ·
  https://github.com/DoctorMcKay/node-steam-user · https://github.com/Philipp15b/go-steam ·
  https://github.com/SteamDatabase/Protobufs
- IRC: https://github.com/ergochat/irc-go · https://github.com/lrstanley/girc · https://soju.im ·
  https://ircv3.net/specs/extensions/chathistory
- XMPP: https://github.com/xmppo/go-xmpp · https://mellium.im/xmpp ·
  https://xmpp.org/extensions/xep-0174.html
- Matrix client: https://github.com/mautrix/go
- Telegram (reference only): TDLib, https://github.com/tdlib/td
- Email: https://jmap.io · https://git.sr.ht/~rockorager/go-jmap ·
  https://learn.microsoft.com/en-us/exchange/client-developer/legacy-protocols/how-to-authenticate-an-imap-pop-smtp-application-by-using-oauth ·
  https://support.apple.com/en-us/102525 · https://proton.me/mail/bridge
- Android NotificationListener: https://developer.android.com/reference/android/service/notification/NotificationListenerService
- Mesh: https://github.com/permissionlesstech/bitchat ·
  https://github.com/permissionlesstech/bitchat-android · https://github.com/flynn/noise ·
  https://briarproject.org/news/2026-maintenance-mode/ · https://github.com/berty/weshnet ·
  https://meshtastic.org · https://reticulum.network · https://github.com/chatmail/core
- Beeper and Chesly: see the sources in [beeper-chesly-features.md](beeper-chesly-features.md).
