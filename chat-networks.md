# Chat networks

Chat networks run through the open mautrix **bridgev2** network connectors, embedded as libraries in
the Go core. `most` replaces only the Matrix side of the bridges.

## `localmx`

bridgev2 has two seams: the per-network `NetworkConnector` / `NetworkAPI`, and the Matrix-facing
`MatrixConnector` / `MatrixAPI`. `localmx` is `most`'s own implementation of `MatrixConnector` and
`MatrixAPI`.

- `localmx` writes rooms, ghosts and events into the local store instead of a homeserver.
- User actions go back into a connector through `Bridge.QueueMatrixEvent`.
- `localmx` maps bridgev2 portals to conversations, ghosts to identities, and messages to items.
- `localmx` supports reactions, edits, redactions, read receipts, typing notifications, media and
  backfill.
- It creates a conversation when the connector calls `CreateRoom`.

whyyor/tuimessenger's `matrixconn` is public prior art for this seam.

## Networks and priorities

| Priority | Network | Connector | Notes |
|---|---|---|---|
| **P1** | Messenger | mautrix-meta | The busiest network, with the highest checkpoint risk |
| **P1** | WhatsApp | mautrix-whatsapp | Each install uses one of the 4 linked-device slots |
| **P1** | Telegram | mautrix-telegram (Go) | The safest network and the debug target |
| **P1** | Google Messages (SMS, MMS, RCS) | mautrix-gmessages | See below |
| P2 | Signal | mautrix-signal | Needs the Rust `libsignal-ffi` |
| P2 | Discord | mautrix-discord (`megadiscord` bridgev2 port) | ToS risk; the port is unfinished |
| P2 | LinkedIn | mautrix-linkedin | Pure Go |
| P2 | Slack | mautrix-slack | Token or cookie login |
| P3 | Instagram | mautrix-instagram | High breakage, no E2EE |
| P3 | LINE | beeper/line | Single session |
| P3 | X | mautrix-twitter | XChat E2EE supported |
| P3 | Google Voice | mautrix-gvoice | Needs Electron; maybe Mac-only with a bundled runtime |
| P3 | Google Chat | — | The bridge is stale Python |
| P3 | Teams | beeper/teams | Personal accounts only |

## Building connectors

- Bridges build with the `goolm` tag, so no libolm is needed.
- On Android, the Signal connector links `libc++_shared.so`, which the APK ships in
  `jniLibs/arm64-v8a`.

## Google Messages: SMS, MMS and RCS (P1)

Google Messages stays the phone's default SMS app. `most` reaches all texting (SMS, MMS and RCS)
through mautrix-gmessages, which uses Google Messages' "Messages for Web" pairing. `most` never
takes the default-SMS role, so RCS keeps working normally.

- **The phone relays everything.** Google Messages on the phone must be online, and every message
  passes through it, even when `most` runs on the Mac.
- **Login** uses Google account cookies, then a confirmation by tapping an emoji on the phone. QR
  login no longer works. The cookie step runs in an embedded webview and maps onto the generic login
  steps (see [login-and-health.md](login-and-health.md)).
- SMS and RCS identities are E.164 phone numbers, so they auto-merge with WhatsApp, Signal and
  Telegram identities that share the number.
- Running gmessages on the phone itself works through a loop: `most` talks to Google's relay, which
  talks to Google Messages on the same phone. It is the only way to show RCS inside `most` on
  Android.

### Where gmessages runs

Google Messages for Web likely allows only one active session at a time **[unverified]**. The Phase 0
pairing test (see [roadmap.md](roadmap.md)) decides where gmessages runs:

- If two sessions stay active together, gmessages runs on both the Mac and the phone, like the other
  networks.
- If only one session stays active, gmessages runs on one device only, by default the Mac. The
  Android app then shows a deep link into Google Messages for those threads.

### Native SMS read fallback (P3, Android)

When gmessages is disconnected, the Android app can read plain SMS from `Telephony.Sms` and
`Telephony.Mms` (with `READ_SMS` and a `ContentObserver`). This fallback is read-only: it never sends
and never takes the default-SMS role. RCS is never visible this way.

## NotificationListener fallback (P3, Android)

For long-tail apps, a `NotificationListenerService` reads incoming notifications and replies through
`RemoteInput`. It has no history and no media.

## Cross-network group merging (P2)

The same group on two networks (for example "Fords Adam Nadja Eve" on both WhatsApp and Messenger)
can be merged manually into one hub row.
