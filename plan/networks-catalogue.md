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

- **Status:** `shipped` (code on main), `P1-wip` (P1, being built), `building` (being implemented
  now, as of 2026-11-23), `P1`, `P2`, `P3`, `—` (not planned).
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
| Signal | chat | **building** (was P2) | bv2 mautrix-signal | linked-device QR | Rust libsignal-ffi; Android build verified |
| Discord | chat | **building** (was P2) | legacy mautrix-discord; bv2 only on the unreleased `megadiscord` branch | browser / token / QR | Self-bot ToS risk |
| macOS contacts | contacts | P2 | helper CNContactStore | permission | |
| Instagram | chat | P3 | bv2 `pkg/igconnector` in the mautrix/meta repo (separate from the Messenger connector since v26.07) | cookies, or username and password (v26.10+) | Meta risk |
| LINE | chat | P3 | bv2 beeper/line | email + password | Single session |
| X / Twitter | chat | P3 | bv2 mautrix-twitter | cookies | XChat E2EE supported |
| Google Voice | chat | P3 | bv2 mautrix-gvoice | cookies | Sending shells out to Electron for signatures |
| Google Chat | chat | P3 | legacy mautrix-googlechat (Python); only a pre-alpha community Go port | cookies | Port needed |
| Microsoft Teams | chat | P3 | bv2 beeper/teams (personal), community YourSandwich/mautrix-teams (work) | device code / client tokens | Both experimental |
| Native SMS read fallback | chat | P3 (Android) | helper Telephony provider | READ_SMS | Read-only, no RCS |
| NotificationListener fallback | chat (any app) | P3 (Android) | NL | notification access | No history, no media |

### What Beeper and Chesly support that `most` does not plan

