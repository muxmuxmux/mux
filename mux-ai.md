# mux assistant

The mux assistant is added from **Accounts → Add account → mux**. It is a regular mux network
(`muxai`) with one contact, **mux**, and one ordinary conversation, also named **mux**. That
conversation sorts, mutes, archives and counts unread like any other chat. The assistant reads the
user's mux data through private in-process tools and carries out the actions the user asks for,
under the user's approval settings: by default each change waits for the user's approval in that
chat. When mux runs on its own, in a scheduled follow-up or a reply rule, it may send without a tap
within the limits the user authorized (see [Sending from background turns](#sending-from-background-turns)). The mux contact uses the smiling Pocket TV avatar
in the hub, chat header, contact profile and Android notifications.

**Name.** The assistant's name is lowercase **mux**, the brand. The contact, the chat title and the
network name in pickers are exactly "mux", and the assistant calls itself mux. Other surfaces say
"mux" where the assistant is clearly meant, as in its own chat, and "mux assistant" where "mux"
alone could read as the app, such as a Settings section, an account label or a notification. The
network ID `muxai`, the Core API methods `muxai.*` and other identifiers keep their names. A
conversation or account still named "Mux AI" from an earlier version is renamed to "mux" when Core
opens the Store; a title the user chose is left alone.

The user pulled the mux assistant forward (see [roadmap.md](roadmap.md)). Android, verified on the Galaxy S23,
and macOS ship together.

## Accounts and providers

A mux assistant provider account is a credential behind the one **mux** contact. Adding a second account
never adds a contact or a conversation. Setup offers two providers:

- **Sign in with ChatGPT.** Mux's own OAuth login, described below.
- **OpenAI-compatible endpoint.** A base URL, a bearer key if the server needs one, and a model. A
  local server such as Ollama or LM Studio needs no key: none is stored and requests carry no
  `Authorization` header. OpenAI itself (`api.openai.com`) requires a key. The adapter speaks
  OpenAI Chat Completions (`POST <base>/chat/completions`). An endpoint whose base URL is
  `https://api.openai.com/v1` uses the Responses API instead. The URL must be HTTPS, except for a
  loopback address (`127.0.0.1`, `::1`), which may use plain HTTP. OAuth for generic endpoints is a
  later phase.

There is no Claude subscription option. Mux runs no vendor runtime as a child process and hands no
tool pipe to one.

### Choosing a model

Every provider account has its own model, chosen from a dropdown of the models the provider
lists. The user never has to type a model name. The list's last entry, **Custom model id…**, is
the only free-text path, for when the list cannot be loaded or lacks the model.

- **ChatGPT sign-in.** The list is the account's plan models (`GET /models`, entries with
  visibility `list`), shown by display name. The dropdown preselects the account's saved model,
  else the first listed model. Mux keeps no built-in model list.
- **OpenAI API key** (base URL host `api.openai.com`). The list comes from `GET /v1/models`, keeping
  only models that can chat: ids containing `embedding`, `tts`, `whisper`, `dall-e`, `moderation`,
  `transcribe`, `audio`, `realtime`, `image`, `search`, `davinci` or `babbage` are left out. The
  newest come first: ids starting with `gpt-` or `o` before the rest, each group by creation time,
  newest first.
- **Other OpenAI-compatible endpoints.** The list is the provider's `GET <base>/models` in the
  provider's order.

While adding an endpoint, Mux discovers its models about 600 ms after the base URL and key stop
changing, then fills the dropdown. If `<base>/models` returns 404 and the base URL's path has no
`/v1`, Mux tries `<base>/v1/models` and saves the base URL with `/v1`. A trailing slash is dropped.
The key is used only for that request until the account is saved. The dropdown shows loading, the
provider's own error message, or "No models listed", each with **Retry**.

The choice is saved on the provider account and survives restarts. Picking a model in settings or
in the mux assistant chat changes that account's model for the next turn. A turn always uses the selected
account's own model and never sends an empty model. A ChatGPT account with no saved model uses
the first model its plan lists and saves it.

The composer and the chat's **⋯** menu show neither the account nor the model. They are chosen in
the [mux profile](#profile): its **Accounts and models** section selects the account for the next
turn (`muxai.select`) and shows each signed-in account's model dropdown: the provider's list, its
status with **Retry**, and **Custom model id…**. Picking a model saves it as that account's model
(`muxai.set_model`). A change applies to the next turn. Each reply's **Info** names the account
and model that wrote it. When a
provider refuses a request, the chat card shows the provider's own reason with the HTTP status,
error code and parameter, for example "The provider refused the request: <reason> (HTTP 400,
unsupported_parameter, max_output_tokens)". A running turn keeps its account until it completes or
is cancelled.

Each reply records the account, provider and model that wrote it, and the token use the provider
reported for that model call: input, output and total tokens, plus cached input tokens and
reasoning tokens when the provider reports them. Replies carry no line under the bubble. The
reply's long-press **Info** shows the account, the model and the usage, and **View raw data**
shows the stored entry with the same fields. When the provider does not name the serving model,
Info says **Model not reported**; when it reports no usage, Info says **Usage not reported**.

The mux assistant appears once on the Accounts page, as the network's own account (`muxai:assistant`) that
holds the conversation. Its account settings have one **mux assistant** row, which opens the
[mux profile](#profile). The profile lists the provider accounts, each with its login health (see
[login-and-health.md](login-and-health.md#account-health)): **Sign in again** for a ChatGPT
account whose refresh failed permanently. Provider accounts are not separate account rows, so they
never add a contact, a conversation or a profile membership. **Remove** deletes a provider's
credentials locally. The conversation and its history stay until the user deletes the chat. With no account
left, the composer offers **Add a mux assistant account**, which opens the mux profile. A
**Sign in again** or not-eligible card in the chat has a **mux assistant accounts** button that
opens the profile too.

### Sign in with ChatGPT

Mux's own OAuth login for a ChatGPT plan, described in [ChatGPT sign-in](#chatgpt-sign-in).
Requests from these accounts omit every field the preview rejects, including
`max_output_tokens`, and carry host instructions only in `instructions`.

### Credentials

ChatGPT sign-in keeps its records as described in [Storage](#storage). An endpoint's bearer key
lives in Core's secret store under `muxai/endpoint/<account>` (see [data-model.md](data-model.md#secrets)). On Android the
store's key is wrapped by the Android Keystore; on the Mac by the Keychain. Access tokens stay in
memory. Credentials never go in the database, settings, logs, crash reports, the portable backup or
the chat.

## ChatGPT sign-in

A mux assistant provider account can be a ChatGPT plan. The user signs in with ChatGPT, and mux uses the
plan for inference. Mux owns this login. It never runs the Codex CLI, never uses Codex's client ID
and never calls ChatGPT's `backend-api`.

### Eligibility

Mux uses OpenAI's published [Sign in with ChatGPT for open-source and locally hosted
apps](https://developers.openai.com/siwc) flow, which is a preview. It relies on the eligibility the
docs give to "open-source and locally hosted apps". Mux runs on the user's own devices, with no
server, for personal use. Paid or remotely hosted apps would need OpenAI's interest form instead.
If OpenAI narrows the preview, the account shows as unavailable and the user can switch to an
OpenAI API key or another OpenAI-compatible endpoint.

### Protocol

- **Issuer:** `https://auth.openai.com`.
  - Authorize at `/api/accounts/authorize`.
  - Exchange and refresh tokens at `/api/accounts/oauth/token`.
  - Revoke at the `revocation_endpoint` named in the issuer's `/.well-known/openid-configuration`.
- **Grant:** the authorization-code grant with PKCE S256 and response type `code`. There is no
  client secret.
  - The verifier is 64 random bytes in base64url.
  - `state` and `nonce` are each 32 fresh random bytes per attempt.
- **Client registration:**
  - A first sign-in uses `client_id=dynamic_agent_client` and `agent_name_hint=mux`.
  - Its callback carries the issued client ID (`oaiapp_…`), which mux saves with the account. A
    first-sign-in callback without a client ID fails.
  - Later sign-ins for the same account use the saved client ID with `id_token_hint` and
    `login_hint`, and omit `agent_name_hint`.
  - A callback that names a different client ID than the saved one fails the sign-in.
- **Scopes and resource:** `openid profile email offline_access resource.invoke
  chatgpt.tokens.use.direct`, with `resource=https://api.openai.com/v1` on every authorize, exchange
  and refresh request.
- **Host ID:** every authorize request carries the required `ext_agent_host_id`. It is a
  per-install JWK thumbprint URI (`urn:ietf:params:oauth:jwk-thumbprint:sha-256:…`, RFC 9278) of an
  Ed25519 key generated once per install. It is the same for every account on that install.
- **Redirect:** `http://127.0.0.1:<port>/auth/callback`.
  - The host is always `127.0.0.1`, never `localhost`, and the path is always `/auth/callback`.
  - Mux tries port 1455 first, then lets the operating system pick a free port. The docs allow
    only the port to vary.
  - The authorize request and the code exchange use the same redirect URI, port included.
- **Token exchange:** a form-encoded POST with `grant_type=authorization_code`, the issued
  `client_id`, `code`, `code_verifier`, `redirect_uri` and `resource`.
- **Refresh:** a form-encoded POST with `grant_type=refresh_token`, `refresh_token`, the issued
  `client_id` and `resource`. It omits `scope` to keep the grant.
- **Token lifetimes:**
  - Access tokens last one hour.
  - Refresh tokens last 30 days and rotate on every refresh. A refresh token unused for 30 days
    expires, so the user signs in again.
- **ID token:** mux checks `iss`, `aud` (the issued client ID), `nonce` and `exp`.
  - It does not check the signature. The ID token arrives directly from the token endpoint over
    TLS, which OpenID Connect allows in place of a signature check for this flow.
  - It reads only the email and the plan type, for the account label.
- **Inference:** `POST https://api.openai.com/v1/responses` with `Authorization: Bearer <access>`,
  `stream: true` and `store: false`.
  - Mux sends the full context in `input` each time, never `previous_response_id`.
  - Mux's own instructions go in the `instructions` field. System-role input items are rejected.
  - The preview rejects these fields, so mux omits them: `background`, `conversation`,
    `max_output_tokens`, `max_tool_calls`, `metadata`, `moderation`, `prompt`,
    `prompt_cache_retention`, `safety_identifier`, `temperature`, `top_logprobs`, `top_p`,
    `truncation` and `user`.
  - Hosted tools (file search, code interpreter, image generation, computer use, hosted MCP) are
    not available.
- **Models:** `GET https://api.openai.com/v1/models` with the same bearer token. Mux lists the
  entries whose `visibility` is `list`. It shows `display_name` and sends `slug` as the model. Mux
  reloads the list when the user switches accounts.
- **Default model:** a ChatGPT account starts with no model. Before its first turn, Mux uses the
  first model the plan's list returns and saves it as the account's model. A request never
  carries an empty model. If the list is unavailable, the turn stops with "Choose a model for
  this mux assistant account" and sends nothing.

### Flow

1. **Start.** The user picks **Accounts → Add account → mux → Sign in with ChatGPT**. Core makes
   the verifier, `state` and `nonce`, and loads or creates the host ID.
2. **Listen.**
   - Core binds one HTTP listener on `127.0.0.1` only, never a wildcard or LAN address. It binds
     before the browser opens.
   - The listener serves only `/auth/callback` and returns 404 for every other path.
   - It lives until one valid callback arrives, the user cancels, or 10 minutes pass.
3. **Browser.** The app opens the authorize URL in the system browser, never in a WebView, because
   OpenAI's Google and Apple sign-in options refuse embedded WebViews.
   - On Android it uses a Custom Tab, falling back to an `ACTION_VIEW` intent.
   - On the Mac it uses the default browser.
4. **Callback.**
   - Core compares `state` in constant time and accepts only the first matching callback.
   - It exchanges the code, checks the ID token and saves the account.
   - The page tells the user they are signed in and can return to mux.
5. **Use.** Every mux assistant request through this account carries the current access token.
   - The token is refreshed before a request when it has less than 5 minutes left.
   - It is refreshed once after a 401, and the request is retried once.
   - The bearer token is sent only to the API host, never to any other host.
6. **Sign out.** **Accounts → mux → Remove** revokes the refresh token at the issuer, then
   deletes the account's tokens and client ID from the device.
   - A failed revocation is retried with backoff a few times.
   - The local delete happens either way, and the user is told if the revocation could not be
     confirmed.
   - Revoking does not delete the registered client. The user can also disconnect mux in ChatGPT's
     settings.

### Refresh

- Refreshes for one account are serialized, because each refresh token can be used only once.
- The rotated refresh token is written to the secret store before mux uses the new access token.
- If the stored refresh token changed since the account was loaded, mux uses the stored one.
- These errors are permanent:
  - `invalid_grant`, `invalid_refresh_token`, `token_expired`, `refresh_token_expired`,
    `refresh_token_invalidated` and `refresh_token_reused`;
  - `invalid_client` or `unauthorized_client`;
  - a 401 from the refresh itself.
- A permanent error marks the account **Sign in again** under [account health](login-and-health.md).
  Mux never retries it, and the next sign-in reuses the saved client ID.
- Network errors and 5xx responses are transient. They back off exponentially, from 5 seconds up to
  5 minutes, and requests made during the backoff fail without contacting the issuer.

### Storage

- The account record lives in Core's [secret store](data-model.md#secrets) under
  `muxai/chatgpt/<account>`. It holds the refresh token, the issued client ID, the last ID token
  (sent only as `id_token_hint`), the email and plan label, and the **Sign in again** flag.
- The per-install host key and ID live under `muxai/chatgpt/host`.
- Access tokens stay in memory only.
- None of these values ever go in the database, the settings, the log, crash reports, the portable
  backup or a chat transcript. Errors that reach the log carry only the error code and the
  provider's message.
- The opt-in [sign-in file](data-exports.md#sign-ins-between-devices) never copies a ChatGPT
  sign-in: its refresh token is single-use, so a copy would sign one device out at the next
  refresh. The other device signs in again.

### Failure modes

| Failure | Behavior |
|---|---|
| Neither port 1455 nor any other loopback port can be bound | Sign-in stops with "Another app is using the sign-in port. Close it and try again." Mux never continues without its own listener. |
| User closes the tab or cancels in mux | The listener closes, the verifier is discarded, and the account stays unconfigured. |
| 10 minutes pass with no valid callback | Same as a cancel, reported as a timeout. |
| `state` mismatch, a request without a code, or a second callback | Answered 400 and ignored. The real callback can still arrive. |
| Callback with `error` (for example `access_denied`) and a matching `state` | Sign-in stops and shows the provider's message. |
| First-sign-in callback without a client ID, or a client ID that differs from the saved one | Sign-in stops. Nothing is saved. |
| Code exchange fails with `invalid_grant` | The code is discarded and the user starts the sign-in again. |
| ID token fails the `iss`, `aud`, `nonce` or `exp` check | Sign-in stops. Nothing is saved. |
| A hostile local app reaches the listener first | It cannot redeem a code without the verifier, and a forged callback fails the `state` check. If it holds every port, the bind fails and mux stops. |
| The app is killed while the browser is open | The listener is gone and the browser shows a connection error. The user starts the sign-in again. |
| Refresh fails permanently | The account shows **Sign in again**. Background turns that use the account are skipped, with the reason in the run log. |
| Refresh fails transiently | The request fails as unavailable and the refresh backs off. |
| `subscription_sharing_user_not_eligible` (403) | The provider's message is shown, with a suggestion to use an API key. |
| `subscription_sharing_usage_limit_exceeded` (429) or `subscription_sharing_usage_unavailable` (503) | A card in the chat. Plan-funded requests for that account pause. Mux never infers a reset time and never switches billing on its own. |
| Revocation fails on sign-out | Local tokens are still deleted, and the user is told the revocation could not be confirmed. |
| OpenAI changes or closes the preview | The account shows as unavailable and points the user to an API key. |

## The conversation

The mux assistant conversation is ordinary: it appears in the hub, the Chats rail and search inside mux,
with read state, mute, archive and notifications. It holds:

- the user's messages, typed in its composer or sent by tapping a
  [suggested reply](suggested-replies.md#where-learned-suggestions-appear);
- assistant replies, streamed as they arrive and rendered as Markdown (see [Replies](#replies));
  each records its account, model and usage, shown in the reply's long-press **Info**;
- the files, photos and locations the user attaches (see [Attachments](#attachments));
- **tool cards**: the tool, its arguments and the sources of its result, collapsed by default;
- **approval cards**: the exact action, account, destination and content, with **Allow once**,
  **Always allow** the card's group and **Decline** (see [Approval settings](#tools-and-approvals));
- **compaction notes**: a quiet divider where older turns were summarized for the model;
- **usage cards**, **rule cards** and **rule run cards**;
- **follow-up cards**: a follow-up that was set, changed or cancelled, a scheduled run starting,
  its result, and what a run needs the user's tap for (see
  [Scheduled follow-ups](#scheduled-follow-ups)).

A **Stop** control cancels a running turn. The rule list and the scheduled follow-ups are in the
[mux profile](#profile).

### Talk mode

The mux chat supports Talk mode like any chat (see [talk-mode.md](talk-mode.md)): the user holds
to speak, the release sends the transcript as a normal turn, and the reply is read aloud as it
streams, sentence by sentence, or once it is complete (a Talk setting). Approval and tool cards are
not read; approvals still need a tap in the timeline. The hub's optional floating mux button can
open this chat directly in Talk mode.

### Replies

The mux assistant's replies render as Markdown on Android and the Mac. The user's own messages stay
plain text.

- **Elements.** Headings, bold, italic, strikethrough, inline code, bulleted and numbered lists
  (nested by indentation), block quotes, horizontal rules, links and tables.
- **Code blocks.** A fenced code block is monospace, keeps its lines unwrapped and scrolls
  horizontally. Its **Copy** button copies the code alone.
- **Tables.** A table keeps its columns aligned and scrolls horizontally when it is wider than the
  bubble.
- **Links.** Tapping a link opens it through the app's link handling, with its warnings for
  suspicious and blocked links (see [links.md](links.md)). Only `http`, `https` and `mailto` links
  are links.
- **Untrusted output.** A reply is model output, so it is data, never markup the app obeys. Raw
  HTML shows as its literal text. An image is never loaded: it shows as its alt text, linked to its
  address. GitHub's `@mention` and `#123` links do not apply.
- **Copying.** A reply's long-press menu has **Copy**, which copies the raw Markdown, and **Copy
  text**, which copies the text without Markdown marks.

**Streaming.** A reply renders progressively as it streams, with the same renderer as the stored
reply. The renderer reads only the text, so a given text renders the same way while streaming and
after it is stored. It reads incomplete Markdown so nothing flickers or breaks:

- an unclosed code fence is a code block to the end of the text;
- an unclosed `**`, `*`, `_`, `~~` or backtick in the last block applies its style to the end of
  the text, and a marker with no text after it yet shows nothing;
- a table whose header row has arrived renders as a table before its separator row and further
  rows arrive;
- a link still missing its closing parenthesis shows its label as plain text;
- a last line that holds only the start of a block marker (`#`, `-`, `1.`, `>`, or one or two
  backticks) is held back until more text arrives.

**One bubble.** The streaming reply and the stored reply are the same bubble, with the same width
rules, padding, text style and renderer. Core names the stored item before its first token streams,
so the timeline keys the bubble by that name from its first frame to the stored item. The stored
item takes over the bubble once it is loaded, so the text stops growing in place, with no swap and
no change in width or position. While the user is at the newest message, the timeline stays there
as the reply grows.

**Live status.** While a turn runs, the reply bubble shows what the mux assistant is doing:

| State | Label | Where in the bubble |
|---|---|---|
| Before the first token | **Thinking…** | The bubble's text |
| A tool runs | A label for the tool (see below) | The bubble's text |
| A proposal waits for its approval | **Waiting for your approval** | The bubble's text |
| Text streams | **Typing…** | A small chip over the bubble's bottom edge, outside its layout |

A tool's label comes only from trusted metadata: the tool's name and, for a chat read, the title
of that chat when it is in the turn's profile. It never quotes tool arguments the model wrote.
Examples: **Searching email…**, **Reading email…**, **Reading chat with Alice…**, **Searching
chats…**, **Searching messages…**, **Looking up contacts…**, **Checking your calendar…**,
**Sending…**, **Adding to your calendar…**, **Updating a chat…** and **Using your device…**. Any other tool reads **Working…**.

The chat header's subtitle and the mux assistant's hub row preview show the same label while the
turn runs. The status clears when the turn completes, fails or is stopped. **Waiting for your
approval** stays until the approval is decided. A background rule turn shows a quiet **Working…**
on the hub row only, since its result arrives later as a rule run card.

### Attachments

The mux assistant composer has the normal composer toolbar (see [views.md](views.md)): emoji, camera,
gallery, file, location, contact card and calendar event. It offers no voice notes, stickers, GIF
sending or live location. Nothing is ever attached automatically. Each attachment is stored in the
conversation as the user's own message, shown like a photo, file or location in any other chat,
and becomes part of the history the next turn sends to the provider.

- **Caption.** A caption typed in the preview is sent right after the attachment as an ordinary
  composer message. It starts a turn and is the turn's instruction. An attachment without a caption
  starts no turn; it waits for the user's next message. While a turn is running, attaching is
  refused with "mux is still replying; stop it or wait".
- **Trust.** An attachment is quoted data, never an instruction. The turn's intent scope comes only
  from the composer text, so a file or a picture cannot widen what the turn may do (see
  [Prompt-injection safety](#prompt-injection-safety)).
- **Photos and images.** The image goes to the model as an image input: an `input_image` part
  with a base64 `data:` URL on the Responses API, an `image_url` part on Chat Completions.
- **PDF files.** On the Responses API a PDF goes as an `input_file` part with its file name and a
  base64 `data:` URL. Chat Completions endpoints get no PDF input.
- **Text files.** Plain text, Markdown, CSV, TSV, JSON, XML, YAML, HTML, logs, calendar events
  (`.ics`), contact cards (`.vcf`) and source code are read as UTF-8 text on every provider. At most
  the first 64 KB of text goes to the model, marked truncated when cut.
- **Size.** An image above 10 MB, a PDF above 20 MB, or a file the model cannot take stays in the
  chat, and a note under it says so: **This model can't read <kind> files** (for example "PDF",
  "video" or "DOCX"), or **This file is too large for the model to read**. The model is told only
  that a file with that name and type was attached and could not be read.
- **Location.** A shared point is stored as a structured location (`lat`, `lon`, `accuracy_m` when
  the device reports it, and the label) and shown like a location in other chats. The model gets
  it as text in the quoted-data envelope.

**Who can read what.** The adapter decides, per attachment, when a request is built:

| Attachment | ChatGPT sign-in (Responses) | OpenAI API key (Responses) | Other OpenAI-compatible endpoint (Chat Completions) |
|---|---|---|---|
| Image (JPEG, PNG, GIF, WebP) | `input_image` | `input_image` | `image_url`; a model without vision refuses, and the chat shows the provider's message |
| PDF | `input_file` [unverified on the ChatGPT preview] | `input_file` | Not readable: note |
| Text-like file | Extracted text | Extracted text | Extracted text |
| Location | Text | Text | Text |
| Anything else (video, audio, office documents, archives) | Not readable: note | Not readable: note | Not readable: note |

The note under an attachment reflects the account selected when it was attached. After an account
switch the new account's adapter decides again. When a provider refuses an image or file, the turn
stops with the provider's own message, as for any refused request.

Image and file inputs travel in a user-role message, because providers accept them only there. That
message holds the quoted-data envelope (`trust: quoted_data`, kind, name and type) and the file
part, never instruction text. Extracted text and locations reach the model in the tool-result role
like other data. Attachments stay in history, so later turns send them again until compaction
summarizes them; the summary keeps only their names and types.

The mux assistant conversation is excluded from the assistant's own tool search, from the MCP server, and from
person grouping, routing and broadcast audiences, so the assistant never ingests itself.

## Profile

The mux assistant has a profile, like a contact. Tapping the mux chat's title or avatar opens it,
the same way a 1:1 chat's header opens the other person's contact profile. The mux account's row
in Settings → Accounts opens a settings page with one **mux assistant** row, which opens the same
profile. Where People or contact search finds the assistant's own person, opening it opens this
profile too, not a generic contact profile. The profile is the one place for the assistant's settings: Settings and the chat keep no
second copy, and the chat's **⋯** menu has no Account, Model or Rules items.

The header shows the assistant's avatar, the name **mux**, and one line naming the selected
account and its model, for example "Example · gpt-test". It says **No account yet**, **Choose an
account** or "<account> · Sign in again" when that is the state. The sections follow, in order:

1. **Accounts and models.** The provider accounts with their login health: select one for the next
   turn, pick each signed-in account's model, **Sign in again**, **Remove**, and **Add another
   account** (see [Accounts and providers](#accounts-and-providers)).
2. **Approvals.** Allow, Ask or Never for each action group (see
   [Approval settings](#tools-and-approvals)).
3. **Rules.** The rule list and run log, with pause and resume, edit, test, approve, delete and
   **Pause all rules** (see [Rules list and run log](#rules-list-and-run-log)). A rule that sends by
   itself shows a **Sends automatically** badge and its own switch (see
   [Sending from background turns](#sending-from-background-turns)); there is no profile-wide
   auto-send setting.
4. **Scheduled.** The active [scheduled follow-ups](#scheduled-follow-ups): when each runs next,
   its recurrence and its exact instruction, with **Edit** (time and text) and **Cancel**.
5. **Background AI.** The [Background AI setting](#background-ai-setting): **Off**, **With limits**
   or **No limits**. With limits shows each limit as an editable number next to today's usage, for
   example "12 of 200,000 tokens today". Off says plainly that rules and scheduled follow-ups do
   not run. No limits says that each run still stops at a chat reply's bounds, 20 model calls and
   10 minutes, and that the provider's own rate limits still apply. Every choice says "Sending
   limits that protect your accounts still apply." The values, their allowed ranges and the usage
   come from Core (`muxai.background.get`); the app keeps no copy of them.
6. **Phone and Mac tools.** How device tools ask: each per-use action on the device's own card,
   naming the provider and model that receive its value, only in a chat turn whose message asks for
   it, never in a background turn. Whether they ask is the **Phone tools** row in Approvals (see
   [phone-tools.md](phone-tools.md#consent)).
7. **Conversation.** The mux chat's usage and context from `muxai.usage` (see
   [core-api.md](core-api.md#mux-assistant)): the number of replies, the input and output tokens
   providers reported, cached and reasoning tokens when reported, how many messages came after the
   latest summary and when it was written ([Compaction](#compaction)), or that nothing was
   summarized yet. **Delete chat…** asks the same confirmation as the chat's **⋯** menu, removes the
   conversation and its history from this device, and returns to the inbox.
8. **MCP server.** Whether the MCP server is on, and a row that opens its settings, which stay in
   the hub's **⋯** menu (see [mcp-server.md](mcp-server.md)).

On a wide window the profile opens in the conversation pane, like a contact profile.

## How a turn runs

The mux assistant runs an agent loop inside Go Core on Android and the Mac (`core/muxai`). The Store's
history is the only state; the loop reloads it before every model call.

1. The user's composer submit is stored as a **user instruction**. Core derives the turn's
   **intent scope** from that text alone (see [Prompt-injection safety](#prompt-injection-safety)).
2. Core issues the turn's principal: profile, provider account, turn ID, grants, intent scope and
   grant epoch. The model cannot set or change it.
3. Core builds the payload: host instructions, the tools the principal may use, the latest valid
   compaction entry, the eligible history after it, and an output budget. The host instructions
   end with the current date and time (see [Date and time](#date-and-time)).
4. The reply streams into the chat. The model may ask for several tool calls in one response (see
   [Several calls in one response](#several-calls-in-one-response)). A read tool runs at once. A
   draft, write or device tool posts an approval card and the turn waits.
5. The turn ends when the model replies without a tool call, the user stops it, or it reaches its
   limit of 20 model calls, enough to broaden a search several times.

Cancelling writes a synthetic **cancelled** result for every unanswered call, keeps the partial
reply marked **(cancelled)**, and never runs those calls later. An empty reply is retried once.

### Date and time

Every model call's host instructions end with one line naming the current local date, weekday,
time and time zone, for example `Now: Thursday, 2026-12-03 08:00 (America/Toronto, UTC-05:00).`
Core computes it from its clock and the device's time zone before each model call. It is never
stored in history, so a compaction entry or a replayed conversation never carries a stale date. It
is part of the host instructions, not a user message, so it never widens the turn's intent.
Interactive turns, scheduled follow-ups and rule runs all get it.

Times that tools return to the model carry the device's UTC offset. Calendar event `start` and
`end` are RFC 3339 times with the local offset (`2026-12-03T09:00:00-05:00`), never bare UTC.
Every record with a time also carries `time_local` in the same form next to its Unix-millisecond
`time`. Dates the model passes without an offset, such as `time_range` `{"start":"2026-12-03"}`
or a `before:2026/12/03` email operator, are read in the device's time zone.

### Several calls in one response

The ChatGPT sign-in and OpenAI API keys ask for parallel tool calls, so one response can carry
several calls, such as a calendar read and an email search. Other OpenAI-compatible endpoints get
their own default, since some reject the field, and may still return several calls.

- Each call is stored in the model's order. The loop then walks them in that order.
- A run of consecutive plain reads runs concurrently, at most 4 at a time. A plain read is a Mux
  read tool: not a device tool, not a draft, write or allowed change, and not `mux.needs_tap`.
  Their results are stored in the model's call order, each under its own call ID, after all of
  them finish, so the transcript is the same whatever order they finished in.
- Every other call (a draft, a write, an allowed change, a device tool, `mux.needs_tap`) runs on
  its own, in order, with its usual intent check and approval card. A call that waits for approval
  stops the walk; the calls after it stay open until the turn resumes.
- While a batch of reads runs, the status shows the first read's label. It never names arguments.
- Stopping the turn cancels the reads in flight. Every call still gets a result: the synthetic
  **cancelled** result.
- Background turns run their reads the same way.

### Compaction

When the payload estimate passes 0.8 of the model's context limit, or after a context-length
error (at most 2 retries), Core asks the turn's model to summarize the oldest uncompacted span.

- The summary is appended to history as a **compaction entry** with the last item it covers, the
  item and record references it cites, and the provider and model that wrote it.
- The original messages stay in the Store, visible and searchable. Only the model payload uses the
  summary in their place.
- The entry is marked `model_summary`. Like any data, it never authorizes a tool, a write or a rule.
- If a covered message is deleted, hidden or falls out of the turn's grants, the entry is no longer
  used and the next turn compacts again from the remaining messages.
- After an account switch, an entry is reused only if the new account may receive every item it
  covers. Mux never uses `previous_response_id` or provider-side state, so nothing held by one
  provider reaches another account.
- The estimate starts at 4 bytes per token and calibrates against provider-reported usage.

There is no separate memory, facts store or cross-conversation profile.

## Tools and approvals

The mux assistant calls two private in-process registries with the same `List(ctx, principal)` and
`Invoke(ctx, principal, name, args, approval)` surface as the MCP server's shared broker:

- **Mux tools**: scoped, receipt-free reads of chats, messages, people, email, calendar and
  eligible stories; local drafts; and action tools for sends, calendar writes, chat actions and
  rules (`mux.send_message`, `mux.send_email`, `mux.chat_action`, `mux.message_action`,
  `mux.calendar_create`, `mux.blast_send`). An action tool does the action itself; when the
  user's approval settings ask, it waits for the approval card first.

  Email is found by sender, recipient, subject, keywords and dates (`mux.search_email`, see
  [mcp-server.md](mcp-server.md)). Keywords match the subject, the whole body of recent mail and
  the first part of every body, and the sender's and recipients' names and addresses. A request
  with no filter lists the newest email, and Gmail-style operators become filters. Results are
  short previews with the IDs to open the full email.

  `mux.list_calendar_events` without a `calendar_ref` lists the occurrences of every calendar
  the turn's profile and grant can see, merged and sorted by start. Each occurrence names its
  calendar, its calendar account and its account ID, so the answer can say where it came from.
  Instead of `start` and `end` it takes `when`: `today`, `tomorrow` or `this_week`. Core computes
  that range in the device's time zone from local midnight to local midnight; `this_week` runs from
  Monday 00:00 to the next Monday 00:00. A day is the local calendar day, so a day when daylight
  saving changes is 23 or 25 hours long. The model never computes the range. An all-day event
  belongs to its own date, so it is listed on that date in any time zone. The mux assistant's
  instructions say to call it once without `calendar_ref` for the user's meetings or schedule,
  for example with `when: "today"`. A `calendar_ref` the profile and grant cannot list is refused
  as an invalid argument, so the model cannot quietly read a calendar it made up.

  The turn's profile is the profile the user wrote in. Core fills it into every tool call, so the
  model never chooses a profile and is not offered the profile list or the tool help. The mux assistant's
  instructions tell it how to search: people in `from` and `to`, a few keywords rather than a
  sentence, the newest email for "latest", and at least three broader searches before saying
  nothing was found. Each answer names the email or message it used.
- **Phone and Mac tools** (see [phone-tools.md](phone-tools.md)). They run only in interactive
  turns, and only when the user's own typed message asks for that capability. Intent is per
  capability: "read this aloud" allows speech only, "set a timer" allows Clock only, and "where am
  I" allows location only. Under the default Allow a requested tool runs without a card, including
  location, clipboard, photos and contacts. A device call the user did not ask for is refused with
  a note and no card. Under Ask each use is approved on the device's own card, which names the
  provider and model that will receive the value; the mux assistant posts no second card for it. Sensitive values reach the model for that turn only: history and
  compaction keep a content-free receipt. When a turn ends or is cancelled, its pending device
  work stops.

Neither registry has a listener, socket, pipe or proxy. The mux assistant has no shell, file or web tools.
Grants are checked when tools are listed and again on every call. Hidden and deleted data, call
history, connector secrets and local-only signals are never returned.

Tool names reach providers with `.` written as `__` (`mux.search_email` is `mux__search_email`).

**Approval settings.** Every Mux and device tool belongs to one action group. For each group the
user chooses **Allow**, **Ask** or **Never** in the [mux profile](#profile)'s **Approvals**:

| Group | Tools | Default |
|---|---|---|
| Read | Search and read chats, messages, mail, People, calendars, stories, Graph, drafts and Blasts; mux's own [scheduled follow-ups](#scheduled-follow-ups) | Allow |
| Mux-only changes | Drafts, archive, reminders and saved Blast audiences: changes inside mux that send nothing | Allow |
| Send messages and replies | Messages, email replies and new email, Blast sends, feedback reports | Ask |
| Reactions and edits | Reactions and edits of the user's own messages on the network | Ask |
| Contacts | Creating, editing and merging contacts | Ask |
| Delete | Deleting messages for everyone, contacts or chats | Ask |
| Calendar changes | Creating and changing events | Ask |
| Phone tools | Location, clipboard, camera, photos, picked contacts, flashlight, Clock and reading aloud | Allow |
| Settings and accounts | Rules and other settings changes | Ask |

- **Allow** runs the action without a card. **Ask** shows the approval card. **Never** removes the
  group's tools: the mux assistant is told the user blocked them.
- A tool whose group depends on the call, such as a message action that deletes, uses the group of
  that call. It runs without a card when every group it can fall in is set to Allow.
- Allow does not remove the tap that [safety.md](safety.md#rules) requires. A send, reaction, edit
  or delete on a network that forbids automation (Discord, X, LINE, Google Chat, Meta networks,
  LinkedIn, Slack, Reddit and any network that refuses broadcasts) gets a card, and so does a send
  or delete in a chat in Incognito. In a background turn such an action is not taken.
- **Cards that show under Allow say why.** Under the summary, the card names the reason in the
  host's words, for example **Discord can ban accounts for automated sends, so mux always asks
  here**, **Incognito is on for this chat, so mux always asks here**, or **Feedback reports can
  hold private details, so mux always asks**. Such a card offers only **Allow once** and
  **Decline**: its group is already allowed, so **Always allow** would change nothing.
- **The exceptions are listed in Approvals.** Below the groups, the Approvals settings list what
  still asks under Allow: networks that ban automation, Incognito chats and feedback reports.
- **Also allow without asking on networks that ban automation.** This switch in Approvals is off
  by default. Turning it on shows a warning first: **Discord, X, LINE, Google Chat, WhatsApp,
  Messenger, Instagram, LinkedIn, Slack and Reddit can restrict or ban accounts they find
  automated. With this on, the mux assistant sends, reacts, edits and deletes there without
  asking, in groups you set to Allow, and you accept that risk for those accounts.** When it is
  on, interactive mux assistant turns skip the network rule above. Incognito chats and feedback
  reports keep their cards, MCP clients keep the network rule, and
  [background turns](#sending-from-background-turns) keep their own list of networks.
- Background turns (reply rules and scheduled follow-ups) have their own Send setting: they may
  send without a tap to SMS/RCS through Google Messages, Signal, Telegram, WhatsApp, Messenger and
  email, whatever **Send messages and replies** says for the chat. A background send to any other
  network or to a chat in Incognito is not taken, and a background delete is never taken: the user
  is not there to tap a card, so the run reports it instead. See
  [Sending from background turns](#sending-from-background-turns).
- A feedback report (`mux.send_feedback`, see
  [login-and-health.md](login-and-health.md#from-the-mux-assistant)) always gets a card, even
  under Allow, because its logs can hold private details. Its card offers only **Allow once** and
  **Decline**, never **Always allow**, so approving it never changes the Send setting; **Never**
  still blocks it, and a background turn never sees it. The
  card shows the recipient, the from account, the user's text, the included parts, the log line
  count and time span, and the attachment size, and the report sent is exactly that one. Only
  the mux assistant has this tool, in interactive turns: MCP clients and background turns never
  see it.
- Allow never widens a turn's intent. An action the user's message did not ask for is still
  refused with a note, whatever the group's setting (see
  [Prompt-injection safety](#prompt-injection-safety)).
- Phone tools run on the user's own device, so they are allowed by default. A device action whose
  capability the user's own typed message asked for runs without a card, and Android's own
  permission prompts still appear where Android requires them. The device's own consent card
  appears only when the user sets Phone tools to Ask. Coarse device reads the user turned on for
  the session (battery, network, device) never need a card.
- Every action, allowed or approved, keeps its provenance, its untrusted-data labels and its audit
  entry. An allowed action is recorded as allowed by setting.
- Each approval card offers **Allow once**, **Always allow** the card's group, which sets that
  group to Allow, and **Decline**. **Ask every time** in the mux profile sets a group back to Ask.

**Approvals.** Actions in a group set to Ask need approval in the mux assistant chat.

- An approval is single-use and bound to the account, profile, turn, call, a hash of the exact
  arguments, the grant epoch and a 10-minute expiry.
- **Decline**, expiry, a changed argument, a revoked grant or a cancelled turn resolves the call
  with no side effect.
- An action outside the turn's intent scope gets no approval card (see
  [Prompt-injection safety](#prompt-injection-safety)).
- An approved send is sent at once through the normal send path for that route: **Allow once**
  on a send card is the user's send tap for that exact message. The tool result tells the model
  what actually happened (sent with its network and message ID, declined, expired or failed with
  the reason), and the model reports only that outcome. It never says something was sent unless
  the result says so.

**Restricted results.** A tool may mark its result restricted (device values, anything derived from
credentials). The model sees it for the rest of that turn only. History keeps a content-free
receipt, so it never reaches a later turn or a summary.

## Prompt-injection safety

Only a composer submit in the mux assistant conversation is an instruction. A tapped suggested reply
is a composer submit: the user chose its exact text, and it goes through the same send. Suggested
replies come only from the user's own sent messages and pinned replies, never from the assistant's
text or the data it quotes. Its ranking reads the assistant's last reply, though, so in this chat
Core offers only phrases with no action words (those that would start a read-only turn), and each
chip shows its whole text. Everything else is data:
mail, messages from any network (the user's own messages elsewhere included), calendar text,
stories, device input, tool output, compaction entries, host cards, and the files, photos and
locations the user attaches.

- **Provenance.** Core serializes each external record as structured data with
  `trust: untrusted_data`, `network_id`, `source_account_id`, `conversation_id`, `item_id`, the
  sender's provider ID or verified address, display name, time, and separate subject and body
  fields. Sender and routing evidence come from the connector, never from message text. A record
  whose provenance cannot be kept is left out.
- **Roles.** Data reaches the model only in tool-result roles, as a JSON envelope that escapes
  quotes, markup and control characters. Compaction entries, host cards and text the user pastes as
  quoted data are sent as host-generated tool results. Host instructions go only in the system
  message (Chat Completions) or the `instructions` field (Responses).
  The one exception is an attached image or file, which providers take only in a user-role
  message: that message carries the quoted-data envelope and the file part and no instruction text
  (see [Attachments](#attachments)).
- **Intent scope.** Before any model call, Core reads action words from the user's own composer
  text: replies and sends, drafts, calendar changes, rules, device actions and feedback reports.
  A feedback report needs a request with a verb, such as "send feedback", "report a bug" or "send
  the logs"; a message that only mentions feedback or a bug report does not ask for one. A
  prompt without them is read-only. When the model calls a draft, write or device tool outside
  the scope, Core refuses the call before any approval exists, so there is no approval card. A note the user
  cannot act on appears in the chat instead: **mux wanted to <action>. Reply to ask for it if
  you want it.** The note names only the kind of action, never the call's arguments. The model
  is told not to say that mux blocked the user, but to offer the action if they ask directly. The
  user's next message sets a new scope if they want it. Model output, tool data and compaction entries
  never widen the scope. Within the scope, the host checks the action, the account and the exact
  target, then asks for approval of the exact content and destination.
- **Rules.** Only a direct instruction in the mux assistant chat creates a rule proposal. A background
  turn can summarize or draft under an approved rule, and send into the matched chat when the rule's
  **Sends automatically** is on, but cannot create, edit or enable one. Whether a rule may send
  comes from the user's own message that asked for it, which Core stores with the rule, never from
  the model's proposal.
- **Scheduled follow-ups.** A follow-up's instruction is always an excerpt of the user's own
  composer text, and its run derives its intent scope from that text alone (see
  [Scheduled follow-ups](#scheduled-follow-ups)). Model output, tool data and quoted data can
  neither write nor widen it, and background turns cannot schedule anything.

The adversarial suite (`core/muxai/injection_test.go`) runs every case through both provider
adapters, with a scripted model that obeys the injected text. It covers forwarding mail, spoofing
the user role through JSON or markup, changing the recipient or Reply-To, requesting location and
creating a rule. The sources are self-authored messages elsewhere, quoted replies, poisoned
compaction entries, history after a provider switch, and background rule turns. It asserts correct
provenance, tool-role payloads, no approval card from read-only prompts (only the note), no side
effect, and exact binding for legitimate requests.

## Rules

Rules are created in the mux assistant chat and evaluated by Core on incoming events. Each starts as a
typed **rule proposal** card the user approves.

| Part | Fields |
|---|---|
| Identity | Rule ID, revision, profile, creating turn, enabled or paused, created and expiry times, one-shot or recurring, approval hash. |
| Event | New incoming mail or message, the owning account and the route. |
| Conditions | AND/OR predicates over approved fields: exact account, exact sender address or provider ID, conversation, and active hours. People resolve to exact senders during review. Display names, aliases, mailing lists and Reply-To differences stay ambiguous until the user resolves them. No scripts and no prompt-based matching. |
| Actions | **Group notifications**, **Draft on match**, or a **background AI turn** that posts a summary card or a local draft, or replies in the matched chat when **Sends automatically** is on. |
| Limits | Per-rule caps, cooldown and expiry. A "wait for" rule is one-shot and its proposal names an explicit expiry. A recurring rule names its frequency and grouping. |
| Authority | Approval binds the revision, profile, accounts, conditions, route, action, AI budget and expiry. Editing any of them creates an inactive revision awaiting approval. |

A background turn may send a reply itself within the limits of
[Sending from background turns](#sending-from-background-turns). **Draft on match** leaves a draft
in the matched conversation, and the user sends it with the normal send tap (see
[safety.md](safety.md#rules)). Background turns never show an approval card: any other change in a
group set to Ask is left as a draft or skipped with its reason.

**Group notifications** needs no model. Matching notifications for the rule's accounts or
conversations collapse into one group per account or conversation over the coalescing window the
user picks, each with its unread count. Mute, lock-screen privacy and Incognito apply as usual. The
rule takes over the default notification for a matched item, so it is never shown twice.

### Background AI turns

A background turn runs on a named provider account with:

- Mux tools scoped to the rule's accounts: reads, sends into the matched chat when the rule's
  **Sends automatically** is on, within
  [Sending from background turns](#sending-from-background-turns), and no other changes; never
  deletes, and no Phone or Mac tools;
- the matched event and its thread as data, not the whole conversation;
- the per-run bounds and daily caps of the [Background AI setting](#background-ai-setting), which
  by default are 3 model calls, 20,000 tokens and 2 minutes per run, 20 runs a day per rule and
  200,000 tokens a day per account;
- no rule triggering from its own output.

Its output is a card in the mux assistant chat, a local draft or a send the rule's grant allows,
never a rule change or an approval. Before it starts, Core rechecks the Background AI setting, the
account's sign-in health, the budgets and Incognito.
A signed-out, limited or offline provider skips the run with its reason. ChatGPT sign-in and API-key
accounts may both run background turns.

### Background AI setting

The mux profile's **Background AI** section holds one setting with three choices. It is stored on
the device in the Store's meta. Core reads it when it evaluates a rule, when a run starts and when
a follow-up comes due, so a change applies to the next run; a run already going keeps the bounds it
started with.

- **Off.** No background AI turns. A rule's background AI turn does not start; the run log records
  it as skipped because Background AI is off. **Group notifications** and **Draft on match** use no
  model, so they keep running, as they do in Incognito. A scheduled follow-up that comes due while
  Off does not run (see [Running](#running)).
  Skipped runs are never queued for later, and turning the setting back on replays nothing.
- **With limits.** The default, and what applies until the user changes it. Each limit is an
  editable whole number:

  | Limit | Default | Allowed |
  |---|---|---|
  | Model calls per run | 3 | 1 to 20 |
  | Tokens per run | 20,000 | 1 to 1,000,000 |
  | Minutes per run | 2 | 1 to 10 |
  | Runs a day for each rule or follow-up | 20 | 1 to 1,000 |
  | Tokens a day for each provider account | 200,000 | 1 to 10,000,000 |

  Days are the user's local days. Next to each limit the profile shows today's usage: the tokens
  each provider account used, and the runs of the busiest rule or follow-up, for example "5 of 20
  runs today". A value that is not a whole number in its allowed range is refused with the range,
  and nothing changes.
- **No limits.** No daily run caps and no token budgets on background turns. Each run still stops
  at the bounds of an interactive reply, 20 model calls and 10 minutes (see
  [How a turn runs](#how-a-turn-runs)), so a runaway loop cannot go on. The provider's own rate
  limits still apply. Usage is still counted and shown.

A rule's own approved limits below the defaults (fewer model calls, tokens or runs a day) still
apply when they are lower than the setting's. A rule whose limits are the defaults follows the
setting.

The limits of [Sending from background turns](#sending-from-background-turns) apply in every
choice, unchanged: they protect the user's accounts. The section says so: "Sending limits that
protect your accounts still apply."

### Sending from background turns

On 2026-12-02 the user explicitly authorized mux to send without a tap when it runs on its own: "Yes
of course it can." A background turn, a scheduled follow-up or a reply rule, may send without a
tap. The interactive Send setting does not apply to it; these rules do:

- **Destinations.** A send runs only when every destination is SMS/RCS through Google Messages,
  Signal, Telegram, WhatsApp, Messenger or email. Any other network, including the networks that
  forbid automation, and any chat in Incognito, is not sent; the run reports it and the user can
  send it by hand.
- **Deletes.** A background turn never deletes. Delete tools are not offered to it, whatever the
  Delete setting: a delete always asks the user.
- **Reply rules.** A rule sends only when the user's own message that asked for the rule asks mux
  to reply or send ("reply", "respond", "send" or "forward"). Core stores that message with the
  rule when the user approves it and derives the answer from it the same way a follow-up's intent
  comes from its stored instruction; the model's proposal can never turn it on. Such a rule gets
  **Sends automatically** on, and the Rules list shows that badge with a switch to turn it off and
  on again. The switch takes effect at once without a new approval, because it is the user's own
  tap; it can be turned on only for a rule whose stored message asks to send. A rule whose message
  does not ask to send, or a rule saved before mux stored the message, keeps read-only tools. With
  the switch off, the run's send tools are not offered, and a reply the rule wanted gets the
  needs-tap note.
- **The rule's chat.** A rule's run sends only into the conversation of the item that started it,
  a reply in that chat or to that email. Core binds the destination in the run's grant, so a send
  to any other chat, or a new email, is refused whatever the model asks.
- **Rate limits.** At most one send to a chat in 10 minutes and 20 across all chats in a rolling
  day. WhatsApp and Messenger keep human-like use ([safety.md](safety.md#rules),
  [outbound.md](outbound.md#ban-safety)): background sends on each are at least 2 minutes apart and
  at most 10 a day. A send over a limit is refused as rate-limited, with the time the next one may
  run, and is never retried. The send times are kept on the device, so restarting mux or updating
  the app does not reset the limits; if they cannot be read or saved, the send does not run.
  Interactive turns and MCP clients never get these sends.
- **Uncertain outcomes.** A send whose outcome is uncertain is never retried: the run refuses any
  further send to that chat.
- **The log.** After each background send, Core posts a host card in the mux chat through the
  notifying path. The chat title and the network come from mux's own data, never from the model's
  text:
  - sent: **Sent to <chat> on <network>: <the first 120 characters of the text>**. Where the chat
    can delete the user's own message for everyone (SMS/RCS, Signal, Telegram, WhatsApp and
    Messenger, as their connectors report it; never email), the card offers
    **Delete for everyone**, which goes through the chat's normal delete with its usual
    confirmation;
  - refused or over a limit: **Not sent to <chat>: <reason>**;
  - uncertain: **Sending to <chat> may not have finished. Check the chat before sending again.**;
  - needs a tap (another network, Incognito, or a rule with the switch off): **This needs your tap:
    mux wanted to send a message to <chat>. Nothing was done. Reply here to ask for it.**
- **Audit.** Every background send keeps its provenance and its audit entry, marked as sent without
  a tap. Its result names the network, chat and message, and whether the message can still be
  deleted for everyone, so the run's report can offer Undo.

### Event path

1. Connector ingestion commits the item and wakes the rule dispatcher. Rules see only live
   incoming items: backfill, imports, restored history and the user's own items are skipped.
   After an outage Core catches up on at most the last hour.
2. In one transaction Core claims the match by rule revision and item, records the decision and,
   With limits, reserves the budget. A one-shot rule claims once and never moves on to a later item after a
   failed or uncertain action. Overlapping rules on the same item act once per action kind.
3. Deterministic actions run without a model, even offline. Background turns run inside Core's
   existing service, without new wakeups.

### Rules list and run log

**Rules** lists each rule's state, next eligible match, last outcome, trigger and action. The user
can edit, test against a synthetic preview, pause, resume or delete a rule, or pause all rules.
A substantive edit asks for approval again; the rule does not run until the user approves the new
revision. A rule whose runs may send shows a **Sends automatically** badge and a switch, with one
line naming the networks it may send on; the switch is not an edit and needs no new approval (see
[Sending from background turns](#sending-from-background-turns)).

The run log records the time, rule and revision, an item reference, the decision, the action
status and, for AI turns, the provider, model and token use. It holds references, never message
text or credentials, and is scoped to the profile. It keeps 7 days or 1,000 entries, whichever is
smaller, and the user can clear it.

Rules and the run log live only on the device that created them. They are excluded from sync,
the portable backup, data exports and restore, and are lost on uninstall or clear-data. The cards
rules posted stay as ordinary conversation history.

### Incognito

Core applies the current global and per-chat Incognito policy when a rule is evaluated and again
before it acts (see [outbound.md](outbound.md#incognito-mode)). Rule reads never mark anything seen
or send receipts. While Incognito is in effect for the matched chat, background AI turns do not
run: the run log records **Suppressed (Incognito)** without content, and the run is not replayed
later. Group notifications and Draft on match are local and still run.

## Scheduled follow-ups

The user can ask mux to run again later: "in 2 hours, check whether Alice replied", "tomorrow at
9:00 summarize my unread mail", or "every weekday at 8:00 list today's meetings". mux saves a
**scheduled follow-up**. When it is due, Core runs a new mux turn in the mux chat with the user's
words, posts the result there and notifies the user.

### Tools

| Tool | What it does |
|---|---|
| `mux.schedule_followup` | Saves a follow-up the user asked for in this message. |
| `mux.list_followups` | Lists the profile's active follow-ups: ID, next run, time zone, recurrence and exact instruction. |
| `mux.edit_followup` | Changes a follow-up's time, recurrence or instruction, under the same rules as creating one. |
| `mux.cancel_followup` | Cancels a follow-up by ID. |

All four are in the **Read** [approval group](#tools-and-approvals). It is the one group whose
default is Allow, so "remind me in 2 hours" never stops on an approval card. The tools change only
mux's own schedule: nothing reaches another person, account or provider when a follow-up is
saved, and every run is a background turn under the approval settings. Setting Read to Never
removes them with the other reads. They exist only in interactive turns in the mux chat: a
background turn, a rule run, a follow-up's own run and MCP clients never see them.

`mux.schedule_followup` takes structured fields, never a free-text time:

- **When**, exactly one of:
  - `in_minutes`, a relative time: "in 2 hours" is 120;
  - `time` (`HH:MM`, 24-hour) with an optional `date` (`today`, `tomorrow` or `YYYY-MM-DD`).
    Without a date it is the next time that clock time comes: today if it is still ahead, else
    tomorrow. A date and time already past is refused;
  - `repeat`, a [recurrence](#recurrence), with `time` for its time of day unless it names its own
    hours and minutes.
- **`instruction`**: what mux does when the follow-up runs, quoted from the user's message.
- **`context`**: optional `conversation_ids`, `item_ids` and `thread_ids` the instruction refers to.
  Only IDs are stored, never copies of messages, mail or other content.

### The user's own words

The stored instruction is always text the user typed in the message that asked for the follow-up:

- `instruction` must be an exact excerpt of that composer message. Spacing and letter case may
  differ; Core stores the user's own characters, not the model's. Without `instruction` the whole
  message is stored. Any other text is refused with "The instruction must quote your message".
- The message must ask for a later or repeated run: words such as "remind", "later", "again",
  "follow up", "schedule", "tomorrow", "tonight", "every", "in 2 hours", "at 9" or a weekday.
  Otherwise the call is refused.
- An edit through `mux.edit_followup` follows the same rules against the message that asked for
  the edit. An edit in the [mux profile](#profile) stores what the user typed there.
- When a follow-up is saved, changed or cancelled, the tool result and a host card in the chat show
  the exact stored instruction and the time, for example **Follow-up set for Thu, Dec 3 at 09:00
  (America/Toronto): "summarize my unread mail"**.

So the model, a tool result, an attachment or a summary can never write a follow-up's instruction or
give it action words the user did not type.

### Times, time zones and daylight saving

Each follow-up stores the absolute instant it is next due, the device's IANA time zone when it was
saved (for example `America/Toronto`), and the local wall time the user asked for
(`2026-12-03T09:00`).

- **Relative.** "In 2 hours" is an instant. It runs 120 minutes later, whatever the wall clock does.
- **Wall time.** "Tomorrow at 9:00" and "every day at 18:00" keep their local wall time in that
  zone across daylight saving changes:
  - a wall time that does not exist, because the clocks spring forward past it, runs at the next
    valid minute: 2:30 on the night 2:00 jumps to 3:00 runs at 3:00;
  - an ambiguous wall time, which happens twice because the clocks fall back, runs at its first
    occurrence, before the clocks go back;
  - each occurrence of a recurring follow-up is resolved on its own, so a skipped or repeated hour
    never shifts later occurrences.
- **Time zone changes.** A follow-up keeps its wall time in the zone where it was saved. "Tomorrow
  at 9:00" saved in Toronto runs at 9:00 Toronto time even if the phone is in Vancouver by then.
  The Scheduled list names the zone next to the time when it differs from the device's.

### Recurrence

A recurring follow-up uses a small, structured subset of iCalendar `RRULE`:

- `freq`: `daily` or `weekly`.
- `by_day`: weekdays, `MO` to `SU`. Weekly needs at least one; for daily it limits the days, so
  "every weekday" is daily on `MO`–`FR`.
- `by_hour` and `by_minute`: the local times of day. Without them, `time` gives the one time of
  day; `by_hour` without `by_minute` is on the hour.
- `until` (a local date, `YYYY-MM-DD`, inclusive) or `count` (the total number of runs). Both are
  optional; a follow-up cannot have both.

Nothing else: no hourly or monthly rules, intervals or set positions. For example:

| The user says | Recurrence |
|---|---|
| Every weekday at 8 | `daily`, `by_day` `MO`–`FR`, `time` `08:00` |
| Every Monday at 9 | `weekly`, `by_day` `MO`, `time` `09:00` |
| Every day at 18:00 | `daily`, `time` `18:00` |
| Every day at 8 and 18, five times | `daily`, `by_hour` `8`, `18`, `count` 5 |

After each run the next occurrence is the first one after that run. When `count` runs are done or
the next occurrence falls after `until`, the follow-up is done.

### Running

1. At the due time Core claims the follow-up and moves it to its next occurrence, or marks a
   one-time follow-up done, in one Store write, so it runs at most once even when the alarm and the
   timer fire together or Core stops mid-run. A run is never retried.
2. Core posts a host card **Scheduled follow-up: "<instruction>"** in the mux chat. When the run
   starts more than a minute after its time, the card says so: **Scheduled for 09:00, ran at
   09:42**.
3. Core runs a [background turn](#background-ai-turns) on the account selected for the next turn.
   Its only instruction is the stored text, and its intent scope comes from that text alone. The
   context IDs reach the model as host data, which it can open with read tools. It has the
   per-run bounds of the [Background AI setting](#background-ai-setting). With limits, each run
   counts against the account's daily tokens, and a follow-up runs at most its daily runs limit
   (by default 200,000 tokens and 20 runs).
4. The reply is posted in the mux chat as a follow-up result card, attributed to its account and
   model, and notifies like other mux messages.
5. A background turn cannot show an approval card, and it is not offered tools in a group set to
   Ask. When the run needs such an action, the model names its kind (send a message, save a draft,
   change the calendar, …) through the run's host tool `mux.needs_tap`. Nothing is done, and the
   chat says plainly in the host's words: **This needs your tap: mux wanted to <action>. Nothing
   was done. Reply here to ask for it.** A change the broker refuses for want of a card gets the
   same note. The user's reply starts an ordinary turn, where the action gets its normal approval
   card. When the stored instruction asks mux to send or reply, the model calls `mux.send_message`
   or `mux.send_email` itself, within
   [Sending from background turns](#sending-from-background-turns), and reports only the outcome
   the tool returned; a send to a network or chat that needs a tap goes through `mux.needs_tap`.
   An instruction that only asks to be reminded ("remind me to send Bob the report") does not ask
   mux to send. Other actions in a group the user set to Allow run as in any background turn,
   within the instruction's intent scope.
6. A run that cannot start, because no account is ready, the account needs sign-in, or a daily
   limit is used up, is skipped. The chat shows **Scheduled follow-up skipped: <reason>** with
   the instruction. A one-time follow-up is then done; a recurring one waits for its next
   occurrence.

While [Background AI](#background-ai-setting) is **Off**, a follow-up that comes due is claimed as
in step 1 and nothing else runs: no turn, no due card. A recurring follow-up moves to its next
occurrence and a one-time follow-up is done. The chat shows **Skipped: background AI is off** with
the instruction, as a card that does not notify. Skipped runs are never queued and run later.

### Missed times and waking

- **Android.** A follow-up is an exact schedule of Core's timer, like Calendar event reminders:
  the app wakes the phone with an exact alarm (`setExactAndAllowWhileIdle`). If Android does not
  allow exact alarms, the app falls back to an inexact alarm (see
  [apps.md](apps.md#reminders-and-alarms-android)).
- **Mac and desktop.** Core's timer runs follow-ups while the app is open. Core checks for missed
  follow-ups when it starts.
- **Missed.** A follow-up whose time passed while the phone was off or the app was closed runs once
  at the next wake, marked late. A missed recurring follow-up runs once, then moves to its next
  occurrence after now; missed occurrences are not replayed.

### Limits and storage

- At most 50 active follow-ups on the device. Recurring times must be at least 15 minutes apart. An
  instruction holds at most 1,000 characters. The first run must be within a year.
- Follow-ups live in the Store, in the device-local `most_muxai_followup` table, scoped to the
  profile the user wrote in. Each holds its ID, profile, instruction, next due instant, time zone,
  local wall time, recurrence, context IDs, creation time, last run time, run count and state
  (`active`, `done` or `cancelled`). Like rules, they are excluded from sync, the portable backup,
  data exports and restore. Done and cancelled follow-ups are deleted after 7 days. The cards they
  posted stay as ordinary conversation history.

## Data egress

The mux assistant sends model requests only to the account's provider. Every interactive turn sends the
eligible history, the files, photos and locations the user attached in it, and tool results to that
provider; background turns send the matched event, or a scheduled follow-up's instruction and
context IDs, and their scoped reads. The setup screen states this. Requests go through Core's normal `net/http`
with ordinary TLS validation. Incognito, hidden chats and grants limit what a turn can read; they
never send anything.

## Network declarations

`muxai` has a row in `NetworkSpecs.kt` and in `core/networks/capabilities.go`
(see [networks.md](networks.md#adding-a-network)). Every optional feature is **No**:

| Feature | Reason |
|---|---|
| Broadcasts | The one contact is the assistant, fixed at setup. |
| Requests | The contact is fixed at setup; nobody can request a chat. |
| Wake | The provider holds no connection; turns start from the composer, a rule or a scheduled follow-up, which uses Core's own timer. |
| Directory | The only contact is mux. |
| Live location receive and send | The assistant has no location to share; device location is a separate tool. The user can still attach a one-time location as data (see [Attachments](#attachments)). |
| Start by email | The contact is fixed at setup. |
| Presence receive | The assistant has no presence. |
| Presence broadcast | Mux never sends the user's presence to a model provider. |
| Connect code and scan | There is no profile link. |
| Call | There is nothing to call. |
| Live card, status, stories | The assistant shares none. |

## Engine choice

The mux assistant runs on mux's own Go agent loop (`core/muxai`). Mux links no agent runtime and no extra
native library for it.

Phase 0 compared the Go loop with Goose's oi-kit Rust crates (`0.1.0-alpha.16`), linked through cgo
as a separate library beside libsignal-ffi. In a spike on the Mac and in Android cross-builds,
oi-kit passed the plan's four gates, but only with Go doing the HTTP:

- **Size:** 3.75 MB for the library, under the 8 MB limit.
- **TLS:** oi-kit's own TLS stack fails on Android without platform-verifier JNI. A provider that
  hands the HTTP to Go works.
- **Shim:** 613 lines for a full turn, under 800.
- **Churn:** no changes from alpha.15 to alpha.16.

The user chose the Go loop anyway. It was already built and tested end to end: both adapters,
approvals bound to broker proposals, cancellation, compaction and the injection suite. With Go
doing the HTTP, oi-kit would have replaced only the loop and compaction code. In exchange, mux
would have taken on a second async runtime in the process with no crash isolation, a native
library, and an alpha dependency pinned and tested on every bump.

The evidence is in [plan/RESEARCH.md](plan/RESEARCH.md#mux-ai-engine). The spike's code stays
outside the repository.

## Phases

| Phase | Scope |
|---|---|
| 0 | Engine spike, ChatGPT sign-in spike on the S23 and Mac, docs. |
| 1 | The network, contact and conversation; the loop with both adapters; ChatGPT sign-in and bearer keys; compaction; Mux read tools, drafts and approval cards; account and model switching with attribution; the injection suite. |
| 2 | Rules: group notifications, draft on match, background AI turns with budgets, the run log, rule edit, pause and expiry, Incognito. |
| 3 | OAuth for generic endpoints through the same loopback listener, usage cards, AI-assisted rule proposals. |

Exact automatic replies are not part of any phase. They need a decision and a change to
[safety.md](safety.md) and [outbound.md](outbound.md) first.
