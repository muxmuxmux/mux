# LocalSend (nearby file sharing)

`mux` is a native peer of [LocalSend](https://localsend.org), the open-source AirDrop alternative
for Android, iOS, macOS, Windows and Linux. Phones and computers on the same Wi-Fi send files and
short text to `mux`, and `mux` sends files back, with no account, server or internet. The user
asked for it, so it is **P1**, built beside the MVP (see [roadmap.md](roadmap.md#pulled-forward)).
Android comes first; the macOS app gets it later from the same Go code.

LocalSend is **opt-in and off by default**. Nothing listens on the network or announces the device
until the user turns it on in Accounts.

## What the user sees

- **Accounts** lists LocalSend like any other network. While it has no account it is a row under
  **Add a network**; its **Add account** opens a setup step that explains what nearby devices can see
  (see [Privacy](#privacy)), then asks for the name to show (the alias) and the mode, and ends with
  **Add**, which turns LocalSend on.
- LocalSend has at most one account (network `localsend`), named after the alias. Once it exists its
  card has no **Add account**.
- The LocalSend account's settings page holds LocalSend's own settings: the on/off switch, the mode,
  the alias, "Visible to nearby devices as <alias>" while it runs, how many devices are nearby, and
  the device's fingerprint, with the same privacy notes. They can be changed there at any time.
- **Modes:**
  - **Only while the app is open** (the default): LocalSend runs while `mux` is on screen, and for
    the grace period after it leaves the screen (3 minutes by default; see [battery.md](battery.md#nearby-features-after-leaving-the-app)).
  - **Always**: LocalSend runs in the foreground service, like the chat networks.
- **Each device is its own thread.** A device that sent or received something is an identity of
  network `localsend`, keyed by its fingerprint and named by its alias, so it joins a person like any
  other identity. Its transfers form one DM conversation titled with its alias.
- A device's alias is a claim, not a verified name. Its fingerprint is what identifies it (see
  [Identity](#identity)).
- The header of every LocalSend conversation says "Visible to nearby devices as <alias>", or that
  LocalSend is off, and whether the device is nearby now.
- Received files are file bubbles in the device's thread, with the same rendering as files from any
  chat network: photos and videos inline, other files as a file row that opens in the viewer or
  another app. Received text is a text bubble.

### Receiving

- Every incoming transfer waits in the exact device's chat. Its offer lists each file's name
  and size (or the text, for a text message) with **Accept** and **Decline**. An Android LocalSend
  notification opens that chat. The notification contains no transfer preview or consent action.
  When the device belongs to a contact, the merged contact chat also shows its waiting offer
  for the current profile and channel filters. Accept and Decline apply to that exact device
  even when the composer is set to another network.
- Nothing is accepted without the user's tap. `mux` has no auto-accept.
- **Accept** receives every file into the app's own storage (the blob store, see
  [data-model.md](data-model.md)) and adds it to the device's thread when it is complete. A file whose
  SHA-256 the sender gave is checked against it, and a file that does not match is dropped.
- **Decline** answers the sender with a refusal and leaves nothing behind. A prompt nobody answers
  within 2 minutes is declined.
- One incoming transfer runs at a time; a second sender meanwhile is told the receiver is busy.
- A transfer the sender cancels removes its prompt; files not yet complete are dropped.
- An offer is refused before the prompt when it lists more than 1000 files, or more than 4 GiB in
  all.

### Sending

A share to a selected device is recorded in that device’s conversation. If the device leaves
before dispatch, the share opens the conversation with a failed row and Retry for the same device.

- **From a LocalSend thread:** the composer's attachment buttons (camera, gallery, file) and the text
  field send to that thread's device, on the user's **Send**. The device must be nearby; otherwise
  the composer says it is not.
- **From the share sheet (Android):** sharing files or text from another app to `mux` opens the
  **Share to** chooser ([views.md](views.md#sharing-to-mux)). Its **Send with LocalSend** row opens
  **Send with LocalSend**. It lists the devices nearby, with **Scan again**; the user picks one, then
  confirms **Send <n> files to <alias>?**. Nothing is sent before that confirmation.
- `mux` never sends a file by itself: every transfer starts from one of those two actions.
- A sent file shows in the device's thread as the user's own file bubble. The transfer shows
  **Waiting for acceptance** while the other device decides. The bubble then shows **Delivered**
  once the receiver answers its upload with success, or **Failed** with the reason (declined, busy,
  not reachable, cancelled). A file the receiver accepted is not **Seen**: LocalSend can accept
  files without a person (Quick Save), and the sender cannot tell. The exception is a receiver that
  is `mux` (see [Acknowledgement](#acknowledgement)).
- A text message shows **Sent** once the device has held the offer carrying it for two seconds
  without refusing it. A PIN request, a busy answer or a certificate refusal comes at once. LocalSend
  shows the text in that offer, so a held offer is already on the other screen. It shows **Seen**
  when the receiver answers the offer, which LocalSend does only after a person taps **Close**,
  **Copy** or **Open** on the message. Declining it there leaves it **Sent**, because the text was
  shown. Text sent together with files is a file to the receiver: **Delivered** when uploaded,
  never **Seen** unless the receiver is `mux`.
- There is no other read state. LocalSend sends nothing back after a transfer ends.
- **PIN:** when the receiving device requires a PIN, its chat shows a masked field for that
  transfer. Submitting the PIN sends again with it. A wrong PIN clears the field and asks again.
  The PIN is kept only in memory. The send fails after the receiver's limit of wrong tries.
- The thread's header shows the transfer count. Tap it to see each queued or active send and
  **Cancel** it. Cancelling a queued send removes it before any offer is made. Cancelling an
  active transfer tells the receiver when an offer or upload is in progress.
- Sends queue in submission order and run one at a time. If the receiver explicitly rejects the
  offer as busy, the send stays pending and tries the same device again once per second for up to
  30 seconds. It fails as busy if the wait runs out. An upload error or an offer whose outcome is
  unknown is never retried automatically. Restarting the app marks any interrupted sends as
  failed. Check the chat before sending them again.

### Acknowledgement

| | Delivered | Seen |
|---|---|---|
| Text message (alone) | No: the offer is answered only after a person's tap, which is Seen | Yes: LocalSend answers a lone text message only after **Close**, **Copy** or **Open** on the receiver; quick save never applies to messages |
| Files, and text sent with files | Yes: the receiver answers each upload with 200 once it has the bytes | No: Quick Save accepts files without a person, and the answer does not say so |
| Files to a receiver that is `mux` | Yes, as above | Yes: `mux` accepts only on the user's tap and says so in a response header |

- `mux` as a receiver answers an accepted offer (200 or 204) with the HTTP header
  `X-Mux-Acknowledged: user`. `mux` accepts nothing without the user's tap, so the header states a
  person's acknowledgement. A sender that sees it marks every uploaded file of that send **Seen**.
  Stock LocalSend ignores unknown response headers, and nothing else changes on the wire, so
  interop with stock peers is unchanged. The header is a claim by the receiver, like its alias.
- The text-message rule rests on LocalSend's receive controller and receive page (app 1.17 and
  later): every quick-save and auto-accept path excludes message requests, and the answer is sent
  when the message page's buttons are used **[unverified: older versions and third-party
  implementations]**.

## Identity

- Turning LocalSend on the first time creates a self-signed RSA-2048 certificate, its key and a
  fingerprint: the SHA-256 of the certificate in DER form, as uppercase hex. They live only in the
  secret store ([data-model.md](data-model.md)) and are unrelated to every other account.
- The fingerprint stays the same for as long as the identity exists. Turning LocalSend off keeps it
  and the threads; removing the account deletes the threads and keeps the identity.
- The alias is the user's choice, 1 to 64 characters. It is sent in clear text in every
  announcement.

### Device verification

- In the device chat menu or the LocalSend identity on the contact profile, choose **Verify device**. An in-app verification sheet opens with progress while Mux opens a fresh
  HTTPS connection and shows a comparison with **Icons** and **Text**. **Icons** shows the same ordered 4 × 4 Material Icons as LocalSend
  1.19.0. It hashes the two full uppercase fingerprints sorted and joined without a separator
  as UTF-8 with SHA-256, then renders the first 128 bits as 16 digits of LocalSend's ordered
  260-icon alphabet. **Text** shows the combined value for comparison with stock LocalSend and
  labels the two individual fingerprints. If the device is offline, uses HTTP, or presents a
  different certificate, verification is unavailable. The comparison explains whether discovery
  has no current route, the advertised route is unreachable, encryption is off, the certificate
  changed or is outside its validity period, or the verification probe timed out or failed.
  **Try again** repeats the comparison against the current exact device route.
- On stock LocalSend 1.19.0, **Settings → About → Debugging → Security** shows that device's
  **Certificate SHA-256 (fingerprint)**. Alternatively, LocalSend's **Device Details → Verify →
  Text** for the Mux device shows both fingerprints concatenated in sorted order. Check both
  values in person or over a channel you already trust. Choose **Mark verified** after comparing.
  Mux rechecks the exact certificate over HTTPS and saves the authenticated alias. Use
  **Remove verification** in the chat to undo the mark.
- Verification belongs to the current LocalSend account and the exact peer certificate. The
  reviewed alias can be used as a contact candidate and in reviewable merge suggestions even
  when that device is offline. Unverified aliases are excluded from automatic matching and
  suggestions. Verification never links people or accepts files by itself. An offer claiming a
  verified fingerprint must present the matching client certificate; standard transfers from
  other stock LocalSend peers retain their usual acceptance flow. LocalSend 1.19.0 and the older HTTPS
  clients inspected configure their device certificate for outgoing requests.
- Historical verification requests remain in the chat as read-only entries. Use **Verify device**
  to start a fresh comparison.
- The device chat header opens the person's contact profile directly. Its LocalSend identity shows
  the device name, known type, fingerprint and verification state. The **This device is mine**
  switch is available after verification and moves the identity to or from **My profile**.

A refused connection before the offer reaches a device is a definite failure and can be retried.
The chat shows a short reachability message. Transport diagnostics stay in the log.

## Protocol

`mux` follows LocalSend protocol v2 (https://github.com/localsend/protocol, v2.2 at the time of
writing) and announces version "2.1". It is written from the protocol document; nothing is copied
from the LocalSend app.

- **Transport:** HTTPS on TCP port 53317 with the certificate above. When 53317 is taken, a free port
  is used and announced instead. Only the upload API is served (`register`, `info`, `prepare-upload`,
  `upload`, `cancel` under `/api/localsend/v2/`); the download API (a browser fetching files from
  `mux`) and the v1 routes are not.
- **Device identity on the wire:** as a client, `mux` presents its own certificate, so a receiver
  that checks client certificates sees `mux`'s real fingerprint. As a server it asks for a client
  certificate: when one is given, its fingerprint is the sender's identity and a `fingerprint` claim
  that differs from it is refused with 403. A sender without a certificate is identified by the
  fingerprint it claims **[unverified: which released LocalSend versions present a client
  certificate]**. When sending to a device whose fingerprint is known, `mux` checks that the
  server's certificate has that fingerprint and refuses to send otherwise.
- **Discovery (multicast):** UDP to `224.0.0.167:53317`. When LocalSend starts, Android resumes or its Wi-Fi link changes, and on every
  **Scan again**, `mux` sends its announcement (`alias`, `version`, `deviceModel`, `deviceType`
  "mobile" on Android and "desktop" on macOS, `fingerprint`, `port`, `protocol` "https",
  `download` false, `announce` true). On hearing another device's announcement with `announce`
  true, it answers with `POST /register` to that device and, if that fails, with a multicast reply
  (`announce` false). Its own announcements, recognised by the fingerprint, are ignored. At most 32
  answers run at a time, one per device: an announcement heard meanwhile gets no further answer.
- **Discovery (HTTP fallback):** after joining or returning to Wi-Fi, if no peer is confirmed over HTTP or HTTPS after the
  announcement within three seconds, scan that Wi-Fi IPv4 subnet. **Scan again** on the LocalSend
  account or share sheet also scans even if other devices are already visible. Scan at most the
  phone's own /24 (or the actual narrower prefix), 32 addresses at a time with a two-second
  per-address budget. Try HTTPS first and also discover peers with encryption turned off.
  The UI shows when the scan is running. Discovery never starts a transfer.
- Android supplies the Wi-Fi interface and IPv4 prefix from link properties, acquires its shared
  multicast lock while LocalSend runs, and rebinds multicast on link changes without restarting
  the transfer listener. Losing Wi-Fi clears nearby routes; durable chat history stays available.
- **Self-healing:** LocalSend recovers without an app restart while it runs. The checks are
  driven by events and cost no wake-ups while the app is in the background.
  - The transfer listener and the discovery socket are supervised. If either stops with an error,
    it is reopened, on the same listener port when possible. A changed port is announced at once.
  - A network change is an event, not a poll. Android reports it from its Wi-Fi callbacks, and the
    macOS Core follows the system's routing socket. The event rejoins multicast, clears nearby routes
    when the addresses changed, announces again, probes the listener, and republishes the state.
  - **On screen** (including the grace period), a check runs every 30 seconds. It probes the local
    port and reopens the listener after two failed probes. It retries a failed reopen with
    exponential backoff from 1 second to 1 minute. It asks Android for a missing Wi-Fi link. If no
    announcement was heard for 10 minutes, it rejoins the group and announces again.
  - **In the background** (Always mode), no timer runs. The same checks run on a network event,
    when the app returns to the screen, and on the app's existing wake-ups at most every 15 minutes
    of wall-clock time, including time the phone spent asleep.
    A failed reopen is retried at the next of those.
  - **Off**, nothing runs: no timer, no socket and no watcher.
  - Core keeps the last Android Wi-Fi link and applies it to every LocalSend start. Its state says
    whether discovery has a link. Android applies every state it receives, even a repeated one. When
    the app returns to the screen, Android reads LocalSend's state from Core, resends the link, and
    holds the multicast lock again.
  - Each failure, retry, recovery and network change is logged under the `localsend` network.
    Logs never include addresses, aliases or fingerprints.
- A device stays nearby for five minutes after it was last heard. At most 500 devices are kept, those
  heard most recently, and a claimed fingerprint never displaces one proven by its certificate. Discovery diagnostics expose
  only the interface, announcement ages, nearby peer count, and whether a scan is in progress.
- **Receiving:** `prepare-upload` holds the request open while the prompt waits. Accepting answers
  with a session ID and a token per file; a text-only offer (every file `text/plain` with its text in
  `preview`) is stored as text and answered with 204, as LocalSend senders expect for messages
  **[unverified: that every sender treats 204 as delivered]**. Both answers carry
  `X-Mux-Acknowledged: user`. `upload` checks the session, the
  token and the sender's address, stores the body (at most the declared size) and verifies the
  SHA-256 when given (422 on a mismatch). `cancel` ends the session. An upload still running when its
  session ends is stopped at once and answered with 500. A text that could not be stored is also
  answered with 500, never as received.
- **Sending:** `prepare-upload` with `mux`'s own device info and the files' metadata (ID, name,
  size, type, SHA-256), then one `upload` per accepted file, in turn. 401 means a PIN is needed or
  was wrong, 403 declined, 409 busy, 429 too many PIN tries, 204 nothing to upload. Text from
  the composer goes as one `text/plain` file with the text in `preview`. Text in an offer the device has
  held for two seconds after the body was written is **Sent**. A 204 to a lone text message is **Seen**; text that rode with
  files and was not uploaded is **Delivered** by its preview. Each `upload` answered with 200 is
  **Delivered**. With `X-Mux-Acknowledged: user` on the `prepare-upload` answer, every item the
  receiver took is **Seen** when the send ends.
- **Android:** receiving multicast needs a `WifiManager.MulticastLock`; the app holds it only while
  LocalSend runs. The lock is one the app shares with the other local-network sources (KDE Connect):
  each holds it under its own name, and it is released only when none of them runs. LocalSend needs `INTERNET`, `ACCESS_WIFI_STATE` and `CHANGE_WIFI_MULTICAST_STATE`,
  all granted at install, so turning it on asks for nothing.
- **macOS (later):** the same Go code; the first listen triggers the system's Local Network privacy
  prompt.

## Privacy

The setup step and the account's settings state these before LocalSend is turned on:

- While LocalSend runs, every device on the same Wi-Fi can see the alias, the device type and the
  fingerprint, and can offer files. Use a Wi-Fi you trust, or the "Only while the app is open" mode.
- The fingerprint is stable, so a device that saw `mux` once recognises it again.
- Transfers are encrypted (HTTPS), but who sends to whom, when and how much is visible on the
  network.

## Not built

- `mux`'s own receive PIN, auto-accept and a "Visible for 10 minutes" timer.
- The download API (sharing a link a browser opens) and LocalSend protocol v1.
- Choosing a subset of an offer's files; an offer is accepted or declined whole.
- The macOS app's LocalSend.

## Tests

- Self-healing tests replace the listener, the discovery socket, the network events and the
  timers. They check that a failed listener or socket is reopened, a network event rejoins and
  announces again, the 30-second check runs only on screen, the background polls nothing, a stopped
  peer leaves no timer, and a new start reuses the last Android link.
- Go tests run two in-process peers over loopback: discovery through an in-memory multicast bus
  and through the HTTP fallback, the register answer, an offer accepted and declined, a text
  message, a PIN required and given, a busy receiver, a checksum mismatch, a cancel, a fingerprint
  claim that does not match the client certificate, and a server whose certificate does not match
  the fingerprint the sender expects.
- A core test sends from a peer to the core and back: the prompt event, Accept, the file in the
  device's thread with its blob, and a file sent from the composer to the peer. A busy receiver
  test queues text behind an active session, including cancellation without sending.
- Verification tests cover the capability check, certificate and signature binding, exact chat
  and profile scope, expiration, and replay after deleting a card.
- Shared UI tests check LocalSend's branding, the state and offer events, the prompt's text and the
  share-sheet confirmation.
- Interoperability with the official LocalSend app is checked by hand on a real network, as below.

## Checking against the official app

On one Wi-Fi, with the official LocalSend app on a second device (any platform):

1. Turn LocalSend on in `mux` (Accounts → Add a network → LocalSend). The account's settings say
   "Visible to nearby devices as <alias>".
2. In the official app's Send tab, `mux`'s alias appears under nearby devices. If it does not, tap
   the official app's refresh, then **Refresh** in `mux`'s share sheet.
3. Send a photo and a document from the official app. `mux` asks **Accept files from <alias>?**
   with both files; Accept, and both land in the device's thread. Send again and Decline: the
   official app reports the refusal and nothing is added.
4. Send a text message from the official app; it lands as a text bubble.
5. From another app's share sheet on the phone, share a photo to `mux`, pick the official app's
   device and confirm; the official app asks to accept. Turn on its "Require PIN" setting and send
   again: `mux` asks for the PIN.
6. Send from the LocalSend thread's composer: a file and a line of text.

An announcement with a new alias updates the nearby entry and any existing device chat and automatic contact name under the same fingerprint. For a verified device, only an alias received through its authenticated HTTPS endpoint can update the chat or contact. An alias update preserves the reviewed verification alias and never edits a custom contact name.
