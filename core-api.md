# Core API

The UI is a thin client over the Go core. They exchange JSON messages through a tiny C ABI, the same
on Android and macOS.

## C ABI

The core library exports these functions:

- `most_init(config_json)` starts the core with its configuration.
- `most_call(request_json) → response_json` performs one request and returns its response.
- `most_set_event_callback(fn)` registers the function that receives events from the core.
- `most_set_archive_cookies_callback(fn)` registers the Android host’s destination-scoped
  Instagram archive cookie lookup before Core starts. Core supplies a verified download URL and
  profile digest. The callback returns an owned UTF-8 header for that URL, an allocated empty
  string for an empty jar scope, or null if the verified session is unavailable. Core frees
  any returned buffer. The callback may be called on a Core thread.
- `most_shutdown()` stops the core and closes every connection.
- Unified Storage uses `unified.write`, `unified.verify` and `unified.prepare` through
  `most_backup_call`. The write request takes the private `parent`, document `fd`, an explicit
  `encrypted` boolean and optional `code`. Verify and prepare take `parent`, `fd` and optional
  `code`. Prepare requires the preceding verify receipt's `bytes`, `digest`, and manifest
  `encrypted` value to bind the selection to the previewed document. It also takes `selection` with optional `categories` and `networks` lists.
  Omitted lists select all, while an empty list selects no values of that dimension. Local
  rows are governed by category only. The result includes `manifest` with `version`,
  `createdAt`, `encrypted`, and `coverage` entries with `category`, `network`, `rows`, and
  optional `carriedRows`. The carried count is included in `rows`.
  Write returns `recoveryCode` for encrypted exports. Both write and verify return `bytes`
  and `digest`, which the host compares after reopening the document. Prepare returns a token
  and the `selectedRows`, `materializedRows`, and `recoveryOnlyRows` totals. When a live
  projection omits a portable field, the original counts toward `recoveryOnlyRows`. Identity
  lookup metadata is outside all three row totals.
  On Mac, `unified.stage` verifies an input and retains the verified, private snapshot.
  It takes the same source fields as verify and returns its receipt with a `stageToken`.
  With progress enabled, a manifest event can report provisional counts as reading continues.
  The final result confirms them after the payload and coverage have passed validation.
  `unified.prepare_staged` takes the stage token, exact receipt, and selection.
  It uses the staged data for preparation without reopening the source archive.
  Closing the review clears the private snapshot.
  `unified.activate` and `unified.discard` take `parent` and `token`. Activation requires a
  fresh destination and no running Core. `unified.cleanup` takes `parent` and an optional token
  to retain while removing expired stages and interrupted scratch.
  The Mac host's authenticated socket accepts `desktop.archive.preview` and `desktop.archive.apply`
  for a private review session, receipt and checked contacts/history selection. The live helper
  resolves the session and binds it to the named active profile for both calls, then reads the
  retained checked projection, without opening the source file again. Apply appends archive-owned
  records in one transaction. The normal Core JSON router exposes only read-only archive methods.
- `most_backup_call(request_json)` serves the Android host's portable backup flow. The host
  supplies a document descriptor for writing, reopening for verification, or staging an import.
  Legacy Photos staging and all activation run before Core starts. Activation requires a fresh
  destination.
  History documents use a separate read-only session. The host can page through verified
  summaries and save a referenced attachment to a user-selected descriptor. Closing the
  session removes the private stage.

Android binds these functions through JNI. The macOS Swift host calls the C ABI in its own
process. Compose Desktop uses a private local JSON transport to the host for requests and
events.

## Application server v1

The bundled Core accepts `server.info` with no parameters. It returns `protocol_version: 1`,
`core_version` and `capabilities`. The headless host also returns its authenticated `device_id`. Existing `core.info` and local event callbacks are unchanged.

`mostd` can opt into the read-only application server. Use a dedicated, pre-provisioned test data
directory containing a standalone `most.db` snapshot of the current schema with a chat account
and a stored profile. A SQLite backup or `VACUUM INTO` can produce this snapshot. Keep it fixed
while serving. The host rejects journal sidecars and opens the snapshot in query-only, immutable
mode. Core workers and provider sessions stay off. Supply the exact profile and account IDs, a
device label, a server certificate and key trusted by the test client, and a private regular
file containing a 32-byte random credential encoded as unpadded base64url. Use permissions `0600`
for the credential file. The explicitly supplied `-app-listen` address must be a literal loopback
IP and port. If the rest of the settings are missing or invalid, startup fails. Without that flag
`mostd` uses its usual local development console.

```sh
mostd -data ./synthetic-store -app-listen 127.0.0.1:8443 \
  -app-cert ./test-cert.pem -app-key ./test-key.pem -app-token-file ./test-token \
  -app-device fixture-device -app-profile global -app-account fixture-chat
```

The shared `HttpsCoreClient` allows only a literal loopback HTTPS origin for this test transport.
Construct it with that origin and the device credential. Call `server.info` through `CoreClient`
to read capabilities, then `server.inbox` with an optional `limit` from 1 to 50, default 20. The
result is an array of chat previews, newest activity first, with `id`, `kind`, `title`,
`last_activity_ts` and `unread_count`. The server checks the exact account and profile and
filters chats in one read transaction. The caller supplies no account, profile, tenant, device,
provider action or local path in the request. Message bodies and attachments are outside this
first slice. The test transport has no event subscription or background polling.

Wire requests are HTTPS `POST /api/v1` with `Authorization: Bearer <device-credential>` and
`Content-Type: application/json`. The body uses the bundled `method` and `params` JSON shape.
Successful responses use `ok: true` and `result`. Errors carry `ok: false`, `error` and
`error_code`. A fixed method list admits only `server.info` and `server.inbox`. The server
accepts at most 8 KiB of request data, allows no redirects or browser-origin calls, and returns
read responses with `Cache-Control: no-store`.

## Hub chat pages

`hub.threads_page` takes the filters used by `hub.threads`, a bounded `limit`,
and optionally a `cursor` returned by the previous page. It returns `threads`
and a `next_cursor` when more rows remain. The cursor is bound to the same
profile and filters. The live sort keeps pinned rows first where applicable,
then active and muted sections, with a stable boundary across equal timestamps.
For Avatar strip layouts, `pins_in_strip_only` keeps pins out of the paged rows, and
`pins_in_activity_order` includes them in the normal active and muted sections. Either mode
returns all eligible `pins` in saved order on the first page, independent of the page boundary.
The two modes are mutually exclusive, and each cursor is bound to its mode. Pinned rows use the
ordinary pins-first ordering without either flag.
The existing `hub.threads` response stays available for other callers.
Both methods attribute nonzero unread counts and unread mentions to visible member chats in the
optional `unread_conversations` map, keyed by conversation ID. The existing row totals remain
available. The map follows the same profile, network and account filters as those totals.

## Requests and events

- The API is schema-first: requests, responses and events are typed JSON defined by one schema.
- The Kotlin types the UI uses are generated from that schema.
- The core pushes changes to the UI as an event stream through the registered callback, so the UI
  never polls.

An incoming `item.added` event that can post immediately may include up to four
`conversation.avatar_members` when an in-profile group, email thread or GitHub thread has at
least two participants. The entries carry `person_id`, `name` and optional `avatar`. The
conversation's chosen or native photo takes precedence. Member selection uses the exact
notified conversation in the owning profile. The message's own `sender_avatar` is independent.

For the native Mac host, an eligible `item.added` can carry a short-lived `desktop_preview`
permit. The host removes it from ordinary subscription events. The authorized app window
can use it once to ask Core for a bounded title and body for the exact item immediately before
native submission. Core checks the active and delivering profile, chat privacy, and current
item again. Missing, expired or mismatched permits leave the alert generic. Authorization
and Show Previews remain in macOS.

On Android, `notifications.connection_status` returns provider IDs and counts for reported
connection states from the local Store. It carries no account identifiers, error text or settings
payload. Before Core is ready, or while Incognito is active, it returns only a presentation state.
The foreground notification checks this local snapshot when its existing state events change.

An eligible incoming reaction emits `item.added` with item kind `reaction_activity`. The
notification uses its summary and exact conversation ID. The target remains the timeline item
and receives the usual `item.changed` update for its reaction chip.

