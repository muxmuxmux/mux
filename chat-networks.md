# Chat networks

Chat networks run through the open mautrix **bridgev2** network connectors, embedded as libraries in
the Go core. `mux` replaces only the Matrix side of the bridges. Where no usable connector exists,
`mux` writes its own bridgev2 connector in the core, such as Reddit's (see [Reddit](#reddit-p1)) and
IRC's (see [irc.md](irc.md)), Matrix's (see [matrix.md](matrix.md)) and Bonjour chat's (see [xmpp.md](xmpp.md#bonjour-chat)).

Mux archives carry account descriptors without chat sessions. A second device uses the
network’s normal sign-in or linking. WhatsApp, Messenger and Instagram are linked one at
a time, days apart. Google Messages and LINE keep their existing single-session restrictions.

## `localmx`

bridgev2 has two seams: the per-network `NetworkConnector` / `NetworkAPI`, and the Matrix-facing
`MatrixConnector` / `MatrixAPI`. `localmx` is `mux`'s own implementation of `MatrixConnector` and
`MatrixAPI`.

- `localmx` writes rooms, ghosts and events into the local store instead of a homeserver.
- User actions go back into a connector through `Bridge.QueueMatrixEvent`.
- `localmx` maps bridgev2 portals to conversations, ghosts to identities, and messages to items.
- `localmx` supports reactions, edits, redactions, read receipts, typing notifications, media and
  backfill.
- It creates a conversation when the connector calls `CreateRoom`.
- Every event `localmx` hands to `QueueMatrixEvent` names the owner as its sender, receipts and
  typing included, so bridgev2 always resolves the user it acts for.

whyyor/tuimessenger's `matrixconn` is public prior art for this seam.

## Account history sync

Live delivery, reconnect catch-up and the connector's initial sync run independently of optional
older history. Shared chat connector limits are 50 messages on creation and 500 on forward
catch-up per conversation, subject to what the provider gives that login. Discord and Google
Chat use 20 and 100. These are count limits. They do not promise any particular date range.

Accounts has a default for extra older-history fetches. Supported accounts inherit it and
can override it. **On demand** is the default and only fetches when the user chooses a chat.
**Weekly** also attempts one page from one known conversation per week, rotating among eligible
chats. The job uses the ordinary wake policy. **Off** pauses extra history fetches and leaves
existing history and live sync available. Settings changes preserve the connector's initial
and forward sync policy.

Extra history is currently available for Matrix and Reddit chats whose exact login is connected
and already has a history anchor. The provider controls retention, visibility and decryption.
Each request is for one page, up to 25 messages. A provider cursor is kept for the next page.
Older pages do not create unread counts or arrival notifications. Opening a merged person
chat uses the same page for that person's existing Matrix and Reddit one-to-one chats on
connected accounts in the active profile. Other providers keep their existing behavior.
Messenger's encrypted chats have their own restore, described below.

### Messenger encrypted history

A newly linked Messenger device sees only the end-to-end encrypted messages that arrive after it
was linked. Messenger keeps older encrypted messages in its secure storage backup, which is
unlocked with the user's six-digit PIN. mautrix-meta (`pkg/messagix/securehistory`) implements the
restore an official client runs on a new device. On 2026-12-02 the user approved running it from
`mux`, including enrolling `mux` as a device of the backup and, after that, the connector's upload
of the user's own encrypted DMs sent from `mux` to the backup.

