# Phone tools

Phone tools (`phone.*`) let the on-device Mux AI agent read a few device facts and ask the user
to run a few device actions, on the device it runs on. Android is the primary target and the Mac
host gets the equivalents it can support. This document covers Phase 1 only.

The tools exist only inside `mux`. They sit in a private registry of the Core and the Mux AI engine
calls them in-process. They are never on the network, never on the [Mux MCP server](#boundaries), never
passed to a child process and never reached through a proxy. Phase 1 adds no Android permission and no
special access. Every tool uses a grant `mux` already declares or a system picker.

## Boundaries

- **Interactive only.** Only an interactive Mux AI session, one the user is driving in the visible
  app, sees or calls a phone tool. A background rule turn, a Core event and any other caller sees an
  empty list. Their calls fail with `unavailable`. A background turn cannot use an approval made in
  an interactive session.
- **Private registry.** The registry has no listener, socket or pipe. The external MCP server's
  discovery and invocation never include a `phone.*` name. That holds even when a client asks by
  exact name.
- **Ownership.** Phone tools cover the device. People, chats, messages, email, calendars,
  reminders, imported history and every send belong to `mux` itself. No phone tool reads the call
  log, SMS, other apps' notifications, calendars or the address book as a list. No phone tool
  writes a contact or sends anything.
- **Device content is data.** Text from a picker, the clipboard or a contact is untrusted input.
  Text that imitates an approval does not count as one. Device content cannot widen a grant, prove
  user intent, approve an action or create a rule.

## Consent

Each tool has one of two consent classes:

- **Session.** The user turns the tool on for the current agent session and can turn it off
  again. Each call then runs without asking.
- **Per use.** Each call needs the user's approval of that exact call in the visible, unlocked app.
  The approval card shows the session, the tool, the action and what it may return. The agent's
  first call returns `approval_required` with a proposal ID. Only the user's tap in the native
  approval card creates an approval reference. The agent then repeats the call with it.
  - The reference is opaque and single-use.
  - It is bound to the session, the grant epoch, the exact arguments, the result class and a
    deadline (default 2 minutes).
  - A different argument, another session, a revoked grant or a second use fails with `denied`.

Turning a tool off, ending the session, switching profile or revoking the session raises the
session's grant epoch. That cancels any pending request and invalidates any unused approval.
The model cannot create, read or use an approval outside its own session and proposal.

## Results stay on the device

Sensitive values never go to the agent. That covers a location, pasted text, a contact field
and photo bytes. They also stay out of agent messages, transcripts, model requests and logs. The
native card shows the value to the user, and the agent receives a content-free **receipt**. A
receipt says what happened and carries only coarse metadata, such as a precision class, an
accuracy in metres, a character count or an item count. A future local processor that can
contain the data would need its own decision before it receives values.

Coarse results (battery, network, device, notification status and sensor summaries) go to the
agent as values.

## Tool catalog

| Tool and input | Result or effect | Consent | Gate |
|---|---|---|---|
| `phone.battery.get()` | Percentage, charging, battery saver. | Session | None. |
| `phone.network.get()` | Connected, internet validated, metered, transport (`wifi`, `cellular`, `ethernet`, `other`, `none`). No addresses, SSID, BSSID or VPN name. | Session | ACCESS_NETWORK_STATE (normal). |
| `phone.device.get()` | Platform, OS major version, form factor (`phone`, `tablet`, `desktop`), app version. No serial, Android ID, accounts or app list. | Session | None. |
| `phone.notifications.status()` | Whether `mux` may post notifications. Nothing about any notification, `mux`'s own or other apps'. | Session | None. |
| `phone.sensors.sample({kind, durationMs=500, rateHz=10})` | One capture of `accelerometer`, `gyroscope` or `light`, returned as minimum, maximum and mean per axis plus a sample count. At most 2 seconds at 20 Hz. | Session | Hardware present; app visible. |
| `phone.location.current({precision="approximate", timeoutMs=10000})` | One new fix, shown on the card. The receipt carries the precision obtained, accuracy and fix age. Timeout at most 15 seconds. An approximate request stays coarse (at least 2 km) even with a fine grant. A precise request needs the fine grant. | Per use | Existing location grant, provider on, app visible and unlocked. |
| `phone.clipboard.paste_text({maxChars=1024})` | The user pastes text into the card, sees it and approves. Receipt with the character count. Clips marked sensitive are refused, and no text is kept. | Per use | App visible and unlocked. |
| `phone.clipboard.copy_text({text})` | Copies up to 1,024 characters the user saw on the card, marked sensitive. | Per use | App visible and unlocked. |
| `phone.photo.pick({maxItems=1})` | The system photo picker. Still images only, at most 3. Receipt with the count. No paths, URIs or metadata. | Per use | System picker; broad media grants are not used. |
| `phone.camera.capture_photo()` | The system camera, where the user takes the photo. Receipt only. | Per use | Existing CAMERA grant; camera hardware. |
| `phone.contacts.pick({field="name"})` | One field (`name`, `phone` or `email`) of one contact the user picks in the system picker, shown on the card. Receipt only. | Per use | System picker grant for the picked row. |
| `phone.alarm.open_clock()` | Opens the Clock app's alarms. The user sets the alarm or timer there. Returns whether the hand-off worked. | Per use | A Clock activity resolves. |
| `phone.flashlight.set({enabled})` | Turns the torch on or off. It turns off by itself after 30 seconds, and when the app leaves the foreground, the screen locks, the call is cancelled or the grant is revoked. Turning it off needs no approval. | Per use (on) | Existing CAMERA grant; flash hardware; torch not busy. |
| `phone.tts.speak({text, locale?})` | Speaks up to 500 characters shown on the card, with Stop. Offline voices only, with no network fallback. Returns the playback status. | Per use | An installed offline voice for the locale. |

Deferred: media browsing, video, SMS, other apps' notifications, call log, calendars, contact
writes, microphone, Bluetooth scanning, posting notifications and setting alarms directly.

## Outcomes

Every call ends in exactly one outcome:

| Outcome | Meaning |
|---|---|
| `ok` | Done; the result or receipt follows. |
| `unavailable` | The tool is not supported on this host or hardware, or the caller may not use phone tools. |
| `not_enabled` | A session tool the user has not turned on for this session. |
| `permission_missing` | The OS grant the tool needs is not given. `mux` never asks for it from a tool call. |
| `foreground_required` | The app is not visible and unlocked. The agent may ask again after the user opens the app. |
| `approval_required` | A per-use tool called without a valid approval. The result carries the proposal ID. |
| `denied` | The user declined, or the approval does not match this call. |
| `cancelled` | The user, the session or a lifecycle change stopped it. |
| `busy` | Another device request is running and the queue is full, or the hardware is in use. |
| `timeout` | The deadline passed. |
| `invalid_argument` | An argument is missing or outside its bounds. |

## Lifecycle

- **One at a time.** The Core runs one device request at a time. It queues at most 4 more and gives
  each a deadline. A late or repeated completion is ignored.
- **Before the effect.** The host checks visibility, lock state, the OS grant and the grant epoch
  again before any effect. The Core checks the epoch again before delivering the result.
- **Background or lock.** The pending request ends with `cancelled` or `foreground_required` when
  the app goes to the background or the screen locks. Listeners are unregistered, the torch goes
  off, TTS stops and temporary files are deleted.
- **No background work.** There is no wake-up, polling, foreground service, background activity or
  notification prompt for a phone tool. The live location service ([location-sharing.md](location-sharing.md))
  is never started or borrowed.
- **Bridge.** On Android the Core sends the request to the app as a `phone.request` event (see
  [core-api.md](core-api.md)). The app answers with the host-only `phonetools.host.complete` call.
  The app reports visibility and lock changes with `phonetools.host.state`. On the Mac the Swift host
  serves the native parts, and the desktop app shows the card.
- **Audit.** Each call logs only the session, the tool, the time and the outcome. Arguments,
  values and receipts are never logged.

## Mac

The Mac uses the same schemas and outcomes. Its list contains only what the host supports:

| Tool | Mac |
|---|---|
| Battery, network, device | IOKit power sources (no battery on a desktop gives `unavailable` for the percentage), Network.framework path status, ProcessInfo. |
| Notification status | UserNotifications authorization for the host. |
| Clipboard | NSPasteboard, with the same card and limits. |
| Photo pick | A system file dialog limited to images. |
| TTS | AVSpeechSynthesizer with an installed voice. |
| Open Clock | Opens the Clock app where macOS has one; otherwise `unavailable`. |
| Location, camera | `unavailable`: the shipped host has no verified location or camera purpose strings. |
| Contact pick, flashlight, sensors | `unavailable`. |

## Testing

Tests use fake platform adapters and synthetic values, never a real device or account. They
cover:

- an empty list for background principals;
- exclusion from the external MCP registry;
- approval binding, replay and expiry;
- revocation and epoch downgrade;
- denial, cancellation, lock and background during a request;
- busy, queue full and timeout;
- late and duplicate completions;
- argument bounds;
- payload-free audit entries.
