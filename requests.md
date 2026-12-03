# Requests

**Requests** gathers what people ask of the user before a conversation exists: message requests
(chats from people the user has not accepted), friend requests and invitations. They live in their
own view, reached from the channel rail, and stay out of the hub until the user accepts them.

The user chose **Accept wherever the network's own client can accept**. `mux` never accepts,
declines or deletes a request by itself: every action is the user's tap on that one request, and
each is the call the network's own client makes for the same button, sent through the connector's
existing session with the headers it already sends (see [safety.md](safety.md)).

## What each network offers

What the pinned connectors (see [deliverable/deps.lock](deliverable/deps.lock)) and their client
libraries expose, and what `mux` does with it. "Accept" and "Decline" are the calls `mux` makes on
the user's tap; a request without a Decline call has **Open in app** for it.

| Network | Request | Listed | Accept | Decline | Notes |
|---|---|---|---|---|---|
| Messenger | Message requests (the pending folder) | Yes: the connector bridges pending threads and flags them (`FolderName = "pending"`, `MessageRequestStatus`); spam is never bridged | Yes: the connector's accept, the Lightspeed `AcceptMessageRequestTask` the web client sends | **Delete**: the connector's delete chat, the Lightspeed `DeleteThreadTask` | Meta checkpoints unusual activity; one tap per request |
| Facebook | Friend requests | No: the connector has no friend-request call | — | — | Would need GraphQL calls the connector does not make |
| Instagram | Message requests (the PENDING and SPAM folders) | Yes, once a request's message arrives (`SystemFolder` PENDING or SPAM). Requests are not backfilled; the initial sync reads only the Inbox | Yes: the connector's accept, the web GraphQL `useIGDirectAcceptMessageRequestMutation` | **Delete**: the connector's delete chat, the web GraphQL delete-thread mutation | Instagram is the likeliest network to checkpoint; one tap per request |
| Instagram | Follow requests | No | — | — | No call in the connector |
| LinkedIn | Message requests (pending Inbox conversations, including InMail) | Yes: a conversation in state `PENDING` the user never wrote in. Conversations outside the Inbox category (for example spam) are not synced | Yes: a partial update of the conversation to state `ACCEPTED` on `voyagerMessagingDashMessengerConversations`, the endpoint and headers the connector already uses for renames, built in `mux` because the connector has no accept call. That this is exactly the web client's Accept is **[unverified]**; a reply also accepts, as the web client does | **Delete**: the connector's delete conversation | LinkedIn restricts accounts with unusual request patterns |
| LinkedIn | Invitations (connection requests) | No: the connector has no invitations call and ignores the realtime `invitationsTopic` | — | — | |
| WhatsApp | Chats from numbers not in the address book | Yes, as **Not in contacts**: a 1:1 chat the user never wrote in, whose sender is not in WhatsApp's address book and not in the phone's contacts | No request concept; the chat stays in the hub | **Dismiss** (here only) | Computed on the device |
| Telegram | Chats from non-contacts (the "Add contact / Block" bar) | Yes, as **Not in contacts**, the same way. The bar's own state (`messages.getPeerSettings`) is not read | No request concept | **Dismiss** (here only) | No extra request |
| Signal | Message requests | Yes: a 1:1 chat whose sender is not whitelisted (`ProbablyMessageRequest`) | Yes: the connector's `ACCEPT` message-request response | **Delete**: the `DELETE` response | The normal linked-device responses |
| Discord | Message requests (DMs from non-friends) | Yes: a DM with `is_message_request` | Yes: the connector's `PUT /channels/{id}/recipients/@me`, as the client's message-requests page does | No call exists: **Open in app** | Discord bans self-bots; one tap per request |
| Discord | Friend requests | Yes: from the session's own state (`READY` relationships, type incoming), no request | Yes: `PUT /users/@me/relationships/{id}` | **Ignore**: `DELETE` the same | Never in bulk |
| Steam | Friend requests | Yes: incoming requests from the connected Friends roster on Android | Open in Steam | Open in Steam | Outgoing requests and blocked accounts are excluded. A complete roster reconciles pending rows. |
| X | Message requests (the DM requests inbox) | Yes: the connector syncs untrusted conversations and flags them | Yes: `POST /i/api/1.1/dm/conversation/{id}/accept.json`, the web client's call | **Delete**: the connector's delete chat | X suspends automated accounts; one tap per request |
| Slack | Slack Connect invitations | No: the client library has no Connect-invite call | — | — | |
| Reddit | Chat requests | Yes: Matrix invites in the chat sync; `mux` keeps the inviter and the room's name | Yes: join the invited room on Reddit's chat server. That this is exactly what Reddit's web client sends is **[unverified]** | **Decline**: leave (reject) the invite | `mux` is an unofficial Reddit chat client |
| Matrix | Room invitations (`rooms.invite` in the sync) | Yes: each pending invite, with the inviter and the room's name from its invite state | No: `mux` never joins a Matrix room; **Open in app** | No: `mux` never rejects a Matrix invite; **Open in app** | Read-only, see [matrix.md](matrix.md#conversations) |
| GitHub | Repository invitations | Yes: `GET /user/repository_invitations`, a conditional request | Yes: `PATCH /user/repository_invitations/{id}` | **Decline**: `DELETE` the same | GitHub's public REST API |
| GitHub | Organization invitations | Yes: `GET /user/memberships/orgs?state=pending` | Yes: `PATCH /user/memberships/orgs/{org}` with state `active` | No user call: **Open in app** | |
| Google Chat | Space invitations | Yes: the user's own invited membership, which arrives only as a realtime event; the space is created with the user invited, and stays a request until the user joins | Yes: the user's join, which the connector sends as Google Chat's `create_membership` | **Decline**: the user's leave, sent as `remove_memberships` for the invited membership | Spam-filed invitations are not shown; an invitation sent while `mux` was offline is not seen |
| Google Messages, Gmail, Bitchat | — | No request concept | — | — | |

