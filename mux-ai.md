# Mux AI

Mux AI is an assistant the user adds from **Accounts → Add account → Mux AI**. It is a regular
mux network (`mux_ai`) with one contact, **Mux AI**, and one ordinary conversation. That
conversation sorts, mutes, archives and counts unread like any other chat. The assistant reads the
user's mux data through private in-process tools and proposes actions the user approves in that
chat. It never sends a message by itself.

The user pulled Mux AI forward (see [roadmap.md](roadmap.md)). Android, verified on the Galaxy S23,
and macOS ship together.

## Accounts and providers

A Mux AI provider account is a credential behind the one Mux AI contact. Adding a second account
never adds a contact or a conversation. Setup offers two providers:

- **Sign in with ChatGPT.** Mux's own OAuth login, described below.
- **OpenAI-compatible endpoint.** A base URL, a model name and a bearer key. The adapter speaks
  OpenAI Chat Completions (`POST <base>/chat/completions`). An endpoint whose base URL is
  `https://api.openai.com/v1` uses the Responses API instead. The URL must be HTTPS, except for a
  loopback address (`127.0.0.1`, `::1`), which may use plain HTTP. OAuth for generic endpoints is a
  later phase.

There is no Claude subscription option. Mux runs no vendor runtime as a child process and hands no
tool pipe to one.

The composer shows the current account and model. A change applies to the next turn. A running turn
keeps its account until it completes or is cancelled. Each reply records and shows the account,
provider and model that wrote it. When the provider does not name the serving model, the reply says
**Model not reported**.

