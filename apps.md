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
- Notifications use MessagingStyle, with inline reply and one notification channel per source.
- The app is sideloaded for personal use; Play Store policy does not apply.
- The APK ships `libc++_shared.so` in `jniLibs/arm64-v8a`.
- The launcher icon is an adaptive icon with foreground, background and monochrome layers, all
  vector drawables. It is `most`'s own bridge mark ("most" is Slovak for "bridge"): a bridge deck
  over two arches above water, white on a teal-to-blue background. It is original and shows no
  third-party brand. The monochrome layer is the same mark, for themed icons.
- Google Messages pairs on the phone only when gmessages runs there (see
  [chat-networks.md](chat-networks.md)).

## Push fallback

If Android background execution fails the Phase 0 exit criteria, the fallback is push through the
connectors' FCM hooks plus a tiny relay. It is out of scope for v1 otherwise.
