# Outbound features

Broadcasts and send later on the device are P1; incognito mode and network-native scheduling
are P2. Their tables are listed in [data-model.md](data-model.md).

## Failed chat sends

An open chat on a connected messaging bridge lets the user submit their own text through that
chat's exact account, including when the chat belongs to another profile. The active profile still
scopes discovery, recipient selection, forwarding, broadcasts and assistant actions. The account
and conversation shown in the composer must still match the saved route when Send runs.

A confirmed Send from a chat keeps the submitted message and attachments in its timeline, including
when the selected route is offline. Definite failures show **Failed** on the message after later
sends and restarts. A failure whose delivery cannot be ruled out shows **Unconfirmed**. Input
validation and unsupported or unauthorized destinations stay in the composer.

Picking files only fills the selected chat's composer. Send submits the reviewed files in order
and binds the draft text and reply to that same route. The composer removes accepted items and
keeps definite validation failures for correction. It does not turn an unconfirmed submission into
a retry. Send later continues to schedule text and does not dispatch attached files immediately.

In an existing linked chat, tapping **Send** shows the outgoing text and local attachment
previews in that chat with **Sending** immediately. The reviewed attachments, caption and reply
belong to that submission, so the composer can take a new draft while the device prepares the
previous one. The first durable timeline entry replaces its preview by exact submission identity.
The network's own result still determines the delivery status. A local rejection keeps the
unsent content available for correction. An unconfirmed submission cannot be sent again from
its preview.

Photo and video preparation runs on the device before the attachment enters the chat send queue.
The selected route supplies the limits. Mux keeps the source and gives the queue only the verified
bytes to submit. Retry reuses those bytes. If the route changes while a copy is being prepared,
Mux keeps the remaining items in the composer.

A definite failure offers **Retry** on that message when its original route can be used. Retry
reuses the saved content and destination, checks the original account and submission profile, and
uses the same exact open-chat check for typed text sent across profiles. The attempt can only be
dispatched once while in flight. The same timeline item reflects the
new attempt. An unconfirmed attempt and a failure without saved proof of non-delivery are
ineligible. Portable backup and restore carry no pending dispatch or retry authorization.

## Failed email and GitHub sends

A definite failure with a saved original submission offers **Retry** on the same timeline item.
Core validates the active profile and original account and claims the item before dispatching.
Concurrent requests cannot claim the same attempt. An interrupted attempt with no recorded
outcome becomes **Unconfirmed** after restart. Sync can confirm it using an exact provider
identifier. Unconfirmed sends and failures without an original submission cannot be retried.
The private submission records are excluded from portable backups.

## Broadcasts

A broadcast composes one message once and sends it to a list of persons or groups. These rules are
mandatory; no feature overrides them.

### One person on multiple networks

One explicit Send validates and freezes the exact person, profile, routes, and shared content in
a durable dispatch. A repeated request returns that dispatch. Email carries the optional subject.
A chat may carry the shared text as an attachment caption only when that route accepts it. A
deferred address route opens the exact destination using the chosen account after Send. Calendar,
Phone history and native SMS handoff are outside this flow. The queue checks each original route
individually, so a changed conversation on one network does not block another still-verified
route. If the chosen account disconnects before the first submission and there is no recorded
send attempt, that route waits for the same account. Sent requires provider acknowledgement.
An uncertain attempt is never retried automatically or manually. A definite failure may be
explicitly retried on the original route. Device notifications can offer Retry for a specific
currently retryable route, including when its connector confirms a failure after submission.
The notification action applies to the exact reviewed failure and expires when that route's
failure changes. In delivery details, **Discard** removes that failed route and its failed
local message attempts. Other destinations stay in the summary and keep their status. The
summary disappears when its last failed route is discarded.

