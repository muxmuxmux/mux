# mux

*mux* is a personal, on-device unified inbox for Android and macOS. Chats,
several email accounts, contacts, calendars and Zoom meetings appear in one list, grouped by person.
There is no server and no Matrix homeserver.

## Layout

| Path | What it holds |
|---|---|
| `*.md` at the root | The product docs: the intended behavior. [README.md](README.md) is the entry point and lists every doc. |
| `plan/` | Upcoming plans, research and spikes. Reference material, not requirements. Never write code here. |
| `deliverable/` | The source code and tests: `core/` (Go), `app/` (Compose Multiplatform), `mac/` (Swift helper), `deps.lock`. |
| `.jazyk/` | Jazyk configuration and compiled graph. Edit only through Jazyk tools. |

AGENTS.md is agent guidance, not part of the document set.

## Working rules

- The root docs are the contract. Change behavior by editing the docs first, then reconcile and
  implement. When a plan in `plan/` becomes intended behavior, move it into the docs.
- Check [plan/RESEARCH.md](plan/RESEARCH.md) before changing a decision; it holds the evidence.
- Facts marked **[unverified]** must be checked before code depends on them.
- Build only P1 until the MVP (Phases 0–3 in [roadmap.md](roadmap.md)) is done. Phase 0 is a
  go/no-go gate: report its measurements before continuing.
- Never modify upstream mautrix bridge code. Pin versions in `deliverable/deps.lock` and adapt in
  `localmx`.
