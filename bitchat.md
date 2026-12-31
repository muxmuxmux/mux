# Bitchat (nearby mesh)

`mux` is a native peer on the [Bitchat](https://github.com/permissionlesstech/bitchat) Bluetooth
Low Energy mesh. Phones nearby that run Bitchat (iOS or Android) or `mux` exchange public and
private messages without internet, accounts or servers. The user asked for it, so it is **P1**,
built beside the MVP (see [roadmap.md](roadmap.md#pulled-forward)).

Bitchat is **opt-in and off by default**. Nothing touches the radio until the user turns it on in
Accounts.

## What the user sees

- **Accounts** lists Bitchat like any other network. While it has no account it is a row under
  **Add a network**; its **Add account** opens a setup step that explains the privacy and battery
  costs below, then asks for a nickname and the mode, and ends with **Add**.
- **Add** asks for the Bluetooth permissions (see [Permissions](#permissions)) and turns Bitchat on
  with that nickname and mode. If the user declines, Bitchat stays off and no account is added.
- Bitchat has at most one account. Once it exists its card has no **Add account**.
- The Bitchat account's settings page holds Bitchat's own settings: the on/off switch, the mode, the
  nickname, how many peers are in range, the peer ID and **Forget identity**, with the same privacy
  and battery notes. They can be changed there at any time.
- **Modes:**
  - **Only while the app is open** (the default): the radio runs while `mux` is on screen, and for
    the grace period after it leaves the screen (3 minutes by default; see [battery.md](battery.md#nearby-features-after-leaving-the-app)).
  - **Always**: the radio runs in the foreground service, with duty-cycled scanning.
- Once on, Bitchat is one account (network `bitchat`) named after the user's nickname.
- **Public mesh chat** is one group conversation, "Bitchat nearby", holding every public message
  heard on the mesh. Sending there broadcasts to everyone in range.
- **Private messages** are DMs, one per peer, titled with the peer's nickname. Each peer is an
  identity on network `bitchat`, so it joins a person like any other identity.
- A peer's nickname is a claim, not a verified name. Its fingerprint (the SHA-256 of its Noise
  static key) is what identifies it.
- A **Nearby** indicator shows how many peers are in range: on the Bitchat account and in the header
  of every Bitchat conversation.
- Messages notify through a "Bitchat messages" channel, like other networks.
- Sent private messages show sent, delivered and read, from Bitchat's delivery and read receipts.
  Opening a DM sends read receipts unless Incognito suppresses them. A delivered post can
  release earlier receipts in that DM.

## Select multiple

An existing private Bitchat chat can be selected alongside the same person’s other routes. This
route accepts one plain-text message of up to 255 UTF-8 bytes. If a draft exceeds that limit, Mux
asks the user to shorten it or deselect Bitchat before queuing anything. The regular Bitchat chat
can split longer text into multiple messages. Select multiple uses the exact account and peer
saved during review, with one durable message ID across radio retries and restart. Before each
attempt, it checks that the selected route is still part of the same person and active scope.
Only Bitchat’s own receipts confirm delivery.

## Identity

- Turning Bitchat on the first time creates a new local identity: a Curve25519 static key for
  Noise and an Ed25519 signing key. Both live only in the secret store
  ([data-model.md](data-model.md)). The identity is unrelated to every other account.
- The peer ID is the first 8 bytes of the SHA-256 of the Noise static public key. It is stable for
  as long as the identity exists.
- The nickname is the user's choice, at most 32 characters. It is sent in clear text in every
  announcement.
- Turning Bitchat off keeps the identity and the conversations. Removing the account deletes the
  conversations; the identity keys go only when the user chooses "Forget identity" in the account's settings.

## Protocol

`mux` follows the Bitchat protocol whitepaper v2.0 and is written from the whitepaper and the
public-domain (Unlicense) iOS code. Nothing is copied from the GPL-3.0 Android app; its published
test vectors are only used as data.

- **Transport:** GATT service `F47B5E2D-4A9E-4C5A-9B3F-8E1D2C3A4B5C`, one characteristic
  `A1B2C3D4-E5F6-4A5B-8C9D-0E1F2A3B4C5D` with read, write, write without response and notify.
  Every device is a GATT server (peripheral) and a client (central) at once. One write or
  notification carries one whole frame.
- **Packets:** the v1 header (14 bytes) and the v2 header (16 bytes, 32-bit length and an optional
  source route), big-endian, with the sender ID, an optional recipient ID, the payload and an
  optional Ed25519 signature. The flags are has-recipient, has-signature, is-compressed, has-route
  and is-RSR.
- **Signatures** cover a re-encoding with TTL 0, no signature, the RSR flag clear, padded. Public
  messages, announcements and leaves are signed. Once a peer's signing key is known from its
  announcement, a public message in its name with no signature, or a wrong one, is dropped. A
  message from a peer whose key is not known yet is shown.
- **Padding:** only Noise handshake and Noise encrypted packets are padded on air, PKCS#7-style,
  toward 256, 512, 1024 or 2048 bytes.
- **Compression:** raw DEFLATE. A receiver rejects a payload over its type's cap, and a declared
  original size over 1032 times the compressed size, before inflating.
- **Relay:** packets start with TTL 7. Every node relays what is not addressed only to itself, with
  TTL − 1, after a random 10–220 ms jitter (directed packets and fragments use a shorter one), to
  every link except the one it came on. A node with 6 or more links caps broadcast TTL at 5. An LRU
  of 1000 packet keys, kept 5 minutes, drops duplicates and cancels a scheduled relay when a
  duplicate arrives first.
- **Fragments:** a frame larger than the link allows is split into fragments of about 469 bytes,
  each with an 8-byte fragment ID, index, total and the original type. Each node reassembles them
  (at most 128 assemblies, 30 seconds each, 1 MiB), and fragments relay on their own.
- **Presence:** a signed announcement carries the nickname, the Noise and signing public keys and
  the direct neighbours. `mux` announces when a link comes up and every 15–30 seconds while it has
  links, and sends a signed leave when Bitchat is turned off. A peer stays in range for 60 seconds
  after its last announcement. An announcement whose sender ID is not derived from its Noise key,
  or whose signature fails, is ignored; a signing key, once seen for a fingerprint, is pinned. At
  most 1000 peers are remembered: past that, the one heard longest ago without a link or waiting
  messages is forgotten, and is a new peer if it returns.
- **Private sessions:** `Noise_XX_25519_ChaChaPoly_SHA256` with an empty prologue, started when
  the first private payload needs one. Transport messages carry a 4-byte big-endian nonce before
  the ciphertext, checked against a 1024-message replay window. When both sides start at once, the
  peer with the smaller ID stays the initiator. A session whose remote static key does not match
  the sender's peer ID is dropped. Sessions live only in memory, so a peer in range that writes on
  a session this device no longer has, as after a restart, is answered with a new handshake. A
  handshake that gets no answer while something still waits for that peer in range is tried again
  after 15 seconds, then at doubling intervals up to 10 minutes.
- **Private payloads:** a type byte, then: a private message (TLVs for the message ID and up to
  255 bytes of UTF-8 text), a delivery receipt or a read receipt (the message ID). Longer text is
  sent as several messages.
- **Outbox:** a private message to a peer without a session waits in the outbox (100 per peer,
  24 hours) and is re-sent when the peer is heard again, until a delivery or read receipt arrives.
  A message counts as sent, and uses up an attempt, only while the radio has a link. A receiver
  acknowledges a message only once it has stored it.
  After eight attempts or 24 hours with no receipt, it is marked **Unconfirmed**. The outbox survives
  a restart. A message submitted while this device's Bitchat account is off stays in its chat as a
  definite failure and can be retried on that same account and destination once it is back on.

## Permissions

On Android 12 and later, turning Bitchat on asks for `BLUETOOTH_SCAN` (declared
`neverForLocation`), `BLUETOOTH_ADVERTISE` and `BLUETOOTH_CONNECT`. On Android 10 and 11 it asks
for fine location, which those versions need to scan. No permission is asked before the switch is
turned on.

The foreground service adds the `connectedDevice` type, with its permission, only while Bitchat is
on in Always mode and the Bluetooth permissions are granted.

## Battery

- Bitchat is off by default, and the default mode runs the radio only while the app is open.
- Scanning is continuous only while the app is on screen. Otherwise, in Always mode and in the
  grace period after leaving the app, it is duty-cycled: 5 seconds on, 10 seconds off. Advertising
  uses the low-power mode whenever the app is not on screen.
  If Android cannot start a scan, Mux replaces the normal scan timer with one retry after a
  minute. Retuning an active radio keeps that retry. Turning off Bitchat, Bluetooth, or the
  nearby grace cancels it. Only callbacks from the current scan affect discovery.
- At most 6 links are kept; a peer's frames are only processed, never logged.
- The 10-second housekeeping of the mesh runs only while there is a link, a peer in range or an
  unfinished handshake or fragment. Otherwise a timer exists only while messages wait: it
  fires every 15 minutes, and when one of them reaches its 24-hour limit.
- The battery cost of Always mode is measured on the test phone before it is recommended.

## Privacy

The setup step and the account's settings state these before Bitchat is turned on:

- The fixed service UUID makes a Bitchat user detectable by anyone nearby with a Bluetooth scanner.
- The peer ID is stable and announcements carry the nickname and public keys in clear text, so a
  listener can recognise the device across places and times.
- Public mesh chat is readable by everyone in range and relayed by strangers.
- Private messages are end-to-end encrypted, but who talks to whom, when and how much is visible to
  relays.

## Phase 2 (not built)

- Couriers (store-and-forward carriers). Their sealed envelopes use Noise X, which has **no forward
  secrecy**: a compromised recipient key exposes undelivered mail. `mux` relays courier packets
  but neither deposits nor carries them.
- The Nostr fallback for mutual favourites, which needs Bitchat's own envelope format.
- Gossip sync of public history, source routing, favourites, verification by QR code.
- Files, images and voice, Wi-Fi Aware, and location (geohash) channels.
- The macOS peer over CoreBluetooth in the Swift helper.

## Tests

- Go unit tests check the codec against the published golden vectors: the courier envelope, its
  recipient tag, the signing pre-image and an Ed25519 signature over it.
- An in-memory mesh of `mux` nodes, with no Bluetooth, checks the Noise handshake, a private message
  with its receipts, relay through a third node, and deduplication.

A signed announcement with a changed nickname updates the nearby entry, existing DM title and automatic contact name under the same peer ID. Custom contact names and prior messages are preserved.
