# Requests

**Requests** gathers what people ask of the user before a conversation exists: message requests
(chats from people the user has not accepted), friend requests and invitations. They live in their
own view, reached from the channel rail, and stay out of the hub until the user accepts them.

Requests are P1 where the pinned connector already knows about them, and list-only elsewhere.
`most` never accepts, declines or deletes a request by itself: every action is the user's tap on
that one request.

## What each network offers

What the pinned connectors (see [deliverable/deps.lock](deliverable/deps.lock)) and their client
libraries expose, and what `most` does with it. "Accept" and "Decline" are the calls `most` makes on
the user's tap; everything else opens the network's own app or site.

| Network | Request | Listed | Accept / decline from `most` | Ban risk and why |
|---|---|---|---|---|
| Messenger | Message requests (the pending folder) | Yes: the connector bridges pending threads and flags them as message requests (`FolderName = "pending"`, `MessageRequestStatus`); spam is never bridged | No: **Open in app**. The connector can accept (the web client's Lightspeed `AcceptMessageRequestTask`), but `most` keeps Meta accounts to the plainest use | Meta checkpoints new or unusual activity; listing makes no extra request |
| Facebook | Friend requests | No: the connector has no friend-request call | Not offered | Would need GraphQL calls the connector does not make |
| Instagram | Message requests (the PENDING and SPAM folders) | Yes, once a request's message arrives: the connector flags `SystemFolder` PENDING or SPAM. Requests are not backfilled; the initial sync reads only the Inbox | No: **Open in app**. The connector can accept (the web GraphQL `useIGDirectAcceptMessageRequestMutation`), but [safety.md](safety.md) keeps Instagram from accepting requests | Instagram is the likeliest network to checkpoint |
| Instagram | Follow requests | No | Not offered | No call in the connector |
| LinkedIn | Message requests (pending Inbox conversations, including InMail) | Yes: a conversation in state `PENDING` that the user never wrote in. Conversations outside the Inbox category (for example spam) are not synced | No button: **Open in app**, or reply in `most`, which accepts it as LinkedIn's web client does (the reply carries `conversationState: ACCEPTED`) | LinkedIn restricts accounts with unusual request patterns; a reply is the normal client behaviour |
| LinkedIn | Invitations (connection requests) | No: the connector has no invitations call and ignores the realtime `invitationsTopic` | Not offered; **Open in app** from LinkedIn's own invitation emails | Paging invitations would be a call the connector does not make |
| WhatsApp | Chats from numbers not in the address book | Yes, as **Not in contacts**: a 1:1 chat the user never wrote in, whose sender is not in WhatsApp's address book and not in the phone's contacts | No request concept; the chat stays in the hub. **Open chat**, **Dismiss** | None: computed on the device from what `most` already holds |
| Telegram | Chats from non-contacts (the "Add contact / Block" bar) | Yes, as **Not in contacts**, the same way. The bar's own state (`messages.getPeerSettings`) is not read **[unverified]** whether it would add anything | No request concept; the chat stays in the hub. **Open chat**, **Dismiss** | None: no extra request |
| Signal | Message requests | Yes: the connector flags a 1:1 chat whose sender is not whitelisted (`ProbablyMessageRequest`) | **Accept** and **Delete**: the connector's own message-request response (`ACCEPT`, `DELETE`), the sync message Signal's own clients send | Low: these are the normal linked-device responses |
| Discord | Message requests (DMs from non-friends) | Yes: the connector flags a DM with `is_message_request` | **Accept**: the connector's own call (`PUT /channels/{id}/recipients/@me`, as the client's message-requests page does). No decline call exists: **Open in app** | Discord bans self-bots; one tap per request stays human-paced |
| Discord | Friend requests | Yes: read from the session's own state (`READY` relationships, type incoming), no request | **Accept** (`PUT /users/@me/relationships/{id}`) and **Ignore** (`DELETE` the same), the client's own calls | As above; never in bulk |
| X | Message requests (the DM requests inbox) | Yes: the connector syncs untrusted conversations and flags them | **Accept** (`POST /i/api/1.1/dm/conversation/{id}/accept.json`, the web client's call) and **Delete** (the connector's delete chat) | X suspends automated accounts; one tap per request |
| Slack | Slack Connect invitations | No: the client library has no Connect-invite call | Not offered; **Open in app** | — |
| Reddit | Chat requests | Yes: they arrive as Matrix invites in the chat sync; `most` keeps the inviter and the room's name | No: **Open in app**. [safety.md](safety.md) keeps Reddit from accepting chat requests | `most` is an unofficial Reddit chat client |
| GitHub | Repository invitations | Yes: `GET /user/repository_invitations`, a conditional request | **Accept** (`PATCH /user/repository_invitations/{id}`) and **Decline** (`DELETE`), GitHub's public API | None: the official REST API, within its rate limits |
| GitHub | Organization invitations | Yes: `GET /user/memberships/orgs?state=pending` | **Accept** (`PATCH /user/memberships/orgs/{org}` with state `active`). GitHub has no user call to decline: **Open in app** | None |
| Google Messages, Gmail, Bitchat | — | No request concept | — | — |