- Adding or changing a network: follow the checklist in [networks.md](networks.md#adding-a-network).
  Give it a row in `NetworkSpecs.kt` and in `core/networks/capabilities.go`, with every feature Yes
  or No with a reason, and keep `NetworkSpecsTest` and the capabilities tests passing.

## Accounts and testing (see [safety.md](safety.md))

- Testing uses the user's real personal accounts. Never automate sends.
- Never log out or unlink existing sessions, especially Telegram, which also carries VocalCord
  notifications.
- Add new Meta sessions (WhatsApp, Messenger) one at a time, days apart.
- Do not pair Google Messages until the user approves the Phase 0 pairing test.
- Never create cloud resources (GCP projects, OAuth clients, Zoom apps). Write instructions for the
  user instead.
- Never put real personal data from the user's accounts, logs or device into code, tests, docs,
  plans or commit messages. That covers names, phone numbers, emails, account and chat IDs, message
  text and employers. Use fictional data instead: Alice/Bob, +1 613 555 01xx, example.com.

## Coordination and handoffs

- The user's default request is for the lead to coordinate and delegate implementation, testing,
  and releases. Give independent work separate owners and reuse the relevant owner for follow-ups.
  If the user asks for a plan, delegate the plan and relay it for approval. Follow an explicit
  instruction for the lead to do a task directly.
- Work in isolated worktrees from a verified remote base when a shared checkout is in use. The
  primary checkout can lag well behind the released branch. Read the actual refs and coordinate
  ownership before writing, merging, using the shared Android build lane, or touching the phone.
  A handoff should include the exact branch and signed commit, checks run, known gaps, and any
  overlapping files or migrations. Clean up regenerable files only when their owner and purpose
  are known.
- Keep a user's investigation separate from a behavior change. Use private temporary copies for
  approved device samples, keep real values out of terminal reports, and report aggregate counts
  and error classes. A plausible diagnosis, passing synthetic tests, a built APK, an installed APK,
  and a verified push are distinct milestones.

## Android build and release

- Use [the full build script](deliverable/scripts/build-all.sh) in the designated release worktree.
  Go or isolated Kotlin checks are useful before integration. The actual Android build still
  verifies the final Compose, Gradle, native, dependency, and JNI combination. Use the existing
  Android signing identity and verify the exact APK digest. Check capacity before building. Repo,
  home, and temporary files may share one volume. Preserve verified rollback APKs, protected
  backups, source, and any native build configuration needed to regenerate intermediates.
- State exactly what is going to the phone before installing it. Verify the installed base and
  wait for the app to be naturally quiet with Takeout closed. Give advance notice before stopping
  the app for a protected cold snapshot. Preserve the main and Graph databases with their SQLite
  sidecars and required settings. Work on copies for rehearsals. If the app becomes active during
  the attempt, discard the incomplete copy and wait for another quiet window.
- [The Store schema](deliverable/core/store/schema.go) migrations are positional. Preserve all
  shipped upgrade bodies and append new ones in release order, including when two branches chose
  the same next version. Test the exact migration and its repeat on an isolated copy of a verified
  prior database. Check integrity, expected schema changes, and representative data fingerprints
  without starting Core or connectors on that copy. Use queue state and delivery evidence to tell
  settled receipts from pending sends before interrupting the live app. A route whose single
  message ended as uncertain is settled, because it is never retried, so it must not hold the
  idle gate. Copy the gate's queue probe from
  [MuxReleaseState.java](deliverable/scripts/release-handset/MuxReleaseState.java) and run the
  release ops scripts with the login shell's Python 3.15.
- After installation, verify the on-device APK hash, app startup, bridge and mail readiness,
  existing QA state, and any relevant job or migration status. Use read-only checks and synthetic
  behavior tests. Publication should identify the exact verified installed commit and preserve the
  rollback artifact. Report any phone or provider interaction that still needs live verification.
- Each delivered APK gets a fresh `buildId` and short feature checks in
  [the QA manifest](deliverable/app/android/src/main/assets/most-qa.json). Use stable item IDs and
  existing safe destinations. Preserve user dismissals and prior pending feature checks. Skip
  generic Inbox startup tasks. The QA checklist belongs in **More** while checks are pending, with
  indicators on the menu and checklist item. QA shortcuts must leave the action to the user.
- Write each visible **What's new** entry as a short, standalone summary of the change, like a git
  subject. Keep test steps in verification notes and out of the release manifest.

## Product boundaries that recur in changes

- **People, addresses, and routing.** A person, a phone number or email address, and the account
  that can send to that address are distinct. Look up the current profile's exact eligible
  routes. Identity links and display names alone establish neither permission nor sending
  capability. Search should prefer existing canonical conversations where available and open a
  contact-only result without provisioning a chat. Preserve separate same-name people. Google
  Chat uses Google Chat accounts and supports named Spaces. Paired Google Messages is the
  phone-number SMS/RCS path. Phone log and Calendar entries are history. An Android system SMS
  handoff provides no in-app sending capability. POP3 and IMAP receive mail. A configured and
  verified SMTP submission account supplies their outgoing mail. See [chat networks](chat-networks.md),
  [contacts](contacts.md), [phone](phone.md), and [email](email.md).
- **Sending and invitations.** Saved Blasts deliver independently to the selected chats and can
  span networks. Contact multi-send uses the same body on explicitly selected routes to one
  person. Keep each route exact, preserve the native source copies, and use provider evidence for
  delivery labels. Never silently substitute a route or retry a send whose result is uncertain.
  For Calendar, expand people and groups locally in the active profile, show the chosen attendee
  or direct-chat route in the editor, and verify the organizer's event and guests before queuing
  fallback notices. Provider results and exact capabilities determine what each action can claim.
  See [outbound](outbound.md), [Calendar](calendar-meetings.md), and [the Core API](core-api.md).
- **Google Photos.** Takeout stores person and photo metadata independently from phone originals.
  Original matching uses a normalized filename with capture time or size and rejects ambiguous
  claims. Treat Android full and selected grants, and image and video grants, independently.
  Preserve saved links for collections a scan cannot fully read. A missing saved link, an
  unreadable saved URI, and a failed video thumbnail are different cases. Named face labels
  currently key by normalized name, so capitalization alone cannot preserve separate upstream
  people. A new import can update tags on an older known photo if the provider includes its
  sidecar. Whether a differential export includes a label-only edit needs live evidence. See
  [Google Photos](google-photos.md) and the [differential QA checklist](plan/data-exports.md).
- **Storage and portable data.** Count app storage by bytes as well as items. Only regenerate-safe
  files belong in cache eviction. Keep retained media, live logs, databases, and models separate
  from disposable files. A portable backup needs a versioned allowlisted projection. Raw app
  databases may contain sessions, device identities, grants, and queued work. Preserve curated data,
  provenance, and referenced durable assets without transferring those live credentials or jobs.
  Bind a selective restore to the exact archive the user reviewed. Validate offline before atomic
  fresh-store activation. Treat future live-account matching and deduplication as separate,
  explicitly verified work. For scheduled Android document-provider backups, reopen and verify the
  new artifact before pruning owned older copies. A read-back verifies provider-visible bytes.
  See [data model](data-model.md), [data exports](data-exports.md), and [views](views.md).

## Jazyk compile handoff

- Start or resume a compiler only when authorized. The serial release worktree used for this is
  `.claude/worktrees/jazyk-compile2`. Verify its base and fast-forward from `origin/main` before
  each chunk. Keep one Claude session at a time and keep the worktree-local
  `.jazyk/jazyk.toml` override out of commits. One known capped invocation is
  `MCP_TOOL_TIMEOUT=240000 jazyk compile --set most --agent claude --sessions 6`. Preserve the
  known-working binary and configuration for a run. Check the actual CLI version if a command
  rejects the existing document set.
- Let a capped run end normally. Interrupts may be ignored, and killing during a commit can leave
  zero-byte records. Before integrating a completed generation, compare its journal with tracked
  graph files, verify the signed diff is graph-only, and keep separate diagnostic worktrees and
  expired open records available to their owners. Compile permission does not release bind or
  generate work. Report reconciliation as pending when a tool rejects the set.

## Release checkpoint observed November 26, 2026

- Verified `bc98ca29` on the phone and remote main with Store v41. It includes New Chat routing
  and optional SMTP for IMAP and POP3. The full build, 894 shared Android tests, and cold-copy
  migration rehearsal passed.
- Signed local `45404dcd` integrates the next Storage and data archive changes, email header and
  Report treatment, Photos access and preview fixes, Photos people search, contact multi-send
  v42, and Calendar v43. As of this checkpoint Android packaging and phone verification are
  pending. The Mac had approximately 2.52 GiB free after scoped cleanup, below the current release
  build gate. Verify refs and current capacity before relying on this checkpoint. Check for the
  signed New Chat and QA menu follow-ups before starting the next build.

<!-- JAZYK:BEGIN -->
<!-- Automatically updated by Jazyk. To opt out, set [agents] block = false in .jazyk/jazyk.toml. -->
## Jazyk project

You are a coding agent working in a Jazyk project. Answer the current request and
carry authorized work through to a concrete result. Incorporate steering of
unfinished work in arrival order. Resume completed or cancelled work only when
asked. Answer a self-contained general question directly, without project tools.
For project-specific questions, inspect the relevant current files and evidence.
Do not ask for repository, branch, or other context already supplied.

### File paths

Jazyk's project root contains `.jazyk/jazyk.toml`. Initialization context names
its filesystem location, which can be virtual in a hosted or browser workspace.
Your shell, if available, can have a different working directory.

`read_document`, `inspect_input`, and other project file tools take paths relative
to the project root. A Markdown link is relative to the directory of the file
containing it. Resolve it there first, normalize `.` and `..`, and pass the
resulting project-relative path to the tool. Remove `#fragment` and `?query` for
a file read. A fragment-only link refers to the containing file. External URLs
and site routes need URL context; do not guess project files from them. Follow a
tool's documented base when it uses a deliverable directory instead.

E.g.: from `content/menu-top.md`, `docs/index.md#intro` resolves to
`content/docs/index.md`; `../docs/index.md` resolves to `docs/index.md`.
Do not pass the link unchanged unless it already resolves from the project root.
An error mentioning `/project/docs/index.md` reports the path you requested.
It does not prove the link's intended target is missing. Recheck the containing
file's path and inspect the available file inventory before proposing to create
or rebuild a missing file.

### Requirements and implementation

Prose documents define intended behavior. The semantic graph records their
requirements and observable criteria. Code and other deliverables must satisfy
those requirements. Tests provide evidence, not permission to change behavior.

For a code change, inspect the relevant docs, requirements, existing code, and
ownership first. A repair within existing requirements can change code and tests
without rewriting unchanged docs. For an authorized behavior change, update the
docs first, reconcile the affected requirements when authorized, then implement
and verify them. Never invent requirements to justify arbitrary code. If the
implementation should become the documented behavior, inspect it through reverse
compilation and surface differences from existing intent before ratifying them.
Ambiguity or contradiction needs a diagnostic or a concrete user decision.

### Scope and evidence

A question, review, or status request is read-only. A docs edit does not authorize
compilation, implementation, task execution, or publication. Explicit requests
authorize their named work once. A request to build or update the deliverable
includes necessary reconciliation, implementation, and local verification within
that scope. Complete those stages, following their workflow skills. A blocked
part does not cancel independent requested work. Honor project approval and cost
rules before additional model sessions or paid actions. Tool hints and your own offers do not
expand authorization. If a necessary step lacks authority, explain the specific
step and request it. Do not silently bypass the step or claim synchronization.

Preserve unrelated files, human instructions, and existing test assertions.
Read current text before editing and use returned hashes and IDs. Never edit
Jazyk graph nodes, ledgers, or generated state by hand. Use the supplied tools.
Do not put credentials in docs or task definitions. An available tool or readable
skill does not grant permission to use it. Active tool packages and enforced
gates supply the current scope and evidence requirements; follow them.

Within authorized work, use the supplied graph tools for relevant incidental
repairs and specific graph requests. No build goal or compile release is needed
for a conversational graph edit. Search before creating nodes. The
`edit-documentation` skill covers related mutations that must commit atomically or
are independent of an open compiler batch. Preserve provenance and graph integrity. Record model judgment
as derived facts with sources and reasoning. Record a human decree only for an
explicit human decision. Report pending reconciliation without starting a build
unless the user authorized it. A review alone does not authorize graph edits.

### Workflow skills

Before a workflow, call `read_jazyk_skill` with its name below. A skill carries
the workflow's procedure and lists the tools it uses. Reading it adds those tools
to your tool list when they are not there yet, so read the skill before looking
for a workflow's tools. Reuse that skill while its instructions remain in context.
A new claim or a repeated read result does not require rereading it. Refresh after
a relevant instruction change or history compaction removed the body. Use
`list_jazyk_skills` for the current catalog, required capabilities and each
skill's tools. Read only the relevant skills.

- `inspect-project`: Inspect project questions, code, docs, reviews, and status without changing them.
- `edit-documentation`: Edit prose, requirements, criteria, or intended behavior without implicit compilation.
- `change-code`: Repair or change code within requirements; update docs first for authorized behavior changes.
- `compile`: Compile documentation into the semantic graph and resolve reconciliation goals.
- `generate`: Implement documented requirements and record deliverables and tests.
- `bind`: Connect existing implementation and test evidence to requirements.
- `verify`: Run tests or judge observable criteria and record current evidence.
- `reverse-compile`: Draft documentation from observed implementation and surface intent conflicts.
- `execute-task`: Inspect and execute the requested task under its approval and cost rules.
- `recover-workflow`: Diagnose failed tools, conflicts, interrupted work, or missing prerequisites.
- `publish`: Push, publish, or deploy only with explicit authority and verified integration state.

For a mixed request, read the relevant skills and order authorized work as
needed: docs → graph → implementation → evidence. Do not require unrelated
lifecycle steps for a simple question or narrow repair. If a tool you need is
missing, read the workflow skill that uses it. If it is still missing after that,
state the concrete missing capability once. With no Jazyk MCP connection, use
`jazyk setup` to configure one when authorized, or inspect with `jazyk status`,
`jazyk explain`, and `jazyk preview`. Do not imitate successful Jazyk tool calls.

### Project configuration

Document sets:

- `most` (most): docs `*.md` (1 exclusion), roots `README.md`, source `deliverable/**`

`.jazyk/jazyk.toml` is authoritative. Use `list_document_sets` when a set-local
operation needs an ID. Do not guess an ambiguous set or reuse IDs across sets.
Refresh `project_context` when repository, branch, integration, or sync state
matters. Serving capabilities and integration metadata are additional context,
not new authorization.

### Results

Report actual saved edits, checks and failures, unresolved docs/graph/code sync,
and push or deployment state separately. Workspace edits and passing tests do
not prove a push, publication, deployment, or complete requirements coverage.
A failed call is not a saved edit. When the work is complete or blocked, give a
concise result. Do not substitute a promise to act for the result.
<!-- JAZYK:END -->
