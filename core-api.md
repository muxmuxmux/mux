# Core API

The UI is a thin client over the Go core. They exchange JSON messages through a tiny C ABI, the same
on Android and macOS.

## C ABI

The core library exports exactly four functions:

- `most_init(config_json)` starts the core with its configuration.
- `most_call(request_json) → response_json` performs one request and returns its response.
- `most_set_event_callback(fn)` registers the function that receives events from the core.
- `most_shutdown()` stops the core and closes every connection.

Android binds these functions through JNI. Compose Desktop on macOS binds them through JNA.

## Requests and events

- The API is schema-first: requests, responses and events are typed JSON defined by one schema.
- The Kotlin types the UI uses are generated from that schema.
- The core pushes changes to the UI as an event stream through the registered callback, so the UI
  never polls.

### Required queries

The API answers at least these queries:

- the hub list (see [views.md](views.md))
- a person timeline
- a channel view of one conversation
- full-text search over items and person names

It also offers the actions the hub, person view and merge screens need:

- merge management (see [people.md](people.md)): search persons and identities, get a person, list
  suggestions, accept a suggestion (optionally with an edited member set), dismiss a suggestion,
  merge, split and rename
- hub pins (see [views.md](views.md#pinning)): pin, unpin and reorder
- the contact profile (see [views.md](views.md#contact-profile)): the person of an identity, the
  person's shared groups, and the person's All activity timeline
- reply channels: a person's 1:1 channels plus the networks a 1:1 can be started on, each with
  whether it can be used and why not
- new conversations (see [views.md](views.md#new-conversation)): the start-chat and group-creation
  capabilities of each network, starting a 1:1 with an identity, and creating a group from
  identities on one network

- merged groups (see [views.md](views.md#merged-groups)): get a group with its member conversations
  and members, its interleaved timeline, merge groups, split a conversation off, and list, accept
  and dismiss group suggestions
- email actions (see [email.md](email.md#actions)): one action (delete, archive, move to Inbox,
  read, unread, star, unstar, label, unlabel, move to label, spam) on an email thread or one email
  item, and the labels of an email account

Starting a chat and creating a group are requests the UI sends only after an explicit tap. The core
never starts them on its own.

Message actions (see [chat-networks.md](chat-networks.md#message-features)):

- the features of a conversation: whether it supports reply, reactions (and how many per person),
  edit and delete for everyone (with their maximum age), read receipts and typing;
- send a text message, optionally as a reply to one of the conversation's items;
- react to an item, and remove the user's own reaction;
- edit the user's own message;
- delete the user's own message for everyone;
- mark a conversation read (the read receipt goes out unless Incognito is on);
- typing started and stopped (dropped while Incognito is on);
- get and set Incognito (see [chat-networks.md](chat-networks.md#incognito));
- delete one message for me (this device only), and forward one message to another conversation;
- mute or unmute a conversation, mark it unread, and delete it (see
  [chat-networks.md](chat-networks.md#chat-actions)); the features also say which of these reach
  the network.

Each of these is sent only after an explicit user action: a tap, or typing in the composer. A
request the network rejects answers with the network's error.

Events the UI receives for messages include typing: the conversation, the sender's name, whether
they are typing, and how long the indicator lasts. A change of Incognito arrives as a settings
event.

Every change these actions cause reaches the UI as events, like any other change.

## The `ingest` API

Native platform code that is not part of the Go core (the macOS Swift helper and Android Kotlin
code) delivers its data through `ingest`. An ingested item enters the store along the same native
source path as email, so it is grouped into persons and deduplicated like any other item.
