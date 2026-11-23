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

- the person timeline, All activity and a merged group's timeline take optional networks, accounts
  and a full-text query, and a page can end before or start at a time, so the views filter and jump
  to a search result in the core
- merged groups (see [views.md](views.md#merged-groups)): get a group with its member conversations
  and members, its interleaved timeline, merge groups, split a conversation off, and list, accept
  and dismiss group suggestions
- email actions (see [email.md](email.md#actions)): one action (delete, archive, move to Inbox,
  read, unread, star, unstar, label, unlabel, move to label, spam) on an email thread or one email
  item, and the labels of an email account

Starting a chat and creating a group are requests the UI sends only after an explicit tap. The core
never starts them on its own.

Every change these actions cause reaches the UI as events, like any other change.

## The `ingest` API

Native platform code that is not part of the Go core (the macOS Swift helper and Android Kotlin
code) delivers its data through `ingest`. An ingested item enters the store along the same native
source path as email, so it is grouped into persons and deduplicated like any other item.