## Open in app

**Open in app** opens the exact thread or person in the network's app (or its site when the app is
not installed), from the IDs `mux` already holds. The same links back **Open in <Network>** in a
conversation header's "…" menu (see [views.md](views.md#open-in-app)). Each link form was checked on an Android phone
for which app claims it; "docs" means the network documents the form.

| Network | Link | Built from | Status |
|---|---|---|---|
| Messenger | `https://www.messenger.com/t/<thread id>` | The portal ID, which for a 1:1 thread is the other person's Facebook ID; an end-to-end encrypted thread uses `https://m.me/<their Facebook ID>` | The Messenger app claims both; opening the right thread is **[unverified]** |
| Instagram | `https://ig.me/m/<username>` when the username is known, else `https://www.instagram.com/direct/t/<thread id>` | The identity's handle, or the portal ID | `ig.me/m/` is docs (Instagram's link to message an account); the thread form is **[unverified]**. The Instagram app claims both |
| LinkedIn | `https://www.linkedin.com/messaging/thread/<thread id>/` | The thread part of the conversation URN | The LinkedIn app claims it; **[unverified]** |
| X | `https://x.com/messages/<conversation id>` | The portal ID | The web client's thread URL; **[unverified]** |
| Discord | `https://discord.com/channels/@me/<channel id>`; a friend request `https://discord.com/users/<user id>` | The portal ID; the user ID | docs (Discord's own link forms); the Discord app claims both |
| Signal | none | Signal links need a phone number or username, which a request's sender has not shared | **Accept** and **Delete** are in `mux` |
| Reddit | `https://chat.reddit.com/room/<room id>` | The invited room's ID; the same link stays the chat's Open in app link once the request is accepted, for 1:1 chats and groups | **[unverified]** |
| Matrix | `https://matrix.to/#/<room ID>?via=<inviter's server>` | The invited room's ID and the inviter's homeserver | docs (matrix.to); which client opens it is the user's choice, such as Element |
| WhatsApp | `https://wa.me/<phone number>` | The sender's phone number | docs (WhatsApp's click to chat) |
| Telegram | `https://t.me/<username>`, else `tg://user?id=<user id>` | The handle, else the user ID | docs (Telegram's deep links) |
| GitHub | The invitation's `html_url`, an organization's `https://github.com/orgs/<org>/invitation` | GitHub's answer | docs |

## Requests view

**Requests** is a filter of the channel rail, like Drafts and Muted (see
[views.md](views.md#channel-rail)): selecting it shows the pending requests in place of the hub's
rows, with the rail still open and "Requests" in the top bar. It is not a separate page. The rows
are grouped by network, newest first within a network, in the networks' usual order.

- Each row shows who (name and picture, with the handle when known), the network icon, the context
  where the network gives one (the repository and permission for a GitHub invitation, the
  invitation's organization, "Friend request" on Discord), and when it arrived.
- A message request also shows the first message's preview.
- The actions are the ones the table allows: **Accept** and **Decline** (named **Delete** for
  message requests, **Ignore** on Discord), and **Open in app** where a link exists (see
  [Open in app](#open-in-app)). A message request can also be opened as
  a chat (**Open chat**) to read it; reading it sends no read receipt and no typing (see
  [chat-networks.md](chat-networks.md#incognito)), and replying in it is the network's own way to
  accept, where the network has one.
- **Accept** moves a message request's chat into the hub. **Decline** or **Delete** removes the
  request; a deleted message request's chat is deleted on the network and here.
- Each action asks for no confirmation but reports the network's error on the row when it fails;
  nothing is retried automatically.
- **Not in contacts** is a separate section at the end: WhatsApp and Telegram chats from people not
  in the user's contacts. They stay in the hub as usual; the section only points them out, with
  **Open chat**, **Open in app** and **Dismiss**, which hides the one chat from the section for
  good. Only chats with a message in the last 30 days are listed, and only on accounts whose
  contact directory has synced at least once (see [directory.md](directory.md)).
- A row is laid out for the list's own width, which the open rail narrows (a 360 dp phone leaves
  about 296 dp): the picture, the network icon with the name and time, then the preview (or the
  context) on the left, and at most two compact actions. Where the list is narrower than 400 dp,
  the actions sit on a line under the text instead of beside it, so nothing is squeezed.
  - The **primary** action is one of: **Accept** where `mux` can accept, otherwise **Open in
    app**, otherwise **Open chat**. Accept and Open in app are never both on the row.
  - The **secondary** action, an icon button beside it, is **Decline** (or Delete, Ignore), or
    **Dismiss** on a Not in contacts row.
  - Everything else (Open in app and Open chat when Accept is primary, Dismiss) is in the row's
    **⋯** menu, which a long-press also opens. Each menu item has an icon; Open in app has the
    "open externally" one.
- Tapping a chat request opens it as a chat; tapping any other row opens its menu.
- A line above the rows has the notification switch (see [Notifications](#notifications)) and
  **Refresh**, which reads the polled sources now.

## In the hub and the rail

- A pending message request is not in the hub, in a profile's hub, or in a channel's unread
  badges, and its messages do not notify as messages. It is still found by search and is in the
  person's timeline.
- When the request is accepted, here or on another device of the user's, the network clears its
  flag and the chat appears in the hub with its history.
- The channel rail has a **Requests** filter with a count badge of pending requests (Not in
  contacts is not counted), after Archived and Muted (see [views.md](views.md#channel-rail)). It is
  shown only while there is at least one pending request or Not in contacts chat.
- Requests follow the active profile (see [views.md](views.md#what-a-profile-scopes)), by the same
  membership as the hub's threads: a message request or Not in contacts chat by its conversation
  (its account, person and the thread's own assignment or exclusion), a friend request, chat
  request or invitation by its account, and a GitHub invitation also by its repository or
  organization, the most specific match winning. The list and the badge show only the profile's
  requests; Global shows those no custom profile claims, and Everything shows all. Switching
  profile, or changing a profile's members, updates both at once.

## Notifications

- Each new request notifies once, quietly: no sound and no vibration, on its own Android channel
  **Requests**. A message request notifies at its first message; later messages in it do not
  notify. Tapping the notification opens the hub on the Requests filter.
- A request's notification follows its profiles' notification settings, as a message in the same
  conversation (or on the same account) would (see [views.md](views.md#profile-notifications)): it
  is posted only when they would deliver that message now, loud or silent, and not while they
  are off, muted, or holding messages for a summary. It never depends on the active profile.
- The switch **Notify about new requests** (on by default), at the top of the Requests view and as
  **Requests** in Settings → Notifications, turns these off. Not in contacts chats
  notify as ordinary messages and are not announced again.
- Requests that are already there when an account first syncs do not notify.
- The notification shows the requester's picture, chosen the way a message notification chooses
  its sender's (see [apps.md](apps.md#android-notifications)): the person's chosen, contact or
  network photo when mux already knows the requester on that network, else the picture the
  network sent with the request, else the letter avatar of the requester's name. It is round and
  carries the network's badge, as message notifications' avatars do, and is the notification's
  large icon. It is loaded with a short time limit; a picture that is missing or too slow leaves
  the letter avatar, never an empty slot.
- A picture the network gives as a web address (Discord's and GitHub's avatar links, Steam's avatar
  hash) is downloaded once into local storage and kept with the request, so the Requests view
  shows it too and a later read does not download it again. Only those networks' own avatar hosts
  are contacted. A message request uses the picture of its chat and sender, which the chat sync
  already stores. Reddit chat requests and Matrix invitations carry no picture of their own, so
  they show the requester's known picture or their letter avatar.
- On the Mac, a request that notifies posts a native notification titled with the requester's
  name and the network, with the request's context or first message as its text and the requester's
  picture attached as its image (their letter avatar when there is no picture). Tapping it opens
  mux.

## Polling

Message requests come with the chat sync and need no polling. The other sources are read on a
timer, every 45 minutes, plus when the app comes to the foreground if the last read is more than 10
minutes old. The timer never sets the exact wake-up alarm (see
[architecture.md](architecture.md#timers-and-wake-ups)); a read that came due while the phone slept
runs when the core is next awake:

- Discord friend requests: read from the connected session's state, with no request to Discord.
- Reddit chat requests: kept from the chat sync, with no extra request.
- Matrix invitations: kept from the sync, with no extra request.
- GitHub invitations: two conditional `GET`s per account (repository and organization
  invitations); a not-modified answer changes nothing. They stop with the account's rate-limit stop
  (see [github.md](github.md#rate-limits)).

A request that is no longer pending on the network (accepted or declined elsewhere) leaves the view
at the next read.
