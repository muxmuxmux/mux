# Matrix

`mux` adds the user's own Matrix accounts, on any homeserver (matrix.org, a self-hosted Synapse or
Conduit, an employer's), at the user's request. It is P1.

This is a real Matrix account on a real homeserver. It has nothing to do with `localmx`, the fake
homeserver inside the core that the bridges write into (see [chat-networks.md](chat-networks.md#localmx)):
`localmx` stands in for a homeserver, while the Matrix network is a client of one. Their rooms,
users and stores never mix.

## How it runs

- `mux`'s own bridgev2 connector, `matrix` (`core/networks/matrix`), is a Matrix client built on
  mautrix-go (MPL-2.0, the version pinned in `deps.lock`), the same library and connector shape as
  the Reddit connector (see [chat-networks.md](chat-networks.md#reddit-p1)). `localmx` maps its rooms
  to conversations like any other connector's.
- End-to-end encryption uses mautrix-go's `crypto` package with its pure-Go Olm/Megolm (`goolm`, the
  build tag every bridge already uses), so no libolm is linked. It works the same on Android and
  macOS.
- No `mux` server, no push gateway and no cloud project are involved: the phone talks only to the
  user's homeserver.

## Login

Two flows. The Accounts sheet lists **Password** first, marked Recommended ("Works on most
servers"), then **Single sign-on**.

**Which server.** Both flows ask for the homeserver, pre-filled with `matrix.org`.

- A full Matrix ID typed as the username (`@name:example.org`) names its server, and the
  homeserver field is then not needed: the server comes from the Matrix ID, through its
  `.well-known` as below, unless the field names a server other than the pre-filled `matrix.org`.
- An email address or phone number names no server, so it signs in on the homeserver in the field.
  The password step says so ("An email or phone number signs in on the homeserver above"), and
  every error about it names that server.
- A server name is resolved through `https://<name>/.well-known/matrix/client` (its
  `m.homeserver.base_url`), falling back to `https://<name>`. A full `https://` address is used as
  typed.
- The login checks the server answers `/_matrix/client/versions` and offers the chosen login type
  (`GET /_matrix/client/v3/login`), and says so plainly when it doesn't: "This server doesn't offer
  password sign-in; use Single sign-on".
- An address that answers but has no Matrix client API (`/_matrix/client/versions` is HTTP 404),
  such as a web client's address like `app.element.io`, gets "<address> isn't a Matrix homeserver",
  with the hint that most accounts are on `matrix.org` and that Element shows the homeserver under
  Settings → Help & About.

**Password.** One step: homeserver, **Username or email**, password. The password goes to the
homeserver once (`m.login.password`) and is never stored or logged. The second field takes any of:

| Typed | Sent as the login's `identifier` |
|---|---|
| A username (`alice`) | `{"type": "m.id.user", "user": "alice"}` |
| A full Matrix ID (`@alice:example.org`) | `{"type": "m.id.user", "user": "@alice:example.org"}` |
| An email address (`alice@example.com`: one `@`, not first, and a dot in the domain) | `{"type": "m.id.thirdparty", "medium": "email", "address": "alice@example.com"}` |
| A phone number in international form (`+1 613 555 0123`: a leading `+`, then digits, spaces, dots, dashes or brackets) | `{"type": "m.id.thirdparty", "medium": "msisdn", "address": "16135550123"}` |

- The field's hint reads "Your username (alice), Matrix ID (@alice:example.org), or the email or
  phone number on your account. Forgot your username? Sign in with your email, or find it in Element
  under Settings → Account."
- A rejected password (`M_FORBIDDEN`) reads "wrong username or password" for a username, and for an
  email or phone number "wrong email or password, or the email isn't linked to an account on
  <server>". Element shows the linked emails under Settings → Account.
- A server that refuses the email or phone identifier itself (any other client error, such as
  `M_UNRECOGNIZED`, `M_INVALID_PARAM` or `M_UNKNOWN`) reads "<server> doesn't accept sign-in with an
  email; use your username (Element shows it under Settings → Account)". Servers on the Matrix
  Authentication Service's compatibility layer may accept only usernames **[unverified for
  matrix.org]**.
- An email or phone login names its account only after signing in, so, like Single sign-on, it
  reuses the earlier device only when this phone has exactly one Matrix account on that server.

**Single sign-on.** The homeserver step, then a cookie step in the embedded webview (see
[login-and-health.md](login-and-health.md#login-flows)):

- The webview opens the server's `/_matrix/client/v3/login/sso/redirect`, whose `redirectUrl` is the
  server's own `/_matrix/client/versions` address with a marker, so the redirect lands on a page of
  the same server.
- The user signs in on the server's (or its identity provider's) pages. Google refuses sign-in in
  an embedded browser; the existing hint on the step says so.
- The step's script reads the `loginToken` the server adds to the redirect, and the connector logs
  in with it (`m.login.token`).
- Servers that moved to the Matrix Authentication Service (MAS, OAuth 2.0; matrix.org did in 2025)
  still accept `m.login.password` and `m.login.sso` through MAS's compatibility layer when the server
  has them on **[unverified for matrix.org]**. Native OAuth 2.0 login (MSC2964 and MSC3861, with
  dynamic client registration) is P2.

**After either flow:**

- The login is keyed by the Matrix ID. The account is named by it ("Matrix · @name:example.org"),
  and its profile is the user's display name and avatar.
- The device is named "mux" (with the device name from settings, when set). Logging in to the
  same account again reuses this device's ID, so its encryption keys and its place in the account's
  session list stay the same. Single sign-on names the account only after signing in, so it reuses
  the device only when this phone has exactly one Matrix account on that server.
- The access token and device ID are kept in the login's data in the core's store, like every
  other connector's session. The access token from a password or SSO login does not expire unless
  the server uses refresh tokens **[unverified per server]**; when the server answers
  `M_UNKNOWN_TOKEN` (the session was signed out elsewhere), the account turns red with "log in
  again".
- When the account has secure backup (secret storage set up by another client, such as Element),
  a last, optional step asks for the **recovery key or security phrase** (see
  [Verification](#verification-and-key-backup)). Leaving it empty finishes the login; the same
  entry is on the account's settings.

## Sync and battery

- A long-poll `/sync` runs in the foreground service, like the Reddit connector's: each request
  waits up to 30 seconds for news, so an idle account costs one small request every 30 seconds and
  messages arrive at once.
- The filter asks for the last 20 events of each room on the first sync, lazy-loaded members,
  `m.presence` events, and only the `m.direct` and `m.push_rules` account data (each room's own
  account data, its tags and unread mark, comes with the room). Sync requests use
  `set_presence=offline` so this polling does not mark the Mux client online. Sync only reads:
  `mux` sends no receipt, typing notice or account data because of anything a sync brought.
- A Matrix direct chat can show the status text its homeserver sent for the other participant.
  Mux keeps status text for the receiving account and a known direct chat only. A presence event
  without status text clears the prior text. An `online` presence puts the contact in the online
  tier for 30 minutes or until a newer event (see
  [Contact presence](chat-networks.md#contact-presence)). Mux records no last-seen time. A homeserver that does not send status text leaves that line absent.
  A contact's merged chat and profile show a current WhatsApp About when available. Otherwise
  they can show Matrix status text for a known direct chat in the active profile.
- After a gap (the phone was offline long enough that the server skips events, a "limited"
  timeline), the chat catches up from the homeserver within the shared human-like backfill limits.
- **Wake check** (see [apps.md](apps.md#background-connection-android)): when the phone's network
  changes, it leaves Doze or the screen turns on, the core interrupts the waiting long-poll, so the
  next sync starts at once on the new network and catches up; the check reports whether that sync
  was answered. No extra timer or alarm is needed. An interrupted long-poll is expected, so it is
  not logged as a warning; a sync that fails is.
- Errors back off from 2 seconds to 5 minutes with the account amber; a rejected access token turns
  it red.

## Conversations

- Every joined room is a conversation, except spaces (`m.space` rooms), which are not chats.
- A room listed in the account's `m.direct` data, or a room with one other member and no name, is a
  `dm` conversation with that person. Any other room is a group, named by its room name, else its
  canonical alias, else its members' names.
- A change of a room's members, name, photo or topic reads its full state again. In a named group
  whose state lists more than 1025 people, present or past, a join, a leave or a profile change is
  applied from its event alone, and the full state is read again after a day, a restart or a gap.
- **Large rooms start muted:** a group with more than 20 members starts muted on this device, so
  public rooms don't notify; the user can unmute it. The network setting **Mute large rooms by
  default** (on) turns this off.
- **Mutes from other clients.** A room the account muted in another client (Element's "Mute": a
  room push rule, or an override rule matching only that `room_id`, that does not notify) is muted
  in `mux` too; removing that rule unmutes it. `mux` applies only changes to the account's
  `m.push_rules`: the first sync applies the rooms muted there and unmutes nothing, and later syncs
  apply only rooms whose rule appeared or went away. So a large room muted by default, or a chat
  the user muted or unmuted in `mux`, keeps that choice until the rule for that room changes.
  `mux` never writes push rules.
- **Tags and unread marks from other clients.** A room's tag (`m.tag`) is its network tag:
  Favourite (`m.favourite`) pins the chat in `mux` and Low priority (`m.lowpriority`) archives it,
  as other networks' pins and archives do; removing the tag clears it. `mux` changes the chat only
  when the room's network tag changes, so a pin or archive set in `mux` stays until the tag
  changes in another client. A room marked unread (`m.marked_unread`, or the older
  `com.famedly.marked_unread`) is marked unread; clearing the mark marks it read. As with mutes,
  the first sync applies only unread marks that are set, and later syncs apply only changes.
  `mux` never writes tags or unread marks.
- **Invites** are read-only requests (see [requests.md](requests.md#what-each-network-offers)).
  Each pending invite in the sync becomes a row in **Requests** with the inviter, the room's name
  when the invite carries it, and **Open in app**, a `matrix.to` link that opens the room in
  Element or another Matrix client. `mux` never accepts, declines, joins or leaves: the user
  answers the invite in another client. An invite accepted there appears like any other room;
  accepted or declined, its request leaves Requests at the next read.
- **Identities** are Matrix users keyed by their Matrix ID, named by their display name, with their
  avatar. They carry no phone or email keys, so they join persons only by a name suggestion or a
  manual merge (see [people.md](people.md#merge-rules)). `mux` never queries an identity server.
- Threads (`m.thread`) read as replies to their root in the room's timeline, as Slack threads do.

## Messages

| Feature | Receiving | Sending (only on the user's tap) |
|---|---|---|
| Text, with formatting | yes | yes |
| Replies | yes | yes |
| [Channel threads](chat-networks.md#channel-threads) | synced `m.thread` replies | text replies with the exact room and thread root |
| Reactions (any emoji) | yes | yes, and removing them |
| Edits | yes | yes, the user's own messages |
| Deletes (redactions) | yes | yes, the user's own messages |
| Images, video, audio, files, stickers | yes, encrypted or not | yes; encrypted in encrypted rooms |
| Locations (`m.location`) | yes | yes |
| Live locations (MSC3489 beacons, stable and unstable names) | yes, moving in the chat and on the Map | yes, on the user's Share (see [location-sharing.md](location-sharing.md#matrix)) |
| Typing | yes | yes, unless suppressed in Incognito |
| Read receipts | others' receipts mark messages read | see below |
| Polls (`m.poll.start`, `m.poll.response`, `m.poll.end`, and their unstable `org.matrix.msc3381.poll.*` names) | the poll, its edits, its votes and its end, each passed to the chat with its own type and content, live and from history; a vote or end keeps its reference to the poll. A poll edited within fetched history arrives as edited | no |
| Calls | call notices in the chat (see [Calls](#calls)) | no: `mux` never answers or joins a call |

- Media is downloaded through the authenticated media API (client-server v1.11), falling back to
  the legacy media API on older servers. Encrypted attachments are decrypted on the phone. Files are
  capped at 100 MB each way.
- **Read receipts** follow the core's receipt policy (see [chat-networks.md](chat-networks.md#incognito)).
  Marking a chat read sends a public `m.read` receipt and the `m.fully_read` marker. The network
  setting **Private read receipts** (off) sends `m.read.private` instead, so others don't see it.
  Matrix reveals reads only through receipts, so the Incognito modes cover it fully.
- A message the homeserver refuses with `M_FORBIDDEN` (the room's power levels don't let the user
  post, as in an announcement room or after being muted) is marked failed with "you can't post in
  this room: its admins don't allow you to send messages", not the server's raw error.
- `mux` never joins, leaves, kicks, bans or reports, and hides those actions for Matrix. It creates
  a room only for **Start chat** on a person's profile (see [people.md](people.md#connect-and-add)):
  a direct chat (`is_direct`, the person invited, `m.direct` updated), on the user's explicit tap
  or their first send to that person, never automatically. A direct chat with them that the account
  is still in is used instead; `m.direct` can also list ones it has left.
- **Ignore.** In a direct chat, **Block…** (labelled Ignore) adds the other user to the account's
  `m.ignored_user_list` account data, and **Unblock…** removes them, on the user's tap (see
  [people.md](people.md#on-the-network)). `mux` reads the whole list and writes it back with only that
  user changed, so users ignored in another client stay ignored. The homeserver then stops sending
  that user's events to every client of the account. It is never a report.

### Calls

`mux` handles no call audio or video and never answers, declines or joins a call. Call signalling
it receives becomes call items in the chat, as for the other networks (see
[chat-networks.md](chat-networks.md#incoming-calls-p1)):

- **1:1 calls** (`m.call.invite`, `m.call.answer`, `m.call.hangup`, `m.call.reject`). A live
  invite from someone else, within its `lifetime` (60 seconds when it gives none), becomes an
  "Incoming voice call" (or video, when the offer has video) item, which rings like other
  networks' incoming calls. The call's end adds one item: "Missed voice call" when someone else
  called and hung up before anyone answered, "Declined voice call" after a reject or when the
  called side hung up without answering, and "Voice call ended" otherwise.
- **Group calls** (MatrixRTC, Element Call). A live `m.rtc.notification` or the older
  `m.call.notify` that asks to ring, from someone else and within its lifetime, becomes an
  "Incoming video call" item. When the room's last `m.call.member` leaves, the call's end adds one
  item: "Missed video call" when the call rang or notified and the user's own account never joined
  it, "Video call ended" otherwise.
- History fetched from the homeserver (a first sync, a gap, older history) shows only 1:1 calls'
  ends, never ringing calls; a group call ends only from the live sync.

## End-to-end encryption

- Encrypted rooms (`m.room.encryption`) decrypt incoming Megolm events and encrypt outgoing
  message bodies, edits and attachments. A send prepared for an encrypted room submits a Megolm
  event or fails. The homeserver never receives that message as a clear event if encryption stops
  or fails. A declared encryption algorithm other than Megolm blocks the send. Existing clear
  rooms keep their provider behavior.
- Chat info reports encryption for the exact linked room when crypto is ready and the local room
  state confirms it.
  Missing local evidence leaves the state unconfirmed. Room keys are shared with every device of
  the room's members, verified or not, as Element does by default. The room's encryption status
  is distinct from device verification and does not describe metadata such as reactions and
  receipts.
- The encryption state (the Olm account, sessions, device lists, cross-signing public keys) lives in
  the core's database, in mautrix-go's own `crypto_` tables and its `mx_` room-state tables, each
  with its own version table; it is not part of `mux`'s own schema. Each login has its own crypto
  account, keyed by Matrix ID and device ID.
- The pickle key that encrypts those secrets at rest is 32 random bytes made on first use and kept
  in the core's secret store (see [data-model.md](data-model.md)). If the secret store is lost,
  encryption can't start and the account stays amber; removing the account and adding it again makes
  a new device.

**Messages waiting for their key.** A message that can't be decrypted yet (its room key hasn't
arrived) is stored as a pending placeholder, "Waiting for this message's key", with exactly the
rules of WhatsApp's pending messages (see
[chat-networks.md](chat-networks.md#whatsapp-messages-waiting-for-decryption)): silent, not unread,
not the preview. The connector waits for the key, asks the user's other devices and the sender for
it, and looks in the key backup when it has the backup key. When the key arrives, the placeholder is
replaced in place by the real message, which then counts as a new message. A key that arrives
before its placeholder, edit or reaction is stored still finds it: the connector looks again a few
times over about fifteen seconds. A session is looked for once per ten minutes; if asking for it
fails, the next message of the session asks again. Edits and reactions held for a key are dropped
after an hour, and at most 50 per session and 500 sessions are held. A key that never comes leaves
the placeholder.

### Verification and key backup

A new device is unverified: other users' clients may warn about it, and older encrypted history
can't be read. `mux` verifies with the **recovery key** (Element's "Security Key") or the
**security phrase** of the account's secret storage:

- The user enters it on the login's last step or on the account's settings ("Encryption"). It is
  used once and never stored.
- With it, `mux` reads the cross-signing keys from secret storage, signs its own device (so it shows
  as verified to the user's other devices and to others) and signs the master key.
- It also reads the key backup key from secret storage and restores every room key in the
  server-side backup (`m.megolm_backup.v1.curve25519-aes-sha2`), so older encrypted history becomes
  readable. Pending placeholders are retried. The backup key is kept in the crypto store, so later
  missing keys are looked up in the backup too.
- `mux` only reads the backup; it does not upload keys to it. The user's other devices still get
  the keys of messages `mux` sends, because they are shared with all of the user's devices.
- A wrong key is refused ("that recovery key doesn't match this account") and nothing changes.
- An account without secret storage can't be verified this way. `mux` does not set up cross-signing
  or secret storage itself; the device stays unverified and still decrypts new messages.
- Emoji (SAS) and QR verification with another device are P2.

The account's settings show, under **Encryption**: the device ID and its fingerprint, whether this
device is verified, whether a key backup was restored and how many keys it held, and the recovery
key field with **Verify**.

## Connect

- The user's Matrix code on [Connect](views.md#connect) is `https://matrix.to/#/<Matrix ID>`, built
  from the account's full Matrix ID (`@name:example.org`), with the Matrix ID as its handle. A
  contact's Matrix identity gives the same code in share mode.
- A scanned `matrix.to` link or `matrix:u/` URI naming a user reads as that Matrix user: the card
  matches an existing identity by its Matrix ID and offers **Add to contact…**. Its saved person's
  profile offers **Start chat** (see [people.md](people.md#connect-and-add)); Connect itself starts
  no Matrix chat. A
  room link (`#alias`, `!room`, `matrix:r/`) reads as a Matrix invite, which `mux` does not join.

## Network settings

The Matrix account’s network settings section (see [login-and-health.md](login-and-health.md#network-settings))
has, besides Notifications and Background:

- **Private read receipts** (off): mark read privately (`m.read.private`).
- **Mute large rooms by default** (on): new groups with more than 20 members start muted.

Both take effect the next time `mux` starts.

## Safety

- The user logs in; `mux` never stores the password or the recovery key.
- Removing the account only stops the client. `mux` never logs out its device or any other session
  (the device stays in the account's session list until the user removes it in another client),
  never deletes devices, and never changes the account's cross-signing or backup.
- No automated sends; no invites accepted or declined; no rooms joined or left; no calls answered
  or joined.
- Rooms on a homeserver with its own bridges (Beeper's, for example) can mirror chats `mux` already
  has through its own connectors; they are separate conversations, merged only as any other.
