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

- "Other participants" are the participant identities resolved to persons, excluding the user's own
  accounts.
- The thread is computed once per conversation and activity, and stored as `thread_kind` plus
  `thread_person_id` for person threads.
- It is recomputed whenever a conversation's participants change or persons are merged, split or
  regrouped.
- For chats, the room decides: a 1:1 room is a person thread and a group room is a group thread,
  even when only one other member is known yet. A 1:1 room whose other side is not known yet, or is
  the user's own account (saved messages), is a standalone thread.
- Merging the same group across networks into one thread is P2 (see [roadmap.md](roadmap.md)).

## Hub list

The hub list is the first screen.

- It shows one row per thread. Pinned rows come first (see [Pinning](#pinning)); every other row
  is sorted by last activity.
- For events and meetings, the sort key is the start time once it is in the past.
- Upcoming events and meetings for today and the next 24 hours also show in a pinned **Agenda** strip
  at the top of the hub.
- Each row shows the icons of the channels it spans, a preview of its latest item, and an unread
  count.
- The hub can be filtered by source network, account, Gmail label, unread only, and thread kind
  (people, groups or standalone).
- A person row shows the person's picture and name; a group or standalone row shows the
  conversation's.
- The hub links to the **Merge contacts** and **Suggestions** screens (see [people.md](people.md)),
  and shows how many suggestions are open.

### Pinning

The user pins the chats and groups they care about to the top of the hub.

- Any hub row can be pinned or unpinned from its long-press menu: a person thread, a group thread or
  a standalone thread. The person view's and the channel view's headers offer the same pin action;
  in a channel view it pins the thread the conversation belongs to.
- Pinned rows sit above all other rows, in an order the user sets by dragging or by "move up" and
  "move down". A newly pinned row goes to the end of the pinned rows.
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

Clicking a person opens the person view. It shows every item involving any of the person's
identities, collapsed by activity and sorted by `ts`.

- It always includes the person's 1:1 chats on every network, 1:1 emails, and 1:1 events and
  meetings.
- When the groups toggle is on, it also includes the group chats the person is in, group email
  threads that include them, and group events and meetings they attend.

### The groups toggle

A segmented control at the top of the person view switches between **1:1 only** and
**include groups**.

- **1:1 only** hides every group chat, group email thread and group event. What remains is exactly
  the items of the person thread.
- **Include groups** is the default. Group items appear interleaved in time, each labelled with its
  group name ("in Fords Adam Nadja Eve").
- Tapping a group item opens that group's channel view.
- The choice is remembered per person.

### Header

The header shows the person's picture and name and lists their identities. It offers rename, split,
"add contacts" (the Merge contacts screen with this person preselected) and pin, as described in
[people.md](people.md) and [Pinning](#pinning).

### Group rows

So that busy groups do not drown the person's timeline, each group appears as a single row,
"N new in Fords group", that expands inline.

- The row sits in the timeline at the group's latest activity, and N is the group's unread count.
- Expanding it shows the group's latest messages inline; tapping the row's title opens the group's
  channel view.

### Bubbles and reply

- Every bubble has a source badge: WhatsApp, Messenger, the Gmail account, SMS, calendar or Zoom.
- Emails render as stripped bubbles that expand to the full HTML.
- Reply defaults to the channel last used 1:1 with this person. The user can switch the channel
  before sending.

### Query

The person view is `items JOIN item_identity ON identity_id IN (the person's identities)`, filtered
to `thread_kind = 'person'` when the toggle is set to 1:1 only.

## Channel view

The channel view shows a single conversation (one network chat, one email thread or one event),
exactly like a normal chat app. It opens from a source badge, a group row or a standalone row.

## Search

Full-text search uses the FTS5 index over item summaries, stripped bodies and person names.
