# Location sharing

People share where they are in two ways: a **location** (one point, sent once) and a **live
location** (a point that keeps moving for a chosen time, then stops). `most` shows both in chats,
shows live positions on the Map, and sends a live location only on a network whose connector can
really keep one moving. Everywhere else it offers a one-time **Send current location**.

Static locations, the map picker and the OpenStreetMap tiles are described in
[chat-networks.md](chat-networks.md#sending-media) and [views.md](views.md#attachments-and-emoji).
This document adds live locations.

## What each connector does

Read from the pinned connector source (`deliverable/deps.lock`, release set v0.2611.0). "Start" is
the first message of a live location; "updates" are the later positions; "stop" is its end.

| Network | Live location received | Live location sent | Static location sent |
|---|---|---|---|
| WhatsApp | Start only: `convertLiveLocationMessage` bridges an `m.location` with the first point and the note "Live updates are only visible in the WhatsApp app." Without a point it is a notice ("Started sharing live location"). Updates are not bridged **[unverified]**: they appear to arrive on a broadcast JID other than `status@broadcast`, which the connector refuses (`ErrBroadcastList`). No end time is in the message. | No: `HandleMatrixMessage` turns `m.location` into a plain `LocationMessage`; how WhatsApp delivers updates is not verified, so most does not send them | Yes (`LocationMessage`) |
| Telegram | Start and updates through most: the connector bridges the start as `m.location` with `org.matrix.msc3488.location` description "Live Location (see your Telegram client for live updates)". Telegram moves it by editing the message, but the connector drops those edits (its content hash covers the text and file IDs, and a point has neither). most reads the same updates from the login's own gotd client (below), with the period and the stop. | Yes, through most: `messages.sendMedia` with `inputMediaGeoLive` and a period, `messages.editMessage` for each update and with `stopped` to stop. The connector itself sends only `inputMediaGeoPoint` | Yes (`inputMediaGeoPoint`) |
| Messenger, Instagram | Start only, and only as text: a live location is an XMA card of type `xma_live_location_sharing` without a link, bridged as a notice with its title and subtitle (the connector's own TODO). In end-to-end encrypted chats the start is an `m.location` with "Live location sharing started". The `LSUpsertLiveLocationSharer` table rows that carry the moving point are not bridged | No | No: `LocationMessage` is commented out of the connector's room features |
| Signal | None: Signal has no live location | No | As text: the connector sends `m.location` as a message with a map link (`location_format`) |
| Google Messages | None: a location arrives as the text of the RCS message (`LocationContent`) | No | No |
| Discord | None | No | No (`ErrLocationMessagesNotAllowed`) |
| Slack | None | No | No (rejected) |
| LinkedIn | None | No | No (dropped) |
| LINE | None found in the connector **[unverified]** | No | Partial (room features) |
| X, Reddit, Google Chat, IRC, Bonjour | None | No | No |
| Matrix | Not yet: MSC3489 live locations are a `m.beacon_info` state event and `m.beacon` events; mautrix-go v0.33.0 has no type for them, and most's Matrix connector bridges only timeline messages. Static `m.location` is received | No | Yes (`m.location`) |
| XMPP | Not yet: XEP-0080 (User Location) is published over PEP, which most's XMPP client does not subscribe to | No | No |

So most receives moving live locations from **Telegram**, shows **WhatsApp**'s and Messenger's
starts as a live location card that says where to follow it, and sends live locations on
**Telegram** only.

## Receiving

### In the chat

A live location shows as a **live card** in place of the location bubble: the small map with the
pin, and one status line under it.

- **Live**, while it is active: "Live · updated 2 min ago · until 14:30". The map recentres and the
  line changes in place as updates arrive, with no new message and no "edited" mark. "until" is
  left out where the network does not say when it ends.
- **Ended**, after the end time, after the sender stops, or when no update has come for the
  network's longest period: "Live location ended · last seen 14:32", with the last known point.
- **Only in the app**, where the connector bridges only the start (WhatsApp, Messenger): "Live ·
  follow it in WhatsApp", with the first point. After 8 hours, the longest live location these
  networks offer, it reads "Live location · shared 09:12".
- Tapping the card opens the point in the phone's maps app, as a location does.

### On the Map

While a live location that most follows is active, the Map ([graph.md](graph.md#map)) shows the
person's picture at its newest point with a pulsing **live ring** (a still ring with reduced
motion). Tapping it opens the person's profile.

- Only live locations from others show, one per person, the newest.
- They follow the profile in use: only live locations from the profile's conversations appear.
- The Map reads them every 30 seconds while it is on screen, and never off screen.
- After a live location ends the person is not drawn from it any more; the last known point stays
  in the chat card only.
- A shared picture of the Map ([graph.md](graph.md#map)) never shows the live rings.
- The Map needs Graph on; live cards in chats do not.

### Telegram updates

The connector's update handler sees every edit but ignores those that change only the point. most
places its own handler in front of it on the login's gotd client, as it reads the gotd client for
the keepalive ([chat-networks.md](chat-networks.md#telegram-keepalive)): every update still goes to
the connector unchanged, and most reads only the messages whose media is a live location
(`messageMediaGeoLive`). From each it stores the point, the time of the edit and the end (the
message's date plus its period, or the `stopped` mark) as a quiet change of the bridged message.
Nothing is fetched for it: no request goes to Telegram beyond what the connector already receives.

Only the newest position of each live location is kept; earlier points are replaced, not stored.

## Sending

Sending is offered only where a network's capability says so (`live_location_send`, see
[networks.md](networks.md#capabilities)); today that is Telegram. Every other chat that takes
locations offers **Send current location**.

- The composer's attachment actions add **Share live location**. It opens a sheet with **15
  minutes**, **1 hour** and **8 hours**, the chat's name, and **Share**. Nothing is sent before
  Share.
- Share asks for the location permission if it is missing, reads the current point and sends the
  live location. A notification stays while it runs: "Sharing live location with Alice", with
  **Stop**. The chat shows its own live card with **Stop sharing**.
- Updates follow [battery.md](battery.md#live-location): the phone's fused location at balanced
  power, sent only after moving at least 25 m and at most once every 30 seconds, and at least
  every 5 minutes as a heartbeat while still.
- It stops at the end time, on **Stop** in the notification or the chat, or when the user signs out
  of the account. Telegram also ends it at the period it was started with, so a phone that dies
  never leaves it running.
- **Send current location** (where live is not offered) reads the point once and shows it on the
  map with **Send**, the same as the Location picker's Current location.

### Android permissions

- `ACCESS_FINE_LOCATION` and `ACCESS_COARSE_LOCATION`, already declared for the Location picker,
  asked for at the first Share.
- `FOREGROUND_SERVICE_LOCATION`, and a foreground service of type `location` that holds the share.
  Android 14 and later require that type for location in a foreground service. The service is
  started from the Share tap while the app is on screen, so the while-in-use permission suffices.
  most never asks for `ACCESS_BACKGROUND_LOCATION`.

## Privacy and safety

- A live location is sent only after the user's Share tap, each time, and never restarts by
  itself: not after a reboot, an app update or a crash. Tests use fake connectors and fake
  positions only ([safety.md](safety.md)).
- Nothing about a location is logged: no coordinates, places, names or chats. The log counts only
  how many live locations started, updated and stopped.
- Received points are stored like the message they belong to and leave the device only as map tile
  requests for what is on screen ([chat-networks.md](chat-networks.md#maps)).
- Incognito ([chat-networks.md](chat-networks.md#incognito)) does not block a share the user
  starts, but nothing about a received live location sends a receipt or marks the chat read.
- Profiles scope the Map's live positions like every other person on it.