A ringing call's `item.added` carries `call` (state, type, caller, `account_id`,
`account_label` and `alert`, see [chat-networks.md](chat-networks.md#incoming-calls-p1)). When the
call is answered elsewhere or ends before its record arrives, the core emits `call.stopped` with
`conversation_id`, `account_id` and `state` (`answered` or `ended`), and the apps withdraw the
alert. `calls.settings` and `calls.set_settings` (`alerts`) read and set the global incoming-call
switch; `account.set_prefs` takes `call_alerts` for one account.

`accounts.list` includes `can_use_stories` and `prefs.stories_enabled`. `account.set_prefs` accepts
`stories_enabled` for the exact supported `account_id`. Missing preferences mean off. A change
publishes the account and story refresh events. Story reads and actions require that the owning
account has opted in, within the existing Graph, source and profile scope.

`accounts.list` includes `can_logout` for a supported account and `logged_out_locally` for a
retained account the user has signed out of. `account.logout` takes the exact `account_id`,
clears the device's connector sign-in, and emits `account.changed`. A successful response leaves
the same account in `LOGGED_OUT` with its history. For a retained Instagram account,
the normal Instagram Browser sign-in reactivates the account when its authenticated IDs match the
retained identity and login. The logout action is available once the Instagram connector has stopped
and has no usable primary session.

### Phone tool bridge

The [phone tools](phone-tools.md) use the existing call and event paths. They add no C ABI function.

- **`phone.approval`** asks the host to show the approval card for one broker proposal. It
  carries:
  - `proposal_id`, `session_id`, `tool`, `title` and the exact `args`;
  - the broker review's `summary` and `detail`, which name the destination provider and model for
    a value tool;
  - `result_class` and `expires_at`.

  **`phone.approval.closed`** removes the card.
- **`phone.request`** asks the host to run one tool. It carries `request_id`, `session_id`, `tool`,
  `args`, `deadline_ms` and `result_class`. A value tool's request also carries `egress`
  (`provider`, `model`, `on_device`), which the host shows when it asks the user to send the
  value.

  **`phone.cancel`** with a `request_id` and a reason tells the host to stop that request and
  release what it holds.
- The host answers through calls that only the app's own native code makes. None of them is a
  tool:
  - `phonetools.host.complete` takes `request_id`, `outcome` and an optional `result`;
  - `phonetools.host.state` takes `visible` and `unlocked`;
  - `phonetools.host.capabilities` takes the tool names this host supports;
  - `phonetools.approval.decide` takes `proposal_id` and `approve`, and approves or declines the
    proposal in the broker.
- The Core ignores a completion for an unknown, finished or expired request.

### Settings exchange

`settings.exchange.export` returns `file_name` and `contents`, both empty when there are
no local settings edits to publish. The host writes the UTF-8 contents to a complete file
named `mux-settings-v1-<sha256>.json` in the selected Export folder, then reopens it to
check the written bytes. It can reuse an existing file with the same name and bytes.

`settings.exchange.import` takes `file_name` and `contents` from the selected Import
folder. Core checks the filename digest, version, bounded size and permitted preferences
before a transaction applies the changes. The result contains `status` (`applied`,
`unchanged` or `own_device`) and the number of settings `changed`. Changed preferences
emit `prefs.changed` with `origin: "settings_exchange"` after commit. The host manages folder permissions, reads and writes.

### Mux archive transfer

The Android and Mac hosts stage a private copy of the picked document and call
`archive.current.preview` with its `path`, the active `profile_id`, optional `encryption_key`,
and `selection.categories` (`contacts`, `history`, `graph`). The response binds an opaque
`token` to the exact `sha256`, destination profile and selection and reports category counts
and unsupported records. The Graph category feeds both Graph and Map. Scheduled import can use
its protected stored key and skips verified self-origin exports.

`archive.current.apply` requires the exact token, digest, destination and selection.
It reports added and skipped counts and emits `archive.current.changed` after commit.
`archive.current.discard` releases abandoned review staging. Imported-only conversations and items
carry `archive_read_only` in their normal reads. Imported account placeholders carry
`imported_placeholder` and have no delivery route or authentication state.

`archive.current.export` writes to an absent private `path` using the device's current export
key and returns byte count and SHA-256. The host publishes the file and reopens it.
`archive.current.verify_export` checks a staged read-back by path against that exact receipt.
`archive.key.status`, `archive.key.reveal` and `archive.key.rotate` manage the export key.
Only explicit reveal returns the key.

`logins.checklist` lists the accounts this device was told it still needs to link or sign in to, each
`pending` or `done`. `logins.checklist_dismiss` removes one row. No method exports or imports
sign-ins.

### mux assistant ChatGPT sign-in

These methods drive [Sign in with ChatGPT](mux-ai.md#chatgpt-sign-in) for a mux assistant provider account.
Every method takes `account_id`, the mux assistant account the sign-in belongs to. It is at most 64
letters, digits, `.`, `_`, `:` or `-`.

- `muxai.chatgpt.begin` binds the loopback listener and returns `authorize_url` and
  `redirect_uri`. The host opens `authorize_url` in a Custom Tab on Android or the default browser
  on the Mac, never in a WebView. A new `begin` for the same account cancels an unfinished
  attempt.
- `muxai.chatgpt.wait` blocks until the attempt ends. It returns `outcome`, which is one of:
  - `signed_in`, with `email` and `plan`;
  - `cancelled`;
  - `timeout`;
  - `denied` or `failed`, with the provider's `code` and `message` when it gave them.
- `muxai.chatgpt.cancel` ends the running attempt. Its `wait` returns `cancelled`.
- `muxai.chatgpt.status` returns `signed_in`, `needs_sign_in`, `email`, `plan` and `pending`. It
  makes no network call.
- `muxai.chatgpt.sign_out` revokes the sign-in at OpenAI and deletes it from the device. It returns
  `revoked`, which is false when OpenAI did not confirm the revocation. The local delete happens
  either way.

The `account_id` is the provider ID `muxai.new_chatgpt` mints. After a successful `wait`, Core adds
or re-readies that mux assistant provider, labelled with the email and plan. `muxai.remove` of a ChatGPT
provider signs it out first.
A `begin` that cannot bind a loopback port fails with "Another app is using the sign-in port. Close
it and try again." Every change to an account's sign-in emits `muxai.chatgpt.changed` with
`account_id`. No response or event carries a token.

### mux assistant

These methods serve the [mux assistant](mux-ai.md) conversation, its provider accounts and its rules.
Sending in the mux assistant conversation uses the ordinary `channel.send`: Core stores the text as the
user's instruction and starts a turn. `channel.send_media` (kinds `image` and `file`, with an
optional `caption`) and `channel.send_location` (`lat`, `lng`, `name` and an optional `accuracy_m`)
store an attachment as quoted data; a non-empty caption is then stored as the instruction and
starts a turn (see [Attachments](mux-ai.md#attachments)). Both refuse while a turn runs.
`channel.features` for the conversation lists `media` with `image` and `file` and `location`. No
response or event carries a credential.

- `muxai.open` creates the mux assistant account and conversation when missing and returns
  `conversation_id`.
- `muxai.instructions.list` returns the active profile's personal instructions. Each includes
  `id`, `revision`, `text`, `enabled` and optional `source` and `contains` conditions.
  `muxai.instructions.save` creates a record from `text` or edits the fields supplied with
  `id` and `expected_revision`. An empty condition clears that field.
  `muxai.instructions.delete` requires the exact `id` and `expected_revision`. All three take
  the active `profile_id`. Successful changes emit `muxai.instructions.changed` with the profile ID.
- `muxai.conversation_instructions.get` and `muxai.conversation_instructions.set` take the active
  `profile_id` and exactly one of `conversation_id`, `person_id` or `group_id`. Both return `text` and an opaque
  `revision`. Set takes that value as `expected_revision` and up to 512 characters of `text`.
  An empty string clears the instruction. The host verifies
  current scope and records the exact conversation identity or merged membership. These settings
  are local to the profile and are withheld in Incognito. They supply no tool authority.
- `muxai.freshness` takes the active `profile_id`. It returns `instructions` as
  exact instruction ID and revision pairs and `matters` as a bounded list of
  verified Matter IDs and titles. This local review is withheld in Incognito.
  `muxai.freshness.changed` with the profile ID invalidates the review when an
  eligible input updates the local evaluation timestamps.
- `muxai.ask_from_page` takes `profile_id`, `text` and `context` from the app's contextual composer.
  The context gives a page (`chat`, `email`, `person_chat`, `person_profile`, `group_chat`,
  `group_profile`, `calendar`, or `map`) and only that page's selected references. Chat and email
  use `conversation_id` and optionally `item_id`. Person views use `person_id`. A person chat can
  include up to 24 exact visible `conversation_ids`. Groups use
  `group_id` and up to 24 `conversation_ids`. Calendar uses a local ISO `date` and either an optional
  Store `event_id` or a `calendar_occurrence` with `account_id`, `calendar_id`, `event_id` and `start`
  (Unix milliseconds). An occurrence with no corresponding saved event supplies only its date.
  Map may supply `person_id`, `place_id`, `place_label`, and paired `latitude`
  and `longitude`. Core checks the current profile, privacy and source identity. It returns
  `conversation_id`, `turn_id` and the stored user `item_id` in the ordinary Mux AI conversation.
  The page reference is transient quoted data. Only `text` can supply the user's instruction.
- `muxai.take_navigation` is the app's single-use readback for a foreground Mux AI navigation
  request. It takes `conversation_id`, `profile_id` and `turn_id` from the corresponding event.
  Core rechecks the active profile, privacy, foreground, and destination identity. It returns
  a typed `kind` with the exact local `id` and title when applicable. A Settings
  section or account includes its stable `key`, a Calendar date includes `day`
  (days since the Unix epoch), and an event includes its exact account,
  calendar, native event and occurrence time. A missing or expired request
  returns null. It does not accept a caller-supplied destination.
- `muxai.resolve_link` takes the assistant's signed `local_link` and the active `profile_id`.
  It validates the exact source account, conversation and target against current local data, then
  returns a `person_id`, or a `conversation_id` and title with an item anchor when applicable.
  The anchor carries the item's ID, kind and timestamp. A missing or out-of-scope target returns
  the same unavailable error. The method performs no navigation, sends or read receipts.
- `muxai.providers` returns `providers` and `selected`. Each provider has `id`, `kind` (`chatgpt`,
  `endpoint` or `granite`), `label`, `base_url`, `model`, `ready` and `created_ts`. Granite also
  reports `local_state`, the download size and any setup error. `selected` holds `provider_id`
  and `model`, including the existing hosted choice for a legacy setup without a recorded
  selection. Listing never downloads or loads Granite.
- `muxai.granite.download` starts the explicit download of the packaged Granite model pin. It
  verifies the artifact before updating the private cache and publishes a network change when
  download state changes. `muxai.granite.cancel` cancels a download in progress. Downloading
  does not select Granite.
- `muxai.add_endpoint` takes `label`, `base_url`, `model` and `key` and returns the new provider.
  The base URL must use HTTP or HTTPS and include a host. A port and base path are optional.
  Credentials, query parameters and fragments do not belong in the URL. `muxai.discover_models`
  accepts the same base URLs. The model can be blank at setup and selected before the first turn.
- `muxai.update_endpoint` takes an existing endpoint `id`, `label`, `base_url`, `model`,
  and `key_action` (`keep`, `replace`, or `remove`). Replace requires a nonempty `key`. Keep
  retains the saved key for the saved URL even when its origin changes. A blank model keeps the
  saved model. The result is the updated provider under the original ID. Stored keys are never
  returned. Endpoint HTTP redirects are limited to the configured origin.
- `muxai.endpoint_certificate` takes `base_url` and an optional saved endpoint `id`. It checks
  HTTPS without sending credentials or request content. It may return an eligible self-signed
  certificate as `certificate: {origin, sha256}`. Explicitly approving that exact certificate adds
  `certificate: {origin, sha256}` to `muxai.add_endpoint`, `muxai.update_endpoint` or
  `muxai.discover_models`. Approval for model discovery authorizes just that request. To
  persist approval on an existing endpoint without editing it, call
  `muxai.trust_endpoint_certificate` with `id` and the same `certificate` object. Core
  rechecks the origin and certificate before applying the approval. Saved certificate material
  stays private to Core. An explicit editor Test may offer an eligible changed certificate with
  `replaces_sha256` naming the previously approved fingerprint. Test and update compare that
  fingerprint against the current provider before using the new approval.
- `muxai.new_chatgpt` returns a new provider `id` for the ChatGPT sign-in methods above. The
  provider is saved when that sign-in succeeds.
- `muxai.remove` takes `id`. It deletes the provider's credentials, revoking a ChatGPT sign-in
  first, and returns the remaining providers.
- `muxai.select` takes `id` and an optional `model` and sets the account for the next turn. A
  non-empty `model` becomes that account's model. `selected.model` always reports the selected
  account's own model. Granite has one fixed model and needs its downloaded artifact to select.
- `muxai.models` takes `id` and returns `models` (each `id` and `name`) and `current`, the
  account's saved model or else the first listed. The list is described in
  [Choosing a model](mux-ai.md#choosing-a-model). An eligible self-signed certificate returns
  `certificate` instead of a model list. A provider refusal returns the provider's own message.
- `muxai.discover_models` takes `base_url` and an optional `key` for the add form. The edit form
  also passes the endpoint `id` and the pending `key_action` (Keep, Replace or Remove).
  It returns `models` and the normalized `base_url` to save, trying `<base>/v1/models`
  after a 404, or an eligible self-signed `certificate` challenge. The request does not
  persist settings or a new key, and it does not return or log any key.
- `muxai.set_model` takes `id` and a non-empty `model` and saves it as that account's model for the
  next turn.
- `muxai.decide` takes `approval_id` and `decision` (`approve` or `decline`) from an approval card.
  An approved or declined card resumes its turn.
- `muxai.cancel` stops the running turn.
- `muxai.usage` reads the existing conversation and its totals for the [mux profile](mux-ai.md#profile).
  It returns its `conversation_id`, or 0 with empty totals when there is no conversation. The
  stored totals include `replies` (assistant entries), `model_calls` (entries with reported
  usage), and the sums of their `input_tokens`, `output_tokens`, `total_tokens` (input plus output
  where a provider left the total out), `cached_tokens` and `reasoning_tokens`. `summaries` counts
  the valid compaction entries; `last_summary_ts` is the time of the latest one in milliseconds, 0
  when there is none; `messages_after_summary` counts the user and assistant entries after the item
  it covers, or all of them when there is none. Hidden entries are not counted as messages.
- `muxai.compaction_summary` takes `id`, the history ID from a compaction marker in the Mux AI
  conversation. It returns the exact saved summary text, or null if the marker or its covered
  entries are unavailable.
- `followups.timeline` takes a Matter's `id`, active `profile_id`, and an exclusive
  `before_sequence`. It returns `entries` and `has_more` for the older page with the same source
  visibility checks as the Matter detail. A `compaction` entry carries the exact saved summary in
  `text` when its source links are available. An exact stored creation entry has
  `status: "matter_created"`. Detail and older pages can include its original `creation`
  fields (`content`, `summary`, `next_action`) and currently authorized original `links`.
  The entry can appear without details if the original record or its source access is unavailable.

The conversation's items carry the history entry in the payload's `muxai`: `id`, `kind` (`user`,
`assistant`, `tool_call`, `tool_result`, `compaction` or `card`), `trust` and `text`. Tool items add
`call_id`, `tool`, `args`, `result` and `is_error`. Assistant items and rule run cards add
`account_id`, `provider`, `model` and `model_withheld`. An assistant item, or the first tool call of
a model call that wrote no text, adds `usage`: `input_tokens`, `output_tokens`, `total_tokens`, and
`cached_tokens` and `reasoning_tokens` when the provider reports them. An attachment is a `user`
entry with trust `quoted_data` and `attachment`: `kind` (`image`, `file` or `location`), `name`,
`mime`, `size`, `blob`, and for a location `location` with `lat`, `lon`, `accuracy_m` and `label`.
User and assistant entries are `message` items with `msgtype` and `body`; an attachment's item is an
`m.image`, `m.file` or `m.location` message like in other chats. The rest are `muxai_card` items. A
card's `result` names the card: `approval`, `error`, `usage`, `sign_in`, `not_eligible`,
`rule_run`, `unrequested` (the note that the mux assistant wanted an action the user did not ask
for; it has no controls), `attachment_note` (the note that the model cannot read an attachment),
or one of the [scheduled follow-up](mux-ai.md#scheduled-follow-ups) cards: `followup` (set,
changed or cancelled), `followup_due` (a run starting), `followup_run` (its result),
`followup_skipped` (with `reason` `background_ai_off` when the
[Background AI setting](mux-ai.md#background-ai-setting) is Off) and `needs_tap` (what a background run needs the user's tap for; it has no
controls). An approval card adds `state`
(`pending`, `approved`, `declined` or `expired`) and `approval` with `id`, `tool`, `action`,
and `proposal` (`summary` and `detail`). A rule run card adds `rule_id` and
`revision`. Follow-up cards add `followup_id`; `followup` adds `event` (`created`, `edited` or
`cancelled`), `due_ts`, `zone`, `local` and `instruction`; `followup_due` adds `scheduled_ts`,
`ran_ts` and `late`. A follow-up result card carries `account_id`, `provider`, `model` and
`model_withheld` like a rule run card.

Events:

- Mux AI tool call items can include `reason`, a short, plain model-written explanation. The
  provider-facing object schema requests it where possible. Core keeps it separate from the
  tool's arguments, approval and replay, including for refused calls. An absent reason means a
  legacy record, unavailable provider reason, or text that failed validation. The reason does
  not grant authority or change tool execution.
- `muxai.delta` carries `conversation_id`, `turn_id`, `item_id` and the next `text` of the reply
  while it streams. `item_id` is the history `id` the reply is stored under, so the app keys the
  streaming bubble and the stored item alike. The stored reply arrives as an ordinary `item.added`.
- `muxai.reasoning` carries `conversation_id`, `turn_id`, `item_id` and the current `text`
  of a provider-supplied reasoning summary. An empty snapshot clears a discarded attempt. A
  completed summary's `muxai_card` history entry with kind `reasoning_summary` has the
  same ID. It is presentation data and is never included in model requests.
- `muxai.status` carries `conversation_id`, `turn_id`, `item_id`, `state`, `label` and
  `background` while a turn's state changes. Interactive status, delta, reasoning and turn
  events also carry the turn's `profile_id`. `state` is `thinking` before a model call's first
  token, `tool` while a tool runs, `typing` while text streams, `approval` while a proposal waits
  for its approval, `working` for a background rule turn, and `idle` when the turn completes,
  fails or is stopped. `item_id` is the history `id` the next reply text is stored under, and is
  empty when idle and for a background turn. `label` is the text to show, such as "Thinking…" or
  "Searching email…". It is built only from the tool's name and, for a chat read, that chat's title
  when the chat is in the turn's profile, never from the model's tool arguments. `background` is
  true for a rule's background turn.
- `muxai.turn` carries `conversation_id`, `turn_id`, `status` (`completed`, `awaiting_approval`,
  `cancelled`, `failed` or `capped`), `provider`, `model` and `usage` when a turn stops.
- `muxai.navigation` carries only `conversation_id`, `turn_id` and `profile_id`.
  The app receives it only for an authorized interactive navigation request, obtains the
  destination through `muxai.take_navigation` and checks that the requesting chat is still open.
- `muxai.browser_request` carries `request_id`, `profile_id` and `turn_id`. The Browser workspace first sets
  the profile's foreground share through `muxai.browser_access`. It claims a typed request once through
  `muxai.browser_take` and returns its constrained result through `muxai.browser_complete`. Core ties
  claims to the live user turn and sharing epoch. Browser page observations are untrusted, transient
  model input. The timeline retains the action receipt.
- `muxai.browser_public_page` carries the foreground `profile_id`, `turn_id`, and a bounded
  `page` object with the current public HTTPS URL and title, the browser action that fetched it,
  and loading, error, or extracted text.
  The Browser workspace uses it only for the current profile to display an inert assistant tab.
  This event never registers a shared-tab grant or accepts commands from page content.
  `muxai.browser_public_stop` cancels only the specified active public browser turn in that profile.
  A public browser turn in an exact Matter ends with that Matter's terminal `followups.turn.stage`
  event. Its browser replies are display-only entries in that timeline.

- `muxai.rule_group` carries `rule_id`, `profile_id`, `group_by`, `key`, `window_ms`,
  `conversation_id` and `item_id`. The app folds that item's notification into one notification per
  `key`.

#### Rules

Every rules method takes an optional `profile_id`; the default is Everything.

- `muxai.rules.list` returns the rules. Each has `ID`, `Revision`, `State`, `Spec` (`events`,
  `accounts`, `when`, `actions`, `limits`, `one_shot` and `expires_at`), `NextEligible`,
  `LastOutcome`, `LastRun`, `Display`, `Hash`, `MaySend` and `AutoSend`. `Display` is the state to show: `enabled`,
  `paused`, `awaiting_approval`, `needs_approval`, `expired` or `completed`. `Hash` is the approval
  hash of the current revision. `MaySend` is whether the user's request for the rule asks mux to
  reply or send, and `AutoSend` whether its runs send without a tap now.
  A background turn's action may carry `user_request`, the user's own message that asked for the
  rule, which Core stores when the rule is approved, and `auto_send`, whether its runs send without
  a tap (see [Sending from background turns](mux-ai.md#sending-from-background-turns)). Core sets
  both itself; a proposal or an edit cannot set them.
- `muxai.rules.auto_send` takes `id` and `on`, and turns **Sends automatically** off or on for that
  rule at once, without a new approval. Turning it on is refused for a rule whose stored request
  does not ask mux to reply or send. It returns the rule.
- `muxai.rules.pause`, `muxai.rules.resume` and `muxai.rules.delete` take `id`.
- `muxai.rules.pause_all` takes `paused`. `muxai.rules.paused` returns `paused`.
- `muxai.rules.approve` takes `id`, `revision` and `approval_hash`, and enables that revision.
- `muxai.rules.edit` takes `id` and `spec` (the same fields as a proposal). It returns `rule`, a new
  revision awaiting approval that does not run until approved, and `review`, its approval card.
- `muxai.rules.preview` takes `id` and a synthetic `event` (`type`, `account_id`,
  `conversation_id`, `network`, `sender_address`, `sender_provider_id`, `time_ms`) and returns
  `matches`. It claims nothing, reserves no budget and runs no action.
- `muxai.rules.log` takes `limit` and returns the newest run log entries: `ID`, `Time`, `RuleID`,
  `Revision`, `EventRef`, `Action`, `Decision`, `Status`, `Reason`, `Provider`, `Model` and
  `Tokens`. `muxai.rules.clear_log` clears it.

Rules and the run log stay on the device that created them.

#### Scheduled follow-ups

The methods behind the mux profile's **Scheduled** section (see
[Scheduled follow-ups](mux-ai.md#scheduled-follow-ups)). Each takes an optional `profile_id`; the
default is Everything.

- `muxai.followups.list` returns `followups`, the active follow-ups by next run, and `zone` and
  `now_local` (`YYYY-MM-DDTHH:MM`), the device's time zone and local time. Each follow-up has `id`,
  `profile_id`, `instruction`, `due_ts` (the next run in milliseconds), `zone` (the IANA zone it was
  saved in), `local` (the wall time asked for, `YYYY-MM-DDTHH:MM`), `next_local` (the next run's wall
  time in `zone`), `anchor` (`wall` or `instant`), `repeat` (absent for a one-time follow-up:
  `freq`, `by_day`, `by_hour`, `by_minute`, `until` and `count`), `context` (`conversation_ids`,
  `item_ids` and `thread_ids`), `created_ts`, `updated_ts`, `last_run_ts`, `runs`, `state`, `when`
  (the host's words for the next run, as the cards say it) and, for a recurring one, `rrule`.
- `muxai.followups.edit` takes `id` and any of `instruction`, `date` and `time`. The instruction is
  the user's text from the edit form. `date` (`YYYY-MM-DD`) and `time` (`HH:MM`) set a one-time
  follow-up's wall time in its own zone; for a recurring one, `time` sets its one time of day and
  `date` is not allowed. A time already past, an empty instruction or one longer than 1,000
  characters is refused with the reason. It returns the follow-up and posts a `followup` card.
- `muxai.followups.cancel` takes `id`, cancels the follow-up and posts a `followup` card.

`muxai.followups.changed` carries `profile_id` whenever a follow-up is saved, edited, cancelled or
runs. Follow-ups use the core's timer: they are exact schedules in `timers.next`.

#### Background AI

The methods behind the mux profile's **Background AI** section (see
[Background AI setting](mux-ai.md#background-ai-setting)). The setting is device-wide.

- `muxai.background.get` returns:
  - `mode`: `off`, `limited` (With limits) or `unlimited` (No limits);
  - `limits`: `run_calls`, `run_tokens`, `run_minutes`, `daily_runs` (for each rule or follow-up)
    and `account_daily_tokens`, the values With limits uses;
  - `defaults` and `maximums` in the same shape; every limit's minimum is 1;
  - `run`: the bounds the next run gets in this mode, `calls`, `tokens` (0 for no token bound) and
    `minutes`;
  - `usage` for the user's local day: `day` (`YYYY-MM-DD`), `accounts` (each `id` and `tokens`),
    and `rules` and `followups` (each `id` and `runs`).

  Without a stored setting it returns `limited` with the defaults.
- `muxai.background.set` takes `mode` and an optional `limits` with all five fields; without
  `limits` the stored ones stay. A mode other than the three, or a limit that is not a whole number
  from 1 to its maximum, is refused with a message naming the field and its range, and nothing
  changes. It saves the setting in the Store's meta and returns the same as `muxai.background.get`.

`muxai.background.changed` carries `mode` and `limits` whenever the setting is saved. The send
limits of [Sending from background turns](mux-ai.md#sending-from-background-turns) are not part of
this setting and apply in every mode.

### Required queries

- `data.source_coverage(profile_id, account_id?)` returns committed revision, schema, coverage and
  record/identity/person counts for the provider streams visible in the requested profile. These are
  Store counts, independent of display or Graph limits.
- `data.source_records(profile_id, account_id, collection, scope?, after?, limit?)` pages the visible
  stream's typed records and evidence with a stable cursor bound to its committed revision. Archive
  history is referenced by its existing row and remains read-only.
- `data.account_people(profile_id, account_ids?, networks?, after_person_id?, limit?)` reads the
  shared, evidence-backed account population. It returns distinct person counts before paging,
  per-account counts and exact provenance for each returned person in person ID order.

The API answers at least these queries:

- the hub list (see [views.md](views.md)), filterable to the threads with a draft (`has_draft`), the
  archived ones (`archived_only`), the ones with a pending snooze, hidden or not (`snoozed_only`), and
  the muted ones (`muted_only`)
- a person timeline
- a person's own clips for their Voice clone page (see
  [talk-mode.md](talk-mode.md#the-voice-clone-page)): `person.voice_clips(person_id, limit?)`
  returns, newest first, the voice notes, audio files, videos and stories whose sender identity
  belongs to the person and that are not the user's own. Each has the item, its `source` (`voice`,
  `video` or `story`), its network, its chat's title, and whether its media is on the device. With
  `own`, it returns the user's own sent clips instead, for the user's own voice. The method is
  in-app only. The MCP server and phone tools do not expose it.
- a channel view of one conversation
- a chat's room state for [Chat info](views.md#chat-info): `conversation.chat_state(conversation_id,
  profile_id?)` returns `topic`, `disappearing` (`type`, `timer_ms`) or none, `admins_only`, and
  `pinned` (newest first, each with `event_id`, and `item_id`, sender and summary when the message
  is on this device). A verified Telegram direct chat can return `network_expiry`, with the
  confirmed `duration_ms` and accepted `options_ms`. The in-app method
  `conversation.set_network_expiry(conversation_id, account_id, profile_id, duration_ms)` checks
  the active profile and exact connected route before changing the provider timer. `0` turns it off.
  The legacy local-expiry method no longer changes a timer.
  On supported networks `encryption` is `end_to_end` or `unconfirmed` for the
  exact live provider route. This field is a local read and exposes no keys or login details.
- full-text search over items and person names
- `search.index.status` reports message index maintenance as `ready` or `checking`. `scanned`
  counts source and index rows checked in the current or most recent pass. `remaining` is true
  until that pass finishes. `search.index.repair` starts or joins a bounded local repair and
  returns the same status. Neither method changes source messages. `search.index.changed`
  announces the start and completion of a manual repair.
- people search (see [directory.md](directory.md#people-search)): one request returns the local
  Chats, People and Messages sections at once with a search ID; live network results arrive as
  events per network and account (results, or limited, or error), and the UI cancels a search when
  its query changes. Before an automatic live search, the app calls `search.reserve` to get
  a `search_id` without starting or replacing a search. It sends that ID in `search.query`
  and can call `search.cancel` with it before the query returns or arrives. Core accepts each
  reserved ID once and rejects superseded or canceled requests. Only the current request can
  start automatic live work. Requests that omit the ID retain the existing response and
  cancellation behavior. The same `search.results` event can update a completed account's results
  with temporary `avatar_preview` JPEG bytes encoded as base64 for the same search ID and query. A
  separate request runs the explicit "Search <network> for …" tap. For hub
  search the same request also returns the one ranked list (see [views.md](views.md#hub-search)):
  each result has its kind (person, chat or message), its score, its content type (message, photo, video,
  file, audio, location, link, event or call) and, for a person, the reason it matched. The Hub
  uses the ranked list and sets `omit_legacy_messages` on `search.query` to skip the separate
  Messages lookup. The flag leaves the legacy `messages` array empty for Hub requests and
  preserves ranked results and live search. A typed **All** Hub request with a reserved `search_id`
  may set `progressive: true`. `search.progress` events carry that `search_id` and a `results`
  batch of confirmed local people, message or chat matches under the request's profile and rail. The
  client uses each batch only while that request is pending. `search.contacts_preview` accepts the
  typed query, profile and rail and returns a bounded page of saved contacts from the local name
  index. It does not start or replace the ranked query or run a network search. The app displays
  these contacts while the ranked query is pending and replaces them by person ID as results arrive.
  Ranked message results can carry
  `snippet_parts`, ordered text spans with an optional `match` flag for bold text. Their `snippet`
  is plain text with its original punctuation. The complete `search.query` response
  remains the canonical ranked list. The request takes content types to keep only
  messages of those types, which works with an empty query too, and the
  channel rail's filter (networks, accounts, labels, repositories, guilds, Drafts, Snoozed,
  Archived, Muted), which
  scopes local and live results to it. For an empty hub query with a network or account selected
  and no content type, the request returns a local contact page in name order. Send the returned
  `next_offset` as `offset` for the next page. Each live result carries its score on the same scale. Tracking items and trips are results of their own kind with
  their one-line summary, and `search.types` lists the tracking chips the user has items for

It also offers the actions the hub, person view and merge screens need:

- merge management (see [people.md](people.md)): search persons and identities, get a person, list
  suggestions and their clusters, accept or dismiss a suggestion, merge chosen members of a
  cluster (dismissing them against the rest), dismiss a set of persons against each other, merge,
  split and rename
  - A suggestion card uses `people.cluster_review_merge` with `person_ids`, `rest_ids`, and
    `profile_id`. An optional `expected_identities` map binds each chosen person ID to the
    identity IDs shown in the card. Current clients also send `expected_refs`, a map from each of
    those identity IDs to its exact `network` and `native_id`. A changed selection returns
    `suggestion_changed`. When every captured identity still belongs to the same contact,
    the current contact may have additional identities. If the whole contact is still visible
    in the active profile, Core returns `person_id` and `already_linked` without creating a
    merge op. Before opening that result, use the same request with `check_linked_only: true`
    to recheck it without allowing any merge. A local split returns
    `contacts_kept_apart`. Suggestion cards include only contacts whose identities and direct chats
    are fully visible in the requesting profile. If a selected contact has moved outside the active
    profile, Core returns `contacts_outside_profile` and the client refreshes the suggestions.
    A dismissal or an imported reviewed pair returns `confirm_reviewed_contacts`. After the user
    confirms, repeat the same scoped request with `confirm_reviewed: true`. Core rechecks the
    review and all selected identities and writes one ordinary merge op with its Undo token.
- the user's own identities (see [people.md](people.md#marking-yourself)): mark a person or an
  identity as the user's own, remove a mark, list My addresses with the "Is this you?" candidates,
  and answer a candidate
- hub pins (see [views.md](views.md#pinning)): pin, unpin and reorder
- sender logos (see [sender-logos.md](sender-logos.md)): get and set the two switches
  (`logos.settings`, `logos.set_settings`), and a person's logo options for the photo picker
  (`person.logos`, which with `fetch` looks the person's website icon up on demand). A person's
  answer says whether its picture is a verified BIMI logo; `person.set_photo` takes `logo`
  (`bimi`, `favicon` or `initials`) to pin one
- links (see [links.md](links.md#core-api)): check a link before opening it (`link.check`, with
  its text and, for an email, its item) and set the link settings (`settings.set_links`)
- [Phone SMS](chat-networks.md#native-sms-fallback-android) uses `sms.access` to report Android's
  permission and enable the local account from the user's opt-in, `sms.status` to read whether
  import is active and its provider cursor, and `sms.sync` to apply one page. The optional `scan`
  member carries `base`, `through`, `recheck` and `waiting` row IDs. `sms.status` returns the saved
  scan cursor and waiting IDs in `scan`. An inactive source accepts no rows and advances no cursor.
  `sms.live` accepts one bounded set of Inbox rows from an active Android source after a provider
  change or protected received-SMS signal. It can insert a recent row ahead of `sms.sync` without
  moving the provider cursor. Only a row with exact live arrival evidence can carry code eligibility
  to an already paired Mac. The ordinary provider scan still owns history and de-duplicates the row.
  The channel offers an external compose link.
- one-time codes (see [views.md](views.md#one-time-codes)): an incoming message's code rides on
  its `item.added` event as `otp`, with its score and why line; `otp.explain` gives an item's code,
  its why line, the text that was read and the rule choices. The **Not a code** notification
  action uses the rule choices and any matching rule. `otp.rules`, `otp.rule_add` and
  `otp.rule_delete` list, add and delete the rules; `otp.recent`
  lists the recent detections
- deleted messages (see [views.md](views.md#message-actions)): `settings.set_privacy` sets
  `keep_deleted_messages`. Timeline tombstones can indicate that kept content is available.
  An explicit `channel.reveal_deleted` with the source conversation ID and item ID can return
  kept text and the path of available local media. It returns no content with the setting off.
- drafts (see [views.md](views.md#drafts)): get and set the draft of a conversation or a thread.
  The core debounces writes; an empty draft deletes it
- archive (see [views.md](views.md#archive)): archive and unarchive a thread, and the Archived list
- requests (see [requests.md](requests.md)): list the pending requests with their allowed actions
  and the count; accept, decline or dismiss one; refresh the polled sources; get and set the
  notification switch. The core pushes `requests.changed` with the count when the set changes, and
  `request.new` for each new request, with whether it notifies
- notification categories: `notifications.categories` reads the seven master switches and
  `notifications.category.set` updates one with `category` and `enabled`. The saved value for an
  enabled category includes its most recent re-enable time. New events carry their category,
  and held summary lines identify their own category so another category can still notify.
  `system_allowed` is independent of the detailed profile delivery decision. Calendar
  reminders are checked at their scheduled occurrence. Tracking notices use the saved tracking
  kind. Neither operation changes read state, scheduling, sync or the source data.
- snooze (see [views.md](views.md#reminders-and-snooze)): snooze a thread until a time and clear
  its snooze, and a tick that fires whatever is due. The core pushes the next due time as an event,
  so the platform can wake it with an alarm, and pushes each fired snooze, for the platform to show
- broadcasts (see [outbound.md](outbound.md#broadcasts)): preview a broadcast's recipients, channels
  and texts; create it, which needs the explicit confirmation flag; list broadcasts; get one with each
  recipient's status; retry its failed recipients; and stop it. The core sends a confirmed broadcast's
  queue itself, throttled, and never creates a broadcast on its own
- labels (see [views.md](views.md#labels)): list, create, rename, recolour and delete labels, set
  a thread's labels, and the hub list filtered by label
- profiles (see [views.md](views.md#profiles)): list the profiles with their members, notification
  settings and unread thread counts (and Everything's count); create, update (name, icon, colour,
  notification settings), delete and reorder a profile; add or remove an account, person or
  repository member;
  assign a thread to a profile, return it to automatic, exclude it from a profile or undo an
  exclusion; the profiles a thread is in and why; a profile's matches with their reasons and
  ambiguities; the hub list, the Archived list, message search and person search scoped to a
  profile; get and set quiet hours; and the phone's time zone. Each incoming message's event says
  how it is delivered (loud, silent, held or not at all) and which profile owns it, and the core
  pushes each summary it announces
- `person.linkedin_open` checks the visible imported LinkedIn profile for live details. It
  takes the person and active profile IDs and returns an availability state and the resulting
  person ID when available. See [LinkedIn imports](data-exports.md#file-imports).
- `person.get` returns the exact default send route available to the current profile and
  its eligible choices. `person.set_default_channel` stores the chosen existing conversation,
  sending account and verified peer, or an exact email address and sending account.
- Person multi-send: `person.multi_send_routes` returns exact profile-scoped choices, with
  route IDs, Email/address and attachment capability metadata. `person.multi_send_send`
  validates the exact route IDs, shared text, optional Email subject and optional shared
  attachment, and queues the request once. An identical request ID replays its dispatch.
  Existing review/confirm callers remain compatible; a review can be confirmed for 15 minutes by
  the clock, counting time the device slept. `person.multi_send_retry` retries an
  explicitly selected definite failure. Its optional `attempt` revision pins a retry to the
  specific failure last shown. `person.multi_send_failures` checks the latest 256 definite
  failures from the previous 24 hours and returns the currently retryable routes. The result holds
  dispatch `id`, `person_id`, `profile_id`, `recipient_id`, `network`, and failure revision
  `attempt`. A later definitive provider failure uses the time it is recorded. The app reloads
  the list on queue changes or `person.multi_send_failures.changed`
  from a linked item's updated status. The scoped timeline and source locator project only
  currently visible routes. Aggregate attachment metadata omits any local draft file path.
- `calendar.delivery_estimates` reads Tracking's delivery outlook for the active
  `profile_id` and half-open `from` / `to` window (epoch milliseconds), in the display time
  `zone`. A row has a stable Tracking conversation ID, a title, start and end, and
  `all_day` for a date without a clock window. `calendar.delivery_estimate` reads one current
  estimate by `conversation_id` and repeats the active profile's evidence checks before
  returning status, order and parcel details, and a source item when available. These reads
  create no Calendar events, reminders or invitations.
- Calendar view settings: `calendar.workspace` takes the active profile and returns its phone
  calendars with account, visibility, and writability, and the saved default when valid.
  `calendar.workspace_visibility` changes one calendar's visibility in this profile.
  `calendar.group_invite_candidates` takes a canonical group ID and the active profile ID.
  When several group rooms are visible, it returns room choices and requires an exact room ID.
  It reads locally saved joined members of that room and returns stable provider seats,
  an unresolved count, and exact eligible existing direct chats and verified email choices. A uniquely linked visible
  member can also use addresses saved in device contacts without any prior mail thread.
  It excludes self and departed members and counts hidden or unidentified seats without returning
  their details. Distinct provider seats stay separate even when linked
  to the same contact. The lookup neither writes an event nor sends anything.
  `calendar.workspace_default` chooses an eligible writable calendar for new events. The Android
  view reads its date ranges, search results, and event details from the phone provider.
  `calendar.timeline_occurrence` reads a surfaced occurrence by `conversation_id`, `item_id`
  and scheduled `start` in the active `profile_id`. When the exact item is no longer
  available in that profile it returns null. Alerts change timeline order while the occurrence's
  start and identity stay fixed.
  `calendar.participant_device_contact` accepts an exact timeline occurrence reference,
  guest address and Android contact evidence. The app requires existing Contacts access.
  Core verifies that the saved occurrence is surfaced in the active profile and still contains
  the guest before inserting a missing device card. Foreground and Incognito checks apply.
  `calendar.sources` accepts a timeline item ID or the exact calendar account, calendar,
  provider event ID and occurrence start. Related activity is limited to the active profile
  when a profile ID is supplied.
  `calendar.pending_reminders` returns unhandled alert notices after Android registers its event
  listener, and `calendar.reminder_ack` removes a handled notice.
- Inline Calendar audience: `calendar.audience_review` takes the active profile, organizer
  calendar account and calendar ID, event title and times, live organizer invitation capability,
  and selected person and canonical group IDs. The union uses joined seats in visible rooms and
  unambiguous saved person links. Hidden and ambiguous seats contribute aggregate counts only.
  Each visible person has a stable key and one exact attendee address, one existing verified
  one-to-one fallback, or an unresolved reason. Manual addresses and excluded keys are reviewed
  with the selection. Overrides must match an eligible saved address for that person.
  With `resolve_only`, the response contains rows and the complete `attendee_emails` set
  without issuing a snapshot. With valid event details it also includes the exact notice text.
  Final review returns the same information with a `snapshot_id`.
  `calendar.audience_validate` rechecks the displayed snapshot before writing. For a new
  organizer event the device uses the snapshot UUID as the provider operation marker and records
  a positive read-back through `calendar.direct_notice_record_save` with the same `snapshot_id`
  and an explicit `attendee_emails` array of non-organizer addresses. `calendar.audience_confirm`
  takes the profile and snapshot ID and queues the frozen direct notices once after that proof.
  It returns the durable dispatch when there are direct notices. Queued notices keep their exact accounts,
  peers and destinations and are rechecked before sending or retrying. Organizer edits can review
  provider attendees. The new-event proof and chat notice operation do not apply to edits.
- Calendar subscriptions: `calendar.subscription_add` accepts `profile_id`, `url`, an optional
  `name` and an optional ARGB `color`. `calendar.subscription_update` accepts profile and
  calendar `id` plus name or color. `calendar.subscription_refresh` and `calendar.subscription_remove`
  take profile and calendar ID. These return the Calendar workspace with read-only entries
  marked `source: "subscription"`, a redacted `origin`, `status`, and `refreshed_at` in epoch
  milliseconds. Status is `ready` or `stale`. A stale subscription keeps its prior occurrences.
  Mutations and refresh status changes emit `calendar.workspace_changed`.
  `calendar.subscription_occurrences` takes profile, `calendar_ids`, epoch
  milliseconds `from` and `to`, and IANA `zone`. It reads saved occurrences only.
- Calendar direct notices: `calendar.direct_notice_record_save` records the exact saved event
  read back by the trusted device Calendar bridge. `calendar.direct_notice_preview` resolves
  selected people to exact one-to-one destinations and returns the reviewed text and routes.
  `calendar.direct_notice_confirm` requires the same active profile ID as the review and queues
  the reviewed notice once for that event.
  `calendar.direct_notice_get` reads delivery state, and `calendar.direct_notice_retry`
  queues explicitly selected definite failures on their original routes.
- Email invitations: `calendar.email_invites` returns the action and delivery state for each
  meeting request in a source email. `calendar.email_invite_for_event` finds a request for the
  provider event’s precise calendar owner and identity. `calendar.email_reply` takes an item ID,
  invitation key, current revision and explicitly confirmed response.
- the contact profile (see [views.md](views.md#contact-profile)): the person of an identity, the
  person's shared groups, and the person's All activity timeline. The `person.avatars_changed`
  event lists the canonical `person_ids` whose resolved pictures changed. Read their current
  projections to refresh a visible view.
  `person.sender_avatars` resolves a batch of local message sender identities to their current
  canonical person and avatar, with the network identity picture as a fallback.
- reply channels: a person's 1:1 channels plus the networks a 1:1 can be started on, each with
  whether it can be used and why not, and each identity's provenance
  A phone or email address is a destination. A separate account capability determines how it
  can be reached. Known addresses come from saved contact identities in scope. Route enumeration
  makes no provider request. `chat.direct_open` takes one person, group, local conversation, or
  typed phone and the active `profile_id`, then returns the existing merged person or group,
  or an eligible direct conversation. A typed number without local history or an eligible
  in-app route returns an error. An explicit Open may prepare a provider DM. Sending requires a
  separate composer action. `chat.start_address` rechecks the person, exact
  destination, account and profile before opening an address-backed in-app chat.
- `chat.add_phone_recipient` takes a phone number and `profile_id` after an explicit Add. It returns
  a mux-local person summary with a scoped address. It makes no phone book or provider changes.
- `chat.group_options` takes `profile_id`, `person_ids`, and `group_ids`. It returns deduplicated
  people, the unresolved roster count, and candidates for the profile's accounts. Existing
  groups contribute locally recorded joined non-self members of visible rooms. Each available
  candidate carries its provider's group type, its name rules, and exact `identity_ids` or
  Google Messages `participants` phone numbers. The chooser sends the same selection, account,
  and reviewed recipients to `chat.create_group`. If the account or roster changes, the
  chooser must review again. `existing_groups` contains each exact visible room with an
  equal joined roster backed by the saved provider evidence used for verified group suggestions,
  and an opaque match key. `chat.open_group_match` takes the selection,
  profile, exact conversation ID and match key. It rechecks the saved room, account and joined
  roster and returns the exact conversation ID. The options and creation candidates include
  bounded `suggested_group_name` values for blank new group names. WhatsApp candidates include
  each person's eligible `recipient_options` and set `requires_recipient_choice` when one person
  has several distinct provider seats. The chooser passes `recipient_choices` keyed by person ID
  with the chosen opaque recipient keys. Core verifies the exact sender, scope, identity and
  seat before creating the group. Eligible `existing_groups` can report exact joined addresses.
  `chat.start` uses its explicitly selected account when one is supplied.
- `people.recalculate_suggestions` takes the active `profile_id` and returns `{ok:true}` after
  refreshing proposals from local saved evidence. Concurrent refreshes share one people pass.
  The action changes no person links, group links or merge decisions.
  `people.suggestion_settings` returns the device-wide `people_mode` (`standard` or `strict`)
  and `include_possible_groups` boolean. `people.set_suggestion_settings` accepts both fields
  and returns the applied settings after refreshing suggestions.
- `groups.suggestions` scopes group proposals by `profile_id` and returns pair IDs, the two
  canonical rooms, their evidence and a count for verified equal rosters. The reviewed
  `groups.merge_suggestions` action takes the chosen anchors and their displayed suggestion IDs,
  with optional dismissed edges to the unselected groups. It resolves the current profile and
  checks the reviewed provider rooms before applying any link or dismissal. Same-network rooms
  can qualify. `groups.dismiss` keeps a pair of native rooms apart across future suggestions.
- `group.get` includes an exact joined roster for a single WhatsApp room when saved membership
  is available. The roster counts actual joined participants, including the authenticated owner,
  and can give a contact profile for each resolved participant. The existing members list
  remains the deduplicated set of known contacts used by a group's collage and merged-group
  profile. Copying a roster with unresolved or ambiguous destinations requires a new selection.
- `group.set_name` accepts a group chat's `conversation_id` and a `name` string. It sets the local
  name on the group's anchor. An empty name restores the automatic title. `group.get` returns the
  resulting `title` and an optional `custom_name`. Its optional `profile_id`, `networks` and
  `account_ids` limit the sources for a generated title. A Messenger conversation with an empty
  source title displays a title derived from its saved joined roster, or **Messenger group** if
  names are unavailable. Other conversation titles retain their source value.
- Blast setup: `blast.candidates` takes `thread_ids`, `profile_id`, and optional `channels` or
  `route_ids` by thread. A person gets exact eligible one-to-one or deferred address routes.
  A group gets exact group-chat routes. Each channel carries the actual network and sending
  account. `blast.save` records the audience's profile and preferred `conversation_id` or
  `route_id` for each member. A lookup, local save, or preview creates no provider conversation
  and queues no send.
  `blast.preview` with `example_only` checks which template fields are defined across the current
  routes and can render one sample. It returns no send-review ID. Full Preview still resolves and
  freezes every exact message and destination before the user can confirm sending.
- Ordinary `graph.network` and Map reads include retained archive evidence. Supply
  `profile_id` on `graph.map`, `graph.map.markers` (all pages), `graph.map.person` and
  `graph.map.search_people` to select archived data. An omitted archive scope means Global.
  `everything` includes every owned profile. Archived-only people have opaque negative IDs
  and `archived: true` and can be read in Map focus. Live mutations and routes need live IDs.
  Network links supplied solely by an archive also carry `archived: true`.

- World Map loading uses `graph.map.settings` for the current state, city, exact-address
  preferences and layer choices. `graph.map.markers` returns bounded batches of display people
  from the current local map projection. The first batch may prioritise a supplied viewport.
  Continue with the returned revision and offset. If the projection changes, start a fresh read.
  The response contains no address text or legacy bands. Exact coordinates still obey the existing
  address opt-in. The address offer and its counts use `graph.geocode.status` separately.
  Request `include_contact_addresses: true` on every page to include individual contact addresses
  from the supplied profile. These markers carry the original person `id`, a stable distinct
  `marker_id`, and the `place_id` for the details returned by `graph.map.person` in that profile.
  The same normalized address within a locality has one marker per person. The place detail's
  `address_sources` includes the contact platform, card name and original address label when
  available. Changing the profile or marker options restarts marker paging.
- person Map focus: `graph.map.person` takes `person_id` and an optional bounded
  `photo_limit`. It returns the person, their mapped places with the current home first, a
  bounded set of linked geotagged photo previews, and `photo_total` and `photo_bounds` for all
  of that person's eligible photos. Each place has a stable opaque ID, its evidence, certainty
  tier and actual precision. A place marked `redundant_marker` is omitted from pins, camera fit
  and the contact summary. Specific places carry the evidence of any suppressed ancestors.
  Photo previews, counts, bounds and photo-derived places require the profile to include the
  Google Photos account with its Graph source on. For a place with photo evidence,
  `graph.map.place_photos` uses the same `profile_id` and reads a bounded preview of the exact
  Google Photos city group for the supplied person and opaque place ID. A street point is included
  only while supported by a currently allowed exact address lookup. Exact places also include
  their coarser point. Photo
  points retain the photo index's rounded precision, the original photo reference and source,
  and any available date or local asset. An unmatched photo has no local asset URL. The viewer
  checks whether the asset can be read. A photo bound
  with west greater than east crosses the antimeridian. The focused interactive map uses the
  existing viewport and photo viewer requests for the same person. `graph.map.search_people`
  takes `query` and optional `limit`; it searches known Map people locally by name or linked
  identity, and includes people with linked geotagged photos and no home when Google Photos is
  available in that profile. Each result includes
  an approximate map point. A photo-only result uses one of its stored rounded photo points and
  identifies that origin. These queries do not geocode, contact providers, or download media.
- Map photo layer: `gphotos.map_cells` and `gphotos.map_photos` take the active `profile_id`,
  or use Global when omitted. They return empty results if that scope cannot read the Google
  Photos account or its Graph source is off. An explicit `everything` uses all eligible local
  photo sources.
- the graph history pass (see [directory.md](directory.md#history-pass)): `history.status` answers
  the switch, the pause, why the device holds the pass, and each account's state and progress;
  `history.set` takes `enabled` and `paused`.
- contact directories (see [directory.md](directory.md)): the People directory list (filtered by
  network, account, origin and tier, paged), each account's directory status and mode, setting the
  mode, a profile refresh, removing an account's synced contacts, and importing an export file.
  The LinkedIn archive lookup takes the exact account ID and an opaque lower-case SHA-256
  archive key derived from a verified provider archive identity, and returns imported status.
  The directory import accepts that optional key with the verified archive. It records the
  receipt with a successful import and returns the current counts unchanged when the
  supported contents were already imported by that account. For guided setup, the app saves
  the final user acceptance for the exact linked account once the provider confirms the
  request or shows a ready archive. The import status reports waiting or complete for
  accepted setup, with a separate fixed sign-in or error issue even before acceptance. The
  app can list accepted accounts waiting for an export without a recovery issue. A
  successful new import completes setup while retaining the account and archive counts. A
  verified partial LinkedIn archive can leave an accepted export waiting for the remainder.
  An accepted Facebook or Instagram account can import a monthly archive using
  `directory.import` with `incremental: true`. It preserves existing entries and merges the
  observed Instagram follow directions for accounts present in both imports.
  Android records the watched-folder issue separately with `directory.set_export_folder_issue`.
  The request names the exact `account_id` and sets `issue` to `unreadable`, `access`, or an
  empty string when a successful check resolves the issue or the user stops watching.
- Google Photos (see [google-photos.md](google-photos.md)): `gphotos.status` (the import status,
  each part's progress, the settings and the export emails waiting with their part links and
  expiry), `gphotos.download` (one part's URL with the in-app browser's cookies and user agent,
  held in memory only), `gphotos.import` (an archive by an open descriptor `fd` the core duplicates, or by a path, for a
  picked or watched file, opened before the call returns), `gphotos.folder` (the watched folder's
  listing; answers which parts to read), `gphotos.network` (metered or not), `gphotos.cancel`, `gphotos.set_settings`, `gphotos.match_local` (MediaStore images and videos to match),
  `devicephotos.sync` (visible MediaStore IDs); both media scans accept optional per-collection
  `coverage` with `images` and `videos` outcomes (`complete`, `selected`, `unavailable`, or
  `failed`). Only a complete collection can remove saved state. An omitted coverage object
  retains the legacy complete-snapshot behavior;
  `gphotos.avatars` (a person's solo photos on the phone), and `gphotos.forget`; the event
  `gphotos.changed` when progress or the index changes, with `matched: true` after matching
  MediaStore photos so open previews can refresh
- Apple Photos is available through the macOS host. `macphotos.ingest` accepts up to 500
  `assets` with an opaque `id` beginning with `macphotos:`, `media_type` (image or video),
  `width`, `height`, and optional `creation_ms` and `modification_ms`. It stores metadata
  for `macphotos:device` as one batch and returns `count`. A native scan sends its `scan_id` UUID,
  preceding accepted asset count as `offset`, and `coverage`. Intermediate and limited-access
  pages use `limited` and preserve assets absent from those pages. A terminal `full` page from an
  unchanged, fully authorized scan retires assets absent from that scan, including when the library
  is empty. An interrupted scan preserves the saved index. Replayed or out-of-order pages fail.
  `macphotos.list` returns `assets` in newest capture order and a `next_cursor`
  when more are available. It accepts optional `limit`, `after`, and `profile_id`. The
  current profile must include the Apple Photos account. `macphotos.changed` announces changes
  to the saved index. Removing the account clears its index from mux.
- new conversations (see [views.md](views.md#new-conversation)): the start-chat and group-creation
  capabilities of each network, merged across its logged-in accounts and listed per account,
  starting a 1:1 with an identity through a chosen account, and creating a group from
  identities on one network
- networks (see [networks.md](networks.md#capabilities)): `networks.list` gives each network its
  login flows and state, and for each bridge network its `capabilities`: broadcasts, requests, wake
  check and directory, each `supported` or not, with a `reason` that says how or why not

- the single-conversation, person, All activity and merged-group timelines accept network, account,
  content type and full-text queries. The time and item ID together identify an exact row when
  timestamps tie. Blast search limits its indexed candidates to replies attributed to that Blast
  and also matches text in its saved sends. Both paths exclude hidden Stories and deleted messages.
- `group.seen` returns the latest provider-confirmed read position for each reader in the named
  group. It takes `conversation_id` and optional `profile_id`, `account_ids`, `networks`, and
  `exact` to select only the displayed conversations. Each result identifies the item and the
  source reader. `group.seen_changed` carries the native conversation ID when a reader advances.

- `chat.direct_seen` accepts `conversation_ids` and optional `profile_id`. For each visible direct
  conversation with exactly one known remote recipient, it returns that reader and the newest
  outgoing message the provider reported read. Both read-position methods can include a contact
  photo and a network photo fallback; they retain the exact source conversation and item IDs.
- merged groups (see [views.md](views.md#merged-groups)): get a group with its member conversations
  and members, its interleaved timeline, merge groups, split a conversation off, and list, accept
  and dismiss group suggestions
- email rendering (see [email.md](email.md#rendering)): an email's HTML with `cid:` images inlined,
  its quoted history split off and the Content-Security-Policy to render it under; approving remote
  images for the people (or senders) of a set of emails; and a person's approval, with revoking it
- `email.address_details` accepts one bare email address and the active profile. It returns eligible
  email sender choices, eligible mail-history accounts, and the contact name, photo and person ID
  when the exact stored address has one accessible match. `email.address_timeline` pages stored
  incoming sender and outgoing To/Cc matches for that exact address in the profile's email accounts,
  using the ordinary timeline cursor and search.
  Both are read-only.
- email drafts (see [email.md](email.md)): the standalone drafts of new emails, and saving or
  deleting one; sending a new email can name the draft it replaces
- email attachments (see [email.md](email.md#rendering)): an email's attachment list, and one
  attachment as a local file, with download progress as events and a preview-only mode that never
  downloads
- email sending (see [email.md](email.md)): composing an email, either new (account, recipients,
  subject, body) or as a Reply or Reply all to one email item, and a person's email addresses, each
  with its default sending account and the accounts it can be sent from
  The typed-address composer can resolve a single bare email address locally, return an
  unambiguous visible contact and eligible sending accounts for the active profile, and pass that
  profile to the new-email send operation to recheck eligibility.
- email actions (see [email.md](email.md#actions)): one action (delete, archive, move to Inbox,
  read, unread, star, unstar, label, unlabel, move to label, spam) on an email thread or one email
  item, and the labels of an email account. The selected email's Report options identify when
  the provider's Spam move also removes that email from Inbox. Confirming those effects
  applies one move, with independent actions and outcomes handled separately.
- Tracking (see [tracking.md](tracking.md#core-api)): its status and settings, a service's key,
  running the backfill again, a tracking chat's status card and a live refresh, and the
  `tracking.changed` event
- GitHub (see [github.md](github.md)): a thread's state (state, CI, reason label, URL, and type
  `repo` with number 0 for a repository's events conversation); one thread action (done,
  unsubscribe, refresh; only done for a repository's events); reacting to and unreacting from one item; the repositories
  seen per account; and whether the app is on screen, which sets the poll cadence. Replies go
  through the usual send request, with the replied-to item quoted. Hub requests take a repository
  filter, and profiles take repository members

- Bitchat (see [bitchat.md](bitchat.md)): its state (on or off, mode, nickname, peer ID, peers in
  range), turning it on or off, the mode and nickname, and forgetting the identity. The platform's
  radio helper reports links coming up and going down and each frame it received; the core answers
  with frames to write as events, and with a state event whenever the switch, mode or peer count
  changes
- LocalSend (see [localsend.md](localsend.md)): its state (on or off, mode, alias, fingerprint,
  port, devices nearby, running), turning it on or off and setting the mode and alias, the devices
  nearby and a refresh that announces and scans the local IPv4 subnet. Android supplies its Wi-Fi
  link to `localsend.link` and triggers discovery on resume with `localsend.resume`.
  `localsend.discovery` reports only the interface, announcement ages, scan state and nearby count.
  The status payload also includes scan state. The API supports answering an incoming offer
  (accept or decline), sending files or text to a device (by conversation or fingerprint), giving the
  PIN a receiver asked for, and cancelling a send. `localsend.chat_state` reads the pending offer
  and active transfers by exact conversation and active profile. Responding, entering a PIN and
  cancelling take that scope and the exact offer or transfer ID. Offer events identify the chat
  for navigation and refresh, and the chat fetches the preview only after checking its scope.
  Transfer events report queued, waiting, receiver busy, PIN required, sending, sent, failed and
  cancelled states. `localsend.compare_device` takes the conversation and active profile and uses
  the standard fingerprint-pinned HTTPS info route. It returns both certificate fingerprints, the
  authenticated alias, and a short-lived comparison token. `localsend.mark_verified` rechecks the
  proof, displayed alias, and one-use token on the user's confirmation. `localsend.revoke_verification`
  removes the exact device's saved mark.
- `nearby.contact_profile` can read the visible exact device identity for a KDE Connect or
  LocalSend DM, including its current trust state. `nearby.contact_profiles` lists those device
  identities for a person in the active profile. `nearby.contact_unpair` checks the current exact
  KDE certificate before unpairing. `nearby.contact_self` takes the same conversation and profile, the
  displayed identity ID, and an explicit self mark or removal. It checks trust and identity
  again before changing the self mark.
- `finder.accounts.list` takes an optional profile and returns the Find accounts in that profile.
  Find accounts are added with provider sign-in. The existing `account.remove` removes an account.
- `finder.devices.save` takes the exact `account_id`, optional `profile_id` and the saved
  device's `device_id` when editing. It takes `name`, optional `status` (`online`, `offline`
  or `unknown`), `last_seen_at` (epoch milliseconds) and `location` (`lat` and `lng`). It
  updates legacy manual details for an existing device. It cannot add a device or change provider data.
  `finder.devices.list` filters by the active profile and optional `account_id` and `person_id`.
  `finder.devices.thread` takes a conversation ID and the active profile. Both return saved
  observations with `recorded_at` and source `manual` or `provider`. Apple observations include an
  optional `relationship` of `owned` or `family_shared` when Apple supplies it for that account.
  `in_my_profile` identifies a device with verified automatic membership in My profile.
  Set `with_map_contact` on a list or thread read to include the device’s canonical contact for
  Map display when permitted by Graph. A provider device can include `model_name` and `device_type`
for its own display. A provider
  `location` can include `current` when the provider identifies that point as current. Its
  `observed_at` is the provider’s position report time when known. `received_at` is when Mux
  received the point, which does not change when a check repeats or omits the position.
  `last_seen_at` still describes the device’s latest status observation.
  The returned `provider_url` opens the
  first-party dashboard and does not address a device. The optional `history` array lists up to
  20 earlier status changes, most recent first, without position history.
- Apple Find My uses `login.start` with network `applefindmy` and the originating `profile_id`,
  then ordinary user input login steps. When Apple offers SMS, a method picker exposes masked
  trusted phone choices. Submitting a phone choice requests one Apple SMS per sign-in. If Apple
  offers a prompt to trusted Apple devices, the picker also lets the user explicitly request it.
  The prompt closes after two minutes, at verification, when Mux leaves the foreground, or when
  sign-in is cancelled. The client submits the current sign-in step ID. A refreshed challenge replaces
  the method choices, and submitting an older choice does not send a code. An existing code is a
  separate choice. For sign-in again, `account_id` binds the session
  to the exact existing connected account in that profile. A verified account's devices are marked
  with source `provider`. The app can request an
  immediate check with `finder.accounts.refresh` only when the account is due and visible.
  `finder.accounts.refresh_status` reads the existing schedule for the exact `account_id` and
  `profile_id` without contacting the provider. The result includes `next_at`, optional
  `last_success_at`, active `wait_reason` when known, and the safe `last_failure` if present.
  The wait reason identifies the minimum check `interval`, ordinary failure `backoff`, an
  explicit provider `retry_after`, or a `rate_limit` without a provider retry deadline.
  `provider_wait_until` preserves an active provider delay if a longer local wait determines
  `next_at`. Older saved waits can omit the reason. Device observations and location
  availability use the conversation checks of `finder.devices.list`.
  A refresh that completes successfully also returns `refreshed: true`.
  `finder.devices.play_sound` takes the exact device conversation and active profile. Core checks
  the current verified account, exact discovered device, capability and action cooldown before
  sending. Family-shared Apple devices use the available actions in Apple Find My. A successful
  response acknowledges only the provider's acceptance.
- `finder.routes.list` returns `choices` visible in the active profile and the selected
  `linked` route for the exact device conversation, with `can_open` and `can_ping`.
  `finder.routes.set` adds or clears that link using the reviewed `route_id` (empty to clear).
  `finder.routes.open` opens the selected Mux Messages chat. `finder.routes.ping` sends a
  user-initiated KDE Connect Ping and returns its normal send item. Both take the exact
  conversation, active profile and selected route and check that the corresponding grant is
  still valid. KDE Connect also verifies the exact certificate again when sending.
- KDE Connect (see [kdeconnect.md](kdeconnect.md)): an incoming pairing request is stored as a
  local conversation item. `kdeconnect.pair.respond` accepts a conversation and item ID, the
  exact request ID, profile and an explicit answer. It verifies that the original request is
  still live in that conversation before sending one response. The connector also reports its
  state (on or off, mode, device name,
  device ID, the devices with their pairing state and verification key), turning it on or off, the
  mode, the device name and the addresses to announce to, forgetting the identity, and per device
  **Pair**, **Cancel**, **Unpair** and **Ping**. The core publishes a state event when pairing or
  reachability changes. The usual item-added and item-updated events carry the pairing message.
  Sending text and files uses the usual send requests.
- The local network (see [xmpp.md](xmpp.md#bonjour-chat)): whether a network wants the Wi-Fi link
  and whether one runs Always (`lan.status`), and the platform handing over the Wi-Fi interface, its
  index and IPv4 addresses while it holds the multicast lock, or taking them away (`lan.link`)
- For an Android Device Sync invitation with no manually entered address, the host supplies current
  Wi-Fi, Ethernet and VPN link addresses in `devicesync.invite` as `local_candidates`. Core
  prefers private LAN addresses, validates the IP literals and checks that the kernel can bind each
  candidate it considers. If none of the first 32 host candidates is usable, Core checks its own
  local interface addresses. The bind check also accepts a valid manual Android address when
  interface enumeration misses it. Candidate addresses are excluded from logs, and the signed invitation
  carries the chosen address.
- `devicesync.status` reports listener readiness separately from remote peer reachability.
- The host Wi-Fi link supplied by `lan.link` may include IPv4 prefixes. Device Sync uses them
  for bounded discovery of previously paired devices with failing local routes. A DNS-SD hint cannot
  authorize a pairing or widen its grants. Both devices must pass the existing pinned TLS identity
  and reciprocal trust checks before changing an address.
  `listener` is `listening`, `unavailable` when a saved pair needs a listener that could not
  start, or `idle` when no listener is needed. The optional `address` records the address
  chosen for an invitation or pairing in this process. It can be absent after restart even
  while listening. A peer error distinguishes a refused connection, timeout, missing
  route and failed identity verification when Core has that evidence. The status has no
  raw transport errors.
- For a peer that can exchange direct Mux messages, `chat_pending` counts outgoing
  messages with no recorded destination receipt, including offline queued messages.
  `chat_sending` reports an active delivery or receipt update in this Core process.
  The count alone does not indicate that a send is active. Probes, message bodies,
  recipient identifiers and attachment details are not part of these diagnostics.
- `devicesync.status` reports contact decision progress and background processing ownership for each
  combined pairing. Ownership is derived from the local paired identity and recorded ownership
  state. Reading it starts no peer request or ownership action. Contact decision snapshots are
  exchanged automatically by compatible combined peers outside Incognito.
- `nearby.endpoints` lists the current Bitchat, LocalSend, Bonjour chat and paired reachable KDE
  Connect destinations for `profile_id`. It includes Mux message peers with a direct-message
  grant and a fresh authenticated connection, outside Incognito. Each row has its network,
  receiving account, endpoint ID, label and existing conversation ID when known. An existing
  contact chat also reports its canonical `person_id`, `person_name` and `person_avatar` when
  available. Mux peers carry `online: true`. The list reads current connector state.
  `nearby.endpoint.open` rechecks the exact network, account and endpoint in that profile before
  opening or preparing its local conversation. Its `thread_person_id` names the current person
  chat when the exact endpoint belongs to one.
  Mux chat opens use the same authorization as `muxchat.open`. Reading or opening an endpoint
  sends no message and starts no pairing or discovery operation.
- `outbound.in_flight` returns `{"sends": n}`. It counts own messages this Core process is still
  sending or retrying, and Blast routes and scheduled sends being dispatched now. Those are the
  sends a restart would leave uncertain. Settled, queued and earlier-process rows do not count. The
  direct Android edition waits for zero before an
  [automatic update](apps.md#direct-android-updates). It returns counts only and changes nothing.
- `presence.online` lists the people a connected account in `profile_id` currently reports as
  online (see [contact presence](chat-networks.md#contact-presence)). Each row has the person
  ID, name, avatar and the networks reporting them. It reads only presence already received and
  sends nothing. `presence.changed` follows a change.
- Battery (see [battery.md](battery.md#core-api)): the wake policy's inputs, decision with reasons,
  schedules and background features (`battery.status`), the in-memory wake history
  (`battery.history`) and the Wake-ups settings (`battery.set`). `device.state` carries the phone's
  signals for the policy; `timers.next` answers the next wake-up's `due_ts` and whether it is `exact`.
  `timers.tick` runs due work after Core is ready and returns the same wake fields. During startup
  it includes `startup_pending: true` for an already-due exact wake. Android retries that pass
  through the persisted job while Core starts. The core publishes `nearby.visible`, the app's
  visibility with the grace period, which Bitchat's radio
  and the multicast lock follow
- Diagnostics (see [diagnostics.md](diagnostics.md#core-api)): the health summary and recent issues
  (`diagnostics.snapshot`), an issue the platform saw (`diagnostics.record`) and clearing the issues
  (`diagnostics.clear`).
- Connect (see [people.md](people.md#connect-codes)): the user's own identifiers per account
  (`connect.self`, with the signed Bitchat verification code), the persons a scanned code matches
  (`connect.match`, on the device only), saving a scanned code as a contact card, optionally linked
  to a person (`connect.save`), and starting the 1:1 for a scanned identifier on a network
  (`connect.message`), the only one of these that goes to a network, on the user's tap
- spaces (see [chat-networks.md](chat-networks.md#discord-p1)): an account's spaces (Discord's
  guilds) with whether each is bridged, and bridging or unbridging one, which takes effect when the
  account next connects. Conversations and hub rows carry their Discord guild (ID and name), and
  hub requests take a guild filter (`space:<account>/<guild>`)

- Graph (see [graph.md](graph.md)): its state (off, on or paused) with whether it holds data, its
  source registry with each source's switch, turning it on, pausing it or turning it off with its
  data deleted, switching a source and forgetting what a source gave; a person's stories and
  statuses (with their media), local viewed state, and explicit marking seen on the network;
  the people with active stories, ordered by the newest active post, with their source glyphs,
  latest preview with its original publication time and latest unseen activity for the ring; a person's facts with their
  sources, life events, Keep in touch (star, cadence, rhythm, snooze, fine as it is), moments and
  connections with their evidence; acting on a signal (dismiss, snooze, fine as it is, confirm, not
  right); the hub's lifts, moment lines and story rings; the map's clusters per zoom band, with a
  cluster's people, each with their exact point when exact addresses found one; exact addresses
  (see [graph.md](graph.md#exact-addresses)): the next street addresses to look up, by key, the
  results the app found, the switch, the answer to the Map's one question and progress; the user's city (set from a name or a point); the whole network for the Graph page (everyone with a link, each with their circle, networks, tier, star, city and profiles, the named circles, and the links; with `unlinked`, also the people with no link, in a "No links" circle; and the user, for Show me, with their links to those people); the circles with their bridges
  and Who do I know at… (which hub search also uses); the ICS feeds (add, remove, list); hiding a person from Graph and showing
  them again; and the notification switches, with a `graph.notify` event per birthday or visitor
  announced. The core pushes `graph.changed` when Graph's state or what it shows may have changed,
  and `graph.reread_contacts` when the platform should read the phone's contacts again. Every Graph
  request answers "off" (or empty) while Graph is off. `graph.stories.changed` signals a
  story-only refresh. Story reads, views, loads and receipts accept an active `profile_id` and
  scope provider content and actions to that profile's accounts. `graph.story.load` fetches one
  known story stub when it is opened or when a failed load is retried. The viewer reports its
  current item with `graph.story.select` and passes the returned `selection` to `graph.story.load`.
  Selecting another item or calling `graph.story.clear` cancels the previous selection. For a
  selected load, Core checks the foreground and active profile before fetching from the provider.
  Instagram also checks them before starting its CDN download.
  `graph.story.prefetch` accepts one known Messenger story stub in the current viewer's profile. It uses the same exact
  media read and account pacing and lets a foreground load share the result. When the viewer
  closes, `graph.story.prefetch.cancel` cancels the work for that viewer. Both media routes
  leave local views and provider receipts to the presentation path.
  `graph.story.viewed` records local viewing. The viewer uses `graph.story.seen` with
  `automatic` for normal viewing, and without it for a deliberate Mark seen action. Core
  checks current Incognito settings immediately before an automatic provider receipt.
  For a WhatsApp status, `graph.story.seen` reports whether the exact request was submitted,
  submitted privately, unavailable, disconnected, blocked by unverified privacy, or unconfirmed.
  Submission describes the client write. WhatsApp does not confirm the author's view state here.
  Signal group entries include `group_id` in `graph.story_rings`. Pass that conversation ID to
  `graph.stories` and `graph.story.viewed` for the group scope. The group story also carries its
  author. For Signal, `graph.story.seen` checks Incognito on both automatic and explicit views,
  and withholds the receipt unless the linked account has enabled Signal story view receipts.
  `graph.connections` with the active `profile_id` includes manual relationships separately from
  inferred evidence. `graph.connection.save` and `graph.connection.remove` verify both current
  people in that profile and record only a local decision. They never start a chat.
  `graph.network` with the active `profile_id` draws the same manual edges after computing the
  ordinary inferred graph. The response marks these links with `manual` so the app can identify
  their source without publishing local relationship labels in the network payload. The response also
  includes each node's `account_ids` and display metadata in `accounts` for the account shortcuts.
  Membership comes from chat, directory, contact card, and email provenance for exact accounts
  available in that profile. File imports count toward the account that owns the import.
  An optional `circle_size` integer from −20 through +20 changes only the Graph page's inferred circle
  memberships and automatic names. Smaller values favor tighter circles on a logarithmic
  resolution scale, with membership counts determined by the inferred links. Omit it or pass 0 for
  the balanced grouping. Values outside that range are rejected. This per-request setting is
  independent of the defaults used by circle search and the Graph Circles screen.
  `graph.layout` reads a settled coordinate snapshot by a fingerprint of the profile, topology and
  layout settings. Passing coordinates saves one of up to four snapshots in Graph's private
  preferences. A missing snapshot or paused Graph returns an empty value.
  `person.profile_about` reads the local, provider-supplied About for a
  canonical person (WhatsApp About, then Matrix status, then LINE status) or exact 1:1 channel in the supplied
  profile. A current email out-of-office status (see
  [email.md](email.md#auto-replies-and-out-of-office)) from any of the person's email addresses
  comes first, joined to that About with " · ". The reply includes `remaining_ms` when a
  visible About has a freshness limit. Matrix direct chats can show status text from the receiving
  account's existing `/sync`. `person.profile_about.refresh` refreshes profile text for an exact
  Telegram, Slack, or LINE DM on the user's action. `profile.about.changed` signals a local update.

- suggested replies (see [suggested-replies.md](suggested-replies.md#core-api)): get and set the
  settings; the reply bank's status and Rebuild progress; list the candidates or every tracked
  group; the suggestions for a conversation's latest message or a typed one; pin, unpin, edit a
  pin, delete and restore a group; rebuild and clear. Each notifying message's event carries its
  notification's reply suggestions

- item texts (see [views.md](views.md#voice-notes-and-translation)): get the stored texts of a set
  of items, store a transcript, translation or original for an item, and delete one; and
  preferences: get the global or a conversation's settings, set one and clear one. The engines run
  in the platform UI code; the core only stores their results.

Starting a chat and creating a group are requests the UI sends only after an explicit tap. The core
never starts them on its own.

Message actions (see [chat-networks.md](chat-networks.md#message-features)):

- the features of a conversation: its network's name, whether it supports reply, reactions (and how
  many per person), edit (with its maximum age and number of edits) and delete for everyone (with
  its maximum age), read receipts and typing; each message carries how many times the user edited
  it;
- `channel.features` carries `customization` when the network delivered any for the chat (see
  [chat-networks.md](chat-networks.md#chat-customizations)): `theme` (`colors`, the gradient from
  top to bottom as `#RRGGBB`, `bubble_color`, `incoming_text_color`, `outgoing_text_color`,
  `label`), `use_network_theme` (false when the user turned the chat's theme off),
  `quick_reaction`, and `nicknames` from each member's identity ID to the nickname set in the chat;
- `conversation.opened_look` (`conversation_id`) tells the core the user opened a direct chat. Where
  the network offers a per-chat theme read (Telegram), the core reads it at most once a day per chat
  under the network's profile-read pacing and answers `changed`. A paced or skipped read answers
  `changed: false` without an error (see [chat-networks.md](chat-networks.md#telegram));
- `channel.features` carries `send`: whether `channel.send` delivers typed text in the
  conversation now, by the same dispatch, and `send_reason`, a sentence for the user when it does
  not ("This chat is read-only on LinkedIn.", "Not connected to WhatsApp.", "Open the SMS app to
  send a text."). `chat` only says whether the chat has chat actions; the mux assistant, LocalSend,
  KDE Connect and Bitchat take text without them. Suggested-reply chips show only where `send` is
  true (see [views.md](views.md#composer));
- `channel.features` exposes `network_block`, `network_blocked`, and `network_block_report_spam`
  for the available direct-chat block controls. `chat.blocking` accepts `conversation_id`,
  `profile_id`, and an `action` of `block`, `unblock`, or `block_report_spam`. Core checks the exact
  profile, conversation, provider recipient and signed-in account before it dispatches the action.
  It uses the connector’s result and never applies a local substitute for the provider action.
  Blocking and reporting follow each network's `block` and `report_spam` capabilities. Every
  network-side person action is paced on Meta, LinkedIn and X accounts and logged in the person's
  action history (see [safety.md](safety.md#person-actions-on-a-network)).
- `channel.features` carries `network_remove_connection`, the network's words for its remove action
  ("Remove friend"), when the 1:1 chat's other person can be removed from the account's contacts or
  friends. `chat.remove_connection` accepts `conversation_id` and `profile_id` and makes that call.
- Person actions in mux (see [people.md](people.md#hiding-blocking-and-forgetting)), none of
  which reaches a network: `person.marks` (`person_id`) returns `{hidden, hidden_ts, blocked,
  blocked_ts}`; `person.mark` (`person_id`, `mark` of `hidden` or `blocked`, `on`) sets or undoes
  a mark and returns the new marks; `person.marked` lists the Hidden and blocked entries
  (`person_id`, `name`, `avatar`, `networks`, `identities` and the marks);
  `person.unmark_identities` (`identities`, `mark`) undoes an entry whose identities belong to no
  person; `person.forget_plan` (`person_id`) returns the identities with the `origins` Forget
  removes or why each is `kept`, and the 1:1 `chats` with message counts; `person.forget`
  (`person_id`, `delete_history`) runs it and returns `removed`, `kept`, `deleted_chats` and
  `kept_hidden`; `person.actions` (`person_id`) lists the person's action history. A change
  publishes `people.marks_changed` and refreshes the hub. Hub threads carry `hidden` and
  `blocked`;
- The profile's Connect row (see [people.md](people.md#connect-and-add)):
  `person.connect_options` (`person_id`, `profile_id`) returns `options`, each with `kind` (`add`,
  `start_chat`, `phone_contact` or `open_app`), `network`, `display_name`, `account_id`,
  `identity_id`, `label`, `state` when already connected or pending, `confirm` (what happens on the
  network), `url` for `open_app`, and `name`, `phones` and `emails` for `phone_contact`.
  `person.connect` (`person_id`, `profile_id`, `network`, `account_id`, `identity_id`) runs one
  `add` or `start_chat`, paced and logged in the person's history like the other network-side
  person actions; `start_chat` returns the new `conversation_id`. `phone_contact` and `open_app`
  are done by the app and change nothing in the core.
- `channel.mention_candidates` accepts `conversation_id` and `profile_id`. It returns
  `[{id,name,handle?,avatar?}]` for joined people in that exact conversation and account,
  with an optional saved provider handle and local avatar. The IDs are opaque and usable only
  in that conversation. Unsupported and unavailable rooms return an empty list;
- `channel.send` sends text, optionally as a reply to an item in the conversation. Native
  mentions add `profile_id` and `mentions: [{id,start,end}]`. Offsets count UTF-16 code units
  in the exact sent text, with an inclusive start and exclusive end. The start points to
  `@`. The core accepts up to 32 spans and rechecks the active scope, room features,
  joined recipient and span boundaries before storing the outgoing message. The open-channel
  composer passes `opened_account_id` for user-authored text in an existing live bridge chat.
  The exact account, chat and reply target must match. This send can cross profile membership.
  In an existing GitHub thread the response includes the saved native comment item. Its `send_status` is
  `failed` for a definite failure and `uncertain` if the post could have landed without
  an exact comment ID. A confirmed ID updates the same local item;
- `channel.reactions` takes `conversation_id`, `profile_id` and the local `item_ids` of a message
  or its grouped media. It returns reaction keys, counts, known names and optional saved avatars.
  The read is scoped to the original account and conversation and excludes removed and unconfirmed
  reactions. A bucket reports when it has reactions whose actors are unavailable. The request uses
  stored evidence and produces no network action.
- `channel.thread_counts` takes `conversation_id`, `profile_id` and a bounded list of local
  `item_ids`. It returns counts keyed by root native ID for these roots in the exact conversation.
  `channel.thread_items` takes the same conversation and profile, a `root_id`, and optional
  `before_ts`, `before_id` and `limit`. It returns the parent when available, a page of synced
  replies in chronological order and whether more saved replies exist. Thread reads stay in the
  selected profile and original account and have no network side effects.
- `channel.telegram_topics` takes `conversation_id` and `profile_id` and lists the synced topics
  of the same Telegram forum, returning their local conversation IDs and titles. Canonical saved
  parent state, account and profile determine the list. It performs no provider requests.
- `channel.features` exposes `can_reply_in_thread` where the message menu can open a native
  thread from a new parent message. A provider that requires an existing mapped thread exposes
  its focused view through the synced replies and parent count.
  `channel.thread_send` takes `conversation_id`, `profile_id`, `root_id` and `text`. It checks the
  root in the local timeline and the selected bridge portal before queuing the user's explicit
  send. A missing, removed or mismatched root fails without creating a channel-level send.
  Retries keep the original root and use the same checks.
- `channel.retry_send {conversation_id,item_id,profile_id,native_send_attempt?}` retries a saved definite chat, email or GitHub failure
  on its original route. Email and GitHub require the item's current `native_send_attempt` so an
  older Retry request cannot reclaim a later failure. The method returns the same timeline item.
  Chat send and media send accept `profile_id` for the original profile scope. The open-channel
  composer passes `opened_account_id` when retrying text on that exact account and chat with
  the original submission profile. Visible outgoing items can carry `can_retry_send`
  when non-delivery was established and the item has an original submission record.
- react to an item, and remove the user's own reaction;
- edit the user's own message;
- delete the user's own message for everyone;
- mark a conversation read locally. With Incognito receipt suppression active, keep a covered
  incoming receipt for that conversation on this device. An inline notification reply can clear
  its local notification with `after_notification_reply` while the provider confirms the post;
- `channel.send_receipt {conversation_id}` explicitly sends the covered read receipt once. A
  confirmed new outgoing post can advance the exact conversation's earlier incoming receipts;
- typing started and stopped follow the Incognito typing control and provider capabilities;
- `settings.set_privacy` accepts `incognito`, `suppress_read_receipts`,
  `suppress_typing_indicators`, `receipt_banner` and `story_incognito`. Store other privacy preferences alongside
  them. `chat.set_incognito {conversation_id,show,profile_id?}` sets or clears Incognito for
  the exact chat and publishes `chat.incognito_changed`. The global and per-chat switches leave
  Hub and search visibility unchanged. Thread rows carry `incognito_option_ids` and
  `incognito_conversation_ids` in the requested scope. Conversation features report the effective
  `incognito` state, the saved per-chat `show_in_incognito` choice and `receipt_pending`;
- delete one message for me (this device only), and forward one message to another conversation;
- mute or unmute a conversation, mark it unread, and delete it (see
  [chat-networks.md](chat-networks.md#chat-actions)); the features also say which of these reach
  the network;
- send a file the app has written to a temporary path, as a photo, video, GIF, voice note, audio,
  file or sticker, with an optional caption and reply target; send a location to an exact
  conversation, with its `profile_id` and optional expected `account_id`; and list the
  stickers and GIFs the user has received (see
  [chat-networks.md](chat-networks.md#sending-media)). The features list the kinds the network
  takes, with their file types and limits. A person's "new chat" options carry the same list for
  the network's 1:1s, so the composer can offer them before the chat exists.
- share a live location where the features say `live_location`: `live.start` (conversation,
  profile, optional expected account, first point, duration), `live.update` (a new point; the core sends it only when due),
  `live.stop` and `live.list` (the running shares). A live location's start carries `live` (its
  newest point, update time, end and whether mux follows it), and each new point arrives as
  `item.changed` (see [location-sharing.md](location-sharing.md)).

Each of these is sent only after an explicit user action: a tap, or typing in the composer. A
request the network rejects answers with the network's error.

Events the UI receives for messages include typing: the conversation, the sender's name, whether
they are typing, and how long the indicator lasts. A change of Incognito arrives as a settings
event.

Every change these actions cause reaches the UI as events, like any other change.

## Compare people

`people.compare` takes `{person_ids:[integer],profile_id:string}` with at least two
distinct people and an explicit active profile. Everything is accepted while it is
active. An unavailable person or a different profile makes the request fail. The response is read-only and contains:

- `people`, in selection order, with `id`, `name`, optional `photo` and scoped typed
  `details`.
- `direct_links` with `a`, `b` and `kinds` (`kind`, `count`, `evidence`).
- `mutual_people` with `person`, `selected_ids` and supporting `links`.
- `shared_groups` with `conversation_id`, `title`, `network`, optional scoped `avatar`, `selected_ids`,
  `current_ids` and `observed_ids`.
- `shared_details` with `kind`, `value`, `selected_ids` and `matches` containing
  each `person_id` and its typed `sources` (`source`, `network`, optional `label`).
- `places` with `person_id` and `places` in the person Map place shape.
- `graph_projection_limited`, true when a group, item or shared company value
  covers more than 50 eligible people and is omitted from pairwise link projection.
  Group and shared-detail selection counts remain complete.

`people.compare_candidates` takes `{profile_id:string,query:string,include_ids?:[integer]}`
and returns a bounded list of eligible people in the same active profile. Results include
the scoped name and locally available photo, when present, plus source network IDs for
the picker. The query can also find a saved Google Photos name with no chat. Names and
aliases visible to the active profile use the same bounded typo tolerance as Hub search.
Exact and prefix matches rank ahead of typos. Email addresses, phone numbers and
handles use literal text matching. The same visibility rules govern requested selection IDs and the final comparison. When
`include_ids` is supplied, the lookup is limited to those selection IDs. With the Graph
Google Photos source enabled, Map can show city-level tagged photo evidence from
that profile. It reports photo counts and the most recent tagged photo date.

`people.compare_photos` takes the active profile and complete selection
(`{profile_id:string,person_ids:[integer]}`) and lazily reads photos shared by
every selected person. Optional `preview` selects one cover. Optional `zoom`
and `south`, `west`, `north`, `east` select Map stacks, and `cells`
restricts gallery reads to the chosen stacks. Gallery pages take `cursor`
and `limit` and return `{enabled,photos,total,next_cursor?}`.
The Google Photos account must be enabled and in the active profile. Matches use
named Takeout tags or accepted phone-library links through eligible identities.
An exact local media match counts once across both indexes. Only selected people are
returned with the photo. The cover prefers a local image with only the two selected
people when two are selected. Map uses saved coarse coordinates. The gallery never
starts an import or obtains remote media. Graph drawing settings do not control it.

Membership and matching IDs are distinct selected people. Compare restricts each evidence
source to the requested profile before constructing links or returning values. It does
not fetch provider data.

## The `ingest` API

Native platform code that is not part of the Go core (the macOS Swift helper and Android Kotlin
code) delivers its data through `ingest`. An ingested item enters the store along the same native
source path as email, so it is grouped into persons and deduplicated like any other item.

Native address books arrive through `contacts.device_sync` (see [contacts.md](contacts.md)): the
platform sends every contact (key, name, phones, emails, thumbnail) with the region its phone numbers
are read in, and the core makes the contact cards match that list exactly, removing the rest.

<a id="inbox-follow-ups"></a>
## Matters

Matters retain their stored Inbox Follow-up records, history, and `followups.*`
API identifiers. One Matter can have multiple exact evidence connections. The
same chat or message can connect to multiple Matters with distinct ongoing goals.
Normal interactive and incoming Mux AI turns use the same scoped tools:
`mux.search_matters`, `mux.get_matters`, `mux.create_matter`, `mux.update_matter`,
`mux.find_matter_tracking`, and `mux.update_matter_tracking`. Matter creation
and update accept verified Tracking connections through `add_links`. Tool reads
and writes recheck the current access, account, evidence and Matter revision.
Matching title or text alone does not authorize an update.

The incoming trigger uses the standard Mux AI turn and reply history. Core
supplies bounded typed input as untrusted data to its shared prompt. It binds
the exact active profile, selected provider/model approval and eligible source
revisions, and enforces the incoming local-action allowlist on each tool call.
Recorded inputs and outcomes attach to that turn. Open and preview recheck the
exact source's current access. Source, recognition and approval provenance stay
distinct from the assistant's text. A tool cannot claim an applied change without
a valid receipt. External and higher-risk actions require an explicit user
request and normal approval.

`followups.list` returns active rows by default or closed rows with `bucket: "past"`.
It accepts `query`, `account_id`, `network`, `unread_only`, `limit`, and the paired
`before_ts` and `before_id` cursor. Active sorts by `activity_ts`; Past sorts by
`closed_ts`, both descending with descending ID as tiebreaker. Search covers the
manual title and progress. Account and network filters match the same authorized
source. Manual rows have `unread: false`.

`followups.linked` returns the active Matters with at least one currently eligible chat or
email attachment. Each row includes `id`, `revision`, `title`, `next_action`,
`activity_ts`, and distinct `conversation_ids`. The IDs come from exact, currently authorized
sources or saved chat, message or email links. Person, calendar and tracking links do not place
a Matter in a chat. The result omits Matter history, source contents and unavailable links.

`followups.get {id}` returns detail. `followups.create {title, conversation_id?, item_id?}`
creates a row and can attach one exact live chat or message. `followups.command
{id, revision, text, conversation_id?, item_id?}` accepts manual changes and
returns `{followup, clarification?}`. `followups.dismiss {id, revision}` closes a
row. The optional `profile_id` asserts the active profile. Every RPC is scoped
to that profile, including Everything as its own scope.

Rows carry `id`, `revision`, `title`, `status`, `progress`, `due_ts`,
`activity_ts`, `closed_ts`, and `unread`. Evidence contains `conversation_id`,
`item_id` (zero for a chat), `title`, `account_id`, `network`, `ts` and an
optional signed native `link`. Timestamps are Unix milliseconds; a due date uses
the local calendar date. Detail includes evidence and history entries
`{revision, ts, text}`. Source lookup checks current membership, account, exact
item ownership and Incognito. Inaccessible evidence is omitted.

`followups.tracking_candidates {query?, limit?, profile_id?}` lists existing, eligible delivery
and flight targets for the active profile. `followups.attach {id, expected_revision, link,
remove?}` can connect or disconnect one of those `tracking` targets. Its `id` binds a local
Tracking source and its `conversation_id` opens the current card. The target and its evidence
are checked again when attaching and opening, including after Tracking merges duplicate chats.
Device Sync never carries the local connection or its identifiers.

A committed mutation publishes `followups.changed {id, profile_id}`. Edits
require the current revision; a stale edit reports “follow-up changed; reload and retry”.

### Contact profile refresh on open

`person.profile.open {person_id, profile_id}` runs the connected profile refresh for
exact linked chat identities in the active profile. It keeps the account-and-identity
cooldown and existing exact LinkedIn profile check. It returns the profile person ID
if the exact check resolves to a regrouped contact. The regular cached person read
continues to render while this request runs.

### Earlier messages in a person chat

`person.history.pull {person_id, profile_id, mode, before_ts?, before_id?, empty?}`
works only on exact linked routes in the active profile. `initial` can check
a zero-cache source once. `earlier` checks unexhausted routes whose cached
frontier the local timeline has reached. `retry` checks failed routes only.
Earlier and retry requests identify the oldest loaded row by timestamp and
cursor ID, or set `empty: true` when no row loaded. Old clients without a mode
receive initial behavior. The result includes `supported`, `more`, legacy
`more_mail`, `failures` and `busy`. More indicates a route can still be
checked, including an unverified frontier. Provider exhaustion is distinct
from an empty checked page. `person.timeline` only reads the local store. With
`require_person: true`, the request checks that the person exists and that the
profile can open an archive-only contact before reading the page in that same
snapshot. A missing or inaccessible person returns `no such person`.

<a id="analyzer-readback"></a>
### Background processing settings and historical readback

- `analyzer.status {profile_id?}` reports the active profile's permission
  generation, automatic processing setting, daily call count and limit, runtime
  availability, and reason. Reasons include `disabled`, `runtime_unavailable`,
  `incognito`, `host_conditions_unknown`, `device_in_use`, `device_asleep`,
  `device_memory`, `device_power`, `device_thermal`, and `eligible`.
- `analyzer.set_enabled {profile_id, generation, enabled}` changes the local
  active profile's background setting and returns its status. The write checks
  the current profile and generation. The setting can be saved while the
  model is unavailable. Incognito always prevents collection and inference.
- `analyzer.reviews {profile_id?}` returns up to 50 visible proposals from
  the 100 most recent staged records. Inaccessible, changed, or missing sources
  and stale update targets are omitted. `analyzer.changed {profile_id}` signals
  a settings or queue change and batch activity.

<a id="analyzer-review-commands"></a>
### Historical Analyzer review and evaluation

Existing records keep their original scoped readback and review behavior.
The earlier decision protocol is retained for historical records and offline
evaluation. New incoming inputs use the standard Mux AI turn above.

`analyzer.reviews` includes an opaque `review_revision` for each exact staged
proposal. `analyzer.resolve {profile_id, item_id, review_revision, text}`
returns `{followup?, clarification?}`. Use `accept` for a validated Create or
Update, `create: <title>` to resolve an ambiguous Review, or `dismiss` to
consume the proposal without creating a Follow-up. A stale review or an
inaccessible source fails. Resolve inside one Store transaction with the
active profile, exact evidence, scope, and update target revision rechecked.
Accept writes an ordinary local Follow-up/history entry. Existing undo for
the last edit applies to an accepted update. The commands cannot send,
grant consent, or set a reminder.

`analyzer.activity {profile_id?, preview_sources?}` returns `{waiting?, entries, running, can_run_now}`. Waiting
contains `reason`, `pending` and `next_eligible_ts` where meaningful.
Entries are newest first and contain `id`, `ts`, `phase`, `reason`,
`model_invoked` and `evidence`. Reasons are fixed symbolic outcomes.
Activity is capped at 48 records per active profile. Evidence is omitted
after loss of exact source access. `preview_sources` requests bounded plain-text source
excerpts for model dispatch records with currently verified original evidence.
`audited_input` identifies dispatch evidence selected in recorded candidate order. Each
`preview` is a source excerpt up to the audited input size and the display limit.
`analyzer.changed` refreshes retained processing status and records.

`analyzer.run_now {profile_id}` requests one immediate arrival batch and
returns a fixed `reason`. The active profile, verified host runtime, device
constraints, budget and single-run reservation apply. The user action can
run on an interactive device and skips only the automatic timing window.

`analyzer.eval_preview {profile_id, activity_id}` returns the recoverable
evidence and context of an authorized arrival-batch model dispatch and an
opaque revision for the review. `analyzer.eval_export {profile_id, activity_id,
eval_revision, source_ids, include_context?}` rechecks the exact revision and
returns a versioned local eval scenario with only selected rows, optional
reviewed Follow-up summaries, and local scenario identifiers. No provider
configuration is included. The local macOS host's `analyzer.eval_replay`
requires one explicit request with the selected provider ID, exact saved
model and reviewed scenario. It makes a single model-only call with no
assistant tools or proposal staging. Its result is aggregate. Managed evals
can include a fixed `failure_detail` and `response_path`, or
`rows_reordered` when otherwise valid rows arrive in a different order.
A refusal or a stream with inconsistent or multiple assistant text sections
fails validation before the Analyzer array is decoded. A managed ChatGPT
replay can set `framing: "raw-array-v1"` to request bare-array formatting in
the transport instructions. The result records this opt-in framing version.
Omit it for the original request with the same prompt and validator.

`analyzer.eval_candidate_replay` is a separate opt-in local Mac request for
the same selected ChatGPT account, saved model, reviewed scenario and
`raw-array-v1` framing. It requires
`candidate_template {base_prompt_sha256,rubric}`. The digest must match the
production render of this exact scenario. The plain-text rubric is bounded
to 2 KiB and inserted before the production output-field rules. Evidence,
optional context and the strict decision validator remain those of the
baseline scenario. The result includes `base_prompt_sha256`,
`candidate_template_sha256` and the candidate `prompt_sha256`. The call
uses no tools or live actions, never persists a prompt and rejects a stale
digest or invalid rubric before contacting the provider.

### Interactive Matter thread

Interactive Matter chat starts with `followups.turn {profile_id,id,text}`
and returns `{turn_id}`. The `followups.turn.stage` event identifies the profile,
Matter and turn and carries a state and label. Terminal states are `completed`,
`cancelled`, `failed`, and `capped`. A Matter chat does not create approval cards
or pending reviews. `followups.pending_review {profile_id,id}` returns `null`
for older clients. If a tool requires a review, it returns `review_outside_matter`
without dispatch. The timeline records that outcome and explains where to review
the action. Ordinary Mux AI retains its approval flow. Old approval IDs can
identify historical requests and outcomes only. Matter timeline changes use
`followups.changed`. A verified saved status transition to `done` is a timeline
`update` with `status: "matter_resolved"`.

The active index and selected Matter are quoted model context. The current
submitted user text supplies authority. The foreground assistant can call
`mux.get_matters` for exact IDs and `mux.search_matters` for bounded summaries.
In a targeted thread `mux.update_matter` stays on its exact ID and revision.
It accepts local field, status and link edits from that thread without a separate
approval. Omit unchanged fields. `add_links` takes up to eight exact typed chat,
message, email, person or event IDs. Message and email links also require the
conversation ID. Core revalidates the same sources before saving fields and links
together. Tracking changes, notifications and external actions continue under
their existing grants and policies.
`followups.turn_prompt {profile_id,id,turn_id}` reads the latest dispatched
context projection for that exact retained interactive turn. It returns
`{available,template?,summary_ids?}`. The template is the exact versioned
Follow-up instruction fragment. Summary IDs reflect the supplied active index.
The Core retains this projection in memory and revalidates the target and all
summary IDs before disclosure. Full prompts, source text and model reasoning
are excluded. Once the projection expires or cannot be revalidated, it is
unavailable.
