# Account safety

`most` logs in to the user's real personal accounts, including during testing. These rules protect
those accounts.

## Rules

- `most` never automates sends. Every message is sent by a human action, except throttled blasts and
  scheduled sends the user created (see [outbound.md](outbound.md)).
- New Meta sessions (WhatsApp, Messenger) are added one at a time, days apart, because each new
  session raises checkpoint risk.
- 2FA stays on for Meta accounts, and usage stays human-like.
- `most` never logs out or unlinks other sessions, especially on Telegram, which also carries the
  user's VocalCord notifications.
- Google Messages is paired only after the user approves it, because pairing may disconnect another
  session.
- Voice-note transcription and translation run on the device. Message text and audio are never
  sent to a cloud service, and models are downloaded only when the user taps Download, with their
  size shown (see [apps.md](apps.md#on-device-language-tools)).
- `most` never creates cloud resources such as GCP projects, OAuth clients or Zoom apps. It ships
  step-by-step instructions, and the user creates them.

## Session limits

| Network | Limit and handling |
|---|---|
| Telegram, Signal | Generous limits; Signal allows 5 linked devices |
| WhatsApp | 4 linked-device slots; each `most` install takes one |
| Messenger, Instagram | Each new session raises checkpoint risk; add one device at a time, days apart |
| Google Messages | Likely a single active web pairing **[unverified]** |
| LINE | A single session |
| LinkedIn | Probably several sessions |

Each network's hosting device is decided per network, so logins never kick each other out.

## Running beside Beeper

Beeper keeps running in parallel until the user decides to switch.

- WhatsApp: Beeper, `most` on the Mac and `most` on the phone use 3 of the 4 linked-device slots.
- Google Messages stays in Beeper until the user approves the pairing test. If the test shows a
  single active session, switching is one step: unpair Beeper, then pair `most`.

## Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Meta account flags or bans | Losing an account | Human-like use, no automated sends, 2FA on, sessions added slowly |
| Android kills the service | Missed messages | Foreground service plus exemption, measured in Phase 0; FCM-hook relay as plan B |
| bridgev2 API churn breaks `localmx` | Painful bumps | Pin one monthly release set; keep `localmx` small |
| Linked-device and session limits | Logins kick each other out | Decide per network which devices host it |
| Google OAuth policy | Email, contacts or calendar login breaks | Own GCP project in production; app-password fallback for mail |
| Zoom unpublished apps work only in their own account | Extra setup per Zoom account | One app per account, or Server-to-Server OAuth |
| Wrong auto-merges (shared family phone or email) | Mixed timelines | Exact keys only; easy split; splits are never re-merged |
| Dedup false positives (PMI reuse) | Unrelated meetings merged | Always key on the Zoom id plus the occurrence start |
| Blasts look like spam to Meta | Account flagged or banned | Mandatory throttle and cap, existing conversations only, warnings for large blasts |
| Send later misses its time (device off, Doze) | A late message | Network-native scheduling first; exact alarms; a "sent late" marker |
| Binary size and RAM | A large APK | Strip; drop connectors with build tags; measure |
| AGPL | No closed-source shipping | Personal use; `most` is AGPL |
| Maintenance | Ongoing time | Connectors stay upstream; `most` owns only `localmx`, sources, store and UI |
