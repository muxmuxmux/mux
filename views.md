# Views

Every view is a query over the store. Nothing is stored twice.

## Threads

The hub is a list of **threads**. A thread is the unit the user thinks in: "Nadja", "Fords group
chat", "that email thread", "dentist appointment". Every conversation and every activity resolves to
exactly one thread:

| What | Thread | Example |
|---|---|---|
| A 1:1 chat on any network, a 1:1 email thread, or an event or meeting with exactly one other person | the **person thread** for that person, with all channels merged into one row | "Nadja" (her WhatsApp + Messenger + emails + 1:1 calls and events) |
| A group chat with more than one other participant | a **group thread**, one per group | "Fords Adam Nadja Eve" |
| An email thread with more than one other participant | a **group thread** | "Re: Christmas plans" (Nadja, Marta, you) |
| An event or meeting with more than one other attendee | a **group thread** for that activity | "Team sync" |
| An email thread whose counterpart is not a known person | a **standalone thread** | newsletters, receipts, notifications |
| An event or meeting with no other attendees | a **standalone thread** | "Dentist appointment" |
| A Facebook Marketplace chat on Messenger | a **Marketplace thread**, one per listing chat | "Dan · Central Vacuum Hose" |

- "Other participants" are the participant identities resolved to persons, excluding the user's own
  accounts.
- The thread is computed once per conversation and activity, and stored as `thread_kind` plus
  `thread_person_id` for person threads.
- It is recomputed whenever a conversation's participants change or persons are merged, split or
  regrouped.
- For chats, the room decides: a 1:1 room is a person thread and a group room is a group thread,
  even when only one other member is known yet. A 1:1 room whose other side is not known yet, or is
  the user's own account (saved messages), is a standalone thread.
