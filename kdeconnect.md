# KDE Connect (local network)

`mux` is a native device on the [KDE Connect](https://kdeconnect.kde.org) local network protocol.
Computers on the same Wi-Fi that run KDE Connect (Linux, Windows, macOS) or GSConnect and Valent
(GNOME) pair with `mux` and exchange files, links, text, pings and the computer's notifications,
with no account, cloud or server. The user asked for it, so it is **P1**, built beside the MVP (see
[roadmap.md](roadmap.md#pulled-forward)). Android comes first; macOS later.

KDE Connect is **opt-in and off by default**. Nothing listens on the network until the user turns it
on in Accounts.

## A device of its own, beside the official app

The official KDE Connect app for Android may be installed on the same phone. `mux` is a separate
KDE Connect device with its own device ID and certificate, never a client of that app:

- The official app exposes no interface another app could drive (no exported service or content
  provider for its links, shares or pairings), so `mux` cannot use its pairings.
- Two devices on one phone do not conflict on the protocol: each has its own ID, certificate and
  TCP port. The computer lists both (for example "Phone" and "mux"), and each is paired on its
  own. The user may pair either, or both.
- The two share the phone's ports. Both bind the discovery port, UDP 1716, with address reuse, as
  the official app does, so both hear the computers' announcements **[unverified]** (Linux delivers
  broadcasts to every socket bound with `SO_REUSEADDR`; checked on the test phone before relying on
  it). Each takes the first free TCP port from 1716 to 1764, so the second app to start gets 1717.
- If UDP 1716 cannot be bound, `mux` still announces itself: computers that hear it connect to its
  TCP port, so discovery works in one direction and pairing still works.
- A computer limits connections from one IP address to one each 500 ms. With both apps on, one
  announcement may be dropped; the next one connects.
- The official app is not needed and not touched. `mux` never reads its data or its pairings.

So the decision: `mux` is its own KDE Connect device. The setup step says that a phone running the
official app shows up twice on the computer, and that pairing both is fine.

## What the user sees

- **Accounts** lists KDE Connect like any other network. While it has no account it is a row under
  **Add a network**; its **Add account** opens a setup step that explains what is shared and the
  privacy notes below, asks for the device name (default "mux") and the mode, and ends with
  **Add**, which turns KDE Connect on.
- KDE Connect has at most one account (network `kdeconnect`), named after the device name. Its card
  has no **Add account** once it exists.
- The account's settings page holds KDE Connect's own settings: the on/off switch, the mode, the
  device name, the device list, **Add by IP address**, the device ID and **Forget identity**.
- **Modes**, as for Bitchat:
  - **Only while the app is open** (the default): `mux` listens while it is on screen, and for the
    grace period after it leaves the screen (3 minutes by default; see [battery.md](battery.md#nearby-features-after-leaving-the-app)).
  - **Always**: `mux` listens in the foreground service.
- **Devices** are the computers in reach and the paired ones:
  - a paired device shows "Connected" or "Not connected", with **Ping** and **Unpair**;
  - an unpaired device in reach shows **Pair**;
  - a device that asked to pair shows that its request is in the conversation.
- **Pairing** always shows the verification key, eight hex characters, which the computer shows
  too:
  - an incoming request appears as a message in the device’s KDE Connect conversation. Compare
    the key on both devices before choosing **Accept** or **Decline** in that message. The ordinary
    chat notification opens the conversation, and Mux does not open a dialog over the current
    screen. Stock KDE Connect presents its own prompts for requests addressed to its own device;
  - a message can be answered once and only against its original live request and verified
    connection in an eligible profile. The request expires after 30 seconds, if the original
    connection is lost, or when the connector restarts. The accepted, declined or expired message
    remains readable. An older message cannot act on a later request from the same device;
  - when the user taps **Pair** for a discovered device, "Waiting for <device>…" shows the key
    until the computer accepts, rejects or 30 seconds pass.
- **Unpair** tells the computer and forgets its certificate. The device's conversation stays until
  the account is removed. A computer that unpairs is forgotten the same way.
- **Each device request and subsequent paired traffic share one conversation**, named for the
  device. The initial request does not change identities or existing trusted display names.
  After pairing, the DM has an identity on network `kdeconnect` keyed by the device ID, with the
  SHA-256 of the verified device certificate. A replacement certificate gets a separate identity
  while the conversation keeps its history. Saved pairings establish the device contact even
  while the peer is offline.
- The chat header opens the person's contact profile directly. Its KDE Connect identity shows the
  device name, type, fingerprint, pairing state and **Unpair** while paired.
  **This device is mine** moves the exact paired identity to **My profile** when switched on.
  Switching it off restores the ordinary contact grouping.
  - Shared text and links from the computer are messages.
  - Shared files are file bubbles (photos, videos and audio as their kind), stored in the blob
    store like any received media.
  - A ping is a message "Ping" (or the ping's own text).
  - The computer's notifications, when its **Send notifications** plugin is on, are notices
    "<app>: <title>" and the body. A notification the computer marks silent does not notify on the
    phone.
- **Sending** in a device's conversation:
  - typed text goes as shared text; the computer copies it to its clipboard and shows it, with
    **Open Link** when it ends with a link. `mux` never sends it as a URL share, which would open
    the browser on the computer without a tap there;
  - an attached file goes as a file share, one at a time;
  - **Ping** on the device's row sends a ping and records it in the device's conversation.
- Text, file shares and pings are recorded before dispatch. If the device is offline, the row
  shows **Failed** with the reason and **Retry**. Retry uses the same paired device and pinned
  certificate. An unconfirmed delivery remains visible without an automatic resend.
- Ping permits one send attempt per paired device certificate every 10 seconds and six attempts
  per Mux installation in any rolling minute. The limit applies to every Ping action and Retry.
  A throttled attempt fails immediately with the time to wait. Mux never queues a Ping for the
  end of the wait. The short local limit survives restarts. Text and file sharing continue.
- Text and pings show **Sent** once the packet is written to the device's link. KDE Connect
  acknowledges no packet, so they never show **Delivered**.
- A file shows **Delivered** when the device has fetched the whole payload and closed the payload
  connection. Until then it shows **Sending**. A file whose bytes were all written but whose
  connection did not close cleanly within 30 seconds shows **Sent**.
- Device conversations have no read receipts, typing, reactions, edits or replies. The share plugin
  sends nothing back when the computer shows or saves a share, so nothing proves it was seen.
- Messages notify through a "KDE Connect messages" channel, like other networks.

## Identity

- Turning KDE Connect on the first time creates a device ID (32 lowercase hex characters) and a
  self-signed certificate: an ECDSA P-256 key, subject `CN=<device ID>, O=KDE, OU=KDE Connect`, a
  random 159-bit serial, valid from one year ago to ten years ahead, signed with SHA-512. Both live
  only in the secret store ([data-model.md](data-model.md)).
- The device name is the user's choice, at most 32 characters, without the characters KDE Connect
  strips (`"',;:.!?()[]<>`). It is sent in clear text in every announcement.
- The device type is `phone` on Android and `desktop` on macOS.
- Turning KDE Connect off keeps the identity, the pairings and the conversations. Removing the
  account deletes the conversations and turns it off; the identity and pairings go only with
  **Forget identity**, which also unpairs every device that is connected at that moment.

## Protocol

`mux` follows KDE Connect's protocol version 8 as implemented by kdeconnect-kde and
kdeconnect-android (pinned in `out/deps.lock` as the reference). It is written from the
protocol; no code is copied from those GPL projects.

- **Packets** are JSON objects, one per line (`\n`), with `id` (milliseconds), `type` and `body`,
  plus `payloadSize` and `payloadTransferInfo` when a file follows.
- **Announcement:** a `kdeconnect.identity` packet with the device ID, name, type, protocol version
  8, the TCP port and the capabilities, sent by UDP to `255.255.255.255:1716` and to each address
  the user added. It is sent at start, when the app comes on screen and when the network changes.
  While the app is on screen (including the grace period) it is also sent every 5 minutes. In the
  background no announcement timer runs: the device also announces on the app's existing wake-ups,
  at most every 15 minutes of wall-clock time, so the phone sleeps between them. It still answers
  computers' own announcements, so they find it at any time. Announcements from loopback, from `mux` itself, below version 8, with a TCP port outside
  1716–1764 or an invalid device ID (`^[a-zA-Z0-9_-]{32,38}$`) are ignored. One announcement per
  IP address is handled each 500 ms.
- **Connection:** the device that heard an announcement connects by TCP, sends a plain connection
  packet (its ID, name and version, and the target device ID and version) and then acts as the TLS
  **server**; the device that accepted the TCP connection is the TLS **client**. Each side requests
  the other's certificate. After the handshake each sends its full identity packet within one
  second; the device ID and version must match the plain packet, and the certificate's common name
  must be the device ID. A plain packet over 8 KiB, a target ID that is not `mux`'s, or a version
  below 8 closes the connection.
- **Trust:** a paired device's certificate is pinned; a connection presenting another certificate
  is closed. An unpaired device's certificate is accepted only to pair. At most 16 unpaired
  connections are kept.
- **Pairing:** `kdeconnect.pair` with `{"pair": true, "timestamp": <seconds>}` asks, `{"pair":
  true}` accepts and `{"pair": false}` rejects, cancels or unpairs. A request whose timestamp is
  more than 30 minutes off the phone's clock is refused ("Device clocks are out of sync"). A request
  times out after 30 seconds and sends `{"pair": false}`.
- **Verification key:** the SHA-256 of the two certificates' public keys (DER
  SubjectPublicKeyInfo), the larger first in unsigned byte order, then the request's timestamp in
  decimal; its first 8 hex digits, upper case.
- **Capabilities:** in `kdeconnect.share.request`, `kdeconnect.share.request.update`,
  `kdeconnect.ping` and `kdeconnect.notification`; out `kdeconnect.share.request` and
  `kdeconnect.ping`. Packets of other types, and every packet but pairing from an unpaired device,
  are ignored. `mux` sends a packet only when the device lists its type as incoming.
- **Files:** the sender listens on the first free TCP port from 1739 to 1764 and names it in
  `payloadTransferInfo.port`; the receiver connects to it and is the TLS client, with the same
  certificate checks. The sender stops waiting after 30 seconds. `mux` accepts files up to
  512 MiB; a larger one is refused, with a notice in the conversation, as is one that does not
  arrive whole or cannot be saved. A notification's icon is not fetched.
- **Self-healing:** KDE Connect recovers without an app restart while it runs. The checks are
  driven by events and cost no wake-ups while the app is in the background.
  - The TCP listener and the UDP discovery socket are supervised. If either stops with an error,
    it is reopened, on the same port when possible, and the device announces again.
  - A network change is an event, not a poll: Android's Wi-Fi callbacks, or the system's routing
    socket on macOS. It makes the device announce again, probe its listener and rebind a missing
    discovery socket.
  - **On screen** (including the grace period), a check runs every 30 seconds. It probes the
    listener and reopens it after two failed probes. It retries a failed reopen with exponential
    backoff from 1 second to 1 minute. It retries binding UDP 1716 if another app held it.
  - **In the background** (Always mode), no timer runs. The same checks run on a network event,
    when the app returns to the screen, and on the app's existing wake-ups at most every 15 minutes
    of wall-clock time, including time the phone spent asleep.
  - **Off**, nothing runs.
  - Each failure, retry, recovery and network change is logged under the `kdeconnect` network.
- **Liveness:** TCP keepalive (30 seconds idle, 10 between probes), so a device that leaves the
  network shows "Not connected" within about a minute.

## Android

- The core holds the sockets, in the foreground service, as for every network.
- While KDE Connect runs the app holds a Wi-Fi multicast lock (`CHANGE_WIFI_MULTICAST_STATE`, a
  normal permission asked at install), because some phones' Wi-Fi drivers drop broadcasts while
  the screen is off **[unverified]**. The lock is released when KDE Connect stops, in Only while
  open mode when the grace period after the app leaves the screen ends, and when the user turns it off.
- No runtime permission is asked. Newer Android versions may put local network access behind a
  runtime permission **[unverified]**; if the test phone shows that, the setup step asks for it on
  **Add**, before anything listens.
- A network change (Wi-Fi joined, or its addresses changed) makes the core announce again.
- Every KDE Connect state the app receives is applied, even if it repeats the previous state, so
  the multicast lock is acquired again if it was lost.

## Privacy

The setup step and the account's settings state these before KDE Connect is turned on:

- Every device on the same network sees the device name and a stable device ID in clear text, and
  that the phone runs KDE Connect.
- Paired computers can send files and text to the phone at any time, and the phone shows them;
  traffic between paired devices is encrypted with TLS.
- Pair only computers you own: check that the verification key matches on both screens.

## Phase 2 (not built)

- Clipboard sync, which KDE Connect sends on every copy, and the notification icons.
- mDNS discovery (`_kdeconnect._udp`), which newer KDE Connect versions use beside broadcast.
- Notification actions and replies, dismissing a computer's notifications, and sending the phone's
  own notifications to the computer.
- Battery, media control, remote input, run commands, SFTP and find-my-phone. SMS and telephony are
  never built: `mux` already has the phone's messages and calls.
- The macOS device in the core (desktop type), with the Mac's network permission.

## Tests

- Go unit tests check the verification key against values computed by hand, the certificate's
  subject and validity, packet framing and the announcement checks.
- Two in-process `mux` devices over loopback check discovery, the TLS roles, the identity
  exchange, pairing with matching keys, rejection and timeout, unpairing, a pinned certificate
  that changed, text, ping, a file in both directions and a desktop notification.
- Self-healing tests replace the listeners, the network events and the timers. They check that a
  failed listener is reopened, a network event makes the device announce again, the 30-second check
  runs only on screen, and a stopped device leaves no timer. The 5-minute announcement timer exists
  only on screen; a background wake-up announces at most once per 15 wall-clock minutes.
- Shared Kotlin tests check device actions and the inline request’s pending and expired states.

A paired device's announced name follows its existing nearby entry, chat title and automatic contact name once its paired certificate is authenticated. Pairing, the device ID, conversation history and custom contact names are preserved.
