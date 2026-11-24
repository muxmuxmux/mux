# AI assistant chats in `most` (ChatGPT, Claude, Gemini, Perplexity, Copilot)

Research of 2026-11-23, written to answer Matus's question: "Is there any way to bring ChatGPT and
Claude chats into most? Is there an official or unofficial way, and what is the risk?" This is
research in `plan/`, not the contract. Nothing here is intended behavior until it moves into the
root docs.

**How this was checked.**

- Vendor help pages, terms and docs were fetched on 2026-11-23. The terms quotes come from the
  live pages. GitHub repository facts (stars, licence, last push, code) came from `gh api` that
  day.
- On this Mac, only directory listings and file headers were checked, to confirm where the
  desktop apps keep data. No chat content was read, and no account was logged into or used.
- Anything not confirmed in a primary source is marked **[unverified]**.

## 1. Summary

| Service | Official way to read history | Unofficial way | Send and continue from `most` | Risk |
|---|---|---|---|---|
| ChatGPT | Data export ZIP (JSON). It is manual, takes up to 7 days, and the link lasts 24 h. No API for consumer history | `chatgpt.com/backend-api/conversations` with the session's bearer token, behind Cloudflare | Private endpoint: possible, but needs Sentinel or Turnstile tokens. API key: a new, separate chat, billed per token | Export: none. Reading the private endpoint: medium. Sending through it: high |
| Claude (claude.ai) | Data export ZIP (Settings > Privacy, web or desktop). It is manual and the link lasts 24 h. No API for consumer history | `claude.ai/api/organizations/{org}/chat_conversations` with the `sessionKey` cookie, behind Cloudflare | Private endpoint: possible. API key: a new, separate chat, billed per token | Export: none. Reading: medium, and the terms name scripts outright. Sending: high |
| Claude Code (local) | Plaintext JSONL transcripts in `~/.claude/projects/`, which Anthropic documents | — | Not from `most`. The user keeps using the CLI or app | Very low: local files only |
| Claude Code cloud sessions | `claude --teleport` pulls a copy. `claude -p "…" --cloud <id>` queues a follow-up message | Private claude.ai endpoints **[unverified]** | Partly: through the official, unmodified CLI | Low with the CLI |
| Gemini | Google Takeout, "My Activity › Gemini Apps", HTML or JSON | `HanaokaYuzu/Gemini-API` (cookies, reverse-engineered) | Private endpoint only | Medium. It puts the main Google account at risk |
| Perplexity | "Export my data" for some accounts only, otherwise a GDPR request **[unverified]** | `helallao/perplexity-ai`, browser extensions | Private endpoint, or the Sonar API with a key | Medium |
| Copilot (consumer) | Privacy dashboard: "Export all activity history" as a CSV | Not researched | — | Export: none |

### Cloud sessions: can `most` read and continue a conversation started in the official app?

This answers Matus's follow-up: "If I talk to a conversation from my ChatGPT app, can I then read it
from this bridge and continue it?"

| Approach | Reads the account's existing conversations? | A reply from `most` lands in the same conversation, so the official app shows it? | New messages typed in the official app reach `most`? |
|---|---|---|---|
| Wr0ngName/Mautrix-ChatGPT | **No.** OpenAI API key only, and history lives per Matrix room | **No.** API chats never appear in ChatGPT | **No** |
| Wr0ngName/Mautrix-Claude, API-key mode | **No** | **No** | **No** |
| Wr0ngName/Mautrix-Claude, sidecar (subscription) mode | **No.** It makes new Agent SDK sessions inside its container. These are not claude.ai chats | **No** | **No** |
| Wr0ngName/Mautrix-Perplexity | **No.** Sonar API key only | **No** | **No** |
| ChatGPT private endpoint | **Yes** | **Yes** in principle. The reply is a new node on the same conversation tree. It needs anti-bot tokens **[unverified in detail]** | **Partly.** There is no push channel for third parties, so `most` must poll |
| claude.ai private endpoint | **Yes** | **Yes** in principle. The web app posts to `…/chat_conversations/{uuid}/completion` **[unverified: exact path and shape today]** | **Partly.** Polling the list by `updated_at` |
| Data exports | **Yes**, as a snapshot | **No** | **No.** Only the next export brings them |
| Claude Code local JSONL reader | **Yes**, for sessions on this Mac | **No.** `most` doesn't send. The user continues in the CLI or app, and `most` sees the result | **Yes.** It watches files, near-live |
| Claude Code cloud sessions with the official CLI | **Partly.** `--teleport` copies a session into the terminal, which also writes it to local JSONL. There's no documented list or read API | **Yes.** `claude -p "msg" --cloud <id>` queues the message into that session, and claude.ai shows it | **No.** There's no documented feed. It only works by teleporting again |

