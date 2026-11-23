# most: plan

A personal, on-device unified inbox for Android and macOS. Chats (via the open mautrix/Beeper
bridges, embedded as libraries), several email accounts, calendars and Zoom meetings all live in one
list, grouped by person. There is no server and no Matrix homeserver.

## For the implementing agent: read in this order

1. [PLAN.md](PLAN.md): decisions, architecture, **priorities (P1 = MVP)**, phases and exit criteria, risks.
2. [DATA-MODEL.md](DATA-MODEL.md): the storage schema, person grouping and cross-source dedup.
   This is the contract for `core/store`, `core/people` and `core/dedup`.
3. [RESEARCH.md](RESEARCH.md): evidence and sources. Check it before changing a decision.
4. [spikes/](spikes/): verified 2026-11-22.
   - `build-android.sh`: cross-compiles WhatsApp, Google Messages, Messenger, Telegram and Signal
     for android/arm64 and runs them on an emulator.
   - `combo/`: links four connectors into one Go binary, the template for `core/`.

Ground rules:
- **Build only P1 until the MVP (Phases 0–3) is done.** Phase 0 is a go/no-go gate; report its
  measurements before continuing.
- **Never modify upstream bridge code.** Pin versions in `deps.lock` and adapt in `localmx`.
- **Write code beside this folder** (`core/`, `app/`, `mac/`), never inside `plan/`.
- **Logins use real personal accounts.** Never automate sends, and add new Meta (WhatsApp/Messenger)
  sessions slowly (see the Risks table in PLAN.md).
- **Never log out existing sessions while testing**, especially Telegram, which also carries
  VocalCord notifications.
- Facts marked **[unverified]** must be checked before you depend on them.

## Environment and accounts (decided 2026-11-22)

- **Test phone: Samsung Galaxy S23 Ultra.** All Android exit criteria (latency after Doze, battery
  per day, 48 h stability) are measured on it. One UI kills background apps aggressively, so
  onboarding and the Phase 0 setup must include all of these:
  - Settings → Battery → `most` → **Unrestricted**.
  - Add `most` to **Never sleeping apps** (Battery → Background usage limits).
  - Turn off "Put unused apps to sleep" or confirm `most` is exempt.
  - Turn off "Remove permissions if app is unused".

  Document anything else One UI needs in the "connection doctor" screen.
- **Email accounts: a mix of free Gmail and one paid Google Workspace domain where the user is the admin.**
  - Free Gmail: the unverified "In production" OAuth app with a one-time warning screen
    (see RESEARCH.md §6).
  - Workspace: the admin marks the OAuth client as **Trusted** in the Admin console (Security → API
    controls → App access control → Configure new app → by OAuth client ID). That removes the
    unverified-app block for that domain.
  - The user creates the GCP project and OAuth clients (desktop + Android) under their own Google
    account. The agent writes the step-by-step instructions and never creates cloud resources itself.
- **Real personal accounts for every network, including in testing.** No throwaway accounts.
  - Never automate sends.
  - Add one new Meta session (WhatsApp, Messenger) at a time, days apart.
  - Never log out or unlink existing sessions.
- **Beeper keeps running in parallel** until the user decides to switch.
  - WhatsApp: Beeper + `most` on Mac + `most` on phone = 3 of the 4 linked-device slots.
  - Google Messages: the pairing likely allows one active session **[unverified]**. Don't pair `most`
    until the user explicitly approves the Phase 0 pairing test, because it may disconnect Beeper's
    pairing. If it does, Google Messages stays in Beeper until the user chooses to switch.
  - Telegram: also the VocalCord notification channel. Never terminate other sessions.

## Assets

- [logo/](logo/): app icon and wordmark (SVG plus PNG renders).
