# Protocol features: what the bridges support and what most exposes

Research of 2026-11-23 against the pinned release set (mautrix-go v0.33.0, connectors v0.2611.0).
Sources: `bridgev2/networkinterface.go`, `bridgev2/portal.go`, each connector's
`pkg/connector/capabilities.go`, `handlematrix.go` and its remote-event handlers. This is a plan, not
the contract; features move into the root docs as they are built.

## How a feature reaches the network

Every outbound action is a Matrix event the core hands to `Bridge.QueueMatrixEvent`. bridgev2 looks
up the target by its Matrix event ID in its own `message` table, which is the item's `native_id`,
and calls the connector's optional interface:

| Action | Matrix event most builds | Connector interface |
|---|---|---|
| Quoted reply | `m.room.message` with `m.relates_to.m.in_reply_to` | none extra (`HandleMatrixMessage`, `ReplyTo` filled by bridgev2) |
| React / unreact | `m.reaction` (annotation) / `m.room.redaction` of the reaction event | `ReactionHandlingNetworkAPI` |
| Edit | `m.room.message` with `m.relates_to.rel_type = m.replace` and `m.new_content` | `EditHandlingNetworkAPI` |
| Delete for everyone | `m.room.redaction` of the message | `RedactionHandlingNetworkAPI` |
| Read receipt | ephemeral `m.receipt` | `ReadReceiptHandlingNetworkAPI` |
| Typing | ephemeral `m.typing` | `TypingHandlingNetworkAPI` |
| Mark unread | account data `m.marked_unread` | `MarkedUnreadHandlingNetworkAPI` |
| Mute / pin / archive | account data `m.bridge.mute` (`MuteRoom`), room tags | `MuteHandlingNetworkAPI`, `TagHandlingNetworkAPI` |
| Delete chat | `com.beeper.delete_chat` | `DeleteChatHandlingNetworkAPI` |
| Rename / avatar / topic | `m.room.name` / `m.room.avatar` / `m.room.topic` state | `RoomName/RoomAvatar/RoomTopicHandlingNetworkAPI` |
| Members | `m.room.member` state | `MembershipHandlingNetworkAPI` |
| Disappearing timer | `com.beeper.disappearing_timer` state | `DisappearTimerChangingNetworkAPI` |
| Poll / vote | `org.matrix.msc3381.poll.start` / `.response` | `PollHandlingNetworkAPI` |

Inbound, the connector calls `localmx` (`SendMessage`, `MarkRead`, `MarkTyping`, `MarkUnread`,
`MuteRoom`, `TagRoom`, `SendMessageStatus`), so each inbound feature is a `localmx` method.

## Optional interfaces per connector

| Interface | WA | TG | Messenger | GMessages |
|---|---|---|---|---|
| Edit | yes | yes | yes | no |
| Reaction | yes | yes | yes | yes |
| Redaction (delete) | yes | yes | yes | yes |
| ReadReceipt | yes | yes | yes | yes |
| Typing | yes | yes | yes | yes |
| MarkedUnread | yes | no | no | no |
| Mute | yes | yes | no | no |
| Tag (pin only) | yes | yes | no | no |
| Poll | yes | yes | yes | no |
| DisappearTimerChanging | yes | yes | no | no |
| RoomName | yes | yes | yes | yes |
| RoomAvatar | yes | yes | yes | no |
| RoomTopic | yes | no | no | no |
| Membership | yes | yes | yes | no |
| ChatViewing | yes | yes | yes | no |
| DeleteChat | yes | yes | yes | yes |
| MessageRequestAccepting | no | no | yes | no |
| UserBlocking | yes | yes | yes | yes |
| Backfilling | yes | yes (with limits) | yes | yes |
| IdentifierResolving / GroupCreating | yes | yes | yes | yes |
| ContactListing | yes | yes | no | method only |
| UserSearching | yes | yes | yes | no |

## Feature matrix

Each cell: **bridge** support / **most core** handles it / **UI** shows or offers it.
"in" is inbound (from the network), "out" is outbound (from most). Gmail is listed where it
applies. Status is as of main at 4191970.

