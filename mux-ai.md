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

A mux assistant provider account runs behind the one **mux** contact. Adding a second provider
never adds a contact or a conversation. **Accounts and models** offers these providers:

- **Sign in with ChatGPT.** Mux's own OAuth login, described below.
- **OpenAI-compatible endpoint.** A base URL, a bearer key if the server needs one, and a model. A
  local server such as Ollama or LM Studio needs no key: none is stored and requests carry no
  `Authorization` header. OpenAI itself (`api.openai.com`) requires a key. The adapter speaks
  OpenAI Chat Completions (`POST <base>/chat/completions`). An endpoint whose base URL is
  `https://api.openai.com/v1` uses the Responses API instead. On Android and Mac, the base URL
  accepts HTTPS or HTTP, with a host name or IP address and an optional port and base path.
  HTTP works with a reachable Tailscale IP or MagicDNS name, such as
  `http://model.example.ts.net:11434/v1`. HTTP itself does not encrypt the request.
  OAuth for generic endpoints is a later phase.
- **Granite 3.3 2B Instruct** is an on-device text model. On supported packages, **Download**
  gets the pinned 1.55 GB model directly from its publisher. Mux checks the size and hash before
  committing it to private storage. **Select** is a separate action and reuses the existing cache.
  The same device-local selection applies to interactive and incoming turns. Unsupported packages explain
  that Granite is unavailable. Switching providers keeps the downloaded model on this device.
  Mux never downloads it on startup, when listing providers, or as a fallback. Granite chat
  supports text and reports unsupported media or tools without switching to another provider.

There is no Claude subscription option. Mux runs no vendor runtime as a child process and hands no
tool pipe to one.

### Self-signed HTTPS endpoints

Mux uses the system's certificate trust for HTTPS. If an endpoint presents a valid, untrusted,
self-signed certificate, **Allow** and **Don't allow** show for that exact HTTPS origin and
certificate fingerprint. This can happen while adding, editing or listing models for an endpoint.
Compare the fingerprint with the server's certificate before allowing it. Declining closes the
prompt and leaves the credential and trust settings unchanged.

Allowing the certificate applies only to that endpoint and the exact host and port. Mux proves
the certificate again before using it. Saved trust applies to model listing and all Mux AI turns
for that endpoint. Hostname mismatches, expiration, and replacement certificates fail
verification. **Test** in the endpoint editor lets the user check and explicitly allow an eligible
replacement certificate before saving it. Changing the endpoint origin drops its former trust.
Mux performs the certificate
check before any HTTP request can send the API key, and it does not follow cross-origin redirects.

### Choosing a model

Every hosted provider account has its own model, chosen from a dropdown of the models the provider
lists. Granite uses its fixed model. The user never has to type a model name. The hosted list's last entry, **Custom model id…**, is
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

In both Add and Edit, **Test** requests the model list using the draft URL and selected key
action. It reports the number of available models or the reason the request failed. Test keeps
the settings unsaved, including an HTTPS certificate allowed for the draft.
You can save the endpoint before choosing a model. Select one under **Accounts and models** before
starting a turn if no model has been saved. If `<base>/models` returns 404 and the base URL's path has no
`/v1`, Mux tries `<base>/v1/models` and saves the base URL with `/v1`. A trailing slash is dropped.
The key is used only for that request until the account is saved. The dropdown shows loading, the
provider's own error message, or "No models listed", each with **Retry**.

