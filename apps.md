# Apps

## Shared UI

The UI is **Kotlin Compose Multiplatform**: one codebase for Android and for Compose Desktop on
macOS. Every screen is built once:

- the hub list, with the Agenda strip
- the person timeline
- the channel view
- compose
- filters
- login screens
- the merge and split UI

The UI renders what the core returns over the C ABI and forwards user actions to it (see
[core-api.md](core-api.md)).

## macOS app

- The Go core runs in a login-item helper, so connections survive closing the window.
- A small Swift helper provides iMessage, Contacts.framework, the menu bar and the login item.
- The app uses native menus through Compose Desktop's MenuBar and a native window title bar.
- Notifications go through the Swift helper.

## Android app

- The Go core runs inside a foreground service that holds every socket, IMAP IDLE included.
- The foreground service uses the `specialUse` or `remoteMessaging` type, never `dataSync`, which
  Android 15 caps at 6 hours a day.
- The app asks for a battery-optimization exemption during onboarding and offers the connection
  doctor (see [login-and-health.md](login-and-health.md)).
- Notifications use MessagingStyle, one notification per conversation (see Android notifications
  below).
- The app is sideloaded for personal use; Play Store policy does not apply.
- The APK ships `libc++_shared.so` in `jniLibs/arm64-v8a`.
- The launcher icon is `most`'s existing logo in `plan/logo/` ("most" is Slovak for "bridge"): a
  bridge deck over two arches above water, white on a teal-to-blue background. It shows no
  third-party brand.
  - The adaptive icon's foreground is `most-mark.svg` as a VectorDrawable, its background is the
    teal-to-blue gradient of `most-icon.svg`, and its monochrome layer is the mark alone, for themed
    icons.
  - Legacy and round launcher PNGs come from the `most-icon` PNGs, for launchers without adaptive
    icons.
- Google Messages pairs on the phone only when gmessages runs there (see
  [chat-networks.md](chat-networks.md)).

### Background connection (Android)

- The foreground service starts with the app, after the phone boots and after the app is updated.
- When the phone's network changes, when it leaves Doze and when the screen turns on, the core checks
  each chat connection that can be checked with a keepalive, and reconnects the ones that do not
  answer. WhatsApp and Messenger's encrypted-chat connection are checked this way; Telegram checks
  itself with its own pings. A short wake lock keeps the phone awake while the check runs.
- The core writes the phone's state (screen, Doze, power saving, charging, network) to the
  diagnostic log each time it changes, so a dropped connection can be matched to what the phone was
  doing (see [login-and-health.md](login-and-health.md)).
- Each dropped connection is logged at info with what the phone was doing. For Telegram, the log
  also keeps gotd's own reason for the drop (normally a debug-level line) at info, with the time
  since the last pong; gotd's other debug lines are still left out unless the debug switch is on.

### Android notifications

- Each conversation with unread messages has one MessagingStyle notification, which lists its recent
  messages with each sender's name and picture. A group shows its title and picture.
- Each source (WhatsApp, Telegram, Messenger, Google Messages, each email source) has its own
  notification channel, so its sound and importance are set in Android's settings per source. A
  network with several accounts has one channel per account (see
  [login-and-health.md](login-and-health.md#several-accounts-per-network)).
- Message notifications are grouped under one summary, so many conversations collapse into one
  stack.
- Each notification has two actions:
  - **Reply** sends the text the user typed inline, only when the user taps send. Nothing is ever
    sent automatically. The sent reply then shows in the notification, or why it failed.
  - **Mark read** marks the conversation read on its network and dismisses the notification.
- A notification is dismissed when the conversation is read, in `most` or on another device.
- No notification is shown for the conversation open on screen, for muted or archived
  conversations, or for the user's own messages.

### Reminders and alarms (Android)

- The core tells the app the next time a reminder, snooze or send-later message is due (the
  earliest of them). The app sets an exact alarm
  for it with `AlarmManager.setExactAndAllowWhileIdle`, which wakes the service in Doze; the service
  then asks the core to fire what is due.
- The app holds `USE_EXACT_ALARM` (Android 13 and later) and `SCHEDULE_EXACT_ALARM` on Android 12.
  If exact alarms are not allowed, it falls back to an inexact alarm that is still allowed in Doze.
- A reminder that fires posts a notification on its own "Reminders" channel, naming the chat.
  Tapping it opens the chat.
- The same mechanism serves any other on-device schedule the core keeps.

### Android incoming calls

- When a call rings (see [chat-networks.md](chat-networks.md#incoming-calls-p1)), the app checks
  whether the network's own app is installed:
  - **Not installed:** a CallStyle incoming-call notification rings on the "Calls" channel, with
    the caller's name and picture. It opens full screen over the lock screen, on a screen that says
    the call cannot be answered here, with **Dismiss** and **Open chat** (the conversation in
    `most`). The notification's own buttons are Android's fixed CallStyle **Decline**, which only
    stops `most`'s ring, and **Answer**, which opens the chat.
  - **Installed:** that app rings itself, because it is the network's real client. `most` posts a
    silent heads-up notification instead, so two apps do not ring at once, with **Open in WhatsApp**
    (or Telegram, Messenger) and **Dismiss**. Answering happens in that app.
- The notification is withdrawn after 60 seconds, or when a missed-call or ended item arrives in
  that conversation.
- "Open in …" deep-links to the caller's chat in the native app, and falls back to opening the app:

| App | Package | Deep link |
|---|---|---|
| WhatsApp | `com.whatsapp`, then `com.whatsapp.w4b` | `https://wa.me/<phone>`, when the caller's phone number is known |
| Telegram | `org.telegram.messenger` | `tg://openmessage?user_id=<id>` **[unverified]** |
| Messenger | `com.facebook.orca` | `fb-messenger://user/<id>` **[unverified]** |

- A group call opens the native app itself, because none of these apps has a public deep link to a
  group chat by its id.
- The app declares these packages in `<queries>`, which Android 11 and later require before an app
  can see whether another app is installed.
- **Full-screen intents:** a CallStyle notification needs a full-screen intent, or a foreground
  service tied to the call. On Android 14 and later, `USE_FULL_SCREEN_INTENT` is granted by default
  only to calling and alarm apps installed from Google Play; a sideloaded app keeps it unless the
  user turns it off **[unverified on One UI]**. The app checks
  `NotificationManager.canUseFullScreenIntent()`. When it is off, the call shows as a plain heads-up
  notification instead, and the connection doctor links to the "Full-screen notifications" setting.

## Push fallback

If Android background execution fails the Phase 0 exit criteria, the fallback is push through the
connectors' FCM hooks plus a tiny relay. It is out of scope for v1 otherwise.
