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
  **Use phone call history** in the setup opened by **Accounts → Phone → + Add**, or when
  restoring access for the existing Phone account.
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
  account exists (see
  [views.md](views.md#channel-rail)), and the filter panel a **Phone** network filter. Both filter
  the hub to the threads with phone calls: a number's own thread, and the people and merged threads
  whose calls are among their conversations. A person opened from there shows only their calls,
  like any network filter (see [views.md](views.md#search-in-conversation)).

## Duplicates

- A cellular call is recorded only by the phone's call log. Chat networks' calls (WhatsApp,
  Messenger, Telegram; see [chat-networks.md](chat-networks.md#incoming-calls-p1)) are separate
  calls and stay separate items.
- Google Messages does not report calls, so a cellular call never also arrives through it.

## Calling and messaging a number

A saved number can be used for **Call** and **Message** regardless of whether it came from a
contact card, the call log, WhatsApp, or Google Messages. The Call action opens the device dialer
with the number filled in. When `mux` is the phone app, that is `mux`'s dial pad, and the user
taps **Call** there. New chat offers an in-app route through a connected Google Messages
account that can start chats by number. The connected sender must belong to the active profile.
Google Chat is a separate service that uses email addresses, and has no phone-number route.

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
- The call log stays the source of the history (see [Sync](#sync)). A call `mux` placed or
  answered reaches the history through the call log, like any other.
- The Phone account carries no SMS sending. Being the phone app does not make `mux` the SMS app.
  Phone-number messaging uses the paired Google Messages account, or the Android SMS handoff (see
  [chat-networks.md](chat-networks.md)).

### Placing a call

- `mux`'s dial pad (opened by `ACTION_DIAL`, a `tel:` link, Call, Call back, or the empty search; see
  [views.md](views.md#hub-search)) places the call with `TelecomManager.placeCall` when the user taps
  **Call**.
- **SIM choice:** with one SIM, or when Android has a default SIM for calls, the call uses it. With
  several SIMs and no default, a sheet asks which SIM to use. The user can also hold **Call** to
  pick a SIM.
- **Emergency numbers are never held back.** When Android reports the number as an emergency number
  (`TelephonyManager.isEmergencyNumber`), `mux` places it at once with no SIM sheet, no prompt and no
  check of its own. Android hands every emergency call to the phone's built-in dialer, and falls
  back to it if `mux` fails. `mux` never blocks, delays, screens or rewrites an emergency call.
  Tests never place a real emergency call.
- Codes such as `*#06#` and USSD go to Android unchanged, through the same `placeCall`.

### In-call screen

The in-call screen is `mux`'s `InCallService` UI. One ringing screen serves both cellular calls and
calls from chat networks (see [apps.md](apps.md#android-incoming-calls)). They differ only in what
**Answer** and **Decline** do.

- **Ringing (cellular):** the caller's name (from Android's caller information, or the phone's
  contacts when `mux` may read them) and number, the SIM's label when there are several, and
  **Answer** and **Decline**. It opens full screen over the lock screen and turns the screen on. When full-screen
  alerts are off it is a heads-up notification with the same buttons.
- **In a call:**
  - the person, the call's state and its duration;
  - **Mute**;
  - **Audio**: the earpiece, speaker, wired headset and Bluetooth, as Android offers them;
  - **Hold**;
  - **Keypad**: touch tones (DTMF);
  - **Add call**, which opens the dial pad;
  - **Merge** and **Swap** when two calls are up;
  - **Transcribe** (see [Live transcription](#live-transcription));
  - **End**.
- **Conference:** a merged call lists its participants. Each one can be split off into its own
  call or ended when the network allows it.
- **Call waiting:** a second ringing call shows **Hold and answer**, **End and answer** and
  **Decline**.
- An ongoing call keeps a notification with **Mute**, **Speaker** and **End**. Tapping it returns to
  the in-call screen.
- The proximity sensor turns the screen off while the phone is at the ear and the earpiece is in
  use.
- `mux` acts on a call only through these buttons. It never answers, declines, ends, mutes or merges
  a call by itself.

### Live transcription

- **Transcribe** on the in-call screen starts live captions for that call. It is off at the start of
  every call, and nothing transcribes automatically.
- The captions come from the microphone, transcribed on the phone by the on-device speech engine
  (see [apps.md](apps.md#transcription-whispercpp)). Nothing is uploaded.
- Android gives other apps no access to call audio, so **only your own voice is captured unless the
  call is on speaker**. On speaker, the other person's voice reaches the microphone and is
  transcribed too, at lower quality. The screen says this whenever transcription is on.
- The microphone is read in windows of a few seconds. Each window is transcribed and shown as a
  caption line, and then discarded. Silent windows are skipped. No call audio is stored.
- **Stop** ends the captions. When the call ends, the captions are saved as the transcript of the
  call's item in the history, under the heading "Live transcript, partial, microphone only". The
  call-log row may reach `mux` after the call ends; the transcript is stored under the row's ID and
  shows on the item once the row is synced. There is no second pass after the call.
- The base speech model is used when it is installed, because it keeps up with live audio. When no
  speech model is installed, **Transcribe** is off and the screen says to download one in
  Settings › Messaging › Voice and translation.
- The first tap asks for the microphone permission if Android has not granted it.

### Call recording

- `mux` does not record calls. Since Android 10, an app that is not part of the system cannot read
  call audio. Being the phone app does not change this. A recording made from the microphone
  alone would capture only the user's voice.
- Whether any non-root route exists on Samsung phones is being researched (see
  [plan/RESEARCH.md](plan/RESEARCH.md)). Recording will be documented here before it is built.
  Its notice will say that recording laws differ and that some places require everyone's consent.
