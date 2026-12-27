# Architecture

`mux` is one Go core, linked as a library into a thin UI on each platform. The core holds every
connection, the local store and all logic. The UI renders what the core returns and forwards user actions. The bundled app hosts and the
opt-in headless host use the same Go Core and versioned JSON contract.

```
┌──────────────── UI (Compose MP: Android / macOS) ────────────────┐
│ hub list · person timeline · channel view · login/merge           │
└───────────────▲──────────────────────────────┬───────────────────┘
        events  │        (JSON over C ABI)      │ calls
┌───────────────┴──────────────────────────────▼───────────────────┐
│ libmost (Go)                                                      │
│  api/        request router, event bus, `ingest` for native srcs  │
│  store/      SQLite: person, identity, conversation, item,        │
│              activity, FTS5 (+ bridgev2's own tables)              │
│  people/     contact grouping: auto-merge on phone/email keys,    │
│              suggestions, manual merge-op log                     │
│  dedup/      activity keys (iCalUID, zoom id+start, meet code)    │
│  localmx/    MatrixConnector+MatrixAPI → store                    │
│  bridgev2 connectors: whatsapp · messenger · telegram · signal ·  │
│                       discord · instagram · linkedin · slack · …  │
│  sources/    gmail · imap · pop3 · gcal · zoom ·                  │
│              github                                               │
└───────────────────────────────────────────────────────────────────┘
 macOS Swift helper → ingest: iMessage, Contacts.framework
 Android Kotlin     → ingest: ContactsContract, SMS read fallback (P3), NotificationListener (P3)
```

## The Go core

- The core is a single Go module that runs in one process with every connector linked in.
- It ships as a c-shared library: `libmost.so` on Android and `libmost.dylib` on macOS.
- The UI talks to it only through the C ABI described in [core-api.md](core-api.md).
- Build tags can drop individual connectors from the binary to reduce its size.
- All bridge connectors in one build share one mautrix-go version. `deps.lock` records the upstream
  monthly baseline and any compatible connector commits picked from a later development branch. A
  bump rebuilds every connector against the shared version, including forks that supply Mux-specific
  behavior.
- A connector with no release that suits the set, such as Discord's bridgev2 port, X's
  mautrix-twitter (whose last release lags its X Chat fixes), Beeper's LINE connector (which has
  no Go module tags) or the community Google Chat connector, is pinned to one
  commit of its branch instead (a branch-commit pin, recorded in `deps.lock` with its branch). It must
  build unmodified against the release set's shared libraries. The bump script keeps that commit, or
  moves it only when given a new one, and rebuilds and tests it with the rest.
- The regular Core dependency test requires a review of the upstream bridge releases at least every
  45 days. Compare the published release tags and branch pins with `out/deps.lock`, including the
  upstream bases of Mux forks. Record the UTC review date in `out/deps.lock` after checking which
  updates the build can adopt. The test reads the date locally and needs no network connection.

### Components

The core consists of these packages:

- `api/` routes requests from the UI, publishes events, and exposes the `ingest` API for native
  sources.
- `store/` owns the SQLite database described in [data-model.md](data-model.md).
- `people/` groups identities into persons, as described in [people.md](people.md).
- `dedup/` clusters items into activities, as described in [dedup.md](dedup.md).
- `localmx/` implements the Matrix side of mautrix bridgev2 on top of the store, as described in
  [chat-networks.md](chat-networks.md).
- The bridgev2 network connectors provide the chat networks.
- `graph/` is Graph (see [graph.md](graph.md)), the optional layer of facts about people. It is
  the only reader and writer of its own database, `graph.db`. It reads the main store, never the
  other way round: no other component imports `graph` or reads `graph.db` to decide anything, and
  the API asks it for Today only when the UI does.
- `sources/` holds the native sources: `gmail` (which also runs Outlook accounts, with `outlook`
  holding Outlook's OAuth sign-in), `imap`, `pop3`, `gcal`, `zoom` and `github` (see
  [github.md](github.md)), and the device sources the platform feeds: `devicecontacts` (the
  phone's address book) and `devicecalendar` (the phone's calendar). `bitchat` is the Bluetooth
  mesh peer (see [bitchat.md](bitchat.md)): the protocol runs in Go, and the platform's radio helper
  only carries its frames. `localsend` is the LocalSend peer on the local network (see
  [localsend.md](localsend.md)): discovery, the HTTPS server and the client all run in Go; the
  platform only holds Android's multicast lock while it runs.
  `kdeconnect` is the KDE Connect device (see [kdeconnect.md](kdeconnect.md)):
  discovery, TLS links, pairing and file transfers all run in Go; the platform only holds a Wi-Fi
  multicast lock while it runs.

### The UI's reads

- The store and every bridge share one SQLite connection pool. After a start, bridges catching up
  fill it with writers waiting for SQLite's single write lock.