**In short:** only the private web endpoints give true two-way cloud sync. Those endpoints are the
same ones the terms prohibit for scripts. Every API-key route, including all three Wr0ngName
bridges, starts a separate conversation that the official apps never see.

### Recommendation

1. **Build first: a local Claude Code session reader on the Mac.** It is official, plaintext and
   live (file watch), and has no account risk. It covers the AI conversations Matus has most of
   (126 project folders under `~/.claude/projects` on this Mac). The Codex CLI's
   `~/.codex/sessions` JSONL fits the same reader.
2. **Second: a read-only import of the ChatGPT and Claude data exports.** The user picks the ZIP,
   or the Mac helper watches `~/Downloads`. It has zero ToS risk and gives full history, as a
   snapshot. Re-importing merges by conversation ID.
3. **Optional, only with Matus's explicit go-ahead: live read-only sync through the private
   endpoints.** The pattern is the same as the Reddit and LinkedIn connectors. Login goes through
   a cookie step in the webview, and polling is slow and budgeted (see section 6). Never send
   through them.
4. **Don't build sending.** The private-endpoint send path is where bans and anti-bot measures
   concentrate, and safety.md doesn't allow automated sends anyway. The API-key path gives a
   separate, metered chatbot that the official apps never see, which is a different product. If
   Matus wants an AI to chat with inside `most`, that is a separate feature decision.
5. **The Wr0ngName bridges don't change this recommendation.** None of them reads or writes
   consumer history (see section 5).

## 2. ChatGPT (OpenAI)

### Official

- **Data export.** Settings › Data controls › Export data, on the web or the mobile apps. The
  Privacy Portal (privacy.openai.com) is the alternative. The ZIP has "chat history and other
  relevant account data", an `index.html` viewer (older exports have `chat.html`), and
  "conversations are in JSON format". It can take **up to 7 days**. The link expires **24 hours**
  after it arrives and needs the same signed-in account. You can't start a new request while one
  is running. No limit on how often is stated. It is available for Free, Go, Plus, Pro and eligible
  Edu accounts, but not Business or Enterprise.
  https://help.openai.com/en/articles/7260999-how-do-i-export-my-chatgpt-history-and-data
  - **Format:** `conversations.json` is an array of conversations. Each has a `mapping` tree of
    message nodes (`parent` and `children`) and a `current_node`, so edits and regenerations are
    branches. To get the visible thread, walk from `current_node` up through the parents.
    OpenAI doesn't document the schema. A community report says exports since about February 2026
    split it into `conversations-000.json`, `conversations-001.json` and so on **[unverified]**.
    https://community.openai.com/t/decoding-exported-data-by-parsing-conversations-json-and-or-chat-html/403144
  - **Automation:** none. The export is requested in the UI and arrives by email or SMS. The
    download needs the signed-in session, so `most` can only take the ZIP after the user downloads
    it.
- **API for consumer history: none.** The OpenAI platform's Responses and Conversations APIs (the
  Assistants API shut down on 2026-08-26) hold state only for apps built on an API key. They don't
  expose a user's ChatGPT chats. A September 2026 forum request asks for exactly this read-only
  API, and OpenAI hasn't answered.
  https://community.openai.com/t/feature-request-read-only-api-for-chatgpt-conversation-archiving-and-observability/1399113
  The Compliance API exists only for Enterprise and Edu workspaces.
- **Connectors, apps and MCP** run the other way: ChatGPT calls outside tools. Nothing exposes
  ChatGPT history to an outside MCP client **[unverified: no such feature found]**.
- **Shared links** (`chatgpt.com/share/<id>`) are public snapshots that anyone with the link can
  open. They are managed in Settings › Data controls › Shared links. They are one conversation
  each, made by hand, so they're useless for sync.
  https://help.openai.com/en/articles/7925741
