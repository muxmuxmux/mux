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
| WhatsApp | The start: `convertLiveLocationMessage` bridges an `m.location` with the first point and the note "Live updates are only visible in the WhatsApp app." Without a point it is a notice ("Started sharing live location"). Later positions, if WhatsApp sends them to a linked device at all, arrive on a broadcast JID other than `status@broadcast`: whatsmeow decrypts them as ordinary messages, but the connector refuses that chat (`ErrBroadcastList`). mux reads them itself (below); whether they ever arrive is **[unverified]**. No end time is in the message. | No: how WhatsApp delivers a sender's updates to the other devices is not documented, so mux sends none | Yes (`LocationMessage`) |
| Telegram | Start and updates through mux: the connector bridges the start as `m.location` with `org.matrix.msc3488.location` description "Live Location (see your Telegram client for live updates)". Telegram moves it by editing the message, but the connector drops those edits (its content hash covers the text and file IDs, and a point has neither). mux reads the same updates from the login's own gotd client (below), with the period and the stop. | Yes, through mux: `messages.sendMedia` with `inputMediaGeoLive` and a period, `messages.editMessage` for each update and with `stopped` to stop. The connector itself sends only `inputMediaGeoPoint` | Yes (`inputMediaGeoPoint`) |
| Messenger, Instagram | Start only, and only as text: a live location is an XMA card of type `xma_live_location_sharing` without a link, bridged as a notice with its title and subtitle (the connector's own TODO). In end-to-end encrypted chats the start is an `m.location` with "Live location sharing started". The `LSUpsertLiveLocationSharer` table rows that carry the moving point are not bridged | No | No: `LocationMessage` is commented out of the connector's room features |
| Signal | None: Signal has no live location | No | As text: the connector sends `m.location` as a message with a map link (`location_format`) |
| Google Messages | None: a location arrives as the text of the RCS message (`LocationContent`) | No | No |
| Discord | None | No | No (`ErrLocationMessagesNotAllowed`) |
| Slack | None | No | No (rejected) |
| LinkedIn | None | No | No (dropped) |
| LINE | None found in the connector **[unverified]** | No | Partial (room features) |
| X, Reddit, Google Chat, IRC, Bonjour | None | No | No |
| Matrix | Start, updates and stop, in mux's own Matrix connector (below): MSC3489 `m.beacon_info` state events and `m.beacon` events, also under their unstable names `org.matrix.msc3672.beacon_info` and `org.matrix.msc3672.beacon` with `org.matrix.msc3488.location` and `org.matrix.msc3488.ts`, as Element sends them, in encrypted rooms too | Yes: a `beacon_info` state event, beacons, and a `beacon_info` with `live` false | Yes (`m.location`) |
| XMPP | None: XEP-0080 positions are PEP notifications, `<event/>` elements in message stanzas, and the connector's stanza decoder drops every element it does not know before any handler sees it (below) | No: publishing to the geoloc PEP node reaches every contact subscribed to the user's presence, not one chat | No |

So mux receives moving live locations from **Telegram** and **Matrix**, follows **WhatsApp**'s if
its updates ever reach the linked device, shows WhatsApp's and Messenger's starts as a live
location card that says where to follow it, and sends live locations on **Telegram** and
**Matrix**.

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
person's picture at its newest point with a green **Live** label and a pulsing **live ring** (a still ring with reduced
motion). Tapping it opens the person's card with **Directions** to the current point (see
[graph.md](graph.md#directions)), and **Profile**.

- Only live locations from others show, one per person, the newest.
- They follow the profile in use: only live locations from the profile's conversations appear.
- The Map reads them every 30 seconds while it is on screen, and never off screen.
- After a live location ends the person is not drawn from it any more; the last known point stays
  in the chat card only.
- A shared picture of the Map ([graph.md](graph.md#map)) never shows the live rings.
- The contact's Map preview shows the same active share. Its indicator disappears when the share
  ends or expires. A saved Find device position keeps its observation time and does not get a live indicator.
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
- A `beacon_info` from the same sharer with `live` false stops it. A share that started before this
  session is found by the event the homeserver says this one replaces.
- Beacons are message events, so in encrypted rooms they arrive encrypted and are decrypted like
  messages; `beacon_info` is room state and stays in the clear, as in Element.
- Sending: Share sends `org.matrix.msc3672.beacon_info` with the user as state key, `live` true,
  the timeout and the start, then a beacon; each update is a beacon (encrypted where the room is);
  Stop sends the `beacon_info` again with `live` false, unless a later share of the user's in the
  room has replaced it, which that stop would end instead. The connector also sends plain
  `m.location` messages, which it did not before.

### WhatsApp

whatsmeow decrypts every message the linked device receives, including ones on broadcast JIDs, and
hands them on as messages. The connector drops those on any broadcast JID but `status@broadcast`,
where WhatsApp appears to send a live location's later positions. mux adds its own handler to the
login's whatsmeow client, as it does for call signals:

- A `LiveLocationMessage` with a point on such a broadcast JID, not from the user, is a position.
  It names no message, so it moves the sender's newest live location in that account from the last
  8 hours (found by their phone-number or LID identity), which mux then follows like Telegram's.
- Whether WhatsApp sends these positions to linked devices at all is **[unverified]**: WhatsApp's own
  web client asks the user to follow a live location on the phone. The core logs once per run when
  updates from a network arrive (never what they say), so a test on the device shows it.
- With no updates, the card keeps saying "Live · follow it in WhatsApp".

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
  primary button **Share for 1 h** (**Share until I stop** for that choice). A chat whose network
  takes neither has no Location entry. Nothing is sent before the primary button.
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