| Network | Beeper | Chesly | Best path for `most` | Effort |
|---|---|---|---|---|
| Tumblr | on-device | — | bv2 beeper/tumblr-dms | S |
| GroupMe | Cloud only | — | bv2 beeper/groupme (in development) | S |
| Reddit (**building**) | Cloud only | listed | bv2 raymand211092/mautrix-reddit (MIT); beeper/reddit has **no licence** and can't be embedded | M |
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
| Matrix (native client) | chat | go-lib mautrix-go client + goolm crypto | no (uses existing homeservers) | M (no E2EE) / L | Any homeserver, and the same client code as Reddit chat (section 4) |
| IRC | chat | go-lib ergochat/irc-go with SASL (mautrix/irc is bv2 but "very early stage") | no; a user bouncer (soju/ZNC) helps | S–M | Cheap; low inbox value |
| XMPP / Jabber | chat | community bv2 keplersj/mautrix-xmpp (MIT), or go-lib xmppo/go-xmpp / mellium.im/xmpp | no | S–M (bv2) / M; L–XL with OMEMO | Niche |
| Bluesky DMs | chat | bv2 mautrix/bluesky | no | S | Cheap, official API |
| Mastodon DMs | social DM | go-lib mattn/go-mastodon | no | S–M | DMs are direct-visibility posts |
| Nostr DMs (NIP-17) | chat | go-lib `fiatjaf.com/nostr` | no (public relays) | M | Not Bitchat-compatible (section 5) |
| Steam chat | gaming chat | Go client generated from Steam protobufs; NL meanwhile (the community bridge needs a C# sidecar) | no | L | Section 4 |
| Bitchat (**building**) | local mesh | native peer: Kotlin GATT helper + Go protocol core | no | L (XL full) | Section 5 |
| Berty, Meshtastic, Delta Chat, Bonjour, Tox | local / offline | section 5 (Meshtastic: community bv2 kabili207/matrix-meshtastic) | no (Meshtastic needs a radio) | S–L | Section 5 |
| Nearby: LocalSend, Quick Share, KDE Connect, AirDrop arrivals, Bonjour chat | local network | a `nearby` source (section 6) | no | S–L | LocalSend first |
| Reddit (**building**) | social chat | community bv2 raymand211092/mautrix-reddit (MIT); beeper/reddit is unlicensed | no | M | Data API closed to personal use |
| Microsoft Teams (work/school) | work chat | community bv2 YourSandwich/mautrix-teams (client tokens, no Azure app); or Graph with the user's Entra app, polling | no (bv2) / user app + tenant consent (Graph) | M (bv2) / L | Depends on employer policy |
| Skype | — | retired 5 May 2025 (moved to Teams Free) | — | — | Dead |
| Google Chat | work chat | port mautrix-googlechat (Python, cookies); Deniel9204/mautrix-googlechat is a pre-alpha Go port | no | L | Chat API needs Workspace + GCP |
| Zulip | work chat | bv2 mautrix/zulip (v0.2511.0) | no | S–M | Only if used |
| Mattermost | work chat | community bv2 (bostrot, Apache-2.0; aiku), or the Go `Client4` | no | S–M | Only if used |
| Rocket.Chat, Nextcloud Talk | work chat | go-lib / api with personal token (community bv2 sntxrr/matrix-nctalk for Talk) | no | M each | Only if used |
| Webex, Zoom Team Chat | work chat | api with a user-created app, polling | user app | M–L | Low |
| Session, SimpleX, Threema, Wire, Jami | E2EE chat | section 7 | no | M–XL | SimpleX via its CLI API is the only practical one |
| Viber, WeChat, KakaoTalk, Zalo, Snapchat, TikTok, Threads, Pokec, QQ | consumer chat | NL (community bv2 for KakaoTalk, TikTok and QQ exist, see section 3) | no | S | No safe native path |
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

**Being implemented now (2026-11-23), so not ranked:** Slack (P1), **Signal**, **Discord** (on a
pinned `megadiscord` commit), **Reddit** (Matrix-based chat) and **Bitchat** (native BLE peer).
Their sections below keep the research notes.

The rest is ranked by value to a personal unified inbox against effort. Value means how many of
Matus's real conversations it brings in (Slovakia, Canada and Mongolia) and how safe it is.

| # | Candidate | Effort | Why |
|---|---|---|---|
| 1 | **Generic IMAP with presets** (iCloud, Outlook via XOAUTH2, Yahoo, Fastmail, Azet, Centrum, Seznam, Zoho, GMX) | M, then S per preset | Reuses the Gmail code. Every extra mailbox is high-volume traffic keyed by email address. Outlook needs the user's own Entra app registration. |
| 2 | **Instagram** | S–M | Pure Go and in the same mautrix/meta module already linked. But since v26.07 it is its own connector (`pkg/igconnector` with `instameow`), wired up separately from Messenger. Login is cookies, or username and password (v26.10+). Instagram DMs are a major channel in Canada. Same Meta checkpoint rules: add it alone, days apart. |
| 3 | **NotificationListener fallback** (Android) | M | One feature brings in **Viber**, which is big in Mongolia and mid-tier in Slovakia, plus Snapchat (Canada), WeChat, KakaoTalk, Threads, TikTok, Steam and Pokec. Zero ban risk; the cost is no history or media. |
| 4 | **iMessage on macOS** | M–L | Already P2; iMessage is big in Canada. The MIT Swift code exists. Mac-only by design. |
| 5 | **Google Calendar** | M | Already P2; it reuses the OAuth grant, and activities and dedup are designed. Completes the "BlackBerry Hub" picture. |
| 6 | **Native Matrix client** | M (no E2EE) / L | Cheaper now that Reddit is being built: Reddit chat *is* a Matrix client against `matrix.redditspace.com`, so the same mautrix-go client code, generalised to any homeserver with E2EE through goolm, reaches Element and every other Matrix user. |
| 7 | **LINE** | S–M | beeper/line is MIT, active and pure Go apart from an `ffmpeg` exec for media (bundle it, or skip media conversion on Android). Login by QR or email and password; Letter Sealing E2EE. A single session, and not big in Matus's regions; it ranks this high only because it is nearly free. |
| 8 | **X / Twitter** | S–M | mautrix-twitter already handles XChat E2EE (Juicebox passcode recovery). Its last release is v0.2609.0, so check that it builds against the pinned mautrix-go. The official X Chat API is paid and webhook-based. |
| 9 | **Bluesky DMs** | S–M | mautrix/bluesky is a bv2 DM bridge on the official chat API with an app password. Its last release is v0.2510.0, so it may need a newer commit to match the release set. Bluesky has group chats since June 2026; there is no media in DMs yet. |
| 10 | **Nearby source: LocalSend first** | S–M | A Go LocalSend v2 peer (open spec, MIT Go implementation) lets files, links and text from people nearby land in the inbox, on both Android and macOS, with no account and no risk. Quick Share and KDE Connect can follow (section 6). |

Honourable mentions:

- **IRC (S–M):** a native ergochat/irc-go client with SASL, best behind the user's soju or ZNC bouncer.
  mautrix/irc is too early (section 4).
- **XMPP (M; L–XL with OMEMO):** a native mellium.im/xmpp client, or keplersj/mautrix-xmpp for a quick
  start (section 4).
- **Community connectors for work chat (S–M each, if Matus uses them):** Microsoft Teams work/school
  (YourSandwich/mautrix-teams, AGPL, client tokens, no Azure app) and Mattermost (bostrot,
  Apache-2.0; aiku). Each is young; check its mautrix-go version against the release set.
- **Tumblr, GroupMe, Zulip (S each):** bv2 connectors exist (beeper/tumblr-dms v0.1.0, beeper/groupme
  in development, mautrix/zulip v0.2511.0); only if Matus uses them.
- **Steam chat (L):** Matus asked for it. Use NL now (S); a native Go client is L (section 4).

## 3. Bridges: the mautrix family and other Matrix bridges

"In-process?" means the bridge could be linked into the Go core, like the shipped connectors.

| Bridge | Lang | bridgev2? | Licence | Activity | In-process? | Notes |
|---|---|---|---|---|---|---|
| mautrix-whatsapp, -telegram, -meta, -gmessages, -linkedin | Go | yes | AGPL | monthly | yes (shipped) | Release set v0.2611.0 |
| mautrix-slack | Go | yes | AGPL | monthly | yes (P1-wip) | |
| mautrix-signal | Go + cgo + Rust FFI | yes | AGPL | monthly | yes, with `libsignal-ffi` (built per target, e.g. by beeper/libsignal) and `libc++_shared.so` | Verified on the emulator; the Rust build is the cost |
| Instagram: `pkg/igconnector` + `instameow` in mautrix/meta (`cmd/mautrix-instagram`) | Go | yes | AGPL | monthly | yes, wired up separately from Messenger | Since v26.07 the meta connector is Messenger-only. Login: cookies, or username and password (v26.10+) |
| mautrix-twitter | Go | yes | AGPL | last release v0.2609.0 | yes | Handles XChat E2EE |
| mautrix/bluesky | Go | yes | AGPL | last release v0.2510.0; pushed 2026-11-20 | yes | DMs and groups |
| mautrix/zulip | Go | yes | AGPL | release v0.2511.0 | yes | |
| mautrix/irc | Go | yes | AGPL | no release, "very early stage" | yes | Not ready |
| mautrix-discord | Go | `main` legacy (v0.7.7, mautrix-go v0.16); bv2 on the `megadiscord` branch (414 commits ahead, active, "NOT ready", no release) | AGPL | active | only by pinning a `megadiscord` commit | Login by browser, token or QR; its docs note the ban risk |
| mautrix-gvoice | Go | yes | AGPL | pushed 2026-11-23 | not on Android as-is: sending shells out to Electron for WAA/botguard signatures, re-run hourly | Replace with a WebView or JS runtime (goja) **[unverified feasibility]** |
| mautrix-googlechat | Python (master); Go `megabridge` branch stale since 2025-04 | legacy | AGPL; licence exceptions cover Beeper and Element only | stale | no | The only active Go option is Deniel9204/mautrix-googlechat, pre-alpha |
| mautrix-imessage | Go | legacy | AGPL | slow | macOS only | `most` uses platform-imessage instead |
| jasonlaguidice/imessage | Go + Rust FFI (rustpush) | yes **[unverified]** | **[unverified]** | community | no: needs a Mac's hardware key | iMessage without Messages.app; imessage.md rules out such routes |
| beeper/line | Go (+ `ffmpeg` exec for media) | yes | **MIT** | active | yes, media conversion needs ffmpeg | QR or email+password, Letter Sealing |
| beeper/teams | Go | yes | AGPL | experimental, pushed 2026-09 | yes | Consumer teams.live.com only; polling |
| beeper/reddit | Go | yes | **no licence** | pushed 2026-11-23 | **no**: can't be embedded without a licence | DMs, groups, media, replies, reactions, receipts, typing |
| raymand211092/mautrix-reddit | Go | yes | MIT | 2026-01 | yes | The embeddable Reddit option **[unverified feature set]** |
| beeper/groupme | Go | yes | AGPL | in development | yes | |
| beeper/tumblr-dms | Go | yes | AGPL | v0.1.0 | yes | |
| YourSandwich/mautrix-teams | Go | yes | AGPL | community | yes | Teams work/school with client tokens, no Azure app |
| bostrot mattermost bridge; aiku | Go | yes | Apache-2.0 (bostrot) | community | yes | Mattermost |
| keplersj/mautrix-xmpp | Go | yes | MIT | community | yes | XMPP **[unverified OMEMO support]** |
| libhwang50/kakaobridge | Go (pure-Go LOCO) | yes | **[unverified]** | new | yes | KakaoTalk; Kakao's policy forbids third-party clients, high ban risk |
| duo/matrix-qq | Go | yes **[unverified]** | **[unverified]** | community | yes **[unverified]** | QQ (China) |
| httpjamesm/matrix-tiktok | Go | yes | MIT | community | yes | TikTok DMs |
| sntxrr/matrix-nctalk | Go | yes **[unverified]** | **[unverified]** | community | yes | Nextcloud Talk |
| kabili207/matrix-meshtastic | Go | yes **[unverified]** | **[unverified]** | community | yes, with a radio reachable over TCP **[unverified transport]** | Meshtastic |
| iFixRobots/emaildawg | Go | yes **[unverified]** | **[unverified]** | community | yes | Email as a bridge; `most` already has native email |
| jasonlaguidice/matrix-steam-bridge | Go + C# SteamKit2 sidecar over gRPC | yes | no licence | pushed 2026-11-11 | no: .NET sidecar | Reference only |
| Snapchat bridges | Playwright sidecar, or toys | — | — | — | no | NL only |
| Viber bridges | Bot API only, not puppeting | — | — | — | no | NL only |
| matrix-wechat | Go + Windows agent | legacy | — | stale | no | Needs a Windows WeChat client |
| matrix-appservice-irc | TypeScript | n/a (appservice) | Apache-2.0 | maintained | no | Server-side |
| heisenbridge | Python | n/a | MIT | maintained | no | Bouncer-style IRC bridge |
| matrix-appservice-slack (archived), -discord (inactive) | TypeScript | n/a | Apache-2.0 | dead | no | Bot-style, not puppeting |
| mx-puppet-* (steam, skype, twitch, groupme, instagram, discord, slack) | TypeScript | n/a | — | dead | no | Protocol reference at most |
| slidge and gateways (slidgnal, slidge-whatsapp, matridge, messlidger, slidcord, sleamdge v0.5.0 for Steam, a Mattermost gateway) | Python | n/a (XMPP components) | AGPL | active | no | Server-side XMPP; a protocol reference for Steam and Mattermost |
| matrix-hookshot | TypeScript/Rust | n/a | Apache-2.0 | maintained | no | Webhooks into Matrix; not needed |

Rule of thumb:

- A Go bridgev2 connector is S to add: an import, a `networks/<id>.go`, login-flow labels, and the
  release-set bump. It must share the release set's mautrix-go version.
- A connector outside the monthly release set (beeper/*, community) may lag mautrix-go and need a
  compatible commit **[check per bump]**.
- A legacy Go bridge is M (port), and a bv2 port that lives only on a branch (Discord) means pinning
  a commit outside the release set.
- Community connectors (Teams work, Mattermost, XMPP, KakaoTalk, TikTok, QQ, Nextcloud Talk,
  Meshtastic) are young and single-maintainer: check licence, activity and mautrix-go version first.
- A bridge in Python or TypeScript is XL, unless a Go library for the protocol exists, in which case
  write a native `Source` instead.

## 4. Per-network notes

### Signal (being implemented)

- **Path:** bv2 mautrix-signal (signalmeow + Rust `libsignal-ffi`). Builds and runs on the emulator
  (RESEARCH.md §3).
- **Login:** linked-device QR from the phone; up to 5 linked devices.
- **Risk:** low. E2EE is preserved because the device holds the keys.
- **Features:** DMs, groups, media, reactions, edits, deletes, read receipts, typing, disappearing
  messages.
- **Effort M–L:** the connector needs cgo plus the Rust `libsignal-ffi`, cross-built for
  `aarch64-linux-android` and darwin at the exact version mautrix-signal pins (beeper/libsignal builds
  it). That means rustup's pinned toolchain, `ANDROID_NDK_HOME` for `boring-sys`, and
  `libc++_shared.so` in the APK. The release script must redo this on every monthly bump. The APK
  grows by about 30 MB.

### Discord (being implemented)

- **Path:** mautrix/discord (AGPL, 515 stars, active). `main` is still the legacy bridge (v0.7.7, on
  mautrix-go v0.16), which can't share the release set. The bridgev2 port is on the `megadiscord`
  branch: 414 commits ahead, active, no release, and its README warns it is "NOT ready". Embedding means
  pinning a branch commit that builds with the release set's mautrix-go, and rechecking it every bump.
  bwmarrin/discordgo (BSD-3) is bot-oriented.
- **Login:** browser, token or QR remote-auth.
- **ToS:** self-bots and user-token automation are against Discord's ToS, as the bridge's own docs
  note. The risk is medium, and low
  for passive reading with human-paced sends. https://support.discord.com/hc/articles/115002192352
- **E2EE:** none for text (DAVE covers only voice and video).
- **Features:** DMs, group DMs, guild channels (subscribe selectively), media, reactions, edits, read
  state through the undocumented ack endpoint.
- **Effort M–L** until `megadiscord` is released; S once it joins the monthly release set.

### Instagram (P3)

- **Path:** bv2, pure Go, in the mautrix/meta module `most` already links. Since v26.07 that
  module's Messenger connector is Messenger-only. Instagram is a separate connector, `pkg/igconnector`
  on the `instameow` client (built as `cmd/mautrix-instagram`), so `most` registers it as its own
  network.
- **Login:** cookies in the webview, like Messenger, or username and password (v26.10+).
- **Risk:** medium-high Meta checkpoints. Add alone, days after any other Meta session.
- The official Instagram Messaging API is for business and creator accounts and needs a webhook.
- **Effort S–M:** registration, login-flow labels and checking the connector's own capabilities.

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

- **Path:** bv2 beeper/line (MIT, active), pure Go except that it runs `ffmpeg` for media conversion.
  So Android needs a bundled ffmpeg, or media conversion is skipped.
- **Login:** QR, or email and password, as the Chrome extension does. Supports Letter Sealing (E2EE).
- **Single session:** LINE allows one desktop-class session, so `most` replaces LINE desktop or the
  Chrome extension. Popular in Japan, Taiwan and Thailand, not in Matus's regions.
- **Effort S–M.**

### Google Voice (P3)

- mautrix/gvoice (AGPL, pushed 2026-11-23), cookie login. Sending shells out to Electron to compute
  WAA/botguard signatures, and re-runs it hourly. That can't run on Android as-is. Replace it with a
  WebView or an embedded JS runtime (goja) **[unverified feasibility]**, or run it on the Mac only with
  a bundled runtime. US-only service.
- **Features:** SMS DMs and groups, MMS media. **Effort M** (Mac), L (Android).

### Google Chat (P3)

- The official Chat API needs a Business or Enterprise Workspace account and a GCP project with an
  OAuth client (`chat.messages`, `chat.spaces`); consumer Gmail is not supported. Real-time delivery
  needs the Workspace Events API with Pub/Sub, or polling.
- mautrix-googlechat's master is Python with cookies. Its Go `megabridge` branch has been stale since
  2025-04, and its licence exceptions cover only Beeper and Element. The only active Go option is
  Deniel9204/mautrix-googlechat, which is pre-alpha. Porting is **L**.

### Microsoft Teams (P3) and Skype

- **Personal (Teams Free):** Graph's chat APIs are "not supported" for personal Microsoft accounts.
  beeper/teams (AGPL, experimental, pushed 2026-09) covers consumer `teams.live.com` only, through
  Teams' internal web APIs with polling; a grey area for ToS. **Effort S–M** to embed.
- **Work or school, community connector:** YourSandwich/mautrix-teams (bv2, AGPL) uses the Teams
  client's own tokens, so no Azure app or admin consent is needed. It is young, and employer policy
  may forbid unofficial clients. **Effort M.**
- **Work or school, official:** Graph `Chat.ReadWrite` and `ChatMessage.Send` (delegated) through an
  Entra app the user creates. Admin consent depends on the tenant's user-consent policy. Change
  notifications need a webhook, so `most` polls. **Effort L.**
- **Skype** was retired on 5 May 2025; accounts moved to Teams Free. Nothing to build.
  https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472

### Matrix, as a native client

- **What it is:** `most` as a Matrix client on the user's own accounts on any homeserver (matrix.org,
  a self-hosted Synapse or Conduit, Beeper's, an employer's). This is not a bridge, and not `localmx`:
  `localmx` replaces a homeserver for bridges, while this talks to a real one.
- **Library:** mautrix-go (`maunium.net/go/mautrix`, MPL-2.0, v0.33.0, already pinned).
  - It has the full client-server API plus `crypto`: Olm/Megolm, key backup, cross-signing, SAS and QR
    verification.
  - Its pure-Go `goolm` (build tag `goolm`, already used) means no libolm.
  - `crypto/cryptohelper` wires the crypto store, device keys and decryption into the client.
  - gomuks is the reference client built on it.
- **Login:** homeserver discovery through `.well-known`, then password, SSO, or OAuth 2.0 through MAS
  (MSC3861; matrix.org uses it; gomuks added OAuth in July 2026,
  https://mau.fi/blog/2026-07-mautrix-release/). The access token and device ID go to the secret store.
- **E2EE:**
  - A new device must be verified: emoji SAS from another session, or the user's recovery key. The
    recovery key also unlocks server-side key backup, so old encrypted history becomes readable.
  - The crypto store lives in the core's SQLite.
  - The verification UI is the bulk of the work.
- **Sync:** classic `/sync` with a filter and lazy-loaded members, long-polling in the foreground
  service. MSC4186 Simplified Sliding Sync was accepted in July 2026 and Synapse supports it, but
  mautrix-go has no client for it **[unverified]**. It would only matter for very large accounts.
- **How it maps to `most`:**
  - Each joined room is a conversation: a DM room (from `m.direct`) is a 1:1 chat, and other rooms are
    groups.
  - `m.room.message` events are items, with `m.relates_to` for replies, edits and reactions (Matrix's
    own shapes, so the existing message-feature code applies unchanged).
  - `m.thread` threads fold under their root, as Messenger threads do.
  - Read receipts and typing map one-to-one; Incognito suppresses both.
  - Spaces become labels **[design choice]**.
  - Identities are MXIDs (`@user:server`) with no phone or email keys. Some servers expose 3PIDs through
    the identity server, but `most` should not query it.
- **Reaches:** every Matrix homeserver, and **Reddit chat**, which runs on `matrix.redditspace.com`.
  Reddit's only difference is the login (Reddit session cookies exchanged for a Matrix token) plus a
  few custom endpoints (section 4, Reddit). Building Reddit now therefore builds most of this client.
- **Risk:** none. **No server** of `most`'s own.
- **Effort:** **M** without E2EE (most public and Reddit rooms are unencrypted); **L** with
  verification, cross-signing and key backup. Cheaper once Reddit's Matrix code exists.

### Reddit (being implemented)

- **Chat is Matrix:** the homeserver is `https://matrix.redditspace.com`, with `t2_` user IDs, custom
  endpoints for pagination and threads, message requests through `rooms.peek`, and media from
  `/media/v3/download`.
- **Embeddable connector:** raymand211092/mautrix-reddit (bv2, MIT, 2026-01) **[unverified feature
  set and login]**.
- **Reference connector:** github.com/beeper/reddit, a bv2 connector using mautrix-go as the Matrix
  client (3 stars, pushed 2026-11-23, **no licence**, so it can't be embedded).
  - Login: username, then password inside a hidden captcha webview, then optional TOTP with a fresh
    captcha. The session cookies are exchanged for chat credentials and kept to renew the session.
  - Supports DMs, groups, new chats, text and media, replies, reactions, read receipts, typing, block
    and unblock. Its README says it is "not an official Reddit API integration".
- **Licence:** beeper/reddit's code can't be reused without a licence. Use the MIT connector, ask
  Beeper for a licence, or reimplement on the native Matrix client (the same code).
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

Two paths:

- **mautrix/irc** (bv2, AGPL, pushed 2026-11-16) has no release and calls itself "very early stage".
  It would be S to embed once it matures. Today it isn't ready.
- **A native client in the core (recommended):** ergochat/irc-go (ISC, from the Ergo authors, the best
  IRCv3 support) as a `Source`.
  - Alternatives: lrstanley/girc (MIT, active) and thoj/go-ircevent (BSD-3, simple).

Details:

- **Login:** server, port and TLS, nick, and SASL. Use SASL PLAIN with a password, or SASL EXTERNAL
  with a client certificate, as Libera.Chat and OFTC prefer. The secret goes to the secret store.
- **IRCv3 to request:** `sasl`, `server-time`, `message-tags`, `echo-message`, `batch`,
  `draft/chathistory`, `draft/read-marker` **[draft status unverified]**, `+draft/react`,
  `+draft/reply`, `away-notify`, `account-tag`.
- **Bouncers:** IRC has no server-side history, so a phone that sleeps misses messages. The answer is
  the user's own bouncer.
  - **soju** supports `draft/chathistory` and `draft/read-marker`, and its `soju.im/bouncer-networks`
    extension lists all upstream networks over one connection. `most` would reconnect, backfill and
    sync read state from it. https://soju.im
  - **ZNC** replays a playback buffer (with the `playback` module, by timestamp) but has weaker IRCv3
    support.
  - The bouncer is a server the user runs, not `most`'s. Without one, `most` keeps a live connection in
    the foreground service and accepts gaps.
- **Mapping:** each channel is a group conversation and each query is a 1:1 chat. Identities are
  `nick!user@host`, with `account-tag` when the server provides it. There are no phone or email keys.
- **Features:** text, `/me` actions, reactions and replies only where `+draft/*` tags are supported,
  and media as links. No E2EE.
- **Risk:** none.
- **Effort:** **S–M** native with a bouncer (most of the work is chathistory backfill and read
  markers); **M** for a robust direct connection without one.

### XMPP / Jabber

Two paths:

- **keplersj/mautrix-xmpp** (community bv2, MIT) **[unverified maturity and OMEMO support]**.
  - The quickest start, at **S–M**, and it gets bridgev2's message features for free.
  - Check its mautrix-go version against the release set, and whether it does OMEMO. Without OMEMO it
    can't read most Conversations users' chats.
- **A native Go client (more control):**
  - **mellium.im/xmpp** (BSD-2, last push 2025-11) is the better-designed library, with
    stream-level XEP packages and a grant-funded OMEMO effort (codeberg.org/mellium/omemo).
  - **xmppo/go-xmpp** (BSD-3, 555 stars, active) is simpler, with fewer XEPs.

Details:

- **Login:** a JID (`user@server`) and password over SCRAM-SHA-256 (or -1), with TLS. The server is
  found from DNS SRV records. Optionally, account registration (XEP-0077) is left out.
- **XEPs for Conversations parity:**
  - history: MAM (0313); other devices' copies: Carbons (0280); mobile resume: Stream Management
    (0198);
  - media: HTTP File Upload (0363); reactions (0444); read markers (0333) and receipts (0184);
  - retraction (0424) and corrections (0308);
  - groups: MUC (0045), with bookmarks (0402).
  - Push (0357) needs an app server, so skip it and keep the stream alive in the foreground service.
- **E2EE (OMEMO):**
  - OMEMO in Go is immature. Candidates are codeberg.org/mellium/omemo, meszmate/xmpp-go
    `crypto/omemo` (OMEMO v2) and jim-ww/omemo-go. None is audited.
  - Most clients (Conversations, Monal, Gajim) still speak legacy OMEMO 0.3 (the `eu.siacs`
    namespace), so `most` would need 0.3 first and v2 later **[unverified compatibility gaps]**.
  - Alternatives: cgo to libomemo-c (C, GPL-3) **[unverified licence fit]**, or OpenPGP (XEP-0373),
    which few clients use.
  - Without OMEMO, encrypted chats show "encrypted message, open in your XMPP app".
- **Mapping:** 1:1 chats by bare JID; MUCs as groups. Identities are JIDs, which look like email but
  are not mailboxes, so they get no `email` key.
- **Risk:** none (an open federation). **No server** of `most`'s own.
- **Effort:** **S–M** with mautrix-xmpp; **M** native without OMEMO; **L–XL** with OMEMO (0.3 plus
  v2, trust UI).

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

- **Zulip:** mautrix/zulip (bv2, release v0.2511.0). **S–M.**
- **Mattermost:** community bv2 connectors from bostrot (Apache-2.0) and aiku (**S–M**), or the
  official Go `Client4` plus its WebSocket with a personal access token (**M**). slidge's Mattermost
  gateway is a protocol reference.
- **Rocket.Chat:** Go SDK, REST plus realtime, personal access token. **M.**
- **Nextcloud Talk:** OCS REST with an app password and long-polling (**M**); a community bv2,
  sntxrr/matrix-nctalk, exists **[unverified maturity]**.
- **Webex:** an integration the user creates (personal tokens last 12 hours); poll, because real time
  needs a webhook. **M–L.**
- **Zoom Team Chat:** a user-managed OAuth app (the user creates one for Zoom meetings anyway); poll,
  because events need a webhook. **M–L.**
- Teams (including the community work/school connector) and Google Chat are above. The value depends entirely on whether Matus uses these; none is
  in his current Beeper set.

### Consumer apps with no safe native path

| App | Popularity | Why not native | Path |
|---|---|---|---|
| Viber | Reportedly big in Mongolia; mid-tier in Slovakia | The Chat/Bot API is for public bots and needs a webhook | NL |
| WeChat | China | matrix-wechat is stale and needs a Windows WeChat client; unofficial protocols get accounts banned | NL |
| KakaoTalk | Korea | Kakao's policy forbids third-party clients; high ban risk. node-kakao is archived; a new pure-Go LOCO bv2 exists (libhwang50/kakaobridge) but carries the same risk | NL |
| Zalo | Vietnam | Only the unofficial zca-js (TypeScript); a port would be L | NL |
| Snapchat | Canada (young users) | No API | NL |
| TikTok DMs | | No API; a community bv2 exists (httpjamesm/matrix-tiktok, MIT) **[unverified risk and maturity]** | NL, or that bv2 (S–M) |
| Threads DMs | | No API | NL |
| QQ | China | Community bv2 duo/matrix-qq **[unverified]**; ban risk | NL |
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

## 5. Mesh and offline messaging (Bitchat and friends)

### Bitchat (being implemented; asked for specifically)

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
| 3 | **Meshtastic** | LoRa radios (kilometres of range); the phone drives a radio over BLE, serial or TCP with protobufs | Go protobuf bindings exist; a community bv2, kabili207/matrix-meshtastic | GPL-3 | M | Needs a $20–60 LoRa radio, **a purchase that needs Matus's approval**. The practical off-grid option, for example in rural Mongolia |
| 4 | **Delta Chat** | Email (IMAP/SMTP), Autocrypt; chatmail relays | chatmail/core JSON-RPC server (Rust) | MPL-2.0 | M (S as plain email) | Messages already arrive in any IMAP inbox; full fidelity through the JSON-RPC core |
| 5 | **Bonjour / link-local XMPP (XEP-0174)** | mDNS + direct TCP on the LAN, no server | Go: hashicorp/mdns + an XMPP stream | — | S–M | Chats with Pidgin and similar clients on the same Wi-Fi; almost no users left; see section 6 |
| 6 | **Tox** | DHT P2P; also works over a LAN offline | go-toxcore-c (cgo) | GPL-3.0 | M–L | No offline delivery |
| 7 | **Quick Share** | BLE + Wi-Fi Direct, file transfer only; AirDrop interop since Nov 2025 | Open reimplementations NearDrop (macOS) and rquickshare | — | M | Files, not chat; see section 6 |
| 8 | **Briar** | Tor; Bluetooth and Wi-Fi locally (Bramble, Java) | Java; briar-headless REST | GPL-3 | L | **Maintenance mode since 2026-07-09** (https://briarproject.org/news/2026-maintenance-mode/). Not recommended |
| — | Reticulum / LXMF | Any medium, Python only | no Go | Reticulum licence | XL | Skip |
| — | Bridgefy | Closed SDK, crypto broken in published research | — | proprietary | — | Not recommended |
| — | FireChat, Serval | — | — | — | — | Dead |
| — | Apple local messaging | iMessage needs internet; AirDrop is files | — | — | — | Skip |

**Recommendation:**

- The **Bitchat native peer** (L) is being implemented; keep it behind an opt-in switch.
- Add **Meshtastic** for real off-grid range once he approves buying a radio.
- **Berty** is the cheapest to embed technically, but few people use it.
- Delta Chat comes for free as email once generic IMAP exists.

## 6. Local network and nearby

A **`nearby` source** in the core would receive what people physically near Matus send him over the
local network or radio: files, photos, links and short text. It needs no account and no server, and
carries no ban risk.

**How items land in the inbox:**

- Each sending device is an identity of network `nearby`, keyed by its stable device fingerprint
  (LocalSend's certificate hash, the Quick Share or KDE Connect device ID), named by its advertised
  device name. A paired KDE Connect device or a repeat sender can be merged into a person by hand.
  There are no phone or email keys.
- Each identity's transfers form one conversation, "Nearby: <device name>". A file is a media item in
  the blob store, a URL is a link item, and text is a text item.
- Nothing is accepted silently. Every incoming offer shows a notification with sender, file names
  and sizes, and **Accept / Decline**, as the protocols intend. Declined offers leave nothing behind.
- Sending back (a picked file or text to a nearby device) is the same protocol's send path, only on
  the user's tap.
- Listening is opt-in: a "Visible to nearby devices" switch, off by default, with an optional timeout
  like AirDrop's "Everyone for 10 minutes". On Android it runs in the existing foreground service
  while the switch is on.

### LocalSend (recommended first)

- **What it is:** a popular open-source AirDrop alternative (Flutter app for Android, iOS, macOS,
  Windows and Linux) with an open protocol. https://github.com/localsend/localsend
- **Protocol (v2.x):** https://github.com/localsend/protocol
  - Discovery: multicast UDP to `224.0.0.167:53317`. The default group sits in 224.0.0.0/24 because
    some Android devices reject other multicast groups. An HTTP subnet scan is the legacy fallback.
  - Transport: HTTP or HTTPS on port 53317. In HTTPS mode each device uses a self-signed certificate,
    and its fingerprint (SHA-256 of the certificate) is the device's identity.
  - Transfer: `POST /api/localsend/v2/prepare-upload` sends metadata only. The receiver accepts all,
    some or none, and returns a `sessionId` and a token per file. Then
    `POST /api/localsend/v2/upload?sessionId=…&fileId=…&token=…` carries each file, and
    `/cancel` aborts. An optional PIN is passed as `?pin=`.
  - Text is sent as a file with a `preview` of the text in its metadata **[unverified field name]**,
    which LocalSend shows as a message.
- **Go implementation:** bethropolis/localgo (MIT) says it implements LocalSend v2.1: multicast plus
  HTTP discovery, HTTPS with a self-signed certificate, PIN, and a CLI with serve, discover and send.
  https://pkg.go.dev/github.com/bethropolis/localgo. Use it as a library or a reference; the protocol
  is small enough to write directly.
- **Android:** the Go core can serve HTTPS on 53317 and send multicast. Receiving multicast needs a
  `WifiManager.MulticastLock` held by the Kotlin side while visible. No special permission beyond
  `INTERNET`, `ACCESS_WIFI_STATE` and `CHANGE_WIFI_MULTICAST_STATE`.
- **macOS:** the same Go code; the first listen triggers the Local Network privacy prompt.
- **Effort S–M.** Interoperates with every LocalSend user on the same Wi-Fi.

### Quick Share / Nearby Share (Android's built-in sharing)

- **Protocol:** reverse-engineered and documented by NearDrop's PROTOCOL.md
  (https://github.com/grishka/NearDrop).
  - Over Wi-Fi LAN, devices advertise by mDNS (service type `_FC9F5ED42C8A._tcp`) with an encoded
    endpoint name.
  - Sessions use a UKEY2 key exchange, then protobuf "offline frames" encrypted with AES-CBC and
    HMAC, and the receiver accepts or rejects the introduction.
  - Phones also use BLE and Wi-Fi Direct/hotspot transports, which the open implementations don't
    cover. So interop needs both devices on the same Wi-Fi **[unverified for every Android version]**.
- **Open implementations:**
  - NearDrop (Swift, macOS): receives from Android phones and can send **[unverified send support]**.
  - rquickshare (Rust, GPL-3.0, Linux and macOS): sends and receives over LAN.
    https://github.com/Martichou/rquickshare
- **For `most`:**
  - **macOS receiver and sender (M):** port the LAN protocol (mDNS, UKEY2, offline frames) to Go,
    with NearDrop's PROTOCOL.md as the spec. Then any Android phone's Quick Share can send to the Mac's
    `most`, and their files land in the inbox.
  - **On Android:** the system already runs Quick Share. Rather than compete with it, make `most` a
    share target (`ACTION_SEND`), so anything received by Quick Share can be sent into the Nearby
    conversation with one tap **(S)**. A second, in-app Quick Share endpoint is possible over LAN but
    would duplicate the system one **[unverified conflicts]**.
- **AirDrop interop:** since 20 Nov 2025, Quick Share on the Pixel 10 family sends to and receives from
  iPhones, iPads and Macs. Apple's side must be in "Everyone for 10 minutes" mode. Google built it in
  Rust and said it would reach more Android phones during 2026. This is a system feature, not an API
  `most` can use. https://9to5google.com/2025/11/20/android-quick-share-airdrop-pixel-10/ ·
  https://blog.google/security/android-quick-share-support-for-airdrop-security/ ·
  https://www.macrumors.com/2026/02/11/airdrop-quick-share-interoperability-more-phones/

### Receiving AirDrop

- **The protocol:** AirDrop runs over AWDL (Apple Wireless Direct Link, Apple's proprietary
  peer-to-peer Wi-Fi) with BLE advertisements for discovery, then HTTPS between the devices.
  - OpenDrop (Python, GPL-3.0, from TU Darmstadt's SEEMOO lab) reimplements AirDrop on Linux using
    OWL, an open AWDL implementation. OWL needs a Wi-Fi card in monitor mode with frame injection.
    https://github.com/seemoo-lab/opendrop · https://github.com/seemoo-lab/owl
  - By default, OpenDrop can only reach Apple devices set to "Everyone", because contacts-only mode
    needs Apple-signed certificates.
- **On Android:** not feasible for an app. Stock Android exposes neither monitor mode nor frame
  injection, so AWDL can't be spoken without root and a compatible chipset. The only route to AirDrop
  on Android is Google's own Quick Share interop above, on supported phones, through the system
  share flow. `most` then picks the files up as a share target.
- **On macOS:** AirDrop is native. Received files go to `~/Downloads`, and the Swift helper could
  surface new AirDrop arrivals as Nearby items. It would watch Downloads and recognise AirDrop by
  the quarantine attribute that `sharingd` writes **[unverified attribute contents]**. This is **S**,
  but it is read-only: `most` can't send by AirDrop except through the system share sheet
  (`NSSharingService` with `.sendViaAirDrop`, a user-driven action).

### KDE Connect

- **What it is:** an open protocol (GPL apps for Linux, Windows, macOS, Android, and GSConnect for
  GNOME) that pairs a phone and a computer for file and text sharing, notification mirroring, SMS,
  clipboard and media control. https://kdeconnect.kde.org · https://invent.kde.org/network/kdeconnect-kde
- **Protocol:** identity packets are broadcast by UDP on port 1716 (and announced over mDNS in newer
  versions). Then comes a TCP connection in the 1714–1764 range, upgraded to TLS with self-signed
  certificates, and pairing by a user-confirmed request. Packets are newline-delimited JSON with types
  such as `kdeconnect.share.request` (files, text, URLs), `kdeconnect.notification` and
  `kdeconnect.sms.messages` **[unverified exact types and ports per version]**.
- **For `most`:** a Go KDE Connect peer is **M**. With only the share plugin, files, URLs and text
  from a paired KDE Connect device land in the Nearby conversation. A paired Android phone could also
  mirror its notifications to `most` on the Mac. That would be a cross-device NotificationListener
  for long-tail apps, without `most` running on the phone **[design idea]**. No Go library is known
  **[unverified]**; the protocol is simple JSON over TLS.
- **Risk:** none; pairing is explicit on both sides.

### Bonjour / XEP-0174 LAN chat

- **What it is:** serverless "link-local" XMPP. Each client advertises `_presence._tcp` over mDNS, with
  TXT records for nick and status, and peers open direct XMPP streams over TCP to each other. It is
  what iChat Bonjour used, and Pidgin, Adium and Messages' old Bonjour account still interoperate
  **[unverified for current macOS Messages]**. https://xmpp.org/extensions/xep-0174.html
- **Go:** mDNS through hashicorp/mdns or grandcat/zeroconf (MIT), plus a minimal XMPP stream (the XMPP
  library from section 4 can parse stanzas).
- **For `most`:** people on the same Wi-Fi appear as Nearby identities; 1:1 text chat only, no
  encryption, no history beyond what `most` stores.
- **Effort S–M.** Low value: almost nobody runs a Bonjour chat client now. It costs little once XMPP
  code exists.

### Nearby options, ranked

| # | Option | Platforms | What lands in the inbox | Effort |
|---|---|---|---|---|
| 1 | LocalSend peer | Android + macOS | Files, text, links from any LocalSend user on the Wi-Fi | S–M |
| 2 | Share target ("Send to most") | Android (and the macOS share extension) | Anything received by Quick Share, AirDrop interop or any app | S |
| 3 | AirDrop arrivals on macOS | macOS | Files received by AirDrop | S |
| 4 | Quick Share LAN receiver and sender | macOS (Android uses the system's) | Files from Android phones on the Wi-Fi | M |
| 5 | KDE Connect peer | Android + macOS | Files, text, links; on the Mac, optionally a paired phone's notifications | M |
| 6 | Bonjour / XEP-0174 chat | Android + macOS | Text chat with LAN Bonjour clients | S–M |
| — | Native AirDrop on Android | — | — | not feasible (AWDL needs monitor mode) |

Bluetooth mesh and radio (Bitchat, Berty, Meshtastic) are in section 5.

## 7. Privacy-focused E2EE messengers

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

## 8. Notable surprises

- Skype is gone (May 2025), so it drops from every list.
- Go bridgev2 connectors exist for more networks than the roadmap assumes: Reddit (MIT community
  connector; Beeper's is unlicensed), Zulip, Bluesky, GroupMe, Tumblr, and community ones for Teams
  work/school, Mattermost, XMPP, KakaoTalk, TikTok, QQ, Nextcloud Talk and Meshtastic. mautrix/irc
  exists but is not ready.
- Instagram is no longer part of the Messenger connector: since v26.07 it is a separate `igconnector`
  in the same mautrix/meta module, so it must be registered on its own.
- Discord's bridgev2 port is still only on an unreleased branch, so Discord can't join the monthly
  release set yet.
- Reddit chat is Matrix (`matrix.redditspace.com`), and the Reddit Data API is closed to personal
  scripts since the Responsible Builder Policy (Nov 2025). The only path is an unofficial bridge with
  a cookie and captcha login.
- Bitchat's Nostr fallback looks like NIP-17 but is deliberately incompatible, so a Nostr source does
  not get halfway to Bitchat. Its Android repo is GPL-3.0, not public domain.
- Briar went into maintenance mode on 2026-07-09.
- An Android app can't receive AirDrop itself (AWDL needs Wi-Fi monitor mode), but Google's Quick
  Share has talked to AirDrop since Nov 2025 on the Pixel 10 and is spreading. So the Android route to
  AirDrop files is the system share flow into `most`, and on the Mac, AirDrop arrivals in Downloads.
- LocalSend's protocol is open, small and has an MIT Go implementation, so a Nearby source is
  cheaper than any chat network.
- Viber, the reported runner-up in Mongolia and mid-tier in Slovakia, has no path but the
  NotificationListener, which raises that P3 item's value.
- Steam has no maintained Go client; the native route is generating Go from Valve's protobufs and
  porting SteamKit2's auth and chat calls.
- X now has an official E2EE Chat API, but it is paid and webhook-based. The cookie bridge already
  decrypts XChat.
- Chesly is fully server-side, and Beeper still runs 8 networks only in its cloud. So `most` is the
  only on-device option for Slack, Discord, Google Messages, Google Chat, LINE and Reddit with several
  accounts.

## 9. Sources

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
- Community bridgev2: https://github.com/raymand211092/mautrix-reddit ·
  https://github.com/YourSandwich/mautrix-teams · https://github.com/keplersj/mautrix-xmpp ·
  https://github.com/libhwang50/kakaobridge · https://github.com/duo/matrix-qq ·
  https://github.com/httpjamesm/matrix-tiktok · https://github.com/sntxrr/matrix-nctalk ·
  https://github.com/kabili207/matrix-meshtastic · https://github.com/iFixRobots/emaildawg ·
  https://github.com/Deniel9204/mautrix-googlechat · https://github.com/jasonlaguidice/imessage ·
  https://github.com/beeper/libsignal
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
- Nearby: https://github.com/localsend/protocol · https://github.com/localsend/localsend ·
  https://pkg.go.dev/github.com/bethropolis/localgo · https://github.com/grishka/NearDrop ·
  https://github.com/Martichou/rquickshare · https://github.com/seemoo-lab/opendrop ·
  https://github.com/seemoo-lab/owl · https://kdeconnect.kde.org ·
  https://9to5google.com/2025/11/20/android-quick-share-airdrop-pixel-10/ ·
  https://blog.google/security/android-quick-share-support-for-airdrop-security/ ·
  https://www.macrumors.com/2026/02/11/airdrop-quick-share-interoperability-more-phones/
- Beeper and Chesly: see the sources in [beeper-chesly-features.md](beeper-chesly-features.md).
