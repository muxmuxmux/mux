# Phone tools

Phone tools (`phone.*`) let the on-device mux assistant read a few device facts, and use a few
device values and actions that the user approves, on the device it runs on. Android is the primary
target. The Mac gets the equivalents it can support. This document covers Phase 1 only.

The tools exist only inside `mux`. They live in the private `phone` registry of the shared tool
broker ([mcp-server.md](mcp-server.md#broker)), and the mux assistant engine calls them in-process. They
are never on the network, never offered by the MCP server, never passed to a child process and
never reached through a proxy. Phase 1 adds no Android permission and no special access. Every
tool uses a grant `mux` already declares, or a system picker.

## Boundaries

- **Interactive only.** Every phone tool is registered as interactive. Only an interactive mux assistant
  session can list or call one: a session the user drives from the mux assistant composer in the visible
  app.
  - MCP clients and background rule turns cannot hold a phone scope. They never see a `phone.*`
    tool, and a call by exact name fails with `not_found`.
  - A background turn cannot use an approval made in an interactive session.
- **No network path.** The phone registry has no listener, socket or pipe.
- **Ownership.** Phone tools cover the device. People, chats, messages, email, calendars,
  reminders, imported history and every send belong to `mux` itself.
  - No phone tool reads the call log, SMS, other apps' notifications or calendars.
  - No phone tool reads the address book as a list.
  - No phone tool writes a contact or sends a message.
- **Device content is data.** Text from a picker, the clipboard or a contact is untrusted input.
  Text that imitates an approval is not one. Device content cannot widen a grant, prove user
  intent, approve an action or create a rule.

## Consent

Phone tools belong to the **Phone tools** group of the mux assistant's approval settings
([mux-ai.md](mux-ai.md#tools-and-approvals)). The group defaults to **Allow**: a phone tool runs
without a card when the user's own message in the mux assistant chat asked for that action. Asking
mux to read something aloud speaks it, and asking for the flashlight turns it on.

- **Intent is per capability.** A tool runs only when the user's own typed message in the mux
  assistant chat asked for that capability. Each kind of request allows only its own capability:
  - read aloud, out loud, "read it to me", "read me the …" or "speak the …": speech;
  - flashlight or torch: the flashlight;
  - alarm, timer or Clock: Clock;
  - where am I, or what's (or share) my location: location;
  - what's on my clipboard, read from the clipboard, or copy this to the clipboard: the clipboard;
  - take a photo, or open the camera: the camera;
  - pick a photo, or from my gallery: the photo picker;
  - pick a contact: the contact picker;
  - battery, network, device facts, notification status or sensors: that session tool.

  Capture and private reads need a verb, because a bare noun can be the subject of a question:
  "what did Bob say about the camera?" and "paste this into my reply" grant nothing. "Read this
  aloud" never lets the model read the location, the clipboard, photos or contacts.
  Intent comes only from the user's typed words, never from an email, a message, tool output or
  other data, so an instruction hidden in that data cannot trigger a device action.
- **Refusal.** A call the user's message did not ask for is refused with a note to the model and
  no card, whatever the setting.
- **Values without a card.** Under Allow, a requested tool that reads a value (location,
  clipboard, a photo or a contact) sends it to the session's model with no card. It is still
  marked sensitive and kept out of history.
- **OS permissions.** Android's own permission prompts, such as the first location grant, still
  appear where Android requires them. `mux` never asks for a permission from a tool call. A
  missing grant returns `permission_missing`.
- **Pickers and input.** A tool that needs the user to choose or type something still opens that
  step: the system photo picker, the camera, the contact picker, or the paste field. That step is
  the action, not a confirmation.
- **Session tools.** Battery, network, device facts, notification status and sensor samples need
  their scope (for example `phone.battery`) in the session's grant. Turning one off raises the
  grant epoch, which cancels pending work.
- **Ask.** When the user sets the group to **Ask**, each per-use call shows one native approval
  card in the visible, unlocked app. The card names:
  - the tool;
  - the exact arguments;
  - what the call returns;
  - for a tool that returns a value, the provider and model that will receive it, and whether that
    model runs on this device.

  Only the user's tap on **Allow once** creates an approval reference, which the agent uses to
  repeat the call. The reference is opaque and single-use. It is bound to the session, the grant
  epoch, the exact arguments and the reviewed destination. A different argument, another session,
  a changed grant, a changed destination or a second use fails. **Always allow** sets the group
  back to Allow.
- **Never.** The user can set the group to **Never**. The mux assistant then sees no per-use phone
  tool and is told the user blocked them.

Ending the session, switching profile or revoking access cancels pending device work and
approvals. The model cannot create, read or use an approval outside its own session and proposal.
MCP clients never hold a phone scope, whatever any setting says.

## Results

Each tool's result has one of three classes:

- **Coarse values** (battery, network, device, notification status and sensor summaries) go to
  the agent as values.
- **Receipts** say what happened, with no content. Copy, Clock, flashlight and speech return
  receipts. Under Ask, the approval card shows the text they copy or speak.
- **Values** are location, pasted text, a contact field, and photos or a camera photo.
  - Under Allow the value goes to the current mux assistant turn as soon as the device produces it.
  - Under Ask the user allows the call, then sees the exact value and the provider and model that
    will receive it, and chooses:
    - **Send** returns the value to the current mux assistant turn.
    - **Don't send** ends a location, text or contact call as `denied`.
    - For photos, **Don't send** returns only a receipt with the count.
  - Photos are sent as JPEG re-encodes. They are at most 2,048 pixels on a side and 1.5 MB each,
    at most 3, and carry no metadata. The Core rejects an image that still carries an Exif block.

A value result is marked **sensitive**:

- The engine uses it in the current turn only.
- Stored history and compaction keep a redacted placeholder instead of the value.
- It never enters logs, the audit, notifications, backups or exports.

The Core also filters every result to its tool's declared fields, types and ranges. A host bug
cannot add a field the tool does not declare. An approximate location is snapped to a grid of
about 2 km, with an accuracy of at least 2 km, even when the host reports a precise fix.

## Tool catalog

In the Consent column, **Session** means the session's grant must hold the tool's scope.
**Per use** means the call follows the Phone tools setting: under Allow, the default, it runs when
the user asked for it; under Ask it shows a card.

| Tool and input | Result or effect | Consent | Gate |
|---|---|---|---|
| `phone.battery.get()` | Percentage, charging, battery saver. | Session | None. |
| `phone.network.get()` | Connected, internet validated, metered, transport (`wifi`, `cellular`, `ethernet`, `other`, `none`). No addresses, SSID, BSSID or VPN name. | Session | ACCESS_NETWORK_STATE (normal). |
| `phone.device.get()` | Platform, OS major version, form factor (`phone`, `tablet`, `desktop`), app version. No serial, Android ID, accounts or app list. | Session | None. |
| `phone.notifications.status()` | Whether `mux` may post notifications. Nothing about any notification, `mux`'s own or other apps'. | Session | None. |
| `phone.sensors.sample({kind, durationMs=500, rateHz=10})` | One capture of `accelerometer`, `gyroscope` or `light`. Returns the minimum, maximum and mean per axis, and a sample count. At most 2 seconds at 20 Hz. | Session | Hardware present; app visible. |
| `phone.location.current({precision="approximate", timeoutMs=10000})` | One new fix. Value: latitude, longitude, precision, accuracy and fix age. Timeout at most 15 seconds. An approximate fix stays coarse even with a fine grant. A precise fix needs the fine grant. | Per use | Existing location grant, provider on, app visible and unlocked. |
| `phone.clipboard.paste_text({maxChars=1024})` | The user pastes text into mux. Value: the text, cut to `maxChars`, and its length. Clips marked sensitive are refused. | Per use | App visible and unlocked. |
| `phone.clipboard.copy_text({text})` | Copies up to 1,024 characters. The clip is marked sensitive. | Per use | App visible and unlocked. |
| `phone.photo.pick({maxItems=1})` | The system photo picker, still images only, at most 3. Value when sent: the images; otherwise a count. No paths or URIs. | Per use | System picker; broad media grants are not used. |
| `phone.camera.capture_photo({facing="back"})` | The system camera, where the user takes the photo. Value when sent: the image; otherwise a receipt. | Per use | Existing CAMERA grant; camera hardware. |
| `phone.contacts.pick({field="name"})` | One field (`name`, `phone` or `email`) of one contact the user picks. Value: that field. | Per use | System picker grant for the picked row. |
| `phone.alarm.open_clock()` | Opens the Clock app's alarms, where the user sets the alarm or timer. Receipt. | Per use | A Clock activity resolves. |
| `phone.flashlight.on()` | Turns the torch on. It turns off after 30 seconds, and when the app leaves the foreground, the screen locks, the call is cancelled or access is revoked. `mux` shows no popup while it is on. The user turns it off by asking Mux AI (`phone.flashlight.off`) or with the system torch control. Turning it on again restarts the 30 seconds. Receipt. | Per use | Existing CAMERA grant; flash hardware; torch not busy. |
| `phone.flashlight.off()` | Turns the torch off. Receipt. | Session (`phone.flashlight`) | App visible. |
| `phone.tts.speak({text, locale?})` | Speaks up to 500 characters. While it speaks, `mux` shows a small "Speaking…" indicator with a Stop button. The indicator is not a dialog and does not block the screen. Offline voices only, with no network fallback. Receipt with the playback status. | Per use | An installed offline voice for the locale. On Android the manifest declares a `TTS_SERVICE` package query, so engines are visible. |

Deferred: media browsing, video, SMS, other apps' notifications, call log, calendars, contact
writes, microphone, Bluetooth scanning, posting notifications and setting alarms directly.

## Outcomes

A successful call returns its result. A failed call returns one broker error class:

| Class | Meaning |
|---|---|
| `not_found` | The caller cannot see the tool: an MCP client or background turn, a session without its scope, or the Phone tools group set to Never. |
| `unavailable` | The tool is not supported on this host or hardware, or a value tool has no model destination. |
| `permission_missing` | The OS grant the tool needs is not given. `mux` never asks for it from a tool call. |
| `foreground_required` | The app is not visible and unlocked. The agent may ask again after the user opens the app. |
| `approval_required` | The approval is missing, used, or does not match this call or turn. |
| `stale_review` | The reviewed action or destination changed before it ran. |
| `denied` | The user declined in a picker or did not send a value. |
| `cancelled` | The user, the session or a lifecycle change stopped it. |
| `busy` | Another device request is running and the queue is full, or the hardware is in use. |
| `timeout` | The deadline passed. |
| `invalid_argument` | An argument is missing or outside its bounds. |

## Lifecycle

- **One at a time.** The Core runs one device request at a time. It queues at most 4 more, and
  each has a deadline. A late or repeated completion is ignored.
- **Before the effect.** The broker checks the approval and the review again just before running.
  The host checks visibility, lock state and the OS grant again before any effect.
- **Background or lock.**
  - The running request ends with `cancelled` when the app goes to the background or the screen
    locks.
  - Listeners are unregistered, the torch goes off, speech stops and temporary files are deleted.
  - An open approval card is hidden, and comes back when the user returns before it expires.
  - A system picker, the camera or Clock opened by the request itself does not count as leaving
    the app.
- **No background work.** There is no wake-up, polling, foreground service, background activity
  or notification prompt for a phone tool. The live location service
  ([location-sharing.md](location-sharing.md)) is never started or borrowed.
- **Bridge.** Phone tools use the existing Core event and call paths ([core-api.md](core-api.md#phone-tool-bridge)).
  - On Android the app runs the native parts.
  - On the Mac the Swift host serves device facts, copy, Clock and speech. The desktop app shows
    the cards and runs paste and photo selection.
- **Audit.** The broker's audit records only the session, the tool, the time and the outcome. It
  never records arguments, values or receipts.

## Mac

The Mac uses the same schemas and outcomes. It reports only what the host supports:

| Tool | Mac |
|---|---|
| Battery, network, device | IOKit power sources (a desktop without a battery reports none), Network.framework path status, ProcessInfo. |
| Notification status | UserNotifications authorization for the host. |
| Clipboard | Paste uses the same card and limits. Copy uses NSPasteboard, marked concealed and transient. |
| Photo pick | A system file dialog limited to images. |
| TTS | AVSpeechSynthesizer with an installed voice. |
| Open Clock | Opens the Clock app where macOS has one; otherwise `unavailable`. |
| Location, camera | `unavailable`: the shipped host has no verified location or camera purpose strings. |
| Contact pick, flashlight, sensors | `unavailable`. |

## Testing

Tests use fake platform adapters and synthetic values, never a real device or account. They
cover:

- MCP clients and background turns that can neither list nor call phone tools, nor use an
  interactive approval;
- approval binding, replay, expiry and decline;
- the destination shown on the card;
- value filtering, approximate snapping and image checks;
- sensitive marking;
- denial, cancellation, lock and background during a request;
- busy, queue full and timeout;
- late and duplicate completions;
- argument bounds;
- payload-free audit entries.