Android posts a [failure notification](apps.md#android-notifications) while an exact route remains
available for retry. **Retry** queues only the failed attempt shown in that notification, with
its original account, destination and content.

### Saved Blast groups

- **New broadcast** uses the [unified picker](views.md#new-conversation) for people and existing
  groups. Save its audience and suggested or custom name to create a local Blast. A Blast appears in the hub with the group layout and
  a Blast mark. Its group-style header opens the editable audience. Saving or editing the audience
  leaves the network chats alone. Earlier one-off broadcasts remain in Broadcast history.
  Without a group picture, the Blast avatar is a [member collage](views.md#choose-photo) of
  its current audience: known people on the list and known members of its selected group chats.
  A saved group channel choice limits that part of the collage to the chosen channel. Each
  canonical person appears once. Unavailable members do not add placeholder people.
  **Edit Blast** shows the contact avatar or group picture beside each selected route.
- A send uses one exact route per person. A verified direct chat can receive a Blast before
  its first message. Google Messages can start an individual chat from a reviewed phone number,
  and sending mail accounts can address a new message to a reviewed email address. A selected
  existing group gets one message in one exact group chat. Saving the audience and previewing
  messages leave provider chats untouched. Only the confirmed queue starts a new chat or message.
  Each member can keep a preferred route. Adding a typed phone number creates a local,
  profile-scoped recipient reference. It does not create a provider conversation or modify the
  device address book.
  The same concrete destination appears once in Preview. The review can warn when a person is
  also in a selected group. A missing or ineligible route is named so the user can fix it.
- **Preview** opens a popup showing every destination, route, resolved text and relevant warning.
  Its actions are **Back** and **Send**. Only Send confirms the reviewed send. This queues the
  exact text and destination snapshot once. A changed route or audience requires a new preview.
  A preview can be sent for 15 minutes by the clock, counting time the device slept. After that,
  Send asks for a new preview.
  Retries keep the reviewed text and route. The existing per-network limits and eligibility apply.
- During a send, the status below the Blast bubble shows, for example, **Sending · 3 of 8 sent**.
  Its **Details** action expands the route statuses and actions below the message. Counts survive
  restarts and distinguish pending work from the network acknowledging the send.
  **Delivered** and **Seen** appear per route only with the network's own receipt.
  The aggregate shows how many routes were sent. Failed destinations
  can be explicitly retried or individually discarded from the saved Blast. Discard removes the
  failed route and its failed local message attempts. Other recipients keep their status. An
  uncertain outcome offers the source conversation to check first.
- The composer offers **Greeting**, **Recipient**, and **Network** buttons that insert the
  corresponding fields in the draft. Each button is available when the field can be resolved
  for every selected destination. A group greeting can use “everyone”. A group preview carries
  no person-specific value. The draft shows one read-only example rendered for an actual selected
  destination. **Preview** still displays the complete resolved messages for all destinations.

### Blast replies

- An incoming message remains in its original source conversation. A real quote that points
  exactly to a successful send from a saved Blast also appears in that Blast, even after another
  outbound message.
- An incoming message without a Blast quote appears in the Blast responsible for the most recent
  successful user message preceding it in that exact destination. An ordinary outbound there ends that
  inference, including an own-device message identified on sync. An outbound in another chat
  leaves the destination's window as it was. Missing or ambiguous evidence leaves the message
  in its source. A later sync can reconcile the Blast projection silently.
- The Blast timeline shows the source chat, sender and original message. Received chat messages
  use the group layout with the sender's contact avatar and source network badge. Email keeps its
  email header. **Reply directly** opens the exact DM or group chat and uses the native quote or
  original email reply when supported.
  Otherwise it opens the source composer. A removed source is unavailable. Only Send in that
  composer sends a direct reply.
- Each associated incoming message uses the Blast notification destination and keeps the source
  mute, profile and delivery settings. The usual source alert is the fallback when association is
  uncertain at notification time. Reconciliation gives no second alert. Viewing a Blast marks its
  local timeline seen without reading unrelated messages or sending a source read receipt.

### Earlier one-off broadcasts

- **Broadcasts**, in Settings → Messaging, keeps one-off sends in **History** with their progress.
  **New broadcast** starts a saved Blast there or in [New conversation](views.md#new-conversation).
- The recipients are persons picked by search, the threads of one or more user labels (see
  [views.md](views.md#labels)), or both. A person or group in several picks is one recipient.
- Each person gets an individual 1:1 message on one of their existing 1:1 conversations: by
  default the one the user last sent on, else the most recently active one. The user can change it
  per recipient, among that person's existing 1:1 chats and 1:1 email threads (see
  [views.md](views.md#reply-channel)). A broadcast never creates a group and never starts a new 1:1: a
  "new chat" channel is not offered to a broadcast.
- A group chat from a label gets the message in that group, on the member conversation chosen like
  a merged group's reply channel. Group email threads, Marketplace chats, standalone threads and the
  user's own person are never recipients.
- Email recipients get individual emails, never one email with every recipient in To or BCC.
- The body supports `{first_name}`: the first word of the person's name, or "everyone" in a group.

### Review and confirm

Nothing is sent until the user confirms the review.

- **Review** lists every recipient with the channel the message goes on (network glyph, network and
  account) and the resolved text.
- Recipients that cannot be sent to are listed apart with the reason and are not sent to:
  no existing 1:1 conversation, a conversation with no messages yet, or a kind that is never a
  recipient.
- The review shows the warnings (see [Ban safety](#ban-safety)) and how long the throttled sends
  will take.
- **Send to N** asks once more ("Send N messages? This cannot be undone"). Only that confirmation
  creates the broadcast. The core checks every recipient again and refuses the broadcast if any is not
  allowed.

### Sending, status and retry

- The core sends each message through the same path as Send, one recipient at a time per network,
  in the review's order. Each sending account keeps that order for its own recipients, so a
  recipient waiting for a disconnected account does not hold back recipients of another account
  on the same network. The network's throttle and hourly cap still apply across its accounts.
- Just before a reviewed route is handed to the network, the core checks it again. A route that
  no longer passes that check fails with "the reviewed route is no longer available". A check that
  cannot finish for a local reason, such as a busy or failing database, keeps the recipient pending
  and checks again later with a growing delay of up to 10 minutes. Meanwhile the Blast and message
  status shows **Waiting** with a short reason, for example "Waiting: the app's storage is busy" or
  "Waiting: checking the route", never a raw database error. An earlier one-off recipient whose
  check cannot finish stays queued and is checked again with the same growing delay.
- After 8 such checks, or 30 minutes after the first one, whichever comes first, the recipient
  **Needs attention**. It is not failed and nothing was sent. **Retry** starts the checks again from
  the beginning, and **Cancel** stops only that recipient. The check count and the time of the
  first failed check survive an app restart. Saved Blasts, contact multi-send and Calendar chat
  notices all offer these actions. Once anything has been handed to the network, an error or
  uncertain outcome is never retried automatically.
- The broadcast's screen lists every recipient with its status: queued, sending, sent or failed with the
  error, and delivered or read where the network reports it.
- **Retry failed** puts only the failed recipients back in the queue; sent ones are never sent
  again. **Stop** cancels every recipient still queued.
- The queue is stored in `blast_recipient`, so it survives restarts and works offline: a recipient
  whose account is not connected waits, and is sent once the account is back.
- A send that was in progress when the core stopped is never repeated on its own. It is marked
  failed ("interrupted; check the chat before retrying"), so a restart cannot send a duplicate.
- A contact multi-send route on a network with no chat yet starts the one-to-one chat on the exact
  account and identity the user selected, then sends in it, under the same throttle and Meta cap.
  The identity must still belong to the person and be known to that account directly, not from a
  live search or lookup. The chat is never started on another account or with another identity. A
  start that fails or whose outcome is unclear is reported like an uncertain send and is never
  retried automatically.

### Ban safety

Ban safety is mandatory, because Meta's WhatsApp and Messenger detect bulk sends:

- Sends are throttled per network: after each send, the next one on that network waits a random
  20 to 60 seconds.
- A hard cap limits broadcast sends per network per hour: 30 on Meta networks (WhatsApp, Messenger,
  Instagram) and 60 on every other network. Sends over the cap wait for the next hour.
- A warning appears when a broadcast has more than 20 recipients on Meta networks.
- Saved Blasts may use an exact verified chat or a reviewed phone or email route on a supported
  account. Existing one-off broadcast history keeps its original recipient behavior.
- A broadcast never sends on Discord, which treats bulk messages from a user account as self-bot use
  (see [safety.md](safety.md)). The default channel of a recipient is then another network's, and
  a recipient reachable only on Discord is shown as not eligible: "Discord chats never get broadcasts".
- A broadcast never sends on X either, whose automation rules forbid bulk or automated DMs (see
  [safety.md](safety.md)). A recipient reachable only on X is shown as not eligible: "X chats never
  get broadcasts".
- A broadcast never sends on IRC, where repeated text in queries looks like spam and gets the user
  banned from the network (see [irc.md](irc.md#safety)): "IRC chats never get broadcasts".
- A broadcast never sends on LINE, whose terms forbid operating the service with bots or other
  technical means (see [safety.md](safety.md)). A recipient reachable only on LINE is shown as not
  eligible: "LINE chats never get broadcasts".
- A broadcast never sends on Google Chat, whose session is the user's whole Google account: bulk
  sends from an unofficial client could get the account locked (see [safety.md](safety.md)). A
  recipient reachable only on Google Chat is shown as not eligible: "Google Chat chats never get
  broadcasts".
- A broadcast never sends on the nearby exchanges: Bitchat (see [bitchat.md](bitchat.md)),
  LocalSend (see [localsend.md](localsend.md)), KDE Connect (see [kdeconnect.md](kdeconnect.md))
  and Bonjour chat (see [xmpp.md](xmpp.md#bonjour-chat)). A broadcast is a throttled queue that
  sends over minutes or hours, and these reach only devices in Bluetooth range or on the same Wi-Fi
  at the moment of sending, so a queued send would fail or go to whoever is nearby later. A
  recipient reachable only there is shown as not eligible: "Bitchat chats never get broadcasts",
  and the same for LocalSend, KDE Connect and Bonjour.

## Sends by the mux assistant on its own

On 2026-12-02 the user explicitly authorized the mux assistant to send without a tap when it runs
on its own, in a scheduled follow-up or a reply rule. The full contract is in
[mux-ai.md](mux-ai.md#sending-from-background-turns) and [safety.md](safety.md#rules). In short:

- It sends only on SMS/RCS through Google Messages, Signal, Telegram, WhatsApp, Messenger and
  email, and never into a chat in Incognito. Discord, X, Instagram, LINE, Google Chat, LinkedIn,
  Slack, Reddit and every other network always need the user's tap.
- A reply rule sends only when the user's own words asked it to reply or send, shows
  **Sends automatically** with a switch to turn it off, and sends only into the chat whose message
  started the run.
- At most one send to a chat in 10 minutes and 20 in a rolling day in all, and on WhatsApp and
  Messenger each, sends at least 2 minutes apart and at most 10 a day. An uncertain send is never
  retried.
- Each send is logged in the mux chat with a notification, and offers **Delete for everyone** where
  the network supports it. A background turn never deletes by itself.

These sends go through the same send path as the composer, so failed and unconfirmed sends show as
in [Failed chat sends](#failed-chat-sends).

## Incognito mode

The [Incognito receipt policy](chat-networks.md#incognito) keeps local unread state and provider
receipts separate. A successful post through Mux releases the earlier receipt in that same
conversation and account. Pending, failed and cancelled posts do not release receipts.

## Send later

Send later schedules one message in one conversation for a time the user picks.

### Send later on the device (P1)

- The composer's Send menu has a **Send later…** entry. It starts at the next 9:00 (today before
  8:00, otherwise tomorrow), never a time in the past, and offers presets (In 1 hour, This evening,
  Tomorrow 9:00, Monday 9:00) and a custom date and time; a time in the past is refused (see
  [views.md](views.md#composer)). Send then schedules the composer's text on the composer's
  channel, and the composer clears.
- For a new scheduled message, **Randomize up to 5 minutes after this time** starts off. Turn it
  on to choose a time uniformly between the selected time and five minutes after it when
  scheduling is confirmed. The queue saves that chosen time, and retries and restarts keep it.
  **Edit** and **Change time** use the exact pending or newly chosen time.
- Send later combines with the composer's translate mode: what is scheduled is the translation the
  preview shows, not the original. The scheduled message is sent as the translated text; it
  remembers that it was translated, and keeps the original only for that mark.
- After scheduling, a snackbar confirms the time ("Scheduled for Tomorrow 9:00") with **Undo**,
  which cancels it.
- Each pending message shows in its chat as a pending bubble, in the channel, person and merged
  group views, with **Send now**, **Edit**, **Change time** and **Cancel** (see
  [views.md](views.md#pending-scheduled-messages)), and the hub row of its thread carries a clock
  mark. The UI lists one chat's pending messages with `scheduled.list` given its conversations, and
  follows the `scheduled.changed` event, which names the conversations whose queue changed: on
  scheduling, editing, cancelling, and when a message is claimed, sent or fails.
- Only what the user explicitly scheduled is ever sent; nothing is scheduled automatically.
- The core keeps the queue in `scheduled_send` (see [data-model.md](data-model.md)) and sends each
  message at its due time through the same path as Send.
- On Android, the core's one wake-up timer covers send later as well as reminders (see
  [apps.md](apps.md#reminders-and-alarms-android)): its next due time is the earliest of both, the app sets one exact alarm with
  `AlarmManager.setExactAndAllowWhileIdle` for it, and the alarm wakes the foreground service and
  the core even in Doze, which then sends what is due.
- On macOS, a timer in the login-item helper fires the send.
- Whenever the core starts, it sends everything that is due. A message sent more than two minutes
  after its time is marked **sent late**.
- A message that cannot be sent (for example while its network is still connecting) is tried again
  every minute for an hour after its time, then marked **failed** with the error. Messages waiting
  to be tried again go together, once a minute, and one more that fails never puts that off. A
  failed message is sent again only when the user taps **Send now**.
- A message that was being sent when `mux` stopped is marked failed, not sent again, because it may
  already have gone out; the user checks the conversation and decides.
- In a conversation, **Send later…** is in the Send menu of the person and merged-group composers,
  and is a **Later** button beside Send in the channel view.
- **Send later** in the hub's channel rail shows scheduled outgoing messages inline, scoped to
  the active profile. The hub overflow’s **Scheduled** shortcut and Settings → Messaging →
  **Send later** both select that list. Rows use the Inbox conversation layout with the scheduled
  message preview and its status. Tapping a pending, sending or failed row opens its exact
  conversation and the scheduled message panel. The panel offers edit, reschedule, send now and
  cancel while pending, and **Retry** after failure. A sent row opens the exact sent message
  in its conversation, using the stored item ID. Cancelled rows open their conversation.
  Sent, failed and cancelled messages stay listed for a week.
- When a scheduled nearby send creates a failed conversation row, the Scheduled list links to that
  attempt. Retry uses the same row and exact route. An unconfirmed delivery cannot be retried from
  the Scheduled list.
- Scheduled email is sent with plain SMTP at the due time, because Gmail's native schedule-send is
  not available over IMAP and SMTP.

### Network-native scheduling (P2)

Where the network supports scheduling natively, `mux` will use it, so the send happens even when
the device is off. Telegram schedules messages server-side; whether bridgev2 exposes it is
**[unverified]** and is checked per connector.
