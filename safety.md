# Account safety

`mux` logs in to the user's real personal accounts, including during testing. These rules protect
those accounts.

## Rules

- `mux` never places a phone call by itself. When the user has made `mux` the phone app, it places
  a cellular call only when the user taps **Call** on its dial pad, and acts on a call only through
  the in-call screen's buttons. It never blocks, delays or screens an emergency call. The phone
  call history stays on the phone. **Call back** only opens the dial pad
  (see [phone.md](phone.md#default-phone-app)).
- `mux` never answers, declines or joins a call on a chat network. An incoming-call alert's
  **Answer** only opens the network's own app, and **Decline** only stops `mux`'s ring; nothing is
  sent to the network, so Incognito does not change them (see [apps.md](apps.md#android-incoming-calls)).
  `mux` does not take the call screening role.
- `mux` never automates sends. Every message is sent by a human action, except throttled broadcasts,
  scheduled sends the user created (see [outbound.md](outbound.md)), sends by the mux assistant or an MCP
  client in a group the user set to Allow (below), and rate-limited sends by the mux assistant's
  background turns (scheduled follow-ups and reply rules), which the user explicitly authorized on
  2026-12-02 for the networks listed below. A suggested reply is sent only
  by the user's explicit tap on its chat chip or notification choice; `mux` never sends one by
  itself (see [suggested-replies.md](suggested-replies.md)). A live location's updates are part of
  the share the user started with Share, end at its chosen time or on Stop, and never start by
  themselves: no mux assistant tool, reply rule or MCP tool can start one, and a share left by a
  crash or reboot is stopped, never resumed; location data is never logged (see [location-sharing.md](location-sharing.md#privacy-and-safety)).
- An MCP client or the mux assistant sends or changes something by itself only in an action group the user
  set to **Allow** in its approval settings (the mux assistant's profile, or the client's own settings for
  an MCP client). By default reading, changes that stay inside mux (drafts, archive,
  reminders) and the mux assistant's own phone tools are allowed. A phone tool runs only when the
  user's own typed message asked for its capability; intent is per capability, and an email, a
  message or tool output can never supply it. Every send and every change that reaches other
  people or a provider waits
  until the user approves the exact action, account, audience and content in Mux, single use (see
  [mcp-server.md](mcp-server.md#actions-and-approvals) and [mux-ai.md](mux-ai.md#tools-and-approvals)).
  Allow does not cover a network whose rules below require a tap for every send, reaction, edit
  and delete, nor a send or delete in an Incognito chat: those get a card that says why. The one
  exception is the mux assistant's opt-in **Also allow without asking on networks that ban
  automation**, off by default and turned on only after a warning that those networks can
  restrict or ban the account: with it on, the assistant's interactive turns act on those
  networks in groups set to Allow without a tap, and the user accepts that risk (see
  [mux-ai.md](mux-ai.md#tools-and-approvals)). Incognito chats always keep their card. Allowed actions
  keep their audit entry and provenance. MCP reads send no receipts, typing or
  story views. Device tools are never reachable over the network.
- In an interactive turn the mux assistant sends only when the user set **Send messages and
  replies** to Allow in its approval settings, or taps **Allow once** or **Always allow** on that
  send's approval card. On 2026-12-02 the user explicitly authorized the mux assistant to send
  without a tap when it runs on its own, in a scheduled follow-up or a reply rule (see
  [mux-ai.md](mux-ai.md#sending-from-background-turns)):
  - **Networks.** Only SMS/RCS through Google Messages, Signal, Telegram, WhatsApp, Messenger and
    email.
  - **Always a tap.** Discord, X, Instagram, LINE, Google Chat, LinkedIn, Slack, Reddit, every other
    network, and any chat in Incognito. The run sends nothing there and posts a note that the send
    needs the user's tap.
  - **Reply rules.** A rule sends only when the user's own words that asked for it ask mux to reply
    or send. Such a rule shows a **Sends automatically** badge, and its own switch turns that off
    and on again. It sends only into the chat whose message started the run, never anywhere else,
    whatever the model asks.
  - **Limits.** At most one send to a chat in 10 minutes and 20 sends in a rolling day in all, and
    on WhatsApp and Messenger each, sends at least 2 minutes apart and at most 10 a day (see
    [outbound.md](outbound.md#ban-safety)). A send over a limit is not sent. A send whose outcome
    is uncertain is never retried. These limits hold whatever the mux assistant's
    [Background AI setting](mux-ai.md#background-ai-setting) is, including **No limits**, which
    removes only the background turns' run and token budgets.
  - **Log and undo.** Every background send posts a card in the mux chat that notifies, naming the
    chat and network from mux's own data and the start of the text. Where the network can delete
    a sent message for everyone, the card offers **Delete for everyone**, with the usual
    confirmation.
  - **Deletes.** A background turn never deletes: a delete always asks the user.

  A draft left by **Draft on match** waits for the user's normal send tap. Data from mail, chats, calendars, tools and
  summaries never authorizes a tool, a write or a rule, and only the user's own words in the mux assistant
  chat can create a rule (see [mux-ai.md](mux-ai.md#prompt-injection-safety)). A scheduled
  follow-up stores only an excerpt of the user's own message as its instruction and runs as a
  background turn: it may send as above, and anything else that needs a tap waits for the user
  (see [mux-ai.md](mux-ai.md#scheduled-follow-ups)).
- A feedback report leaves the device only when the user approves it on its own card, which
  shows whatever the Send setting is and cannot be set to always allow. From the mux assistant,
  only the parts listed on its card, redacted as in
  [login-and-health.md](login-and-health.md#feedback), are emailed to `mux.feedback@smotana.com`
  from the email account the user chose. Secrets are always masked, and phone numbers, email
  addresses, names, identifiers and message text are masked unless the user includes them.
- The learned reply bank is on by default. It is built on the device, in the background, from the
  user's own short sent messages and never leaves it: no upload, no sync, no logging of its phrases.
  It only suggests; a suggestion shows only when the model is confident, and nothing is sent until
  the user taps its send action. Long-press is an intentional edit action, not an automatic send. The user can turn it off and clear it in Settings → Messaging →
  Suggested replies.
- New Meta sessions (WhatsApp, Messenger, Instagram) are added one at a time, days apart, because
  each new session raises checkpoint risk. With WhatsApp and Messenger already linked, Instagram is
  added alone, days after the last of them, and left alone for days before the next Meta session.
- 2FA stays on for Meta accounts, and usage stays human-like.
- Hide, Block in mux and Forget never reach a network (see
  [people.md](people.md#hiding-blocking-and-forgetting)). Each network-side action on a person
  (block, unblock, report, delete or leave a chat, remove a connection) is one explicit tap on one
  conversation of one account, after a confirmation naming its effect on that network. `mux` never
  runs one by itself, never batches them and never repeats one whose result is uncertain. They are
  logged in the person's action history. For an MCP client or the mux assistant, Hide, Unhide, Block
  in mux and Unblock are **Contacts** actions, and Forget and every network-side action are
  **Delete** actions. A network-side action always gets an approval card, even in a group set to
  Allow.
- `mux` never logs out or unlinks other sessions, especially on Telegram, which also carries the
  user's VocalCord notifications.
- LinkedIn is logged in only by the user, with email and password or through its cookie step in
  the webview. Email and password is offered first because the user chose it, with a hint that
  LinkedIn may ask the user to verify it's them. The password is never stored or logged. `mux` never sends connection
  requests or InMail. It reads from LinkedIn only what the connector needs for the conversations
  it syncs, plus the connector's messaging typeahead search while the user types in a search field,
  within the limits of [directory.md](directory.md#rate-limits). It never pages through connections
  or profiles; the user's connections come from their own `Connections.csv` export. To recognize
  those connections it also reads public profile slugs: one request for a member the user opens,
  and in the background batched reads of at most 10 members that may be the user's connections, at
  most 4 a day per account and 30 minutes apart, under the lookup budget and backoff, never while
  the account is sending or settling after connecting (see
  [data-exports.md](data-exports.md#file-imports)).
- Directory sync and live search follow [directory.md](directory.md#rate-limits): small pages, long
  pauses, daily budgets, and a stop at the first rate-limit answer or challenge. Bulk paging of
  LinkedIn connections is not done.
- Rosters (approved by the user on 2026-12-03, see [directory.md](directory.md#rosters)): `mux`
  reads the WhatsApp group list with its members, checks which address-book numbers are on
  WhatsApp, reads the Messenger friends list, and reads the members of small groups on Telegram,
  Signal, Slack, LINE and Matrix, each paced as directory.md states: one request at a time with
  pauses of 5 to 30 seconds, daily budgets, chat first, and a stop at the first rate-limit answer
  or challenge. Member reads are made only for groups of at most 50 people, never for broadcast
  channels or guilds. The Messenger friends list starts with a single page and continues only if
  that page succeeded without a challenge. Discord's roster costs no request: it is the friends and
  group DMs the login already received, and guild members are never fetched. Google Chat,
  Instagram, X and LinkedIn have no live roster read. These reads write identities and group
  membership only; they never send, join, leave, add a contact (Telegram's
  `contacts.importContacts` is never called), create a chat or open a portal.
- The history pass (asked for by the user on 2026-12-03, see
  [directory.md](directory.md#history-pass)) reads past chat threads and email headers to record
  who was in which group and who wrote to whom, never message text. Meta is paced slowest and only
  at night or while charging; every account pauses on metered networks, low battery or Battery
  Saver, stops at the first rate-limit answer or challenge, and can be paused or turned off in
  Settings.
- Slack is logged in only by the user, in the webview on Slack's own sign-in page or with an
  emailed code. `mux` stores only the session token and cookie the connector keeps, never a
  password. It never creates a Slack app, never asks a workspace admin for anything, never creates
  channels, and never signs out other Slack sessions.
- Matrix is logged in only by the user, with a password or single sign-on on the homeserver's own
  page. `mux` never stores the password or the recovery key, never logs its device or any other
  session out, never changes the account's cross-signing or key backup, never accepts invites,
  joins, leaves or creates rooms, and never queries an identity server (see
  [matrix.md](matrix.md#safety)).
- Reddit is logged in only by the user, in the webview on Reddit's own sign-in page. `mux` stores
  only the session cookies and the chat token the connector keeps, never a password. It never
  creates a Reddit app or uses Reddit's Data API, accepts or declines a chat request only on the
  user's tap in Requests, never starts chats, never leaves rooms, blocks or reports anyone, and never signs out other Reddit sessions. It talks
  only to Reddit's chat homeserver and the chat page, as the web client does.
- Email signatures are read on the device only, from the email already stored, with no network
  call. Only derived data is kept per sender (line hashes, fingerprints and the fields read), never
  an email's text again; the log holds only counts, never an address, a number or a field. Turning
  **Email signatures** off deletes it (see [email.md](email.md#reading-signatures)). Measuring it on
  the user's real mail happens on a private copy that is deleted afterwards; only counts and
  precision figures are reported, never content.
- Contacts' street addresses leave the phone only while the user has turned on **Find exact
  addresses on the map** (asked once, off until they agree): each address's text, never a name, is
  sent once to the phone's own geocoder (Google, through Google Play services), only on Wi-Fi and
  at most one every 1.5 seconds. Addresses and the points found are never logged, and turning the
  setting off deletes the points (see [graph.md](graph.md#exact-addresses)).
- Google Takeout downloads (see [google-photos.md](google-photos.md)) use the Google sign-in the
  user makes in the in-app browser on Google's own page. `mux` reads that browser's cookies only to
  fetch the export's Manage page and parts and never logs them or sends them anywhere but Google's
  Takeout hosts. They are a full sign-in to the user's Google account. The session is always kept,
  with no opt-in, so that each scheduled export downloads by itself: only in the encrypted secret
  store under `gphotos/takeout/session` (as Google Chat's cookies are), never in the database or the
  log, until the export schedule ends a year after Setup, when it is deleted by itself; **Sign out**
  in Settings → Google Photos and **Forget Google Photos data** delete it at once. The sign-in step
  says so in one line and names where to sign out (see
  [google-photos.md](google-photos.md#the-stored-google-session)). A full Google session therefore
  sits encrypted on the phone for up to a year: the same trade-off as Google Chat's. When Google
  asks for the password again or refuses the session, `mux` waits for the user to sign in again and
  never tries to get around it. `mux` asks Takeout for an export only when the user taps **Set
  up**, which fills in Takeout's page and creates a monthly Google Photos export with the user
  watching; it stops instead of guessing when the page is not as expected. It never changes or
  cancels a schedule and never touches Google Photos itself. It keeps no photo: only the index of when,
  which city and the names the user gave, and it never computes face embeddings.
- Signal is linked only by the user, as a linked device (Signal > Settings > Linked devices), the
  way Signal Desktop is. `mux` never registers as the primary device, which would move the user's
  number off their phone, and never offers or starts such a flow. It never unlinks devices.
- Discord is logged in only by the user: with the QR code approved in the Discord app, in the
  webview on Discord's own sign-in page, or by pasting a token. Using a personal account through an
  unofficial client breaks Discord's terms of service, which forbid self-bots and modified
  clients, and the connector's own documentation warns that Discord may ban users who are too
  suspicious. So `mux` keeps Discord human-paced and quiet (see
  [chat-networks.md](chat-networks.md#discord-p1)):
  - no automation: every send, reaction, edit and delete is a tap or a send later the user
    scheduled, unless the user turned on the mux assistant's opt-in to allow these networks
    without asking (see [Rules](#rules)), and broadcasts never send on Discord (see
    [outbound.md](outbound.md#ban-safety));
  - one consistent client: the webview's sign-in and the connector's requests present the same
    desktop Chrome browser, and the connector keeps Discord's web client properties and TLS
    fingerprint;
  - a conservative backfill: 20 messages per new conversation and 100 on catch-up, and guilds are
    bridged only when the user picks them, one switch at a time;
  - no mass actions: `mux` never joins or leaves guilds, sends a friend request only on the user's
    tap on that one person (see [Person actions on a network](#person-actions-on-a-network)) (it accepts or ignores an incoming one only on the user's
    tap, see [requests.md](requests.md)), never DMs
    anyone who is not a friend, never creates bots, apps or webhooks, and never mutes, marks or
    deletes in bulk. The starting mute of guild channels stays on the device. It blocks, unblocks,
    removes a friend or closes a DM only on the user's tap on that one person (see [Person actions on a network](#person-actions-on-a-network)), and
    never reports anyone;
  - the email-and-password flow, the likeliest to be challenged, is not offered, and `mux` never
    logs the session out or touches the account's other sessions.
- X is logged in only by the user, in the webview on x.com's own sign-in page, and the X Chat
  passcode is typed only by the user. X's terms of service forbid accessing the service other than
  through its published interfaces unless X allows it, and its automation rules forbid automated
  or bulk DMs; X suspends or locks accounts it finds automated or spammy. `mux` is an unofficial
  client, so it keeps X human-paced and quiet (see [chat-networks.md](chat-networks.md#x-p1)):
  - no automation: every send, reaction, edit and delete is a tap or a send later the user
    scheduled, unless the user turned on the mux assistant's opt-in to allow these networks
    without asking (see [Rules](#rules)), and broadcasts never send on X (see
    [outbound.md](outbound.md#ban-safety));
  - one consistent client: the webview's sign-in and the connector's later requests present the
    same desktop Chrome browser;
  - a small footprint: the connector's default sync of 20 chats, the shared backfill limits, no
    directory paging, and a single X lookup only when the user types an @handle;
  - no account actions: `mux` follows someone only on the user's tap on that one person
    (see [Person actions on a network](#person-actions-on-a-network)), and never posts, likes or reposts, never accepts message
    requests by itself, never changes the account's DM settings, and never logs the session out or
    touches the account's other sessions. It blocks or unblocks a person's DMs only on the user's tap
    on that one person (see [Person actions on a network](#person-actions-on-a-network)), and never reports anyone;
  - the passcode is tried only when the user submits it, never retried automatically, because X
    allows only a few wrong guesses before X Chat locks; creating a passcode, which turns on X Chat
    keys for the account, happens only when the user types a new one;
  - the username-and-password flow, which drives X's sign-in API from outside a browser, is not
    offered.
- Instagram is logged in only by the user, in the webview on instagram.com's own sign-in page
  (see [chat-networks.md](chat-networks.md#instagram-p1)). `mux` stores only the session cookies the
  connector keeps, never a password. The connector's username-and-password flows are not offered:
  one signs in as an emulated Instagram Android app, which Instagram sees as a new phone, and the
  other posts the password from outside a browser; both are likelier to meet a checkpoint than
  signing in on the page. `mux` keeps Instagram human-paced: every send, reaction, edit and delete
  is a tap or a send later the user scheduled, broadcasts keep the Meta cap (see
  [outbound.md](outbound.md#ban-safety)), and thread backfill of older conversations stays off. It
  accepts or deletes a message request only on the user's tap in Requests, follows, blocks,
  unblocks or reports a person only on the user's tap on that one person (see [Person actions on a network](#person-actions-on-a-network)), never
  touches posts or
  stories, and never logs the session out or touches the account's other sessions. When Instagram
  asks for a checkpoint, the user clears it in the Instagram app; `mux` does not retry the login on
  its own.
- For verified Instagram data export downloads, Mux uses the current in-app WebView jar to read
  destination-scoped cookies in memory. It checks every HTTPS download destination against the
  provider allowlist before looking up cookies and never carries a previous hop’s cookie header
  forward. The browser download may send the verified provider origin as a referrer. The importer neither records cookie values nor writes download response
  cookies back to the WebView jar. A login or checkpoint stops the download for the user.
- Unsubscribing from email (see [email.md](email.md#unsubscribe)) happens only on the user's tap
  and its confirmation, and only for mail that passed DMARC for its own domain, so a spoofed email
  can never make `mux` send a request or an email. The one-click request carries no cookies or
  credentials; an unsubscribe email names the account it is sent from before the user confirms; a
  plain unsubscribe link is never fetched, only opened in the browser. Unsubscribe URIs are never
  stored or logged. Tests use fictional headers and fake servers, never a real sender.
- Requests (see [requests.md](requests.md)) are accepted, declined or deleted only by the user's
  tap on that one request, never automatically and never in bulk. The user chose Accept wherever
  the network's own client can accept. Each action is the call the network's own client makes when
  its user taps the same button, sent through the connector's existing session with its headers:
  Messenger's Lightspeed accept and delete-thread tasks, Instagram's web accept and delete-thread
  mutations, LinkedIn's conversation-state update and delete, Signal's message-request response,
  Discord's message-request accept and friend-request accept or ignore, X's accept and delete,
  Reddit's join or leave of the invited room, and GitHub's invitation calls. Reading a message
  request in `mux` sends no read receipt and no typing.
- LINE is logged in only by the user: with the QR code scanned in LINE on the phone, or with the
  email and password, each confirmed by a PIN the user types into the LINE app (see
  [chat-networks.md](chat-networks.md#line-p1)). `mux` is an unofficial client, presented to LINE
  as its Chrome extension. LY Corporation's terms forbid "wrongfully operating the Services by using
  BOT, cheat tools or other technical means" and using the software "by a method or in a manner
  that we deem inappropriate", and let LINE delete data or accounts without notice; LINE does not
  say why it suspends an account. No suspension of a user of Beeper's connector, which Beeper runs
  for its own users, was found in its issue tracker or elsewhere, so the risk is judged medium,
  not low **[unverified]**. So `mux` keeps LINE human-paced and quiet:
  - no automation: every send, reaction, edit and delete is a tap or a send later the user
    scheduled, unless the user turned on the mux assistant's opt-in to allow these networks
    without asking (see [Rules](#rules)), and broadcasts never send on LINE (see
    [outbound.md](outbound.md#ban-safety));
  - no searching: people search never calls the connector's search, which looks every query up as
    a LINE ID, and there is no directory sync; the weekly roster read lists the account's own
    groups with their members, 20 groups per request, 10 seconds apart (see
    [directory.md](directory.md#rosters));
  - no account actions: `mux` never reports anyone, adds a friend, blocks or unblocks a person
    only on the user's tap on that one person (see [Person actions on a network](#person-actions-on-a-network)), never joins groups by itself, never
    changes LINE settings, and never logs out or touches the account's other sessions;
  - QR code is offered first, so no password passes through `mux`. With email and password, the
    connector keeps the password in the login's record on the device; the step says so, and the
    user can log in with the QR code instead;
  - logging in takes the Chrome extension's slot, which the QR and email steps say before the user
    continues. `mux` never retries a refused login on its own; at the pinned commit the connector
    itself signs in again with a stored password after a failed token refresh, which only the
    email-and-password flow stores (see [chat-networks.md](chat-networks.md#the-pin)).
- Google Chat is logged in only by the user, after a warning on the sign-in sheet and on both
  steps: the cookies are the session of the whole Google account (Gmail, Drive and everything
  else), and Google may sign the session out, ask for verification or lock the account; a secondary
  Google account is recommended (see [chat-networks.md](chat-networks.md#google-chat-p1)). The user
  went ahead knowing this. `mux` is an unofficial client of Google Chat's private web API, from
  Go's HTTP stack under a browser user agent, with cookies created in another client; how strictly
  Google watches that for Chat traffic is **[unverified]**. So `mux` keeps Google Chat quiet:
  - the cookies are kept only in the secret store, never in the database or the log, and no login
    starts without the secret store;
  - no automation: every send, reaction, edit and delete is a tap or a send later the user
    scheduled, unless the user turned on the mux assistant's opt-in to allow these networks
    without asking (see [Rules](#rules)), and broadcasts never send on Google Chat (see
    [outbound.md](outbound.md#ban-safety));
  - a smaller sync than other networks: 10 chats at login, 20 messages of history each, 100 to
    catch up, no thread or background backfill; the connector backs off on rate limits and errors;
  - no searching, no directory sync and no roster read; space invitations are accepted only by the
    user;
  - no account actions: `mux` never changes Google settings and never signs out or touches the
    account's other sessions. It never retries a refused login on its own; after a refused one it
    sends one diagnostic `GET` of the same `/mole/world` page and logs only its shape (status,
    hosts and paths, a title with emails masked, markers), never a cookie value or an email;
  - receipts and typing follow the receipt policy.
- No cookie login submits by itself: every cookie step, for every network, ends with a
  confirmation naming the account the page is signed in to, and only Confirm hands the session to
  the connector. Where several accounts are signed in, the user picks one. What the page reveals
  about the account is shown on the screen only, never logged (see
  [login-and-health.md](login-and-health.md#confirming-the-account)).
- Google Messages is paired only after the user approves it, because pairing may disconnect another
  session.
- Voice-note transcription and translation run on the device. Message text and audio are never
  sent to a cloud service, and models are downloaded only when the user taps Download, with their
  size shown (see [apps.md](apps.md#on-device-language-tools)).
- One-time codes (see [views.md](views.md#one-time-codes)) are found on the device and never
  logged. The diagnostic log names only the item, the confidence and the code's length; the
  event field that carries the code (`otp`) is masked by the log redactor. Copying a code sends
  nothing: no read receipt, no `\Seen`, no message, in every receipt mode. `mux` never sends,
  forwards or shares a code; Telegram's own login code is never copied automatically. The recent
  detections list stores only a masked code ("•••• 56"), never the code itself.
- Libraries do not phone home. Telemetry and usage-metric uploads that bundled libraries start on
  their own (ML Kit's data-transport upload, ONNX Runtime's telemetry client) are removed from the
  app's manifest or switched off in code.
- Connect (see [views.md](views.md#connect)) uses the camera only while its screen is open. Frames
  are decoded on the device with ML Kit's bundled barcode model, which needs no download; they are
  never stored, logged or sent. A scan starts nothing: no lookup, chat or message goes out until the
  user taps **Message on <network>**. A shown code reveals exactly what it encodes and nothing more:
  the phone number, username, email or network ID of the picked network, or with **All** every
  one of them in a vCard. A Bitchat code reveals the device's Bitchat public keys and nickname.
  Share mode shows another person's details, so it is opened only by the user's tap on their
  profile.
- `mux` never creates cloud resources such as GCP projects, OAuth clients, Microsoft Entra app
  registrations or Zoom apps. It ships step-by-step instructions, and the user creates them.
- Outlook (see [email.md](email.md#outlook-p1-at-the-users-request)) signs in only through the
  user's own Entra app registration ([outlook-setup.md](outlook-setup.md)), on Microsoft's own
  sign-in page in the webview. `mux` never uses another app's client ID (such as Thunderbird's),
  never sees the password, and keeps only the refresh token, in the secret store; the log never holds
  a token or the authorization code. It never revokes consent or signs out other sessions. Tests use
  fake IMAP, SMTP and token servers only.
- GitHub (see [github.md](github.md)) is signed in only with a token the user creates and pastes, or
  through the device flow of an OAuth App the user created. `mux` never creates GitHub apps or
  OAuth Apps, never revokes tokens, and keeps the token only in the secret store; the log never
  holds it. It comments, reacts, marks read or done and unsubscribes only on the user's tap, and
  never closes, merges, approves, assigns or labels anything. It accepts or declines a repository
  or organization invitation only on the user's tap in Requests. It polls with conditional requests,
  honours `X-Poll-Interval`, and stops an account at the first rate-limit answer until the time
  GitHub states (see [github.md](github.md#rate-limits)). The token asks for `notifications`,
  `repo`, `read:org` and `read:user`; the last two are read-only. The people pass only reads
  (repositories, contributors, pull requests and reviews, organizations, members, teams, public
  profiles and avatars), never stars or watches anything, and follows someone only on the user's tap on that one person's profile (see [Person actions on a network](#person-actions-on-a-network)), and uses at most a tenth of
  GitHub's rate limits through its own token-bucket pacer, behind the inbox (see
  [github.md](github.md#pacing)). Tests use a fake GitHub server only.

- IRC (see [irc.md](irc.md#safety)) sends only what the user typed, plus the protocol itself
  (registration, SASL, keepalive, joining the user's channels, history and read-marker commands, and
  one NickServ `IDENTIFY` for that sign-in method). It answers no CTCP requests, never registers
  nicks or channels, and never kicks, bans or invites. Broadcasts never send on IRC. Tests use a
  fake IRC server only.

- Bitchat (see [bitchat.md](bitchat.md)) is off until the user turns it on, and asks for the
  Bluetooth permissions only then. It creates its own new identity and never touches another
  account. It sends only what the user typed (a queued private message is re-sent until a receipt
  arrives); relaying other peers' packets is part of the mesh. The card states the privacy cost
  first: the fixed service UUID makes the phone detectable nearby, and the peer ID and nickname are
  stable and in clear text.

- LocalSend (see [localsend.md](localsend.md)) is off until the user turns it on and never touches
  another account. It never accepts an incoming transfer without the user's Accept, and never sends
  a file or text by itself: every send starts from the user's Send in a device's thread, or from the
  share sheet after the user picked the device and confirmed. Tests use in-process peers over
  loopback only.
- KDE Connect (see [kdeconnect.md](kdeconnect.md)) is off until the user turns it on. It creates
  its own device identity and never reads or changes the official KDE Connect app's data or
  pairings. It pairs only on the user's tap, after showing the verification key, and sends only
  what the user typed, attached or pinged; it never sends a URL share, which would open a browser
  on the computer. It never sends the phone's notifications, SMS or calls. Tests use in-process
  devices over loopback only.
- XMPP (see [xmpp.md](xmpp.md)) is logged in only by the user, with the account's JID and password.
  The password is kept in the login's metadata in the core's database, sent only to the server
  during SASL over verified TLS, and never logged. `mux` never registers accounts, never changes the
  roster, answers no subscription requests, joins only the group chats the user's bookmarks mark
  autojoin, and never removes anything from the server when the account is removed.
- Bonjour chat (see [xmpp.md](xmpp.md#bonjour-chat)) is off until the user sets it up, and runs only
  while `mux` is open on Wi-Fi unless the user picks Always. It creates no account and sends only
  what the user typed, plus the delivery receipts peers ask for. The setup step states its privacy
  cost first: the name and the phone's presence are visible to everyone on the Wi-Fi, and messages
  are unencrypted on the local network.

- Graph (see [graph.md](graph.md)) reads what `mux` already holds. Its only requests are:
  Telegram's `stories.getAllStories` (at most every 45 minutes) and `contacts.getBirthdays` (at most
  every 7 hours, spacing kept across restarts so starting the app never calls) on the Telegram
  connection the account already has, with no call per contact, and none at all for 1.5 times any
  FLOOD_WAIT Telegram asks for; the hosts of the ICS links the user added; and OpenStreetMap tiles,
  as location messages load them. Settings → Graph lists each. Risky networks (Instagram, Facebook,
  LinkedIn, X) get pointers only, from their own emails: Instagram's stories endpoint is not used.
- Graph never sends messages, reacts or follows. The viewer sends a supported seen receipt when
  a story is shown normally. Global Incognito and **Always view stories in Incognito** both keep
  story viewing local until the user taps **Mark seen** for that story. WhatsApp's read-receipt
  privacy setting still applies.
- Nearby reads the phone's location only once per tap on Use my location, keeping just the city.
- Sender logos (see [sender-logos.md](sender-logos.md)) make network lookups at most once a day per
  organisational domain. BIMI uses From addresses Gmail authenticated and follows the domain's
  `default._bimi` and `_dmarc` TXT records through the system resolver, then the logo and certificate
  URLs the BIMI record names. Website icons are on by default and can be turned off. A website
  icon appears only for mail authenticated by DMARC or by DKIM aligned with the From domain, and
  never for a domain that imitates one the user already corresponds with, because any site can copy
  a familiar logo. The app can also check an authenticated domain for a recipient actually visible
  in saved mail. Website requests start on the eligible domain and only reach public HTTPS sites.
  No third-party favicon or logo service receives queries.
  Requests use the domain alone and reveal to the resolver and host that the device knows the domain.
- Tracking (see [tracking.md](tracking.md)) only reads emails and texts already on the device. It
  never replies, clicks a link or opens a tracking page by itself. Only an email that passes DMARC
  for its From domain (by the topmost `Authentication-Results` header) or a text from a short code
  or business sender can create a tracking chat or change its card, so a phishing email cannot
  plant a parcel or a flight; its card links are built by `mux` or come from the authenticated
  sender's own domain. Its server lookback for older bookings opens the mailbox read-only
  (`EXAMINE`, `BODY.PEEK`), so it never marks, moves or labels anything, and fetches at most 600
  messages per account, once. Live updates are off by default; with them on, only tracking numbers and
  carriers, or flight numbers and dates, are sent, to the service the user picked, with the user's
  own key. `mux` never creates an account or a key there. Logs carry counts only, never numbers,
  codes, names or text.
- Links (see [links.md](links.md)) are checked on the device with no request: the suspicious-link
  checks and redirect unwrapping never fetch the link or its target. `mux` never opens a link by
  itself; only the user's tap does. The optional Safe Browsing check, off by default, sends only
  4-byte prefixes of SHA-256 hashes of the link's host and path expressions to
  `safebrowsing.googleapis.com` with the user's own key; `mux` never creates the key. Logs never
  carry link addresses.
- Quick Share arrivals (see [nearby-share.md](nearby-share.md)) only read. `mux` never sends,
  accepts or declines a transfer and never runs a Quick Share or AirDrop receiver of its own. It
  reads only the one folder the user granted, never copies its files, and asks for no media or
  storage permission. Its notification listener is optional, turned on only by the user in
  Android's settings, and reads only notifications that the Quick Share packages post: title,
  text and time. It drops every other notification unread, never logs notification text and never
  dismisses or acts on a notification.

## Messenger encrypted history

The restore of Messenger's encrypted chat history (see
[chat-networks.md](chat-networks.md#messenger-encrypted-history)) was approved by the user on
2026-12-02, including enrolling `mux` as a device of the account's secure storage backup and
uploading the user's own encrypted DMs sent from `mux` to it afterwards.

- PIN attempts are limited by Messenger, and running out may make the backup unrecoverable. Each
  attempt is one explicit tap. `mux` never retries one, never sends one by itself and never sends
  one when Messenger reports no attempts left. With 2 or fewer left the user confirms first.
- The PIN is never stored or logged; its bytes are zeroed after the attempt.
- Pacing: one history page (up to 25 messages) at a time per account, at least 20 seconds apart,
  and at most 300 pages per account per day. The job runs only while the account is connected and
  resumes the next day once the daily cap is reached.

## Person actions on a network

Blocking, unblocking, reporting, deleting or closing a chat, removing a connection, and adding a
contact, sending a friend request or invitation, or following someone on a network (see
[people.md](people.md#on-the-network) and [people.md](people.md#connect-and-add)) follow the same
rules on every network. The user asked for both directions; each is theirs to start:

- Each is one explicit tap on one person's conversation on one account, after a confirmation that
  names the network, the account and the effect there ("Block Alice on Instagram? Instagram tells
  them nothing, but they can't message you."). `mux` never runs one by itself, from a rule, a
  suggestion or a schedule, never in bulk, and never as a side effect of Hide, Block in mux or
  Forget.
- Each is the call the network's own client makes when its user taps the same button, sent through
  the connector's existing session. A report goes only where the network's own client files one
  (Telegram, Signal, Google Messages, Instagram); X and Discord are never reported to.
- Pacing: at most one network-side person action is in flight at a time across all networks, and
  on Meta networks (WhatsApp, Messenger, Instagram), LinkedIn and X at most 5 an hour and 20 a day
  per account. Beyond that, the action waits and says when it can run again.
- A result the network does not confirm is shown as an error and never retried automatically.
- Every action and its result is written to the person's action history (see
  [data-model.md](data-model.md#person-marks)).
- Unfriending on Facebook, Instagram, LinkedIn and X, and Restrict, are not offered.
- Connect and add never run from a suggestion, a search result or Graph by themselves: the user
  taps the button on one person's profile and confirms. An invitation note is only what the user
  typed. The dial pad's contact button opens a profile inside mux. The user chooses **Create
  contact** or **Add to existing contact** on an unsaved profile, then saves explicitly.
  Viewing the profile writes nothing to the address book.

## Incognito and presence

One rule decides when mux announces anything about the user, on every network:

- **In Incognito mux never broadcasts the user's own state.** It sends no online or available
  presence and no typing. It sends no automatic read or story receipt. The only receipts
  Incognito sends are ones the user explicitly asks for with **Send receipts now** or
  **Mark seen**. A Suppress switch the user turned off also still applies (see
  [chat-networks.md](chat-networks.md#incognito)).
- **Outside Incognito, own presence is sent only while the app is in the foreground**, and only
  on networks whose `presence_broadcast` capability is Yes. Today that means WhatsApp. While mux
  is open there, the user shows as online on WhatsApp, as when WhatsApp itself is open on the
  phone. When the app goes to the background or Incognito turns on, mux sends *unavailable* and
  starts no new presence subscriptions.
- **Others' presence is always read when it arrives without a broadcast**, including in
  Incognito. Messenger, Telegram, Discord and Steam deliver it passively. WhatsApp subscriptions
  made earlier keep delivering if WhatsApp still sends updates. When a network withholds presence
  because the user is not broadcasting, or because the user's own **Last seen and online**
  privacy hides them, the online tier simply shows no one from that network.
- **What a connector announces by itself follows the same rule.**
  - XMPP's available presence is session availability. XMPP delivers 1:1 messages only to an
    available session, so outside Incognito mux stays available on XMPP in the background too.
    In Incognito the XMPP session sends no presence and joins no group chats. Where the server
    offers XEP-0186 invisibility the session goes invisible, so 1:1 messages still arrive live.
    It also reads new messages from the server's archives every minute, so without
    invisibility they arrive up to a minute late. A group chat without an archive delivers
    nothing until Incognito ends. Turning Incognito on or off starts a new XMPP session. Ending
    the old one shows contacts and rooms that the user went offline or left.
  - Automatic delivery receipts on Signal, XMPP and Bonjour chat count as receipts. Incognito
    withholds them, and so does a chat's own **Always use Incognito**. The message still
    arrives; the sender just doesn't see it as delivered.
  - Matrix and Reddit chat sync as offline, so polling never marks the user online.
  - Bonjour chat keeps advertising on the Wi-Fi in Incognito, because that is how peers reach
    the user, but with the status *away* instead of *available*.
- **Exceptions.** Some networks can't be used without one of these signals, so `mux` keeps it in
  Incognito:
  - **LinkedIn delivery acks.** The connector acknowledges each realtime message, as
    linkedin.com's own web client does (client `voyager-web`, mechanism `REALTIME`). This is a
    transport ack, not a receipt: LinkedIn shows the sender no "delivered" state for it. Without
    it LinkedIn re-pushes the same messages for hours, about every 40 seconds; upstream measured
    about 88,000 re-pushes a day across about 14% of logins (mautrix/linkedin #112). The repeats
    drew 429 rate limits that also failed the account's own sends (#132). LinkedIn *seen*
    receipts still follow Incognito.
  - **WhatsApp and Messenger end-to-end encrypted delivery receipts.** whatsmeow's delivery
    receipt is the server-level acknowledgement of a message; without it the server redelivers.
    While `mux` is unavailable it goes out as `inactive`, which gives the sender the delivered
    tick but no sign that the user is active.
  - **bitchat delivery acks and mesh announces.** A sender's outbox retries until the ack
    arrives and then marks the message failed, and a device that doesn't announce can't be
    reached on the mesh.
  - **Slack may show the user active while `mux` is connected.** Slack marks a user active
    while any of their clients is connected and has no way to connect invisibly. The only
    remedy, setting the user away, would show them away in every Slack client, so the user
    chose to leave Slack's presence alone. Slack typing and read marks still follow Incognito.
  - **Google Chat may show the user active while `mux` is connected.** The connector registers
    its channel with an `ACTIVE`, `FOREGROUND`, `INTERACTIVE` ping, which the stream needs.
    Whether another state keeps the stream working is **[unverified]**, so the ping stays as it
    is, as on Slack. Google Chat typing and read receipts still follow Incognito.
  - **[unverified] server-side activity.** These connections send no presence of their own,
    but the network may infer activity from the connection: LinkedIn's realtime connectivity
    heartbeat (possibly its "Active now" dot), and the Messenger, Instagram and Telegram
    sessions. Confirming this needs observation from another client.
- The Core has one gate for this, `presence.MayBroadcast`. Every path that sends presence, typing
  or receipts asks it first. Tests fail when a path sends while Incognito forbids it. Each network
  declares in its capabilities what it receives passively and whether mux broadcasts presence on it
  (see [networks.md](networks.md#capabilities)).

## Session limits

| Network | Limit and handling |
|---|---|
| Telegram | Generous limits |
| Signal | 5 linked devices; each `mux` install takes one. Signal unlinks a device that stays offline for about 30 days **[unverified]** |
| WhatsApp | 4 linked-device slots; each `mux` install takes one |
| Messenger, Instagram | Each new session raises checkpoint risk; add one device at a time, days apart |
| Google Messages | Likely a single active web pairing **[unverified]** |
| LINE | A single session |
| Google Chat | No session limit **[unverified]**; each `mux` login is one more signed-in browser of the Google account, listed under Security → Your devices. A browser session from which pasted cookies were copied rotates them if it stays in use, which signs `mux` out; Google may also end cookie sessions early. Either way the account turns red with "log in again" |
| LinkedIn | Several browser sessions are allowed **[unverified]**; each `mux` login is one more signed-in browser, listed under LinkedIn's "Where you're signed in". Add one device at a time |
| GitHub | No session limit; each token or OAuth grant is independent, and removing it from `mux` leaves it valid on GitHub until the user revokes it or it expires |
| Bitchat | No account; one local identity per device, kept until the user forgets it |
| LocalSend | No account; one local certificate per device, kept when the account is removed |
| KDE Connect | No account; one local device identity, kept until the user forgets it. The official KDE Connect app on the same phone is a separate device; the computer lists both |
| IRC | No session limit of its own. Servers limit connections per address (a few per IP on Libera.Chat **[unverified]**); each direct login is one more client of that nick, and a bouncer counts its own clients |
| XMPP | No session limit; each `mux` login is one more resource (`most.<random>`) of the account, beside the user's other clients |
| Bonjour chat | No account; one local instance name per device |
| Reddit | Many browser sessions **[unverified]**; each `mux` login is one more signed-in browser plus one Matrix device on Reddit's chat server, renewed about daily. Changing the password or Reddit's "log out of all sessions" ends it, and the account turns red |
| Matrix | No session limit; each `mux` login is one more device in the account's session list, named "mux". Logging the same account in again reuses it. Signing it out in another client ends it, and the account turns red |
| Discord | Many sessions per account; each `mux` login is one more signed-in client, listed under Discord's Devices. Removing it there invalidates the token and the account turns red |
| X | Many browser sessions per account; each `mux` login is one more signed-in browser, listed under X's "Sessions" and in X Chat's devices. Logging it out there ends the cookies and the account turns red |
| Outlook | No session limit; each `mux` sign-in is one more consent grant and refresh token for the user's own app registration. A password change, a revoked consent, or about 90 days without use ends it, and the account turns red **[unverified: the 90-day lifetime for personal accounts]** |
| Slack | Many browser sessions per workspace; each `mux` login is one more signed-in browser for one workspace. A workspace's session-duration policy, or the user's "Sign out of all other sessions", ends it, and the account turns red |

Each network's hosting device is decided per network, so logins never kick each other out.

## Running beside Beeper

Beeper keeps running in parallel until the user decides to switch.

- WhatsApp: Beeper, `mux` on the Mac and `mux` on the phone use 3 of the 4 linked-device slots.
- Google Messages stays in Beeper until the user approves the pairing test. If the test shows a
  single active session, switching is one step: unpair Beeper, then pair `mux`.

## Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Meta account flags or bans | Losing an account | Human-like use, 2FA on, sessions added slowly. The only unattended sends are the user's own reply rules and scheduled follow-ups, which the user authorized on 2026-12-02 for WhatsApp and Messenger, capped at one per chat in 10 minutes and 20 a day, and on each Meta network spaced 2 minutes apart and at most 10 a day |
| Android kills the service | Missed messages | Foreground service plus exemption, measured in Phase 0; FCM-hook relay as plan B |
| bridgev2 API churn breaks `localmx` | Painful bumps | Pin one monthly release set; keep `localmx` small |
| Linked-device and session limits | Logins kick each other out | Decide per network which devices host it |
| Google app-password policy | Gmail login breaks if Google removes app passwords | Google contacts and calendars come through the phone; Gmail would then need an own OAuth client, deferred |
| Outlook sign-in changes | Microsoft blocks embedded-webview sign-in, the `nativeclient` redirect, or the scopes for personal accounts | The flow is the documented authorization code flow with PKCE; Microsoft's page runs in the webview as it is. Whether a passkey or the Authenticator app's sign-in works inside the webview is **[unverified]**; a password plus a code does |
| Outlook work tenants | A work account cannot sign in | The tenant may require admin consent or have IMAP or SMTP AUTH off. The user tries it on accounts whose policy allows it **[unverified]** |
| Zoom unpublished apps work only in their own account | Extra setup per Zoom account | One app per account, or Server-to-Server OAuth |
| Wrong auto-merges (shared family phone or email) | Mixed timelines | Exact keys only; easy split; splits are never re-merged |
| Dedup false positives (PMI reuse) | Unrelated meetings merged | Always key on the Zoom id plus the occurrence start |
| LinkedIn restricts the account | Messaging or the whole account locked until identity is verified | LinkedIn's User Agreement forbids third-party software that automates activity or scrapes; it watches for unusual request patterns. No automated sends, the connector's default sync of 10 conversations, logins only by the user (a password login is a non-browser client and likelier to be challenged; the webview login sends desktop browser headers the connector reuses), and the session left alone after login |
| Slack workspace policy | The session is ended or noticed by the workspace's admins | Slack's terms let a workspace's owner set how members may access it. Paid workspaces show admins access logs with each session's IP address and user agent, and Enterprise Grid workspaces can require single sign-on, managed devices or approved clients, or end sessions after a set time. A `mux` session looks like one more desktop Chrome browser on the phone's IP address. The user logs in only to workspaces whose policy allows it; work workspaces may forbid unofficial clients **[unverified]** |
| Slack ends the session | The account turns red with "log in again" | Slack can invalidate a browser session it finds unusual. No automated sends, chat sync limited to the web client's own boot list, one consistent browser user agent, and the session left alone after login |
| Reddit suspends the account or chat | Chat or the whole account restricted | `mux` is an unofficial client. Reddit's User Agreement forbids harvesting data about the service or its users except as its terms allow, and its Data API needs approval under the Responsible Builder Policy (November 2025); whether it forbids an unofficial chat client outright is **[unverified]**. `mux` uses no Data API, only the chat endpoints the web client uses, with one consistent desktop Chrome user agent, a single long-poll sync, history only as the user scrolls, no automated sends and no chat requests accepted. Broadcasts reach only existing Reddit chats, with the shared throttle and caps |
| Reddit changes its chat login | Login or renewal breaks until `mux` adapts | The `com.reddit.token` login and the `<rs-app>` token are undocumented; the connector reports the failure on the login screen and the account turns red with "log in again" |
| Discord bans or locks the account | Losing the Discord account, or a forced password reset and phone verification | Discord's terms forbid self-bots and modified clients; the connector's docs warn that Discord may ban users who are too suspicious. No automation, one consistent client fingerprint, a conservative backfill, guilds bridged only on request, DMs only to friends, no mass actions, and no email-and-password login. The user accepts the remaining risk for this account |
| The Discord connector is unreleased | A bump or a Discord change breaks Discord in `mux` | The `megadiscord` commit is pinned and rebuilt with every release set; moving it is a deliberate step with its own build and tests |
| X suspends or locks the account | Losing the X account or its DMs, or a forced verification | X's terms forbid unpublished access and its automation rules forbid automated or bulk DMs. No automation, no broadcasts, one consistent desktop browser, the default sync of 20 chats, no account actions, logins only by the user, and no password login. The user accepts the remaining risk for this account |
| X rate limits | Sends, history or lookups fail for a while | X caps DMs per account per day (lower for unverified accounts; the exact numbers are **[unverified]**) and rate-limits its web APIs, sometimes through Cloudflare. The connector reports X's rate-limit answers and stops instead of retrying in a loop; `mux` sends only what the user sends and looks users up only on request |
| X Chat locks after wrong passcodes | Older encrypted X Chat history lost after a reset | The passcode is tried only on the user's submit, never automatically; the step shows the guesses left |
| The X connector's pin is a `main` commit | A bump or an X change breaks X in `mux` | The pinned commit builds unmodified on the release set and is rebuilt with every bump; moving it is a deliberate step with its own build and tests |
| Google locks or signs out the Google account | Losing Gmail, Drive and everything else of that account, not just Chat, or a forced verification | The Google Chat session is the whole account's. The login warns and recommends a secondary account; no automation, no broadcasts, a small sync, the connector's backoff on rate limits and errors, sign-in on the webview's own user agent and only the chat page as a desktop site, logins only by the user. The user accepts the remaining risk for this account |
| Google Takeout's stored session is stolen | Whoever holds it can use the whole Google account, as with Google Chat's | Kept only in the secret store, encrypted with a Keystore-wrapped key on Android and a login Keychain key on the Mac, never in the database or the log; deleted by itself when the export schedule ends (a year after Setup), and at once on Sign out or Forget |
| Google Chat's cookies are stolen | Whoever holds them can use the whole Google account without the password or second factor | Kept only in the secret store (encrypted with a Keystore-wrapped key on Android and a login Keychain key on the Mac), never in the database or the log; the paste flow's text is masked and the step asks to clear the clipboard. Removing the account deletes them on the device; the session itself ends only when Google expires it or the user signs it out in the Google Account |
| The Google Chat connector is a young single-author project | A bug, a hostile update or Google's changes break Google Chat in `mux`, or leak the session | One reviewed `main` commit is pinned and used unmodified; moving it is a deliberate step with its own build and tests. Its traffic goes only to Google's hosts, link-chip media only with link previews on |
| Broadcasts look like spam to Meta | Account flagged or banned | Mandatory throttle and cap, existing conversations only, warnings for large broadcasts |
| Send later misses its time (device off, Doze) | A late message | Network-native scheduling first; exact alarms; a "sent late" marker |
| Binary size and RAM | A large APK | Strip; drop connectors with build tags; measure |
| libsignal moves with every Signal release | A monthly bump needs a new Rust build | Build `libsignal-ffi` from source at the exact version mautrix-signal pins, with its pinned toolchain; the bump script stops when the pin moves |
| AGPL | No closed-source shipping | Personal use; `mux` is AGPL |
| IRC battery use on a direct connection | A busy channel wakes the phone often | Direct connections stay open only while `mux` is open by default; a bouncer is recommended and keeps history (see [irc.md](irc.md#battery-and-connection)) |
| IRC network bans (K-lines) | The user's address or nick is banned from the network | No automation, no broadcasts, no CTCP replies, channels joined only by the user, and a reconnect no faster than once a minute |
| GitHub rate limits or token expiry | The inbox stops updating | Conditional polling, `X-Poll-Interval`, a stop at the first rate-limit answer; an expired token turns the account red; the people pass is paced at a tenth of the limits and pauses before the inbox would |
| The XMPP connector is a young community project | A bump or a server quirk breaks XMPP in `mux` | mautrix-xmpp v0.2.1 is pinned and rebuilt with every release set; moving it is a deliberate step with its own build and tests, and a connector of `mux`'s own on mellium.im/xmpp is the fallback |
| XMPP messages are not end-to-end encrypted in `mux` | Contacts who use OMEMO can't be read in `mux` | The login step says so; encrypted messages show a notice; OMEMO waits for a maintained Go library (see [xmpp.md](xmpp.md#encryption-omemo)) |
| Maintenance | Ongoing time | Connectors stay upstream; `mux` owns only `localmx`, sources, store and UI |

## Screen sharing

Chats, mail and codes stay off a shared, recorded or cast screen by default.
**Settings → Privacy & security → Hide mux from screen sharing** is on by default (see
[views.md](views.md#sections)). It is a setting of this device. It is stored locally and is not
in backups, sign-in files or the settings exchange. Changing it takes effect at once, in every open
mux window, without a restart.

- **Android 15 and later.** While the setting is on, mux marks the root view of every window it
  shows as sensitive content (`View.setContentSensitivity(CONTENT_SENSITIVITY_SENSITIVE)`, API 35).
  This covers its activities and its dialogs, sheets and menus. Android then hides those windows
  from screen sharing, screen recording and casting through MediaProjection. The user's own
  screenshots still capture mux. Android may exempt some capture sessions, such as one started by
  the system or by an app holding a streaming role, and it may blank the whole window rather
  than only the sensitive view **[unverified]**. On an Android 15 emulator, `adb shell screenrecord`
  still records mux with the setting on. It captures the display from the shell rather than through
  MediaProjection **[unverified]**, so it does not show the sharing behavior.
- **Android 14 and earlier.** Android offers no way to hide an app only from sharing. The page
  shows a second switch, **Also block screenshots**, off by default. Its note says that on this
  Android version blocking screenshots is the only way to hide mux from screen sharing. Turning it
  on sets `FLAG_SECURE` on mux's windows. This blanks mux in screen sharing and recordings and
  blocks the user's own screenshots of mux. With it off, nothing is hidden from sharing on these
  versions, and the main switch's note says so.
- **Recent apps.** While the setting is on, on Android 13 and later, mux also asks Android not to
  keep a screenshot of it for the Recents screen (`Activity.setRecentsScreenshotEnabled(false)`,
  API 33). Once mux is in the background, its Recents card is blank. Opening Recents straight from
  mux can still show the live window while it animates. On Android 12 and earlier, Recents hides
  mux only when **Also block screenshots** is on.
- **Mac.** While the setting is on, every mux window, including its dialogs and popups, has its
  `NSWindow` sharing type set to none. Screen sharing, recording and other apps' captures do not
  see these windows. On macOS 27 this also leaves mux out of the user's own screenshots: a
  `screencapture` of the screen omits the window, and a capture of the window alone fails. The
  setting's note says this. Whether every ScreenCaptureKit-based sharing app honors it on every
  macOS version is **[unverified]**.
- **Mac screenshots.** **Help → Show mux in Screenshots for 1 Minute** lets the user take their
  own screenshot without changing the setting: windows go back to the read-only sharing type for
  one minute, then hide again if the setting is still on.
- **Turning it off** restores normal capture on every platform. Windows are no longer marked
  sensitive, `FLAG_SECURE` is cleared, Recents keeps its screenshot again and Mac windows go back
  to the read-only sharing type. Screens that always block screenshots keep doing so, for example
  the recovery code screens of portable backups.
- A new window can show for a moment before it is marked, for example a dialog's first frame.
  Whether that frame can reach a capture is **[unverified]**.


## Portable backups

Default portable backups to authenticated age encryption and a randomly generated recovery code.
Write a plaintext archive only after the user explicitly chooses unencrypted output and sees
that anyone with access can read it. Plaintext file hashes detect corruption. Legacy archives
require encryption. Unified archives use the same bounded parser and SQLite schema validation
in either mode. Store any staging data privately and
discard an incomplete staging tree. Backup logs and diagnostics contain no recovery secrets,
provider paths or per-file names. A manifest can only name the portable format's allowlisted
files. Exclude credentials, bridge state, real device grants and outstanding outbound/import work.
Apply the same portable schema policy to imported documents before accepting them as a live store.

The only exception is the opt-in sign-in file described in
[data exports](data-exports.md#sign-ins-between-devices). It is a separate file under its own
passphrase, bound to one archive, short-lived and single-use. It copies only credentials that two
devices may use at once without rotation, reuse detection, device binding or a single session
slot. Slack's browser session is the one session it copies: Slack already serves the same
session to many browsers, and the Mac checks it through Slack's own token sign-in. Device
identities, end-to-end encryption keys, MTProto auth keys, other browser session cookies and
rotating refresh tokens are never copied: the Mac links or signs in as a new device instead.
Telegram is never copied because using one auth key from two places can make Telegram revoke it,
which would sign the phone out. Importing never signs out, unlinks or refreshes anything on the
phone.

## Synthetic voices

A cloned voice of a real person can be misused if it leaks, and in some places a person's voice
is a protected right. [Friends' voices](talk-mode.md#friends-voices) therefore follow these rules:

- **Opt-in per person, with consent.** Nothing is built until the user confirms they have the
  person's permission on that person's Voice clone page. The date of the confirmation is stored
  with the voice. The model's own terms forbid cloning without explicit and lawful consent.
- **On the device only.** Voices, recorded samples and processed audio live in mux's private
  app storage. They are never uploaded, synced or shared. They are not part of portable backups,
  the sign-in file, the settings exchange, diagnostics, Android backup or any export. The MCP
  server, phone tools and the mux assistant cannot list, play or use them.
- **Only for listening.** A friend's cloned voice only reads messages that friend sent, to the user,
  in Talk mode. No cloned voice is ever used for anything sent: voice notes, calls, Blasts or
  replies. No action renders a cloned voice to a file or shares it.
- **The user's own voice for mux.** By the user's explicit decision (December 2026), the mux
  assistant may read its replies to the user in a synthetic copy of the user's own voice. Only a
  voice built on the user's own profile can be mux's voice. A friend's voice can never be chosen
  for mux, and the app enforces it.
- **Only their own words.** A friend's voice reads only that friend's exact message text, never
  translations, summaries, descriptions or generated text. The user's own voice reads only the mux
  assistant's replies to the user.
- **Always labelled.** While a cloned voice speaks, the talk area says "Synthetic voice" with the
  person's name.
- **Easy to remove.** Each voice can be turned off or deleted on its page. **Delete all synthetic
  voices** is in Talk settings. Forgetting a person (see [people.md](people.md#forget)) deletes
  their voice too.
