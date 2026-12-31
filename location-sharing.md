# Location sharing

People share where they are in two ways: a **location** (one point, sent once) and a **live
location** (a point that keeps moving for a chosen time, then stops). `mux` shows both in chats,
shows live positions on the Map, and sends a live location only on a network whose connector can
really keep one moving. Everywhere else it offers one-time locations only.

Static locations, the map picker and the OpenStreetMap tiles are described in
[chat-networks.md](chat-networks.md#sending-media) and [views.md](views.md#attachments-and-emoji).
This document adds live locations.

## What each connector does

Read from the pinned connector source (`out/deps.lock`, release set v0.2611.0). "Start" is
the first message of a live location; "updates" are the later positions; "stop" is its end.

| Network | Live location received | Live location sent | Static location sent |
|---|---|---|---|
| WhatsApp | The connector bridges the start with its first point or a notice. mux can apply a later native broadcast point when a single original location card matches. Whether WhatsApp delivers these points to linked devices is **[unverified]**. | No: the linked session does not support sending moving locations | Yes (`LocationMessage`) |
| Telegram | Start and updates through mux: the connector bridges the start as `m.location` with `org.matrix.msc3488.location` description "Live Location (see your Telegram client for live updates)". Telegram moves it by editing the message, but the connector drops those edits (its content hash covers the text and file IDs, and a point has neither). mux reads the same updates from the login's own gotd client (below), with the period and the stop. | Yes, through mux: `messages.sendMedia` with `inputMediaGeoLive` and a period, `messages.editMessage` for each update and with `stopped` to stop. The connector itself sends only `inputMediaGeoPoint` | Yes (`inputMediaGeoPoint`) |
| Messenger | Start only. The XMA card becomes a notice, and the encrypted message can supply its first point. Moving points and stops stay in Messenger (below). | No | No: the connector's room features omit `LocationMessage` |
| Instagram | The Instagram app supports live location in DMs. The pinned Instagram connector's Slide stream has no decoded share lifecycle. | No | No: the connector's room features omit `LocationMessage` |
| Signal | The pinned connector exposes no live-location stream. | No | As text: the connector sends `m.location` as a message with a map link (`location_format`) |
| Google Messages | None: a location arrives as the text of the RCS message (`LocationContent`) | No | No |
| Discord | None | No | No (`ErrLocationMessagesNotAllowed`) |
| Slack | None | No | No (rejected) |
| LinkedIn | None | No | No (dropped) |
| LINE | The connector converts `ContentLocation` to a one-time `m.location`. That payload has a single latitude and longitude and carries no live share lifecycle. | No | Partial (room features) |
| X, Reddit, Google Chat, IRC, Bonjour | None | No | No |
| Matrix | Start, updates and stop, in mux's own Matrix connector (below): MSC3489 `m.beacon_info` state events and `m.beacon` events, also under their unstable names `org.matrix.msc3672.beacon_info` and `org.matrix.msc3672.beacon` with `org.matrix.msc3488.location` and `org.matrix.msc3488.ts`, as Element sends them, in encrypted rooms too | Yes: a `beacon_info` state event, beacons, and a `beacon_info` with `live` false | Yes (`m.location`) |
| XMPP | None: XEP-0080 positions are PEP notifications, `<event/>` elements in message stanzas, and the connector's stanza decoder drops every element it does not know before any handler sees it (below) | No: publishing to the geoloc PEP node reaches every contact subscribed to the user's presence, not one chat | No |

mux receives moving live locations from **Telegram** and **Matrix**. It can follow **WhatsApp**
positions that reach the linked device and match a share. A start with a point can show a card
with the originating app. Live location sending is available on **Telegram** and **Matrix**.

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

While a live location that mux follows is active, the Map ([graph.md](graph.md#map)) shows the
person's ordinary avatar at its newest point with the small green dot used for online presence.
The dot appears once per marker. A marker at a live point is described as a live location.
Tapping it opens the person's card with **Directions** to the current point (see
[graph.md](graph.md#directions)), and **Profile**.

- Only live locations from others show, one per person, the newest.
- They follow the profile in use: only live locations from the profile's conversations appear.
- The Map reads them every 30 seconds while it is on screen, and never off screen.
- After a live location ends the person is not drawn from it any more; the last known point stays
  in the chat card only.
- A shared picture of the Map ([graph.md](graph.md#map)) omits live positions and presence dots.
- The contact's Map preview shows the same active share. Its indicator disappears when the share
  ends or expires. [Find device locations](find-devices.md) use a contact’s ordinary Map pin
  and show Live while the provider’s current report is fresh.
- The Map needs Graph on; live cards in chats do not.

### Telegram updates

The connector's update handler sees every edit but ignores those that change only the point. mux
places its own handler in front of it on the login's gotd client, as it reads the gotd client for
the keepalive ([chat-networks.md](chat-networks.md#telegram-keepalive)): every update still goes to
the connector unchanged, and mux reads only the messages whose media is a live location
(`messageMediaGeoLive`). From each it stores the point, the time of the edit and the end (the
message's date plus its period, or the `stopped` mark) as a quiet change of the bridged message.
Nothing is fetched for it: no request goes to Telegram beyond what the connector already receives.

Only the newest position of each live location is kept; earlier points are replaced, not stored.

### Matrix

mux's own Matrix connector ([matrix.md](matrix.md)) reads MSC3489 live locations. mautrix-go has
no types for them, so the connector defines them, and reads both the stable names and the
unstable ones Element sends.

- A `beacon_info` state event with `live` true starts a share: its state key is the sharer, its
  `timeout` and start time give the end.
- The first `beacon` that references it becomes the live location message in the chat, at the
  share's start time, with the first point; every beacon after it is a new position. A beacon of a
  share that started before this session reads its `beacon_info` from the homeserver once.
- A `beacon_info` from the same sharer in the same room with `live` false stops the share whose
  original event it replaces. If a prior point arrives after the stop, its first card can show the
  last known point as ended. A later point cannot reopen that share or affect a newer share.
- Beacons are message events, so in encrypted rooms they arrive encrypted and are decrypted like
  messages; `beacon_info` is room state and stays in the clear, as in Element.
- Sending: Share sends `org.matrix.msc3672.beacon_info` with the user as state key, `live` true,
  the timeout and the start, then a beacon; each update is a beacon (encrypted where the room is);
  Stop sends the `beacon_info` again with `live` false, unless a later share of the user's in the
  room has replaced it, which that stop would end instead. The connector also sends plain
  `m.location` messages, which it did not before.

### WhatsApp

The WhatsApp connector bridges a live share in its original direct or group chat. A linked device
may also receive decrypted `LiveLocationMessage` positions on a non-status broadcast. mux uses
those as updates to the original share rather than showing new messages in the sender's direct
chat. An ordinary one-time location or status does not become a live share.

- The broadcast position has no reliable original message reference. mux uses it only when
  exactly one recent live share sent by that WhatsApp phone or LID on the same receiving account
  can be established. A start notice without coordinates counts as a possible share. Two
  possible shares are ambiguous, even in the same chat. A lone start notice stays a notice.
  An unmatched or ambiguous point never appears on the Map or in a different conversation.
- The Map and contact Map preview show the shared position with the contact's normal identity,
  conversation and update time. A WhatsApp point leaves the Map no later than 8 hours after the
  share started. The latest point stays in the original chat until its message is deleted.
- WhatsApp's live point has no supported end time or stop event for the linked session. A revoked
  share disappears through the normal message revocation. If no moving point reaches mux, the
  start card tells the user to follow the share in WhatsApp. Delivery to linked devices remains
  **[unverified]**. mux never polls WhatsApp for missing points.

### Messenger

The pinned Meta connector decodes `LSUpsertLiveLocationSharer` with the thread, sender, point,
start and end timestamps. `LSDeleteLiveLocationSharer` carries the thread and sender when a
share is removed. The LightSpeed table reaches the connector's private event handler, which
leaves those rows out of its bridged events. `SetEventHandler` replaces the message handler.
The existing observer hooks expose presence and chat customization only. Fresh logins and full
reconnects install a new handler on a new client.

A connector observer that keeps the normal message handler in place would let mux receive these
rows from the existing session. The thread and sender would scope each point to its receiving
account and original chat. The stop and deadline would end that share. Instagram uses a separate
connector and event stream.

### XMPP

XEP-0080 User Location is published to the sharer's `http://jabber.org/protocol/geoloc` PEP node;
contacts whose client advertises `geoloc+notify` receive each change as a pubsub `<event/>` in a
message stanza. mux does not use it:

- Receiving: the pinned XMPP connector decodes each message stanza into its own struct, which has
  no field for pubsub events, so the event is gone before any handler, including one mux could put
  in front of the connector's, sees the stanza. Advertising `geoloc+notify` (the connector's
  feature list is a public variable) would only make servers send what is then dropped. Asking each
  contact's node on a timer would cost a request per contact and still not be live.
- Sending: a PEP publish reaches every contact subscribed to the user's presence, not the one chat
  the user picked, which a share must never do.
- Both need the connector to keep pubsub events; that is a change upstream, not in mux.

## Sending

Live sending is offered only where a network's capability says so (`live_location_send`, see
[networks.md](networks.md#capabilities)); today that is Telegram and Matrix. WhatsApp, Messenger
and Instagram stay No: their pinned connectors cannot send one, and only the companies' phone apps
start a live location, so a linked device sending one would be traffic no official client sends,
a risk to the account ([safety.md](safety.md)).

- The composer has one **Location** entry ([views.md](views.md#attachments-and-emoji)). Its sheet
  offers **Send current location** and **Share a location** where the network takes locations,
  and **Share live location** where it keeps one moving, with **15 min**, **1 h**, **8 h** and,
  where the network keeps a live location with no end (Telegram), **Until I stop**, and the
  primary button **Share for 1 h** (**Share until I stop** for that choice). On Android, a current
  fix comes from an allowed location source. If a source is slow or has no fix, Mux tries another
  enabled source within a single bounded request. Failure appears next to **Retry location** in
  the sheet. On Mac, **Share a location** lets the user place and send a pin. A chat whose network
  takes neither has no Location entry. A location is sent only from the primary button to the chat
  and profile that opened the sheet. Changing the chat or profile closes the sheet and cancels
  its location request.
- While Incognito is on ([chat-networks.md](chat-networks.md#incognito)) the live choice carries a
  warning line: "Incognito is on. Sharing sends your location to this chat until it ends." It
  does not block the share, which the user starts explicitly.
- Share asks for the location permission if it is missing, reads the current point and sends the
  live location. One notification stays while any share runs: with one share "Sharing live
  location with Alice on Telegram" and "Ends 03:12" (or "Until you stop"), with several "Sharing
  live location in 2 chats", each with **Stop**, which stops them all. Tapping it opens
  **Sharing live location**. The chat shows its own live card with **Stop sharing**.
- **Sharing live location** lists every running share: the chat, the network, and when it ends
  ("Ends 03:12" or "Until you stop"), each with **Stop**, and **Stop all** at the top. It is in the
  hub's **More** menu while a share runs, with the number of shares.
- Updates follow [battery.md](battery.md#live-location): the phone's fused location at balanced
  power, sent only after moving at least 25 m and at most once every 30 seconds, and at least
  every 5 minutes as a heartbeat while still; with Battery Saver on or the battery at 15% or
  below, at most once every 2 minutes and only after 100 m, at low power.
- It stops, sending the network's stop, at the end time, on **Stop** in the notification, the chat
  or Sharing live location, when the user signs out of the account, and when the user deletes the
  chat. Telegram also ends a timed share at the period it was started with. A stop the network
  does not take, as while the phone is offline, is sent again once the account is connected, for up
  to ten minutes, and after that at mux's next start; the share takes no more positions meanwhile.
  A stop the network answers with a refusal is sent again less and less often in that time.
- A share never outlives the app's process: the core records each running share, and at its next
  start sends the stop for any share still recorded (after a crash, a reboot, an app update or a
  force stop) as soon as that account is connected, and never resumes one. A share Until I stop
  therefore ends when the phone dies, at the latest when mux next starts. A timed share whose end
  has already passed needs no stop, the network having ended it at its period: mux only forgets it.

### Android permissions

- `ACCESS_FINE_LOCATION` and `ACCESS_COARSE_LOCATION`, already declared for the Location picker,
  asked for at the first Share.
- `FOREGROUND_SERVICE_LOCATION`, and a foreground service of type `location` that holds the share.
  Android 14 and later require that type for location in a foreground service. The service is
  started from the Share tap while the app is on screen, so the while-in-use permission suffices.
  mux never asks for `ACCESS_BACKGROUND_LOCATION`.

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