The deep links of **Open in app** are **[unverified]** for each network's mobile app; they are the
networks' web addresses, which the phone hands to the app when it is installed.

## Requests view

The **Requests** view lists pending requests grouped by network, newest first within a network, in
the networks' usual order (see [views.md](views.md#channel-rail)).

- Each row shows who (name and picture, with the handle when known), the network icon, the context
  where the network gives one (the repository and permission for a GitHub invitation, the
  invitation's organization, "Friend request" on Discord), and when it arrived.
- A message request also shows the first message's preview.
- The actions are the ones the table allows: **Accept** and **Decline** (named **Delete** on Signal
  and X, **Ignore** on Discord), otherwise **Open in app**. A message request can also be opened as
  a chat (**Open chat**) to read it; reading it sends no read receipt and no typing (see
  [chat-networks.md](chat-networks.md#incognito)), and replying in it is the network's own way to
  accept, where the network has one.
- **Accept** moves a message request's chat into the hub. **Decline** or **Delete** removes the
  request; a deleted message request's chat is deleted on the network and here.
- Each action asks for no confirmation but reports the network's error on the row when it fails;
  nothing is retried automatically.
- **Not in contacts** is a separate section at the end: WhatsApp and Telegram chats from people not
  in the user's contacts. They stay in the hub as usual; the section only points them out, with
  **Open chat** and **Dismiss**, which hides the one chat from the section for good. Only chats with
  a message in the last 30 days are listed, and only on accounts whose contact directory has synced
  at least once (see [directory.md](directory.md)).
- The view's menu has the notification switch (see [Notifications](#notifications)) and
  **Refresh**, which reads the polled sources now.

## In the hub and the rail

- A pending message request is not in the hub, in a profile's hub, or in a channel's unread
  badges, and its messages do not notify as messages. It is still found by search and is in the
  person's timeline.
- When the request is accepted, here or on another device of the user's, the network clears its
  flag and the chat appears in the hub with its history.
- The channel rail has a **Requests** entry with a count badge of pending requests (Not in contacts
  is not counted), after Archived and Muted (see [views.md](views.md#channel-rail)). It is shown only
  while there is at least one pending request or Not in contacts chat.

## Notifications

- Each new request notifies once, quietly: no sound and no vibration, on its own Android channel
  **Requests**. A message request notifies at its first message; later messages in it do not
  notify. Tapping the notification opens the Requests view.
- The switch **Notify about new requests** (on by default) turns these off. Not in contacts chats
  notify as ordinary messages and are not announced again.
- Requests that are already there when an account first syncs do not notify.

## Polling

Message requests come with the chat sync and need no polling. The other sources are read on a
timer, every 45 minutes, plus when the app comes to the foreground if the last read is more than 10
minutes old:

- Discord friend requests: read from the connected session's state, with no request to Discord.
- Reddit chat requests: kept from the chat sync, with no extra request.
- GitHub invitations: two conditional `GET`s per account (repository and organization
  invitations); a not-modified answer changes nothing. They stop with the account's rate-limit stop
  (see [github.md](github.md#rate-limits)).

A request that is no longer pending on the network (accepted or declined elsewhere) leaves the view
at the next read.