- The user can merge the same group on several networks into one **merged group** thread (see
  [Merged groups](#merged-groups)).

### Merged groups

Matus has groups with the same people on several networks, such as "Fords Adam Nadja Eve" on both
WhatsApp and Messenger. He merges them into one thread himself; `most` never merges groups on its
own.

- A merged group is one hub row and one timeline that interleaves the items of all its member
  conversations by `ts`. Each bubble carries its source badge and its sender's name.
- Its composer is the same Send button with a channel dropdown as the person view's (see
  [Reply channel](#reply-channel)). It lists the member conversations by network, and defaults to
  the one the user last sent in, otherwise the most recently active one.
- Its **group profile**, opened by tapping the header, lists the member conversations per network,
  each labelled "Linked by you", and the group's members (tapping one opens their contact profile).
  It offers **Edit** (see [Edit screen](#edit-screen)) and **Pin** or **Unpin**.
- Groups are merged and split with **Edit…** on a group row's long-press menu, **Edit** in a group
  profile, or by accepting a group suggestion with one tap.
- Every merge and split is recorded in the merge-op log (see [people.md](people.md#group-merging)).
- Only group chats take part. 1:1 chats, email threads, events and Marketplace threads are never
  merged into a group.
- A merged group's pin belongs to its anchor conversation, the member with the lowest local row ID.
- A member conversation still opens on its own in the channel view, from a source badge.

### Marketplace threads

Messenger delivers Facebook Marketplace chats as group portals under the Marketplace parent (portal
`-12`, thread type Marketplace; see [chat-networks.md](chat-networks.md#facebook-marketplace)). They
are about a listing, not about a person, so they are a thread kind of their own:

- A Marketplace chat is classified as a **Marketplace thread**, never as a group or person thread.
- Its row shows a "Marketplace" label, the listing title and the other party's name. Messenger titles
  these chats "<other party> · <listing title>", which the row splits at the first " · ".
- Marketplace threads never join a person thread and never appear in a person's shared groups or All
  activity. Their participants are kept out of suggestions and the new-conversation contact list
  unless they also take part in some other conversation (see [people.md](people.md)).

## Hub list

The hub list is the first screen.

- It shows one row per thread. Pinned rows come first (see [Pinning](#pinning)); every other row
  is sorted by last activity.
- For events and meetings, the sort key is the start time once it is in the past.
- Upcoming events and meetings for today and the next 24 hours also show in a pinned **Agenda** strip
  at the top of the hub.
- Each row shows the channels it spans as small network glyphs, a preview of its latest item, and an
  unread count.
- A person row shows the person's picture and name; a group or standalone row shows the
  conversation's; a Marketplace row shows the listing as described in
  [Marketplace threads](#marketplace-threads).

### Top bar

- The top bar shows the `most` logo mark and wordmark (or the selected channel, see
  [Channel rail](#channel-rail)), a search action and a "…" overflow menu.
- The overflow menu holds **Merge contacts**, **Suggestions** (with the number of open suggestions,
  see [people.md](people.md)), **Accounts**, **Logs** and **Incognito**. The overflow button shows a
  small dot while suggestions are open.
- **Incognito** toggles the global Incognito setting (see
  [chat-networks.md](chat-networks.md#incognito)), with a check mark while it is on. Under its name
  a short note says what it withholds and what networks still reveal ("No read receipts or typing.
  WhatsApp still marks read when you send."). While it is on, the top bar shows a small "Incognito"
  label.

### Channel rail

Swiping right on the hub, from the left edge or anywhere on the list, opens the **channel rail**: a
narrow panel on the left with one icon per channel.

- The first entry is **Inbox**: everything, no channel filter.
- Then one entry per chat network the user has an account on (WhatsApp, Messenger, Telegram, Google
  Messages), and one per Gmail account, labelled with the account's address. Marketplace chats
  have no entry of their own; they are under Messenger.
- Each entry is the network's glyph (see [Network branding](#network-branding)) with its name under
  it, and a badge with the number of unread threads on that channel.
- Tapping an entry closes the rail and filters the hub to that channel: the network for a chat
  network, the account for a Gmail account. The top bar then shows the channel's glyph and name in
  place of the wordmark.
- Tapping **Inbox** clears the channel filter. Swiping left, tapping outside the rail or Back closes
  it without changing the filter.
- The channel filter combines with the other filters (see [Search and filters](#search-and-filters)).

### Search and filters

- Search and the filters are hidden by default, so the list starts right under the top bar.
- They appear when the user pulls the list down from its top, or taps the search action.
- The search field searches persons and messages (see [Search](#search)). The filters narrow the hub
  by source network, account, Gmail label, unread only, and thread kind (people, groups or
  standalone). Marketplace chats have no filter of their own; they show under Messenger.
- Closing search clears the query and hides the panel again. While a filter is active, a one-line
  summary of it stays visible and reopens the panel.

### Network branding

Network identity is shown quietly:

- Text labels for networks use the normal secondary text colour, never the network's brand colour.
- An avatar's badge is the network's logo as a small vector glyph in a neutral circle, instead of a
  coloured dot. The app draws simple, recognizable glyphs for WhatsApp, Messenger, Telegram, Google
  Messages, LinkedIn and Gmail itself; other networks show a neutral generic glyph.

### Long-press menu

Long-pressing a hub row opens its menu:

- **Pin to top** or **Unpin**, and **Move up** and **Move down** for pinned rows (see
  [Pinning](#pinning)).
- **Edit…** on a person row or a group row opens the [Edit screen](#edit-screen) for that person or
  group. Standalone and Marketplace rows have no Edit action.
- **Mute** or **Unmute** applies to every chat conversation of the thread. **Mark unread** applies
  to the thread's most recent conversation. **Delete chat…** appears only when the thread has one
  conversation, and asks for confirmation first (see
  [chat-networks.md](chat-networks.md#chat-actions)). Rows of email threads have none of these.

### New conversation

A floating action button on the hub opens the **New conversation** screen. It combines search with
starting chats. Nothing is resolved, created or sent until the user explicitly taps the action that
does it.

- A search field at the top searches contacts (persons), groups (group threads) and messages. With
  an empty query, the screen lists the user's contacts by recent activity, then their groups.
- Tapping a group opens its channel view. Tapping a message opens its conversation.
- Tapping a contact shows the networks the contact can be reached on, one row per network with the
  contact's handle there:
  - a network that already has a 1:1 chat with the contact offers **Open**, which opens it;
  - a network where the contact has an identity, the user has a logged-in account, and the connector
    can start chats offers **Start chat**. Tapping it starts the 1:1 through the connector (see
    [chat-networks.md](chat-networks.md#starting-chats-and-groups)) and opens it;
  - a network that cannot start a chat is shown disabled, with a one-line reason, for example "Not
    logged in to Telegram" or "Messenger can't start new chats from most".
- Creating a group starts from a prominent **New group** row, with a group icon, at the top of the
  list. Long-pressing a contact, or tapping the checkbox next to it, also switches straight into
  selection with that contact selected.
  - Selected contacts show as removable chips at the top.
  - **Next** leads to the second step: the network and an optional name.
  - Only networks on which every selected contact has an identity, the user has a logged-in account,
    and the connector can create groups are offered. Each other network is listed disabled with why,
    for example "Sofia isn't on Telegram", "Not logged in to Telegram", "Messenger groups need at
    least 2 other people" or "Telegram groups need a name".
  - Tapping **Create group** creates the group through the connector and opens its channel view.
    Nothing is created before that tap.

### Pinning

The user pins the chats and groups they care about to the top of the hub.

- Any hub row can be pinned or unpinned from its long-press menu: a person thread, a group thread or
  a standalone thread. The person view's and the channel view's headers offer the same pin action;
  in a channel view it pins the thread the conversation belongs to.
- Pinned rows sit above all other rows, in an order the user sets by dragging or by "move up" and
  "move down". A newly pinned row goes to the end of the pinned rows.
- Pinned rows are visibly pinned: each shows a small pin icon, and they sit under a subtle "Pinned"
  section header. When anything is pinned, the other rows follow under a matching "All chats"
  header.
- Unpinned rows keep sorting by last activity.
- A pin belongs to the thread, not to one conversation. A pinned person thread stays pinned when the
  person's identities are merged with another person or split: after a split, the pin stays with
  the identities that were not split off.
- Pins are user-curated state: they are stored by a stable thread key (see
  [data-model.md](data-model.md)) so they can later sync between devices (see [sync.md](sync.md)).
- A network's own pinned or favourite flag on a chat is kept on the conversation, but it does not
  pin the hub row. The first time pins are introduced on a device, the chats the networks marked as
  pinned become the initial hub pins.

## Person view

Clicking a person opens the person view: the person's 1:1 conversation across every network, merged
into one chat.

- It shows every item of the person thread: the person's 1:1 chats on every network, 1:1 emails,
  and 1:1 events and meetings, collapsed by activity and sorted by `ts`.
- It never shows group chats, group email threads or group events. Those are in the contact
  profile's shared groups and in [All activity](#all-activity).

### Header

The header shows the person's picture and name, and a pin action (see [Pinning](#pinning)). Tapping
the name or picture opens the [contact profile](#contact-profile).

### Bubbles

- Every bubble has a source badge: WhatsApp, Messenger, the Gmail account, SMS, calendar or Zoom.
  Tapping it opens that conversation's channel view.
- Emails render as stripped bubbles that expand to the full HTML.

### Reply channel

The composer sends on one of the person's channels. The **Send** button carries a channel dropdown.

- The dropdown shows the chosen channel's network glyph next to Send. Tapping it lists every channel
  the person is reachable on:
  - every 1:1 conversation of the person thread, labelled by network, and by account when the user
    has several accounts on one network;
  - every chat network where the person has an identity, the user has a logged-in account, and the
    connector can start chats, but no 1:1 conversation exists yet. It is labelled
    "<network> · new chat".
- A network that cannot be used is listed disabled with its reason, as in
  [New conversation](#new-conversation).
- The default is the 1:1 channel the user last sent on. When the user never sent to the person, it
  is the most recently active 1:1 channel.
- Sending on a "new chat" channel first starts the 1:1 through the connector (see
  [chat-networks.md](chat-networks.md#starting-chats-and-groups)), then sends the message there.
  The tap on Send is the explicit action; nothing is started earlier.
- After a send, the channel used is the default for the next message.

### Query

The person view is the items of the conversations whose `thread_kind` is `person` and whose
`thread_person_id` is the person.

## Contact profile

The contact profile shows who a person is and what links their identities. It opens by tapping the
name in the person view's header, the name in a 1:1 channel view's header, or a sender's name in a
group chat.

- **Identities per network.** Each identity is one row under its network's heading (glyph and
  network name), with its display name and handle: a phone number, an email address, or the
  network's user name or ID.
  - Identities on one network that share a phone number are one row. A WhatsApp phone number and
    the LID WhatsApp pairs with it are the same account, so they show once.
  - When the person has more than one identity, each row says why it belongs to the person, in plain
    language: "Linked by you" (a manual merge), "Linked automatically (same phone number)",
    "Linked automatically (same email)" or "Linked by a contact card".
- **Actions:** **Edit** opens the [Edit screen](#edit-screen); **Rename**; and **Pin** or **Unpin**
  (see [people.md](people.md) and [Pinning](#pinning)).
- **Shared groups** lists the group threads the person takes part in, most recent first. Tapping one
  opens its channel view.
- **Message** opens the person view.
- **All activity** opens the [All activity](#all-activity) view.

### All activity

All activity is everything the person did or took part in, across 1:1s and groups, in one timeline.

- It lists, oldest at the top and newest at the bottom like a chat:
  - every item of the person thread (their 1:1 chats, emails, events and meetings);
  - every message the person sent in a group chat;
  - group email threads, and group events and meetings, that include the person.
- It leaves out other people's group messages, so a busy group never drowns the person.
- Each group item carries a chip naming where it happened ("in Fords Adam Nadja Eve") with the
  network's glyph. Tapping the chip opens the group's channel view.
- Days are separated by date headers.
- All activity is read-only. Replies go through the person view or the group.

## Edit screen

One **Edit** screen links and unlinks a contact's identities, and likewise a merged group's
conversations. It replaces separate merge and split flows.

- It opens from the contact profile's **Edit**, the group profile's **Edit**, and **Edit…** on a
  hub row's long-press menu.
- At the top, a pinned section **In this contact** (for a group: **In this group**) lists what is
  linked now: the person's identities, one row per account as in the contact profile, or the merged
  group's member conversations. Each is checked; unchecking one splits it off.
- Below, a search field and a list of everything else: other persons (with their identities), or
  other group threads. Checking an item merges it in.
- **Save** first shows a summary of the change, such as "Link 2, unlink 1", and applies it only after
  the user confirms. The change is written to the merge-op log as merges and splits (see
  [people.md](people.md#the-merge-op-log)): one merge of everything checked, then one split of what
  was unchecked. Unlinked identities stay together as a person of their own; each unlinked group
  conversation goes back to being a group of its own.
- Suggestions keep their one-tap **Merge**.

## Channel view

The channel view shows a single conversation (one network chat, one email thread or one event),
exactly like a normal chat app. It opens from a source badge, a group row or a standalone row.

- The header shows the conversation's title and its network as a glyph and plain label.
- In a 1:1 chat, tapping the header opens the other person's [contact profile](#contact-profile).
- In a group chat, every incoming message shows its sender's name. Tapping the name opens that
  sender's contact profile.
- A Marketplace chat's header shows the listing title, the other party's name and a "Marketplace"
  label.
- An email thread's header has a menu with the thread actions of [email.md](email.md#actions):
  archive or move to Inbox, delete, mark read or unread, star or unstar, label, move to label and
  report spam. Each email bubble has the same actions for its one message behind a "⋯" control, and
  shows a star when the message is starred.

### Message bubbles

- A reply shows a quote at the top of its bubble: the quoted message's sender ("You" for the user)
  and the first line of its text, or "Original message not loaded" when it is not on this device.
  Tapping the quote scrolls to the quoted message when it is loaded.
- Reactions show as chips that overlap the bubble's bottom edge, one per emoji with its count when
  more than one person used it, with the emoji large enough to read at a glance. The user's own
  reaction chip is highlighted; tapping a chip adds that reaction, or removes it when it is the
  user's own.
- Images and videos fill the bubble's width edge to edge, with no inner padding and with the
  bubble's rounded corners. A caption, if any, goes below the media.
- In a group, the sender's name sits above the bubble, outside it. Consecutive messages from one
  sender show the name once.
- Swiping the message list to the left reveals each message's sent time on the right, like
  iMessage: the exact time, and a relative time ("5 min ago") where it fits. The list springs back
  on release.
- When a chat opens with unread messages, a divider labelled "New messages" (or "3 unread") marks
  where they start, and the chat scrolls to it. The divider stays where it is while the chat stays
  open, even as the messages are marked read.
- An edited message shows "edited" next to its time. A message deleted for everyone shows "Message
  deleted" in italics instead of its text.
- The user's own messages show their status next to the time: a clock while sending, one tick when
  sent, two ticks when delivered, two highlighted ticks when read, and a red "Not sent" with the
  error when it failed.
- While someone in the chat is typing, "Nadja is typing…" (or "typing…" in a 1:1) shows under the
  newest message, until they stop or the indicator times out.
- While Incognito is on, a small "Incognito: no read receipts or typing" line shows above the
  composer.

### Message actions

Long-pressing a message opens its menu. Each action appears only where the conversation's network
supports it (see [chat-networks.md](chat-networks.md#message-features)); nothing is sent until the
user taps an action.

- A quick-reaction row: 👍 ❤️ 😂 😮 😢 🙏. Tapping one reacts with it, or removes it when it is
  already the user's reaction.
- **Reply** puts a "Replying to <sender>" bar with the quoted text above the composer, with a close
  button. The next message sent is a reply to it.
- **Edit** (own text messages, within the network's time limit) puts the text into the composer
  with an "Editing" bar; sending saves the edit.
- **Delete for everyone** (own messages, within the network's time limit) asks for confirmation,
  then deletes the message on the network.
- **Copy** copies the message text.
- **Forward…** opens a list of recent conversations; tapping one sends a copy of the message there.
- **Delete for me** asks for confirmation, then removes the message from this device only.
- **Info** shows the message's sent time, its status, and the network and account it is on.

### Chat menu

A chat conversation's header "…" menu holds **Mute** or **Unmute**, **Mark unread** and **Delete
chat…**, next to the thread actions. Each says when it stays on this device ("Mute (this device)").
**Delete chat…** asks for confirmation: "Delete this chat on WhatsApp and on this device?", and in a
group, "You will leave the group." After a delete the view closes.

### Typing and read receipts

- Opening a channel view marks the conversation read, which sends a read receipt unless Incognito
  is on.
- Typing in the composer sends "typing" at most every few seconds, and "stopped" after a few
  seconds without typing or when the message is sent, unless Incognito is on.

## Search

Full-text search uses the FTS5 index over item summaries, stripped bodies and person names.