- **Memory and Projects** are server-side features with no export API beyond the data export.
- **ChatGPT desktop app (macOS)** keeps a cache in `~/Library/Application Support/com.openai.chat/`
  (`conversations-v3-<uuid>/…​.data`, plus `drafts`, `gizmos`, and Codex task folders). The files
  are **encrypted**: OpenAI added encryption in v1.2024.171 after Pedro José Pereira Vieito showed
  they were plaintext. https://9to5mac.com/2024/07/03/chatgpt-macos-conversations-plain-text
  On this Mac the folder holds only 2 conversation files, with high-entropy headers. It is a
  partial cache, not the history, and its key is in the Keychain **[unverified]**. Don't use it.
- **Codex CLI** (OpenAI's coding agent) writes session JSONL to `~/.codex/sessions/YYYY/MM/DD/`.
  It is the OpenAI counterpart to Claude Code transcripts and can share the local reader.

### Unofficial

- **Private web backend.** The web app uses `GET https://chatgpt.com/backend-api/conversations?offset=&limit=`
  to list and `GET /backend-api/conversation/{id}` to fetch one conversation (the same `mapping`
  shape as the export). It authenticates with `Authorization: Bearer <accessToken>`, which comes
  from `/api/auth/session` using the `__Secure-next-auth.session-token` cookie **[unverified:
  current cookie and token names]**. Exporters call it "unofficial backend API, which may change or
  break at any time".
  - **Cloudflare:** a 403 `cloudflare_challenge` is common outside a real browser. It even hits
    OpenAI's own Windows desktop app.
    https://community.openai.com/t/windows-desktop-26-1021-31345-chat-mode-missing-codex-workspace-settings-fail-http-403-cloudflare-challenge/1409541
  - **Rate limits:** the history endpoint returns 429 under load, even for normal users.
    https://community.openai.com/t/chatgpt-web-conversation-history-returns-persistent-429-rate-limit-and-fails-to-load/1391615
  - **Listing may be incomplete:** one report says the list API returned 775 of 10,500 chats
    **[unverified]**.
    https://levelup.gitconnected.com/chatgpts-api-listed-775-of-10-500-chats-and-said-that-was-all-c7382bab2cbf
- **Browser exporters:** pionxzh/chatgpt-exporter is a userscript (MIT, 2.9k stars, pushed
  2026-11-23). It runs inside the logged-in tab and calls the same backend. It has Export All and
  exports Markdown, HTML, or JSON in the official format.
- **Reverse-engineered chat clients** for sending: acheong08/ChatGPT (28k stars) is **archived
  since 2023**. These broke when OpenAI added Sentinel proof-of-work and Turnstile tokens to the
  send path. The scraping literature names Turnstile and browser and TLS fingerprinting as the
  blockers.
- **mautrix-style bridges or Beeper:** no bridge syncs consumer ChatGPT history. Beeper's own
  `beeper/ai-bridge` (archived 2026-11) was an API-key bridge: "each AI model is a contact, each
  conversation is a room". Beeper now says it supports "Grokbot, ChatGPT Dots, and Muse" instead.
  Wr0ngName/Mautrix-ChatGPT is also an API-key bridge (section 5).
- **Android:** the ChatGPT app's storage is private app data, readable only with root. Not an
  option.

### Sending

- **Private endpoint:** `POST /backend-api/conversation` with `conversation_id` and
  `parent_message_id` adds a turn to the same conversation, so it shows up in the app. It needs the
  Sentinel chat-requirements token, proof of work, and sometimes Turnstile **[unverified: current
  details]**. This is the most fragile and riskiest call to make.
- **API with your own key:** this is legitimate and stable, but it is a **different conversation**
  that never appears in ChatGPT, and the ChatGPT subscription doesn't cover it. It is billed per
  token, so "continuing" an old chat means re-sending its history as input tokens every turn, and
  memory, projects and custom GPTs are lost.

### Terms (OpenAI Terms of Use, effective 2026-01-01)

https://openai.com/policies/row-terms-of-use/

- Under "What you cannot do": "**Automatically or programmatically extract data or Output**".
  Also: "Interfere with or disrupt our Services, including circumvent any rate limits or
  restrictions or bypass any protective measures or safety mitigations we put on our Services."
- "You may not share your account credentials or make your account available to anyone else."
  Giving `most` your own token is not sharing with someone else, but it is still automated access.
- "We reserve the right to suspend or terminate your access … if we determine: You breached these
  Terms …"

## 3. Claude (Anthropic)

### Official

- **Data export.** Settings › Privacy › Export data, on the web or Claude Desktop only, **not on
  iOS or Android**. It includes "conversation history, your account user data, and any voice
  recordings". Uploaded files are not included. An emailed link "expires 24 hours after creation
  and may work only once", and you must be signed in to download it. No limit on how often is
  stated. Free, Pro, Max and Ultra can export. Team and Enterprise members can only if an owner
  allows it.
  https://support.claude.com/en/articles/9450526-export-your-claude-data
  - **Format:** a ZIP of JSON. `conversations.json` holds each chat with `uuid`, `name`,
    timestamps and a flat `chat_messages` list (`sender` human or assistant, `text` and `content`
    blocks, attachments). There are also `projects.json` and `users.json`, and memory in recent
    exports **[unverified: exact file list; Anthropic doesn't publish the schema]**. The export
    includes the text of web pages Claude searched, which the private API leaves out (per the
    claude-backup README).
  - **Automation:** none. It is the same email-and-sign-in flow as ChatGPT.
- **API for consumer history: none.** The Claude API (Messages and so on) and Managed Agents are
  separate from claude.ai chats. No connector or MCP exposes claude.ai history to outside clients
  **[unverified: none found]**. "Search and reference past chats" only lets Claude itself search
  your chats inside claude.ai.
  https://support.claude.com/en/articles/11817273
- **Shared chats** are a snapshot "as of the moment you shared it" and are made by hand per chat.
  https://support.claude.com/en/articles/10593882
- **Claude Code transcripts (local, official, and the best source).** "Claude Code clients store
  session transcripts locally **in plaintext under `~/.claude/projects/`** for 30 days by default
  to enable session resumption. Adjust the period with `cleanupPeriodDays`." Sessions "started or
  most recently continued in Claude Desktop or Cowork are exempt from that limit by default."
  https://code.claude.com/docs/en/data-usage.md
  - **Layout:** `~/.claude/projects/<cwd with / replaced by ->/<session-uuid>.jsonl`, one JSON
    event per line: user, assistant and tool messages, with `sessionId`, `cwd`, `gitBranch` and
    timestamps. Subagent transcripts sit in a folder beside each session. The line schema isn't a
    published contract, and its fields change between CLI versions, so the reader must tolerate
    unknown fields. simonw/claude-code-transcripts (Apache-2.0, 1.7k stars) and
    daaain/claude-code-log (MIT, 1.3k stars, pushed 2026-11-23) parse it.
  - The default 30-day cleanup means the reader should ingest promptly, or Matus should raise
    `cleanupPeriodDays`.
  - **Remote Control** sessions run locally, so they land in the same JSONL.
- **Claude Code cloud sessions** (claude.ai/code, the mobile Code tab, `claude --cloud`).
  https://code.claude.com/docs/en/claude-code-on-the-web.md
  - `claude --teleport [<id>]` "loads the conversation into your terminal". The terminal gets its
    own copy, and later local work doesn't sync back.
  - `claude -p "your message" --cloud <session-id>` "queues the message into the session and
    exits". `--output-format json` returns `{ok, session_id, url}`. This is an **official,
    documented way to send into a cloud session**, run through Anthropic's unmodified binary with
    the user's own login.
  - There's no documented API to list or read cloud sessions. The picker uses claude.ai's own
    endpoints **[unverified]**.
- **Claude Desktop (macOS)** is an Electron wrapper of claude.ai. Its
  `~/Library/Application Support/Claude/IndexedDB/https_claude.ai_0.indexeddb.leveldb` and Local
  Storage are a browser cache. The layout is undocumented, it is partial, and the app is running
  while it holds them. Don't build on it. The same folder has `claude-code-sessions/` and
  `local-agent-mode-sessions/` for the desktop Code tab and Cowork **[unverified: format]**.

### Unofficial

- **Private web backend:** `GET https://claude.ai/api/organizations` gives the org UUIDs, then
  `GET /api/organizations/{org}/chat_conversations` lists chats and
  `GET …/chat_conversations/{uuid}?tree=True&rendering_mode=messages` fetches one. It
  authenticates with the `sessionKey` cookie (`sk-ant-sid…`) **[unverified: current query
  parameters]**. The site is behind Cloudflare.
- **twilligon/claude-backup** (CC0, pushed 2026-11-16, "works as of 2026-10-02") is the reference.
  It does an incremental sync of chats created or updated since the last run, "with a typical user
  agent and polite rate and connection limits such that it's less traffic than manually scrolling
  through your chats". It stores raw API JSON and keeps deleted chats. It also imports the official
  export, because "the API … leaves out the text of web pages Claude searched or fetched". The
  author reports "empirically they don't seem to mind" (anecdotal).
- **Other projects:** browser-console and userscript exporters (agarwalvishal/claude-chat-exporter,
  stack2030/claude-web-chat-conversation-exporter, the Claude.ai ShareGPT Exporter on Greasy Fork,
  the agoramachina Firefox add-on). st1vms/unofficial-claude-api (MIT, last pushed 2026-03) sends
  messages too, gathering the session through Firefox and geckodriver.
- **mautrix or Beeper:** nothing syncs claude.ai history. Wr0ngName/Mautrix-Claude is an API-key or
  Agent SDK bridge (section 5).
- **Android:** private app storage, root only. Not an option.

### Sending

- **Private endpoint:** `POST …/chat_conversations/{uuid}/completion` (streaming SSE) continues the
  same chat, and the apps show it **[unverified: current shape]**. It is the riskiest call, and it
  uses the subscription's quota.
- **API key:** the same trade-off as ChatGPT: a separate conversation, billed per token, without
  memory or project knowledge.
- **Subscription OAuth token** (the `claude setup-token` or Agent SDK route that Mautrix-Claude's
  sidecar uses): **not allowed for `most`.** "Anthropic does not permit third-party developers to
  offer Claude.ai login into their own applications, or to route requests through Free, Pro, Max,
  or Ultra plan credentials on behalf of their users. Moreover, developers may not collect, store,
  or intermediate Claude.ai credentials or session tokens." Anthropic enforced this in 2026: the
  docs were clarified in February, and from 2026-04-04 third-party harnesses no longer counted
  against subscription limits.
  https://code.claude.com/docs/en/legal-and-compliance ·
  https://www.theregister.com/2026/02/20/anthropic_clarifies_ban_third_party_claude_access
  - A personal, single-user tool arguably isn't "on behalf of their users". But "may not collect,
    store, or intermediate … session tokens" applies just as well to `most` storing a `sessionKey`.
    Read it as a no.

### Terms (Anthropic Consumer Terms, effective 2025-10-08)

https://www.anthropic.com/legal/consumer-terms

- §3.4: "To crawl, scrape, or otherwise harvest data or information from our Services other than
  as permitted under these Terms."
- §3.7: "Except when you are accessing our Services via an Anthropic API Key or where we otherwise
  explicitly permit it, to access the Services through **automated or non-human means, whether
  through a bot, script, or otherwise**."
- §2: "You may not share your Account login information, Anthropic API key, or Account credentials
  with anyone else."
- §12: "We may suspend or terminate your access to the Services (including any Subscriptions) at
  any time without notice to you if we believe that you have breached these Terms …"
- The Claude Code CLI and its local transcripts are explicitly permitted ("ordinary use of Claude
  Code and other native Anthropic applications"), so reading files the CLI wrote is outside all of
  these clauses.

## 4. Gemini, Perplexity, Copilot (brief)

- **Gemini.** Google Takeout › "My Activity" filtered to Gemini Apps, as `MyActivity.html` or
  `.json`. The standalone "Gemini" Takeout entry mostly holds Gems. Gemini Apps Activity must be on
  for history to exist.
  https://support.google.com/gemini/answer/16920332
  Takeout can be scheduled every 2 months for a year, which makes it the only export here with a
  schedule **[unverified for Gemini Apps data]**. There is no consumer history API. The Gemini API
  is separate. HanaokaYuzu/Gemini-API (AGPL-3.0, 3.8k stars, pushed 2026-11-16) is a
  reverse-engineered client for the web app. It uses the `__Secure-1PSID` and `__Secure-1PSIDTS`
  cookies, refreshes them automatically, and can "Read Conversation History". Chromium's Device
  Bound Session Credentials make those cookies last only hours. Google ToS (effective 2026-07-30)
  forbid "using automated means to access content from any of our services in violation of the
  machine-readable instructions on our web pages".
  https://policies.google.com/terms
  **Risk:** a flagged account is Matus's main Google account, which carries Gmail, Messages and
  Calendar. Not worth it.
- **Perplexity.** "Export my data" (a ZIP by email) appears only for some accounts. Otherwise use a
  GDPR or CCPA data request **[unverified]**. There are per-thread Share or Copy actions and
  browser extensions. The Sonar API (`pplx-` keys) is separate from thread history.
  helallao/perplexity-ai (MIT, 2k stars) is an unofficial wrapper that also ships an "Account
  Generator", which says a lot about how it is used. The terms prohibit "using any automated
  system, including 'robots,' 'spiders,' 'offline readers'" **[quoted via ConductAtlas, not the
  live page]**. Perplexity stores Mac app data in
  `~/Library/Application Support/ai.perplexity.macv3` **[unverified: contents]**.
- **Microsoft Copilot (consumer).** The privacy dashboard (account.microsoft.com › Privacy ›
  Copilot) has "Export all activity history", which gives a **CSV** with conversation, time and
  author columns. Conversations are kept 18 months by default. It is a manual export with no
  consumer history API. The steps differ for Microsoft 365 work accounts.
  https://support.microsoft.com/en-us/privacy/manage-your-copilot-activity-history-in-the-privacy-dashboard

## 5. The Wr0ngName bridges (Mautrix-ChatGPT, Mautrix-Claude, Mautrix-Perplexity)

Matus found these. All three are GitHub mirrors ("Mirror repo") of the author's GitLab at
`dev.web.wr0ng.name`, created on GitHub on 2026-03-24.

| | Mautrix-ChatGPT | Mautrix-Claude | Mautrix-Perplexity |
|---|---|---|---|
| What it does | A chatbot in Matrix rooms through the OpenAI **Chat Completions API** (`openai-go` v1.12.0) | A chatbot through the **Anthropic Messages API** (`anthropic-sdk-go` v1.84.0), or through a Python **Agent SDK sidecar** (`claude-agent-sdk` 0.2.180, which drives the Claude Code CLI) | A chatbot through the **Sonar API**, by way of a mandatory Python sidecar (the official Perplexity SDK) |
| Consumer history sync | No. There is no backfill (no `FetchMessages` and no backfill API). Context is per room and expires after 24 h by default | No. The sidecar makes a new Agent SDK `session_id` per portal, inside the container | No |
| Auth | OpenAI API key (`sk-…`) | An Anthropic API key, or a **Pro/Max subscription**: copy `~/.claude/*` into the container or run `claude setup-token` | Perplexity API key (`pplx-…`) |
| Framework | mautrix-go **bridgev2**, **v0.27.0**, Go 1.25 | bridgev2, v0.27.0, Go plus Python and Node (Claude CLI) | bridgev2, v0.27.0, Go plus Python |
| Embeddable via localmx? | Go-only, so technically yes, but it needs porting from v0.27.0 to our pinned **v0.33.0**, which spans several bridgev2 API changes **[unverified: size of the port]** | No. A Python sidecar and Node CLI can't run inside the Android process | No. A Python sidecar |
| Licence | README says **AGPL-3.0**, but there is no LICENSE file | README: "See source files for license information". No LICENSE file | None stated |
| Activity | 18 commits. Last push 2026-10-27 (CI). Last feature 2026-05 (mautrix v0.26.2 → v0.27.0) | About 100 commits. Last push 2026-11-12 (login and dependency updates). The most active | 31 commits. Last push 2026-09-18 (CI) |
| Stars, forks, issues | 0, 0, 0 | 0, 0, 0 | 0, 0, 0 |
| Risk | Low for the account (official API). Costs money per token | API-key mode is low. Sidecar mode **breaks Anthropic's credential terms** (section 3, sending), which is account risk | Low. Costs money |

- **Do they share a codebase?** Partly. The three are hand-copied siblings from one template, not a
  shared library. They have the same `pkg/connector` file set (`chatinfo.go`, `client.go`,
  `commands.go`, `config.go`, `connector.go`, `ghost.go`, `login.go`, `queryhandler.go`), each has a
  `pkg/<vendor>api` package, and their CI commits say "align CI pipeline with working mautrix-claude
  config". `chatinfo.go` and `ghost.go` differ by about 20 lines, but `client.go` (about 1,450 to
  1,670 lines) differs by 590 to 920 changed lines. One `localmx` adapter could host the pattern
  (a ghost per model, a room per conversation), but the vendor clients would still be three
  separate pieces.
- **Does it change the recommendation?** No. They answer a different question ("chat with an AI
  model from Matrix"), not "bring my ChatGPT and Claude history into `most`". None of them sees
  conversations from the official apps, and none puts a reply back into them. If Matus later wants
  an API-key AI contact inside `most`, Mautrix-ChatGPT's connector shape is a reasonable reference.
  The archived beeper/ai-bridge has a fuller design (streaming, branching sessions, the
  `com.beeper.ai` envelope). But because of the licence gaps, `most` should write its own rather
  than vendor the code.

## 6. Risk assessment

| Approach | ToS | Ban likelihood | Anti-bot | Session fragility | Stability |
|---|---|---|---|---|---|
| Export import | Fine: an official feature | None | None | None | A stable product, but the format is undocumented and has changed (ChatGPT's numbered files) |
| Claude Code JSONL | Fine: Anthropic's own client wrote it | None | None | None | Undocumented line schema that changes with CLI versions. Parse defensively |
| Private endpoints, read-only, slow polling | Breaches OpenAI "programmatically extract" and Anthropic §3.4 and §3.7 | Low to medium **[unverified]**. No ban reports for read-only exporters were found, and claude-backup's author reports none, but both vendors may terminate "without notice" | High: Cloudflare challenges and TLS or JA3 fingerprinting. A Go `net/http` client stands out, while requests from a real WebView don't | `sessionKey` and the ChatGPT session cookie last weeks to months **[unverified]**. Logging out of the browser, a password change or a security event kills them. Each re-login is by hand, with Google SSO or a 2FA email code | Breaks without warning when the web app changes |
| Private endpoints, sending | The same breaches, plus OpenAI's "bypass any protective measures" if Sentinel or Turnstile is solved | Medium to high. The vendors fight these routes (anti-bot on the send path, Anthropic's 2026 harness enforcement) | Very high (ChatGPT proof of work and Turnstile) | As above | The worst |
| Subscription OAuth in a third-party app (Mautrix-Claude sidecar) | Explicitly prohibited | Enforced in 2026 | — | — | — |
| API key | Fine | None | None | Keys don't expire | Stable, but costs money and gives no history |

**2FA and login:** both vendors log in with email codes, Google or Apple SSO, or passkeys.
`most` should never automate the login. The user signs in inside the webview and `most` takes
only the cookie, as with Slack and Reddit. OpenAI's terms have no clause on storing your own
session token. Anthropic's docs do ("developers may not collect, store, or intermediate Claude.ai
credentials or session tokens"), and keeping a `sessionKey` in `most` runs against that. This is a
reason to put Claude's live sync below ChatGPT's, or skip it.

**Data privacy:** AI chats are often the most sensitive text a person has (health, legal, work
secrets, code). `most` keeps everything on-device, which is better than any cloud exporter or
browser extension. Bulk exporter extensions read the full logged-in session, so don't recommend
them. Imported chats should be searchable but not fed into any feature that sends text off the
device. The export ZIP and the JSONL are plaintext at rest, so after import the ZIP should stay
where the user put it, and `most` shouldn't copy it elsewhere. A `sessionKey` grants full account
access ("anyone with this cookie is authenticated as you"), so it belongs in the keystore like the
other connectors' secrets.

## 7. How it would appear in `most`

- **Not people.** An assistant isn't a person, and the people graph must never merge "ChatGPT" or
  "Claude" with a contact. Each service is an account (`chatgpt:<account-id>`,
  `claude:<account-or-org-uuid>`, `claude-code:<host>`), and its conversations are **standalone
  threads** like GitHub's (see [views.md](../views.md#threads) and [github.md](../github.md)). That
  means one hub row per conversation, titled with the conversation's name, and never folded into a
  person thread.
- **The assistant as a channel.** Like a GitHub repository, each assistant (ChatGPT, Claude) and
  each Claude Code project folder (the repo or `cwd`) is a channel that a profile can claim. "Most
  → Claude Code" then groups that repo's sessions.
- **Items:** user turns are items from the user's own identity, and assistant turns come from the
  assistant's ghost. Edits and regenerations (the ChatGPT `mapping` tree, Claude `tree=True`) show
  only the current branch. Tool calls and thinking blocks fold into a compact "tool use" item.
- **Noise control:** AI threads are read-only history, not messages waiting for a reply. By
  default they would raise **no notifications and no unread count**, sit outside the Inbox in their
  own filter ("AI"), and stay searchable. Claude Code sessions are high-volume (126 project
  folders on this Mac), so the hub might show one row per project with the latest session, not one
  row per session **[design choice for Matus]**.
- **Sources:**
  - Export import: one-off, merged by conversation ID. A conversation missing from a later export
    is marked deleted, not removed.
  - JSONL reader: on the Mac helper, watching `~/.claude/projects` (and optionally
    `~/.codex/sessions`) with FSEvents, reading appended lines from an offset. It runs on the Mac
    only, and the hub syncs to the phone like other sources **[check against sync.md before
    building]**.
  - Private-endpoint sync, if approved: poll the list every 15 to 30 minutes while the app is in
    the foreground, fetch only conversations whose `updated_at` moved, cap at about 50 fetches a
    day, stop at the first 403, 429 or challenge, and back off for a day. This is the same budget
    style as [directory.md](../directory.md#rate-limits).

## 8. Sources

- OpenAI export: https://help.openai.com/en/articles/7260999-how-do-i-export-my-chatgpt-history-and-data
- OpenAI Terms of Use (2026-01-01): https://openai.com/policies/row-terms-of-use/
- OpenAI shared links: https://help.openai.com/en/articles/7925741
- ChatGPT history API request: https://community.openai.com/t/feature-request-read-only-api-for-chatgpt-conversation-archiving-and-observability/1399113
- ChatGPT 429 on `backend-api/conversations`: https://community.openai.com/t/chatgpt-web-conversation-history-returns-persistent-429-rate-limit-and-fails-to-load/1391615
- ChatGPT Cloudflare 403: https://community.openai.com/t/windows-desktop-26-1021-31345-chat-mode-missing-codex-workspace-settings-fail-http-403-cloudflare-challenge/1409541
- ChatGPT Mac plaintext fix: https://9to5mac.com/2024/07/03/chatgpt-macos-conversations-plain-text · https://macrumors.com/2024/07/04/chatgpt-mac-app-stored-chats-plain-text
- Claude export: https://support.claude.com/en/articles/9450526-export-your-claude-data
- Anthropic Consumer Terms (2025-10-08): https://www.anthropic.com/legal/consumer-terms
- Claude Code legal and credential use: https://code.claude.com/docs/en/legal-and-compliance
- Claude Code data usage and local transcripts: https://code.claude.com/docs/en/data-usage.md
- Claude Code cloud sessions: https://code.claude.com/docs/en/claude-code-on-the-web.md
- Claude shared chats: https://support.claude.com/en/articles/10593882 · past-chat search: https://support.claude.com/en/articles/11817273
- Third-party harness enforcement: https://www.theregister.com/2026/02/20/anthropic_clarifies_ban_third_party_claude_access
- Gemini export: https://support.google.com/gemini/answer/16920332 · Google ToS: https://policies.google.com/terms
- Copilot export: https://support.microsoft.com/en-us/privacy/manage-your-copilot-activity-history-in-the-privacy-dashboard
- Perplexity export discussion: https://community.perplexity.ai/t/programmatic-access-to-export-my-data-for-pkm-rag-use/5811
- Repositories: https://github.com/twilligon/claude-backup · https://github.com/pionxzh/chatgpt-exporter ·
  https://github.com/beeper/ai-bridge · https://github.com/HanaokaYuzu/Gemini-API ·
  https://github.com/helallao/perplexity-ai · https://github.com/st1vms/unofficial-claude-api ·
  https://github.com/simonw/claude-code-transcripts · https://github.com/daaain/claude-code-log ·
  https://github.com/Wr0ngName/Mautrix-ChatGPT · https://github.com/Wr0ngName/Mautrix-Claude ·
  https://github.com/Wr0ngName/Mautrix-Perplexity
