# Steam Friends chat

On Android, add a Steam account from Accounts by displaying a Steam Guard QR challenge and approving it in Steam Mobile. The QR approval is the only sign-in method. New sign-ins use the device display name `mux`. Mux keeps the returned refresh token in its encrypted local secret store and uses a stable app-generated machine ID. The client never reads the device serial or changes Android's global crypto providers.

On Mac, an imported Steam account remains visible in Accounts. Its row and the Add account picker explain that Steam Friends connects in mux on Android. The Mac rows explain where to sign in without starting a sign-in flow.

Steam appears in Chats. Mux brings in existing one-to-one Friends conversations and available recent text history. A confirmed friend without a conversation can be messaged from their profile or search using a connected Steam account that lists them as a friend. Opening the composer does not create a conversation. The first confirmed send or an incoming message adds the conversation to the inbox. Incoming text lands in the normal conversation and person timeline. A friend's live message counts as unread and notifies. History fetched at connect may already have been read in Steam, so it does neither. A text reply is sent when the user taps Send. Steam message timestamps and ordinals identify copies of the same message across history, live events, and echoes. Failed or uncertain sends report an error to the composer. Mux never resends them automatically.

On Android, **Select multiple** can include a connected Steam account's existing direct chat with a
confirmed friend in the active profile. Steam accepts text on this route. The queue saves that exact
account, friend, chat and message before the Steam transport claims it. Only one claim can reach
Steam. An acknowledgement identifies the outgoing message by Steam's timestamp and ordinal even
if the live copy already arrived. If the app stops after claiming a message or Steam does not return
a usable acknowledgement, the route shows **Not confirmed** and is never resent automatically.
The composer can still start a normal one-to-one chat with a friend who has no saved chat.

The Android transport uses JavaSteam 1.8.0 and its OkHttp CM WebSocket connection with normal TLS validation. Mux checks both the disconnect callback and detached state before reconnecting. A connection or saved-token logon timeout is a transient disconnect. Mux retries with the saved token after its normal 30-second wait. While the phone has no network, Mux keeps waiting and makes no attempt. A history timeout leaves live delivery available. The client runs on the device and talks directly to Steam. macOS, group chat, attachments, sending reactions, calls, live location and broadcasts are outside this version. Mux never sends Steam read receipts or typing notices. Steam can show account activity while the connection is open.

A confirmed friend’s profile can open the official Steam Community profile. Beside the stories
and statuses strip it shows the Steam availability reported to the connected account, including
**Playing <game>** while the friend is in a game. A readable rich presence status appears when
Steam supplies one. An offline friend can show when they were last online, if Steam supplies
that time. The unfiltered hub also shows friends who are playing in the stories and status strip,
after pinned chats and recent stories. Tap a game activity tile to open the contact profile.
Both surfaces follow the active profile and its enabled Steam Friends accounts.

Mux uses persona updates on the existing Steam connection. It uses the supplied game name
when present. For a Steam app ID without a name, it asks for public app metadata in bounded
batches through the same connection. Until a title is available it shows **In game**. Activity
clears on a stop, offline update, friend removal, or disconnect. Mux keeps this data in memory
for the session and uses no Steam Web API key or game library lookup.

## Passive Friends events

Mux also uses Friends events that Steam already sends on the same connection. It only receives
them. It never sends typing, reactions, read acknowledgements, or nicknames back to Steam, and it
never sets a persona state. Incognito settings do not change these events, because nothing
leaves the device.

- **Typing.** A friend's typing notice shows the normal typing indicator in that conversation for
  a few seconds. A later text from the friend clears it. Mux keeps no record of typing.
- **Game invites.** A game invite entry adds a notice in the conversation: **Invited you to play
  <game>**, or **You sent an invite to play <game>** for the user's own invite from another Steam
  client. The game is the plain entry text when Steam supplies one, otherwise the current game in
  the friend's presence for an invite from them, otherwise **a game**. [unverified] which text
  current Steam clients put in this entry. Other non-text entries are ignored.
- **Reactions.** Steam reaction notifications add or remove an emoticon or sticker reaction, by
  its Steam name, on the message they name by timestamp and ordinal. A reaction from the friend
  counts as theirs and one from the user's other Steam clients counts as the user's. A reaction to
  a message mux does not hold is ignored. The user cannot react from mux.
- **Read on another device.** When the user's other Steam client acknowledges a conversation, mux
  marks it read locally through that message time. Incoming messages after that time stay unread.
  A conversation the user marked unread in mux stays unread.
- **Nicknames.** The nicknames the user gave friends in Steam arrive at sign-in and on each
  change. Each appears as a Nickname detail on the friend's person, sourced from that Steam
  account. A removed nickname disappears. Nicknames are kept only for confirmed friends of the
  account, follow the Friends directory setting, and are removed with the Steam directory.

## Friends in Graph

Steam syncs the confirmed friends roster Steam sends after login, including friends without a chat. Entries use the Steam account ID and carry Steam friend provenance. Pending requests, blocked accounts, clans, and your own account are excluded. Persona names update as Steam sends them. Friends appear in People and under Steam in Graph without creating conversations or counting them as people you chat with.

Steam friend photos are cached on-device from Steam’s public avatar CDN using hashes supplied by the connected session. An explicit default avatar restores the normal fallback. Missing or malformed avatar data keeps the cached photo. A chosen person photo retains priority.

A complete roster replaces this account’s directory membership, including when Steam confirms an empty roster. An incomplete sync, connection failure, or reconnect keeps the previous roster. A removed friend loses Steam friend provenance, while existing messages, conversations, and provenance from other accounts remain.

The same complete roster commits typed friend and persona evidence with the account's directory
rows. Names and avatar hashes update when Steam supplies them. Omitted persona fields retain
their previous evidence for an existing friend. A cached avatar points to its current blob, and
Steam's default clears that reference. Online state and current game live in memory for the
connection. Removing the Steam directory removes its roster and persona evidence.

For release verification, the offline Android fixture must cover QR request metadata, synthetic token logon, history, incoming text, sending to the mock, and reconnect. Real QR approval remains a separate account check.

Incoming Steam friend requests appear in [Requests](requests.md) and open in Steam for a response. Requests sync independently of the Friends directory setting.

An authoritative incoming-request list replaces the source evidence for those requests. A
request that leaves the list is removed. An omitted request list leaves the prior state in place.

## Ignore and Remove friend

A Steam conversation's **On Steam** menu offers **Ignore…** or **Unignore…** and **Remove friend…**
(see [people.md](people.md#on-the-network)), each one tap with a confirmation. Ignore is Steam's
own `ignoreFriend` on the Android transport, and mux shows it only after Steam confirms it. Steam
sends mux no ignore state, so the menu shows the state of the user's last confirmed tap in mux.
Remove friend sends Steam's `removeFriend`, which Steam answers with no reply; the next roster
update drops the friend, and the chat and its history stay. Every attempt is written to the
person's action history. Steam reports stay in Steam.

## Add friend

A Steam identity that isn't a confirmed friend of a signed-in Steam account gets **Add friend** on
the person's profile (see [people.md](people.md#connect-and-add)): Steam's `addFriend` on the Android
transport, after a confirmation. Steam answers that request with no reply, so the profile shows
**Request sent** after mux sends it, and **Friends** once the roster lists them. The attempt is
written to the person's action history.
