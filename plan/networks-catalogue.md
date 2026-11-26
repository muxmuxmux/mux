# Networks catalogue (2026-11-23; build status as of main 7f873f5, 2026-11-24; shopping and MCP added 2026-11-24)

A living catalogue of every account and network type `most` has, plans, or could support, with
implementation notes, to pick what comes next. This is research in `plan/`, not the contract: the
root docs ([roadmap.md](../roadmap.md), [chat-networks.md](../chat-networks.md),
[email.md](../email.md), [contacts.md](../contacts.md)) decide behaviour.

## Status

What is built (shipped in the app) on main at 7f873f5, checked against the registrations in
`deliverable/core/networks` and `deliverable/core/sources` and the app's network colours and labels:

- **Chat:** WhatsApp, Telegram, Messenger, Instagram, Google Messages (SMS, MMS, RCS), LinkedIn,
  Slack, Discord, Signal, X, Reddit, [Matrix](../matrix.md), [IRC](../irc.md),
  [XMPP](../xmpp.md), [Bonjour chat](../xmpp.md#bonjour-chat), LINE
  ([chat-networks.md](../chat-networks.md) for the rest).
- **Email:** [Gmail](../email.md), several accounts; [Outlook](../email.md#outlook-p1-at-the-users-request),
  built but **needs setup**: it logs in only through the user's own Entra app registration
  ([outlook-setup.md](../outlook-setup.md)).
- **Device and local:** [phone call history](../phone.md), [phone contacts](../contacts.md) (plus
  contact file imports from LinkedIn and Facebook, [directory.md](../directory.md)), the
  [phone calendar](../calendar-meetings.md), [Quick Share arrivals](../nearby-share.md),
  [LocalSend](../localsend.md), [KDE Connect](../kdeconnect.md), [Bitchat](../bitchat.md) (phase 1).
- **Other:** [GitHub](../github.md), [Tracking](../tracking.md) (deliveries, flights and bookings
  from emails and texts).

**Google Chat** is built at the user's request through the community Go connector
([chat-networks.md](../chat-networks.md#google-chat-p1)); researched, not built:
**Atlassian** (this catalogue only). Everything else below is planned (P2, P3) or only surveyed.

**How this was checked.**

- The "what we have" columns come from the root docs, `deliverable/deps.lock` and
  `deliverable/core/networks` / `deliverable/core/sources` on `main` at 7ad56dd, plus decisions Matus
  made since: Google Contacts and Google OAuth removed, the Google Calendar API deferred, Zoom on
  hold. At 7ad56dd, roadmap.md and contacts.md still list Google Contacts as P1 and email.md still
  describes Google OAuth, so those docs have yet to follow the decision.
- The build status (the Status section, the Status columns, and "(built)" in section headings) was
  rechecked on main at 7f873f5 against the `register` calls in `deliverable/core/networks`, the
  packages in `deliverable/core/sources` and the core API that wires them, and the app's network
  colours and labels (`NetworkColours.kt`, `App.kt`), then compared with chat-networks.md and
  roadmap.md.
- Third-party facts come from [RESEARCH.md](RESEARCH.md), [beeper-chesly-features.md](beeper-chesly-features.md)
  and three web surveys of 2026-11-23: native protocols and APIs, mesh and E2EE messengers, and
  regional, work-chat and email. Repo stars, licences and last-push dates came from `gh api` that
  day.
- Shopping (section 10) and MCP servers (section 11) come from a web survey on 2026-11-24 of store,
  marketplace and vendor developer docs, help centres and MCP directories.
- Anything not confirmed in a primary source is marked **[unverified]**. Repo activity moves
  monthly; recheck before code depends on it.

Legend:

- **Status:**
  - **Built**: on main and shipped in the app.
  - **Built (needs setup)**: on main, but it can't log in until the user does a one-time setup of
    their own (an app registration).
  - **Researched, not built**: researched and decided against or deferred, with no code.
  - **Planned**: on the roadmap (its priority given where known).
  - `removed`: built or planned, then dropped by decision.
  - `deferred`: postponed indefinitely.
  - `on hold`: waiting on Matus.
  - `P2`, `P3`: the roadmap's priorities.
  - `—`: surveyed only, not planned.
- **Path:**
  - `bv2`: an existing bridgev2 connector, embeddable in-process.
  - `legacy`: a pre-bridgev2 bridge to port.
  - `go-lib`: a native Go library used as a `Source`.
  - `api`: an official API.
  - `helper`: Kotlin or Swift code feeding `ingest`.
  - `NL`: Android NotificationListener only.
- **Effort:** S (days), M (1–2 weeks), L (3–6 weeks), XL (more, or research-grade).
- **Server?** Whether it needs a server, webhook or cloud resource, which conflicts with the no-server
  rule. "user app" means the user must register their own API app or OAuth client. safety.md allows
  that with shipped instructions, but Matus removed Google OAuth for exactly this reason. So treat
  every "user app" path as needing his explicit go-ahead.

## 1. Status table

### What `most` has or plans

| Network / source | Kind | Status | Path | Login | Notes |
|---|---|---|---|---|---|
| [WhatsApp](../chat-networks.md) | chat | **Built** | bv2 mautrix-whatsapp | QR / pair code, linked device | 4 linked-device slots; Meta ban risk. The WhatsApp Business app works the same way |
| [Telegram](../chat-networks.md) | chat | **Built** | bv2 mautrix-telegram (Go) | phone + code / QR, own API ID | Own keepalive for Doze |
| [Messenger](../chat-networks.md) | chat | **Built** | bv2 mautrix-meta | cookies (webview) | Highest checkpoint risk; Marketplace cards shown as messages |
| [Google Messages (SMS/MMS/RCS)](../chat-networks.md#google-messages-sms-mms-and-rcs-p1) | chat | **Built** | bv2 mautrix-gmessages | Google cookies + emoji confirm | Phone relays everything |
| [LinkedIn](../chat-networks.md#linkedin-p1) | chat | **Built** | bv2 mautrix-linkedin | cookies (recommended) or email+password (may not work) | No identity keys |
| [Slack](../chat-networks.md#slack-p1) | chat | **Built** | bv2 mautrix-slack | browser cookie step, email code | Several workspaces = several logins |
| [Signal](../chat-networks.md#signal-p1) | chat | **Built** | bv2 mautrix-signal | linked-device QR | Rust `libsignal-ffi` built from source |
| [Discord](../chat-networks.md#discord-p1) | chat | **Built** | bv2 mautrix-discord, one pinned `megadiscord` commit | QR, browser or token | Guilds opt-in; self-bot ToS risk |
| [Reddit](../chat-networks.md#reddit-p1) | chat | **Built** | `most`'s own bv2 connector, a Matrix client to `matrix.redditspace.com` | browser cookie step | Chat and DMs; no E2EE on Reddit's server |
| [Instagram](../chat-networks.md#instagram-p1) | chat | **Built** | bv2 `pkg/igconnector` in the mautrix/meta module (separate from Messenger since v26.07) | cookies, or username and password (v26.10+) | Meta risk |
| [LINE](../chat-networks.md#line-p1) | chat | **Built** | bv2 beeper/line, one pinned commit | QR, email + password | Single session |
| [X / Twitter](../chat-networks.md#x-p1) | chat | **Built** | bv2 mautrix-twitter, one pinned commit | cookies | XChat E2EE supported |
| [Bitchat](../bitchat.md) | nearby mesh | **Built** (phase 1) | native BLE peer: Kotlin radio + Go protocol core (`sources/bitchat`) | none: a local identity | Opt-in, off by default; public mesh chat and private messages |
| [Matrix](../matrix.md) | chat | **Built** | `most`'s own bv2 connector on mautrix-go's client, goolm E2EE | password or SSO on any homeserver | Recovery-key verification and key backup; SAS verification and OAuth login are P2 |
| [IRC](../irc.md) | chat | **Built** | `most`'s own bv2 connector on ergochat/irc-go | server, nick, SASL; or the user's bouncer | Direct connections stay open only while the app is open |
| [XMPP](../xmpp.md) | chat | **Built** | bv2 keplersj/mautrix-xmpp, one pinned release | JID and password | No OMEMO yet |
| [Bonjour chat](../xmpp.md#bonjour-chat) | local chat | **Built** | `most`'s own bv2 connector, link-local XMPP over mDNS | none | Opt-in; same Wi-Fi only |
| [Outlook](../email.md#outlook-p1-at-the-users-request), several accounts | email | **Built (needs setup)** | go-lib IMAP/SMTP with XOAUTH2 (the `gmail` source's Outlook provider; `sources/outlook` signs in) | Microsoft OAuth with PKCE through the user's own Entra app registration ([outlook-setup.md](../outlook-setup.md)) | Can't log in until the user registers the app |
| [Phone call history](../phone.md) | calls | **Built** | helper CallLog (`sources/calllog`) | permission | Android; read-only |
| Contact file imports | contacts | **Built** | LinkedIn `Connections.csv`, Facebook friends JSON (`sources/fileimport`) | a downloaded export | See [directory.md](../directory.md) |
| [Quick Share arrivals](../nearby-share.md) | files | **Built** | helper: Quick Share's folder and its notifications (`sources/arrivals`) | folder grant, notification access | Android, AirDrop included through Quick Share's interop; AirDrop on the Mac later |
| [LocalSend](../localsend.md) | local files | **Built** | native LocalSend v2 peer (`sources/localsend`) | none | Opt-in; Android first, macOS later |
| [KDE Connect](../kdeconnect.md) | local | **Built** | native KDE Connect peer (`sources/kdeconnect`) | pairing | Opt-in; files, links, text, pings and the computer's notifications |
| [Tracking](../tracking.md) | deliveries, flights | **Built** | rules over synced email and texts (`sources/tracking`) | none | One chat per shipment or trip, with a status card |
| [GitHub](../github.md) | code | **Built** | native source `sources/github`, REST polling | classic personal access token (fine-grained tokens are refused by the notifications API) | Several accounts; organisations; notifications, issues, PRs, discussions as threads |
| [Gmail](../email.md), several accounts | email | **Built** | go-lib IMAP/SMTP (`sources/gmail`) | app password | Drafts synced, attachments, IDLE on All Mail |
| [Android phone contacts](../contacts.md) | contacts | **Built** | helper ContactsContract (`sources/devicecontacts`) | permission | Covers Google contacts synced to the phone |
| [Android phone calendar](../calendar-meetings.md#phone-calendar-on-android-p1) | calendar | **Built** | helper CalendarContract (`sources/devicecalendar`) | permission | Supplements chats only; not a calendar app |
| Google Contacts | contacts | **removed** | People API | Google OAuth | Needed an own Google OAuth client; phone contacts cover it |
| Google OAuth ("Sign in with Google") | login | **removed** | | | Same reason; Gmail uses app passwords |
| Google Calendar API | calendar | **deferred** | Calendar API | Google OAuth | Same reason; the phone calendar covers synced accounts |
| Zoom | meetings | **on hold** ([zoom.md](zoom.md)) | Zoom REST | user's own OAuth app | Join already works through meeting links |
| iMessage | chat | Planned (P2, macOS only) | helper beeper/platform-imessage (Swift, MIT) | the user's Mac | Full Disk Access + Accessibility |
| [Generic IMAP, POP3](../email.md#generic-imap-and-pop3) | email | Built (receive only) | native IMAP / POP3 over TLS | password or app password | Provider-specific archives may exist. There is no uniform export through either mail protocol. |
| macOS contacts and calendar | contacts, calendar | Planned (P2) | helper CNContactStore, EventKit | permission | |
| Google Voice | chat | Planned (P3) | bv2 mautrix-gvoice | cookies | Sending shells out to Electron for signatures |
| Google Chat | chat | **Built (P1)** | Deniel9204/mautrix-googlechat, a community Go bridgev2 port (pre-alpha, AGPL) | cookies | Built at the user's request; cookies only in the secret store ([chat-networks.md](../chat-networks.md#google-chat-p1)) |
| Microsoft Teams | chat | Planned (P3) | bv2 beeper/teams (personal), community YourSandwich/mautrix-teams (work) | device code / client tokens | Both experimental |
| Native SMS read fallback | chat | Planned (P3, Android) | helper Telephony provider | READ_SMS | Read-only, no RCS |
| NotificationListener fallback | chat (any app) | Planned (P3, Android) | NL | notification access | No history, no media |

### What Beeper and Chesly support beyond `most`

| Network | Beeper | Chesly | Best path for `most` | Effort |
|---|---|---|---|---|
| Tumblr | on-device | — | bv2 beeper/tumblr-dms | S |
| GroupMe | Cloud only | — | bv2 beeper/groupme (in development) | S |
| Reddit | Cloud only | listed | **Built** in `most` (own Matrix-based connector) | done |
| WeChat | on-device | beta | no usable open path (matrix-wechat is stale and needs Windows); NL | NL: S |
| Snapchat | Cloud only | beta | NL | S (NL) |
| Viber | listed | — | NL | S (NL) |
| TikTok | — | listed | NL | S (NL) |
| Outlook / Microsoft 365 mail | — (no email) | GA, Microsoft OAuth | **Built (needs setup)** in `most`: IMAP + XOAUTH2 through the user's own Entra app ([outlook-setup.md](../outlook-setup.md)) | done |
| iCloud, Yahoo, Proton, other IMAP | — | GA | generic IMAP (P2) | S–M on top of P2 |
| iMessage on non-Mac devices | — | via a Mac + Chesly servers | conflicts with no-server; skip | — |
| AI bots (ChatGPT Dots, Grok, Muse) | listed | beta | skip (cloud, low value) | — |

### Everything else, at a glance

| Network | Category | Status | Best path | Server? | Effort | Verdict |
|---|---|---|---|---|---|---|
| Matrix (native client) | chat | **Built** ([matrix.md](../matrix.md)) | `most`'s own connector on mautrix-go's client; goolm crypto, recovery-key verification and key backup | no (uses existing homeservers) | done; SAS verification and OAuth login remain | Any homeserver |
| IRC | chat | **Built** ([irc.md](../irc.md)) | `most`'s own bv2 connector on ergochat/irc-go with SASL (mautrix/irc is bv2 but "very early stage") | no; a user bouncer (soju/ZNC) helps | done | Direct servers or the user's bouncer |
| XMPP / Jabber | chat | **Built** ([xmpp.md](../xmpp.md)) | community bv2 keplersj/mautrix-xmpp (MIT), pinned | no | done; OMEMO later (L–XL) | Niche; no OMEMO yet |
| Bluesky DMs | chat | — | bv2 mautrix/bluesky | no | S | Cheap, official API |
| Mastodon DMs | social DM | — | go-lib mattn/go-mastodon | no | S–M | DMs are direct-visibility posts |
| Nostr DMs (NIP-17) | chat | — | go-lib `fiatjaf.com/nostr` | no (public relays) | M | Not Bitchat-compatible (section 5) |
| Steam chat | gaming chat | — | Go client generated from Steam protobufs; NL meanwhile (the community bridge needs a C# sidecar) | no | L | Section 4 |
| Bitchat | local mesh | **Built**, phase 1 ([bitchat.md](../bitchat.md)) | native peer, Kotlin radio + Go protocol core | no | later phases: files, voice, Nostr | Section 5 |
| Berty, Meshtastic, Delta Chat, Tox | local / offline | — | section 5 (Meshtastic: community bv2 kabili207/matrix-meshtastic) | no (Meshtastic needs a radio) | S–L | Section 5 |
| LocalSend | local network | **Built** ([localsend.md](../localsend.md)) | native peer, `sources/localsend` | no | done; macOS later | Section 6 |
| Quick Share arrivals | local network | **Built** ([nearby-share.md](../nearby-share.md)) | helper: Quick Share's folder and notifications (`sources/arrivals`), Android | no | done | Section 6; a Quick Share endpoint of `most`'s own is not built |
| KDE Connect | local network | **Built** ([kdeconnect.md](../kdeconnect.md)) | native peer, `sources/kdeconnect` | no | done; clipboard and other plugins later | Section 6 |
| Bonjour chat | local network | **Built** ([xmpp.md](../xmpp.md#bonjour-chat)) | `most`'s own bv2 connector, link-local XMPP | no | done | Section 6 |
| AirDrop arrivals on macOS | local network | Planned ([nearby-share.md](../nearby-share.md)) | helper watching Downloads | no | S | Section 6 |
| Reddit | social chat | **Built** ([chat-networks.md](../chat-networks.md#reddit-p1)) | `most`'s own Matrix-based connector | no | done | Data API closed to personal use |
| Microsoft Teams (work/school) | work chat | Planned (P3) | community bv2 YourSandwich/mautrix-teams (client tokens, no Azure app); or Graph with the user's Entra app, polling | no (bv2) / user app + tenant consent (Graph) | M (bv2) / L | Depends on employer policy |
| Skype | — | — | retired 5 May 2025 (moved to Teams Free) | — | — | Dead |
| Google Chat | work chat | Built (P1) ([chat-networks.md](../chat-networks.md#google-chat-p1)) | port mautrix-googlechat (Python, cookies); Deniel9204/mautrix-googlechat is a pre-alpha Go port; or Google Chat's notification emails in Gmail, read-only | no | L (connector) / S (email pointers) | Rejected for account risk; Chat API needs Workspace + GCP |
| Zulip | work chat | — | bv2 mautrix/zulip (v0.2511.0) | no | S–M | Only if used |
| Mattermost | work chat | — | community bv2 (bostrot, Apache-2.0; aiku), or the Go `Client4` | no | S–M | Only if used |
| Rocket.Chat, Nextcloud Talk | work chat | — | go-lib / api with personal token (community bv2 sntxrr/matrix-nctalk for Talk) | no | M each | Only if used |
| Webex, Zoom Team Chat | work chat | — | api with a user-created app, polling | user app | M–L | Low |
| Session, SimpleX, Threema, Wire, Jami | E2EE chat | — | section 7 | no | M–XL | SimpleX via its CLI API is the only practical one |
| Viber, WeChat, KakaoTalk, Zalo, Snapchat, TikTok, Threads, Pokec, QQ | consumer chat | — | NL (community bv2 for KakaoTalk, TikTok and QQ exist, see section 3) | no | S | No safe native path |
| WhatsApp Business Cloud API, Facebook Pages inbox | business | — | api, needs webhook | **yes** | — | Conflicts with no-server |
| Twitch chat and whispers | gaming | — | IRC / EventSub WebSocket + Helix | user app (dev console) | S–M | Niche |
| Xbox, PlayStation messages | gaming | — | no public API; NL | no | S (NL) | NL only |
| GitHub | code | **Built** ([github.md](../github.md)) | native source, REST polling, classic PAT | no | done | Threads per issue, PR and discussion |
| Atlassian: Jira, Confluence, Bitbucket (Trello separately) | work / code | Researched, not built (this catalogue only) | native `Source`, REST polling with personal API tokens (email + token); notification emails in Gmail as pointers first | no (API tokens); user app for OAuth 3LO and for Trello's API key | S (email pointers), M (Jira), S–M each for Bitbucket and Confluence | Mirrors GitHub; no notifications-inbox API, so poll JQL/CQL and pull requests (section 4) |
| Keybase | chat | — | local Keybase daemon | no | L | Poor value |
| Farcaster direct casts | social | — | Warpcast API key, unstable | no | M | Low |
| Outlook / Microsoft 365 | email | **Built (needs setup)** ([email.md](../email.md#outlook-p1-at-the-users-request), [outlook-setup.md](../outlook-setup.md)) | IMAP+SMTP XOAUTH2 | user app (an own Entra app), accepted at Matus's request | done | Logs in once the user registers the app |
| iCloud, Yahoo, AOL, Zoho, GMX, Seznam, Azet, Centrum | email | Planned (P2, generic IMAP) | generic IMAP presets | no | S each | |
| Fastmail | email | — | JMAP (go-jmap, EventSource push) or IMAP | no | M / S | |
| Proton Mail | email | — | Bridge on macOS (paid plan); unofficial go-proton-api on Android | no | S (Mac) / L | |
| Tuta | email | — | no IMAP | — | NL only | |
| Android NotificationListener | fallback | Planned (P3) | helper | no | M | Universal long tail |
| Shopping: stores, marketplaces, food delivery | orders, returns, store chats | — (section 10) | Tracking's email rules, then NL; eBay API with a user app | no (user app for eBay) | S–M per phase | Section 10; no scraping |
| MCP servers (any network) | integration path | — (section 11) | `most` as an MCP client, no LLM | no; some need a hosted client-metadata file | S–M | Section 11; check first when there is no API |

## Export import potential

For a network that offers data useful to most, add its import when bringing the network in. The
[Adding a network checklist](../networks.md#adding-a-network) records what was verified and what
the import supports. The [export survey](data-exports.md#2-what-each-provider-exports) has the
provider references and the formats still to verify.

| Network | What the export offers | Import potential |
|---|---|---|
| LinkedIn | Connections with dates, company and position | File import; guided setup planned |
| Messenger / Facebook | Dated friends; other Facebook data and some chat history | Friends file import; guided setup planned |
| Instagram | Follows and followers with dates, and DM history | Guided import planned |
| Google Photos | Photo dates, locations and named faces | Google Takeout import |
| WhatsApp | Per-chat history export; account report without messages | Per-chat counts and dates possible |
| Telegram | Contacts with added dates and chat history | Desktop export or Takeout API possible |
| Google Chat | Space members and older chat history via Google Takeout | Possible if it adds history the connector lacks |
| Google Messages / SMS | Device history | No separate provider import identified |
| Google Contacts / Calendar | vCard and ICS via Google Takeout | Lower value while phone sync is available |
| Gmail | Mail archive via Google Takeout | Lower value while Gmail sync is available |
| Google Timeline / Maps | Local visits and trips; saved places via Google Takeout | Possible as place data |
| X | Followers and following IDs, DM history | Possible if archive IDs match connector IDs |
| Discord | Chat history and possibly relationships in the data package | History possible; relationship format unverified |
| Reddit | Messages and chat history in CSV | Low value alongside bridge history |
| Slack | Workspace exports controlled by admins | No personal member import identified |
| Signal | Account report without chat history | No useful import identified |
| LINE | Chat backup or export available from the client on some platforms **[unverified]** | Verify before planning an import |
| Teams / Outlook.com | Contacts CSV on Outlook.com and possibly Teams Free | Possible for contacts; small gain with synced contacts |
| Zoom | No people export identified in this survey | No import planned |
| Apple / iMessage | iCloud contact and calendar exports; no iMessage archive in the survey | Local Mac sources cover the useful data |
| GitHub | Public profiles and activity are already reachable via the APIs used by most | No export needed for the current use case |
| Snapchat | Friends, saved chats and Snap metadata | Possible; verify the format |
| TikTok | Following and followers, possibly DM history | Possible; verify the format |
| Steam | Dated friends via the Web API | Possible through an account key |
| Mastodon | Follows, lists and blocks in CSV | Possible; low added value |
| Bluesky | Follows in repository export or public API | Prefer public API |
| Strava | Activities in CSV and FIT/GPX | Possible for trips and places |
| Uber | Trip times and places | Places only |
| Airbnb | Trips and host/guest messages | Trips and counterparties possible |
| Booking.com | Reservation history | Trips only |
| Amazon | Order history | Declined |
| Venmo | Statement CSV with dates and counterparties | Possible if the user adds the service |
| PayPal | Activity CSV; personal account details unverified | Possible if verified |
| Splitwise | Shared expenses with counterparties via CSV or API | Possible if the user adds the service |
| Spotify | Follow counts | No people data to import |
| Luma / Partiful | Guest CSV for events the user hosted | Possible; ICS already covers attended events |
| Tinder / Hinge | Matches and messages | No import planned |
| Matrix, IRC, XMPP | Account data and export support depend on the server or client | No provider-wide import identified |
| IMAP / POP3 and desktop calendars | Local contents or provider-specific formats | Prefer existing sync or local sources |
| Bitchat, Bonjour, KDE Connect, LocalSend, Quick Share | Local sources without a provider account export | No account import |

Other entries in this catalogue have no verified useful export recorded. Revisit them when the
network is brought in.

## 2. Candidates: next up

**Already built, so not ranked:** WhatsApp, Telegram, Messenger, Instagram, Google Messages,
LinkedIn, Slack, Signal, Discord, X, Reddit, Matrix, IRC, XMPP, Bonjour chat, LINE, Bitchat (phase 1),
GitHub, Gmail, Outlook (needs the user's own app registration), Tracking, and on the device the
phone's contacts, calendar and call history, Quick Share arrivals, LocalSend and KDE Connect (see
"Status" at the top).
**Not candidates by decision:** anything that needs an own Google OAuth client (Google Contacts, the
Google Calendar API, Google Chat's official API), and Zoom while it is on hold.

The rest is ranked by value to a personal unified inbox against effort. The ranking was made before
several of its entries were built; those rows are marked **Built** and kept for their reasoning. Value means how many of
Matus's real conversations it brings in (Slovakia, Canada and Mongolia) and how safe it is.

| # | Candidate | Effort | Why |
|---|---|---|---|
| 1 | **Generic IMAP with presets** (iCloud, Yahoo, AOL, Fastmail, Zoho, GMX, Seznam, Azet, Centrum) | M, then S per preset | Reuses the Gmail code, including drafts and attachments, and like Gmail it logs in with app passwords, so no OAuth client is needed. Every extra mailbox is high-volume traffic keyed by email address. Outlook is the exception: Microsoft accepts only OAuth, so it is built separately and needs the user's own Entra app (**Built (needs setup)**). |
| 2 | **Instagram** (**Built**) | S–M | Pure Go and in the mautrix/meta module already linked. Since v26.07 it is its own connector (`pkg/igconnector` on `instameow`), registered separately from Messenger. Login is cookies, or username and password (v26.10+). Instagram DMs are a major channel in Canada. Same Meta checkpoint rules: add it alone, days apart. |
| 3 | **NotificationListener fallback** (Android) | M | One feature brings in **Viber**, big in Mongolia and mid-tier in Slovakia, plus Snapchat (Canada), WeChat, KakaoTalk, Threads, TikTok, Steam and Pokec. Zero ban risk; the cost is no history or media. |
| 4 | **iMessage on macOS** | M–L | Already P2; iMessage is big in Canada. The MIT Swift code exists. Mac-only by design. |
| 5 | **Native Matrix client** (**Built**; see [matrix.md](../matrix.md)) | S–M (no E2EE) / L | Much cheaper now: the shipped Reddit connector *is* a mautrix-go Matrix client inside a bridgev2 connector. Generalising it to any homeserver (password, SSO or OAuth login instead of `com.reddit.token`), then adding goolm E2EE with verification and key backup, reaches Element and every Matrix user. |
| 6 | **LINE** (**Built**) | S–M | beeper/line is MIT, active and pure Go apart from an `ffmpeg` exec for media (bundle it, or skip media conversion on Android). Login by QR or email and password; Letter Sealing E2EE. A single session, and not big in Matus's regions; it ranks this high only because it is nearly free. |
| 7 | **X / Twitter** (**Built**) | S–M | mautrix-twitter already handles XChat E2EE (Juicebox passcode recovery). Its last release is v0.2609.0, so it needs a commit that builds with the release set's mautrix-go, like Discord's branch pin. The official X Chat API is paid and webhook-based. |
| 8 | **Bluesky DMs** | S–M | mautrix/bluesky is a bv2 DM bridge on the official chat API with an app password (no OAuth client). Its last release is v0.2510.0, so it also needs a pinned commit. Bluesky has group chats since June 2026; there is no media in DMs yet. |
| 9 | **Nearby source: LocalSend first** (**Built**: LocalSend, KDE Connect and Quick Share arrivals) | S–M | A Go LocalSend v2 peer (open spec, MIT Go implementation) lets files, links and text from people nearby land in the inbox, on Android and macOS, with no account and no risk. It sits naturally beside Bitchat's Nearby indicator. Quick Share and KDE Connect can follow (section 6). |
| 10 | **IRC** (**Built**; see [irc.md](../irc.md)) | S–M | A native ergochat/irc-go client with SASL, best behind the user's soju or ZNC bouncer for history and read markers. mautrix/irc is too early. Low volume, but cheap and risk-free (section 4). |

Honourable mentions:

- **XMPP (Built, without OMEMO; see [xmpp.md](../xmpp.md)):** keplersj/mautrix-xmpp, as surveyed in
  section 4; OMEMO stays L–XL. Bonjour chat is built on the same stack.
- **Bitchat later phases:** files, voice, couriers, the Nostr fallback and Wi-Fi Aware (section 5).
- **Community connectors for work chat (S–M each, if Matus uses them):** Microsoft Teams work/school
  (YourSandwich/mautrix-teams, AGPL, client tokens, no Azure app) and Mattermost (bostrot,
  Apache-2.0; aiku). Each is young; check its mautrix-go version against the release set.
- **Tumblr, GroupMe, Zulip (S each):** bv2 connectors exist; only if Matus uses them.
- **Atlassian (researched, not built; S for email pointers, then M for Jira and S–M each for
  Bitbucket and Confluence, only if Matus uses them):** a native source like GitHub's, polling with personal API tokens, which needs
  no app registration. Jira and Bitbucket first; Atlassian's notification emails already in Gmail
  can stand in as pointer threads before any API code (section 4).
- **Steam chat (L):** use NL now (S); a native Go client is L (section 4).

## 3. Bridges: the mautrix family and other Matrix bridges

"In-process?" means the bridge could be linked into the Go core, like the shipped connectors.

| Bridge | Lang | bridgev2? | Licence | Activity | In-process? | Notes |
|---|---|---|---|---|---|---|
| mautrix-whatsapp, -telegram, -meta (Messenger), -gmessages, -linkedin, -slack, -signal | Go (Signal + Rust FFI) | yes | AGPL | monthly | **Built** | Release set v0.2611.0 |
| `most`'s own `reddit`, `matrix`, `irc` and `bonjour` connectors | Go (mautrix-go client; ergochat/irc-go; link-local XMPP) | yes | `most`'s (AGPL) | — | **Built** | Reddit is a Matrix client to `matrix.redditspace.com` |
| `sources/bitchat`, `github`, `localsend`, `kdeconnect`, `arrivals`, `calllog`, `tracking` and the others | Go (+ Kotlin helpers) | n/a: native sources | `most`'s | — | **Built** | Not bridges |
| Instagram: `pkg/igconnector` + `instameow` in mautrix/meta (`cmd/mautrix-instagram`) | Go | yes | AGPL | monthly | **Built**, wired up separately from Messenger | Since v26.07 the meta connector is Messenger-only. Login: cookies, or username and password (v26.10+) |
| mautrix-twitter | Go | yes | AGPL | last release v0.2609.0 | **Built** at a pinned `main` commit | Handles XChat E2EE |
| mautrix/bluesky | Go | yes | AGPL | last release v0.2510.0; pushed 2026-11-20 | yes | DMs and groups |
| mautrix/zulip | Go | yes | AGPL | release v0.2511.0 | yes | |
| mautrix/irc | Go | yes | AGPL | no release, "very early stage" | yes | Not ready |
| mautrix-discord | Go | `main` legacy (v0.7.7, mautrix-go v0.16); bv2 on `megadiscord` | AGPL | active | **Built** at a pinned `megadiscord` commit | With `beeper/discordgo` replace |
| mautrix-gvoice | Go | yes | AGPL | pushed 2026-11-23 | not on Android as-is: sending shells out to Electron for WAA/botguard signatures, re-run hourly | Replace with a WebView or JS runtime (goja) **[unverified feasibility]** |
| mautrix-googlechat | Python (master); Go `megabridge` branch stale since 2025-04 | legacy | AGPL; licence exceptions cover Beeper and Element only | stale | no | The only active Go option is Deniel9204/mautrix-googlechat (bv2, AGPL, pre-alpha, one main author, v0.2609.2, pushed 2026-10-28); it builds on mautrix-go v0.33.0 but is not embedded (chat-networks.md "Google Chat") |
| mautrix-imessage | Go | legacy | AGPL | slow | macOS only | `most` uses platform-imessage instead |
| jasonlaguidice/imessage | Go + Rust FFI (rustpush) | yes **[unverified]** | **[unverified]** | community | no: needs a Mac's hardware key | iMessage without Messages.app; imessage.md rules out such routes |
| beeper/line | Go (+ `ffmpeg` exec for media) | yes | **MIT** | active | **Built** at a pinned `main` commit | QR or email+password, Letter Sealing |
| beeper/teams | Go | yes | AGPL | experimental, pushed 2026-09 | yes | Consumer teams.live.com only; polling |
| beeper/reddit | Go | yes | **no licence** | pushed 2026-11-23 | no: can't be embedded | Same approach as `most`'s connector |
| raymand211092/mautrix-reddit | Go | yes | MIT | 2026-01, three commits | no | mautrix-go v0.20; uses the Data API's PM inbox, not Reddit Chat |
| beeper/groupme | Go | yes | AGPL | in development | yes | |
| beeper/tumblr-dms | Go | yes | AGPL | v0.1.0 | yes | |
| YourSandwich/mautrix-teams | Go | yes | AGPL | community | yes | Teams work/school with client tokens, no Azure app |
| bostrot mattermost bridge; aiku | Go | yes | Apache-2.0 (bostrot) | community | yes | Mattermost |
| keplersj/mautrix-xmpp | Go | yes | MIT | community | **Built** at a pinned release | XMPP, no OMEMO ([xmpp.md](../xmpp.md)) |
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
- Community connectors (Teams work, Mattermost, XMPP (now built), KakaoTalk, TikTok, QQ, Nextcloud Talk,
  Meshtastic) are young and single-maintainer: check licence, activity and mautrix-go version first.
- A bridge in Python or TypeScript is XL, unless a Go library for the protocol exists, in which case
  write a native `Source` instead.

## 4. Per-network notes

### Signal (built)

- **Built as:** bv2 mautrix-signal v0.2611.0 as a linked device (QR scanned in Signal on the phone).
  Registering `most` as the primary device is never offered.
- **Build:** `libsignal-ffi` v0.106.1, exactly the version mautrix-signal pins, built from source by
  `scripts/build-libsignal.sh`:
  - the tarball is checked by SHA-256 and built with `cargo --locked` under libsignal's pinned
    toolchain (Rust 1.98.1 through rustup; Homebrew's cargo ignores the pin);
  - it is built for `aarch64-linux-android` (NDK 27.1) and the host, and needs `cmake` for BoringSSL;
  - the C++ runtime is linked statically into `libmost.so`, so the APK ships no `libc++_shared.so`;
  - a `no_signal` build tag leaves Signal out where no Rust toolchain is available;
  - the release bump stops when a new mautrix-signal needs another libsignal.
- **Features:** DMs, groups, media, reactions, edits, deletes, read receipts, typing, disappearing
  messages, polls, voice notes. Phone-number identities auto-merge. Low risk.

### Discord (built)

- **Built as:** mautrix-discord pinned at one `megadiscord` commit (`c0ade76546d2`, 2026-11-23), a
  branch-commit pin beside the monthly release set. `main` is still the legacy bridge on mautrix-go
  v0.16, which can't share the release set.
  - The pinned commit's older dependencies are raised to the release set's versions.
  - Its own replace of `bwmarrin/discordgo` by `beeper/discordgo` is repeated in `most`'s go.mod,
    because replace directives don't propagate.
  - A release-set bump keeps the commit; moving it is a separate, deliberate step
    (`DISCORD_COMMIT`).
- **Login:** QR from the Discord app, browser (webview cookie step) or token. Several accounts are
  several logins.
- **Guilds are opt-in:** none is bridged until the user picks it. Guild channels start muted on this
  device.
- **ToS:** user-account clients break Discord's ToS, as the bridge's own docs note. Risk is medium,
  low for passive reading with human-paced sends. https://support.discord.com/hc/articles/115002192352
- **E2EE:** none for text (DAVE covers only voice and video).

### Instagram (built)

Now intended behaviour and built: [chat-networks.md](../chat-networks.md#instagram-p1). The survey
below is kept for reference.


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

### X / Twitter (built)

Now intended behaviour and built at a pinned `main` commit:
[chat-networks.md](../chat-networks.md#x-p1). The survey below is kept for reference.


- **Practical path:** mautrix-twitter, cookie login. It already handles XChat: Juicebox passcode key
  recovery, decryption, files, voice notes, edits and group renames. It handles Cloudflare 1015
  rate-limit bans.
- **Official path:** the X Chat API (launched about 2026-07-30 **[unverified date]**) is E2EE but needs
  a paid developer account plus webhooks or an activity stream, and costs about $0.01 per received
  event. It fails the no-server rule and costs money.
- **Risk:** medium. **Effort S–M.**

### LINE (built)

- **Built:** pulled forward to P1 and built from
  [chat-networks.md](../chat-networks.md#line-p1), which holds the research (pin, slot, ban risk,
  fallback). The notes below are the original survey.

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

### Google Chat (built, P1)

- The official Chat API needs a Business or Enterprise Workspace account and a GCP project with an
  OAuth client (`chat.messages`, `chat.spaces`); consumer Gmail is not supported. Real-time delivery
  needs the Workspace Events API with Pub/Sub, or polling.
- mautrix-googlechat's master is Python with cookies. Its Go `megabridge` branch has been stale since
  2025-04, and its licence exceptions cover only Beeper and Element. The only active Go option is
  Deniel9204/mautrix-googlechat, which is pre-alpha.
- Decision (2026-11-24, first not built for account risk, then built at the user's request after
  the risks were explained): `most` embeds Deniel9204/mautrix-googlechat at one pinned commit,
  keeps the cookies only in the secret store, and offers a browser login and a paste fallback. See
  [chat-networks.md](../chat-networks.md#google-chat-p1).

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

### Matrix, as a native client (built)

Built: [matrix.md](../matrix.md), `most`'s own `matrix` connector with password and single sign-on
login, goolm E2EE, recovery-key verification and key backup. OAuth login (MAS) and emoji or QR
verification are P2. The research below is kept as the evidence.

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
- **Reaches:** every Matrix homeserver. Reddit chat ships as `most`'s own Matrix-client
  connector (`core/networks/reddit`). Its only Reddit-specific parts are the `com.reddit.token` login
  from a cookie-minted JWT, a few custom endpoints, and client-server API v1.2 without E2EE. A general
  Matrix network is that connector with standard login and E2EE added, which is how it was built.
- **Risk:** none. **No server** of `most`'s own.
- **Effort:** **S–M** without E2EE, reusing the Reddit connector's room, event and backfill mapping;
  **L** with verification, cross-signing and key backup.

### Reddit (built)

- **Built as:** `most`'s own bridgev2 connector, `reddit` (`core/networks/reddit`), a mautrix-go
  Matrix client against Reddit's homeserver `https://matrix.redditspace.com`, the way Reddit's web
  client at `www.reddit.com/chat` works. See chat-networks.md "Reddit".
- **Why not the alternatives:**
  - beeper/reddit takes the same approach but has **no licence**, so its code can't be embedded or
    copied.
  - raymand211092/mautrix-reddit (MIT) turned out unusable. It has three commits on mautrix-go v0.20,
    polls the legacy private-message inbox through the Data API with a "script" app's secret plus the
    password, and never touches Reddit Chat.
  - The official Data API isn't Reddit Chat. Since the Responsible Builder Policy (Nov 2025), access
    needs Reddit's approval, and `most` would have to create a Reddit app.
    https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/
- **Login:** a browser cookie step in the webview. The chat page carries a JWT that
  `POST /_matrix/client/v3/login` (`com.reddit.token`) turns into a Matrix session. It lasts about a
  day and is re-minted from the `reddit_session` cookie, which lasts about six months.
- **Server facts:** client-server API up to v1.2, E2EE off. Users are `@t2_<id>:reddit.com`. A user
  can't leave a 1:1 room, and chat requests arrive as invites.
- **Risk:** medium (an unofficial client of Reddit's own web endpoints). No E2EE.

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

### IRC (built)

Built: [irc.md](../irc.md) (P1, `most`'s own bridgev2 connector on ergochat/irc-go).
The research below is kept for reference.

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

### XMPP / Jabber (built)

Built: [xmpp.md](../xmpp.md) (mautrix-xmpp v0.2.1, and Bonjour chat on the same
stack). The research below is kept as the evidence.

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

### GitHub (built)

- **Built as:** a native source, `sources/github`, polling the REST API from the device; there is no
  bridge, because matrix-hookshot needs webhooks and a public server. See github.md.
- **Login:** a **classic personal access token**. Fine-grained tokens are refused by every
  notifications endpoint, so they aren't offered. Several accounts (personal and work), including
  organisations.
- **Shape:** each issue, pull request or discussion with activity is a thread, and its comments and
  reviews are items. Repositories are channels a profile can claim.

### Atlassian: Jira, Confluence, Bitbucket, Trello (researched, not built)

Not planned. Atlassian is the closest analogue to GitHub: a work network whose value is "someone
needs me" (a mention, an assignment, a review request, a reply). Unlike GitHub, it has **no public
notifications-inbox API**: the bell in Jira, Confluence and Atlassian Home has no documented read
endpoint, and Atlassian's developer forum says Cloud apps can't reach it. So each product is polled
by its own search API, and `most` derives the inbox itself, the way github.md maps `reason` to a
label. Data Center is a separate case (below).

**Products and what the inbox would show:**

- **Jira:** issues the user is assigned to, reported, or watches, and comments on them; mentions in
  comments and descriptions. Each issue is a thread (`PROJ-123 Title`), its description the opening
  item and its comments the items, with labels Assigned, Mention, Watching, Reporter, State.
- **Confluence:** pages that mention the user, comments and inline comments on the user's pages or
  on pages they watch, and shares. Each page is a thread; footer and inline comments are items
  (inline ones with the quoted text they anchor to).
- **Bitbucket:** pull requests the user authored or is a reviewer on, with their comments
  (general and inline, with file and line), approvals and changes requested, and build status.
  This is github.md's shape almost exactly.
- **Trello:** cards the user is a member of or mentioned on, and comments on them. Trello signs in
  with an Atlassian account but is a separate product with its own API and its own auth (below).
  Unlike the others it **does** have a notifications endpoint (`GET /1/members/me/notifications`,
  with read state), so it would be the simplest to map, if not for its API key.
- **Loom:** no public API for comments or notifications **[unverified]**; its emails are the only
  path. **Atlassian Home** (goals and projects updates, formerly Atlas): no documented read API for
  a user's feed **[unverified]**; low inbox value. Neither is worth a source.

**Integration paths (Cloud):**

- **Jira, REST v3:** search is `GET`/`POST /rest/api/3/search/jql` with `nextPageToken`
  pagination; the old `/rest/api/3/search` (with `startAt`) has been removed and answers `410`.
  One query per poll covers most of the inbox:
  `(assignee = currentUser() OR reporter = currentUser() OR watcher = currentUser()) AND updated >=
  "<last poll>" ORDER BY updated DESC`, with `fields` limited to what the thread needs. Changed
  issues' comments come from `/rest/api/3/issue/{key}/comment` (newest first, only those after the
  last stored). JQL has **no mention function**: a mention is an ADF `mention` node carrying the
  user's account ID in a comment or description, so mentions are found by scanning the comments of
  changed issues. A mention on an issue the user doesn't watch is invisible to this query, and
  whether Jira adds a mentioned user as a watcher is **[unverified]**; the email path below covers
  that gap. JQL dates have minute granularity, so each poll overlaps the last by a minute and dedups
  by comment ID. Conditional requests (ETag or `If-Modified-Since` answering `304`) on search are
  **[unverified]**, so assume every poll costs one full, small response.
- **Confluence, REST v1 search + v2 content:** CQL through `GET /wiki/rest/api/search`:
  `mention = currentUser() AND creator != currentUser() AND lastmodified > "<last poll>"` for
  mentions, `watcher = currentUser()` for watched pages (a long-standing bug report says watcher
  results can be wrong **[unverified whether fixed]**), and `type = comment` with a `container` or
  `ancestor` clause for replies. Comments come from v2 `/wiki/api/v2/pages/{id}/footer-comments`
  and `/inline-comments`. Shares ("Alice shared a page with you") have no API **[unverified]**;
  they arrive only as a bell entry and an email. Atlassian notes that `/wiki/rest/api/search` no
  longer supports some user-specific CQL fields; `mention` and `watcher` were reported working but
  should be checked first **[unverified]**.
- **Bitbucket, REST 2.0 (`api.bitbucket.org/2.0`):** `GET /user` for the account's UUID;
  `GET /pullrequests/{selected_user}` lists PRs the user authored. There is **no endpoint for PRs
  the user reviews** across a workspace (an open feature request, BCLOUD-21950): the path is per
  repository, `GET /repositories/{ws}/{repo}/pullrequests?q=reviewers.uuid="{uuid}" AND
  state="OPEN"` **[unverified that the list filter accepts `reviewers.uuid`]**, over the
  repositories the user can read, sorted by `-updated_on` so a poll can stop at the first stale
  one. Each changed PR then reads `/activity` (comments, approvals, updates in one stream) and
  `/statuses` for builds. Match users by UUID; usernames were removed for privacy. A workspace with
  hundreds of repositories makes the reviewer scan the expensive part, so limit it to repositories
  updated recently, or to ones the user picks.
- **Trello, REST 1 (`api.trello.com/1`):** `GET /members/me/notifications` (filterable by type:
  `mentionedOnCard`, `addedToCard`, `commentCard`, `changeCard` and others **[unverified exact
  names]**) with `read_filter=unread`, and `PUT /notifications/{id}` to mark read. One request per
  poll.
- **Unified inbox API:** none public. The Atlassian web apps' bell reads an internal notification
  service through `/gateway/api/...` **[unverified path and shape]**; using it would mean
  undocumented endpoints with session cookies, which the official token paths make unnecessary.

**Auth:**

- **Personal API tokens (recommended, no app registration):** the user creates a token at
  `id.atlassian.com/manage-profile/security/api-tokens` and signs in with their **email + token** as
  HTTP basic auth. That fits the no-cloud-resources rule exactly as GitHub's classic token does.
  - A **classic (unscoped) token** works against the site URL, `https://<site>.atlassian.net`, for
    Jira and Confluence.
  - A **scoped token** (read-only scopes are possible) must go through the gateway,
    `https://api.atlassian.com/ex/jira/<cloudId>/...` (and `/ex/confluence/`); the same token sent to
    the site URL gets `401` or `403`. The `cloudId` comes from `https://<site>.atlassian.net/_edge/tenant_info`.
    Prefer scoped tokens for least privilege, but handle both, with a check like github.md's
    (`GET /rest/api/3/myself`, then one search page) that names the wrong-URL case.
  - Tokens now carry an **expiry** the user picks, at most a year **[unverified cap]**, so the
    account needs github.md's `BAD_CREDENTIALS` path with "the token expired; make a new one".
  - **Bitbucket** has no app passwords any more: creation stopped on 2025-09-09, and after brownouts
    from 2026-06-09 they were removed on 2026-07-28. Its replacement is an Atlassian **API token
    with scopes, created for the Bitbucket app**, used with the account **email** (not the
    username) for REST; the scopes would be read access to account, repositories and pull requests,
    plus write on pull requests for replies **[unverified scope names]**.
  - An organisation admin can restrict or disable users' API tokens, or enforce an IP allowlist
    that a phone on mobile data won't match **[unverified for API-token traffic]**. Either shows as
    a `401`/`403` the login check should explain, not retry.
- **OAuth 2.0 (3LO):** the user registers an app in the Atlassian developer console
  (`developer.atlassian.com/console/myapps`), with a redirect URL, a client secret and rotating
  refresh tokens; one consent covers Jira and Confluence sites. Bitbucket's OAuth uses a separate
  OAuth consumer in workspace settings. It is a **user app**, the same objection that removed Google
  OAuth, and since 2026-03-02 3LO apps fall under Jira's **points-based** hourly quota while API-token
  traffic does not. No reason to prefer it.
- **Trello:** a user token is not enough: every request also needs an **API key**, which comes from
  creating a Power-Up in Trello's admin portal (`trello.com/power-ups/admin`) **[unverified current
  flow]**, then authorising a token for it. That is a user app, though a light one with no secret on
  the device beyond the token.
- **Data Center / Server:** Server reached end of support in February 2024. Data Center takes
  **personal access tokens** sent as `Authorization: Bearer` (Jira 8.14+, Confluence 7.9+, Bitbucket
  5.5+), and keeps REST v2 (`/rest/api/2/search` still exists there). Atlassian ends Data Center on
  **2029-03-28** (announced September 2025; sales to new customers ended 2026-03-30), except
  Bitbucket Data Center, which continues. Instances usually sit behind a corporate VPN the phone may
  not reach. Worth a URL field and the PAT flavour of the login, not more.

**Rate limits:**

- **Jira and Confluence Cloud:** API-token traffic is governed by per-second **burst** limits per
  endpoint and per-issue write limits; the 2026 points-based hourly quota applies to Forge, Connect
  and 3LO apps, not to API tokens. A `429` carries `Retry-After` and a `RateLimit-Reason`; treat it
  as github.md does (stop the account until the stated time, doubling backoff otherwise). One JQL
  search plus a few comment reads every 15 minutes is far below any limit.
- **Bitbucket Cloud:** about 1,000 requests an hour per user for API reads **[unverified figure]**;
  the per-repository reviewer scan is what can approach it, so it is capped as above.
- **Trello:** 100 requests per 10 seconds per token, 300 per 10 seconds per key, and 100 per 900
  seconds on `/1/members/` routes, which includes `/members/me/notifications` **[unverified that the
  member-route limit covers it]**. A 15-minute poll is one request.

**Polling, webhooks and battery:**

- All three Cloud products offer webhooks, but they need a public HTTPS endpoint, so on a phone
  without a server, **polling** is the only path, as for GitHub.
- The sources would join the **poll** class in architecture.md's timer rules: never the exact
  alarm, run when the core is awake anyway (app open, a keepalive pass's wake, the device leaving
  Doze), every 60 seconds on screen and every 15 minutes otherwise. So Atlassian adds **no wake-ups**
  of its own; its cost is a few small HTTPS requests per account on a radio that is already up.
  Per poll and site: one JQL search, one CQL search, the Bitbucket PR lists (bounded), one Trello
  request, and comment reads only for things that changed.
- The cost of that policy is latency: with the screen off and no keepalive due, a mention may wait
  until the next wake. The email path (below) arrives through Gmail's IDLE connection, which is
  already kept, so it is the faster signal while the phone sleeps.

**Email-notification fallback (pointers):**

- Atlassian already emails every one of these events to the user's address, which is usually in a
  Gmail account `most` syncs. Senders are per product, e.g. `jira@<site>.atlassian.net`,
  `confluence@<site>.atlassian.net`, Bitbucket's and Trello's no-reply addresses **[unverified exact
  addresses]**. Jira can batch several updates to one issue into one email **[unverified default]**.
- These emails can become **pointer threads**, like Graph's network emails (graph.md): parse the
  issue key, page title or PR number from the subject or the `Message-ID`/`References` headers
  **[unverified header contents]**, group every email for one issue or page into one standalone
  thread, label it from the subject ("mentioned you", "assigned", "commented"), and offer **Open in
  Jira** (or Confluence, Bitbucket, Trello) and **Open email**. Nothing is fetched from Atlassian.
- It needs no token, no app and no polling, covers all products including Loom and shares, and
  sees mentions on issues the user doesn't watch, which the JQL query misses. What it can't do:
  reply, mark read on Atlassian, show full comment threads, or see what the user muted in
  Atlassian's email settings. When an API source for the same site is on, its thread absorbs the
  email (by issue key or URL) instead of duplicating it.

**Ban and account risk:** low. These are official, documented APIs with the user's own token, at
polling rates far below the limits. The real risk is the **employer's policy**: the token carries
the user's full permissions in the company's Jira, the admin can see and revoke it, and some
organisations forbid personal tokens or third-party clients. That makes the email path the safe
default for a work account.

**Recommendation:**

1. **Email pointers first (S)**, for every Atlassian product, since they ride on Gmail and carry no
   account risk.
2. **Jira over an API token (M):** a `sources/atlassian` package modelled on `sources/github`:
   accounts per site (`atlassian:<site>/<accountId>`), issues as standalone threads with reason
   labels, comments as items, replies through `POST /rest/api/3/issue/{key}/comment` (ADF), polled in
   the poll class. Classic or scoped token, both checked at login.
3. **Bitbucket on the same source (S–M):** pull requests as threads exactly like GitHub's, with
   review states and build status, on a scoped API token.
4. **Confluence (S–M)** on the same site login, if mentions in pages matter to Matus.
5. **Trello (S–M)** only if used, and only with his go-ahead for the Power-Up API key.

Data Center is the same code with Bearer PATs and v2 paths; build it only if an employer still runs
one.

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
- **Outlook.com and Microsoft 365 (built, needs setup):** built at Matus's request
  ([email.md](../email.md#outlook-p1-at-the-users-request)); it logs in only once the user has
  created their own Entra app ([outlook-setup.md](../outlook-setup.md)). Basic auth is off, so IMAP and SMTP need XOAUTH2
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

- **SMS/MMS:** built through Google Messages pairing. P3 native fallback: READ_SMS read-only plus replies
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

### Bitchat (built, phase 1)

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
- **Built (phase 1, see bitchat.md):** a native peer, opt-in and off by default, with two modes:
  only while the app is open, or always, in the foreground service as `connectedDevice` with
  duty-cycled scanning. It carries public mesh chat as one group conversation and private messages
  as DMs with delivery and read receipts. Its identity is a local Curve25519 and Ed25519 key pair in
  the secret store. The Android radio is a GATT server and client, scanner, advertiser and write
  queue in Kotlin; the protocol core is Go (`sources/bitchat`).
- **The design, as researched and built:**
  - A Kotlin GATT helper (scan, advertise, connect) passes raw frames over JNI to a Go protocol core:
    the packet codec, relay and dedup, fragments, and Noise XX through flynn/noise (BSD).
  - Validate the core against bitchat-android's golden vectors. Messages enter the store through
    `ingest`, like any source.
  - Each `most` device becomes a relay node.
  - On macOS, the Swift helper does the same over CoreBluetooth, which supports both the central and
    peripheral roles.
  - Writing the core from the whitepaper keeps `most` clear of the Android repo's GPL-3.0.
- **Later phases (XL in total):** files, voice, couriers (store-and-forward carriers), the Nostr
  fallback, Wi-Fi Aware, and macOS over CoreBluetooth.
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
| 5 | **Bonjour / link-local XMPP (XEP-0174)** | mDNS + direct TCP on the LAN, no server | Go: hashicorp/mdns + an XMPP stream | — | **Built** | Chats with Pidgin and similar clients on the same Wi-Fi; almost no users left; see section 6 |
| 6 | **Tox** | DHT P2P; also works over a LAN offline | go-toxcore-c (cgo) | GPL-3.0 | M–L | No offline delivery |
| 7 | **Quick Share** | BLE + Wi-Fi Direct, file transfer only; AirDrop interop since Nov 2025 | Open reimplementations NearDrop (macOS) and rquickshare | — | M | Files, not chat; arrivals on Android are **built** ([nearby-share.md](../nearby-share.md)); see section 6 |
| 8 | **Briar** | Tor; Bluetooth and Wi-Fi locally (Bramble, Java) | Java; briar-headless REST | GPL-3 | L | **Maintenance mode since 2026-07-09** (https://briarproject.org/news/2026-maintenance-mode/). Not recommended |
| — | Reticulum / LXMF | Any medium, Python only | no Go | Reticulum licence | XL | Skip |
| — | Bridgefy | Closed SDK, crypto broken in published research | — | proprietary | — | Not recommended |
| — | FireChat, Serval | — | — | — | — | Dead |
| — | Apple local messaging | iMessage needs internet; AirDrop is files | — | — | — | Skip |

**Recommendation:**

- The **Bitchat native peer** is built (phase 1), opt-in.
- Add **Meshtastic** for real off-grid range once he approves buying a radio.
- **Berty** is the cheapest to embed technically, but few people use it.
- Delta Chat comes for free as email once generic IMAP exists.

## 6. Local network and nearby

**Built:** [LocalSend](../localsend.md), [Quick Share arrivals](../nearby-share.md) on Android,
[KDE Connect](../kdeconnect.md) and [Bonjour chat](../xmpp.md#bonjour-chat), each as its own network
with a thread per device or contact, rather than the shared `nearby` network sketched below. AirDrop
arrivals on the Mac and a Quick Share endpoint of `most`'s own are not built. The design below is the
original research.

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

### LocalSend (built, see localsend.md)

- **Built** as its own network `localsend` (not a shared `nearby` network), at the user's request:
  see [localsend.md](../localsend.md). Each device is its own thread; transfers wait for Accept.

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

Built on Android as Quick Share arrivals ([nearby-share.md](../nearby-share.md)): `most` reads the
folder Quick Share saves to and Quick Share's own notifications, a thread per sending device,
AirDrop included through Quick Share's interop. The research below is kept.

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

### Receiving AirDrop (Android: through Quick Share, built; macOS: planned)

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

### KDE Connect (built)

Built: [kdeconnect.md](../kdeconnect.md), `most` as its own KDE Connect device, opt-in, one
conversation per paired computer. The research below is kept.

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

### Bonjour / XEP-0174 LAN chat (built)

Built: [xmpp.md](../xmpp.md#bonjour-chat).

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

| # | Option | Platforms | What lands in the inbox | Effort | Status |
|---|---|---|---|---|---|
| 1 | LocalSend peer | Android + macOS | Files, text, links from any LocalSend user on the Wi-Fi | S–M | **Built** (Android; macOS later) |
| 2 | Share target ("Send to most") | Android (and the macOS share extension) | Anything received by Quick Share, AirDrop interop or any app | S | Superseded on Android by Quick Share arrivals (**Built**) |
| 3 | AirDrop arrivals on macOS | macOS | Files received by AirDrop | S | Planned |
| 4 | Quick Share LAN receiver and sender | macOS (Android uses the system's) | Files from Android phones on the Wi-Fi | M | — |
| 5 | KDE Connect peer | Android + macOS | Files, text, links; on the Mac, optionally a paired phone's notifications | M | **Built** |
| 6 | Bonjour / XEP-0174 chat | Android + macOS | Text chat with LAN Bonjour clients | S–M | **Built** |
| — | Native AirDrop on Android | — | — | not feasible (AWDL needs monitor mode) | — |

Bluetooth mesh and radio (Bitchat, Berty, Meshtastic) are in section 5.

## 7. Privacy-focused E2EE messengers

| App | Protocol and stack | Third-party clients? | Path for `most` | Effort |
|---|---|---|---|---|
| Signal | Signal protocol; libsignal (Rust) | Tolerated for linked devices | bv2 mautrix-signal | **Built** |
| SimpleX | SMP relays; AGPL Haskell core | Yes: its CLI WebSocket JSON API is meant to be driven | Run the CLI as a sidecar on macOS; on Android, embed the Haskell core | M (macOS), L (Android) |
| Session | Session protocol over the Oxen onion network; `libsession-util` (C++) | No official client API; no forward secrecy yet (V2 pending) | cgo to libsession | L–XL |
| Threema | NaCl; proprietary servers | No: the Gateway is paid and business-only; unofficial clients are dead or risky | NL | XL native / S NL |
| Wire | MLS (core-crypto, Rust) and Proteus | No third-party personal API | — | XL |
| Jami | OpenDHT, P2P (C++) | Yes | cgo to libjami | L–XL |
| Tox | c-toxcore | Yes | go-toxcore-c | M–L |
| Element / Matrix | Olm/Megolm | Yes | native Matrix client (section 4) | **Built** |
| Delta Chat | Autocrypt email | Yes | IMAP, or chatmail/core JSON-RPC | S / M |

## 8. Notable surprises

- Skype is gone (May 2025), so it drops from every list.
- Reddit's only usable path was `most`'s own connector. beeper/reddit is unlicensed, and the MIT
  "mautrix-reddit" turned out to poll the Data API's legacy inbox rather than Reddit Chat. Because
  Reddit Chat is plain Matrix, writing the connector also laid most of the groundwork for a general
  Matrix network.
- GitHub's notifications API refuses fine-grained tokens; only classic personal access tokens work.
- Atlassian has no public notifications-inbox API for Jira or Confluence, so its inbox has to be
  derived from JQL and CQL searches; Trello, the odd one out, has one. Bitbucket's app passwords
  were removed on 2026-07-28 in favour of scoped API tokens.
- Discord shipped from an unreleased branch through a branch-commit pin. X (v0.2609.0) lagged the
  release set in the same way and is built the same way, at a pinned commit; Bluesky (v0.2510.0)
  would need the same.
- Instagram is no longer part of the Messenger connector: since v26.07 it is a separate `igconnector`
  in the same mautrix/meta module, so it must be registered on its own.
- Go bridgev2 connectors exist for more networks than the roadmap assumes: Zulip, Bluesky, GroupMe,
  Tumblr, and community ones for Teams work/school, Mattermost, XMPP, KakaoTalk, TikTok, QQ, Nextcloud
  Talk and Meshtastic. mautrix/irc exists but is not ready.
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
- The phone's own contacts and calendar make Google's APIs unnecessary for Google data already
  synced to the phone, which is what let Google OAuth be removed.
- X now has an official E2EE Chat API, but it is paid and webhook-based. The cookie bridge already
  decrypts XChat.
- Chesly is fully server-side, and Beeper still runs 8 networks only in its cloud. So `most` is the
  only on-device option for Slack, Discord, Google Messages, LINE and Reddit with several accounts.

## 9. Lessons from building

What adding the shipped networks cost, as a guide for the next ones.

**Size and disk:**

- **A Rust libsignal build takes about 3.6 GB of temporary disk**, and a few minutes per target
  (Android arm64 and the host). `build-libsignal.sh` frees it afterwards and caches the result in
  `deliverable/build/third_party`, rebuilding only when the pin changes. Check free space before a
  clean build or a release bump.
- **The APK is now about 207 MB.** It holds every shipped connector, the static libsignal, and the
  on-device language-tool runtimes. For scale, four connectors alone were 79 MB stripped in the
  Phase 0 spike. Build tags (`no_signal` and per-connector tags) are the lever if size matters.

**Upstream pins and workarounds.** Upstream code is never modified; every adaptation lives in
`localmx`, `core/networks` or `deps.lock`.

| Connector | What it needed |
|---|---|
| mautrix-meta (Messenger) | `imroc/req/v3` → `beeper/req/v3` replace, because a dependency's replace directives don't propagate |
| mautrix-slack | `slack-go/slack` → `beeper/slackgo` replace, for the same reason |
| mautrix-discord | A **branch-commit pin** of `megadiscord` outside the monthly release set, with its older dependencies raised to the release set's. Plus the `bwmarrin/discordgo` → `beeper/discordgo` replace, and its expected provisioning notice at start logged at debug instead of error |
| mautrix-signal | `libsignal-ffi` built from source at exactly the pinned version (v0.106.1) with libsignal's pinned Rust toolchain (1.98.1, rustup only). The C++ runtime is linked statically. A `no_signal` tag covers builds without Rust, and the release bump stops when a new libsignal is needed |
| mautrix-telegram | `most` runs the MTProto keepalive itself. It sets gotd's ping interval to ten years and sends plain pings about every 60 s through reflection on the connector's unexported `client` field (a test catches a rename), on the shared wake alarm. The same pass keeps WhatsApp's and Messenger's E2EE connections alive |
| mautrix-linkedin | The password flow often fails at its first request (`unsupported_bootstrap`), so cookies are offered first and the password flow is labelled "may not work" |
| Reddit | No usable upstream connector existed, so `most` wrote its own on mautrix-go's client |
| Google | OAuth was built and then removed: an own Google Cloud OAuth client per user was too much setup. Gmail stays on app passwords; contacts and calendar come from the phone |

**What this means for the candidates:**

- Connectors on the monthly release set (Instagram's `igconnector`, now built) are the cheapest.
- Connectors whose last release lags the set need a Discord-style branch-commit pin, and any replace
  directives copied into `most`'s go.mod. X, LINE and XMPP are built that way; Bluesky, Zulip and
  the other beeper/* and community ones would be too.
- Anything with Rust or C dependencies (SimpleX, Session, Wire, OMEMO through libomemo-c) costs
  disk, toolchains and build time the way libsignal does.
- Anything that needs an own OAuth app (Teams via Graph, Google Chat's API, Twitch) hits the
  objection that removed Google OAuth. Outlook was built anyway at Matus's request, and stays
  unusable until the user registers the app.
- Where the protocol is Matrix underneath (Reddit, Matrix), or simple and open (LocalSend, KDE
  Connect, IRC, Bonjour chat), writing
  `most`'s own connector or source has been quicker than adopting an unfit upstream one.

## 10. Shopping (researched 2026-11-24, not built)

Matus is adding a **Shopping** group to the sidebar. Today it would hold [Tracking](../tracking.md)'s
deliveries and [Facebook Marketplace](../chat-networks.md#facebook-marketplace) threads. This
section surveys what else could go there and how hard each one is. It is research, not the
contract: nothing here changes tracking.md, views.md or safety.md until Matus moves it into the
docs.

**What `most` already has for shopping:**

- **Tracking** reads every Gmail and Outlook email and Google Messages text on the device. It makes
  one chat per parcel (and per flight or booking) from schema.org `Order` and `ParcelDelivery`
  markup, from known senders (Amazon, Walmart, FedEx, UPS, USPS, Canada Post, Purolator, DHL) and
  from tracking-number patterns. Live carrier updates are optional, through the user's own Ship24 or
  AfterShip key, polled under the wake policy.
- **Facebook Marketplace** chats arrive through the Messenger connector as Marketplace threads, with
  offers, "marked as sold" and shipping cards shown as messages. Accept and Decline stay in
  Messenger.
- **Not yet:**
  - an order as such: Tracking's unit is the parcel;
  - returns and refunds;
  - receipts without a parcel: food delivery, in-store and digital purchases;
  - messages with sellers outside Facebook;
  - anything from store apps' notifications.

**Integration paths, in order of preference:**

| Path | Shape | Risk | Battery | Note |
|---|---|---|---|---|
| **Email parsing** (Tracking's rules) | rules over mail already synced | none | nothing extra: runs on each new email | Covers nearly every store, since every order, shipment, return and refund is emailed. Deterministic, local, already built |
| **NotificationListener (NL)** | Kotlin helper reading store apps' posted notifications | none with the store | none: Android pushes them | Live "out for delivery", courier and shopper chats. No history, much marketing noise; needs the P3 NL adapter (section 4) |
| **Data export** ("Request your data") | the user downloads a file and imports it, like `Connections.csv` | none | none | One-off backfill of order history; takes days to weeks to arrive |
| **Official consumer API** | `Source` polling with the user's token | low | polls under the wake policy | Rare for buyers: only eBay has a real buyer-side API, and it needs the user's own developer app |
| **Official MCP server** | `most` as an MCP client calling tools, no LLM | low | polls | New in 2025–26. Mostly cart building and checkout for AI assistants, rarely order reads (section 11) |
| **Webview cookie session** (as for Meta, LinkedIn) | scrape the order pages | **high**: breaks the terms of service, triggers bot detection, can lock the account | polls plus heavy pages | Not recommended for any store (see Amazon) |
| **RSS** | feed polling | none | polls | No store offers order RSS; at most price trackers **[unverified]** |

### At a glance

Difficulty uses the catalogue's scale (S days, M 1–2 weeks, L 3–6 weeks, XL more).

**Priority** is the phase of the plan below:

- **A:** email rules, now.
- **B:** NotificationListener.
- **C:** an official API with the user's own app (needs Matus's go-ahead).
- **D:** a manual data-export import.
- **skip:** not recommended.

**Ban risk** is that of the best path. **MCP** says whether an official MCP server exists and
whether it reads orders.

| Candidate | What we'd get | Best path | Difficulty | Ban risk | MCP | Priority | Status |
|---|---|---|---|---|---|---|---|
| Facebook Marketplace | listing chats, offers, sold and shipping cards | Messenger connector | done | Meta checkpoint (existing) | none | — | **Built** |
| Deliveries (any store) | one chat per parcel, status card, live carrier updates | email + texts; Ship24 / AfterShip | done | none | — | — | **Built** (Tracking) |
| **Amazon** (.ca, .com) | orders, shipments, returns and refunds, third-party seller messages, Subscribe & Save reminders | email (A), app notifications (B), "Request your data" CSV (D) | S (email), M (NL), S (import) | none on these paths; **high** for scraping | Ads MCP only; no shopping MCP. Amazon sued an AI agent maker over account access | A, B, D | — |
| **Walmart** (.ca, .com) | orders, pickup and delivery, substitutions, returns, refunds | email (sender already known), NL | S | none | none official found; ChatGPT checkout partner **[unverified]** | A, B | — |
| Costco (.ca, .com) | online orders and deliveries; warehouse receipts only in the app | email, NL | S | none | none | A | — |
| Best Buy (.ca, .com) | orders, store pickup, returns | email, NL | S | none | none (the public API is a catalogue only) | A | — |
| Target (US) | orders, Drive Up and pickup | email | S | none | none | A (low; US only) | — |
| Canadian Tire | orders, pickup ready | email, NL | S | none | none | A | — |
| IKEA | orders, delivery windows, pickup | email | S | none | none | A | — |
| **eBay** | purchases, shipping, returns and cases, messages with sellers | email (A); Trading, Post-Order and Message APIs with the user's own app (C) | S (email), M (API) | low (sanctioned API) | eBay's own MCP: local, read-only, needs the same developer keys | A, C | — |
| **Etsy** | orders, shipping, messages with shops | email | S | none | docs-only MCP; no buyer API at all | A | — |
| AliExpress, Temu, Shein | orders, long cross-border shipping, refunds | email (+ Cainiao-style tracking patterns), NL | S–M | none | none | A, B | — |
| **Shopify stores** | orders and shipping from thousands of shops, in one uniform template | email (Shopify's notification template) | S | none | per-store Customer Accounts MCP, needs a per-store client **[unverified]** | A | — |
| Shop app (Shopify) | an aggregator of the above | email covers it | — | none | none for consumers | skip (duplicate) | — |
| **Kijiji** | messages with buyers and sellers | email ("new reply" emails), NL | S–M | none on these; **high** for scraping (its terms forbid automated access) | none | A, B | — |
| Craigslist | buyer–seller conversations | email (replies relayed through anonymised addresses) **[unverified current relay]** | S | none | none | A | — |
| Vinted, Poshmark | orders, offers, messages | email, NL | S | none; no public API | none | A (only if used) | — |
| **Instacart** | order, live shopper chat and substitutions, receipt | email + SMS (A), NL for shopper chat (B) | S, M | none | official MCP (cart building, "current order state"); auth not documented **[unverified]** | A, B | — |
| **Uber Eats** | order, live status, courier messages, receipt | email receipt (A), NL (B) | S, M | none; the API is for merchants only | none official found; community ones scrape the web app | A, B | — |
| **DoorDash** | order, live status, Dasher chat, receipt | email (A), NL (B) | S, M | none | official ChatGPT app; a consumer MCP endpoint is listed but may be a private beta **[unverified]** | A, B | — |
| SkipTheDishes | order, live status, receipt | email, NL | S | none | none | A, B | — |
| PayPal | purchase receipts with items, refunds, disputes | email receipts (A); Transaction Search API with own REST app (C, low value) | S, M | none | official remote MCP, merchant-oriented | A | — |
| Klarna | pay-later purchases, payment schedule | email, NL | S | none | third-party only | A (only if used) | — |
| Route | a tracking aggregator | email covers it | — | — | none | skip | — |
| Google Purchases page | Google's own list built from Gmail receipts | none: no API; Data Portability needs Google OAuth (removed) | — | — | none | skip | — |
| Price tracking (Keepa, camelcamelcamel) | price-drop alerts on watched items | alert emails (A); Keepa API with own key (paid) | S (email), M (API) | none | none official | A (alerts) | — |

### Amazon

**What exists:**

- order confirmations;
- "Shipped" and "Out for delivery", with Amazon Logistics `TBA` numbers or carrier numbers, and
  delivery photos;
- returns: return started, a label or QR code, the drop-off deadline, "Refund issued";
- Subscribe & Save reminders before each delivery, with a skip deadline;
- digital orders;
- **messages from third-party sellers**, which Amazon relays by email through its Buyer-Seller
  Messaging service, so they already sit in Gmail.

**Paths:**

- **SP-API (Selling Partner API):** seller-only. It reads a selling account's orders, and buyer data
  is behind restricted roles. There is no endpoint for a shopper's own purchases. Amazon Business
  has order-reporting APIs for business buyers; they need an Amazon Business account
  **[unverified whether a personal account could use them]**.
- **Email (best):** Tracking already recognises `amazon.*`, the `123-1234567-1234567` order number,
  `TBA` numbers and the "Shipment 1 of 2 … Track package" layout. Missing: an order as a unit,
  returns and refunds with their deadlines, Subscribe & Save, and seller-message threads from the
  `marketplace.amazon.*` relay **[unverified relay domain per marketplace]**.
- **Amazon Shopping app notifications (NL):** "Out for delivery", "Delivered" and the stops-away
  count arrive first, with no polling. NL can update the existing parcel chat, matched by store,
  item and time **[unverified exact notification texts]**.
- **"Request your data":** the archive's `Retail.OrderHistory` CSV holds the full purchase history,
  with returns in separate files. It takes from a few days to about a month and arrives as a
  download link by email. Amazon retired its one-click order history reports in March 2023, so this
  is the only official export. It suits a one-time backfill through `sources/fileimport`, like
  LinkedIn's `Connections.csv`.
- **Order-history pages with a cookie session:** possible: community scrapers such as the Python
  `amazon-orders` library do it for amazon.com **[unverified current state]**. But:
  - Amazon's Conditions of Use forbid "data mining, robots, or similar data gathering and
    extraction tools".
  - In November 2025 Amazon sued Perplexity, after a cease-and-desist, for letting its Comet agent
    use shoppers' accounts. Amazon is actively hostile to automated account access, even on the
    user's own behalf.
  - Bot checks (CAPTCHA, OTP re-prompts, sign-in from a new device) and frequent page changes make
    it fragile, and separate .ca and .com pages double the work.
  - The account at risk is the user's real one, with order history, Prime, Kindle and Audible.

  The honest trade-off: scraping would add item-level detail for the few orders whose emails are
  missing, and the exact return-by date. Email already carries almost all of it. **Don't scrape
  Amazon.**
- **MCP:** the only official Amazon MCP server found is the Amazon Ads MCP (advertising, open beta
  since February 2026). No shopping or order MCP exists.

### Walmart

Walmart.ca and walmart.com email order confirmations, "out for delivery", pickup-ready and refund
messages, and Tracking already knows their sender domains. There is no consumer API: Walmart's
developer APIs are for Marketplace sellers and suppliers. Walmart sells inside ChatGPT through
Instant Checkout **[unverified current status]**, but no official MCP server that reads a shopper's
orders was found.

Path: extend the email rules (orders, pickup slots, substitutions, refunds), then NL for the Walmart
app. Scraping has the same objections as Amazon.

### eBay

eBay is the only big store with a **buyer-side official API**:

- **Trading API `GetMyeBayBuying`:** won and purchased items, the watch list and best offers. eBay's
  deprecation table, checked 2026-11-24, lists no deprecation for it.
- **Post-Order API:** `GET /post-order/v2/return/search` and the case search, with `role=BUYER`,
  for returns and "item not received" cases.
- **Commerce Message API:** `GET /commerce/message/v1/conversation` with
  `conversation_type=FROM_MEMBERS` (scope `commerce.message`), for member-to-member messages.
  Whether it serves a buyer-only account is **[unverified]**; the older Trading `GetMyMessages` is
  the fallback.

**Cost:**

- The user joins the eBay Developers Program (free), creates their own keyset (a "user app" in this
  catalogue's terms), then signs in once through eBay's OAuth consent.
- Before the first production call, eBay requires every app to subscribe to
  marketplace-account-deletion notifications at an HTTPS endpoint, **or opt out**. That endpoint is
  a webhook `most` can't host, so the opt-out is the only path. Forum answers say an app for the
  developer's own account, which keeps no other users' data, can choose an exemption
  **[unverified criteria]**.
- It polls under the wake policy. eBay's daily call limits are far above personal use
  **[unverified exact limit]**. The API licence permits this use.

**MCP:** eBay publishes `@ebay/npm-public-api-mcp` in its GitHub organisation. It is a local stdio
server, read-only, whose tools search the API specs and call REST and GraphQL endpoints. It uses
the developer's own Client ID and secret and a user refresh token, so it needs the same keys as the
API and adds nothing for `most`.

**Recommendation:** email first: eBay's emails cover purchases, shipping and messages from members.
Add the API only if Matus buys on eBay often enough to want returns and messages as threads.

### Etsy

- **API:** Etsy's Open API v3 is **seller-side**. Receipts and transactions live under
  `/shops/{shop_id}/receipts` with the `transactions_r` scope, and no endpoint for a buyer's own
  purchases was found **[unverified absence]**. There is no messaging (conversations) API either
  **[unverified]**.
- **Approval:** apps need Etsy's approval (personal access first), and an app idle for six months
  is marked dormant.
- **MCP:** Etsy's official MCP server is documentation-only: it describes the API to an assistant.
- **Path:** email. Etsy sends order confirmations, shipping notices with tracking, and
  new-message notifications from shops. These can become Marketplace-style threads, one per shop
  and order.

### Kijiji

Canada's main classifieds site, with buyer–seller messages like Facebook Marketplace. There is no
public API, and Kijiji's terms forbid robots, spiders, scrapers "or other automated means" without
written permission, so a webview session risks a ban. Kijiji emails each reply, with a Reply button
(help.kijiji.ca); whether the email carries the whole message text is **[unverified]**.

Path:

- **A:** a Kijiji thread per ad and person, from the reply emails, shown beside Marketplace threads
  with **Open in Kijiji**. Replying stays in Kijiji, or uses `most`'s normal email reply.
- **B:** NL for the Kijiji app's message notifications, which arrive before the email.

### Shopify stores and Shop

Thousands of independent stores run on Shopify and send the **same notification templates**: order
confirmed, "A shipment from order #1001 is on the way" with the carrier and a tracking link,
delivered, refund. One rule set for Shopify's template covers all of them at once. It would
recognise the template by its layout and its links to the store's order-status page
**[unverified reliable markers]**. The order-status link in each email works for anyone holding
its token, so the user can open it in the browser, but `most` should not fetch it in the
background.

- **Shop app:** an aggregator that does the same from Gmail or Outlook (a keyword search 30 days
  back), plus Shop Pay orders. It has no consumer API and duplicates Tracking: skip.
- **Customer Accounts MCP:** official and per store. It lives at `https://<store>/customer/api/mcp`,
  found through `/.well-known/customer-account-api`, and uses an OAuth 2.0 authorization code with
  PKCE and the scope `customer-account-mcp-api:full`. It answers order status and order details.
  It is meant for the store's own agent: the client credentials belong to a Shopify app or the
  store, and a developer-forum thread shows it refusing clients without valid credentials. So a
  consumer app can't register with each store **[unverified whether dynamic registration is
  offered]**.
- **Storefront MCP:** public, but only for the catalogue and carts.

### Instacart

What exists: the order confirmation, "your shopper is shopping", **substitution questions and
shopper chat**, delivery and the receipt.

- **API:** the Instacart Developer Platform API is for publishers who build recipe and
  shopping-list links, not for order history.
- **MCP:** Instacart has an **official MCP server** (docs.instacart.com/mcp_servers). It can check
  stores, find ingredients, assemble carts and "track the current order state". That page does not
  document its auth, transport or terms **[unverified]**.
- **ChatGPT app:** Instacart also has a ChatGPT app with Instant Checkout (December 2025), signed in
  with the user's account.
- **Path:** email and SMS (A), then NL (B) for the shopper chat, the live and valuable part, which
  is pushed to the phone anyway.
- **Watch the MCP server:** if it accepts a native client's OAuth and returns past orders, it
  becomes a C option.

### Uber Eats

Receipt emails arrive after each order. Live status, courier messages and "your order is
arriving" are only in the app.

- **API:** Uber's Eats APIs are for merchants and point-of-sale partners, with scopes allow-listed
  per app.
- **MCP:** no official Uber or Uber Eats MCP server was found. Community servers either wrap the
  web app with a session (fragile, a terms-of-service risk) or are proofs of concept. A third-party
  blog says Uber and Uber Eats are coming to ChatGPT through MCP **[unverified]**.
- **Path:** the email receipt (A) plus NL (B) for the live part, folded into one short-lived chat
  per order, like Tracking's food deliveries.

### DoorDash

The same shape as Uber Eats: order and receipt emails, with live status and Dasher chat in the app.

- **API:** the DoorDash Drive API is for merchants that send deliveries.
- **ChatGPT app:** DoorDash launched a **grocery app inside ChatGPT** in December 2025. The user
  signs in, builds a list, and checks out in DoorDash.
- **MCP:** the evidence conflicts, and both claims are **[unverified]**:
  - a directory lists a hosted consumer MCP endpoint (`openapi.doordash.com/mcp/consumer`,
    Streamable HTTP, OAuth);
  - another page calls DoorDash's MCP a private beta for corporate ordering, not open to consumer
    products.
- **Path:** email (A) plus NL (B). Revisit the MCP endpoint if DoorDash documents it publicly.

### Shorter notes

- **Costco, Best Buy, Target, Canadian Tire, IKEA:** no consumer APIs; Best Buy's public API is a
  product and store catalogue, US only. Their order, pickup and delivery emails are the path: add
  sender domains and stage phrases ("ready for pickup", "your delivery window") to Tracking. Costco
  warehouse receipts are only in the Costco app, so NL or nothing.
- **AliExpress, Temu, Shein:** no consumer APIs; AliExpress's Open Platform serves sellers,
  affiliates and dropshippers **[unverified]**. Their emails carry long-haul numbers (Cainiao,
  Yanwen and similar) that Tracking's carrier patterns don't cover yet, so add those patterns and
  let Ship24 resolve them. Their app notifications are mostly promotions, so NL needs a strict
  filter.
- **Craigslist:** replies travel through Craigslist's anonymising email relay, so the whole
  conversation is already email. Classify it as a marketplace thread **[unverified relay
  domains]**.
- **Vinted, Poshmark:** no public APIs (Vinted Pro Integrations is for business sellers). Email and
  NL only, and only if Matus uses them.
- **SkipTheDishes:** Canadian food delivery: email receipts and NL, like Uber Eats.
- **PayPal:**
  - Receipt emails name the merchant and items ("Receipt for your payment to …"), which is enough.
  - The Transaction Search API reads only the account that owns the REST app, which the user
    creates in PayPal's developer dashboard. Whether a personal (not business) account can use it
    is **[unverified]**.
  - PayPal's official MCP server (local `@paypal/mcp`, or remote at `mcp.paypal.com`) is
    merchant-oriented: invoices, orders, disputes, subscriptions.
- **Klarna, Route:** no consumer APIs. Klarna's MCP servers are third-party wrappers of its
  merchant Payments API. Emails cover purchases and payment reminders.
- **Google Purchases page** (`myaccount.google.com/purchases`): Google's own list built from Gmail
  receipts, visible only to the user, with no API. The Data Portability API's `my_orders` covers
  only Order and Reserve with Google, and needs a Google OAuth client, which `most` removed.
- **Price tracking:**
  - Keepa's API starts at €49 a month for 20 tokens a minute, with no free tier; camelcamelcamel has
    no API.
  - Both send **price-drop alert emails** **[unverified exact formats]**, which Tracking-style rules
    can turn into a "Price watch" chat per product.
  - Keepa's API could later follow Ship24's "own key, own budget" model, if ever wanted.
- **Email-receipt mining services** (Slice-style receipt aggregators that read the inbox): they
  send the user's mail to a server, which `most` exists to avoid. Local rules are the path.

### Recommendation: a phased plan

**What the Shopping group shows** (a proposal for views.md, not a decision):

- **Orders:** one chat per order (store, order number, items, total). It holds its parcels'
  Tracking updates, its receipt, and its return and refund. Food and grocery orders are orders with
  a short life, archived soon after delivery as Tracking does now.
- **Deliveries:** Tracking's active parcel chats, as today. A parcel belongs to its order when the
  order numbers match; parcels with no order (gifts, carrier-only texts) stay alone.
- **Returns:** orders with an open return: the return-by date, the drop-off deadline with the QR
  code link, and "refund pending" until "Refund issued". A reminder comes before the drop-off
  deadline, like Tracking's check-in reminders.
- **Marketplace:** Facebook Marketplace threads, plus Kijiji, Craigslist, eBay, Etsy and Amazon
  seller conversations. Each is a standalone thread per listing or order and person, never merged
  into People, as views.md already rules for Marketplace.
- **Later:** Subscribe & Save and other recurring orders, and price watches.

**How it relates to Tracking:**

- Tracking stays the engine: one native source, with the same detection pipeline, authentication
  gate, store and live-update budget.
- Shopping is a sidebar grouping of Tracking's delivery and order chats plus Marketplace threads.
  Flights, trips and other bookings stay where they are.
- The order becomes a new finding kind above the parcel. tracking.md would gain "Orders", "Returns"
  and "Store messages" sections when Matus decides to build this.

**Phase A: email and texts, now (M in total, S per store family).** Zero ban risk, no new
permission, and no extra battery, since scans already run on each new email.

1. **Order as a unit:** an order confirmation becomes an order chat, and parcels with the same
   order number join it. Totals and items come from markup or the store's template.
2. **Returns and refunds:** "return started", "drop off by <date>", "return received", "refund
   issued" and "refund of $X", for Amazon, Walmart, Best Buy, Costco, eBay, Etsy and Shopify's
   template.
3. **More stores:** sender domains and phrases for Costco, Best Buy, Canadian Tire, IKEA, Target,
   eBay, Etsy, AliExpress, Temu, Shein, Shopify's template, Instacart, Uber Eats, DoorDash,
   SkipTheDishes and PayPal receipts, plus Cainiao-style tracking patterns.
4. **Store and marketplace messages:** Amazon seller messages, eBay member messages, Etsy shop
   messages, Kijiji replies and Craigslist relays become Marketplace threads.
5. **Subscribe & Save reminders and price-drop alerts,** if Matus wants them.

Why first: almost every fact a store knows about an order is emailed. The rules engine, store,
backfill and lookback already exist, and none of it needs an account, key or approval.

**Phase B: store app notifications (M).**

- Build the planned NotificationListener adapter (section 4, P3) with a shopping classifier first,
  for Amazon, Walmart, Instacart, Uber Eats, DoorDash, Skip, Kijiji and the others.
- It brings what email lacks: live "out for delivery" and courier ETAs, Instacart shopper chat and
  substitutions, Dasher and courier messages, and Kijiji messages before their email.
- Each notification attaches to the matching order chat, or is dropped as a promotion.
- Android pushes them, so there is no polling cost.
- Limits:
  - no history;
  - Android 15 hides OTP content from listeners;
  - a sideloaded `most` needs "Allow restricted settings" before it can get notification access.

**Phase C: official APIs with the user's own app, only with Matus's go-ahead (M each).**

- **eBay's** buyer APIs (purchases, returns and cases, member messages), with his own keyset and
  the account-deletion opt-out. Only if he uses eBay enough.
- Not Etsy (no buyer API), not PayPal (receipt emails are enough), and not Keepa (paid).

**Phase D: data-export import (S).** Import Amazon's `Retail.OrderHistory` CSV and returns files
through `sources/fileimport`, to backfill past orders for search ("when did I buy the vacuum
hose?"). One manual import, no risk.

**Not recommended:** cookie-session scraping of Amazon, Walmart, Costco, Kijiji or the food apps.

- Each breaks the store's terms.
- Each invites bot checks on the user's real account; Amazon is suing an AI agent maker over
  exactly this.
- Each breaks with every page redesign.
- Each adds little over email plus notifications.

**MCP servers:** today none reads a shopper's order history except Shopify's per-store Customer
Accounts MCP, and a consumer app can't register with it. Revisit Instacart's and DoorDash's servers
if they are publicly documented with OAuth for native clients (section 11).

## 11. MCP servers as an integration path (researched 2026-11-24)

The Model Context Protocol (MCP) lets AI assistants call a service's **tools** (JSON-in, JSON-out
functions) over a local stdio process or a remote Streamable HTTP endpoint. Since 2025 many
companies publish official servers, sometimes where they have no public API. `most` could be an
**MCP client without an LLM**: it would list a server's tools and call them directly as a
structured API, the way `sources/github` calls REST.

**How it would fit `most`:**

- **As a source:** a native `Source` in the Go core, like GitHub's, built on the official Go SDK
  (`github.com/modelcontextprotocol/go-sdk`). It would poll tools such as "list orders" under the
  wake policy.
- **Remote servers only:** a local stdio server is a Node or Python process that `most` can't run
  on Android.
- **No server needed:** the phone talks straight to the vendor's endpoint, and no model and no
  third party sees the data. Privacy is the same as calling the vendor's API.
- **Auth:** the MCP authorization spec (2025-11-25) uses OAuth 2.1 with PKCE. A client with no prior
  relationship to the server registers in one of two ways:
  - **Client ID Metadata Documents** (CIMD), now preferred: the client's `client_id` is an HTTPS
    URL serving a JSON metadata file. That needs a static file at a stable HTTPS URL, a small hosted
    resource. It would be a project file, not something created in Matus's name, and needs his
    decision.
  - **Dynamic Client Registration** (DCR), kept for compatibility. WorkOS says the 2026-07-28 spec
    deprecates it **[unverified]**. DCR needs nothing hosted.

  Many servers instead accept only allow-listed clients (ChatGPT, Claude, Cursor), which shuts
  `most` out.

**Pros:**

- Official and sanctioned: the vendor built it for automated access, so the ban risk is far lower
  than with a cookie session.
- OAuth with the user's own account, often without a developer account or app registration.
- Self-describing tools, which often reach data that has no public API.

**Cons:**

- **Built for agents, not programs.** Tool names, arguments and especially outputs (often prose or
  Markdown for a model to read) change without versioning. That is as fragile as scraping, only
  without the ban risk.
- **Mostly write-oriented commerce.** The shopping servers found build carts and check out
  (Instacart, DoorDash, Shopify's catalogue and checkout). Order history is rare.
- **Access gates:** partner betas, allow-listed clients, or terms that limit use to AI assistants
  **[unverified per server]**.
- **No push.** MCP has resource subscriptions, but remote vendor servers rarely offer them, so it
  means polling, with the battery cost of any poll.
- **Young and moving fast:** directories disagree on endpoints, for example Atlassian's `/v2/mcp`
  against `/rest/mcp/sse`, and Linear's `/sse` against `/mcp`.

**Networks `most` has or catalogues that also have official MCP servers.** The table draws on vendor
docs and directories; endpoints are **[unverified]** unless noted.

| Network | Official MCP server | Auth | Worth it for `most`? |
|---|---|---|---|
| GitHub (built) | `github/github-mcp-server`, remote at `api.githubcopilot.com/mcp/` | PAT or OAuth | No: the REST source is stable and already built |
| Atlassian (researched) | Atlassian Remote MCP (`mcp.atlassian.com`): Jira, Confluence, Compass, Bitbucket, Loom **[unverified product list]** | OAuth; a site admin may need to allow it | Maybe: it may expose what Atlassian's REST API lacks (a notifications inbox). Check before building section 4's poller |
| Slack (built) | Slack's own MCP server (`mcp.slack.com`) **[unverified access terms]**; `@modelcontextprotocol/server-slack` is a reference server | Slack app OAuth, workspace approval **[unverified]** | No: the mautrix connector already covers Slack, without an app |
| Notion, Linear | remote (`mcp.notion.com/mcp`, `mcp.linear.app`) | OAuth | Only if Matus wants them as networks; MCP would then be the simplest path |
| Google | managed MCP servers for Google services announced **[unverified which ones, and whether Gmail is among them]** | Google OAuth | No: needs the Google OAuth client `most` removed |
| PayPal | `mcp.paypal.com`, local `@paypal/mcp` | OAuth or REST app credentials | No: merchant-oriented |
| Shopify | Storefront, Catalog, Cart and Checkout MCP, and the per-store Customer Accounts MCP | none (Storefront); per-store OAuth with PKCE | Not for now (section 10) |
| Instacart, DoorDash | official servers for cart building; DoorDash's consumer endpoint **[unverified]** | OAuth with the user's account **[unverified]** | Watch (section 10) |
| eBay, Etsy, Amazon | eBay: local, needs developer keys; Etsy: docs only; Amazon: Ads only | — | No |

**Verdict:** a generic MCP-client `Source` is cheap once one server is worth it (S–M with the Go
SDK). But no shopping server today reads a shopper's orders through a client `most` could register.
When a network has no API, check its MCP server first, and prefer it to any cookie session.

## 12. Sources

Project:

- [README.md](../README.md), [roadmap.md](../roadmap.md), [chat-networks.md](../chat-networks.md),
  [email.md](../email.md), [contacts.md](../contacts.md),
  [calendar-meetings.md](../calendar-meetings.md), [imessage.md](../imessage.md),
  [safety.md](../safety.md), [architecture.md](../architecture.md)
- [RESEARCH.md](RESEARCH.md), [beeper-chesly-features.md](beeper-chesly-features.md),
  [protocol-features.md](protocol-features.md), `deliverable/deps.lock`
- Code on main at 7ad56dd: `deliverable/core/networks/{whatsapp,telegram,messenger,gmessages,linkedin,slack,signal,discord,reddit}.go`
  and `networks/reddit/`, `deliverable/core/sources/{gmail,github,bitchat,devicecontacts,devicecalendar}`;
  [bitchat.md](../bitchat.md), [github.md](../github.md), [zoom.md](zoom.md)
- Code on main at 7f873f5, for build status: `deliverable/core/networks/*.go` (adding instagram, x,
  line, matrix, irc, xmpp, bonjour), `deliverable/core/sources/*` (adding outlook, calllog, arrivals,
  localsend, kdeconnect, tracking, fileimport), `deliverable/core/api`, and the app's
  `NetworkColours.kt` and `App.kt`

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
- Atlassian: https://developer.atlassian.com/cloud/jira/platform/rest/v3/ ·
  https://confluence.atlassian.com/jirakb/run-jql-search-query-using-jira-cloud-rest-api-1289424308.html ·
  https://developer.atlassian.com/cloud/jira/platform/rate-limiting ·
  https://community.developer.atlassian.com/t/2026-point-based-rate-limits/97828 ·
  https://developer.atlassian.com/cloud/confluence/cql-functions/ ·
  https://developer.atlassian.com/cloud/confluence/cql-fields ·
  https://developer.atlassian.com/cloud/confluence/rate-limiting ·
  https://developer.atlassian.com/cloud/bitbucket/rest/api-group-pullrequests ·
  https://jira.atlassian.com/browse/BCLOUD-21950 ·
  https://www.atlassian.com/blog/bitbucket/bitbucket-cloud-transitions-to-api-tokens-enhancing-security-with-app-password-deprecation ·
  https://community.atlassian.com/forums/Bitbucket-articles/Deprecation-notice-Bitbucket-Cloud-app-password-brownout/bc-p/3253208 ·
  https://support.atlassian.com/atlassian-account/docs/manage-api-tokens-for-your-atlassian-account/ ·
  https://support.atlassian.com/confluence/kb/scoped-api-tokens-in-confluence-cloud/ ·
  https://community.developer.atlassian.com/t/is-there-an-api-for-the-notifications-within-jira/37659 ·
  https://developer.atlassian.com/cloud/trello/guides/rest-api/rate-limits/ ·
  https://support.atlassian.com/trello/docs/api-rate-limits/ ·
  https://www.atlassian.com/licensing/data-center-end-of-life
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

Shopping (section 10), read 2026-11-24:

- Project: [tracking.md](../tracking.md), [chat-networks.md](../chat-networks.md#facebook-marketplace),
  [views.md](../views.md#marketplace-threads), [battery.md](../battery.md#polls),
  [safety.md](../safety.md), [directory.md](../directory.md)
- Amazon SP-API (seller-only, restricted buyer data): https://developer-docs.amazon.com/sp-api/docs/orders-api ·
  https://developer-docs.amazon.com/sp-api/docs/access-orders-pii ·
  https://developer-docs.amazon.com/sp-api/docs/get-all-amazon-business-orders
- Amazon "Request your data" and the retired order reports:
  https://digprjsurvey.amazon.com/csad/help/node/TP1zlemejtTn6pwYKS ·
  https://tinyapps.org/blog/202303250700_amazon_order_history_reports.html ·
  https://takeoutday.org/guides/how-to-download-amazon-data · https://tiller.com/?p=137473
- Amazon Conditions of Use (no robots or data mining):
  https://digprjsurvey.amazon.com/csad/help/node/GLSBYFE9MGKKQXXM ·
  https://conductatlas.com/platform/amazon/amazon-conditions-of-use/provision/CA-P-018441/prohibition-on-data-mining-and-scraping-tools/
- Amazon v. Perplexity (Comet): https://www.bloomberg.com/news/articles/2025-11-04/amazon-demands-perplexity-stop-ai-agent-from-making-purchases ·
  https://www.retaildive.com/news/amazon-sues-perplexity-ai-shopping-agents/804871/
- Amazon Buyer-Seller Messaging: https://sellercentral.amazon.com/gp/help/external/200389080 ·
  https://digprjsurvey.amazon.com/csad/help/node/G3JQ9V9LQ8FFMR7W
- eBay: https://developer.ebay.com/develop/api/buy/traditional_buy_order_management_apis ·
  https://developer.ebay.com/develop/get-started/api-deprecation-status ·
  https://developer.ebay.com/Devzone/post-order/post-order_v2_return_search__get.html ·
  https://developer.ebay.com/api-docs/commerce/message/resources/conversation/methods/getConversations ·
  https://www.developer.ebay.com/marketplace-account-deletion ·
  https://developer.ebay.com/api-docs/buy/order/overview.html (Buy Order API: limited release) ·
  https://github.com/eBay/npm-public-api-mcp
- Etsy: https://developer.etsy.com/documentation/essentials/authentication ·
  https://developer.etsy.com/documentation · https://help.etsy.com/hc/en-in/articles/360025870013-What-is-Etsy-s-API ·
  https://github.com/etsy/open-api/discussions/1663
- Kijiji: https://help.kijiji.ca/basics/sending-receiving-messages ·
  https://decisions.ct-tc.gc.ca/ct-tc/cdo/en/463028/1/document.do (terms quoted on automated access)
- Shopify and Shop: https://help.shop.app/shop/delivery-tracking/auto-track-orders ·
  https://shopify.dev/docs/apps/build/storefront-mcp/servers/customer-account ·
  https://shopify.dev/docs/apps/build/customer-accounts-mcp ·
  https://shopify.dev/docs/apps/build/storefront-mcp/servers/storefront ·
  https://community.shopify.dev/t/customer-accounts-mcp-server-authentication-failed-with-error-the-client-credentials-provided-are-invalid-or-missing/24496
- Instacart: https://docs.instacart.com/developer_platform_api · https://docs.instacart.com/mcp_servers/ ·
  https://company.instacart.com/pressreleases/instacart-app-launches-in-openai-chatgpt ·
  https://openai.com/index/instacart-partnership
- Uber Eats: https://developer.uber.com/docs/eats/guides/going-live ·
  https://developer.uber.com/docs/eats/introduction ·
  https://glama.ai/mcp/servers/ericzakariasson/uber-eats-mcp-server ·
  https://agnost.ai/blog/uber-mcp-server-rides-food-delivery-claude (third-party, ChatGPT plans)
- DoorDash: https://about.doordash.com/en-us/news/openai ·
  https://mcpservers.org/remote-mcp-servers/doordash ·
  https://mcpservers.org/servers/cotlet-dev-integrations-doordash-api-mcp-server ·
  https://www.merge.dev/connectors/doordash
- Best Buy: https://developer.bestbuy.com/apis
- Vinted, Poshmark: https://vinted.co.uk/pro/integrations · https://providers.apievangelist.com/providers/poshmark/
- PayPal: https://developer.paypal.com/docs/integration/direct/transaction-search/ ·
  https://developer.paypal.com/tools/mcp-server/ · https://github.com/paypal/paypal-mcp-server
- Klarna (third-party MCP only): https://composio.dev/toolkits/klarna · https://glama.ai/mcp/servers/integrations/klarna
- Google Purchases: https://support.google.com/accounts/answer/7673989 ·
  https://developers.google.com/data-portability/schema-reference/my_orders
- Keepa and camelcamelcamel: https://revenuegeeks.com/software/keepa/api ·
  https://revenuegeeks.com/software/camelcamelcamel
- Amazon Ads MCP, Walmart and other store MCPs: https://e-tailize.com/blog/best-ecommerce-mcp-servers/ ·
  https://e-tailize.com/blog/mcp-server-for-marketplaces/
- Android NotificationListener limits: https://androidauthority.com/android-15-sensitive-notifications-3416414 ·
  https://bugs.kde.org/show_bug.cgi?id=495146 ·
  https://androidauthority.com/android-15-restricted-settings-sideloading-3481098

MCP (section 11), read 2026-11-24:

- Authorization spec and client registration: https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization ·
  https://auth0.com/blog/mcp-november-2025-specification-update/ ·
  https://workos.com/blog/mcp-client-registration-cimd-vs-dcr ·
  https://aaronparecki.com/2025/10/08/4/cimd
- Go SDK: https://github.com/modelcontextprotocol/go-sdk
- Vendor servers: https://github.com/github/github-mcp-server ·
  https://hub.docker.com/mcp/server/atlassian-remote/overview ·
  https://www.augmentcode.com/workflows/mcp (Atlassian, Linear, Notion and Slack endpoints, which
  disagree between directories)
