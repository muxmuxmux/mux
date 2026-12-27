# Phone call history (Android)

`mux` shows the phone's own call history (cellular calls made and received in the phone's dialer)
in each person's timeline, beside their chats. It is P1, at the user's request.

`mux` can also be the phone's default phone app, if the user chooses it in Android's settings (see
[Default phone app](#default-phone-app)). It then rings for cellular calls, shows the in-call
screen and places the calls the user dials. A cellular call is only placed when the user taps
**Call** on the dial pad. `mux` never dials by itself. When `mux` is not the phone app, it only
reads the history and opens the phone's dialer.

## Access

- The source is `androidcalllog`, with one account, `androidcalllog:device`, named "Phone calls".
  Profiles can include or leave out that account like any other.
- It reads `CallLog.Calls` with `READ_CALL_LOG`. The permission is asked only when the user taps
  **Use phone call history** in the setup opened by **Accounts → Phone → + Add** or in Graph's
  [Add more sources](graph.md#add-more-sources), or when restoring access for the existing Phone
  account.
  Selecting mux as Android’s digital assistant can also grant **Call logs** at the system level.
  Mux starts reading through that grant only after the user enables or restores Phone history in
  mux, or when Phone history was already in use.
- Android may treat call-log access as a restricted setting for an app that was not installed
  from a store **[unverified on One UI]**. When the permission is refused without its dialog ever
  appearing, the Phone setup shows the steps to allow it: Settings → Apps → mux → ⋮ → **Allow
  restricted settings**, then Permissions → **Call logs** → Allow.
- When access is off, the account's badge says so and its card offers to turn it on again.
- Everything stays on the phone. The call history is read locally and is never sent anywhere.

## Sync

- The app reads the call log at start, whenever it changes (a `ContentObserver` on
  `CallLog.Calls`, debounced by a few seconds), and every six hours.
- A sync sends only the rows newer than the last one the core has (a high-water mark on the row's
  `_ID`, kept by the core). Once a week, and after access is turned back on, the app sends every row
  so the core removes calls the user deleted from the phone's history.
- The first import brings in old history, so its missed calls arrive already read and never notify.
  Missed calls found by later syncs are unread as usual.
- Each row carries its number, type, date, duration, the dialer's cached name and the SIM (phone
  account) it used. For [unanswered callers in discovery](people.md#unanswered-callers-in-discovery),
  the import also retains Android's original call type, number presentation and call duration.
  A successful full sync annotates the call rows still on the phone. Older rows without clear
  source evidence cannot qualify.

## Calls in the model

- Each call is an item of kind `call` (see [data-model.md](data-model.md#item)), like the call
  items of chat networks, with its direction (`incoming`, `outgoing`), state (`ended`, `missed`,
  `rejected`, `blocked`, `voicemail`), duration and SIM. Its `native_id` is the call-log row's ID, so
  a row is stored once however often it is synced.
- The number is normalized to E.164 with `people.NormalizePhone`, in the region of the SIM (or the
  device's region). Each number has one identity on the `androidcalllog` network with that phone
  key, so it groups with the person who has the number on a contact card, WhatsApp, SMS and the
  like (see [people.md](people.md)), and its calls join that person's merged thread.
- Each number also has one conversation, `androidcalllog/<number>`, which holds its calls. A number
  that belongs to no known person is its own thread, "Phone · +1 613 555 0100" (or the dialer's
  cached name), which can be linked to a person later like any other.
- A call from a hidden or private number goes into one "Private number" conversation.
- A call moves its conversation's last activity, so the hub sorts by calls too.

## In the hub

The call history is a network like the others, named **Phone**, with the phone glyph and its green
(see [views.md](views.md#network-branding)):

- On Accounts, its account sits in its own **Phone** card, under the network's header with the
  phone icon, like any network's (see [login-and-health.md](login-and-health.md#accounts-page)).
  Before the history is used, **Use phone call history** sits in that card.
- The channel rail has a **Phone** group, with the call history as its one member, once the
  account exists (see [views.md](views.md#channel-rail)). On devices with a dialer, the Phone page
  opens with a narrow, centered floating pad at the bottom. Keypad is the default and Rotary uses
  the same card width. The full-width list remains visible above and beside the pad. Scroll a
  covered row above the pad to use all of its controls. **Call history** switches
  to the filtered thread list and **Dial pad** brings back the keys and typed number. In short
  windows, scroll the page to reach every control.
  The Phone network filter still shows the threads with phone calls. A person opened from call
  history or the filter shows only their calls (see [views.md](views.md#search-in-conversation)).

## Duplicates

- A cellular call is recorded only by the phone's call log. Chat networks' calls (WhatsApp,
  Messenger, Telegram; see [chat-networks.md](chat-networks.md#incoming-calls-p1)) are separate
  calls and stay separate items.
- Google Messages does not report calls, so a cellular call never also arrives through it.

## Calling and messaging a number

A saved number can be used for **Call** and **Message** regardless of whether it came from a
contact card, the call log, WhatsApp, or Google Messages. On Android, an explicit **Phone** call
choice or the phone button beside a contact's saved number places the selected call through
Android Telecom. It follows the SIM and emergency rules below. If the necessary call permission
is unavailable or denied, the system dialer opens with that number filled in. On other devices
the dialer handles the number. Call back and ordinary telephone links still open the dialer
with the number filled in. New chat offers an in-app route through a connected Google Messages
account that can start chats by number. The connected sender must belong to the active profile.
Google Chat is a separate service that uses email addresses, and has no phone-number route.

A number that is not saved can be saved as a phone contact (see
[contacts.md](contacts.md#saving-and-editing-phone-contacts)) from:

- the dial pad's contact button, for a typed number nobody holds (see [Placing a call](#placing-a-call));
- a call history row's menu for a number not saved as a phone contact, and the in-call screen's
  **More** for an unknown caller: the same two actions. The in-call screen opens them in mux;
- the contact profile's menu of a person with a number or address but no phone contact, such as
  an SMS/RCS, WhatsApp, Signal or Telegram chat with an unknown number: **Save to phone contacts**
  and **Add to existing contact**. A saved person's menu offers **Edit name in phone contacts**.

Each fills the number in, and nothing is saved until the user taps **Save**.

New chat opens local history for a saved number when it exists. A new conversation requires an
eligible in-app sending account. The picker reports when none is available. Imported Android SMS
history retains **Open in app** as a separate system utility.

## In the timelines

- A call shows as a compact row instead of a bubble: its call mark (a direction arrow and a phone
  or video glyph), the phone's icon and "Missed phone call · 2 min ago", "Outgoing phone call ·
  4 min" or "Incoming phone call · 35 s", so it reads apart from a chat network's call
  (see [views.md](views.md#bubbles)). The hub row's preview shows the same mark when the call is
  the latest item.
- Tapping a phone call row calls back: it opens the phone app with the number filled in
  (`ACTION_DIAL`, which reaches `mux` when it is the phone app). The user places the call there.
  Long-press offers **Call back**, **Message** (the number in the SMS app) and **Copy number**.
- If Android provides its blocked-number settings for the current user, the long-press menu offers
  **Manage blocked numbers**. It opens Android's list, where the user can enter the number and
  manage the block. Mux leaves the list and its contents to Android.

## Notifications

- Missed phone calls do not notify by default, because the phone's dialer already does. The
  account's settings have **Notify missed calls**, which posts a normal message notification for a
  missed call less than an hour old.

## Default phone app

`mux` can take Android's phone-app role (`ROLE_DIALER`), at the user's request. It is optional.
Without the role, everything above works as described and the phone's own dialer handles calls.

### Becoming the phone app

- The Phone card on Accounts and the Phone account's settings have **Make mux your phone app**.
  It shows only on Android, when the role is available and `mux` does not hold it. The row explains what changes and what the user gives up
  (below), and its button opens Android's own confirmation
  (`RoleManager.createRequestRoleIntent(ROLE_DIALER)`). `mux` never takes the role any other way.
- While `mux` holds the role, the same place shows **mux is your phone app**, with a button that
  opens Android's Default apps settings, where the user can choose another phone app.
- Android grants the phone app the phone, call log and contacts permissions. `mux` asks for the
  phone permission (`CALL_PHONE`, `READ_PHONE_STATE`) itself if Android has not granted it, before
  it places a call.
- **What the user gives up on a Samsung phone:** while another app is the phone app, Samsung
  Phone's call recording and Bixby Text Call are not available. Smart Call caller ID and Samsung's
  in-call indicators may also be lost **[unverified]**. Choosing Samsung Phone again in Default
  apps restores them.

### The Phone account

- The account `androidcalllog:device` is the phone. Its settings list the phone's SIMs (Android's
  call-capable phone accounts), each with its label and, when Android provides it, its number. The
  list needs the phone permission. Without it, **Show SIMs** asks for it.
- **Dial pad style** chooses between **Keypad** (the default) and **Rotary** for `mux`'s dial
  pad (see [Rotary dial](#rotary-dial)). It is stored on the device, applies to the hub search's
  dial pad and the dial screen alike, and shows on Android only.
- The call log stays the source of the history (see [Sync](#sync)). A call `mux` placed or
  answered reaches the history through the call log, like any other.
- The Phone account carries no SMS sending. Being the phone app does not make `mux` the SMS app.
  Phone-number messaging uses the paired Google Messages account, or the Android SMS handoff (see
  [chat-networks.md](chat-networks.md)).

### Placing a call

- `mux`'s dial pad (opened by `ACTION_DIAL`, a `tel:` link, Call, Call back, or the hub's **Dial pad** button; see
  [views.md](views.md#hub-search)) places the call with `TelecomManager.placeCall` when the user taps
  **Call**.
- An empty dial pad shows the most recent distinct numbers from the device's saved call history
  in the active profile, newest first, when call history access is on. Withheld and unavailable
  numbers are omitted. Tap a row to fill the number, or tap its **Call** button to call it.
- Typing in the dial pad searches saved contacts with a dialable number in the active profile.
  Match by name, digits within a number, or the letters on the keys (T9). Number matches come
  first. Contacts and recents come from local data. Contacts access is required to use the
  phone's address book. Formatting separators and equivalent `+` or `00` prefixes do not affect
  an international number match. Saved numbers in the configured phone region also match their
  national spelling. Matching keys never change the number sent to the dialer.
- The dial pad uses three equal columns of circular keys with numbers and letters.
  On the Phone page, the centered floating keypad leaves the list visible behind it and spaces
  its keys evenly across and down. On phone-sized views, the gap below the card matches its
  side gutters. Wide or height-limited views keep the pad close enough to the bottom for the
  list to remain visible, and short views scroll to the controls. Inside the card, the bottom
  controls have the same inset below them as at the sides. Use the editable field above the
  list or the Hub search field to enter and edit the number. The Phone page gives that space
  to the list and keypad. **Message** stays on matching and recent rows, and **Text** stays in
  Hub search. The standalone dial screen shows the number above its keypad.
  A slightly larger circular **Call** sits in the centre of the bottom row, with the contact
  button on the left and backspace on the right. The rotary wheel keeps its own shape and uses
  the same circular standalone Call control when touch exploration is on.
- The contact button appears as a person with a plus as soon as a digit is typed. It changes
  to a plain person only for a unique exact normalized match in the active profile. Tapping
  opens the existing mux contact or a temporary profile for the typed number. The temporary
  profile shows the number, a **Name** field and **Save to Contacts**. A shared number stays
  on the temporary profile. Permission and contact creation happen only when the user taps
  **Save to Contacts**. The saved entry uses the existing default contacts account and opens
  its permanent mux profile (see [contacts.md](contacts.md#saving-and-editing-phone-contacts)).
- [Rotary dial](#rotary-dial) is the optional alternative to the keys and Call. The in-call
  **Keypad** always stays keys, because touch tones need speed.
- **SIM choice:** with one SIM, or when Android has a default SIM for calls, the call uses it. With
  several SIMs and no default, a sheet asks which SIM to use. The user can also hold **Call** to
  pick a SIM.
- **Emergency numbers are never held back.** When Android reports the number as an emergency number
  (`TelephonyManager.isEmergencyNumber`), `mux` places it at once with no SIM sheet, no prompt and no
  check of its own. Android hands every emergency call to the phone's built-in dialer, and falls
  back to it if `mux` fails. `mux` never blocks, delays, screens or rewrites an emergency call.
  Tests never place a real emergency call.
- Codes such as `*#06#` and USSD go to Android unchanged, through the same `placeCall`.

### Rotary dial

With **Dial pad style** set to **Rotary**, a compact telephone in the app's theme replaces the
12 keys and the green **Call**. The typed number, matches, contact button and ⌫ remain
available. On the Phone page, the rotary phone body is the floating panel and includes its
controls below the wheel. A handset rests above the circular finger wheel. The digits follow
the wheel as it turns and return to their starting positions afterward.

**Regular dial pad** below the rotary phone switches to Keypad for the open dial pad. The typed
number stays in place and Keypad has no style button. Close the dial pad and reopen it to use
the style selected in **More → Accounts → Phone → Dial pad style**.

- **The wheel** has ten numbered finger holes. 1 is nearest the finger
  stop at the lower right, and the digits run counter-clockwise from it to 0, which is farthest away.
- **Dialling:** the user puts a finger in a hole and turns the wheel clockwise to the finger stop.
  The selected hole is highlighted and the stop lights up when it is reached. On release the
  digit is entered and the wheel returns with haptic ticks. A canceled turn, a turn released short
  of the stop, or a counter-clockwise turn enters nothing. With reduced motion, the wheel resets
  immediately.
- **Holding** a hole enters its digit at once, with no turn. The wheel has no +. A number that
  needs one comes from a link, a contact or the Keypad style.
- **Calling:** the user swipes the handset up off the cradle. It follows the finger. Released past
  a threshold, the call is placed at once, as **Call** would place it (emergency numbers included),
  while the handset lifts away. Only that deliberate release places a call: never a partial drag
  or a timer. Holding the
  handset picks the SIM, as holding **Call** does. Released below the threshold, it drops back
  into the cradle. With no number typed, the handset does not lift.
- **Hint:** until the user first places a call by lifting the handset, an animated up-arrow and
  **Lift the handset to call** show above the handset. The handset and hint highlight when a
  number is ready to call. After that first call the hint fades
  away. The device remembers this alongside the dial pad style.
- **Accessibility:** each hole is a button for TalkBack named by its digit, and activating it enters
  the digit. The handset's label says to lift it to call. While a touch-exploration screen reader is
  on, the normal green **Call** button shows below the phone. Otherwise it is hidden.
- Incoming calls keep the shared ringing screen's **Answer** and **Decline** in both styles.

### In-call screen

The in-call screen is `mux`'s `InCallService` UI. One ringing screen serves both cellular calls and
calls from chat networks (see [apps.md](apps.md#android-incoming-calls)). They differ only in what
**Answer** and **Decline** do. Both follow the app's light or dark theme and the system font size.
Every button is at least 48 dp, and nothing overlaps from 360 dp wide upwards. On short screens the
middle part scrolls, and **End** stays in place.

**Ringing.** The screen opens full screen over the lock screen and turns the screen on.

- A large avatar (the contact's photo, or the initials or a number's last digits) fills the upper
  half. Below it are the name in large type, the number or the network's call kind ("WhatsApp
  video call"), and the SIM's label when there are several. A chat network's call shows its network
  badge on the avatar.
- At the bottom are a green **Answer** and a red **Decline**, each a large round button. They act
  on a tap, or on a sideways swipe of the Answer button: right to answer, left to decline.
- A chat network's call says where Answer goes: **Answer in WhatsApp** (or Telegram, Messenger,
  …), or **Open chat** when that app is not installed. Its Decline only stops `mux`'s ring.
- The caller's name comes from Android's caller information, or the phone's contacts when `mux`
  may read them.
- When full-screen alerts are off, the call is a heads-up notification with the same buttons.

**In a call.** The screen has three parts.

- **Top:** a large avatar, the name in large type, the number (or label) and the SIM's label. Below
  them are the call state: "Calling…", the running time ("00:42"), "On hold" or "Call ended". Under
  the state is the active audio route, when it is not the phone's earpiece. It shows an icon with
  the device name ("Pixel Buds", "Speaker", "Wired headset").
- **Middle:** a grid of round, labelled buttons, three per row, all the same size. A button that is
  on is filled. Buttons that do not apply are hidden, not greyed out, and the rest close up. The
  buttons, in order:
  - **Mute**, on or off.
  - **Keypad**.
  - **Speaker**, on or off. Turning it off returns to the route used before it: the earpiece, the
    wired headset or a Bluetooth device.
  - **Audio**, shown only when a route other than the earpiece and speaker exists (Bluetooth, a
    wired headset, a car, a hearing aid or a watch). It opens a sheet listing every route Android
    offers, by device name ("Phone", "Speaker", "Wired headset", each Bluetooth device by its
    name), with a check on the active one. Picking one switches to it.
  - **Add call**, which opens the dial pad. It is hidden while two calls are up.
  - **Hold**, on or off, when the network allows holding.
  - **More**, shown only when it has something in it. It opens a menu with **Merge**, **Swap**
    and **Manage conference** when they apply, **Message** (the number in the SMS app) and
    **Contact info** (the phone's contact card, or Android's add-contact screen for an unknown
    number).
- **Bottom:** one large red **End** button, centred.
- **Keypad** replaces the grid where it was. The touch tones typed so far show above it, and
  **Hide** returns to the grid. It uses the same keys as the dial pad: a 3 × 4 grid that spans
  the screen's width, with keys at least 64 dp tall.
- **Two calls:** a compact card above the grid lists both calls, each with its name and its state
  ("On hold", the running time), with **Swap** and **Merge** when the network allows them. A merged
  call shows "Conference call" with the number of people. **Manage conference** lists them, and
  each can be split off into its own call or ended when the network allows it.
- **Call waiting:** a second ringing call shows a card with the caller, **Hold and answer**, **End
  and answer** and **Decline**.

**Audio routes.** The screen follows Android's audio route at all times.

- Android moves the call to a Bluetooth device when it connects during the call, and back to the
  earpiece (or the wired headset) when it disconnects. The screen's route line and buttons follow.
- `mux` switches routes only from the user's taps: **Speaker**, or a pick in **Audio**. On Android
  14 and later it uses the call endpoints (`requestCallEndpointChange`). On earlier versions it
  uses `setAudioRoute` with `requestBluetoothAudio` for a named Bluetooth device.
- The proximity sensor turns the screen off while the phone is at the ear. That applies only while
  the earpiece is the active route and the call is dialing or active.

**When the last cellular call ends.** Keep the caller visible for three seconds, even if
the remote caller hangs up immediately after answer. Show **Call ended**, a countdown and
**Close**. **Keep open** stops the countdown for this call, and **Close** remains available.
**Message** and **Contact info** remain available for a known number. Hide live call controls and
release the proximity sensor. A new call immediately replaces the ended screen. Nothing is
sent or opened unless the user taps its action.

**Elsewhere.**

- An ongoing call keeps a notification with **Mute**, **Speaker** and **End**. Tapping it returns to
  the in-call screen.
- `mux` acts on a call only through these buttons. It never answers, declines, ends, mutes or merges
  a call by itself.

### Call recording and transcription

- `mux` neither records nor transcribes calls. Since Android 10, an app that is not part of the
  system cannot read call audio, and being the phone app does not change this. On a phone without
  root, such as a Samsung Galaxy S23, the other person's voice (the downlink) is out of reach. A
  recording or transcript made from the microphone would hold only the user's voice, which misses
  the point of both.
- One route is still being tested: a helper started over wireless debugging that runs as Android's
  shell user, which may read call audio, as the scrcpy tool does (see
  [plan/RESEARCH.md](plan/RESEARCH.md)). Recording and live transcription may return if it proves to
  capture the other side. They will be documented here before they are built. A recording's notice
  will say that recording laws differ and that some places require everyone's consent.