- **Entry point.** On Android and Mac, open **Accounts**, select your linked **Messenger** account,
  then choose **Restore encrypted chat history**. The row shows when the account needs to reconnect,
  when restoration is unavailable, and when a progress check can be retried locally. See
  [account settings](login-and-health.md#account-settings). Mux accepts the six-digit Secure
  Storage PIN. Meta's 40-character recovery code and other recovery methods are available through
  Messenger where supported. See [Meta’s Secure Storage documentation](https://engineering.fb.com/wp-content/uploads/2026/05/Minos-Updates-2026-Encrypted-Backups-White-Paper.pdf#page=32). `mux` never asks for the PIN during
  sign-in: the connector's sign-in PIN step stays off, so the restore has one path with one set of
  safeguards.
- **Status.** Opening the restore asks Messenger whether the account has a PIN backup and how many
  PIN attempts it has left (the backup lookup and the Vesta login init query; neither uses an
  attempt). An account without a PIN backup says so and sends no attempt.
- **One attempt per tap.** Each tap on **Restore** sends exactly one PIN attempt, the OPAQUE login
  against Meta's HSM-backed Vesta service. `mux` never retries, queues or repeats an attempt, and
  never sends one while another is running. A wrong PIN shows the attempts left that Messenger
  reports. When Messenger reports 2 or fewer before an attempt, the user must first tick
  "I understand history may be lost". When it reports none, no attempt is offered and the row says
  to reset the PIN in Messenger on a device where the chats are available. Whether a wrong PIN the
  client itself detects uses an attempt is **[unverified]**; `mux` assumes it does.
- **The PIN** is never stored, logged, put in diagnostics or sent anywhere except into the OPAQUE
  exchange. The core copies it into a byte buffer that is zeroed when the attempt ends and also
  zeroes the request bytes it arrived in. The dialog clears its field as soon as the attempt is
  sent.
- **Enrollment.** A correct PIN recovers the backup's keys, and `mux`'s linked Messenger device is
  added to the backup as a new device (`EBAddDeviceMutation`), as an official client does. The
  device state lives in the login's metadata. Encrypted history is used only after Messenger
  confirms the enrollment; until then the connector behaves as before. From then on, encrypted DMs
  the user sends from `mux` are also uploaded to the backup, as an official client does.
- **Restoring.** After enrollment a background job pages backwards through each encrypted Messenger
  chat that `mux` already has, most recent activity first, through the connector's ordinary history
  fetch. That includes the chat's older unencrypted history when Messenger links one. Each page is
  up to 25 messages, kept to the [Meta pacing](safety.md#messenger-encrypted-history). The job never
  creates a chat `mux` does not have. Restored messages are older history: no unread counts, no
  notifications, and the chat's last activity does not move. A message `mux` already has, from live
  sync or an earlier page, is matched by its message ID and is not added again. Media is fetched
  only when it is opened.
- **Progress.** The restore row shows chats done out of the total and the number of messages
  restored. It survives a restart. **Stop** pauses the job; **Resume** continues where it stopped.
  An error ends the current chat's pass with a status line, and the job moves on to the next chat.
  While the account is not connected the job waits.

## Message features

The user's actions on a message become the Matrix events bridgev2 expects, and the connector turns
them into the network's own action. Each one is sent only when the user taps it.

| Action | Matrix event | WhatsApp | Telegram | Messenger | Google Messages |
|---|---|---|---|---|---|
| Quoted reply | `m.room.message` with `m.in_reply_to` | yes | yes | yes | RCS only |
| React | `m.reaction`; removing it redacts the reaction | 1 per person | 1 per person (3 with Premium), some chats limit the emoji | 1 per person | 1 per person |
| Edit own message | `m.room.message` with `m.replace` | within 15 minutes | within 48 hours | within 15 minutes, 5 times, text only | no |
| Delete for everyone | `m.room.redaction` of the message | own messages, within 2 days | yes | yes | no |
| Read receipt | ephemeral `m.receipt` | yes | yes | yes | yes |
| Typing | ephemeral `m.typing` | yes | yes | yes | RCS only |

- The UI offers an action only where the conversation's connector supports it: the core reads the
  connector's room features (`GetCapabilities` for the portal) and its optional interfaces, and
  passes them to the UI with the conversation (see [core-api.md](core-api.md)).
- **People mentions** use the joined participants of the selected Slack, Discord, Telegram,
  WhatsApp, Signal, Messenger, Instagram or LinkedIn conversation when its current room features
  allow native user links. Only the explicitly selected person is mentioned. The picker uses
  the exact sending account and saved membership. Text typed without a selection stays plain
  text. A person who left the room or an unavailable sending account requires a fresh selection.
  Signal needs the person's account identifier (ACI). Telegram needs the person's access hash
  under the sending account. The picker reads these from existing sync data.
- **Reaction details** use the reactors attached to stored native events, including bridged chats
  and Steam. They use the original conversation, account and active profile. Device Sync and
  archived chat projections have no reaction roster. A source that supplies only a total can show
  that count, and the user's own reaction when confirmed by the source.
- On a network that allows one reaction per person, a new reaction replaces the user's previous
  one; bridgev2 redacts the old reaction itself.
- **Keep deleted messages** is local to this device. It applies to confirmed **Delete for everyone**
  actions from mux on WhatsApp, Signal and Telegram, and to incoming WhatsApp and Signal revokes
  whose bridge events distinguish a revoke from other deletion types. View-once and disappearing
  content, delete-for-me, chat/history removal and expiration never qualify. The app keeps text and
  media already available at deletion and never fetches removed content. A deletion event received
  before its original content leaves a tombstone without revealable content.
- **Editing** follows the connector's room features: whether the chat takes edits, the maximum age
  of the edited message and the maximum number of edits. The core passes them to the UI with the
  network's name, and checks them again before it hands the edit to the connector. Telegram's
  connector reports no age limit, but Telegram lets users edit their messages for 48 hours, so the
  core applies 48 hours there. The limits of the pinned connectors:

  | Network | Edit own text message |
  |---|---|
  | WhatsApp | within 15 minutes (no limit in the chat with yourself) |
  | Telegram | within 48 hours |
  | Signal | within 24 hours, 10 times (no time limit in Note to Self) |
  | Messenger | within 15 minutes, 5 times |
  | Instagram | within 15 minutes, 5 times |
  | Slack | the workspace's own edit window; none when the workspace sets none, and no edits when it forbids them |
  | Discord | no limit |
  | LinkedIn | within 60 minutes |
  | X | X Chat chats with keys only, within 15 minutes, 10 times |
  | Google Messages | no |
  | Reddit | no |

- Only text messages are edited from `mux`; a media caption is not.
- Edits, reactions and deletes the user makes are stored at once as related items, like those that
  arrive from the network. If the network rejects one, it is marked failed and no longer shown, and
  the UI shows the error.

Inbound, `localmx` keeps what the connectors report:

- **Replies** keep their `m.in_reply_to` target, so the UI can quote it.
- The core retries a local status update briefly if SQLite is busy. This reuses the connector's
  reported state and never resends the message.
- **Delivery** arrives as a successful message status with `delivered_to`, and moves the user's
  message to `delivered`.
- **Read receipts from other people** arrive as `MarkRead` from a ghost. They mark the user's own
  messages up to that point as `read`; in a group, the first member's receipt does. Telegram
  names the reader only in 1:1 chats. In basic groups and channels its read outbox says only
  that someone read up to a message. `mux`'s Telegram fork passes that on through a hook, and it
  marks the user's own messages up to that point as `read`. Google Messages groups report reads
  only approximately.
- **Group reader avatars** show who read up to which message. They come only from receipts that
  name one reader. Each receipt also names that reader's exact message or that reader's own read
  watermark:
  - WhatsApp, Signal, LINE, LinkedIn and X send message-target receipts.
  - Telegram sends message-target receipts, but only in the chats where it reports them.
  - Google Messages RCS groups send the names on one message's "Read by" status.
  - Messenger, Instagram and Google Chat send a per-member read watermark, placed at the latest
    message at or before it.
  - Matrix supplies public, unthreaded receipts with a stored message target.

  The reader and the account must be joined to the same group. Aggregate read status that names no
  reader still serves its usual purpose and does not create a reader avatar. This includes
  Telegram's "someone read it" in groups. mux never sends a receipt to get any of these, so a
  network that withholds read status from a user who hides their own receipts shows nothing
  (see [Incognito](#incognito)).
- **Mentions** of the user arrive in the event's `m.mentions.user_ids`. A connector names the user
  there when someone mentions them, and bridgev2 adds the sender of a replied-to message, so a
  reply to the user's message counts too. This applies to Slack, Discord, Telegram, Messenger,
  Instagram, Google Chat and Matrix. A mention of the whole room (`@room`, `@channel`, `@here`,
  `@everyone`) does not count. The item is marked as mentioning the user, which affects
  [notifications](#notifications) and the [hub](views.md#hub-list).
- **Polls** are one timeline item each, showing the question, the options and the live results
  that arrived:
  - The poll start is either a `poll.start` event or a message that carries one. WhatsApp and
    Signal send the message form, and the item is summarized as "Poll: <question>".
  - Each vote (`poll.response`) belongs to its poll, like a reaction. A voter's latest vote counts,
    and an empty vote withdraws it.
  - A newer snapshot of the poll is an `m.replace` of its `poll.start`. Meta sends one on every
    change. It updates the options in place, is never a new item, and is not marked "edited".
  - A `poll.end` closes the poll.

  - Some networks report aggregate counts rather than each vote. These arrive as
    `io.most.poll.results` (total voters, closed, and per option its count and whether the user
    chose it), on the poll message or on a quiet edit of it, and set the poll's results.
  - **Telegram:** `mux`'s fork puts the poll's structure and Telegram's results on the poll
    message. It applies each `UpdateMessagePoll` as such an edit.
  - **Signal:** the fork delivers poll ends.
  - **Discord:** mautrix-discord drops messages that hold only a poll. `mux` queues those itself
    from the discordgo gateway observer, under the same message ID, with any results Discord
    included. Discord's per-vote gateway events are not used.

  Votes, snapshots and result edits never notify or count as unread. Results show only what the
  network delivered; `mux` never votes or opens a poll to fetch results.
- **Typing** arrives as `MarkTyping` from a ghost. It is not stored; the core passes it to the UI
  as an event that expires after the connector's timeout (see [Typing indicators](#typing-indicators)).

### Channel threads

Native message-root threads keep the parent message and replies in one conversation, with the
provider's root relation separate from a quoted reply. Mux opens the root and the replies already
synced to this device in a focused view. Opening a thread reads local history without requesting
provider history, marking the channel read, or sending a typing indicator. Thread replies also
remain in the channel timeline and search so previously visible messages stay reachable.

| Network | Mux thread support |
|---|---|
| Slack | The pinned bridge uses the parent message timestamp for replies in channels and DMs. **Reply in thread** starts or continues the native thread. |
| Discord | The pinned bridge maps a guild's thread channel to the parent message. Mux opens synced message-root threads and sends to that exact thread. The first reply can start a native thread where the guild permits it. Ordinary **Reply** still quotes the message in the channel. Discord DMs have no thread action. |
| Google Chat | The pinned bridge exposes threading according to the space or DM's features. Mux uses the root's native topic for an in-thread reply. |
| Matrix | Mux reads and sends the room's standard `m.thread` relation, including in encrypted rooms. |
| WhatsApp | Community Announcement Groups expose native replies to an announcement. Their connector encrypts and binds each reply to the original announcement. |
| Messenger | A community chat can expose an existing subthread. Mux sends only when its saved mapping ties the exact parent message to a native subthread of that chat. |
| Telegram | Forum topics are separate conversations in the pinned bridge. The **Topics** picker opens another synced topic in the same forum and account. Each topic keeps its own timeline and exact sending route. Telegram channel comments use a linked discussion group and are only exposed when the connector supplies a route for that group. |

Other connectors offer their own quoted replies where supported. A quote alone does not create
a Mux thread. This view does not provision new channels, browse remote thread directories, or add
a general backfill policy. [Slack threads](https://docs.slack.dev/messaging/retrieving-messages) ·
[Discord threads](https://discord.com/developers/docs/topics/threads) ·
[Google Chat messages](https://developers.google.com/workspace/chat/create-messages) ·
[Matrix specification](https://spec.matrix.org/latest/client-server-api/#threading) ·
[Telegram topics](https://core.telegram.org/api/forum) · [WhatsApp community announcements](https://faq.whatsapp.com/582420703681043)

### Typing indicators

Others' typing is shown wherever the network delivers it; the user's own typing goes out only
through `presence.MayBroadcast` (see [safety.md](safety.md#incognito-and-presence)), never in a
pending request, and only where the network's `TypingSend` capability is Yes. Each network's row in
`networks/capabilities.go` declares `TypingReceive` and `TypingSend`.

- An indicator lasts the connector's timeout and ends early on a stop event or when the typer's
  message arrives. A network that sends no stop simply lets it expire.
- The app sends "typing" at most every 4 seconds while the user types in the composer and
  "stopped" after a 5 second pause, when the draft empties or when the user leaves the chat while
  typing. Only the composer sends typing: no automated, assistant, MCP or background flow does.
  Connectors whose network needs a repeat repeat it themselves while typing lasts: Slack every
  5 seconds, Discord every 10 seconds as its own client does. X gets one notification per typing
  burst.
- Slack, Discord and X implement sending typing but leave `TypingNotifications` out of their room
  features. The core treats their chats as typing-capable (`typingWithoutRoomFeature`).

| Network | Others' typing | The user's typing |
|---|---|---|
| WhatsApp | composing, paused and recording | yes |
| Signal | yes | yes |
| Telegram | typing, recording and uploading | yes |
| Messenger, Instagram | yes, 5 to 6 seconds | yes |
| Google Messages | RCS only | RCS only, when the phone shows typing indicators |
| Google Chat | yes | yes |
| Slack | yes, 5 seconds | yes |
| Discord | yes, 12 seconds | yes |
| X | yes, 3 seconds | yes |
| LinkedIn | yes | yes |
| LINE | no: the connector bridges none; LINE's support is [unverified] | no |
| Matrix, Reddit | `m.typing` | yes |
| XMPP | XEP-0085 in 1:1 chats; none in group chats | 1:1 chats |
| Bonjour | XEP-0085 | yes |
| IRC | the IRCv3 `+typing` tag where the server relays it | where the server allows client tags |
| Steam | yes, 10 seconds | no |
| Bitchat, LocalSend, KDE Connect, Phone SMS, iMessage, email | no | no |
- **Edits from the network** arrive as `m.replace` events that name the edited message's part as
  their message meta. `localmx` gives each one an event ID of its own, from the edited message, the
  part and the edit's time, so it never collides with the message it edits and a re-delivered edit
  is stored once.
- **`com.beeper.dont_render_edited`** at the top level of an edit means the connector replaced the
  content for a technical reason (a message that decrypted late, an HD photo replacing its preview).
  The new content is shown, but the message is not marked "edited".

## Chat actions

Mute, mark unread and delete chat act on one conversation. They reach the network where the
connector supports them; otherwise they stay on this device, and the UI says so.

| Action | Matrix event | WhatsApp | Telegram | Messenger | Google Messages | LinkedIn | Slack | Discord |
|---|---|---|---|---|---|---|---|---|
| Mute, unmute | account data `com.beeper.mute` | network | network | this device | this device | this device | this device | network |
| Mark unread | account data `m.marked_unread` | network | this device | this device | this device | network | this device | this device |
| Delete chat | `com.beeper.delete_chat` | network | network | network | network | network | network (closes a DM; channels stay) | network (closes a DM) |

- Mute is always applied locally too: a muted conversation never notifies.
- Mark unread sets the conversation's unread count to at least one. Opening the chat clears it.
- Mark unread from a message keeps that message as the conversation's unread start and counts the
  messages from others from it. It reaches the network where mark unread does (as the whole chat
  marked unread; no network takes a start message), and stays on this device otherwise.
- Delete chat deletes the conversation on the network, then removes it and its history from this
  device. In a group, the network also makes the user leave it (WhatsApp, Messenger, Telegram basic
  groups); the confirmation says so. If the network rejects it, nothing is removed and the UI shows
  the error. A new message in a deleted chat starts it again.
- Where the connector cannot delete a chat (some Telegram topics and channels), Delete chat removes
  it from this device only, and the confirmation says it stays on the network.
- Archive belongs to the hub (see [views.md](views.md#archive)); archiving in `mux` never reaches a
  network. A network's own pins and archives come in and act on the hub only when they change on the
  network (see [views.md](views.md#network-pins-and-archives)). `mux` asks the connectors for
  `m.favourite` (pinned) and `m.lowpriority` (archived) through bridgev2's `only_bridge_tags`, and
  WhatsApp reports its archived chats as `m.lowpriority`.
- A chat's mute on the network follows every change the connector reports, not only at creation
  (bridgev2's `mute_only_on_create` stays off), except where a network section says otherwise.

#### Chat state

Room state that the connectors send but that is not a message is kept and shown in
[Chat info](views.md#chat-info): the topic (`m.room.topic`), pinned messages (`m.room.pinned_events`),
the disappearing timer (`com.beeper.disappearing_timer`) and admins-only sending (power levels whose
`events_default` is above the default user level). This covers every bridgev2 network and the IRC
topic, Matrix rooms and XMPP group chats. None of the pinned connectors sends a pinned-message list
yet; their pins appear as pin notices in the timeline, and Chat info lists pins once a connector
sends `m.room.pinned_events`.

For a verified Telegram direct chat, Mux changes the native after-send history timer through the
linked account and shows the confirmed setting. Other routes can show timer state reported by the
network. The control stays disabled where Mux cannot verify that participants share the expiry.

Group membership follows `m.room.member`: only a joined member is a participant of the
conversation. Someone invited who has not joined, or who asked to join (`knock`), is not; one who
leaves, is removed or is banned stops being one. A non-join membership event removes an existing
participant without creating a new identity.

#### Message encryption

Chat info can confirm end-to-end encryption for ordinary linked Signal and WhatsApp direct and
group chats, a Messenger thread designated for the connector's encrypted transport, and a Matrix
room whose saved encryption state specifies Megolm. Mux uses those networks' native encryption.
The read uses the exact signed-in account and chat. Missing evidence shows encryption as
unconfirmed on supported networks. Archived and mirrored history cannot prove that a local
provider route is encrypted. X and LINE keep their existing provider behavior and have no
confirmed chat status here.

The status describes the provider route for message content. It does not describe older messages,
identify verified recipient devices, or extend provider encryption to stored copies, archives or
Device Sync.

#### Block and report spam

Blocking on a network is separate from **Block in mux**, which only silences a person on this device
(see [people.md](people.md#hiding-blocking-and-forgetting)). Each network-side action below is
logged in the person's action history (see [data-model.md](data-model.md#person-marks)).

In a direct chat, the header menu's **On <network>** group can block or unblock the exact other
account on WhatsApp, Telegram, Google Messages, Signal, Messenger, Instagram, LINE, Discord, X (its
DMs only) and XMPP (where the server supports XEP-0191 blocking), and ignore them on Matrix and Steam. The
connector must be signed in on the account that owns that chat in the active profile. The
same person's chats on other accounts stay as they are. Mux keeps the chat and its history after a
block. The menu uses the block state known by the connector. See
[people.md](people.md#on-the-network) for every network's actions.

**Block and report…** blocks the sender and files the network's spam report together, on Google
Messages, Telegram (`messages.reportSpam`), Signal (its spam message-request response) and
Instagram (the web client's delete-thread mutation with its "move future requests to spam" flag).
The confirmation names what the network may receive and do: Google Messages may share message and
sender details, Telegram and Signal report the chat, and on Instagram the thread is deleted and the
person's future message requests go to spam. If Instagram blocks but does not take the report, the
person stays blocked and the error says so. WhatsApp, Messenger, LinkedIn, LINE, X and Discord reports
stay in their own apps. Mux shows an error for an unconfirmed result and leaves another attempt to
the user.

**Remove from Telegram contacts** (`contacts.deleteContacts`), **Remove friend** on Discord
(`RelationshipDelete`) and Steam (`removeFriend`), and **Remove from contacts** on XMPP (a roster removal) remove the
connection on the network and keep the chat. A remove is never offered for Facebook, Instagram,
LinkedIn or X.

Message actions that stay on this device:

- **Delete for me** removes one message and its reactions and edits from this device. Others still
  see it, and it is not deleted on the network.
- **Forward** sends a copy of a message's content to another conversation as a new message: text,
  or the same media file. No network forwards natively through bridgev2, so the copy carries no
  "Forwarded" label.
- **Info** shows what the store knows: when it was sent, its status, and the network and account.

## Chat customizations

Networks let people dress up a chat: a theme or colour, a quick-reaction emoji, nicknames for the
people in it, and custom emoji and stickers. mux shows the customizations a connector delivers,
read-only. Changing them stays in the network's own app. Each network's `chat_customization`
capability says which reach mux, or why none do (see [networks.md](networks.md#capabilities)).

The core keeps a chat's customizations as the room state `io.mux.chat_customization`, beside the
rest of its [chat state](#chat-state), and passes them to the UI with the conversation's features
(`customization`, see [core-api.md](core-api.md)). A connector update that carries no
customization leaves the stored one as it is; one that carries the chat's member list replaces its
nicknames.

| Customization | What mux shows |
|---|---|
| Theme or chat colour | The chat screen's background takes a light wash of the theme's colours, as a gradient when the theme has several, and the user's own bubbles take its bubble colour. Text keeps at least 4.5:1 contrast against both. **Use network theme** in the chat menu turns it off for that chat (see [views.md](views.md#chat-menu)). mux downloads no theme background image. |
| Quick reaction | The chat's own emoji (Messenger's replacement for 👍) takes the first place in that chat's quick-reaction row. A chat emoji that is only an image leaves the row unchanged. |
| Nicknames | A nickname set in the chat names that person on their messages in that chat. The person's name elsewhere does not change. |
| Per-message profiles | A message that carries a per-message profile (`com.beeper.per_message_profile`) shows the name and picture supplied for that message, such as a Discord server nickname and avatar or a webhook profile. A nickname set in the chat wins for the name. The sender profile still opens the same person. |
| Channel pictures | Discord guild channels use the server icon. Slack channels and group DMs use the workspace icon. |
| Custom emoji in reactions | A reaction whose key is an image (`mxc://`) shows that image in the reaction chip, sized like an emoji. It never shows the raw URI. Until the image loads, or when it cannot be decoded, the chip shows the reaction's shortcode (`com.beeper.reaction.shortcode`, such as `:party:`), or ◻ without one. Animated custom emoji move (see "Animated emoji and stickers" below). |
| Custom emoji in text | An `<img data-mx-emoticon>` in a message's `formatted_body` replaces its alt text in the message, in order, with the image at text height. A translated or transcribed text keeps plain alt text. |

### Animated emoji and stickers

Custom emoji in reactions and text, and stickers, play their animation in a loop:

- An animated GIF or WebP plays with the platform's image decoder.
- A Lottie animation plays with the bundled Compose Lottie renderer (compottie). This covers a
  Telegram animated sticker or custom emoji (TGS: gzip-compressed Lottie JSON,
  `application/x-tgsticker`) and a Discord Lottie sticker (`application/json`). Lottie expressions
  stay off. A TGS larger than 4 MB once decompressed is not played.
- Telegram video stickers (WebM) play like a looping silent video.
- With the system's animations turned off (Android's animator duration scale at 0) or Battery
  Saver on, each one shows its first frame instead. A Lottie animation shows its first frame then
  too.
- An animation that cannot be decoded shows the shortcode or alt text, as an emoji that has not
  loaded does.

Animation files are the blobs the connector uploaded, counted with retained media like the images
below. Decoded Lottie animations stay in a bounded in-memory cache of 32 animations.

Custom emoji images are the files the connector already uploaded with the event. They live in the
blob store with other chat media, once per content hash, and Storage counts their bytes with
retained media. The app keeps decoded images in its bounded in-memory image cache. Bridged images
cannot be fetched again from the network on demand, so they are not evictable cache.

### Messenger and Instagram

- **Messenger** thread rows carry the chat's theme ID, its outgoing bubble colour and its emoji,
  and participant rows carry each member's nickname. The Meta fork passes them to the core through
  a read-only observer (`chatcustom.Observer`), from the thread rows the existing sync already
  delivers. It sends and requests nothing.
- Messenger's theme colours (the gradient and text colours) come from the theme rows
  (`upsertTheme`, `upsertGradientColor`) in the same sync. The core keeps them for the account as
  source state `meta.theme.<id>`, so a theme seen once applies to every chat that uses it. Until a
  theme's row arrives, the bubble colour alone tints the chat. Whether a regular sync sends theme
  rows, or only Messenger's theme picker does, is **[unverified]**.
- Colours are LightSpeed integers. mux reads one as `0xAARRGGBB` when it has an alpha byte and as
  opaque `0xRRGGBB` otherwise. **[unverified]** until checked against a live chat with a known
  theme.
- A theme change Messenger reports only through `updateThreadTheme`, without a new thread row,
  shows at the chat's next thread sync. That row's fields are not decoded **[unverified]**.
- **Instagram** thread info carries nicknames, which mux shows. The thread query of mux's Instagram
  connector includes no theme or chat emoji, so Instagram chats keep the default look.

### Telegram

- A group's or channel's chat theme reaches mux from the full chat info the connector already reads
  (`theme_emoticon`). Our Telegram fork resolves the emoticon through the account's chat theme
  catalogue (`account.getChatThemes`), read at most once per session and again an hour after a
  failed read. mux uses the theme's day settings: its wallpaper's colours wash the chat, and the last
  of its message colours is the user's bubble colour. A channel's own wallpaper colours win over its
  theme. A wallpaper image or pattern is not downloaded.
- A full chat read without a theme or wallpaper clears the stored one.
- A direct chat's theme and wallpaper are in the other user's full profile, which the connector
  does not read. mux reads it with one `users.getFullUser` request only when the user opens that
  direct chat in mux. It reads each person at most once a day per account: a stored look newer than
  24 hours, or an attempt earlier in the session that failed, skips the request. The request never
  runs during sync, backfill or in the background. It goes through the same pacing as the profile
  bio read (one Telegram profile read at a time, at least 10 seconds apart, none during a flood
  wait), and a refused or paced request leaves the chat as it is. The theme resolves through the
  same catalogue as for groups, and the user's wallpaper colours win over the theme.
- Peer name colours and emoji statuses stay in Telegram.

### Custom emoji per network

- **Telegram** custom and premium emoji arrive in text as `data-mx-emoticon` images and in reactions
  as the emoji's image. A paid ⭐ reaction is skipped instead of failing the message's whole reaction
  sync (our Telegram fork).
- **Discord** server emoji, including animated ones, arrive in text and reactions the same way.
  Server nicknames arrive with each message as its per-message profile, so a message shows the
  name its sender had in that server.
- **Slack** workspace custom emoji arrive in reactions as images with their shortcode, and in text as
  `data-mx-emoticon` images.
- **LINE** reactions arrive as images with their shortcode.
- **Google Chat** custom emoji reactions arrive as images where the connector uploads one
  **[unverified]**.

## Sending media

The user can send media, a location, a contact card or a calendar event in any chat whose network
takes it. Each is sent only after the user picks or records it and taps Send.

- The app copies the picked file into the core's blob store, and the core sends a Matrix event whose
  `url` is that blob (`mxc://most.local/…`). bridgev2 hands the connector the file through
  `localmx`'s `DownloadMedia`, the same path forwarding uses.
- The core reads the connector's room features (`RoomFeatures.File` and `LocationMessage`) and offers
  only the kinds the network takes. Before sending, it applies the same checks bridgev2 does: the
  kind exists, the file type is not rejected, and the size, duration and caption fit. A file that
  fails gets an error and is not sent; it never appears as a failed message.
- When Send submits a photo or video to a linked chat, Mux checks the file and the selected
  conversation's current media limits. A compatible original within those limits goes through
  unchanged. If needed and supported by that chat, Mux makes a local, smaller still image or
  H.264/AAC MP4 video, checks that the result fits, and submits it through the same chat. The
  copy preserves orientation and aspect ratio and keeps the video's sound. An image with
  transparency keeps it when the route supports PNG. Animated images, documents and files
  sent through **File** keep their original format and bytes. Mux reports files it cannot fit
  in the composer. It does not send them as another kind or over a different account.
- The pinned Messenger connector allows 8 MB for photos and 25 MB for videos on its ordinary
  transport, and advertises up to 100 MB per attachment for encrypted conversations. Its
  encrypted video message also needs a preview drawn from the actual clip. The pinned
  WhatsApp connector advertises a 2,000 MiB ceiling and supplies its own media format
  capabilities. These are the connector's reported limits. The native apps' own upload
  settings and limits differ.
- A chat with no conversation yet (a "new chat" channel, see
  [views.md](views.md#reply-channel)) offers what the network takes in a 1:1: the room features of
  one of the account's existing 1:1s, or the connector's 1:1 features when it has none. The same
  applies to a chat whose own features are unavailable (its account is not connected) or list
  nothing. Sending there first starts the 1:1, then sends the file.

| Kind | Matrix event | Sent as |
|---|---|---|
| Photo (camera or gallery) | `m.image`, caption in `body` with `filename` | the picked file, or a locally fitted photo |
| Video | `m.video` | the picked file, or a locally fitted MP4 |
| GIF | `m.video` with `fi.mau.gif` (MP4), or `m.image` (`image/gif`) where the network takes it | the picked file |
| Voice note | `m.audio` with `org.matrix.msc3245.voice` and `org.matrix.msc1767.audio` (duration, waveform) | recorded on the device: Ogg Opus (48 kHz mono, 32 kbit/s) where the chat's voice kind takes `audio/ogg`, else AAC in MP4 (`audio/mp4`) where it takes that; a chat whose voice kind takes neither cannot be sent a recorded voice note |
| Audio file | `m.audio` | the picked file |
| Document or file | `m.file` | the picked file |
| Sticker | `m.sticker` | a sticker the user received before |
| Location | `m.location` with `geo:` URI, the place's name or address in `body` | the current position, or a point picked on a map |
| Live location | Telegram (outside the connector) and Matrix (MSC3489 beacons), see [location-sharing.md](location-sharing.md#sending) | the moving position for 15 min, 1 h or 8 h, or until stopped on Telegram |
| Contact card | `m.file`, `text/vcard` | a `.vcf` built from one picked phone contact |
| Calendar event | `m.file`, `text/calendar` | an `.ics` built from a calendar event or the quick form |

- No connector sends a native contact or calendar message from Matrix, so contact cards and
  calendar events arrive as files.
- Stickers and GIFs the user has received are offered again in the picker, newest first, so they
  can be sent without a file. Sending one points at the same stored file. bridgev2 has no API for a
  network's sticker packs, so only received stickers are offered.
- A received GIF is a looping video marked `fi.mau.gif`, `fi.mau.loop` or `fi.mau.autoplay`, or an
  image of type `image/gif`.

Live locations, what each connector bridges of them and where mux sends them, are in
[location-sharing.md](location-sharing.md).

### Maps

Locations use OpenStreetMap, with no account, key or cost:

- The map picker and the location previews draw OpenStreetMap's standard raster tiles
  (`tile.openstreetmap.org`) in the app's own small map view. Following the tile usage policy, every
  request sends a `User-Agent` naming the app, tiles are cached on the device for at least seven
  days, and nothing is downloaded ahead of what is on screen. This suits one person's use. For
  heavier use, a tile provider's free tier (MapTiler or Stadia Maps) would need a key that the user
  creates; none is used now.
- The Mac Map and location views use the same HTTPS tiles. On Mac, successfully decoded tiles
  are kept in the user's mux cache and reused for seven days before a refresh. Previously viewed
  tiles can still draw if a refresh fails. The small contact profile previews use the local cache
  only. An uncached area needs an internet connection, and there is no offline area download.
- Address search and the address of a picked point use Android's built-in `Geocoder` (on the
  device, through Google Play services, free). Where it has no result, Nominatim
  (`nominatim.openstreetmap.org`) answers instead, at most one request per second, with the same
  `User-Agent`, and only when the user searches or stops moving the map.
- The Google Maps SDK would need an API key and a cloud project, so it is not used.

### Albums

Photos and videos sent together show as one album. What the pinned connectors pass on:

- **WhatsApp** sends an album as a notice ("Sent an album with 3 images:") followed by the photos and
  videos as separate messages; the link from each to the album is not bridged. The notice marks the
  start of an album and is shown as part of it.
- **Signal** and **Messenger** send several attachments in one message; the connector bridges each
  as its own event with the same time.
- **Telegram** does not bridge its media-group id.

So `mux` groups them itself: at least two photos or videos in a row in one conversation, from one
sender, each within 60 seconds of the one before, with no other message between them. A caption on
the first or the last does not break an album, and nor does a WhatsApp album notice just before it.
Stickers and GIFs never join an album.

### Link previews

- When the network sends a preview with a message, the connector bridges it as
  `com.beeper.linkpreviews` (MSC4095): the link, its title, description, site name and picture,
  which the connector uploads into the blob store. `mux` shows these previews as they are; they
  cost nothing extra, as the network made them.
- For a link without one, `mux` can fetch the page's OpenGraph tags (`og:title`, `og:description`,
  `og:image`, `og:site_name`) on the device. This is **off by default**: fetching tells the site
  this phone's IP address and that someone received the link. A Privacy setting turns it on.
- Fetching stays off while Incognito is active and in Bitchat chats. Only `http` and `https` pages are fetched, with the app's `User-Agent`, reading at
  most the first 256 KB, and each result is cached on the device for a week.
- YouTube links show a video card with the video's thumbnail; the thumbnail comes from YouTube
  (`i.ytimg.com`) only when fetching is on.

### GIF search

GIF search is optional. It appears in the picker's GIFs tab once the user enters a Giphy API key
there; the key is kept in the core's settings. Without a key, the tab offers the GIFs the user
has received. To get a key, the user signs in at developers.giphy.com, creates an "API" app, and
copies its key; the free tier is enough for one person. The core never creates one.
- Voice notes stay under the network's maximum duration; recording stops at it.

## Incognito

Incognito applies to the normal inbox and conversation views. The global switch affects all
chats. **Always use Incognito** keeps it active for a selected native conversation even when the
global switch is off. A merged row keeps the choice per constituent conversation.
Incognito has three global controls: **Suppress read receipts**, **Suppress typing indicators**,
and **Show Send receipts now**. The suppressions apply while Incognito is active, including when
opening a chat from a notification. Opening a conversation always clears its local unread mark.
The scope of a read and the message it points to stay with that conversation and account.

With receipts suppressed, a local read records the covered incoming message on this device.
**Send receipts now** explicitly sends the latest covered receipt for the open chat. Switching
Incognito or its options does not flush previously withheld receipts. Typing resumes with the
next composer edit after suppression ends. A confirmed outgoing post
from Mux sends a receipt through the same account for incoming messages that were present before
the post in that conversation, including in Incognito. Failed or pending sends, reactions, edits,
deletions, drafts and scheduled posts waiting to send cannot trigger that receipt. A repeated
acknowledgment and unrelated conversations cannot advance it. Mux's bridge integration handles
this rule after confirmation. Logins that lack a receipt capability have no receipt action.

A read receipt that cannot reach the provider, for example while its account reconnects, stays
owed for that conversation and account. Only the latest owed position is kept. Mux sends it when
the account is connected again, or with the next read of that conversation. The Incognito policy
is checked again at that moment: a receipt Incognito would then withhold is dropped, not sent.

A pending message request sends neither reads nor typing. Email normally synchronizes IMAP
`\Seen`. Link preview fetches remain off in Incognito. The core does not send bridgev2
`ChatViewing`. A provider may still show independent presence, such as Telegram's online and last
seen information, while the session is connected.

Some networks reveal reads in other ways:

- Messenger marks a chat read when the user sends anything in an end-to-end encrypted chat, but not
  in a normal chat.
- Matrix reveals reads only through receipts: public `m.read`, or `m.read.private` with Private read
  receipts on.

## Networks and priorities

| Priority | Network | Connector | Notes |
|---|---|---|---|
| **P1** | Messenger | mautrix-meta | The busiest network, with the highest checkpoint risk |
| **P1** | WhatsApp | mautrix-whatsapp | Each install uses one of the 4 linked-device slots |
| **P1** | Telegram | mautrix-telegram (Go) | The safest network and the debug target |
| **P1** | Google Messages (SMS, MMS, RCS) | mautrix-gmessages | See below |
| **P1** | LinkedIn | mautrix-linkedin | Pure Go; pulled forward from P2 at the user's request. See below |
| **P1** | Slack | mautrix-slack | Pure Go; pulled forward from P2 at the user's request. See below |
| **P1** | Reddit | `mux`'s own `reddit` connector (Matrix client) | Reddit Chat is Matrix; P1 at the user's request. See below |
| **P1** | Matrix (any homeserver) | `mux`'s own `matrix` connector (Matrix client, mautrix-go `crypto` with goolm) | The user's real Matrix accounts, with end-to-end encryption; at the user's request. Signs in with a username, Matrix ID or email and password, or single sign-on. Not `localmx`. See [matrix.md](matrix.md#login) |
| **P1** | Signal | mautrix-signal | Links the Rust `libsignal-ffi`; pulled forward from P2 at the user's request. See below |
| **P1** | Discord | mautrix-discord (`megadiscord` bridgev2 port, one pinned commit) | Pure Go; pulled forward from P2 at the user's request. ToS risk; the port is unreleased. See below |
| **P1** | X (Twitter) DMs | mautrix-twitter (one pinned `main` commit) | Pure Go, with X Chat end-to-end encryption; pulled forward from P3 at the user's request. Suspension risk. See below |
| **P1** | Instagram (DMs) | mautrix-meta's `igconnector` (mautrix-instagram) | Pure Go, in the module Messenger already uses; P1 at the user's request. Meta checkpoint risk, no E2EE. See below |
| **P1** | IRC | `mux`'s own `irc` connector (ergochat/irc-go) | Direct servers (Libera.Chat, OFTC, any other) or the user's bouncer (soju, ZNC); P1 at the user's request. See [irc.md](irc.md) |
| **P1** | LINE | Beeper's `beeper/line` (one pinned `main` commit) | Pure Go, MIT; pulled forward from P3 at the user's request. One desktop-class session, unofficial-client risk. See below |
| **P1** | Google Chat | Deniel9204/mautrix-googlechat (community, one pinned `main` commit) | Pure Go, AGPL; pulled forward from P3 at the user's request. The cookies are the whole Google account's session, kept only in the secret store; account-lock risk. See below |
| **P1** | XMPP (Jabber) | keplersj/mautrix-xmpp (community, one pinned release) | Pure Go on mellium.im/xmpp; P1 at the user's request. No OMEMO yet. See [xmpp.md](xmpp.md) |
| **P1** | Bonjour chat (link-local XMPP) | `mux`'s own `bonjour` connector | mDNS and direct streams on the Wi-Fi, only while the app is open by default; P1 at the user's request. See [xmpp.md](xmpp.md#bonjour-chat) |
| P3 | Google Voice | mautrix-gvoice | Needs Electron; maybe Mac-only with a bundled runtime |
| P3 | Teams | beeper/teams | Personal accounts only |

## Starting chats and groups

`mux` starts 1:1 chats and creates groups only when the user taps the action that does it (see
[views.md](views.md#new-conversation) and [views.md](views.md#reply-channel)). The core uses
bridgev2's own provisioning paths, so every connector behaves the way its upstream bridge does:

- **1:1 chats** go through `IdentifierResolvingNetworkAPI.ResolveIdentifier` with `createChat`, via
  bridgev2's `provisionutil.ResolveIdentifier`. The identifier is the identity's ghost, so a
  connector that implements `GhostDMCreatingNetworkAPI` (WhatsApp) uses `CreateChatWithGhost`.
  Google Messages user IDs are per-login participant IDs, so for Google Messages the identifier is
  the identity's phone number.
- **Groups** go through `GroupCreatingNetworkAPI.CreateGroup`, via `provisionutil.CreateGroup`.
  Google Chat uses its advertised named Space type. Google Messages can also create a
  group from the selected recipients’ verified phone numbers. Each route is checked against
  the selected account and active profile before creation.
- The resulting portal reaches `localmx` through `CreateRoom` like any other portal, and becomes a
  conversation.
- **Contact lists and user search** use the same provisioning paths: `provisionutil.GetContactList`
  (WhatsApp, Telegram, Google Messages) and `provisionutil.SearchUsers` (WhatsApp, Telegram,
  Messenger, LinkedIn, Slack). bridgev2 updates each result's ghost, so `localmx` writes it as an
  identity without a conversation (see [directory.md](directory.md)).
- What each network supports comes from the connector: whether its login client implements the
  interface, and the `Provisioning` capabilities in `GetCapabilities()` (`CreateDM`, and per group
  type the participant minimum and maximum and whether a name is required). The UI hides or
  explains anything unsupported.

LinkedIn opens existing chats and sends composed messages in mux. Start new LinkedIn direct chats
and groups in LinkedIn, because the pinned connector creates them by posting a preset message.

Group limits differ by connector. Messenger and Google Messages groups need at least 2 other
people, Telegram groups need a name, Signal groups need a name of at most 32 characters, and Slack
groups are group DMs with 2 to 8 other people. `mux` never creates Slack channels.
Reddit starts no chats or groups in `mux` (see
[Reddit](#reddit-p1)). Discord starts 1:1 chats only with the user's Discord friends and creates no
groups (see [Discord](#discord-p1)). LINE groups need a name of 1 to 50 characters and at least one
other person (see [LINE](#line-p1)).

## WhatsApp status and About

The exact WhatsApp `status@broadcast` portal supplies [stories](graph.md#stories-and-statuses)
for the accounts that already receive them. It is kept out of chats and notifications. A status
quoted or shared in an ordinary chat stays in that chat. Statuses WhatsApp queues and delivers on
reconnect use the same route and expire 24 hours after their original posting time. The linked
connector exposes no supported way to enumerate all missed Statuses.

When the connected account receives a WhatsApp About update for a known identity, the contact
profile and chat header show that About under the person's name. A newer update replaces it and a cleared
value hides it. The linked-device update has no expiry field, so mux stops showing WhatsApp
About 24 hours after its source timestamp, including in an open header. Expiry or a clear never
reveals an older value. A one-to-one chat shows only About received by that chat's account.
The merged contact uses About received by the active profile's accounts. Opening a chat or
contact makes no WhatsApp About lookup. Story captions and About are separate provider fields.

## Contact presence

The hub strip's online tier (see [Pinning](views.md#pinning)) shows people a connected account
currently reports as online. [Incognito and presence](safety.md#incognito-and-presence) decides
when mux may announce the user's own presence. Others' presence is read whenever it arrives,
including in Incognito. Presence is shown only for identities mux already knows on the active
profile's receiving accounts. Only *online* counts. Every network's idle, away, busy, do not
disturb, invisible, recently and offline states count as not online.

| Network | Receive | Broadcast | Source and notes |
|---|---|---|---|
| WhatsApp | Requires own broadcast | Yes | Outside Incognito, while the app is in the foreground, mux sends *available* on the linked session. It then subscribes to up to 50 contacts from the account's most recent one-to-one chats, at most once every 10 minutes per account, and again on resume. `available` counts as online. `unavailable` and last seen do not. Backgrounding or Incognito sends *unavailable* and stops new subscriptions. Updates WhatsApp still delivers are kept. If the user's own **Last seen and online** privacy is Nobody, WhatsApp sends no one's presence, and the tier shows no WhatsApp contacts |
| Messenger / Facebook | Passive | No | LightSpeed `deleteThenInsertContactPresence` rows on the existing socket. Active until the row's expiry or a newer row. `truncatePresenceDatabase` clears the account's presence. The active status value is **[unverified]** |
| Telegram | Passive | No | `updateUserStatus` and the status of each full user that arrives with an update batch, on the existing session. An explicit `updateUserStatus` in the same batch wins. `userStatusOnline` counts until its `expires` time. Recently, last week, last month, offline and hidden states do not. Min users and users without a status leave presence unchanged |
| Discord | Passive | No | Friend `PRESENCE_UPDATE` on the linked gateway (see [Discord](#discord-p1)). `online` only |
| Steam | Passive | No | Persona state from the connected friends session. `Online` only. In-game friends appear as statuses |
| XMPP | Requires own broadcast | Yes | Roster contacts' presence, which the server sends only to a session that announced itself available. Outside Incognito mux stays available, in the background too, because XMPP delivers messages only then (see [XMPP](xmpp.md#receipts-typing-and-incognito)). Any available presence counts as online, whatever its show value, until unavailable, a new session, or 12 hours. In Incognito the session is quiet and no presence arrives |
| Matrix | Passive | No | `m.presence` in sync, which stays `set_presence=offline`. `online` counts for 30 minutes or until a newer event. `unavailable` and `offline` do not |
| Instagram | No | No | The Instagram connector receives no contact presence |
| Others | No | No | No presence from the linked connector |

Messenger and Telegram presence lives in memory and is lost on restart. A Messenger row without an
expiry stops counting 15 minutes after it arrives unless a newer row confirms it. The mux fork of
mautrix-meta exposes the rows through a read-only `PresenceObserver` on the connector. The
WhatsApp connector sets the user *unavailable* when it connects, so mux sends *available* again
after a reconnect while the app is in the foreground.

A row kept in memory that reaches its expiry leaves the online tier at that moment. Core sets one
in-process timer for the earliest expiry and announces the change when it fires. The timer runs only
while Core is awake and never wakes the phone, so an expiry that passed during sleep is announced
after the next wake.

## WhatsApp LIDs

WhatsApp names some users by a LID (`lid-<n>` ghosts) instead of their phone JID, so one WhatsApp
account can appear as two identities. The connector's `whatsmeow_lid_map` table pairs each LID with
its phone number. The core reads it, without writing, to give a LID identity the phone key of its
pair (see [people.md](people.md#keys)), so the two identities auto-merge and show as one.

## WhatsApp messages waiting for decryption

When WhatsApp cannot decrypt a message yet, mautrix-whatsapp bridges a placeholder: an `m.notice`
whose content carries `"fi.mau.whatsapp.undecryptable": true`, with the body "Decrypting message
from WhatsApp failed, waiting for sender to re-send…" and a "learn more" link. The sender's phone
re-sends the message on its own, and the connector then replaces the placeholder with an `m.replace`
edit that carries `com.beeper.dont_render_edited`.

- **A pending placeholder** is stored as an item of kind `pending` with the text "Waiting for this
  message from WhatsApp". The timeline shows it as a quiet system line where the message will be,
  not as a bubble from the sender, and never shows the connector's notice or its link.
- **It stays silent while pending.** It does not notify, does not count as unread, does not move the
  thread's last activity, is not the hub preview, and is not the message a read receipt is sent for.
  It cannot be replied to, reacted to, forwarded or translated.
- **When the real message arrives** (the `m.replace` edit of a pending item), its content replaces
  the placeholder in place: the item becomes a normal `message` with the real content, media and
  text, at the placeholder's position in the timeline. It is then handled as a new incoming message:
  it counts as unread, moves the thread's last activity to the message's time, becomes the hub
  preview when it is the newest, and notifies when it arrives live, whatever its age, because the
  user has not seen it yet. It is not marked "edited". The user's own message decrypted late (sent
  from another device) is shown the same way but never notifies or counts as unread.
- **View-once messages** use the same marker with a different body ("You received a view once
  message…"). `localmx` tells them apart by the body: one that mentions "view once" is a view-once
  notice, anything else with the marker is a pending placeholder. A view-once message can only be
  opened on the phone and never arrives as content, so it is a final `message` item shown as a quiet
  system line, "View once message: open WhatsApp on your phone to see it". It is a real message
  from that person, so it notifies, counts as unread, bumps the thread and is the preview like any
  other message. One the user sent from another device reads "View once message sent from another
  device".
- Placeholders stored before `localmx` knew the marker are converted when the core starts: their
  kind and text change, but the unread count they already added stays.

### WhatsApp messages with only delivery metadata

If the connector reports an unknown message and its retained WhatsApp event contains only message
context, the timeline shows **WhatsApp message unavailable**. The item keeps its own timestamp
and reactions. Nearby photos stay in their own stack. Other unsupported WhatsApp messages keep
their connector notice.

## Facebook Marketplace

Messenger delivers Marketplace chats as group portals with the thread type Marketplace (`5`) under
the parent portal `-12`.

- `mux` classifies them as Marketplace threads (see [views.md](views.md#marketplace-threads)) by
  reading the portal's thread type and parent from bridgev2's `portal` table, without writing.
- bridgev2 logs "Failed to create parent portal" for these chats, because the `-12` parent is not a
  real thread. It is harmless upstream behaviour, and `mux` leaves it alone.
- Marketplace offers ("Saber offered you CA$250"), shipping updates, "marked as sold" and other
  system cards arrive from mautrix-meta as XMA cards. Their text is in the event's
  `com.beeper.meta.full_post_title` and `com.beeper.meta.caption_body_text` fields, and the body
  holds the listing photo's file name or the card's link. `localmx` uses the card's title and
  caption as the item's text, so the card is shown, searched and notified like a message.
- Accept, Decline and other card buttons work only in Messenger itself: mautrix-meta does not bridge
  them, and `mux` never accepts or declines anything. A card shows its title and caption with
  **Open in Messenger**, which opens the chat at `https://www.messenger.com/t/<thread>/`; an offer
  says "Open in Messenger to accept or decline".
- Messenger admin messages without a card (people joining or leaving) are dropped by mautrix-meta
  itself and never reach `mux`. Notices that do arrive (`m.notice`) are stored and shown like
  messages.

## Notifications

One policy decides whether an incoming item notifies, whatever path bridgev2 delivered it on: a live
message, a forward batch, the first messages of a new chat (bridgev2 backfills them when it creates
the portal and drops the live copy), or the catch-up after a reconnect.

- It notifies when it is from someone else, unread (the network did not report it read), not
  history from before the conversation's oldest message, and less than an hour old.
- Backward history and anything older than an hour never notify. A message already stored never
  notifies again.
- A fresh reaction from someone else to the user's own message in a chat counts once as unread
  activity and can notify through the same chat notification policy. A thumbs-up on a photo reads
  “liked your photo”; other reactions name the kind of item and may show the emoji. The reaction
  remains attached to its message in the timeline. Own reactions, backfill, repeated deliveries,
  replacements of an existing reaction and removals do not add unread activity or notify. Reading
  the chat clears the reaction activity together with its other unread activity. The notification
  contains no quoted message text or copy of the photo.
- Only the user's mute silences a chat: a mute set in `mux`, or the chat's own mute on the network.
  Archiving in `mux` does not silence it, because a new message unarchives the thread (see
  [views.md](views.md#archive)).
- A message that [mentions the user](#message-features) or replies to them notifies through the
  chat's own mute, as on the networks themselves; this matters for Slack channels and Discord
  guild channels, which start muted. A muted account or a muted profile still silences it.
- A chat that the network deleted or moved out of the inbox (bridgev2's `DeleteRoom`) comes back to
  the hub with its next message, which notifies. An email thread out of the Inbox stays silent.
- A pending message request (bridgev2's message-request flag on the portal) never notifies as a
  message; its first message is announced once, quietly, as a new request (see
  [requests.md](requests.md#notifications)).
- A message that notifies carries the reply suggestions for its notification (see
  [suggested-replies.md](suggested-replies.md)): whether the system may add its own smart replies
  and actions (on by default), the learned suggestions that clear the confidence threshold (also
  on by default), and the Reply action's note when a successful post can release a read receipt
  in Incognito. Suggestions are computed only for the notification.

### Profiles and notifications

A message that passes the rules above is then delivered by the profiles its conversation is in (see
[views.md](views.md#profile-notifications)):

1. Each of the conversation's profiles (usually one; two or more while it is ambiguous) has a level
   right now, from its setting, its timed mute and its schedule: **loud**, **silent**, **summary**
   (held for the profile's summary) or **off**.
2. **The most permissive level wins:** loud, then silent, then summary, then off. A colleague who is
   also a friend still rings in the evening when Personal allows it, even though Work is outside its
   hours.
3. **Quiet hours are a ceiling** over the result: during quiet hours a message is at most silent, or
   held for the quiet-hours summary, or off, as the quiet-hours setting says.
4. The profile whose level won owns the notification (its channel, stack, colour and name). On a tie
   the earliest profile wins, in the order Global, then the custom profiles in the user's order.
5. Messages delivered silently stay silent: nothing re-alerts when a schedule opens or quiet hours
   end.

- **Summaries.** At the start of a profile's next schedule window, or at the end of quiet hours, the
  core announces a summary: the profile (or quiet hours) and its conversations that got messages
  while held and are still unread, with how many. Nothing is announced when they were all read
  meanwhile. A summary is announced once, even across restarts. When `mux` was off across several
  windows or quiet-hours periods, the next start announces one combined summary covering every held
  period since the last summary, so nothing held is left out.
- Reminders the user set always notify; they are explicit requests.
- **Incoming calls** ignore schedules and quiet hours but follow **Off** and timed mutes: outside a
  schedule a call is delivered silently, so it is seen but not heard.
- Schedules and quiet hours are wall-clock times in the phone's current time zone, which the app
  tells the core at start and whenever it changes. The core keeps the last zone it was told, and
  uses it after a restart until the app reports again.

## Building connectors

- Bridges build with the `goolm` tag, so no libolm is needed.
- The Signal connector links the Rust `libsignal-ffi` through cgo (see [Signal](#signal-p1)). Its
  C++ runtime is linked statically into `libmost.so`, so the APK ships no `libc++_shared.so`.
- Building the core therefore needs, besides Go and the Android NDK 27.1, **rustup** with the Rust
  toolchain libsignal pins (1.98.1 for libsignal v0.106.1), its `aarch64-linux-android` target, and
  `cmake` for BoringSSL. `build-libsignal.sh` installs the pinned toolchain and target through rustup
  when they are missing; Homebrew's `cargo` is not used, because it ignores the pin. The first build
  takes a few minutes per target and several GB of temporary space, which the script frees. Building
  with the `no_signal` tag leaves Signal out where no Rust toolchain is available.
- The Matrix network builds only with the `goolm` tag, which its end-to-end encryption needs; the
  host tests run with it too (`go test -tags goolm ./...`). A build without it leaves Matrix out.

## Google Messages: SMS, MMS and RCS (P1)

Google Messages stays the phone's default SMS app. `mux` reaches all texting (SMS, MMS and RCS)
through mautrix-gmessages, which uses Google Messages' "Messages for Web" pairing. `mux` never
takes the default-SMS role, so RCS keeps working normally.

- **The phone relays everything.** Google Messages on the phone must be online, and every message
  passes through it, even when `mux` runs on the Mac.
- **Login** uses Google account cookies, then a confirmation by tapping an emoji on the phone. The
  cookie step runs in an embedded webview and maps onto the generic login steps (see
  [login-and-health.md](login-and-health.md)). The Accounts sheet lists **Google account** as the
  only method, marked Recommended ("The only method Google accepts; you confirm with an emoji on
  your phone"). QR pairing no longer works: the pinned mautrix-gmessages has commented its QR flow
  out of the flows it offers, and `mux` hides it even if a later pin offers it again, until it is
  shown to work.
- SMS and RCS identities are E.164 phone numbers, so they auto-merge with WhatsApp, Signal and
  Telegram identities that share the number.
- Running gmessages on the phone itself works through a loop: `mux` talks to Google's relay, which
  talks to Google Messages on the same phone. It is the only way to show RCS inside `mux` on
  Android.

### Where gmessages runs

Google Messages for Web likely allows only one active session at a time **[unverified]**. The Phase 0
pairing test (see [roadmap.md](roadmap.md)) decides where gmessages runs:

- If two sessions stay active together, gmessages runs on both the Mac and the phone, like the other
  networks.
- If only one session stays active, gmessages runs on one device only, by default the Mac. The
  Android app then shows a deep link into Google Messages for those threads.

### Native SMS fallback (Android)

**Accounts → Phone SMS → Add** opts in to reading the phone’s sent and received SMS. Android asks
for `READ_SMS` and optional `RECEIVE_SMS` from that tap. Phone SMS is available in the private debug
APK when its installer allows those restricted permissions. Google Messages stays the default SMS app. Phone SMS reads
message text only from sent and received SMS. It checks the row IDs and types of unfinished
SMS to catch them when the provider marks them sent, even if newer messages arrived in the
meantime. It checks existing rows once when upgrading an older import and skips copies it already has.

While Google Messages is starting, connected or syncing history, Phone SMS pauses provider reads.
When Google Messages is unavailable, Phone SMS imports in batches from `Telephony.Sms` and checks
for changes while the service runs. Imported copies are quiet and do not repeat carrier app alerts.
They keep the phone’s timestamp and are grouped with people by a normalized phone number when
available. A phone copy is removed only when an existing Google Messages item matches its number,
exact timestamp, direction and text unambiguously. Eligible stored copies can sync under
[Device Sync](sync.md#live-sms). Remove Phone
SMS from Accounts to stop the import and remove its copies in mux. It leaves the phone’s SMS
provider alone.

The Phone SMS timeline is read-only. **Open SMS app** opens a compose window in the default SMS
app for the exact number. The user chooses whether to send and which SIM to use there. Short codes
and alphanumeric sender IDs without a routable phone number have no compose action.

## LinkedIn (P1)

LinkedIn messaging runs through mautrix-linkedin (`go.mau.fi/mautrix-linkedin`), a pure Go bridgev2
connector from the same monthly release set as the other connectors. It talks to the LinkedIn web
app's own messaging API and realtime stream, as a logged-in browser does.

- **Login** offers two of the connector's flows, in this order (see
  [login-and-health.md](login-and-health.md#login-flows)):
  - **Cookies** (recommended: most reliable), in the embedded webview. The user signs in on linkedin.com, including any
    two-step verification or security check LinkedIn shows, and the step is submitted when the
    feed loads.
  - **Email and password (may not work)**, listed second. The user types their LinkedIn email or phone number
    and password into `mux`'s own form. The step's hint says once that LinkedIn may ask the user to
    verify it's them, because the connector signs in from a non-browser client, which LinkedIn is
    likelier to challenge (see [safety.md](safety.md)). LinkedIn's follow-up checks are generic
    login steps:
    - a six-digit code sent by email or text, or from an authenticator app;
    - a choice between approving the sign-in in the LinkedIn app and another method. While it
      waits for the app, the user can go back to that choice;
    - when the connector cannot finish the sign-in itself, a choice between trying again and
      continuing in the webview, which then runs the cookie step below.

    This flow often fails at its first request. The connector reads only LinkedIn's newer sign-in
    page, the one that carries its form in a `__como_rehydration__` script, and LinkedIn does not
    serve that page to every client. On another page the connector reports `unsupported_bootstrap`
    and offers the webview instead. `mux` cannot change this without changing the connector, so the
    flow's label says it may not work.

    The password is used only for that sign-in. It is never stored or logged, by `mux` or by the
    connector, which keeps only the session cookies and browser headers LinkedIn returns.
- The cookie step loads LinkedIn with a desktop Chrome user agent, the same one mautrix-meta keeps
  current, so the connector's later requests carry the browser headers it expects. LinkedIn's
  sign-in page is responsive and shows the same email-and-password form with the phone's own user
  agent; the webview's site switch offers it (see
  [login-and-health.md](login-and-health.md#login-flows)). The cookie step collects:
  - the `Cookie` header of the page's requests to `www.linkedin.com`, which must hold `JSESSIONID`
    and carries the `li_at` session cookie;
  - the `X-LI-Track` and `X-LI-Page-Instance` headers of those requests. The `X-LI-Track` value
    must come from LinkedIn's signed-in web app (`"mpName":"voyager-web"`), so it is taken from the
    feed's requests, not the sign-in page's. Otherwise the connector would use a built-in default
    instead of the browser's own value;
  - the browser's `User-Agent` and `Sec-Ch-Ua*` headers, so the connector's requests look like the
    same browser.
- **Identities** are LinkedIn members, keyed by their member ID. Their names come from first and last
  name, or the organization's name for a company page, without a network suffix. LinkedIn exposes no
  phones or emails, so LinkedIn identities carry no keys and join persons only by a name suggestion
  or a manual merge (see [people.md](people.md#merge-rules)). A member's headline and pronouns from
  the conversation's participant info show on the person (see [contact-fields.md](contact-fields.md)).
- **People with no conversation** are found through the connector's messaging typeahead search while
  the user types in a search field, and through the user's `Connections.csv` export (see
  [directory.md](directory.md)). `mux` does not page through connections.
- **Capabilities:** text, replies, reactions, edits and deletes within 60 minutes, typing
  notifications, read receipts, images, videos, files and voice messages up to 20 MB, and message
  requests. Formatting other than mentions is dropped. 1:1 chats start through `ResolveIdentifier`
  on the identity's ghost; groups need a name and at least 2 other people.
- **Chat sync** at login creates conversations for the 10 most recently active LinkedIn
  conversations; older ones appear when a new message arrives. Backfill follows the shared
  human-like limits.
- **Health:** the connector checks its own realtime stream with heartbeats and reconnects with
  backoff, so it has no wake check. When LinkedIn ends the session, the account turns red with
  "log in again".
- In a phone emulator, LinkedIn's sign-in page shows its email-and-password form with either user
  agent, under a banner "An unexpected error has occurred", which also appears without `mux`'s
  page script. Whether the banner blocks signing in, and whether the page sends both `X-LI-*`
  headers, is **[unverified]** until the first cookie login on the phone.

## Slack (P1)

A Slack direct chat can show the other person's custom status from that workspace under their
name. **Load Slack status** reads it through the receiving account after verifying the direct
conversation's peer. **Refresh Slack status** updates or clears it on demand. The existing Slack
connection also updates or clears custom status for peers of known one-to-one DMs on the
receiving account and workspace. The chat header and contact details use the saved status until
Slack clears it or its expiry passes. Recent statuses can appear in the stories and statuses
strip, with the same 24-hour window as other entries and an earlier cutoff when Slack sets one.
Workspace directory and channel membership alone do not qualify a person for the strip.

Slack runs through mautrix-slack (`go.mau.fi/mautrix-slack`), a pure Go bridgev2 connector from the
same monthly release set as the other connectors. It uses the Slack web client's own API and
realtime connection with the user's browser session, as a logged-in browser does. It needs no Slack
app and no workspace admin.

- **Login** offers two of the connector's flows, in this order (see
  [login-and-health.md](login-and-health.md#login-flows)):
  - **Browser**, a cookie step in the embedded webview. The user signs in on `slack.com/signin` the
    way they would in a desktop browser: email code, password, Google, or the workspace's single
    sign-on. When Slack then shows its "Launching <workspace>" page (`/ssb/redirect`), which offers
    the desktop app, the step continues in the browser by itself: it follows the page's "use Slack
    in your browser" link, else opens `app.slack.com/client/<team>` with the workspace ID found in
    the page, else `app.slack.com/client`. Links to the `slack:` app scheme are ignored. The step is
    submitted once the Slack web client has loaded the workspace. It collects:
    - the workspace's `xoxc-` session token, from the web client's `localConfig_v2` in local
      storage, for the workspace whose ID is in the page's `/client/<team>` address, or else from a
      page's `boot_data`;
    - the `d` session cookie (`xoxd-`) of `slack.com`, from the webview's cookie store.
  - **Email code**, in `mux`'s own form. The user types their Slack email address and the
    six-character code Slack emails them, in a text field because the code has letters, then picks
    the workspace when the address belongs to several. Slack may first ask for a CAPTCHA, which runs as a cookie step on `slack.com/signin`: the
    connector covers the page with the reCAPTCHA, and solving it continues the flow, so the user
    does not sign in on that page;
    a workspace with two-factor sign-in asks for its six-digit code; a workspace that needs single
    sign-on or a browser sign-in continues as the Browser step above.
  - The connector's "Slack app" flow is hidden: it needs a Slack app with bot and app tokens, a cloud
    resource `mux` never creates (see [safety.md](safety.md)).
- The Browser step loads Slack with the same desktop Chrome user agent as LinkedIn's cookie step,
  because Slack's web client does not run in a phone browser and sends it to the app store instead.
  The connector's own requests with that session use a browser user agent too; `mux` sets it to the
  same desktop Chrome one, so Slack sees one browser.
- **Several workspaces** are several logins, one per workspace (see
  [login-and-health.md](login-and-health.md#several-accounts-per-network)). Each login is keyed by
  the workspace and the user's ID in it, and its account is titled by the workspace's name. To add
  another workspace, the user starts the login again and signs in to that workspace on Slack's page;
  the webview's Slack session already knows the earlier ones, and the token is read for the
  workspace the page has open. Logging in to the same workspace again refreshes its login.
- **Conversations:** each channel, DM and group DM the user is in is one conversation. Public
  channels are named `#name` and private ones `name`; DMs are `dm` conversations with the other
  person; group DMs and channels are groups. The workspace itself becomes a bridgev2 space, which
  `mux` does not show. Channels start muted, the way Slack notifies by default only for DMs and
  mentions; DMs and group DMs notify. Mute is per device for Slack.
- **Threads:** [Channel threads](#channel-threads) use Slack's native thread timestamps. Slack
  has no standalone quoted reply action.
- **Identities** are Slack users, keyed by workspace and user ID. Their names are their real name,
  else their display name, else their username, without a network suffix; bots end in "(bot)".
  The connector reports only Slack's internal user ID as an identifier, not the profile email, so
  Slack identities carry no keys and join persons only by a name suggestion or a manual merge (see
  [people.md](people.md#merge-rules)). Workspace members with no conversation come from the
  workspace's member list (see [directory.md](directory.md)). A live profile change also updates
  the person's time zone, title and pronouns (see [contact-fields.md](contact-fields.md)).
- **Capabilities:** text with Slack formatting, threads, reactions with Slack's and the workspace's
  custom emoji, edits and deletes (within the workspace's own limits), typing notifications, marking
  read, and images, videos, audio, voice messages and files. Slack has no read receipts to show.
  1:1 chats start through `ResolveIdentifier` on the identity's ghost.
- **Chat sync** at login uses the channels and DMs of Slack's own boot response, the list the web
  client loads, and fetches nothing else. Backfill follows the shared human-like limits.
- **Health:** the connector keeps its realtime connection alive itself and reconnects with
  backoff, so it has no wake check. When Slack ends the session (`invalid_auth`), the account turns
  red with "log in again".
- Whether Slack's sign-in page in a phone's webview shows the desktop sign-in and lets the user
  pick another workspace while already signed in to one is **[unverified]** until the first login
  on the phone.

## Instagram (P1)

The [Instagram stories and Notes](graph.md#instagram-stories-and-notes)
source is on by default and reads the linked account's active Stories and available
inbox Notes for the person viewer.

Instagram DMs run through `igconnector` (`go.mau.fi/mautrix-meta/pkg/igconnector`), the connector
that mautrix-meta builds as `mautrix-instagram`, added at the user's request. Since v26.07 the
module's Messenger connector is Messenger-only and Instagram is this separate connector on the
`instameow` client. It lives in the same pinned mautrix-meta module Messenger uses, so `mux` adds
no module: it registers it as its own network, `instagram`, beside `messenger`. Both keep their
connector tables in the shared `meta_*` schema, told apart by bridge ID.

- **Login** offers one flow, **Browser** (recommended): a cookie step in the embedded webview (see
  [login-and-health.md](login-and-health.md#login-flows)) on `www.instagram.com/accounts/login/`,
  with the desktop Chrome user agent mautrix-meta's web requests use, so Instagram sees one
  browser; the Phone/Desktop site switch can reload it as the phone site. The user signs in there,
  including two-factor sign-in, a "was this you" check or a CAPTCHA, on Instagram's own page.
  The step reads `sessionid`, `csrftoken` and `ds_user_id` (required) and `rur`, `shbid`, `shbts`,
  `mid` and `ig_did` (optional) from the cookie store of `instagram.com`, and is submitted once
  they are present and the page is Instagram's signed-in home, inbox or "save your login info"
  page. Links to the `instagram:` app scheme are ignored. `mux` keeps only the cookies the
  connector stores, never a password.
- **The connector's two password flows are hidden.** "Native Android" signs in as an emulated
  Instagram Android app (its own installation identity and Android user agent), which Instagram
  lists as a new phone and is the pattern its checkpoints watch for; "Native Web" posts the
  password from outside a browser, cannot show Instagram's CAPTCHA, and hands over to a webview
  after a refusal anyway. The Browser flow covers every check Instagram can ask for, on its own
  page, with no password passing through `mux` (see [safety.md](safety.md)).
- **Several accounts** are several logins, one per Instagram account, keyed by the account's Meta
  ID. Logging in the same account again replaces this device's link to it. The account is named by
  the Instagram name, else the username.
- **Conversations:** a 1:1 DM is a `dm` conversation with the other person; a group DM is a group,
  named by its Instagram title, else by its members. Message requests (DMs from people the user does
  not follow) are left for the user to accept in Instagram; whether they arrive as conversations
  before that is **[unverified]** until the first login.
- **Identities** are Instagram users, keyed by their Meta user ID and named by their display name,
  else their username. The username (`instagram:<username>`) is the identity's handle, so people
  search finds it, but it is not a cross-network key. When Meta's contact row carries a phone number
  or email, the connector reports it as a `tel:` or `mailto:` identifier, which becomes a key.
  Without one, an Instagram identity joins a person only by a name suggestion or a manual merge (see
  [people.md](people.md#merge-rules)). The contact row's work company and job title show on the
  person (see [contact-fields.md](contact-fields.md)). There is no directory
  sync; people search uses the connector's search on the strict default limits of
  [directory.md](directory.md#rate-limits).
- **Capabilities** come from the connector's room features: text up to 1,000 characters with
  formatting, quoted replies, one reaction per person, edits of the user's own messages within
  15 minutes and 5 times, deletes, typing notifications and marking read; images, GIFs and
  stickers up to 8 MB, videos and audio up to 25 MB, and voice messages (`audio/mp4`, and Ogg only
  where ffmpeg is available). Captions are dropped, and other files cannot be sent. Groups can be
  renamed, given a picture, gain and lose members, and be left. 1:1 chats start through
  `ResolveIdentifier` on the identity's ghost, and groups can be created with at least 2 others.
  `mux` never blocks anyone on Instagram.
- **Chat sync and history** come from the inbox the connector loads at connect. Thread backfill
  of older conversations stays off (the connector's default); conversations backfill within the
  shared human-like limits, and XMA media (shared reels, posts and stories) is not fetched during
  backfill.
- **Health:** the connector keeps its socket alive, reconnects itself, and does a full reconnect at
  most hourly and every 20 hours, so it has no wake check. When Instagram invalidates the session,
  or asks for a checkpoint or challenge, the account turns red with "log in again"; the user
  finishes the check in the Instagram app before logging in again.
- Whether instagram.com's desktop site signs in and stays signed in inside the phone's webview is
  **[unverified]** until the first Browser login on the phone.

## Reddit (P1)

Reddit Chat runs on Matrix: Reddit's own homeserver is `https://matrix.redditspace.com`, and its web
client at `www.reddit.com/chat` is a Matrix client. `mux` adds Reddit at the user's request through
its own bridgev2 connector, `reddit` in the core (`core/networks/reddit`), which talks to that
homeserver with mautrix-go's Matrix client (MPL-2.0), the way the web client does.

### Why this path

| Option | Verdict |
|---|---|
| beeper/reddit (bridgev2, the same Matrix-client approach) | Has **no licence**, so its code can't be embedded or copied |
| raymand211092/mautrix-reddit (MIT, January 2026) | Unusable: three commits in one day, built on mautrix-go v0.20 (not v0.33), it polls the legacy private-message inbox through the official Data API, needs a Reddit "script" app's client ID and secret plus the password, and does not touch Reddit Chat at all |
| The official Reddit Data API | Not Reddit Chat. Since the Responsible Builder Policy (November 2025) new API access needs Reddit's approval and personal scripts are rarely approved; `mux` would also have to create a Reddit app, which it never does (see [safety.md](safety.md)) |
| **A Matrix client against `matrix.redditspace.com`** | **Chosen.** Licence-clean (`mux`'s own code on mautrix-go), the same protocol and endpoints as Reddit's web client, no Reddit app, and the groundwork for a general Matrix network later |

Facts about Reddit's homeserver that the connector depends on:

- `GET /_matrix/client/v3/login` offers a single login flow, `com.reddit.token`; the homeserver
  speaks client-server API versions up to v1.2, and its `.well-known` says end-to-end encryption is
  off by default. Reddit Chat is not end-to-end encrypted, so the connector needs no Olm or Megolm.
- The chat page `www.reddit.com/chat/` is rendered with an `<rs-app token="…">` element whose value
  is JSON `{"token": "<JWT>", "expires": <ms>}`. That JWT becomes a Matrix session after
  `POST /_matrix/client/v3/login` with `{"type": "com.reddit.token", "token": "<JWT>"}`, and is then
  the access token. It lives about a day. Requesting the page with the account's cookies but without
  the `token_v2` cookie makes Reddit mint a fresh JWT. The `reddit_session` cookie lives about six
  months. (Observed by the MIT-licensed mmenanno/reddit_chat_bridge, which runs this flow.)
- Users are `@t2_<account id>:reddit.com`; their Reddit username is their member display name.
  `@t2_1qwk:reddit.com` is Reddit's own system account.
- Reddit's server refuses to let a user leave a 1:1 room. Chat requests from strangers arrive as
  invites.

### Login

One flow, **Browser**: a cookie step in the embedded webview (see
[login-and-health.md](login-and-health.md#login-flows)), with the desktop Chrome user agent that
Slack and LinkedIn use, because Reddit's phone site pushes its app.

- The step opens `https://www.reddit.com/chat/`. Signed out, Reddit sends the user to its own sign-in
  page; the user signs in there the way they would in a desktop browser (password, Google, Apple,
  email link, two-factor code), and Reddit returns to the chat page. Links to the `reddit:` app
  scheme are ignored.
- It collects the `reddit_session` cookie (required) and `loid` (optional) of `reddit.com` from the
  webview's cookie store, and, on the chat page, the `<rs-app>` chat token (optional). Every DOM
  access in its script is null-safe, so it never fails on a page that is still loading.
- It is submitted once `reddit_session` is present and the page is the chat page.
- The connector then uses the page's chat token if it has more than an hour left, else mints one
  itself from the cookies, logs in to the homeserver with `com.reddit.token`, and asks `whoami`
  who the user is. The login is keyed by the user's `t2_` ID, and the account is named by the
  Reddit username ("Reddit · u/name"). Logging in to the same account again refreshes its login.
- The connector keeps the cookies and the current chat token in its login data, never a password.
- `mux` does not offer a username-and-password form: Reddit's sign-in page needs a CAPTCHA, which
  the webview handles by letting the user sign in on the page itself.

### Session renewal and health

- Before the chat token has less than an hour left, and whenever the homeserver answers
  `M_UNKNOWN_TOKEN`, the connector mints a fresh token from the stored cookies and logs in again.
  New cookies Reddit sets on that request replace the stored ones.
- When minting fails because Reddit no longer accepts the cookies (signed out, the session expired
  after about six months, or the password changed), the account turns red with "log in again".
  Network errors keep the account amber and retry with backoff.
- The connector keeps a long-poll `/sync` running, like the web client, so it has no wake check.
  Every sync sends `set_presence=offline`, so polling never marks the user online.

### Conversations

- **Rooms** the user has joined become conversations. A room with one other member and no name is a
  `dm` conversation with that person; any other room is a group, named by its Matrix room name, or
  else by its members' usernames.
- **Subreddit chat channels**, rooms Reddit marks as belonging to a community (a `com.reddit.*`
  room-type state naming a subreddit or channel), are groups named by their channel name and **start
  muted**, like Slack channels; the user can unmute them. Whether Reddit still offers community
  chat channels, and the exact state Reddit uses to mark them, is **[unverified]** until the first
  login.
- **Chat requests** (invites from people the user has not chatted with) are listed in Requests (see
  [requests.md](requests.md)). They are accepted (joined) or declined (left) only on the user's tap
  there, or in Reddit; an accepted request then appears like any other chat.
- **Identities** are Reddit users, keyed by their `t2_` ID, named by their Reddit username without a
  prefix, with their chat avatar. They carry no keys, so they join persons only by a name suggestion
  or a manual merge (see [people.md](people.md#merge-rules)). Reddit's system account is named
  "Reddit".

### Capabilities

- Text, quoted replies, reactions (any emoji), deleting the user's own messages, typing
  notifications and marking read, each only on the user's tap. Edits are shown when they arrive; the
  user can't edit from `mux`.
- Images, videos, audio and files arrive as media, downloaded from the homeserver. The user can send
  images and files; Reddit's acceptance of non-image files is **[unverified]**.
- Marking read sends the private read receipt and the read marker (`m.read.private` and
  `m.fully_read`), which clear Reddit's unread badge. Reddit does not report other people's read
  receipts, so Reddit messages never show "read". Incognito withholds both, as on every network.
- **History:** the first sync loads the last 20 messages of each room, the way the web client opens.
  After a gap (the phone was offline long enough that Reddit's sync skips messages), the chat
  catches up from the homeserver within the shared human-like backfill limits.
- `mux` starts no Reddit chats and creates no Reddit groups, and hides those actions for Reddit.
  It never leaves rooms, blocks or reports anyone on Reddit.

## Signal (P1)

A Signal contact is named by the nickname the user gave them in Signal, then the phone's contact
name, then their Signal profile name, phone number or username. The nickname reaches the linked
device through Signal's storage sync. Chat colours and wallpapers stay on the phone: linked devices
do not receive them (see [chat customizations](#chat-customizations)).

A direct chat can show Signal About text and its emoji under the person's name when the receiving
account already has the decrypted profile in its local recipient cache. Opening the chat does not
fetch a profile from Signal or change the local recipient cache. An absent, blocked, or empty
cached profile leaves the line blank.

Signal runs through mautrix-signal (`go.mau.fi/mautrix-signal`), a bridgev2 connector from the same
monthly release set as the other connectors, pulled forward from P2 at the user's request. Its
protocol code is signalmeow (Go) on top of Signal's own Rust library, `libsignal-ffi`, which it
links through cgo.

Signal personal and group stories belong to the receiving linked account. Personal stories
use Signal's delivery decision; the recipient does not receive the author's distribution
lists. Group stories retain their exact Signal group scope, separate from personal stories
and chat messages. Copies of the user's own stories delivered by linked-device sync carry
the distribution metadata Signal supplies. Stories expire 24 hours after the original send.
Viewing a story can send a Signal viewed receipt to its author only when Signal story view
receipts are enabled and neither global nor story Incognito is active. Loading a story or
its attachment alone sends no viewed receipt.

The Signal story connection requests delivery with `X-Signal-Receive-Stories: true`.
The fork exposes decrypted story envelopes and linked-device sent syncs separately from
ordinary chats. Signal can deliver a recipient update separately from the story content.
Delivery on an existing linked account and story availability after reconnect still need
provider verification. See the [Signal Server delivery gate](https://github.com/signalapp/Signal-Server/blob/main/service/src/main/java/org/whispersystems/textsecuregcm/websocket/WebSocketConnection.java)
and [Signal Desktop receiver](https://github.com/signalapp/Signal-Desktop/blob/main/ts/textsecure/MessageReceiver.preload.ts).

- **Login** offers only the connector's linked-device QR flow, named **Link as a device** and
  recommended (see [login-and-health.md](login-and-health.md#sign-in-methods)). `mux` becomes one of
  the account's linked devices, like Signal Desktop; the phone stays the primary device and keeps the
  number. The QR step shows the code in the generic QR step, with `mux`'s own instructions: "On your
  phone, open Signal, go to Settings → Linked devices → Link a new device, and scan this code." The
  code refreshes every 45 seconds, up to 20 times. Signal > Linked devices then lists the device
  under the device name from the network settings ("mux" by default).
- **Registering `mux` as the primary device is never offered.** It would move the user's number
  off their phone. Any such flow, or any flow other than the linked-device QR login, is hidden and
  refused (see [safety.md](safety.md)). The user links the device himself.
- **Several accounts** are several logins, one per Signal account, keyed by the account's ACI.
  Linking the same account again replaces this device's link to it.
- **Identities** are Signal users, keyed by their ACI (a UUID), or by their PNI (`pni_<uuid>`) for
  someone known only by phone number. The connector reports the contact's phone number as a `tel:`
  identifier in E.164 form when Signal shares it with the user, which becomes the identity's phone
  key, so Signal identities auto-merge with WhatsApp, Google Messages and Telegram identities that
  share the number (see [people.md](people.md#merge-rules)). A Signal username is not a key. Names
  are the phone's contact name, else the Signal profile name, else the phone number or username.
- **Chat state from linked-device sync:** Signal's storage service carries each chat's archive,
  mute, marked-unread and pinned state. `mux`'s fork of the connector reads them on every storage
  sync and reports them like other connectors: pinned and archived as network tags (see
  [views.md](views.md#network-pins-and-archives)), mute as the chat's mute, and marked unread as
  the chat's unread mark. Changes made in `mux` are not written back to Signal's storage service.
  Group requests to join and pending invites are not participants (see [Chat state](#chat-state)).
- **Capabilities** come from the connector: text with formatting, replies, reactions, edits,
  deletes, read receipts, typing, disappearing messages (shown with their timer), polls, voice
  messages, images, videos and files, 1:1 chats through `ResolveIdentifier`, and group creation.
  Note to Self is a conversation like any other.
- **History:** `mux` links with message-history transfer allowed, as bridgev2 backfill is on. While
  linking, Signal on the phone offers to transfer recent message history; if the user accepts, the
  phone sends an encrypted backup once, and each conversation backfills from it within the shared
  human-like limits. If the user declines, messages start at linking. Contacts and groups arrive
  from the phone's sync after linking.
- **Health:** signalmeow keeps its websockets alive with a ping every 30 seconds and reconnects with
  backoff, but its ping doesn't run while the phone sleeps. So Signal has a wake check: after a
  wake-up the core sends one keepalive request (`GET /v1/keepalive`, the request Signal's own
  clients send on the websocket) and waits up to 8 seconds. The check runs when the phone's network
  changes, when it leaves Doze, and when the screen turns on. Signal takes no periodic Core
  keepalive slots, so it adds no wake-ups. When the keepalive goes
  unanswered, the core makes it reconnect its websockets. If the user
  removes the device in Signal > Linked devices, or the phone stays offline long enough for Signal to
  unlink it, the account turns red with "log in again".
- **Build:** `libsignal-ffi` is built from source at exactly the libsignal version the pinned
  mautrix-signal requires (`deps.lock`), with that release's pinned Rust toolchain through rustup,
  by `out/scripts/build-libsignal.sh`: as a static library for `aarch64-linux-android` with
  the Android NDK, and for the host so the core's tests run against it. The archives are cached in
  `out/build/third_party` and rebuilt only when the pin changes; `build-all.sh` and
  `build-core-android.sh` run the script. The release bump stops when a new mautrix-signal needs
  another libsignal. A macOS build of the core uses the same script's host build; the macOS app's
  own packaging of it is still to do. Signal adds about 18 MB to `libmost.so`.

## Discord (P1)

Discord runs through the bridgev2 port of mautrix-discord (`go.mau.fi/mautrix-discord`), a pure Go
connector, pulled forward from P2 at the user's request. It uses the user's own Discord account the
way Discord's web client does: the gateway websocket and the REST API with the user's token, the web
client's browser properties and a Chrome TLS fingerprint. Using a user account through an
unofficial client breaks Discord's terms (see [safety.md](safety.md)).

- **The pin.** mautrix-discord's `main` branch is still the legacy bridge, which cannot share the
  release set's mautrix-go. The bridgev2 port lives on the `megadiscord` branch, which has no
  release and whose README says it is not ready for general consumption. `deps.lock` pins one
  commit of that branch, as a branch-commit pin beside the monthly release set. It must build
  unmodified with the release set's mautrix-go and go.mau.fi/util; Go's minimum version selection
  raises the older versions the commit asks for to the release set's. A release-set bump keeps the
  pinned commit and rebuilds and tests against it; moving the commit is a separate, deliberate step
  (see [architecture.md](architecture.md)). The connector's own replace of `bwmarrin/discordgo` by
  Beeper's fork is pinned through mux's maintained Discord gateway fork in `core/go.mod`.
- **Friend status.** The linked login receives friend presence from its existing gateway session.
  mux uses the relationship roster to scope custom text, emoji, provider expiry, online state,
  and playing, listening and streaming labels. It applies account-wide updates in gateway order
  and removes status when the relationship ends or a fresh session replaces the roster. The status
  is read-only and uses the same receiving account and profile boundaries as the existing status
  surfaces. The profile and strip show status for identities mux already knows. Discord custom
  emoji with an ID use their shortcode; standard emoji use their Unicode glyph.
- **Login** offers three of the connector's flows, in this order (see
  [login-and-health.md](login-and-health.md#login-flows)):
  - **QR code** (recommended). The connector opens Discord's remote-auth gateway and the step shows
    its code, a `https://discord.com/ra/…` link. The user scans it with the Discord app on their
    phone (Settings → Scan QR Code) and confirms the sign-in there. On the phone that runs `mux`,
    where the code cannot be scanned, the step also offers **Open in Discord on this device**,
    which opens the link in the Discord app; whether the app accepts the link this way is
    **[unverified]**. If Discord asks for a CAPTCHA when redeeming the login, Mux explains that
    Discord needs verification and shows the challenge in its temporary webview. The user
    completes the challenge there and submits the answer for that QR attempt. When the attempt
    ends before sign-in completes, the user can request a new QR code.
  - **Browser**, a cookie step in the embedded webview on `discord.com/login`, with the same desktop
    Chrome user agent the connector uses for its own requests, so Discord sees one browser. The
    user signs in there, including two-factor sign-in or a CAPTCHA. Once the web client loads
    (`discord.com/channels/…`), the step reads the user token from the web client's local storage,
    through a blank same-origin frame because Discord hides `localStorage` from its own pages, and
    submits it. Every DOM access of the script is null-safe, so a page that is still loading never
    fails it. Links to the `discord:` app scheme are ignored.
  - **Token (advanced)**, a masked field where the user pastes their Discord user token, listed
    last with a warning that anyone holding the token can use the account.
  - The connector's email-and-password flow is hidden: it imitates Discord's client from outside a
    browser and is the flow likeliest to meet a CAPTCHA or a suspicious-login lock.
- **Several accounts** are several logins, one per Discord user, each titled by the user's Discord
  username.
- **Conversations:** each DM is a `dm` conversation with the other person. Each group DM is a group,
  named by its Discord name or, without one, by up to four of its members ("Ana, Ben, Eva +2").
  A DM from someone who is not a friend arrives as a message request.
- **Guilds (servers) are bridged only when the user picks them.** The connector bridges only the
  guilds listed in the login's own record of bridged guilds, and `mux` lists none by default. The
  account's settings list the account's guilds, from what Discord sent when it connected (no
  request), each with a switch. A change takes effect when the account next connects, so the
  settings offer **Reconnect** once after any number of changes. In a bridged guild:
  - each text channel the user can see is one group conversation, named "Guild · #channel";
  - the guild and its categories become bridgev2 spaces, which `mux` does not show as
    conversations. Each channel's conversation carries its guild's ID and name, read from its
    room's `m.bridge` state, which the channel rail uses (see
    [views.md](views.md#channel-rail));
  - turning a guild off stops new messages from it; its conversations stay until the user
    deletes them.
- **Mute.** Guild channels start muted on this device, like Slack's channels; DMs and group DMs
  notify. A channel or guild that is muted in Discord also starts muted. This starting mute is
  local and never sent to Discord. After a conversation is created, its mute follows `mux`: muting
  or unmuting it in `mux` mutes or unmutes the channel in Discord, and later changes made in the
  Discord app are not followed (bridgev2's mute-only-on-create).
- **Threads** in guild channels use [Channel threads](#channel-threads). Discord threads are
  child channels on the network. Ordinary quoted replies still work separately.
- **Identities** are Discord users, keyed by their user ID, named by their display name else their
  username. Discord exposes no phones or emails of other users, so Discord identities carry no keys
  and join persons only by a name suggestion or a manual merge (see
  [people.md](people.md#merge-rules)). Discord has no scheduled directory sync; people search uses
  the connector's search over the users the account already knows, on the strict default limits of
  [directory.md](directory.md#rate-limits). Friends (relation `friend`) and the recipients of group
  DMs are recorded from the session state the login already received, without a request, as the
  account's roster (see [directory.md](directory.md#rosters)); guild members are never fetched.
- **Capabilities** come from the connector's room features: text up to 2,000 characters with
  Discord markdown, quoted replies, reactions with Unicode and custom emoji, edits and deletes of
  the user's own messages, typing notifications, marking read, and images, videos, audio, voice
  messages and files up to 10 MB. Discord has no read receipts to show. 1:1 chats start through
  `ResolveIdentifier` on the identity's ghost, and only with the user's friends: the connector
  refuses a DM to anyone else, the action Discord treats as the most suspicious. Groups cannot be
  created.
- **Chat sync** at connect takes the DMs and group DMs from Discord's own ready payload, and the
  visible channels of bridged guilds. Backfill is smaller than on the other networks, because
  bridging a guild creates many channels at once and each fetches its own history: at most 20
  messages when a conversation is created and 100 on catch-up.
- **Health:** the connector keeps its gateway alive with Discord's heartbeats and reconnects
  itself, so it has no wake check. When Discord invalidates the token, the account turns red with
  "log in again". At every start the connector logs an error that it cannot set up its provisioning
  API, because `localmx` serves none; that line is expected, so the core writes it at debug level.
- Whether Discord's web client loads and stays signed in inside the phone's webview with the
  desktop user agent is **[unverified]** until the first Browser login on the phone.

## X (P1)

X (formerly Twitter) direct messages run through mautrix-twitter (`go.mau.fi/mautrix-twitter`), a
pure Go bridgev2 connector, pulled forward from P3 at the user's request. `mux`'s network ID is
`x` and its label is "X". The connector talks to x.com's own web APIs with the user's session
cookies, as the X web client does, and handles both kinds of X DMs: the older plaintext DMs and X
Chat, X's end-to-end-encrypted chats. X's official DM API is paid and delivers through webhooks to a
server, so it is not used. Using a personal account through an unofficial client is outside X's
terms (see [safety.md](safety.md)).

- **The pin.** `deps.lock` pins the Mux fork based on `e388dd1` (2026-11-20). This base includes
  updated X Chat GraphQL operation IDs, catch-up and gap repair, files, voice notes and edits, and
  removes logging of keys and plaintext bytes. The fork adds profile fields and incoming call
  states. Moving to a newer upstream release requires a compatible fork that carries those changes
  and a shared mautrix-go version supported by all the connectors (see [architecture.md](architecture.md)).
- **Login** offers one flow, **Browser** (recommended), the connector's cookie flow in the embedded
  webview (see [login-and-health.md](login-and-health.md#login-flows)):
  - the webview opens `x.com/i/flow/login` with the same desktop Chrome user agent the connector
    uses for its own requests after a cookie login, so X sees one browser. The site switch offers
    the phone site too;
  - the user signs in there, including X's two-factor or "verify it's you" checks. Links to the
    `twitter:` app scheme and `intent:` links are ignored;
  - the step reads two cookies from the webview's cookie store: `ct0` (X's CSRF token) and
    `auth_token` (the session). `auth_token` is HttpOnly, invisible to page scripts, so it is read
    from the cookie store, not from the page. It is submitted once a signed-in page opens
    (`x.com/home`, `x.com/messages` or `x.com/i/chat`), so `ct0` is the one X set at sign-in, not
    the signed-out page's; **Continue** submits by hand on another page once both cookies are there;
  - the step's text is `mux`'s own ("Sign in to X below…"), not the connector's instructions for
    copying cookies out of a desktop browser's developer tools.
  - The connector's username-and-password flow is hidden. It drives X's sign-in API from the core
    and needs the Beeper client to run hidden x.com pages for X's Castle anti-bot token and a
    browser fingerprint, which `mux` does not provide.
- **X Chat passcode.** After the cookies, the connector always asks for the account's X Chat
  passcode, a 4-digit PIN, in a user-input step. X Chat keeps each account's encryption keys in
  Juicebox, a set of key-recovery servers that release the keys only for the right PIN and allow
  only a few wrong guesses; the connector's `juiceboxgo` client recovers the keys with it. Then:
  - the step shows the connector's own text and how many guesses remain after a wrong one, plus
    `mux`'s note that X allows only a few wrong passcodes before X Chat locks. A locked X Chat
    needs "Forgot passcode" on x.com or in the X app, which may give up older encrypted history;
  - when the account has no X Chat passcode yet, the step asks the user to create one instead.
    Creating it registers new X Chat keys for the account, as opening Chat on x.com for the first
    time would, so `mux`'s note says so and asks the user to use the same passcode in the X app;
  - the PIN is used only for that recovery. It is never stored or logged; the connector keeps the
    recovered keys in the login's own record, with the cookies.
- **Several accounts** are several logins, one per X user, each named by the user's @handle.
- **Conversations:** each one-to-one DM is a `dm` conversation with the other person, and each group
  DM is a group, plaintext or X Chat. A DM that X files under message requests arrives as a message
  request, which the user can accept. A chat with oneself is a `dm` too.
- **Identities** are X users, keyed by their numeric user ID, named by their display name without a
  network suffix, else by their @handle. The connector reports each user's handle as a
  `twitter:<handle>` identifier, which `localmx` stores as the identity's handle, whether the user
  came from a chat or the directory: people search shows it, and a scanned `x.com/<handle>` code
  matches the identity by it (see [views.md](views.md#connect)). X exposes no
  phones or emails of other users, so X identities carry no keys and join persons only by a name
  suggestion or a manual merge (see [people.md](people.md#merge-rules)). X has no directory sync and
  no name search; typing an @handle in people search looks that one user up on X, on the strict
  default limits of [directory.md](directory.md#rate-limits).
  The bio, location and verified mark on the user objects X sends show on the person (see
  [contact-fields.md](contact-fields.md)); they are never keys.
- **Capabilities** come from the connector's room features, which differ per chat:
  - every chat: text up to 10,000 characters, replies, reactions, delete for me, deleting the chat on
    this side, images (5 MB), videos (15 MB) and GIFs, and accepting message requests;
  - a chat with X Chat keys also has edits (up to 10 times, within 15 minutes), deletes for everyone,
    files, audio, voice notes and stickers up to 100 MB. Voice notes other than `audio/mp4` need
    `ffmpeg`, which the phone does not have, so they are refused;
  - a plaintext group can be renamed, given an avatar and invited to; an X Chat group can be
    renamed and given an avatar; a DM can block the other user. 1:1 chats start through
    `ResolveIdentifier` by @handle or on an identity's ghost.
- **Chat sync** at login creates conversations for the 20 most recent chats (the connector's
  default) and caches the session, so a restart catches up instead of resyncing. Backfill follows
  the shared human-like limits.
- **Health:** the connector keeps its own connection and polls, and reports a locked or suspended
  account, rejected cookies and X's rate limits (including Cloudflare's) as their own states, so it
  has no wake check. When X ends the session, the account turns red with "log in again".
- Whether x.com signs in and stays signed in inside the phone's webview with the desktop user agent,
  and whether X asks for extra checks there, is **[unverified]** until the first login on the phone.

## Google Chat (P1)

Google Chat runs through a community connector, `github.com/Deniel9204/mautrix-googlechat`, a Go
bridgev2 port of mautrix-googlechat under the AGPL-3.0, pulled forward from P3 at the user's
request after he was told the account risks. `mux`'s network ID is `googlechat` and its label is
"Google Chat". The connector talks to Google Chat's private web API the way `chat.google.com` does
(protobuf requests to its `/api/` endpoints and its WebChannel event stream), with the cookies of a
signed-in browser session. Google offers no API for a personal account's chats: the official Google
Chat API needs an OAuth client in the user's own Google Cloud project and serves Google Workspace
accounts **[unverified for consumer accounts]**, so there is no sanctioned path. Those cookies are
the session of the **whole Google account**, not just Chat, which is why the login warns and the
cookies live only in the secret store.

### Why this connector

Checked again on 2026-11-24:

| Option | State | Verdict |
|---|---|---|
| mautrix/googlechat `master` | Python (a hangups-style client); last release v0.5.2 (2024-07), last commit 2025-07 | Not usable: Python cannot run in the core |
| mautrix/googlechat `megabridge` | Go bridgev2 port, unreleased, no commit since 2025-04-30 | Abandoned |
| Deniel9204/mautrix-googlechat | Go bridgev2, AGPL-3.0, one main author, started 2026-07; release v0.2609.2 (2026-09-30), last commit 2026-10-28; self-described pre-alpha; 17 stars, one fork with no commits of its own, two open feature requests (presence, slash commands) and no open bug reports. Not a mautrix or Beeper project | **Chosen**: the only maintained Go connector, and it builds unchanged on the release set |
| Beeper | Google Chat only in Beeper's cloud (see [plan/beeper-chesly-features.md](plan/beeper-chesly-features.md)); no published connector | Not available |
| Gmail notification emails | Google Chat can email unread messages to Gmail | Read-only, no replies; not built |

### The pin

`deps.lock` pins one commit of `main` beside the monthly release set, like LINE's (see
[architecture.md](architecture.md)): `5eeada1` (2026-10-28), which is release v0.2609.2 plus three
commits that change only docs and comments. It
asks for mautrix-go v0.31.0 and go.mau.fi/util v0.10.1 and builds unmodified on the release set's
v0.33.0 and v0.11.1 with `-tags goolm`; it adds no other module. `bump-release.sh` keeps it unless
`GOOGLECHAT_COMMIT` names another, and `fetch-sources.sh` checks it out for reading. The connector is
used unmodified; `mux` wraps it in its own `GoogleChatConnector` for the paste flow and the secret
store, and it needs nothing `localmx` lacked.

### Login

- **Flows**, in this order:
  - **Browser** (recommended): the connector's cookie step in the webview, in two parts.
    - **Sign-in** starts on Google's own page,
      `accounts.google.com/ServiceLogin?continue=https://chat.google.com/`, with the webview's own
      phone user agent: the connector's author found that a forced desktop user agent during
      sign-in is the fingerprint mismatch that trips Google's "This browser or app may not be
      secure" block, and mautrix-gmessages leaves its Google step the same way.
    - **The chat page** is loaded as a desktop site. With a phone's user agent `chat.google.com`
      shows "Install the Google Chat standalone app" with a Play Store link instead of its web
      client (seen on a Samsung phone with Android 17), so the cookie it sets itself, `COMPASS`,
      never comes. The webview therefore loads `chat.google.com` pages, and only those, with the
      connector's own desktop Chrome user agent and matching desktop client hints, in the wide
      viewport every cookie step uses. Every other page, sign-in included, keeps the webview's own
      user agent. This user-agent switch is the only thing `mux` changes; it does nothing else to
      hide that it is a webview beyond what every cookie step does (no `X-Requested-With` header).
    - **The app page** is recognised by its text ("standalone app", "Install the Google Chat") or
      its link to Google Chat's Play Store page (`com.google.android.apps.dynamite`). A tap on that
      link, or the page itself, makes the webview load `https://chat.google.com/` as a desktop site
      instead, once; if the desktop site still offers the app, the step says so and suggests the
      paste flow.
    - **Cookies:** the connector needs `chat.google.com`'s `/mole/world` page and five cookies:
      `COMPASS` and `OSID` from `chat.google.com`, `SID`, `HSID` and `SSID` from `.google.com`. The
      step also reads `APISID`, `SAPISID` and the `__Secure-` `PSID` and `PAPISID` cookies when
      present; none of them is required. The connector upper-cases every cookie name it is given, so
      the `__Secure-` cookies reach Google as `__SECURE-…`, names Google does not read: only the
      five required cookies, `APISID` and `SAPISID` count. The
      step submits as soon as every required cookie is there on a signed-in page (`chat.google.com`
      or `mail.google.com`), whether or not Chat's web client renders. `mail.google.com/chat` alone
      is not enough: `COMPASS` belongs to `chat.google.com`.
    - The webview passes the user agent of the page that collected the cookies, the desktop one, as
      the connector's optional `user_agent` field, so the connector's requests present the same
      browser as the page that last used the session. It reads it from the page's own settings, never
      from a request seen earlier, such as the sign-in page's with the phone's user agent. The core
      also replaces a phone or webview user agent in that field (one naming `Android`, `Mobile`,
      `iPhone` or the webview's `wv`) with the desktop one before the connector sees it:
      `chat.google.com` answers a phone's user agent with its app download page, which has none of
      the data `/mole/world` must return. The paste flow's user agent is passed unchanged.
    - **Which account:** the connector always uses account 0, the first Google account signed in:
      its API, event stream and token URLs are fixed to `chat.google.com/u/0`, and the override is
      not exported, so `mux` cannot point it at `/u/N` without changing it. So the step runs in its
      own webview profile and starts signed out, and the user signs in to only the account they
      mean. Nothing is submitted until the user confirms the account the dialog names (see
      [login-and-health.md](login-and-health.md#confirming-the-account)). If several accounts are
      signed in and the user picks one that is not first, Confirm signs that profile out and opens
      Google's sign-in for only that account, prefilled; signed in again, it is account 0.
    - Seen on the phone with ceeb088, before the confirmation: the login webview was already signed
      in to three Google accounts, so the step submitted at once, a second after it started, with
      the cookies of the whole three-account session; the connector's `/mole/world` request for
      account 0 came back without its `WIZ_global_data`, and the login failed. The same failure came
      again with the confirmation and the isolated profile, a second after Confirm. The likeliest
      cause is the user agent: the webview recorded the `User-Agent` header of the first request it
      saw, the sign-in page's phone user agent, and handed that to the connector, so its
      `/mole/world` request looked like a phone and got the app download page **[unverified]**. The
      diagnosis below shows it on the next attempt.
    - **When the check fails**, the core logs what it can without values: the names of the
      submitted cookies, never their values; the kind of user agent passed (desktop, mobile, webview
      or none) and whether it was replaced; and a diagnosis from one more `GET` of the same
      `/mole/world` request with the same cookies and user agent, sent only after a failed check:
      the HTTP status, each redirect's host and path, the final host and path (never a query), the
      page title with any email address masked, the page's `qwAQke` UI name, and which markers it
      held (`WIZ_global_data` and whether it is in the form the connector reads,
      `AccountsSignInUi`, a sign-in form, a consent page, the app download page, "Chat isn't
      available", an unsupported browser, unusual traffic). The step's error names the likeliest
      cause in one sentence, such as "Google sent its app download page instead of Chat, as it does
      for phones." The connector itself only says "Failed to log into Google Chat with the provided
      cookies".
  - **Paste from a desktop browser**: `mux`'s own step, for when Google refuses the webview. On a
    computer, the user opens a private window, signs in at `chat.google.com`, copies any request to
    it from the developer tools with **Copy as cURL (bash)**, and closes the window without signing
    out; a browser session that stays in use rotates the cookies and signs `mux` out. The step
    takes the copied command, a `Cookie` header, or a JSON object of the cookies (also a cookie
    editor's array of names and values), plus an optional user agent, which a cURL command already
    carries. The text is masked like a password. The step asks the user to move it to the phone
    without leaving a copy in a chat or a cloud clipboard, and to clear the clipboard afterwards. It
    hands the cookies to the connector's own cookie login unchanged.
- **Whether Google lets the phone's webview sign in is [unverified]**: Google refuses sign-in in
  embedded browsers it detects, and Android's webview names itself in its user agent. When Google
  shows its "This browser or app may not be secure" page (`/signin/rejected`) or
  `disallowed_useragent`, the step says so above the page and suggests going back to the paste
  flow. Whether `chat.google.com` sets `COMPASS` and `OSID` for the desktop site after a phone
  sign-in, as it does for a desktop browser, is **[unverified]** until the first login on the
  phone; when every cookie is present but the page never reaches a signed-in page, Continue submits
  by hand.
- **The warning:** the sign-in sheet and both steps say that signing in gives `mux` the session of
  the whole Google account, that whoever holds these cookies can use Gmail, Drive and everything
  else, that `mux` keeps them only on this device in its secret store, that Google may sign the
  session out, ask the user to verify it's them, or lock the account, and to use a secondary Google
  account if the user has one.
- The connector checks the cookies with Google (`/mole/world` for the XSRF token, then
  `get_self_user_status`) and keys the login by the account's Google ID. A refused cookie set comes
  back on the step as "Google Chat didn't accept this sign-in." with the diagnosis's one-sentence
  cause, and a missing cookie is named before anything is sent. The login screen offers **Try
  again** and **Paste from a desktop browser** (see
  [login-and-health.md](login-and-health.md#login-errors)).
- **The cookies are kept only in the secret store**, under `googlechat/<login ID>/cookies` (see
  [data-model.md](data-model.md#secrets)). The connector keeps them in its login metadata, which
  bridgev2 writes to the database, so the core's database connection seals every `user_login`
  write of Google Chat (`core/loginseal`): the cookies are taken out of the metadata and written to
  the secret store, and the row is written without them. A write of an unknown shape to a sealed
  network's login is refused rather than written. When the login loads, the cookies are put back
  in memory before the connector reads them. The connector saves its login on every event (its
  catch-up watermark) and its full cookie jar after every connect, so the secret store is written
  only when the cookies change. Deleting the login deletes its entry. Without an open secret store,
  no Google Chat login starts. The diagnostic log never holds the cookies: the redactor masks
  Google's session cookies by name (`SID`, `HSID`, `SSID`, `OSID`, `APISID`, `SAPISID`, `LSID`,
  `SIDCC`, `COMPASS`, `__Secure-*`, `__Host-*`) in cookie strings and as keys.
- **Removing the account** deletes the cookies on this device. The connector has no remote logout,
  so the session stays valid at Google until it expires or the user signs it out in the Google
  Account under Security → Your devices; the network settings page says how.
- **Several accounts** are several logins, one per Google account. The connector keys a DM to the
  login that sees it but a space only by its ID, and bridgev2 refuses a room without a receiver
  while split portals are on ("receiver must always be set when split portals is enabled"). So
  Google Chat alone runs with split portals off, and the core clears bridgev2's record that they
  were on, which the shared default left at the network's first start. A space is one
  conversation, whichever account sees it: it belongs to the first of the logins in it, by login
  ID, and replies go out through that login. A space two of the user's Google accounts share
  therefore shows once, not once per account as on other networks.

### Sync, history and pacing

- At login the connector syncs the **10** most recently active chats (its default is 20), and each
  new chat loads at most **20** messages of history (the shared limit is 50). After a reconnect it
  replays what it missed through `catch_up_user` from its stored watermark, at most 100 pages, and
  bridgev2 catches up at most **100** messages per chat (shared: 500). Thread replies get no
  history of their own and there is no background backfill queue.
- The connector has no request pacing of its own, and `mux` cannot add one without changing it.
  It retries rate limits (HTTP 429, honouring `Retry-After`) and server errors with an exponential
  backoff, never retries a message create after a server error, backs a broken event stream off
  from 4 seconds to 60, and after a fatal session error waits 5 minutes, growing to an hour, before
  trying again. `mux` sends only what the user sends.
- Link chips' media (a GIF, a preview image) come from third-party sites, so the connector fetches
  them only with **Fetch link previews** on (see [Link previews](#link-previews)).
- **Health:** the connector keeps its own event stream and reports a dead session as bad
  credentials, so it has no wake check. When Google ends the session, the account turns red with
  "log in again". Whether the session survives Android's Doze and network changes without a wake
  check is **[unverified]** until the first login on the phone.

### Conversations, identities and capabilities

- **Conversations:** a DM is a `dm` conversation, keyed by the space Google gives it; group DMs and
  spaces are groups. An invitation to a space arrives only as a realtime membership change of the
  user's own (never in the chat list sync); the connector then creates the space's portal with the
  user invited, not joined, and without history. `mux` shows it in Requests as "Invitation to a
  space" with **Accept** and **Decline** (see [requests.md](requests.md)); nothing accepts it but
  the user. Accept is the user's join, which the connector answers with Google Chat's
  `create_membership` and then syncs the space; Decline is the user's leave, answered with
  `remove_memberships` for the invited membership, and the conversation goes. Invitations Google
  files as spam are ignored by the connector. An invitation that arrived while `mux` was not
  connected is not seen until Google sends another membership change.
- **Identities** are Google users, keyed by their Google ID and named by their Google name, without
  the connector's " (Google Chat)" suffix. Each carries the user's email, so Google Chat identities
  join persons by that exact key.
- **Directory and search:** the connector lists no contacts and has no user search, so there is no
  directory sync and people search never reaches it. There is no roster read either: the connector
  reads spaces and members only inside its own sync (see [directory.md](directory.md#rosters)). New 1:1 chats start only on the user's tap,
  with identities `mux` already has or with an email address on [Connect](views.md#connect):
  the connector opens a DM from an email (`create_dm` with the address as the invitee) but has no
  lookup that only checks one, so the tap itself asks Google.
- **Connect code:** the account's Google email, which the connector reads at login into the login's
  remote profile. Google Chat has no link to a person, so the code is the bare address with "Start
  a chat with me in Google Chat" (see [views.md](views.md#connect)).
- **Capabilities** come from the connector: text with formatting and mentions, replies, edits,
  deletes, reactions, read receipts, typing, media both ways, renaming spaces and changing their
  description, and per-chat mute, which reaches Google Chat. **Delete chat leaves the space** (or
  hides the DM) on Google Chat, then removes it here; deleting it for everyone is refused.
- **Blasts and broadcasts never send on Google Chat** (see [outbound.md](outbound.md#ban-safety)).
- **Receipts and typing** follow the receipt policy (see [Incognito](#incognito)). Whether Google
  Chat shows the user as active while the event stream is open, and whether sending a message marks
  the chat read, is **[unverified]**.
- **Cost on the phone:** the connector grows the arm64 `libmost.so` by about 2.3 MB (139.9 MB to
  142.2 MB in the first build with it).

## LINE (P1)

LINE runs through Beeper's LINE connector (`github.com/beeper/line`), a pure Go bridgev2 connector
under the MIT licence, pulled forward from P3 at the user's request. `mux`'s network ID is `line`
and its label is "LINE". The connector talks to LINE's own servers the way LINE's Chrome extension
does: it presents itself as that extension (application type `CHROMEOS`), speaks LINE's
Thrift-over-HTTPS API, and handles Letter Sealing, LINE's end-to-end encryption, with LINE's own
extension crypto module translated to Go (`pkg/ltsm`), so no WebAssembly runtime or browser runs.
LINE has no official API for personal accounts (its Messaging API is for bot and business
accounts), so there is no sanctioned path. Using a personal account through an unofficial client
is outside LINE's terms (see [safety.md](safety.md)).

### Why Beeper's connector

- **Beeper's connector is the only maintained one.** matrix.org lists it as the recommended, stable
  LINE bridge, and Beeper offers LINE to its users through it (cloud-only, since June 2026). Its
  `main` had commits on 2026-11-23. The older `matrix-puppeteer-line` (Python and Node, a fork of
  mautrix-amp that drove the real Chrome extension in Puppeteer) is listed as obsolete; it needs
  Node and Chrome, which the phone cannot run. No other Go LINE library is maintained: the old
  community Thrift clients (linepy and its forks) are Python, unmaintained, and were used mostly
  for self-bots.
- **It fits `localmx` unchanged.** The connector starts only when the Matrix side implements
  `MatrixConnectorWithServer`; it uses neither of its methods, so `localmx` implements the
  interface with no public address and a router nothing serves. The mux fork exports LINE contact
  status messages.
- **The fallback** is the NotificationListener (see
  [NotificationListener fallback](#notificationlistener-fallback-p3-android)): receive-only, no
  history, no media, no session taken from LINE. It stays P3 and is the path to take if LINE
  starts suspending accounts that use the connector.

### The pin

The connector's releases (`1.2.0`, 2026-05-17) are not Go module tags and lag six months of fixes,
so `deps.lock` pins the `muxmuxmux/line` profile status branch beside the monthly release set (see
[architecture.md](architecture.md)). The upstream base is `1941271` (2026-11-19). Updating it
requires a compatible fork that retains contact status messages. The pinned commit lacks three
later upstream fixes:

- when a token refresh fails, it signs in again with the stored email and password, which makes
  LINE ask for a PIN on the phone (fixed in `d94e2b4`). A QR login stores no password, so this
  applies only to the email-and-password flow;
- when its Letter Sealing keys are not loaded yet, it can send a message without Letter Sealing,
  readable by LINE's servers, instead of waiting for them (fixed in `a037325`);
- removing the login disconnects without logging out of LINE (fixed in `332d8cb`), so the session
  stays listed in LINE until LINE expires it or the user logs it out in the LINE app.

### Contact status messages

The linked LINE account passes the contact's status message to mux when it reads the contact
profile, including after LINE's contact update operation. A successful contact response with an
empty status clears the text. Failed or mismatched responses leave the last status intact.
The status appears on the exact direct chat and on the person's profile within the current mux
profile's accounts. The direct chat also offers a status refresh through its receiving LINE account.

The linked connector exposes no profile music or Stories path. LINE discontinued VOOM Stories
in Japan, Taiwan, and Thailand. See [LINE's regional notice](https://help.line.me/line/smartphone?contentId=200001630&lang=en).

### Login and the one desktop-class session

- LINE allows one primary phone and a few secondary logins, at most one of each kind. The
  connector takes the **Chrome extension** slot. Logging in to `mux` signs out LINE's Chrome
  extension, and logging in to the extension signs `mux` out (Beeper's README says so). Whether it
  also signs out LINE for Windows or Mac is **[unverified]**: one Japanese guide counts the Chrome
  extension, Windows and Mac apps as one "PC" kind with a single slot, while Beeper names only the
  extension. The iPad and a second Android phone use other slots and are not affected.
- Because each device logs in to each account on its own (see
  [login-and-health.md](login-and-health.md#login-flows)), the Android and macOS apps would each
  take that one slot: **only one `mux` install can hold a LINE account at a time.** LINE on the Mac
  later needs the user to choose which device keeps it.
- In LINE on the phone, **Settings → Account → Allow login** must be on, or LINE refuses every
  secondary login.
- **Flows**, in this order:
  - **QR code** (recommended): the core shows LINE's QR code; the user scans it with LINE on the
    phone, then types the PIN `mux` shows into the LINE app. No password passes through `mux`. The
    code is a `line.me` link, so the step also offers **Open in LINE on this device**, since LINE is
    usually on the same phone as `mux`; whether LINE accepts its own login link opened that way
    is **[unverified]**. The connector's QR login needs the account to have a Letter Sealing key
    chain, which LINE accounts have by default; if LINE signs the new QR session out at once, the
    connector asks for the email login instead.
  - **Email and password**: the email set in LINE (Settings → Account → Email address) and the
    password, then a PIN shown here to type into the LINE app. **The connector keeps the email and
    password in the login's record on the device** (the core's database), to sign in again when
    LINE asks; `mux`'s note on the step says so. Accounts created with a phone number or Google
    have no email until the user sets one.
- `mux` adds its own hint to the QR step (turn on Allow login; signing in here signs out the Chrome
  extension) and to the email step (the password is kept on this device).
- **Several accounts** are several logins, one per LINE account, named by the LINE display name.
  Each one takes that account's Chrome slot.

### Conversations, identities and capabilities

- **Conversations:** a 1:1 chat is a `dm` conversation, keyed by the other person's LINE MID; a group
  is a group. A pending group invitation arrives as a message request, which the user can accept.
  Official and business accounts arrive as `dm`s too.
- **Identities** are LINE users, keyed by their MID and named by their LINE display name. LINE
  exposes no phones or emails of other users, so LINE identities carry no keys and join persons only
  by a name suggestion or a manual merge (see [people.md](people.md#merge-rules)).
- **Directory and search:** there is no directory sync (no LINE policy, so the default of none) and
  people search never calls the connector's search, because it looks every query up as a LINE ID
  and reloads the whole friends list; LINE limits ID searches. Friends appear as their chats sync.
  Once a week the account's groups are read again with their members, 20 groups per request,
  10 seconds apart, as its roster (see [directory.md](directory.md#rosters)), so a group whose
  first sync carried no members, as the connector strips them then, still has its members known.
  At this pin the connector resolves only MIDs, so new 1:1 chats start only with identities `mux`
  already has.
- **Capabilities** come from the connector's room features: text up to 10,000 characters, replies,
  one reaction per person from LINE's set of about 120 emoji, deletes within 24 hours, read
  receipts, deleting the chat on this side, locations (received; sending lands in a later commit),
  images, stickers, files, videos, audio and voice notes. Captions are dropped. Groups can be
  created with a name of 1 to 50 characters and at least one other person, renamed and given a
  picture.
- **Media without ffmpeg:** on the phone, sending a video uses a blank thumbnail (the connector's
  thumbnail needs the `ffmpeg` binary), audio that is not in a LINE format is sent unconverted, and
  HEIC photos cannot be sent (they need `heif-dec`). Received media needs neither.
- **Blasts never send on LINE** (see [outbound.md](outbound.md#ban-safety)).
- **Health:** the connector polls LINE's event stream, refreshes its token itself and reports a
  logout with LINE's reason (another Chrome login, a password change, LINE ending the session), so it
  has no wake check. When LINE ends the session, the account turns red with "log in again".
- **Cost on the phone:** the translated crypto module allocates 16 MB of linear memory per runtime
  and embeds a 4 MB memory image, so each LINE account likely uses tens of MB of memory
  **[unverified]**. The connector grows the arm64 `libmost.so` by about 16 MB (116 MB to 133 MB in
  the first build with it). The connector also links the AWS S3 client through
  `ffmpeg-go`; it is never called.
- Whether the connector keeps its session through Android's Doze and network changes without a
  wake check, and whether LINE accepts the login from a phone's IP, is **[unverified]** until the
  first login on the phone.

## NotificationListener fallback (P3, Android)

For long-tail apps, a `NotificationListenerService` reads incoming notifications and replies through
`RemoteInput`. It has no history and no media.

The listener that names the devices of Quick Share arrivals (see
[nearby-share.md](nearby-share.md#device-names)) is the same Android service, limited today to the
Quick Share packages; this fallback would widen it.

## Telegram profile bio

A Telegram direct chat can show the other person's profile bio under their name. **Load Telegram
bio** fetches one profile through that chat's receiving account, using the peer already known to
the connection. **Refresh Telegram bio** updates or clears the saved value. Opening the chat uses
the stored value. The fetch shares Telegram's story loading and flood backoff limits.

## Telegram keepalive

Telegram drops a connection in two ways, and both hit `mux` while the phone's CPU sleeps with the
screen off, because Go's timers (and so every library's keepalive) stop during that sleep:

- **`ping_delay_disconnect`.** gotd, the MTProto library in mautrix-telegram, pings with
  `ping_delay_disconnect` and `disconnect_delay` = ping interval + ping timeout, and Telegram closes
  the socket that long after the last one. With the connector's 30 s + 10 s, the phone logs showed
  every drop almost exactly 40 s after the last pong ("read length: EOF" from DC 1).
- **The idle timeout.** With no ping at all, Telegram closes a socket that has been silent for
  about 115 s: with a 270 s interval, no pong ever came and every drop was 114–115 s after the last
  activity.

So `mux` keeps Telegram's connection itself:

- gotd's ping interval is set so long (ten years) that gotd never sends `ping_delay_disconnect`,
  and no disconnect deadline is ever armed.
- The core sends a plain MTProto ping (`ping`, which arms no deadline but counts as activity) about
  every 60 s, well under the 115 s idle timeout. It reaches gotd's client through reflection on the
  connector's unexported `client` field; a test fails if upstream renames it. mautrix-telegram and
  gotd are not changed.
- While the phone is awake for any reason, the core also pings Telegram every 90 s, so a connection
  that gotd reopened after a drop stays open instead of reaching the idle timeout again two minutes
  later. This timer never wakes the phone: it is a plain Go timer, which stops while the CPU sleeps,
  and it only sends the same plain ping. Its unanswered pings are left to the keepalive pass below.
- If a ping goes unanswered for 8 s and the connection had been connected for at least 15 s, the
  core restarts it with a fresh client (a gotd client cannot connect again once disconnected). A
  connection that is reconnecting, as after a network change, is left to gotd, so the two never
  race (see [apps.md](apps.md#background-connection-android)). This replaces gotd's own
  dead-connection detection, which its ping loop did before.
- How often the keepalive runs while the phone is unused is set by the wake policy (see
  [battery.md](battery.md)): 60 s while the phone is in use or charging, stretched up to 10 minutes
  with the screen off, at night, under Do Not Disturb or Battery Saver, or when a network is muted.
  Telegram's own check is never between 100 s and 5 minutes apart: such an interval becomes 100 s,
  under its idle timeout, because a check just past the timeout would reconnect every time (see
  [battery.md](battery.md#connection-check)). From 5 minutes on, Telegram's connection drops between
  checks and reconnects and catches up at the next one (see
  [battery.md](battery.md#stretched-checks-and-telegram)).
- While the CPU sleeps, the keepalive needs a wake-up: it is part of the core's one shared
  timer, so on Android it is the same exact alarm that serves reminders and send later (see
  [apps.md](apps.md#reminders-and-alarms-android)). The alarm's broadcast keeps the phone awake until
  the pings are answered.
- The same keepalive pass also sends WhatsApp's keepalive and the keepalive of Messenger's
  encrypted-chat (whatsmeow) connection, so they also survive the sleep instead of reconnecting.

### Battery trade-off

Each wake-up costs a CPU wake of well under a second and one small packet per network. A reconnect
every two minutes cost a TCP connect, the MTProto session setup and a `getDifference` catch-up, which
is several round trips and kilobytes, plus a burst of database writes. On wifi both keep the radio
mostly idle; on mobile data each wake-up and each reconnect keeps the radio in its high-power state
for some seconds, so the per-minute ping costs about as many radio wake-ups as the old reconnects
did, but each is far smaller. Whether the net effect is a saving is **[unverified]** and is measured
on the test phone: battery use of `mux` per night with the screen off, before and after, from
Settings → Battery & background.

Doze limits how often an app may use allow-while-idle alarms. Whether a battery-exempt app's alarm
still fires every minute in deep Doze is **[unverified]**; if not, connections may again drop in
Doze and reconnect at its maintenance windows.

## Incoming calls (P1)

`mux` never handles call audio or video. When a call arrives through a connector, `mux` rings like a
phone app and hands the call off to the network's own app, so the user hears calls even with that
app's own notifications muted.

What the pinned connectors surface (the per-network audit is the `IncomingCalls` capability, see
[networks.md](networks.md#capabilities)):

| Network | While it rings | After it ends |
|---|---|---|
| WhatsApp | `CallOffer` becomes an "Incoming call" message with a call action, only within 15 minutes of the offer. The connector writes every 1:1 offer as voice; `mux` also listens to `CallOffer` and `CallOfferNotice` itself and, when the offer is for video (its `<video>` child **[unverified]**, or the notice's media), makes the ringing item and the alert a video call | Nothing from the connector. `mux` listens to whatsmeow's `CallAccept`, `CallReject` and `CallTerminate` itself |
| Telegram | `updatePhoneCall` (requested) becomes a "Started a call" message with a call action, which the fork tags with `most.call_state` `ringing` and `most.call_id` | `messageActionPhoneCall` becomes a notice: "Call missed", "Call ended (duration)", "Call rejected" |
| Signal | A call offer becomes an "Incoming call" (or "Incoming video call") message with a call action; the `muxmuxmux` fork adds the offer's voice or video type, `most.call_state` `ringing` and `most.call_id` | The fork bridges every hangup with its type: "Call answered on another device" (ended), "Call declined on another device" (declined), busy (missed), or "Call ended". Whether a linked device receives the offer and the accepted hangup while the phone is online is **[unverified]** |
| Messenger | Not seen yet. End-to-end encrypted chats deliver call signals as whatsmeow `fb:call` events; upstream mautrix-meta bridges only their `missed` and `ended` types, which is what Beeper shows. The `muxmuxmux` fork bridges those and treats an event type naming a start, ring or offer as ringing; it logs every call event's type at info, so a live call shows whether a ringing type exists **[unverified]**. Until one is seen, `incoming_calls` stays No and no account switch is offered | `fb:call` `missed` and `ended` (with the length) become "Missed voice call" and "Voice call ended" items, grouped by the call's `ParentID`; the encrypted call log (`RTC_*`) and the other chats' call log (`xma_rtc_*`) become call items too |
| Instagram | Nothing | The fork marks the call record notice (`IG_VIDEO_CALL_XMAT`) as an ended or missed call item |
| Google Messages | Not applicable | Not applicable |
| Matrix | `m.call.invite`, and MatrixRTC `m.rtc.notification` or `m.call.notify` asking to ring, become an "Incoming call" item within the call's lifetime | `mux`'s own Matrix connector adds a missed, declined or ended item from `m.call.hangup`, `m.call.reject` and the last `m.call.member` leaving (see [matrix.md](matrix.md#calls)) |
| Discord | `mux` reads the user gateway's raw `CALL_CREATE` and `CALL_UPDATE`: when a DM or group DM call's `ringing` list names the user, it adds an "Incoming call" item (voice; Discord does not say video while it rings) with `most.call_id` | The connector's call message stays an ordinary message. The ring stops when `CALL_UPDATE` no longer rings the user (answered once the user is in the call) or on `CALL_DELETE`. Whether a user-token session receives `CALL_CREATE` is **[unverified]** |
| X | The `muxmuxmux` fork bridges X Chat's `AVCallStarted` as "Incoming voice call" or "Incoming video call" with `most.call_state` `ringing`. Whether it arrives while the call rings for the callee is **[unverified]**, so `incoming_calls` stays No | `AVCallMissed` and `AVCallEnded` (with the length) become missed and ended call items |
| LINE | Nothing: LINE sends only the call's record afterwards | The connector's call record, with the length from its text ("Voice call (1m05s)"). It labels every unanswered call "Missed"; `mux` records one the user placed as an unanswered outgoing call instead |
| Slack, Google Chat, Instagram | Nothing: no ring event in the pinned connectors (see the `incoming_calls` reasons) | Instagram's call notice |

- These events reach `localmx` as ordinary messages. `localmx` stores them as items of kind `call`,
  with the call's state (`ringing`, `missed`, `ended`, `rejected`, `group`) and type (`voice`, `video`).
- A group voice or video chat that merely starts (Telegram's "Started a video chat") never rings,
  because nobody is calling the user: it is stored with the state `group` and shows as "Telegram
  group call", with its length once it ends. A group call that asks to ring the user (Matrix's
  ring notification) does ring.
- A ringing call raises an incoming-call alert (see [apps.md](apps.md#android-incoming-calls)). The
  ringing item stays in the timeline as "Incoming WhatsApp voice call".
- **Switches.** Alerts are on by default. Settings → Notifications → **Incoming calls** turns them
  off everywhere, and each account's settings have **Incoming calls** for that account alone (see
  [views.md](views.md#notification-settings)). A ringing call follows these switches, not the
  chat's or the account's message mute: muting a chat or an account's messages does not silence
  its calls. Profiles still apply: **Off** and timed mutes silence a call, and outside a schedule
  a call is delivered silently (see "Profiles and notifications" above).
- The alert says which network and account the call came to, voice or video, and who is calling.
- The alert stops ringing when the call is answered elsewhere or ends: WhatsApp's `CallAccept`,
  `CallReject` or `CallTerminate` for that call, Telegram's accepted or discarded `updatePhoneCall`
  (through the `muxmuxmux` fork's call hook, matched by the ringing message's `most.call_id`), or
  any network's missed, declined or ended call item in that conversation (Signal's hangups,
  Messenger's `fb:call` end). Otherwise it stops after 60
  seconds.
- A call the user placed is never missed by them: when a connector labels the user's own call
  missed (LINE's unanswered calls, Telegram's "Call missed" to the caller), `mux` records an
  unanswered outgoing call.
- A missed call adds a "Missed voice call" (or video) item to the timeline:
  - WhatsApp: when whatsmeow reports `CallTerminate` for a call that rang within the last two
    minutes on that account and no `CallAccept` came first. A ringing item is matched to its offer
    by the offer's time, so each call ends on its own call ID and two overlapping calls stay apart;
    a ring whose offer was not seen ends with the account's next `CallTerminate`. A `CallReject`,
    or a `CallTerminate` with reason `rejected_elsewhere` (declined in the WhatsApp app, seen in live
    tests), records "Declined" instead; reason `accepted_elsewhere` records an ended call. Whether `CallAccept` and `CallReject` reach a linked device when the
    phone's WhatsApp answers or declines is **[unverified]**; until checked, a call answered on
    another device may show as missed.
  - Telegram: from its "Call missed" notice.
  - Messenger: from its `fb:call` missed event or its missed-call log.
  - Matrix: when someone else's 1:1 call ends unanswered, or a ringing group call ends without the
    user's account joining it (see [matrix.md](matrix.md#calls)).
- The caller's name and picture come from the person the caller's identity belongs to (see
  [people.md](people.md)).
- Receiving a call and its alert send nothing to the network, so Incognito does not affect them
  (see [safety.md](safety.md)).

## Cross-network group merging

The same group on two networks (for example "Fords Adam Nadja Eve" on both WhatsApp and Messenger)
can be merged manually into one hub row; `mux` only suggests such merges (see
[views.md](views.md#merged-groups) and [people.md](people.md#group-merging)).

Bonjour display-name changes in DNS-SD TXT records update the nearby entry, existing chat title and automatic contact name for the same service instance. A different service instance is a separate endpoint. Preserve conversation history and custom contact names when the display name changes.
