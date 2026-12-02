# Phone call history (Android)

`mux` shows the phone's own call history (cellular calls made and received in the phone's dialer)
in each person's timeline, beside their chats. It is P1, at the user's request. `mux` never places
a call; it only reads the history and offers to open the dialer.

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
with the number filled in. New chat offers an in-app route through a connected Google Messages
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