- The reads the hub's first screen waits on are the hub list, accounts, profiles, labels and
  prefs. They use their own small read-only pool on the same file instead. In WAL mode these
  readers never wait for a writer, so the hub is answered as soon as the store is open, while
  networks start and catch up (see [views.md](views.md#opening-the-app)).
- Search (hub search and the other search fields, see [views.md](views.md#search)) reads through
  the same read-only pool, people included, so it never waits for a people recomputation, a reply
  bank write or any other writer.
- A chat's thread state (`thread.state`: archived, snooze and labels), conversation details, and
  saved channel history use the same read-only pool. A chat's saved messages stay available while
  the network connectors are writing updates. Tracking chats still gather their original messages
  from the linked sources.
- Recovery of interrupted sends and normalization of legacy WhatsApp placeholders run before the
  chat bridges start. The bridges start serially against the shared pool. The historical Meta card
  refresh follows and updates a stored message only if the content it read is still current.

### Timers and wake-ups

The core keeps every on-device schedule (snoozes, send later, connection keepalives, polls) and has
one timer loop for them. On Android an exact alarm wakes a sleeping phone for that timer (see
[apps.md](apps.md#reminders-and-alarms-android)). Each wake-up costs battery, so only due work sets
the exact alarm:

- **Exact:** work the user expects at its time, or a connection that drops without it. These are
  snoozes, send later, profile summary edges, calendar surfaces and event reminders, Graph's 9:00
  announcement on a day with something to announce, and the connection keepalive while a
  connection needs one (see [chat-networks.md](chat-networks.md#telegram-keepalive)), at the
  interval the wake policy sets. The core's next due time is what it reports as `timers.next`; a
  stretched keepalive may use an inexact alarm (see [battery.md](battery.md#alarms-on-android)).
- **Polls:** periodic reads with no fixed moment: GitHub's inbox, message requests, the contact
  directory's steps, Graph's Telegram polls and the import of Gmail's drafts. They never set the exact alarm. They run when the
  core is awake anyway: while the app is open, at a keepalive pass the wake policy allows, or when
  the device wakes. A poll that came due while the phone slept runs at the next of these.
- A wake-up runs only the work that is due. A keepalive pass checks connections and nothing else,
  so it never kicks a poll early.
- The timer loop sleeps until the next due time; it does not poll. Its clock stops while the
  device sleeps, so the core reads the wall clock again at every device report (`device.state`:
  waking, screen on, unlock, network, Doze exit), when the app shows, and whenever a schedule
  changes, and runs whatever came due meanwhile. Android's exact alarm wakes it on time while the
  phone sleeps, and the Mac reports its wake from sleep. A wait never exceeds 15 minutes, as a
  backstop for a wake that sent no report.
- The core logs the owner of the next exact wake-up at debug level.
- How often the connection keepalive wakes the phone, and whether polls run at keepalive passes, is
  decided by the wake policy (see [battery.md](battery.md)): from 60 s up to a cap of 10 minutes,
  depending on the screen, the last unlock, Do Not Disturb, night, Battery Saver, charging and
  muted networks. Exact schedules are never deferred. Each wake-up is recorded in an in-memory
  history that Settings → Battery & background shows.

## Two ingestion paths into one store

The store is the unification layer. Items reach it along exactly two paths:

1. **Chat networks** come through bridgev2 → `localmx` → store. The upstream mautrix network
   connectors are used unchanged; `localmx` replaces the Matrix homeserver.
2. **Everything else** implements a native `Source` interface that writes into the store directly.
   This covers email, contacts, calendars, Zoom, and platform-native data that the Swift and Kotlin
   helpers push through the `ingest` API.

Email, calendar and meeting data keep their own shapes in the store. They are never converted into
Matrix event shapes.

### The `Source` interface

Every native source implements four operations:

- `connect` opens the source's connection or credentials.
- `sync` fetches new and changed data since the last sync.
- `send` delivers an outgoing item, for sources that can send.
- an event callback reports incoming changes to the core as they happen.

## Headless read-only transport

`mostd` can serve the Core's inbox projection through a private HTTPS application endpoint. It
reads one standalone, current-schema Store snapshot and binds a profile and chat account in that
snapshot to a named test device credential. The listener accepts a literal loopback address.
The bundled Android and Mac hosts keep their local call and event paths. They report the same
application protocol version over their existing `CoreClient` connection.

The shared Android and desktop HTTPS client implements `CoreClient` for the headless read-only
protocol. It uses the platform trust store and verifies the HTTPS server name. It does not run a
background connection. The first transport serves a bounded chat list and a protocol handshake.
The [Core API](core-api.md#application-server-v1) describes the commands, credential file and
wire format.

Use a dedicated test snapshot with fictional data. The snapshot serves reads without starting a
Core worker process. Account moves, fallback authority, provider credentials, push, event delivery
and reconnection remain separate stages.

## Platform helpers

- On macOS, a small Swift helper provides what only native code can reach: iMessage,
  Contacts.framework, the menu bar and the login item. It feeds the core through `ingest`.
- On Android, Kotlin code feeds the core through `ingest` with device contacts (`ContactsContract`)
  and, at P3, the SMS read fallback and the NotificationListener fallback.

## Upstream bridge code

- The mautrix network connectors stay byte-for-byte upstream. `mux` never modifies bridge code.
- Differences between upstream and what `mux` needs are adapted in `localmx`.
- When `mux` imports mautrix-meta as a library, its build adds the replace directive
  `github.com/imroc/req/v3` → `github.com/beeper/req/v3`, because replace directives in dependencies
  do not propagate.

## Repository layout

The deliverable lives under `out/`:

```
out/
  core/       Go module: api/, store/, people/, dedup/, localmx/,
              sources/{gmail,imap,pop3,gcal,zoom,github}/, cmd/mostd
  app/        Compose Multiplatform: shared/, android/, desktop/
  mac/        Swift helper: iMessage ingest, Contacts, menu bar, login item
  deps.lock   the pinned mautrix release set
```

- `cmd/mostd` is a headless host for the core, used on macOS during development and for the Phase 0
  spike.
- Code is never written inside `plan/`.
