# Login and health

## Login flows

Every account logs in through one generic, step-based login UI.

- bridgev2 `LoginProcess` steps (QR code, cookies, user input, webview) map onto generic UI steps
  defined by bridgev2's `login-step.schema.json`.
- OAuth flows for Google and Zoom map onto the same generic steps.
- Native sources offer their logins as networks too: Gmail's app-password login is one user input
  step (address and app password) whose instructions explain how to create the app password.
- Steps that collect cookies run in an embedded webview.
- Each device logs in to each account on its own.

## Account health

- Every account shows a health badge.
- A bridge account's badge reflects its bridgev2 `BridgeState`.
- A native source's badge reflects its connection and sync errors.

## Diagnostic log

The core writes one log for itself and every bridge. The app shows it on a **Logs** screen, reached
from Accounts, so a stuck login or a dropped connection can be diagnosed on the device:

- The log can be filtered to one bridge (WhatsApp, Telegram, Messenger, Google Messages) or to the
  core alone, and to warnings and errors only.
- Each entry shows its time, level, bridge and message; tapping it shows all its fields.
- A debug switch raises the log detail until the app restarts.
- The visible entries can be copied as text, to share them for diagnosis.
- The log never contains passwords, cookies, tokens or message text.

## Connection doctor (Android)

The Android app has a "connection doctor" screen that checks the battery and background settings the
core needs to stay connected, and links to the settings that fix them. On Samsung One UI it checks:

- Battery for `most` is set to **Unrestricted**.
- `most` is in **Never sleeping apps** (Battery → Background usage limits).
- "Put unused apps to sleep" is off, or `most` is exempt.
- "Remove permissions if app is unused" is off.

Anything else One UI is found to need is added to the connection doctor.