| Feature | WhatsApp | Telegram | Messenger | Google Messages | Gmail | most core today | UI today |
|---|---|---|---|---|---|---|---|
| Quoted reply, in | yes | yes | yes (threads → thread root) | RCS yes | `In-Reply-To` | parsed (`Mapped.ReplyTo`), not exposed | not shown |
| Quoted reply, out | yes (not in announcement groups) | yes | yes | RCS yes, SMS no | n/a (thread reply) | `channel.send reply_to` exists | no action |
| Reactions, in | per event | full sync per message | per event | full sync | – | stored as relation items, folded | text line under bubble |
| Reactions, out | 1 per user | 1 per user (3 Premium), per-chat allowed list | 1 per user | 1 per user (SMS partial) | – | no | no |
| Edits, in | yes | yes | yes | media/text reconciliation (`dont_render_edited`) | – | folded, "edited" flag | "· edited" |
| Edits, out | 15 min | no limit (48 h non-admin, TODO upstream) | 15 min, max 5, text only | no | – | no | no |
| Delete for everyone, in | yes (delete-for-me arrives as OnlyForMe) | yes | yes | yes | – | redaction folded | "Message deleted" |
| Delete for everyone, out | own messages, 2 days | yes | yes | for-me only | – | no | no |
| Delete for me | no | hide | no | yes | – | no | no |
| Read receipts, ours out | yes; **implicit on every send** | yes (also clears mentions/reactions) | FB: implicit skipped; E2EE implicit | yes | IMAP `\Seen` | on chat open, global config flag | – |
| Read receipts, theirs in | DMs and groups | DMs only | yes | DM status; groups from "Read by" text | – | ignored (`MarkRead` only for owner) | not shown |
| Delivery receipts, in | yes | none | E2EE only | yes | – | `SendMessageStatus` → "sent" only | "· sent" |
| Typing, in | text / recording | text / record / upload | yes (not community) | RCS yes | – | ignored (`MarkTyping` no-op) | not shown |
| Typing, out | yes | yes | yes | start only | – | no | no |
| Mark unread | in: no (backfill only); out: yes | no | no | no | IMAP (agent A) | in: `MarkUnread` stored | no action |
| Mute | in/out | in/out | in only | no | – | in: stored | no |
| Archive | in via `archive_tag` (empty by default); out: no | no | no | in: `m.lowpriority` | label (agent A) | `DeleteRoom` archives; lowpriority ignored | no |
| Pin (network favourite) | in/out | in/out | no | in | – | in: stored, seeds hub pins | hub pins are local |
| Polls | start + votes (MSC3381) | text fallback unless `extev_polls`; DMs rejected | groups, multiple choice | no | – | summary "Poll: …" | text |
| Disappearing messages | 24 h / 7 d / 90 d | 16 presets | in only | no | – | timer state stored, not shown; bridgev2 disappear loop redacts | not shown |
| Image | in/out, caption | in/out, caption | in/out, caption | in/out, RCS no caption | attachments | in: blob + summary | image shown |
| Video | in/out | in/out | in/out | in/out | attachments | in: blob | "Video" text |
| Voice note | ogg/opus | ogg/mp3/mp4 | mp4 | mp4 | – | in: blob | "Voice message" text |
| Files | any | any | any | application/*, text/* | attachments | in: blob | "File: name" |
| Stickers | webp | webp/lottie/webm | png/webp | no | – | in: blob | shown if decodable image |
| GIFs | mp4 loop | mp4 | gif | gif | – | in: blob | first frame / text |
| Location | in/out | in/out (geo, venue) | in only | text only | – | summary "Location" | text |
| Contacts (vCard) | in | in | no | no | – | body text | text |
| Mentions | in/out | in/out | in/out | no | – | body text | plain text |
| Threads | community announcements | topics are separate portals | yes (thread root) | no | – | not parsed | flat |
| Forwarding | in: "Forwarded" notice; out: no native API | in: "Forwarded from" quote; out: no | no | no | forward (agent A) | no | no |
| Group rename | yes | yes | yes | yes | – | in: title | no action |
| Group avatar | yes | yes | yes | no | – | in: avatar | no action |
| Group topic | yes | no | no | no | – | stored state | no |
| Add / remove members, leave | yes | yes | yes | no | – | in: member sync | no action |
| Delete chat | yes | yes (DM/minigroup; channels conditional) | yes | yes | trash (agent A) | in: `DeleteRoom` archives locally | no action |
| Backfill on open | initial 50 | initial 50 | initial 50 | initial 50 | IMAP window | bridgev2 initial + catch-up only | local paging only |
| History paging | backward backfill | yes, with limits | yes | yes | IMAP | not wired (no `FetchMessages` on scroll) | stops at local history |
| Message status | sent/delivered/read | sent/read (DM) | sent/read | sent/delivered/read | sent | pending/sent/retrying/failed | text "· sent" |
| Captions | yes | yes (1024 chars) | yes (not E2EE audio) | SMS only | – | in summary | in summary text |
| Link previews | in/out | in/out | in | no | – | ignored | no |
| Block user | DM | DM (+ report) | DM | DM (+ report) | – | no | no |
| Message requests | – | – | accept | – | – | no | no |

## Incognito and what a network sends on its own

Incognito withholds read receipts and typing. `most` never forwards an `m.receipt` or `m.typing`
while it is on, and never uses `ChatViewing`. Some networks still reveal activity:

- **WhatsApp:** `ImplicitReadReceipts` is on, so bridgev2 sends a read receipt for the chat with
  every outgoing event: a message, a reaction, an edit or a delete. Sending anything marks the chat
  read. WhatsApp also sends "unavailable" presence on connect, which is not "online".
- **Messenger:** implicit receipts are skipped for normal chats but sent for end-to-end encrypted
  chats, which also go through WhatsApp's presence.
- **Telegram:** the connector sends no online status of its own, but Telegram shows "online" and
  "last seen" for any active session, and the server may mark a chat read when the user replies.
- **Google Messages:** reads go out only through the read-receipt handler; Incognito covers them.

The UI says this next to the toggle. Making replies not mark read on WhatsApp would need a wrapper
around the connector's `GetCapabilities`, which is not worth the risk.

## Gaps, ranked

Value is to the user (Matus) day to day; cost is core + UI work.

| Rank | Gap | Value | Cost | Notes |
|---|---|---|---|---|
| 1 | Quoted reply: show the quote in bubbles, reply from the long-press menu | high | low | core already sends `reply_to`; needs a reply preview in items |
| 2 | Reactions: send from the menu, chips with counts, tap to toggle | high | low | 1-per-user networks replace the old reaction via bridgev2 |
| 3 | Message status ticks and their read receipts | high | low | delivered via `MessageStatus.DeliveredTo`, read via ghost `MarkRead` |
| 4 | Typing indicator, in and out | medium | low | ephemeral; never stored |
| 5 | Delete for everyone | medium | low | own messages only; per-network age limits |
| 6 | Edit own messages | medium | low | WA/Messenger 15 min; not Google Messages |
| 7 | Incognito | medium | low | one settings flag in the core |
| 8 | Chat actions: archive, mute, mark unread, delete chat | high | medium | network where supported, otherwise local, and the UI says which |
| 9 | Message actions: copy, delete for me (local hide), info | medium | low | |
| 10 | Media send: image, video, file, voice note | high | medium | `UploadMedia` into blobs, then `m.image` etc. |
| 11 | Media playback: video, voice, GIF | high | medium | platform players |
| 12 | History paging from the network | medium | medium | `FetchMessages` backward on scroll past local history |
| 13 | Link previews and mentions rendering | low | low | |
| 14 | Forwarding (re-send content to another chat) | low | low | no native forward in any connector |
| 15 | Group admin: rename, avatar, members, leave | low | medium | |
| 16 | Polls (show options and votes, vote) | low | medium | |
| 17 | Disappearing timer display and change | low | low | |
| 18 | Location and contact cards | low | low | |
| 19 | Threads | low | high | only Messenger and WA communities |

## Build order

1. First batch: quoted reply, reactions, edits, delete for everyone, status ticks, their read
   receipts, typing in and out, Incognito, and the outbound read-receipt fix.
2. Second batch: chat actions (archive, mute, mark unread, delete chat) and the full message
   menu (copy, delete for me, forward, info).
3. Then media send, media playback and history paging.
