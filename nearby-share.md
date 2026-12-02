# Nearby file arrivals (Quick Share and AirDrop)

Files that reach the phone by **Quick Share**, including files an iPhone or Mac sends by AirDrop
through Quick Share's AirDrop interoperability, show up in `mux` as items in a thread per sending
device. It is P1, at the user's request, and Android only for now. The macOS side is researched
below but not built.

`mux` only watches for arrivals. It never sends, accepts or declines a transfer, never copies a
file and never touches the radio: the phone's own Quick Share keeps receiving exactly as before.

## What the user sees

- **Accounts** has a **Quick Share** card, under the network's header with its icon, like Phone's
  (see [phone.md](phone.md#in-the-hub)). While the source is off, **+ Add** opens the opt-in: "Files you
  receive by Quick Share (and AirDrop, where the phone supports it) show up in mux, one thread per
  device." with **Use Quick Share arrivals**; once on, it lists the account.
- That tap opens Android's folder picker at `Download/Quick Share`, the folder the phone's Quick
  Share saves to. The user confirms the folder with **Use this folder** and **Allow**. Picking
  nothing leaves the source off.
- Once a folder is granted, the source is one account, `quickshare:device`, named "Quick Share", on
  network `quickshare`. Like Phone, it has its own icon (a tray with an arrow coming down into it)
  and colour (blue, #1E88E5), and can be added to or left out of profiles like any other account.
  The channel rail has a **Quick Share** entry in its **Nearby** group once the account exists,
  which filters the hub to the device threads and the people they are linked to.
- Each sending device is one conversation, `quickshare/<device>`, titled "Quick Share · <device
  name>", for example "Quick Share · Galaxy Tab S9". The device is an identity on network
  `quickshare` (its key is the device name, lower-cased), so it can be linked to the person who owns
  it like any other identity, and the files then join that person's timeline.
- Files whose device is unknown go to "Quick Share · Unknown device".
- Each file is one item of kind `message` whose content is a Matrix media message (`m.image`,
  `m.video`, `m.audio` or `m.file`) with the file name, MIME type and size. It renders with the
  same bubbles as chat media: pictures and video frames fill the bubble, other files are file chips
  with the name. Tapping the picture or the chip opens the file like **Open**; arrivals do not open
  in `mux`'s own viewer and are not grouped into albums, because those work on stored copies.
- Under each arrival are two actions:
  - **Open** opens the file in the app that handles its type (`ACTION_VIEW` with a read grant).
  - **Show in Files** opens the folder in the phone's files app: Samsung's My Files at the
    folder's path, else the system files app at the folder, else the Downloads list **[unverified
    on One UI: My Files' launch intent and its start-path extra]**.
- New arrivals are unread and move the device's conversation up the hub. They do not notify,
  because Quick Share already posts its own "received" notification.
- The account's settings page shows the folder, **Change folder**, whether device names are on
  (see [Device names](#device-names)) with **Turn on device names** or **Notification access
  settings**, and **Stop using Quick Share arrivals**, which releases the folder grant and removes
  the account and its conversations. The files stay where they are.

## Access on Android

### What Android allows

- Quick Share is a system service on Android: Samsung's Quick Share app
  (`com.samsung.android.app.sharelive`) on One UI, Google's Quick Share in Google Play services
  (`com.google.android.gms`) on other phones. A third-party app cannot register as a Quick Share
  receiver; the system owns the Bluetooth and Wi-Fi Direct endpoints and the "Everyone / Contacts"
  visibility. Running a second receiver (see [Open-source implementations](#open-source-implementations))
  would advertise a second device with the same name and fight the system service for the radio,
  so `mux` does not.
- Quick Share sends no broadcast an app can listen for when a transfer completes **[unverified]**:
  none is documented by Google or Samsung.
- What an app can see is the result: the files Quick Share writes, and the notification it posts.

### The files: a folder grant

- On One UI, Quick Share saves received files to `Download/Quick Share/` in internal storage **[unverified on
  the user's One UI version]**; Quick Share's settings can change the folder. Google's Quick Share
  on other phones saves to `Download/` itself.
- Since Android 10, an app cannot list other apps' files in `Download/` through MediaStore at all
  without broad storage access. The Android 13 media permissions (`READ_MEDIA_IMAGES`,
  `READ_MEDIA_VIDEO`, `READ_MEDIA_AUDIO`) would show only photos, videos and audio, in every
  folder of the phone, and still not documents or archives.
- So `mux` asks for **one folder** instead, through the Storage Access Framework
  (`ACTION_OPEN_DOCUMENT_TREE`, opened at `Download/Quick Share`), and keeps it with a persisted
  read grant. That covers every file type, asks for no runtime permission, and reaches nothing
  outside that folder. Android 11 and later refuse the root of `Download/` in the picker, but allow
  a folder inside it **[unverified on One UI]**.
- On a phone whose Quick Share saves into `Download/` itself (Pixel and other phones with Google's
  Quick Share), the folder cannot be granted: the picker refuses it, and the source stays off.
  Covering them would need the media permissions and MediaStore's `OWNER_PACKAGE_NAME` column; it is
  not built.
- Files are **not copied**. Each item keeps the file's content URI, the folder grant's document
  URI, in `blob_ref` and in the item's content (`most.content_uri`). It is not the file's
  MediaStore URI: reading another app's file through MediaStore would need the media permissions,
  while the document URI is covered by the folder grant. Pictures and video frames load as
  thumbnails through the content resolver, and **Open** passes the read grant on to the viewing
  app.
- A file that is moved or deleted outside `mux` leaves the timeline at the next scan. A file that
  cannot be read any more shows "Not on this device".

### When `mux` looks

- The app lists the granted folder, and its subfolders two levels down, at start, when the app comes to the foreground, when MediaStore
  reports a change under external storage (a `ContentObserver` on `MediaStore.Files`, debounced by a
  few seconds), when a Quick Share notification arrives (see below), and every 15 minutes while the
  service runs.
- Each scan sends the folder's listing (at most the newest 2000 files) to the core. The core stores
  files it has not seen, keyed by their URI, and removes items whose file is gone when the listing is
  complete.
- Files still being written (a zero size, or a `.tmp` or `.part` name) are skipped until a later
  scan.
- The first scan after the folder is granted brings in the files already there, marked read and
  under "Unknown device", so turning the source on does not flood the hub.

### Device names

The sending device's name comes only from Quick Share's own notification.

- On One UI, Quick Share posts a notification when files arrive, such as "Received 3 files from
  Galaxy Tab S9" **[unverified: the exact wording, and whether the device name is in the title or
  the text, on the user's One UI version]**. Google's Quick Share posts a similar one.
- Reading it needs **notification access**, Android's special access for a
  `NotificationListenerService`. It is optional: the account's settings offer **Turn on device
  names**, which explains why and opens Android's notification access settings. Without it, every
  arrival goes to "Unknown device".
- On a sideloaded app, Android 13 and later treat notification access as a restricted setting
  **[unverified on One UI]**. When the switch is greyed out, the settings show the same steps as
  for the call history: Settings → Apps → mux → ⋮ → **Allow restricted settings**, then turn
  notification access on.
- `mux`'s listener reads only notifications posted by the Quick Share packages above, and from
  them only the title, the text and the time. Every other notification is dropped as it arrives,
  never stored and never logged. It never dismisses, answers or acts on any notification.
- The core reads the device name and the file count from that text. Only English wording is
  understood for now ("Received 3 files from …", "File received from …"); on a phone in another
  language arrivals go to "Unknown device" **[unverified: Quick Share's wording in other
  languages]**. The listener passes on only notifications whose title or text says "received". A notification about a
  transfer that failed, was declined or is still waiting for the user to accept gives no name.
- Each file is matched to the earliest "received" notification posted at most 15 minutes after the
  file was written (or first seen by `mux`, in case Quick Share keeps the sender's file time) and
  at most 1 minute before it. Notifications are kept for a day for matching. A new file seen less
  than 2 minutes ago with no notification to match is held back while device names are on, so a notification that is posted a
  moment after the file still names it; the app scans again 2 minutes later.
- An item's time is its notification's time when it has one, otherwise the file's last-modified
  time (or the time of the scan, when that is missing or in the future).
- A device name is a claim the sender's phone makes, not a verified identity, like a Bitchat
  nickname.

## AirDrop

### On Android

- Android cannot receive AirDrop in general: AirDrop is Apple's protocol over Apple Wireless Direct
  Link, which Android's Wi-Fi stack does not speak.
- In November 2025 Google made Quick Share on the Pixel 10 interoperate with AirDrop: an iPhone or
  Mac set to AirDrop "Everyone for 10 minutes" sees the Pixel and sends to it, and the Pixel shows a
  Quick Share request to accept.
- Samsung added the same to Quick Share with the Galaxy S26 series from 23 March 2026 (a "Share with
  Apple devices" setting), and with One UI 8.5 to the Galaxy S25 and S24 series and the Z Fold6,
  Z Flip6, Z Fold7 and Z Flip7. It needs Quick Share 13.8.51.27 or later and Google Play services
  26.11 or later. The Galaxy S23 series is not on Google's or Samsung's supported lists. A Galaxy S23
  Ultra on One UI 9.0 with Quick Share 13.9 and Play services 26.45 still has no supported AirDrop
  path, so app and Play services versions alone do not show that a phone supports it.
- `mux` has no AirDrop feature of its own on Android: no network row, setting or capability. AirDrop
  appears only as the hedge "and AirDrop, where the phone supports it" in the Quick Share opt-in.
  Hiding that hedge on phones without support needs a reliable on-device signal, such as Samsung's
  "Share with Apple devices" setting being present **[unverified: no readable signal is known]**.
  Until one is verified, the wording stays as it is on every phone.
- Where it is present, an AirDrop arrival is received by Quick Share itself, so it lands in the
  same folder and posts the same kind of notification, and this source covers it with no extra
  work. The device name is the Apple device's AirDrop name. Whether the notification says it came
  from an Apple device is **[unverified]**, so AirDrop arrivals are not told apart from Quick Share
  ones; they share the `quickshare` network.

### On macOS (later, not built)

- AirDrop on the Mac saves received files to `~/Downloads` (photos sent from Photos may open in
  Photos instead).
- An AirDrop arrival is recognised by its extended attributes:
  - `com.apple.quarantine`, whose agent field names the receiving process (`sharingd`, the AirDrop
    daemon) **[unverified: the exact agent string on current macOS]**;
  - `com.apple.metadata:kMDItemWhereFroms`, which for AirDrop holds the sender's device name
    **[unverified]**.
- The Mac app's Swift helper would watch `~/Downloads` with FSEvents (or a Spotlight query on
  `kMDItemWhereFroms`), read those attributes, and send the same arrivals to the core as the phone
  does, on a network `airdrop` with one conversation per sending device ("AirDrop · <device
  name>"). Reading `~/Downloads` needs the user's consent to the Downloads folder in the Mac's
  privacy settings.
- Quick Share on the Mac has no official receiver from Google besides its Windows app; NearDrop
  (below) is the open-source one. If the user runs NearDrop, its saved files could be picked up the
  same way.

## Open-source implementations

They matter for the Mac later, and on Android only if the system service could be bypassed
without conflict, which it cannot (see [What Android allows](#what-android-allows)).

| Project | Platform | Licence | What it does |
|---|---|---|---|
| [NearDrop](https://github.com/grishka/NearDrop) | macOS | Unlicense | Receives (and, in newer versions, sends) Quick Share over the local Wi-Fi network (mDNS and TCP), not Bluetooth or Wi-Fi Direct. Shows a notification to accept |
| [rquickshare](https://github.com/Martichou/rquickshare) | Linux, macOS | GPL-3.0 | A Rust and Tauri Quick Share client, receiving and sending over the local network |
| Google's Nearby Connections | Android, iOS | Closed (Play services) | The protocol underneath Quick Share: discovery over BLE and mDNS, then upgrades to Wi-Fi LAN, Wi-Fi Direct or hotspot; payloads framed with protobufs over UKEY2 key agreement |

- A Mac receiver would be a separate project: reimplementing the protocol from NearDrop (whose
  Unlicense allows reuse) inside the Swift helper. It is not planned; the AirDrop path above covers
  the Mac's own arrivals.
- `mux` uses none of their code today. rquickshare is GPL-3.0, so nothing would be copied from it.

## Tests

- Go unit tests feed fake folder listings and fake Quick Share notification texts (with made-up
  device names) to the core: one conversation per device, the unknown-device thread, the first-scan
  backfill marked read, files held back until their notification, files removed when they leave the
  folder, and notifications about failed or pending transfers ignored.
- An API test sends a listing through `arrivals.sync` and checks the item's content URI, kind and
  account.
- Shared tests check the network's label, glyph and colour and the arrival actions' visibility. No
  test touches a real phone, folder or notification.