Each account appears on the Accounts page with the normal login health (see
[login-and-health.md](login-and-health.md#account-health)). **Remove** deletes its credentials
locally. The conversation and its history stay until the user deletes the chat. With no account
left, the composer offers **Add a Mux AI account**.

### Sign in with ChatGPT

Mux implements OpenAI's published [Sign in with ChatGPT](https://developers.openai.com/siwc) flow
for local apps: authorization code with PKCE S256 and a loopback redirect. Mux never poses as the
Codex client and never calls ChatGPT's private `backend-api`.

1. **Start.** Core generates a PKCE verifier (64 random bytes, base64url) and its S256 challenge,
   32-byte random `state` and `nonce` values, and loads or creates a random per-install
   `ext_agent_host_id`.
2. **Listen.** Core binds a single-use HTTP listener on `127.0.0.1:1455` only, never a wildcard or
   LAN address. If the port is taken, setup stops with **Another app is using the sign-in port.
   Close it and retry.** The listener serves only `/auth/callback`, answers 404 to anything else,
   and closes after one valid callback, a cancel, or 10 minutes.
3. **Browser.** Android opens the authorize URL
   (`https://auth.openai.com/api/accounts/authorize`) in a Custom Tab, falling back to an
   `ACTION_VIEW` intent when no Custom Tabs browser exists. The Mac opens the default browser. It
   is never a WebView: OpenAI's Google and Apple sign-ins refuse embedded WebViews. The request
   carries `client_id=dynamic_agent_client` on first sign-in (the issued `oaiapp_…` ID later), the
   scopes `openid profile email offline_access resource.invoke chatgpt.tokens.use.direct`,
   `resource=https://api.openai.com/v1`, `agent_name_hint=mux`, `ext_agent_host_id`, `nonce` and
   `state`.
4. **Callback.** Core compares `state` in constant time and accepts only the first matching
   callback. It stores the issued client ID, exchanges the code with the verifier at
   `/api/accounts/oauth/token`, and validates the ID token's issuer, audience, nonce and expiry.
   It reads only the email and plan claims, for the account label. A mismatched `state`, an extra
   callback or a request without a code gets 400 and is ignored.
5. **Return.** The callback page says **Signed in. Return to mux** and links to mux's deep link.
   Android also posts a local **Signed in** notification, because the Custom Tab may block a
   background activity start.
6. **Use.** Requests go to `POST https://api.openai.com/v1/responses` with `stream:true` and
   `store:false`. Mux omits the fields the preview rejects: system-role items,
   `previous_response_id` and `temperature`. Host instructions go in the top-level
   `instructions` field.
7. **Refresh.** Mux refreshes the access token when under 5 minutes remain, and once after a 401.
   It saves the rotated refresh token with compare-and-swap before dropping the old one, so two
   racing turns refresh once. `invalid_grant`, a reused or revoked refresh token, or a 401 from the
   refresh marks the account **Sign in again**, without retries. Network errors and 5xx back off.

[unverified] The exact refresh body, whether ports other than 1455 are accepted, whether
mux qualifies for the preview as a local app that is not open source, and whether a revoke
endpoint exists for the issued client. Phase 0 checks these on the S23 and the Mac before code
depends on them.

| Failure | Behavior |
|---|---|
| Port 1455 busy or denied | Setup stops with the message above. No fallback port. |
| Tab closed, or 10 minutes pass | The listener closes, the verifier is discarded and the account stays unconfigured. |
| `access_denied` or `subscription_sharing_user_not_eligible` | The provider's message, with a suggestion to use an OpenAI-compatible key. |
| Android kills mux during sign-in | On reopen: **Sign-in was interrupted, try again**. |
| Refresh token expired, reused or revoked | Login health shows **Sign in again**. Background turns for the account skip, with the reason in the run log. |
| 429 or 503 plan limits | A usage card in the chat with the reset time when given. Background turns stop for the account until then. |

### Credentials

Tokens, the issued client ID, the `ext_agent_host_id` and endpoint bearer keys live in Core's
secret store under `muxai/<account>/…` (see [data-model.md](data-model.md#secrets)). On Android the
store's key is wrapped by the Android Keystore; on the Mac by the Keychain. Access tokens stay in
memory. Credentials never go in the database, settings, logs, crash reports, the portable backup or
the chat.

## The conversation

The Mux AI conversation is ordinary: it appears in the hub, the Chats rail and search inside mux,
with read state, mute, archive and notifications. It holds:

- the user's messages, typed in its composer;
- assistant replies, streamed as they arrive, each labelled with its account and model;
- **tool cards**: the tool, its arguments and the sources of its result, collapsed by default;
- **approval cards**: the exact action, account, destination and content, with **Approve** and
  **Decline**;
- **compaction notes**: a quiet divider where older turns were summarized for the model;
- **usage cards**, **rule cards** and **rule run cards**.

A **Stop** control cancels a running turn. A **Rules** entry in the chat menu opens the rule list.

The Mux AI conversation is excluded from Mux AI's own tool search, from the MCP server, and from
person grouping, routing and broadcast audiences, so the assistant never ingests itself.

## How a turn runs

Mux AI runs an agent loop inside Go Core on Android and the Mac (`core/muxai`). The Store's
history is the only state; the loop reloads it before every model call.

1. The user's composer submit is stored as a **user instruction**. Core derives the turn's
   **intent scope** from that text alone (see [Prompt-injection safety](#prompt-injection-safety)).
2. Core issues the turn's principal: profile, provider account, turn ID, grants, intent scope and
   grant epoch. The model cannot set or change it.
3. Core builds the payload: host instructions, the tools the principal may use, the latest valid
   compaction entry, the eligible history after it, and an output budget.
4. The reply streams into the chat. Tool calls run in order. A read tool runs at once. A draft,
   write or device tool posts an approval card and the turn waits.
5. The turn ends when the model replies without a tool call, the user stops it, or it reaches its
   limit of 12 model calls.

Cancelling writes a synthetic **cancelled** result for every unanswered call, keeps the partial
reply marked **(cancelled)**, and never runs those calls later. An empty reply is retried once.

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

Mux AI calls two private in-process registries with the same `List(ctx, principal)` and
`Invoke(ctx, principal, name, args, approval)` surface as the MCP server's shared broker:

- **Mux tools**: scoped, receipt-free reads of chats, messages, people, email, calendar and
  eligible stories; local drafts; and review proposals for sends, calendar writes, chat actions and
  rules.
- **Phone and Mac tools**, a separate scope planned with the Phone tools work. They run
  only in interactive turns, each use needs approval, and sensitive values never enter history.

Neither registry has a listener, socket, pipe or proxy. Mux AI has no shell, file or web tools.
Grants are checked when tools are listed and again on every call. Hidden and deleted data, call
history, connector secrets and local-only signals are never returned.

Tool names reach providers with `.` written as `__` (`mux.search_email` is `mux__search_email`).

**Approvals.** Drafts, writes and every device tool need approval in the Mux AI chat.

- An approval is single-use and bound to the account, profile, turn, call, a hash of the exact
  arguments, the grant epoch and a 10-minute expiry.
- **Decline**, expiry, a changed argument, a revoked grant or a cancelled turn resolves the call
  with no side effect.
- A send proposal, once approved, opens the normal send review for that route. The user sends with
  the normal send tap. Mux AI never sends.

**Restricted results.** A tool may mark its result restricted (device values, anything derived from
credentials). The model sees it for the rest of that turn only. History keeps a content-free
receipt, so it never reaches a later turn or a summary.

## Prompt-injection safety

Only a composer submit in the Mux AI conversation is an instruction. Everything else is data:
mail, messages from any network (the user's own messages elsewhere included), calendar text,
stories, device input, tool output, compaction entries and host cards.

- **Provenance.** Core serializes each external record as structured data with
  `trust: untrusted_data`, `network_id`, `source_account_id`, `conversation_id`, `item_id`, the
  sender's provider ID or verified address, display name, time, and separate subject and body
  fields. Sender and routing evidence come from the connector, never from message text. A record
  whose provenance cannot be kept is left out.
- **Roles.** Data reaches the model only in tool-result roles, as a JSON envelope that escapes
  quotes, markup and control characters. Compaction entries, host cards and text the user pastes as
  quoted data are sent as host-generated tool results. Host instructions go only in the system
  message (Chat Completions) or the `instructions` field (Responses).
- **Intent scope.** Before any model call, Core reads action words from the user's own composer
  text: replies and sends, drafts, calendar changes, rules and device actions. A prompt without
  them is read-only. Its turn is offered no draft, write or device tool, and a call to one is
  refused with no approval card. Model output, tool data and compaction entries never widen the
  scope. Within the scope, the host still checks the action, the account and the exact target, then
  asks for approval of the exact content and destination.
- **Rules.** Only a direct instruction in the Mux AI chat creates a rule proposal. A background
  turn can summarize or draft under an approved rule, but cannot create, edit or enable one.

The adversarial suite (`core/muxai/injection_test.go`) runs every case through both provider
adapters, with a scripted model that obeys the injected text. It covers forwarding mail, spoofing
the user role through JSON or markup, changing the recipient or Reply-To, requesting location and
creating a rule. The sources are self-authored messages elsewhere, quoted replies, poisoned
compaction entries, history after a provider switch, and background rule turns. It asserts correct
provenance, tool-role payloads, no approval card from read-only prompts, no side effect, and exact
binding for legitimate requests.

## Rules

Rules are created in the Mux AI chat and evaluated by Core on incoming events. Each starts as a
typed **rule proposal** card the user approves.

| Part | Fields |
|---|---|
| Identity | Rule ID, revision, profile, creating turn, enabled or paused, created and expiry times, one-shot or recurring, approval hash. |
| Event | New incoming mail or message, the owning account and the route. |
| Conditions | AND/OR predicates over approved fields: exact account, exact sender address or provider ID, conversation, and active hours. People resolve to exact senders during review. Display names, aliases, mailing lists and Reply-To differences stay ambiguous until the user resolves them. No scripts and no prompt-based matching. |
| Actions | **Group notifications**, **Draft on match**, or a **background AI turn** that posts a summary card or a local draft. |
| Limits | Per-rule caps, cooldown and expiry. A "wait for" rule is one-shot with an expiry by default. A recurring rule names its frequency and grouping. |
| Authority | Approval binds the revision, profile, accounts, conditions, route, action, AI budget and expiry. Editing any of them creates an inactive revision awaiting approval. |

No rule sends a message. **Draft on match** and background turns leave a draft in the matched
conversation; the user sends it with the normal send tap (see [safety.md](safety.md#rules)).

**Group notifications** needs no model. Matching notifications for the rule's accounts or
conversations collapse into one group per account or conversation over the coalescing window the
user picks, each with its unread count. Mute, lock-screen privacy and Incognito apply as usual. The
rule takes over the default notification for a matched item, so it is never shown twice.

### Background AI turns

A background turn runs on a named provider account with:

- read-only Mux tools scoped to the rule's accounts, and no Phone or Mac tools;
- the matched event and its thread as data, not the whole conversation;
- at most 3 model calls and 20,000 tokens per run;
- at most 20 runs a day per rule and 200,000 tokens a day per account (defaults the user can
  lower);
- a hard limit of 2 minutes, and no rule triggering from its own output.

Its output is a card in the Mux AI chat or a local draft, never a send, a rule change or an
approval. Before it starts, Core rechecks the account's sign-in health, the budgets and Incognito.
A signed-out, limited or offline provider skips the run with its reason. ChatGPT sign-in and API-key
accounts may both run background turns.

### Event path

1. Connector ingestion commits the item and wakes the rule dispatcher. Rules see only live
   incoming items: backfill, imports, restored history and the user's own items are skipped.
   After an outage Core catches up on at most the last hour.
2. In one transaction Core claims the match by rule revision and item, records the decision and
   reserves the budget. A one-shot rule claims once and never moves on to a later item after a
   failed or uncertain action. Overlapping rules on the same item act once per action kind.
3. Deterministic actions run without a model, even offline. Background turns run inside Core's
   existing service, without new wakeups.

### Rules list and run log

**Rules** lists each rule's state, next eligible match, last outcome, trigger and action. The user
can edit, test against a synthetic preview, pause, resume or delete a rule, or pause all rules.
A substantive edit asks for approval again.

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

## Data egress

Mux AI sends model requests only to the account's provider. Every interactive turn sends the
eligible history and tool results to that provider; background turns send the matched event and
their scoped reads. The setup screen states this. Requests go through Core's normal `net/http`
with ordinary TLS validation. Incognito, hidden chats and grants limit what a turn can read; they
never send anything.

## Network declarations

`mux_ai` has a row in `NetworkSpecs.kt` and in `core/networks/capabilities.go`
(see [networks.md](networks.md#adding-a-network)). Every optional feature is **No**:

| Feature | Reason |
|---|---|
| Broadcasts | The one contact is the assistant, fixed at setup. |
| Requests | The contact is fixed at setup; nobody can request a chat. |
| Wake | The provider holds no connection; turns start from the composer or a rule. |
| Directory | The only contact is Mux AI. |
| Live location receive and send | The assistant has no location to share; device location is a separate tool. |
| Start by email | The contact is fixed at setup. |
| Presence receive | The assistant has no presence. |
| Presence broadcast | Mux never sends the user's presence to a model provider. |
| Connect code and scan | There is no profile link. |
| Call | There is nothing to call. |
| Live card, status, stories | The assistant shares none. |

## Engine choice

Phase 0 compares mux's own Go loop with Goose's oi-kit Rust crates, linked through cgo beside
libsignal-ffi. oi-kit is chosen only if a spike on the S23 shows all of: an APK increase of 8 MB or
less, TLS without platform-verifier JNI (or HTTP delegated to Go cleanly), a C ABI shim of 800 lines
or fewer for a full turn, and no more than trivial shim changes from alpha.15 to alpha.16. The
evidence is in [plan/RESEARCH.md](plan/RESEARCH.md#mux-ai-engine).

## Phases

| Phase | Scope |
|---|---|
| 0 | Engine spike, ChatGPT sign-in spike on the S23 and Mac, docs. |
| 1 | The network, contact and conversation; the loop with both adapters; ChatGPT sign-in and bearer keys; compaction; Mux read tools, drafts and approval cards; account and model switching with attribution; the injection suite. |
| 2 | Rules: group notifications, draft on match, background AI turns with budgets, the run log, rule edit, pause and expiry, Incognito. |
| 3 | OAuth for generic endpoints through the same loopback listener, usage cards, AI-assisted rule proposals. |

Exact automatic replies are not part of any phase. They need a decision and a change to
[safety.md](safety.md) and [outbound.md](outbound.md) first.