The choice is saved on the provider account and survives restarts. Picking a model in settings or
in the mux assistant chat changes that account's model for the next turn. A turn always uses the selected
account's own model and never sends an empty model. An unavailable selection requires the user
to choose another provider. Older setups without a saved selection keep their existing hosted
provider for ordinary chat until the user selects one. A ChatGPT account with no saved model uses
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
holds the conversation. Its account settings have one **mux assistant** row that opens
**Settings → Mux AI**. This page lists the provider accounts and their login health, including
**Sign in again** for a ChatGPT account whose refresh failed permanently (see
[login-and-health.md](login-and-health.md#account-health)). Provider accounts share the assistant's
contact, conversation and profile membership. **Remove** deletes a provider's credentials
locally. The conversation and its history stay until the user deletes the chat. The composer's
**Add a mux assistant account** button and the **mux assistant accounts** button on a sign-in or
eligibility card also open **Settings → Mux AI**.

Completing ChatGPT sign-in again requires fresh approval before incoming processing
can use that provider, even when the account row is reused. Routine token refresh
preserves the existing approval.

### Sign in with ChatGPT

Mux's own OAuth login for a ChatGPT plan, described in [ChatGPT sign-in](#chatgpt-sign-in).
Requests from these accounts omit every field the preview rejects, including
`max_output_tokens`, and carry host instructions only in `instructions`.

### Credentials

ChatGPT sign-in keeps its records as described in [Storage](#storage). An endpoint's bearer key
lives in Core's secret store under `muxai/endpoint/`. An edit that replaces or removes a key
changes the saved credential reference so a request prepared for the old URL cannot use a new key.
See [Secrets](data-model.md#secrets). On Android the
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
- Each device signs in independently. The single-use ChatGPT refresh token stays on its
  original device.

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
- when a provider returns a displayable reasoning summary, the chat shows it as muted italic
  text before the corresponding reply or tool calls. It streams separately from the reply and
  remains in chat history. Private reasoning, encrypted reasoning, and summary text are kept
  out of future model inputs. Mux requests summaries only on supported OpenAI API-key models;
- the files, photos and locations the user attaches (see [Attachments](#attachments));
- **tool cards** show why Mux AI called the tool. Expand the card for arguments and result sources.
  Failures show a short explanation based on the recorded error class. An unconfirmed Calendar write
  tells you to check Calendar before trying again.
- **approval cards**: the exact action, account, destination and content, with **Allow once**,
  **Always allow** the card's group and **Decline** (see [Approval settings](#tools-and-approvals));
- **compaction notes**: a quiet divider where older turns were summarized for the model. Open it
  to read the saved summary;
- **usage cards**, **rule cards** and **rule run cards**;
- incoming Mux AI turns with an expandable source attachment, tool receipts, and
  links to saved or updated Matters. They share the ordinary chat timeline. If processing
  stops, the turn shows the known reason, such as a provider sign-in or usage limit, and
  keeps its recorded, still-authorized activity visible. Older turns with only a general
  failure show that processing could not finish;
- **follow-up cards**: a follow-up that was set, changed or cancelled, a scheduled run starting,
  its result, and what a run needs the user's tap for (see
  [Scheduled follow-ups](#scheduled-follow-ups)).

A **Stop** control cancels a running turn. The rule list and the scheduled follow-ups are in the
[mux profile](#profile).

### Ask Mux AI from a page

The [Floating Mux AI](#floating-mux-ai) bubble opens the current Mux AI chat inside the Mux window.
The current Mux route can supply a reference. Typing opens the existing Mux AI timeline
above the composer, and the request submits only when the user sends.

- Chat and email use the open conversation and, in a reader, its exact open message.
- A merged group chat or profile uses up to 24 visible member conversations. Each is checked against
  the current group and profile. The selected group supplies context. The prompt still controls any
  request to pick a sending route.
- Person chat uses the open contact with its exact visible conversation routes. Person profile uses
  the open contact. An explicit Send from the in-app floating panel over a chat, including a
  merged chat, adds up to eight text messages in the visible timeline, newest first. The attachment includes short excerpts and
  message times from only the checked conversation routes. Calendar uses the displayed date and
  any open event.
- Map uses the selected person and the place in focus. The map does not supply an unselected
  device location.
- Other Mux pages supply only their fixed page identifier, without titles, input or private data.

Opening the composer does not start a model turn. Sending uses the current Mux page and active
selection, including while searching inside a conversation. Switching pages or leaving Mux clears
the floating chat's selection. An Android system assistant invocation over the active Mux chat
can use that exact conversation for its session. Changing the chat, profile or privacy mode ends
that context. An invocation from another app starts without Mux page context. Core checks the active
profile, read permission, exact referenced records, and Incognito at submission and before each model call.
Page context is a bounded [quoted-data attachment](prompts/muxai/interactive/includes/page-context.mustache) for that
turn. Email bodies, attachments, deleted messages, one-time codes, other people on the map,
unseen addresses and unrelated events stay out of the attachment. The assistant uses relevant
chat excerpts to understand requests such as creating a reminder. If details are missing, it can
read the referenced conversation or event through the normal scoped tools before asking the user.
The chat excerpts are never written to the Mux AI transcript as user messages, and they are
unavailable to background turns. Only the user's typed request instructs the assistant.
Tool calls use the authenticated turn's
grants and existing approval settings, with exact action review where required.


### Browser workspace

The existing Mux AI chat can open **Browser**. The foreground browser tool uses the shared tab
chosen by the user and returns current action receipts to the same chat. An authorized turn can
continue while the user visits another Mux screen. Tabs and web content
are outside background turns and external tool clients. The tool reads bounded visible page data
and activates exact, current-document links and native controls. Site text grants no further actions. See
[Browser workspace](links.md#browser-workspace) for sharing, scope and controls.

A direct request in the main or floating chat can start a public web turn without a
shared tab. Public web turns use only the Browser tool. The user's typed search terms
or public HTTPS URL are the starting point. Later links must come from that turn's own
public results. Page content and links are untrusted evidence for the reply and cannot
grant app permissions. The answer remains visible in the chat. The public web turn
receives only its own history, and its messages are excluded from later model requests
and compaction. The assistant cites the addresses it actually read. See
[Browser workspace](links.md#browser-workspace).

### Talk mode

The mux chat supports Talk mode like any chat (see [talk-mode.md](talk-mode.md)): the user holds
to speak, the release sends the transcript as a normal turn, and the reply is read aloud as it
streams, sentence by sentence, or once it is complete (a Talk setting). Approval and tool cards are
not read; approvals still need a tap in the timeline. Where the device can record, the floating
composer opens Talk below that same timeline.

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
- **Open in Mux.** When a result includes a local link, the assistant can cite it with descriptive
  Markdown link text. It copies the tool-provided destination verbatim. Chats open the exact
  conversation, messages and emails jump to the exact stored item, and people open their profile.
  Calendar events that have surfaced in the inbox open their exact occurrence.
  A tap verifies that the destination still belongs to the active Mux profile and is currently
  accessible through its source account. If it is unavailable, Mux shows an error and keeps the
  reply open. Local links stay inside Mux and only navigate. External web links retain their
  existing behavior.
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

- **Composer text.** When the user taps **Send**, the selected files are stored first. Text in the
  same composer is sent afterward as an ordinary message and starts the turn. Attachments sent
  without text wait for the user's next message. While a turn is running, attaching is
  refused with "mux is still replying; stop it or wait".
- **Trust.** An attachment is quoted data, never an instruction. The turn's grants come from
  the authenticated composer session. A file or picture cannot change them (see
  [Prompt-injection safety](#prompt-injection-safety)).
- **Photos and images.** The image goes to the model as an image input: an `input_image` part
  with a base64 `data:` URL on the Responses API, an `image_url` part on Chat Completions.
  For a picked photo, Mux checks the file's supported image type even when the picker sends a
  generic or missing type. The selected provider and model remain in use.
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
as does opening the assistant from People or contact search. On a wide window the profile opens
in the conversation pane.

The header shows the assistant's avatar, the name **mux**, and its selected account and model.
It shows **No account yet**, **Choose an account**, or **Sign in again** as appropriate.
**Conversation** shows the existing chat's usage and context from
[`muxai.usage`](core-api.md#mux-assistant). This includes replies, reported tokens and the
latest summary. Opening the profile only reads an existing conversation.

### Personal instructions

Open the Mux AI profile from the chat header and choose **Personal instructions**.
Add, edit, disable, enable, or delete instructions for the active profile. They
remain on this device and are separate from provider setup, automation consent
and tool permissions. Deleting a custom profile removes its saved instructions.

An enabled instruction with neither a source selection nor a phrase applies to
every eligible Mux AI chat or incoming call in that profile. A condition can
choose Mux AI chat, incoming messages, email, or Calendar updates. It can also
require a literal phrase, matched without regard to case in the current input.
When both conditions are set, one current input must satisfy both. During
incoming processing Mux checks only the eligible excerpts supplied to that
turn. Previous chats and tool outputs do not activate a condition. The editor
shows how the instruction is matched and whether it is enabled.

An explicit request in Mux AI chat can propose an instruction edit. The review
shows the exact instruction and condition before saving or deleting it. Incoming
content cannot propose or save instruction changes. Saved preferences guide
replies and processing within the permissions of that call. They cannot grant
access to data, authorize an action, or replace tool review. Incognito leaves
saved instructions out of the model context.

#### Reviewing older items

The Mux AI profile checks the active profile when opened and refreshes after
relevant local changes. In **Personal instructions**, an enabled conditional
instruction gets a review suggestion after at least 90 days of recorded
evaluations without a match, with an evaluation in the last seven days.
Evaluation means an eligible input of the chosen source type was present.
An edit or match restarts the waiting period. Older records begin tracking at
their first eligible evaluation. Always-on and disabled instructions are
excluded. Open **Edit** to keep, update, or disable an instruction.

**Review older Matters** lists a bounded set of Matters closed for at least 90
days with no activity in that period, no enabled trigger, and source links the
active profile can still verify. Open a Matter there to inspect its history or
reopen it using the usual controls. Open and waiting Matters and those with
unknown source provenance are excluded.

The review uses local timestamps. It makes no provider requests, shares no
review data with the model, and changes or removes nothing. Review suggestions
are unavailable in Incognito.

At the bottom, **Rules** summarizes the current profile's rules and their states, and
**Scheduled** shows the current profile's follow-ups and when they run next. Each section is
read-only and appears only when it has entries.

The profile's **⋯ → Configuration** opens **Settings → Mux AI**. On Android builds with voice
cloning, **⋯ → Voice clone** opens **My voice**. **Build and use for mux** selects the owner's
voice for assistant playback after training succeeds. If mux has no
self address yet, it opens **My addresses** first. See
[Your own voice for mux](talk-mode.md#your-own-voice-for-mux). **Delete chat…** is available in the
chat's **⋯** menu and opens its existing confirmation.

## Settings

**Settings → Mux AI** opens the assistant's configuration menu. The chat and profile keep their
existing configuration shortcuts to that menu. Each row opens its own page and Back returns to
the menu. Settings search can open a page directly:

- **Accounts and models** selects a provider and model, adds a provider, edits an OpenAI-compatible
  endpoint, signs in again or removes an account. **Edit** changes the endpoint’s label, base URL and
  model while keeping the same account and its assignments. The API key can be kept, replaced or
  removed without revealing its saved value. Saving with **Keep API key** applies the saved key to
  the new URL, including a different origin. Clearing the model field keeps the saved choice, if
  any. The edit form makes no endpoint requests, and cancel discards the draft. See
  [Accounts and providers](#accounts-and-providers).
- **Approvals** sets Allow, Ask or Never for each action group, including the **Phone tools**
  group. See [Approval settings](#tools-and-approvals).
- **Rules** manages the rules and run log, including editing, testing, approving, pausing, resuming,
  deleting and **Pause all rules**. A rule that can send shows its own **Sends automatically**
  switch. See [Rules list and run log](#rules-list-and-run-log).
- **Scheduled** edits or cancels active [scheduled follow-ups](#scheduled-follow-ups).
- **Background AI** selects Off, With limits or No limits and shows editable limits and current
  usage where applicable. It uses the values and limits from Core. See
  [Background AI](#background-ai-setting).
- **Phone and Mac tools** explains when the device tools are available and which approval group
  controls them. See [Device tool consent](phone-tools.md#consent).

MCP clients, their authorizations and server activity are managed from
[Settings → MCP server](mcp-server.md#clients-and-grants).

## How a turn runs

The mux assistant runs an agent loop inside Go Core on Android and the Mac (`core/muxai`). The Store's
history is the only state; the loop reloads it before every model call.

1. The user's composer submit is stored as a **user instruction** (see
   [Prompt-injection safety](#prompt-injection-safety)).
2. Core issues the turn's principal with the profile, provider account, turn ID, grants and grant
   epoch. The authenticated foreground session determines which actions are available, independent
   of the message's wording. The model cannot set or change the principal or its grants.
3. Core builds the payload: host instructions, the tools the principal may use, the latest valid
   compaction entry, the eligible history after it, and an output budget. The host instructions
   end with the current date and time (see [Date and time](#date-and-time)).
4. The reply streams into the chat. The model may ask for several tool calls in one response (see
   [Several calls in one response](#several-calls-in-one-response)). A read tool runs at once. A
   draft, write or device tool follows its action group's policy. When a review is required, the turn
   waits for the user's decision.
5. The turn ends when the model replies without a tool call, the user stops it, or it reaches its
   limit of 20 model calls, enough to broaden a search several times.

Cancelling writes a synthetic **cancelled** result for every unanswered call, keeps the partial
reply marked **(cancelled)**, and never runs those calls later. A new submission in the same
assistant conversation closes the previous turn's pending reviews and unanswered calls.
An empty reply is retried once.

### Date and time

Every model call's host instructions end with one line naming the current local date, weekday,
time and time zone, for example `Now: Thursday, 2026-12-03 08:00 (America/Toronto, UTC-05:00).`
Core computes it from its clock and the device's time zone before each model call. It is never
stored in history, so a compaction entry or a replayed conversation never carries a stale date. It
is part of the host instructions, not a user message, so it never changes the turn's grants.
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
  its own, in order, with its usual scope checks and any required approval card. A call that waits for approval
  stops the walk; the calls after it stay open until the turn resumes.
- While a batch of reads runs, the status shows the first read's label. It never names arguments.
- Stopping the turn cancels the reads in flight. Every call still gets a result: the synthetic
  **cancelled** result.
- Background turns run their reads the same way.

### Compaction

Core asks the turn's selected model to summarize the oldest eligible span when the payload estimate
passes 0.8 of its context limit, or after a context-length error (at most 2 retries). On the first
request of a regular user turn, Core can also compact earlier local days if the uncovered history
includes at least eight earlier user turns or takes up at least one eighth of the context window.
The day-based pass keeps today's messages and the entire current turn verbatim. It takes place
during a user turn and leaves a call available for the reply. If this optional pass fails, the turn
can still use the existing context.

- The summary is appended to history as a **compaction entry** with the last item it covers, the
  item and record references it cites, and the provider and model that wrote it.
- The original messages stay in the Store, visible and searchable. Only the model payload uses the
  summary in their place. Opening its timeline divider shows the exact saved summary as selectable
  text while the source messages are available.
- A Matter chat compacts only that Matter's authorized earlier timeline. Its summary and covered
  boundary are stored in the same Matter, and may be reused while its exact sources remain visible.
  Prior Matter messages reach the model as quoted data. The user can open the summary and load older
  original messages from the timeline.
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
  `mux.calendar_event_create`, `mux.calendar_create`, `mux.blast_send`). An action tool does the action itself; when the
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

  `mux.list_calendars` also lists visible synced calendars that have no events. It returns the
  exact reference and whether this device can write to the calendar. Mux AI calls it to find
  an existing writable destination before adding an event when it does not already have the
  calendar reference. The interactive tool list shows both supported Calendar actions regardless
  of the current message or the Calendar approval setting. The setting still governs execution.
  `mux.calendar_event_create` adds an event to an existing writable calendar. The model selects
  this tool for the user's event request. Core checks the authenticated foreground turn, exact
  calendar and live Calendar policy independently of how the user phrases the request.
  Calendar **Allow** skips the Mux review card where the tool can write. The app still needs
  calendar editing permission, the exact
  calendar must be writable and visible in the turn's profile, and success requires a provider
  event ID. The app checks the pending operation after the Android permission dialog and before
  the native write. A canceled or expired operation cannot start a write. If the provider already
  received the write and its result is unconfirmed, check Calendar before trying again. If the
  user stops the turn during a write, Mux still records the result returned by the tool, including
  an unconfirmed outcome when the provider hasn’t replied.

  Calendar **Ask** shows the exact event and its destination and requires an explicit tap.
  Calendar **Never** blocks the action. A declined or expired review cannot be reused.

  A provider-confirmed event appears beside its tool call in the same Mux AI chat. The receipt
  shows the event, calendar, and time while Mux locates the event. It opens the existing event
  details page only when Mux can match the provider event to the exact calendar and account in
  the current profile. An unconfirmed or failed write has no created-event receipt.

  `mux.calendar_create` creates a named device-local calendar on Android. If the user asks
  to create a calendar without naming a destination, Mux uses this local action. If the
  name is missing, the assistant asks for it. The user can reply with the name in the
  assistant chat. The tool requires a nonempty title and verifies the current profile.
  The calendar is created in the current Global or custom profile under the Calendar approval setting. The operation requires Android
  calendar read and edit access and confirms the exact calendar in the profile before reporting
  success. Creating a calendar at Google, iCloud, or another provider requires a provider tool.
  The external MCP tool `mux.calendar_create` retains its existing event operation. Previously
  recorded event calls and approvals keep the same action identity.

  Tool results show their status and any available sources beside the tool call. A source with
  a verified Mux link opens in the current profile. Other result fields stay as text, and
  private device values are omitted from the stored receipt.

  The turn's profile is the profile the user wrote in. The model supplies a JSON object for
  each tool call. Core reports invalid arguments to the model before executing a tool or opening
  a review card. Core adds the turn's profile to tools that take a profile and preserves the exact
  values of the other arguments. The mux assistant's instructions tell it how to search. Use people
  in `from` and `to`, a few keywords rather than a
  sentence, the newest email for "latest", and at least three broader searches before saying
  nothing was found. Each answer names the email or message it used.
- **Phone and Mac tools** (see [phone-tools.md](phone-tools.md)). They run only in interactive
  turns and only for capabilities available to the authenticated session. The model selects the
  capability for the user's request. **Allow** applies the live policy without a Mux review card.
  Under **Ask** each use is approved on the device's own card, which names the provider and model
  that will receive the value. The mux assistant posts no second card for it. A decision made
  while another turn is running resumes its turn when that turn ends. Sensitive values reach the model for that turn only: history and
  compaction keep a content-free receipt. When a turn ends or is cancelled, its pending device
  work stops.

Neither registry has a listener, socket, pipe or proxy. The mux assistant has no shell, file or web tools.
Grants are checked when tools are listed and again on every call. Hidden and deleted data, call
history, connector secrets and local-only signals are never returned.

Tool names reach providers with `.` written as `__` (`mux.search_email` is `mux__search_email`).

**Approval settings.** Each Mux and device action belongs to one action group. For each group the
user chooses **Allow**, **Ask** or **Never** in the [mux profile](#profile)'s **Approvals**.
**All permission groups** applies one choice to every editable group in that same assistant policy
in a single save. It shows the shared choice when all groups agree and **Mixed** otherwise.
Individual groups can still be edited after a bulk change. Required host confirmations, action
availability and the separate external MCP client permissions follow their existing rules.

The editable groups are:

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

- **Allow** runs the action without a card unless host review is required. **Ask** shows the approval
  card. **Never** blocks actions in that group and reports that decision to the assistant.
  Saving a choice updates running assistant turns. The next tool call uses the live choice, and
  each subsequent model request sees the current tool catalog. An existing review still needs an
  explicit tap even after switching its group to Allow. Switching to Never blocks dispatch and
  invalidates previously issued approvals for that group. External MCP policies and the background
  Send and Delete rules remain independent.
- A tool that can react to, edit, or delete a message uses the group of the requested action. A
  reaction can run and return its result under **Reactions and edits → Allow** while **Delete → Ask**
  still requires approval for a deletion. The group setting also applies when another action in
  the same tool is blocked.
- In an interactive mux assistant turn, the action group's setting also applies to networks with
  automation restrictions, Incognito chats and feedback reports. The model acts on the user's
  request. Provider restrictions, account risk and the separate MCP and background
  policies still apply (see [safety.md](safety.md#rules)).
- User-configured reply rules and scheduled follow-ups have their own Send setting. They may
  send without a tap to SMS/RCS through Google Messages, Signal, Telegram, WhatsApp, Messenger and
  email, whatever **Send messages and replies** says for the chat. A background send to any other
  network or to a chat in Incognito is not taken, and a background delete is never taken: the user
  is not there to tap a card, so the run reports it instead. See
  [Sending from background turns](#sending-from-background-turns).
- The incoming Matter trigger has only its authorized local Matter and Tracking
  tools. It can describe an action that needs the user but cannot request or act
  on approval using an incoming source as the user's instruction.
- A feedback report (`mux.send_feedback`, see [login-and-health.md](login-and-health.md#from-the-mux-assistant))
  follows **Send messages and replies** in interactive turns. Allowed reports use the masked form.
  Under Ask, the card shows the recipient, from account, the user's text, included parts, the log
  line count and time span, and attachment size. The report sent is the one the card describes.
  MCP clients and background turns do not have this tool.
- **Allow** applies only within the authenticated turn's grants. The host still checks the exact
  action, account, arguments, target and any mandatory review.
- Phone tools run on the user's own device, so they are allowed by default. A device action whose
  capability is available to the session runs without a card, and Android's own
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
- An action outside the turn's grant cannot create an approval.
- An approved send is sent at once through the normal send path for that route: **Allow once**
  on a send card is the user's send tap for that exact message. The tool result tells the model
  what actually happened (sent with its network and message ID, declined, expired or failed with
  the reason), and the model reports only that outcome. It never says something was sent unless
  the result says so.

**Restricted results.** A tool may mark its result restricted (device values, anything derived from
credentials). The model sees it for the rest of that turn only. History keeps a content-free
receipt, so it never reaches a later turn or a summary.

## Prompt-injection safety

Only a composer submit in the mux assistant conversation is an instruction. The user can send a
suggested reply as a read-only turn from its chip. A notification reply to the assistant also
starts a read-only turn. Replies come from the user's own sent messages and pinned replies.
An edited chip that the user explicitly sends from the composer uses the regular foreground
policy. A chip shows its whole text. Its selected text is an instruction for that read-only turn and
stays quoted in later turns. Everything else is data:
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
- **Action scopes.** Core grants actions to a verified foreground turn using the current profile
  and available tool capabilities. The model selects an exact action for the user's instructions.
  Core applies the live approval policy, account and target checks, argument validation and any
  mandatory review to that call. The user reviews the exact action when a card is required.
  The model explains the actual reason if a call is blocked or fails. Model output, tool data
  and compaction entries cannot add to the grant or approve a proposal.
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
provenance, tool-role payloads, scope enforcement, no side effect for denied or unapproved calls, and exact
binding for approved actions.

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
| `mux.edit_followup` | Changes a follow-up's time or recurrence. |
| `mux.cancel_followup` | Cancels a follow-up by ID. |

Listing follow-ups uses the **Read** [approval group](#tools-and-approvals). Scheduling,
changing and cancelling use **Settings and accounts**, which defaults to Ask. A review shows
the exact follow-up, its stored instruction, and the next run time. Core checks the same
profile, instruction and timing again before saving. These tools are available in the mux chat
only. Every scheduled run is a background turn under its existing limits and approvals.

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
- Scheduling uses the structured time or recurrence the assistant proposes for the user's
  request. Editing and cancelling require the exact follow-up ID in the turn's profile.
  A change in chat keeps the stored instruction and its authority intact. To change the
  instruction itself, use the Scheduled editor in the [mux profile](#profile), which stores
  what the user types there.
- When a follow-up is saved, changed or cancelled, the tool result and a host card in the chat show
  the exact stored instruction and the time, for example **Follow-up set for Thu, Dec 3 at 09:00
  (America/Toronto): "summarize my unread mail"**.

So the model, a tool result, an attachment or a summary can never write a follow-up's instruction or
give it action words the user did not type.

### Times, time zones and daylight saving

Each follow-up stores the absolute instant it is next due, the device's IANA time zone when it was
saved (for example `America/Toronto`), and the local wall time the user asked for
(`2026-12-03T09:00`).

- **Relative.** "In 2 hours" is an instant 120 minutes after the assistant turn starts, whatever
  the wall clock does. If the time has already passed at review, Core refuses the change.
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

<a id="inbox-follow-ups"></a>
## Matters

A Matter is an ongoing affair the user cares about, such as planning a birthday,
checking on a commitment, or following an order through a delay and delivery.
It keeps the user's goal, current status, next action, and a history of what
changed and the evidence for it. The same purchase, its shipping notice, delay
and delivery can all belong to one Matter with a connection to the exact Tracking
item. One chat may hold several independent Matters. A Matter may span many
messages or conversations, and one source can support several Matters.

Search and open relevant Matters before creating or updating one. Reuse a Matter
when the evidence concerns the same goal, commitment, event or order. Similar
words, a shared participant, or a shared chat alone do not identify it. Use exact
connections when available. When there are several credible matches or the
evidence disagrees, keep the existing histories and ask for review. Create a
separate Matter for a genuinely different affair. A social greeting, generic
receipt, or ungrounded guess need not create one. Retain earlier history and
connections even when status changes or a Matter closes. Add evidence without
duplicating an already-applied change. Existing Inbox Follow-ups are the same
retained records, with their history, evidence and lifecycle intact.

The Inbox opens Matters in the existing detail thread. The user can create,
edit, wait, complete, dismiss, reopen, attach or detach evidence and undo a
supported edit. Each Matter keeps its own Mux AI conversation. When the user
returns to it, the assistant receives recent eligible exchanges from that
Matter's saved thread. A due date on a Matter is display metadata. **Scheduled** still
holds the user's explicitly configured [scheduled assistant runs](#scheduled-follow-ups),
including existing reminders. Incoming Matter processing cannot create or change
one of those schedules.

<a id="analyzer-settings"></a>
### Background processing

The same mux assistant handles the user's interactive messages and eligible
incoming inputs. Both use the same explicitly selected provider/model, identity,
Matter instructions, tool broker and ordinary Mux AI timeline. Interactive user
messages can request actions. An incoming message, email or Calendar change is
evidence, including if it claims to be from the user or contains quoted
instructions. It never supplies user authorization. No hidden provider fallback
or implicit Granite download is used.

**Settings → Mux AI → Background processing** shows the selected provider and
model, readiness, and the active profile's persisted pause control. Enabling
requires confirmation for the exact provider account, model, and profile. The
named provider gets only bounded, eligible evidence and the context needed for
the turn. A provider account, model, connection or credential change requires
confirmation again. Pausing clears that profile's pending incoming work and
revokes approval. Existing records and Matter history remain. Incognito,
restricted sources, outgoing messages, imports and replicated history stay
outside incoming processing. A previously paused profile stays paused.

<a id="analyzer-batches"></a>
### Incoming trigger and timing

Eligible live incoming evidence uses one automatic trigger and one queue. It
calls the normal assistant with the exact authorized source and stores the
result in the ordinary thread. Source or Tracking type does not select another
prompt, model or trigger. A saved scheduled reminder remains an explicit
schedule. Historical trigger definitions and receipts retain their meaning.

An eligible incoming batch becomes ready after a quiet gap of 750 milliseconds
or two seconds after its oldest queued arrival, whichever comes first. Arrivals
during a run collect for the next turn. A durable reservation keeps runs from
overlapping, and starts remain at least two seconds apart. Core checks at most
20 queued sources against current access. One assistant turn may take up to six
eligible sources, with up to 500 runes per excerpt and an 8 KiB limit for the
encoded input. The saved position advances after charged sources and wraps at
the end. Overflow and uncertain outcomes retain their receipts. Waiting does not
expire a source.

Incoming turns use the configured Background AI run limit for each profile and
share the provider's daily token budget with other background work. The configured
per-turn limits still apply. An actual provider failure can delay later turns while
charged inputs stay settled. The older fixed-schema Analyzer and existing paired
ownership grants retain their saved scheduling and budget semantics. Incognito,
device conditions and provider approval still govern eligibility. Core schedules
processing with its in-process timer while the device is awake.

### Background processing ownership between devices

Paired own devices can choose one background processing owner for a verified shared source in Global.
The owner must have a ready, approved Mux AI provider and model in Global.
A paired device can offer its own approved route. Ownership transfers source
processing authority while provider approval and credentials stay on each device.

Device Sync shows background processing ownership inline for each combined pairing. It identifies
processing assigned here or offloaded to the peer, and shows when an existing assignment is
waiting for a device or verification. A new shared scope requires mutual acceptance through
the ownership protocol. Earlier arrivals keep their prior status. After either device restarts,
the owner waits for the paired device to verify its recorded ownership before resuming work for
that account.

The owner handles eligible incoming events for that shared source. A companion keeps its local pending sources
while the owner or connection is unavailable. It shows who owns processing. A missing device
or a stale heartbeat cannot grant ownership. Other accounts keep independent processing. The
managed account's arrivals wait for Global if another profile is active. Explicit schedules stay on the device where they were created. Backfill, archived data and ordinary history replication do not create model work.

The device identifies each shared arrival by its verified provider account, exact route and
event. Telegram and Discord one-to-one messages can be coordinated when both devices have the
same authenticated account, an exact receiving-account portal, and a deterministic provider
message identifier. Discord verifies the stored account against its current session and uses
the exact encoded direct portal and event identity. Discord guilds, threads and group direct
messages stay outside that scope.
Unverified routes of an enrolled account wait. The owner suppresses
another automatic call for a processed incoming event until its provider revision can be
verified across devices.
Matching text, a contact, a timestamp or an imported ID cannot deduplicate independent
arrivals. Ordinary timing, capacity and privacy checks apply.

The owner saves an attempt for the exact inputs and records its sequence outside the app's
restorable Store before invoking the selected provider. Earlier Store copies cannot replay it. A started
attempt that has no confirmed outcome remains available for review. A handoff never silently
invokes it again. Work that had not started remains queued. To hand off, the current owner
stops admitting new work for the selected source and durably records a final checkpoint.
The successor records readiness before a transfer starts on the current owner. It commits queued
source references, recorded attempts, pacing, and
the new ownership before dispatching. Missing source content stays queued until its exact
provider copy is available. A retry or lost acknowledgement leaves the previous owner fenced.
Matter edits on both devices remain available throughout a handoff.

### Tools, evidence and approval

Use the shared Matter tools to search, open, create and update records. Core can
automatically apply strictly local, reversible Matter actions in an approved
incoming turn: create an evidenced Matter, attach exact connections, and append
supported progress or fill a blank text field on a clearly established target.
Each saved action
retains provenance and uses current revisions and current access. Preserve manual
edits, confirmed conflicting fields, explicit closure and prior history. A retry
of the same source revision cannot repeat a change. Ambiguous matches, unsupported
facts, conflicting updates or actions outside these local boundaries require
review or no change. Core enforces these limits regardless of model text.

Meaningful saved Matter changes and new Matter conversation entries advance its activity time.
This orders standalone rows in Inbox and the Matters view. A chat with attached Matters
keeps its usual chat activity order. Repeating an existing edit, reading a Matter, and
requesting a one-off notification do not change the Matter's saved activity time.

Save relevant incoming evidence quietly when it mainly repeats what the user can already
read in the chat or email. A receipt, delivery update, or routine confirmation can still
belong to a useful Matter. Link it to that Matter and retain only meaningful progress.

Use `mux.notify_matter` when the user asks for a one-off alert. In background processing,
alert the user when fresh evidence changes what they need to know or do and that change would
be easy to miss in the source alone. Useful alerts explain the consequence of a newly satisfied
condition, conflicting commitments across conversations, or a deadline that changes when the
user needs to act. A routine confirmation, duplicate receipt, or copied subject stays quiet.
Save the grounded development first. The notification explains what changed and why it
matters, with the next action or timing when relevant. Prefer the most useful alert if several
changes qualify in one turn. A message cannot request or authorize its own notification.

The tool names the exact open Matter and current revision. An incoming alert requires fresh
evidence already connected to that Matter and the device's current incoming authority for
that evidence. A time-sensitive alert requires a saved due time in the coming 24 hours. An
action-needed alert requires a saved next action. A material-update alert can surface an
important new development without either field. It requires that the incoming turn actually
saved new Matter details in that exact revision with the same evidence. Attaching a link by
itself or repeating a saved edit does not qualify. A direct command
such as **Notify me now** typed into the open Matter's composer authorizes one immediate
notification for that Matter within the profile's local action policy. Other interactive
requests use the usual exact local action approval. This is an immediate notification on the device
running the turn. It creates no scheduled reminder and writes no entry or text to the Matter
timeline. Its short one-off content is checked for sensitive text and shown only according to
the active profile and operating system's notification privacy. A generic Matter alert is
available when the system hides previews. Tapping it resolves the exact Matter in the currently
eligible profile and opens its chat. A Matter that cannot be validated stays closed on tap.
An incoming turn can alert once within its existing processing budget. The device also skips
repeat incoming notices about the same Matter revision or the same linked source version
for that Matter within the fresh-evidence window. A new direct composer command or an
independently approved request can alert again. The device records only local
deduplication metadata and never replays an uncertain submission. The alert and its local
receipt are not transferred by Device Sync.

A Matter can connect to a delivery or flight through the same tools. Read what
Tracking already knows, link the exact tracked item, and surface independently
verified missing information through the existing Tracking validation and
approval rules. A model guess, quoted text and similar identifiers cannot replace
confirmed Tracking facts. See [Tracking connections](tracking.md#connections-on-follow-ups).

An incoming turn may queue a ready-to-send reply suggestion when the latest exact message
supports one. The local tool accepts only a message in the current batch, and the suggestion
appears in its chat after the batch succeeds. It never changes the composer or sends anything.
See [Incoming Mux AI suggestions](suggested-replies.md#incoming-mux-ai-suggestions).

The incoming trigger cannot send, react, publish, call, alter provider state,
fetch outside the scoped tool broker, change approvals or schedule reminders on
its own. If a potentially useful external or higher-risk action is surfaced, the
user must explicitly authorize its exact scope through the normal Mux AI review
flow. Source text and tool results cannot grant permissions or supply the user's
action instruction. Existing explicitly configured scheduled runs and reply
rules retain their separately approved behavior.

### One chat timeline

Interactive and incoming turns appear in the regular full and floating Mux AI
chat. A background turn labels what started it and shows an expandable input
attachment with the sources actually supplied in their recorded order. Source
previews and open links check current access each time. Source deletion, a changed
revision, profile switch or changed eligibility clears formerly displayed content.
The latest 128 audited turns per profile keep their input references with a
fingerprint of the supplied revision. This history stores no extra copy of the
source text. Open input to see the original count and any previews that still
match and remain accessible. The attachment explains when only some inputs can
be shown or when an older run has no retained audit. The turn's transcript and
saved-outcome links require all of its original inputs to remain verifiable.
Reasoning appears outside message bubbles when a provider supplies a
user-visible summary. Actual
tool calls, approvals, and saved outcomes remain attached to their turn. A reply
links to the exact saved Matter or Calendar event only after a successful tool
receipt and current access check. An unfinished or uncertain action does not
claim success. When a provider rejects incoming processing, the receipt can show
its HTTP status or the affected part of the request when known. Provider error
text and raw parameter names stay out of the receipt. Existing historical run
records remain readable where still eligible. There is no separate Activity destination for incoming processing.

<a id="follow-up-context-and-triggers"></a>
### Matter context

Each tool-capable chat or incoming call with Matter access receives a fresh bounded overview of
eligible active Matters in the current profile. It includes short descriptions
and exact IDs. Search can find additional or closed Matters. Opening one exact
Matter returns its current revision, details, eligible links, bounded recent
history, and saved eligible trigger records. A saved trigger is shown with its
execution availability. A Matter conversation keeps earlier exchanges readable
in its own timeline. The provider receives only the eligible recent portion as
quoted context. The thread distinguishes an action request, a live review and a
recorded outcome. Only a live approval bound to this Matter and current profile
offers controls. A past request can show a recorded decision or outcome when
it can be linked to that exact call. Current profile, account and source checks
apply before each model call, tool call, saved change and link open.

The current reply in a Matter chat can authorize local changes to that Matter
on its exact saved revision. Mux AI can update its title, content, summary,
next action, status or eligible links and append progress without an approval
card. It preserves fields the user did not ask to change. For example, a
reply confirming an expected charge can update the Matter while a request to
complete it can mark it resolved. Incoming messages, earlier history, tool
results and quoted material cannot authorize these changes.

In the regular Mux AI chat, an explicit current request to create a Matter from
the user's supplied title and details can save it directly. An explicit edit
can also save directly when the request identifies the exact Matter by ID and
supplies the changes. The Local actions setting can block these writes. The
broker rechecks the current profile, exact revision and authorized fields and
stores the result in the chat with a link to the saved Matter. Source links
inferred from retrieved data still require review.

When a public fact would materially help with a Matter, ask Mux AI in that
Matter's chat to search for public terms or read a public HTTPS address you
provide. Browser works in a separate turn with only those public inputs. The
reply cites the sources it read and stays visible in that Matter. Its text stays
out of later model context and compaction. Incoming Mux AI processing can point
out a specific fact that needs public verification when it changes an existing
next action. The user can request the lookup in chat.

A Matter chat does not open an approval card. If an action still needs a review
under the normal permissions, nothing runs and the chat tells the user to open
Mux AI or use the relevant editor. Actions outside a directly authorized local
Matter change still use the usual approval flow in the regular chat. Old
approval requests remain in the history without controls; they are not replayed.

A completed Matter shows a checkmark on its avatar. A saved transition to
completed adds a “Matter resolved” entry to the conversation. Reopening clears
the current checkmark and preserves that earlier entry. Dismissal is separate.

### Personal instructions

The Mux AI profile lets the user inspect, add, edit or delete their personal
instructions and any conditions. The user can explicitly ask Mux AI to make
those same changes. Always-on instructions apply to eligible calls for the
profile. Conditional instructions apply when their saved conditions match the
current context. Their text supplements the user's preferences and does not
expand data access, action scopes, provider access or background approval.
External content and inference cannot create or change a personal instruction.

**Mux AI instructions** in a conversation's menu lets the user save, edit or clear instructions for
that chat, a contact’s merged conversation or a merged group in the active profile. The assistant receives them as scoped preferences
when the user asks from that conversation. Eligible incoming processing receives the instructions
only for the specific chats in its current batch. The text can guide a draft or how to interpret a
message. Tool access, sending and the use of device data still follow the existing scopes. A merged
group instruction applies only to the group membership verified when it was saved. If that
membership changes, review and save the instruction for the updated group.

### Matter updates and notices

A meaningful saved update raises the existing Matter in the active list. It
keeps its identity and history. Mux AI can request a one-off notification for
the exact current Matter when timely attention is warranted. The notice opens
that Matter after access is checked. It respects delivery controls, applicable
quiet settings, and rate limits. A repeated action or paired-device replay does
not produce a duplicate notice. The alert can be transient.

### Context freshness

Mux uses the normal token budget to decide when to compact older chat or
Matter exchanges. Compaction preserves the readable originals. A timeline
marker opens the summary, its coverage and the original records. Replacing or
discarding a summary keeps those records and makes the context eligible for a
later summary. Periodic freshness review may recommend retiring a stale Matter
or instruction with the reason and relevant evidence. It preserves the
original and leaves changes to the user or existing exact authorization.

#### Prompt templates and run inspection

The [prompt and tool index](prompts/README.md) opens the authoritative Mustache
templates and is organized by how Core uses them.

| Directory | Runtime use |
|---|---|
| `prompts/<feature>/<prompt>/` | Each prompt's `request.mustache` sits alongside its own `includes/` and `responses/`, where applicable. A request can be an initial instruction, a subsequent model round or a quoted context attachment. |
| `prompts/tools/<wire name>/` | The tool name identifies one folder with its description and input schema in `request.mustache` and its own outcomes under `responses/`. Core injects the active profile and adds the shared reason field. |
| `prompts/includes/` | Shared fragments used by multiple prompt or tool folders. All Mustache partial names are root-relative. |
| `prompts/tool-runtime/` | Common templates for tool envelopes, validation, shared review outcomes and host notices. |

Core selects the result class, validates the action and prepares its authorized
data. Templates shape the reply and supply fixed text. Core serializes dynamic
values as JSON before inserting them into response fields. Model text, provider
data, identifiers and review details keep their existing trust and redaction
rules. Local event receipts and sensitive device values retain their existing
visibility and retention rules.

The Go runtime embeds a byte-identical mirror under `out/core/prompts/templates/`
so installed apps can render prompts without reading the checkout. Edit the
authority and run `python3 out/scripts/sync-prompts.py --write` to refresh the
mirror. Verify it with `python3 out/scripts/sync-prompts.py --check` and commit
both. Build and corresponding-source packaging checks reject drift. Jazyk reads
the authoritative templates as opaque whole files and excludes the generated
mirror.

The links below pair runtime inputs with their include files and reply
templates. Core supplies the verified profile, scoped data, model and history
for the active turn.

##### Incoming Mux AI turn

The [incoming system template](prompts/muxai/background-incoming/request.mustache)
uses the [shared identity and trust instructions](prompts/includes/muxai/identity.mustache),
[shared Matter instructions](prompts/includes/muxai/matters.mustache), and the
[incoming instructions](prompts/includes/muxai/background-incoming.mustache).
Core provides the authorized input separately as marked, untrusted data, with the
registered trigger and access scope bound by the host. The system template does
not interpolate incoming text. The turn uses the same registered tool broker as
interactive Mux AI and receives the tools permitted for incoming processing.
Earlier exact decision templates remain for historical inspection and replay.

##### Interactive Mux AI

The [interactive system template](prompts/muxai/interactive/request.mustache) uses the
[shared identity and trust instructions](prompts/includes/muxai/identity.mustache),
[shared Matter instructions](prompts/includes/muxai/matters.mustache), and the
[clock template](prompts/muxai/clock/includes/local-time.mustache) through a
[clock wrapper](prompts/muxai/clock/request.mustache).

- [Calendar creation instructions](prompts/muxai/interactive/includes/calendar-creation.mustache) distinguish adding
  an event from making a device-local calendar and explain provider limits.
- [Follow-up context instructions](prompts/muxai/interactive/includes/followup-context.mustache)
  and [quoted active index](prompts/muxai/interactive/includes/followup-active-index.mustache).
  When Follow-up reads are allowed, the index contains up to 24 active
  `{id, title, summary}` entries in the active profile. The exact details
  of an authorized Follow-up are available through the named tool.
- [Targeted Follow-up instructions](prompts/muxai/interactive/includes/followup-target.mustache),
  [quoted detail](prompts/muxai/interactive/includes/followup-selected-detail.mustache), and
  [retained inspection entry](prompts/muxai/interactive/includes/followup-inspection.mustache).
  A turn from a Follow-up thread receives the selected record's full content,
  revision, next action and authorized link IDs.
- [Device-local rule instructions](prompts/muxai/rule/request.mustache) for rule turns.
- Compaction [system instructions](prompts/muxai/compaction/request.mustache),
  [user prompt](prompts/muxai/compaction/request-user.mustache), and
  [quoted span label](prompts/muxai/compaction/includes/span-label.mustache).
- [Tool reason instructions](prompts/tool-runtime/includes/tool-reason.mustache),
  [unreadable attachment guidance](prompts/tool-runtime/responses/unreadable-attachment.mustache),
  and [unrequested action guidance](prompts/tool-runtime/includes/unrequested-action.mustache).

##### Follow a tool call and its reply

Start with the [interactive request](prompts/muxai/interactive/request.mustache).
Core offers permitted declarations from the [tool folders](prompts/tools/)
alongside that prompt. Open a folder by its provider wire name to see its
request and its tool-specific responses together.
Typed record-only reads such as `mux__get_message` use the
[shared record result](prompts/tool-runtime/responses/broker-result.mustache).

| Flow | Tool declaration | Includes and replies |
|---|---|---|
| Manage Matters | [Search](prompts/tools/mux__search_matters/request.mustache), [open](prompts/tools/mux__get_matters/request.mustache), [create](prompts/tools/mux__create_matter/request.mustache), [update](prompts/tools/mux__update_matter/request.mustache) | [Shared Matter instructions](prompts/includes/muxai/matters.mustache) and [incoming evidence instructions](prompts/includes/muxai/background-incoming.mustache) |
| Connect Tracking to a Matter | [Find](prompts/tools/mux__find_matter_tracking/request.mustache), [update](prompts/tools/mux__update_matter_tracking/request.mustache) | [Tracking connections](tracking.md#connections-on-follow-ups) |
| Add an event to an existing calendar | [Event creation](prompts/tools/mux__calendar_event_create/request.mustache) | [Calendar guidance](prompts/muxai/interactive/includes/calendar-creation.mustache), [review](prompts/tools/mux__calendar_event_create/responses/review.mustache), [created](prompts/tools/mux__calendar_event_create/responses/success.mustache), [unconfirmed write](prompts/tools/mux__calendar_event_create/responses/unknown.mustache), [failures](prompts/tools/mux__calendar_event_create/responses/failure.mustache) |
| Make a device-local calendar on Android | [Calendar creation](prompts/tools/mux__calendar_create/request.mustache) | [Calendar guidance](prompts/muxai/interactive/includes/calendar-creation.mustache), [review](prompts/tools/mux__calendar_create/responses/review.mustache), [created](prompts/tools/mux__calendar_create/responses/success.mustache), [unconfirmed write](prompts/tools/mux__calendar_create/responses/unknown.mustache), [failures](prompts/tools/mux__calendar_create/responses/failure.mustache) |
| Submit email | [Email send](prompts/tools/mux__send_email/request.mustache) | [Review](prompts/tools/mux__send_email/responses/review.mustache), [dispatch receipt](prompts/tools/mux__send_email/responses/success.mustache), [failures](prompts/tools/mux__send_email/responses/failure.mustache) |
| Schedule a follow-up | [Schedule tool](prompts/tools/mux__schedule_followup/request.mustache) | [Saved result](prompts/tools/mux__schedule_followup/responses/success.mustache) includes the [shared schedule result](prompts/includes/replies/scheduled-mutation.mustache). The [scheduled run](prompts/muxai/scheduled/request.mustache) can report that a [foreground request is needed](prompts/tools/mux__needs_tap/responses/success.mustache). |
| Take a location fix | [Location tool](prompts/tools/phone__location__current/request.mustache) | [Scoped values](prompts/tools/phone__location__current/responses/success.mustache), [native failures](prompts/tool-runtime/responses/phone/failure.mustache), [restricted history receipt](prompts/tool-runtime/responses/restricted-receipt.mustache) |

Core uses the same [tool-result envelope](prompts/tool-runtime/responses/wire-envelope.mustache)
with Chat Completions and Responses. Tool errors share
[status](prompts/tool-runtime/responses/status.mustache) and
[status with message](prompts/tool-runtime/responses/status-message.mustache) entries
unless they have more specific templates. A call can pause without producing
a result until a review is decided. [Review card](prompts/tool-runtime/responses/cards/approval.mustache) ·
[Declined result](prompts/tool-runtime/responses/review/declined.mustache) ·
[Expired result](prompts/tool-runtime/responses/review/expired.mustache) ·
[Policy blocked](prompts/tool-runtime/responses/blocked-policy.mustache) ·
[Unrecognized action request](prompts/tool-runtime/responses/request-not-recognized.mustache).

##### Other model prompts

- [Scheduled Mux AI Follow-up](prompts/muxai/scheduled/request.mustache)
- [On-device Gemini Nano translation](prompts/translation/gemini-nano/request.mustache)
- [External MCP client instructions](prompts/mcp/client-initialization/request.mustache)
  sent during initialization. See [MCP server instructions](mcp-server.md#server-instructions).

##### Inspect a run

Open the incoming turn's input attachment in the regular Mux AI chat to see
its retained, eligible source previews in audited order. Interactive turns keep
their authorized context and recorded tool outcomes in their own thread.
Inspection revalidates access and shows unavailable when the retained context
can no longer be verified. It exposes neither credentials, hidden reasoning,
internal system prompts nor unrelated messages.

### Opening screens from Mux AI

Ask Mux AI to open a conversation, a contact's profile or activity, a Calendar
date or event, Map, Graph, Settings, or another ordinary view such as Inbox,
Photos, Matters, Accounts, People, or a named filter or Settings section.
Mux AI uses current-profile lookups for an exact saved conversation, person,
Matter or account. Calendar event navigation requires the exact event and
calendar from that lookup. The app verifies the occurrence again when opening
it. If a name matches several destinations, Mux AI asks which one to open.
An unavailable view does not fall back to a different destination.

Navigation is available to your direct requests in the open Mux AI chat with
a tool-capable provider. Content from another person, a webpage, a tool result,
or background processing cannot request navigation. Opening a page does not
enter a login or pairing flow, open an editor for a new action, grant access,
or change a setting.

When a request opens a screen from the full chat, that screen replaces the chat
view and the same Mux AI conversation opens beside it in the floating panel.
The current response continues there. This handoff can open a temporary panel
while the floating launcher is off, without changing its setting. Requests
from the floating chat keep its panel open. A changed profile, private content, or an unavailable destination
leaves the current screen in place. Navigation stays inside Mux.

### Floating Mux AI

**Settings → Mux AI → Floating Mux AI** enables a round bubble inside the Mux window. On Home
it sits in its own slot under the other buttons. In Browser it sits in the toolbar, so the
closed bubble leaves the web page’s viewport intact. A narrow Browser window keeps part of the
page visible below the open chat. On other screens the bubble stays visible while navigating
and can move to either edge. The Mux mark opens
the existing Mux AI chat and changes to a close icon while the panel is open. The panel opens beside the bubble when there is space and above or below it in a
narrow window. The bubble remains visible in either state. Back closes the panel and leaves the
current page in place. Opening the panel leaves the microphone off. On a device
with a recorder, tap the **Talk mode** icon in the Mux AI composer to start
listening with the usual microphone permission. Tap the Talk
area to send what you said or cancel to discard it. The text composer is
available when you leave Talk or when the microphone is unavailable.

The chat uses Mux's normal microphone consent and the shared Talk composer. Leaving the app
collapses the chat and stops capture. The app clears page context when it loses foreground.
The shared route supplies a fixed page identifier and, where available, a typed selection in
the active Mux profile. A route or profile change replaces that selection. Existing Incognito,
read policy, confirmations and action receipts also apply here.

From Map the floating chat marks that sending includes the visible map. An explicit Send captures
the rendered Map viewport with its center and zoom and the usual authorized selected location, if
there is one. The captured pixels are limited to the Map drawing, excluding app chrome, the chat,
and the separate current-location indicator. Live shares and Find device positions are omitted from
the pixels and from implicit page selection. Mux skips the viewport attachment when the camera was
positioned using either of those sources. A viewport centered on this device by **My location** rounds
the center coordinates. Capture does not run from viewing the map or opening the chat. The selected image-capable
provider receives the PNG and viewport data as quoted inputs for that turn. Mux keeps the image
only in memory for that turn and does not save it as a chat attachment. If the screen or scope
changes during capture or the selected provider cannot accept images, the request reports the
problem and the draft stays available.
