# Apps

## App identity

The displayed name is **mux**, always lowercase. The [mark](out/brand/mux-mark.svg) is a
rounded lowercase m with a short connection on its left. The [wordmark](out/brand/mux-wordmark.svg)
uses that same m.

Android keeps application ID `io.most.app` and the existing signing identity. Upgrades keep app data,
linked sessions and settings. Existing storage paths, notification routes and backup formats remain
compatible.

## Shared UI

The UI is **Kotlin Compose Multiplatform**: one codebase for Android and for Compose Desktop on
macOS. Every screen is built once:

- the hub list
- the person timeline
- the channel view
- compose
- filters
- login screens
- the merge and split UI

The UI renders what the core returns over the C ABI and forwards user actions to it (see
[core-api.md](core-api.md)).

### Opening on Android

Inbox can paint while the local Core opens. The main screen refreshes its display of the
default phone app and available SIMs after entering the foreground or returning from a role
or permission prompt. These reads run off the UI thread. Only the latest read for the still-open
screen can update the display. Dialing uses Android's current role, permissions and call
accounts when the user places a call.

### Device connection notice

Show a small, non-blocking notice over the main app while the device is offline, including
when it opens already offline. Remove it automatically on recovery. Allow a short network
handover before showing it. The notice uses the platform's network state and sends no
probes, requests, or notifications of its own. Local views and actions remain usable.

Android checks whether the default network has Android-validated internet. With no
validated connection, show **Airplane mode · No internet** when airplane mode is on,
and **No internet connection** otherwise. A validated Wi-Fi connection still clears the
notice in airplane mode. On Mac, the native network path can establish that the device
has no usable network path, so show **No network connection** in that case. Individual
account outages and loss of the local Mac helper have their existing separate statuses.

## macOS app

- The Go core runs in a login-item helper. Closing the window only hides it: mux keeps running
  with its Dock icon, and the Dock icon or opening mux shows the window again. mux and the
  helper quit together: Cmd-Q, the Dock's Quit, a quit sent to mux's bundle ID, logout, restart
  and shutdown stop both. A quit is never cancelled, so logout and shutdown are never held up.
  The helper is never an app of its own, so quit requests for mux always reach the app.
- The one intended exception is **Launch at Login**: with it on, the helper keeps syncing after
  mux quits. Without it, neither runs without the other: while mux runs it starts the helper
  again whenever it cannot reach it, and the helper stops on its own shortly after mux
  disappears without quitting. mux looks for the helper every second for the first minute and
  every 5 seconds after that; **Retry Connection** looks at once.
- A small Swift helper provides iMessage, Contacts.framework, the menu bar and the login item.
- The app uses native menus through Compose Desktop's MenuBar and a native window title bar.
- **Settings → Mux AI → Floating Mux AI** opts in to a control inside the main Mux window.
  The panel uses the active Mux page as context and closes when the window loses focus.
- The Swift helper applies notification policy. The running window process submits eligible
  notifications under Mux’s macOS authorization.
- Finder, the Dock and the app switcher show the white mux launcher mark on a teal tile with transparent padding.

### Desktop preview

The Mac hosts the same Compose App, Hub, search, account setup, thread and composer used
on Android. The desktop shell owns the resizable window, native menus and helper controls.
The shared layout keeps the channel rail and Hub visible beside the selected destination when
the window has room for both panes. The Mac opens its 152 dp sidebar with labels and offers a
button to switch to the 64 dp icon-only view. A thin line separates the inbox from the destination.
On the Mac, the empty destination pane shows the mux mark and a prompt to select a conversation.
The desktop breakpoint leaves room for the full sidebar, inbox and conversation in either sidebar mode.
Wide Android windows, including phone landscape, keep the swipe drawer. Narrow windows keep
the existing single-screen navigation.
Platform adapters provide operating-system services. Android-only controls are hidden
where their capability is unavailable. The Mac and Android link and sync independently.

The Swift host is the single Core owner for the Mac store. It loads the existing C ABI in
its own process and forwards typed JSON calls and events over a private per-user Unix
socket. The host checks the peer user, keeps the socket in a private directory and holds
an exclusive store lock. The login Keychain holds the secret store's data key (see [data-model.md](data-model.md#secrets)). A fresh Mac preview
store uses an independent data directory. The user may enable launch at login from the app.

The Mac app consumes Core events in order through a bounded queue. The reader waits for space
when the app falls behind. On reconnect, the app reports the current window focus to Core.

The Mac offers the Core sign-in flows its host can complete. The shared Accounts screen
and the Core's login gate use the same per-flow policy. Telegram, WhatsApp, Signal,
Discord, LINE, Matrix, XMPP and IRC use their supported QR, phone or interactive fields.
If Discord asks for verification after QR approval, Mux opens its challenge in the attached
temporary browser. The answer continues that QR attempt. The user can request a new QR code
if the attempt ends.
Gmail uses an app password, generic IMAP and POP3 support optional verified SMTP, and
Outlook and Matrix SSO accept the exact return URL from the system browser. GitHub uses
its token or device flow. Google Chat offers the existing explicit paste flow on Mac.
To add a system-browser Google Chat sign-in, a project owner must enable Google Chat API in
a Google Cloud project, configure the consent screen and eligible test users, and register a
Desktop app OAuth client. Mux would need to open Google's authorization page in the system
browser, receive the exact loopback callback with state and PKCE, and store tokens in the
secret store. A Google Chat API connector must use those tokens and request only the scopes
for its supported operations. The current connector uses Google web session cookies.
Messenger, Instagram, X and Reddit can use an isolated web sign-in sheet for their cookie
flows. Slack can link the workspace selected in its isolated browser when sign-in
stays on Slack's domains and Slack accepts its attached browser. Slack also offers Email code
on Mac for workspaces that allow it. If Slack requires a CAPTCHA, external SSO or a
supported standalone browser, Mux explains the limitation. Signing in to Slack in an
external browser does not link it to Mux. LinkedIn offers its own sign-in page in the
attached browser,
followed by Continue on the signed-in feed. Mux uses the session from that window and
the required headers from the feed's own requests. If LinkedIn refuses the embedded
window, the existing email and password flow may work when LinkedIn serves its supported
sign-in form. Mux leaves provider verification and challenges to the user.
In Accounts on Mac, imported Nearby rows retain their archived history and explain that
Bonjour, Bitchat, LocalSend, KDE Connect and Quick Share setup requires mux on Android.
Add account shows the same availability. These rows do not start discovery, pairing or
sign-in. The Android setup for each source stays separate and requires the user's opt-in.

The temporary provider browser opens as a sheet attached to the mux window that starts
sign-in. Native editing shortcuts and WebKit sign-in controls are available in the sheet.
The sheet shows when sign-in is ready and enables Continue only when the connector’s
existing inputs are available for the current provider page. It checks them again on
Continue. Back returns to the previous browser page when available. Cancel or closing
the sheet returns to mux without linking an account. The main Mac sign-in screen has one Cancel
action in its header. Slack displays a failure if the provider reports that the browser
is unsupported.
A Mac sign-in creates its own session. Add Meta sessions individually.

Steam needs a Mac transport. Google Messages pairing is unavailable on Mac. Accounts shows
that limitation in the add-account picker and on imported Google Messages accounts that need
sign-in. The Android phone remains the supported place to pair and send with Google Messages.
Synced Google Messages copies appear as read-only history in **Accounts → Chats** and open their
source device's history settings.
Phone SMS reads texts from Android. The picker and imported Phone SMS rows explain that Mac has no
Phone SMS source. Slack external SSO and Slack email CAPTCHA need their provider-specific
authentication adapters. Mac Contacts, Calendar and iMessage are separate opt-in sources
under Accounts.
Mux refreshes active Mac sources while the app is open. Android device source permissions are separate. A listed flow is not proof that a provider has accepted a live
sign-in on this Mac.

The shared composer uses the exact route selected in the app. Eligible chat, email, reaction,
Tracking and GitHub notifications open Inbox. The alert can name the sender or chat and show a
short preview authorized by Core for the current delivering profile immediately before native
submission. Email previews use the exact message's sender and available subject or unquoted text.
An email with only attachments can show its sender and an attachment label. Attachments and
reactions use plain labels. An authenticated Tracking alert shows
its kind and verified status or reminder. A GitHub alert shows its thread title and the type of
activity without quoting the item body. When All is selected, the profile that owns
delivery still controls eligibility. If another profile owns delivery, the scope has changed,
or Core cannot confirm the preview, the alert stays generic when delivery allows it. Incognito
and helper-only alerts are also generic. macOS controls when the preview is shown, including on
the lock screen. When macOS Show Previews is set to Always, an authorized message, email or
reaction preview can include the exact sender's saved picture. The alert still carries Mux's
app icon. macOS decides where it presents the picture. With other preview settings or no usable
saved picture, the alert follows the usual preview rules. A new request still names the requester
and network and attaches their picture
(see [requests.md](requests.md#notifications)).

Settings → Notifications shows the window process’s native permission and banner status.
**Allow Notifications** requests authorization only when macOS has yet to decide. When permission
is denied or banners are off, the page offers to open macOS Notifications settings. Core stays
available if the notification center cannot initialize. Contacts and Calendar usage descriptions
belong in the application bundle's Info.plist.

The helper routes each eligible alert once over the running window’s existing local connection.
If that connection breaks during routing, Mux does not replay the alert. When the helper runs
alone, native submission requires that macOS authorize the helper itself.

Local diagnostics report the helper’s incoming policy decisions and handoffs separately from the
native submissions and results in whichever process submits them. The native counters include
foreground presentation requests and recent accepted submissions still listed in Notification
Center. A retained entry proves delivery to Notification Center. A foreground presentation
request records what Mux asked macOS to show. The counters reset when their process restarts and
contain no message text or identifiers. A failed permission request records only an allowlisted
system error domain and code when macOS supplies them. Window diagnostics distinguish a missing
preview grant, unavailable preview redemption, previews disabled by macOS, and a preview
submitted to Notification Center. As notifications arrive, the window also records a bounded
summary of those outcomes in the macOS unified log. Each record contains only an email-or-other
class, a fixed outcome and an occurrence count. Diagnosis is available without opening Settings.

Adding Mac Contacts or Calendar shows setup status immediately in Accounts. The Mac app and its helper
carry the hardened-runtime privacy entitlements. Accounts distinguishes a declined grant, a restricted grant,
a failed request, and a local Core connection problem. After granting access in System Settings,
select the source in Accounts to retry. The login item uses the application’s bundle identity.

Mac system sources appear with the other accounts in the usual account order. While a source
is being added, its account row shows setup progress and opens the account detail with retry and
stop controls. When the system account is available it replaces the setup row. The Mux archive
and settings exchange row sits directly below Global settings.

Apple Photos is a Mac-only account. Add it from Accounts to opt in to PhotoKit access, then
browse its indexed photos and videos from the account detail. Mux reads metadata and local
thumbnails. A cloud-only item can appear without a preview. The source has its own index and
leaves Google Photos and Android media alone. Limited access and interrupted scans preserve the
existing index. Browsing requires full Photos access. Removing the account removes its Mux index.

On Apple Silicon, run `out/scripts/build-macos.sh` for a local app bundle and
`out/scripts/smoke-macos.py <path-to-mux.app>` for the offline synthetic smoke test.
Add `--window` to exercise the packaged shared UI in a logged-in graphical session.
For coordinated smoke and archive checks, set `MUX_MACOS_FIXTURE_SCRATCH` to the canonical,
owner-private `out/build/mux-coordinator/scratch` under the primary checkout in your home
directory. The host accepts only a direct, private `mux-test.*` child in that Git-ignored scratch
folder or the legacy `/private/tmp` fixture location for older packages and standalone builds.
Separate source setup, wake recovery and signed distribution are verified before widening
the preview.

### Public Mac downloads

The website links to the versioned macOS release in the [public downloads repository](https://github.com/muxmuxmux/mux/releases).
The Apple Silicon download requires macOS 13 or later. Open the ZIP and move **mux** to
Applications. Each release includes SHA-256 checksums for the download and its corresponding source.

Build from the clean, reviewed source revision with `MUX_MACOS_VERSION` set to the public
version. The [release packaging script](out/scripts/package-macos-release.sh) copies the
finished app to a staging directory. It signs the app, bundled runtime and helpers with Developer
ID, uses Apple notarization, staples the app, and rechecks the extracted public ZIP. The Mac
bundle includes the complete pinned Mustache license under Contents/Resources/licenses. The
signing check verifies the bundled bytes. Public Mac packaging rejects bundled GGUF model
weights. Mux AI local providers use explicit selection and downloads, and can reuse an
existing verified model after selection. Run the
offline packaged-host smoke test and verify first launch in a clean graphical session before
publishing. The local updater continues following its reviewed local source ref.

The **Release Mux** dispatch calls the [macOS packaging workflow](.github/workflows/release-macos.yml)
with the selected signed commit on private main. For signing, place the Developer ID
identity and the Apple notary credentials in that repository's `macos-release` GitHub Actions
environment. It expects `APPLE_CERTIFICATE` (base64 PKCS#12), `APPLE_CERTIFICATE_PASSWORD`,
`APPLE_SIGNING_IDENTITY`, `APPLE_ID`, `APPLE_PASSWORD` (an app-specific password), and
`APPLE_TEAM_ID`. The runner imports the certificate and creates a notary profile in a
temporary Keychain. A local release can use its existing Developer ID identity and an authorized
notarytool profile. Publish the verified ZIP and checksum to the public repository alongside
the approved matching source distribution and licensing information, then link that release
from the website.

### Local Mac updates

The local updater follows the reviewed commit in `refs/mux/desktop-release`. Promotion is
explicit. The updater does not fetch, build a working tree, or publish an artifact. A user
LaunchAgent builds and verifies each promoted revision in a disposable detached checkout.
It stages the verified bundle while mux is open and waits for both the app and its helper
to exit before atomically swapping `/Applications/mux.app`. While it waits, each check only looks
at whether they are still running. It verifies the installed and staged bundles again once they
have exited. The previous verified bundle
is kept in `/Applications/.mux-local-update/rollback.app`. App data and Keychain identifiers
stay in place. Quit the app and pause the helper to apply a pending build.

The local updater remembers the signing mode of a verified baseline. With Developer ID,
each update must use the same team and satisfy the enrolled application and helper signing
requirements. The updater looks up the signing identity in the Mac's Keychain and uses the same
[signing script](out/scripts/sign-macos-developer-id.sh) as the public package. Ad hoc
baselines can continue using ad hoc builds.

To switch a configured ad hoc installation, quit mux and pause the helper, then run
`update-macos.py adopt-developer-id SIGNED_SHA /path/to/the/verified/mux.app` with the
Developer ID–signed replacement. The updater checks the signed source and schema, swaps the
verified bundle, updates its receipt, and keeps the previous bundle for rollback. The first
launch under Developer ID may ask the user to allow **mux-host** to read the existing Keychain
item. Select **Always Allow** for the verified app if macOS offers it. Later releases use the
same signing requirement. The updater leaves the Keychain item, data, and login item settings
to macOS and the user.

For a coordinated package that has already passed release verification, request the
ordinary update from its clean, signed checkout with `update-macos.py request
--staged-bundle /path/to/mux.app`. The updater checks the installed baseline, the
packaged Core revision and enrolled signer, the Store and Graph migration sources,
and the fresh offline database and SQLite dependency fingerprints before promoting
the staged bundle. It reuses the ordinary atomic swap and previous-bundle rollback
once the app and helper have stopped. An equivalent-schema update needs neither a
second build nor a cold copy of the live data.

If the ordinary updater still names an older release after a successful coordinated
protected install, run `update-macos.py reconcile-protected /path/to/verified-installed.json`
from the primary checkout. It verifies the completed pair, the signed installed
app and its protected predecessor, and both offline schema proofs. It then records
the installed release for ordinary updates without swapping or stopping the app.

A change to the Store or Graph migration definitions, the fresh offline schema, or the
packaged SQLite dependency requires the manual release procedure. The operator takes a protected cold snapshot, rehearses the upgrade
on a copy and verifies the resulting schema before adopting the new baseline.

The coordinated protected cutover calls `Updater.finalize_protected_install` after verifying the
installed signature and Core revision, startup, and the live Store and Graph. The call writes the
terminal installation receipt and records the completed rollback pair while the release lease and
updater lock are held. The coordinated release stores new protected pairs under the primary
checkout's ignored `out/build/mux-coordinator/recovery/macos-protected/`. That directory must be
owner-private and on the application volume for the atomic exchange. The existing ordinary and
historical rollback paths remain available for their existing receipts. The finalizer keeps the immediate previous bundle and a second independently verified
bundle with matching Store and Graph schema fingerprints and SQLite dependencies. It may retire
older managed bundles of that baseline or exact copies of retained bundles. It leaves the ordinary
rollback slot, databases and sidecars, cold snapshots, updater files, and release evidence in place.
The updater logs the before and after free-space readings. Slots without completion evidence and
bundles whose identity, containment, or use is uncertain require operator review.
Keep recovery clones on the application volume. File allocations reported across
APFS clones can include shared blocks. Use the volume's available bytes for build
admission and measure the change after an authorized retirement to report reclaimed space.

The installer verifies that the installed bundle matches a signed source release before
enabling updates. See [the operator commands](out/scripts/update-macos.py). The
updater logs in `~/Library/Application Support/mux-desktop-updater/update.log`.
An unchanged release skips the build. A failed revision stays paused until it is promoted
again or replaced by a reviewed successor.

## Network marks

The app shows each network's mark to say which network a message or chat is on, the way unified
inboxes do. The one-colour marks use the pinned CC0 Simple Icons paths where available.
Slack uses the official octothorpe, LinkedIn uses the official tile with transparent letters,
and Quick Share uses the opposing arrows from its launch mark. Bitchat uses the BIT lettering
from its public-domain app artwork. KDE Connect uses the standalone KDE gear. The shared UI
tints the marks with the current theme and Android notification icons use the same geometry
as a white mask. Colour network icons use the brand artwork where available (see
[Network branding](views.md#network-branding)). Instagram's and Telegram's gradients are taken
from their official brand files. Outlook's owner's marks are not in Simple Icons and its
official logo is not bundled, so Outlook keeps the app's own glyph in both styles. The trademarks belong to their owners; `mux` is not
affiliated with or endorsed by them, and uses the marks only to identify the networks. The app
icon is mux's own mark. `out/NOTICE` records the sources, licences and this
disclaimer.

## Android app

- The Go core runs inside a foreground service that holds every socket, IMAP IDLE included.
- The foreground service uses the `specialUse` or `remoteMessaging` type, never `dataSync`, which
  Android 15 caps at 6 hours a day. While Bitchat runs in Always mode it adds the
  `connectedDevice` type (see [bitchat.md](bitchat.md#permissions)). While KDE Connect runs, the
  app holds a Wi-Fi multicast lock (see [kdeconnect.md](kdeconnect.md#android)).
- The app asks for a battery-optimization exemption during onboarding and shows any failing
  background check inline on Accounts (see
  [login-and-health.md](login-and-health.md#background-checks-android)).
- Notifications use MessagingStyle, one notification per conversation (see Android notifications
  below).
- Signed Android APKs can be installed directly. All release channels use the same displayed name
  and launcher mark.
- The app is sideloaded for personal use, so Play Store policy does not constrain it.
- The C++ runtime is linked statically into `libmost.so`, so the APK ships no `libc++_shared.so`
  (see [chat-networks.md](chat-networks.md#building-connectors)).
- The launcher icon shows the mux mark in white on a deep teal background. It shows no third-party
  brand.
  - The adaptive icon has a vector foreground and a monochrome layer for themed icons.
  - Legacy and round launcher assets and Mux's general notification icon use the same mark.
- Google Messages pairs on the phone only when gmessages runs there (see
  [chat-networks.md](chat-networks.md)).
- Quick Share arrivals (see [nearby-share.md](nearby-share.md)) read one folder through a
  persisted Storage Access Framework grant, and optionally Quick Share's own notifications through
  a `NotificationListenerService` that ignores every other app's notifications.

### Device-local calendar creation

An explicitly approved local calendar creation uses Android's Calendar Provider with the existing
calendar read and write permissions. Mux creates a writable, visible calendar in its own `LOCAL`
account for the active profile. This calendar belongs to this phone. The action creates no calendar
on a connected Google, iCloud, or other remote account.

Mux gives each reviewed operation a stable provider name and checks the recorded ID, account, owner,
title, access, and visibility before reporting success. The normal phone Calendar sync must also
confirm the new source. If that verification is incomplete, Mux reports the uncertainty. A retry of
the same approved operation can verify the existing row without creating another calendar.

### F-Droid Android build

The F-Droid edition of **mux** uses the same on-device inbox and Android application ID.
It uses ZXing for camera QR scanning and the app's own Bonjour glyph. Photo cropping remains
manual, with no automatic face suggestions. Speech transcription uses Whisper, and on-device
translation is limited to the included OPUS-MT language pairs. The LINE connector is omitted.
Talk mode reads with the system voices, without mux voices or friends' voices, and F-Droid
itself delivers updates.

The build recipe and publication gates are tracked in [F-Droid readiness](plan/fdroid-readiness.md).

### Direct Android updates

The sideloaded direct edition (`io.most.app` built without `muxPlay` or `muxFdroid`) updates itself
from the public GitHub release. The Play edition updates through Play and the F-Droid edition
through F-Droid; neither has the checker, the install permission or any of its UI.

- **Updates from a developer build.** A debuggable Direct build with the approved Mux
  package and current Direct signing certificate can check for and download a newer public
  GitHub release. **Install GitHub release** in Settings → About is an explicit switch to
  the public build and requires Android's confirmation. This switch never happens automatically.
  The update preserves app data. Android keeps `run-as` file access and protected snapshots
  limited to debuggable builds. Other developer builds leave the public checker off.
- **Managed updates over ADB.** The public Direct edition can be enrolled with a trusted
  update computer in Settings → About. This is off by default and the owner can remove the
  computer to prevent new grants. GitHub updates continue. Mux reports only the readiness
  for an exact authenticated routine update. See [routine handset upgrades](android-release.md#managed-updates-from-the-public-build).
- **When it checks.** When the app starts, and then at most every 6 hours, on the foreground
  service's shared 15-minute periodic tick; it adds no alarm or wake of its own. **Automatically
  check for updates** (Settings → About, on by default, a local setting) turns the automatic checks
  off; **Check for updates** always checks at once.
- **The feed.** `https://github.com/muxmuxmux/mux/releases/latest/download/release-manifest.json`
  (see [the release manifest](android-release.md#update-feed)). mux ignores unknown fields. It offers
  an update only when `androidPackage` is the installed package, `androidVariant` is `release`,
  `androidSigningCertSha256` is the installed app's signing certificate, the manifest lists a
  SHA-256 for `mux-android-arm64.apk`, and `androidVersionCode` is greater than the installed
  version code. An equal or older code means up to date. An update installed over authorized ADB
  changes that same installed code. The next in-app check discards an equal or older cached APK.
- **Download.** The APK comes from the same release's tag,
  `https://github.com/muxmuxmux/mux/releases/download/v<version>/mux-android-arm64.apk`, into the
  app's cache. On an unmetered network it downloads automatically after a check finds the update.
  On a metered network it checks but does not download; the card offers **Download (uses mobile
  data)** and the user decides.
- **Verification.** Before offering Install, mux checks that the file's SHA-256 equals the
  manifest's, and that the APK, read with `PackageManager.getPackageArchiveInfo`, has the installed
  package name and the manifest's newer version code, is not debuggable, is signed by the manifest's
  certificate, and has the installed app's current signing certificate as its signer or in its
  signing lineage. Any mismatch deletes the file and shows the reason; Install is never offered.
- **Install.** **Install** hands the verified file to a `PackageInstaller` session. Android shows
  its own confirmation and enforces the same signing key. The direct edition alone declares
  `REQUEST_INSTALL_PACKAGES`; the first install may ask the user to allow mux to install apps. The
  APK is deleted after the install finishes, fails or is cancelled, and when a newer version is
  installed.
- **Automatic installs.** On a public Direct build on Android 12 (API 31) and later, with
  **Install updates automatically** on (Settings → About, under the automatic check switch, on by default, a local setting), a
  verified update installs without a prompt. The periodic tick that checks also tries the install,
  and every check above runs again first. The session sets
  `setRequireUserAction(USER_ACTION_NOT_REQUIRED)`, and the direct edition alone also declares
  `UPDATE_PACKAGES_WITHOUT_USER_ACTION`. Android honours this only for an installer it lets
  install apps. The app being installed must also target a recent enough API level: 29 on Android 12, 30
  on 13, 31 on 14, 33 on 15, 34 on 16 and 35 on the release after. The direct edition targets 35,
  and this floor must be rechecked whenever Android raises it. mux never requests update ownership
  (`setRequestUpdateOwnership`): Android applies it only to a first install, and mux only ever
  updates itself. With the switch off, below Android 12, or after **Not now**, the card and the
  Install tap stay as above.
- **The first update after a browser install** needs the user once. Verified on Android 15 (API
  35) with release-signed test builds first installed from a browser:
  1. Until the user allows mux to install apps, no automatic attempt is made. The card's one line
     reads "The first update needs your OK: tap Install, allow mux to install apps, then confirm.
     Later updates install by themselves."
  2. **Install** opens Android's "Install unknown apps" setting for mux. Back in mux, the card
     reads only "Allow mux to install apps, then tap Install again".
  3. **Install** again shows Android's own "Do you want to update this app?". **Update** installs
     it, and mux becomes the app's installer of record.
  
  The next update installs with no prompt, as above.
- **When it installs.** Installing restarts mux, so the install waits for a later tick while any of
  these holds:
  - a call is active (the phone's audio is in a call mode, Telecom reports a call, or mux is the
    in-call screen);
  - a send this Core process started is still pending or retrying, or a Blast route or scheduled
    send is being dispatched (`outbound.in_flight` in the [Core API](core-api.md)). An uncertain
    or failed send is already settled and does not hold the update. A queued Blast route survives
    the restart and does not hold it either. When Core cannot answer, the install waits;
  - a Google Photos import, a backup or data archive, a settings exchange, or an account export is
    running;
  - a voice note or Talk is in progress, or Android reports audio being recorded;
  - mux is on screen with the screen on and has had input in the last 5 minutes.
  
  It goes ahead with the screen off, with another app in front, or with mux idle on screen. The
  card says "Installs by itself when mux is idle" and names what it is waiting for.
- **When Android still asks.** Android can still report `STATUS_PENDING_USER_ACTION` with the
  permission granted, for example after a change to its rules. In that case mux opens no screen
  and abandons the session. The card stays with **Install** and the line "Android asked to confirm
  this update. Tap Install." That version is not tried automatically again, and the tap installs it
  with Android's confirmation as above. The card always shows a single current instruction. An
  error line, such as the request to allow installing apps, replaces it.
- **After an automatic install.** Android restarts mux on the new version. mux then posts one quiet
  notification, "mux updated to vX.Y.Z", on its silent **App updates** channel, and tapping it
  opens the release page. A tapped install posts none.
- **Release notes.** The card shows the GitHub release's body for that tag
  (`https://api.github.com/repos/muxmuxmux/mux/releases/tags/v<version>`) when it can be read, and
  otherwise a link to the release page.

### Changelog

**More → Changelog** opens the same offline release history on Android and Mac. Releases appear
newest first, with short notes and a calendar date beside each version when the date is known.
Archived entries show their recorded build date and the archived-build label. When a recorded release
lacks reliable detail, its entry says that notes are unavailable.

One **NEW** divider separates releases added since the last visit from older ones. The divider stays
in place during that visit. On the first visit, or when caught up, the changelog shows releases
without a divider. After the newest release is visible, save its version for this installation.
Older builds and an unavailable catalog cannot move that version backward. The marker survives
restarts, upgrades and profile switches on this installation.

When preparing a release, prepend one version entry to the shared
[`MuxReleaseNotes.kt`](out/app/shared/src/commonMain/kotlin/io/most/shared/MuxReleaseNotes.kt) catalog.
Use the same app version as the two-platform release, its verified calendar date as `YYYY-MM-DD`,
and one to three short descriptions of changes people can see or use. Put verification steps in the
release evidence.

### Background connection (Android)

- The foreground service starts with the app, after the phone boots and after the app is updated.
  It posts its notification immediately and opens or waits for Core on a worker. The Inbox and
  Android input stay responsive while startup prepares the local Store.
- Its ongoing notification summarizes configured connections on this phone. Expand it for network
  and provider totals, including multiple accounts for one provider. It distinguishes connected,
  connecting, offline, needs attention, and unavailable status. On-device sources report when they
  are available. It shows a startup status until Core can answer and excludes imported and paired
  history. The public lock screen version and the Incognito version show generic service text.
  No account names or message content appear. The notification follows existing connection
  changes, with no polling, and keeps the background MCP stop action when available.
- When the phone's network changes, when it leaves Doze and when the screen turns on, the core sends
  a keepalive on each chat connection that can take one (WhatsApp, Messenger's encrypted chat,
  Signal's `/v1/keepalive` (see [chat-networks.md](chat-networks.md#signal-p1)) and Telegram's plain
  ping; see [chat-networks.md](chat-networks.md#telegram-keepalive)); Matrix's check
  interrupts its waiting long-poll so the next sync runs at once (see
  [matrix.md](matrix.md#sync-and-battery)). A short wake
  lock keeps the phone awake while the check runs.
- A keepalive that goes unanswered reconnects that connection only if it has been connected for at
  least 15 seconds. A connection that is connecting or has just reconnected, as after a network
  change, is left to the network's own reconnect, so the two never race.
- Reconnecting is serialized per account: while one reconnect runs, another request for the same
  account does nothing. WhatsApp and Messenger's encrypted chat reconnect their own socket; any
  other reconnect loads a fresh client and connects it, because a client that was disconnected
  cannot always connect again (Telegram's cannot).
- A connection that ends in an error that is not about signing in (`UNKNOWN_ERROR`) is reconnected
  automatically after 10 s, 30 s, 2 min, 5 min and then every 10 min, until it connects. A
  sign-in error (`BAD_CREDENTIALS`, `LOGGED_OUT`) waits for the user to log in again.
- The app also reports the last unlock (`ACTION_USER_PRESENT`), Do Not Disturb changes, the
  battery level, whether the network is metered and which message notification channels are off,
  for the wake policy (see [battery.md](battery.md#inputs)).
- The core writes the phone's state (screen, Doze, power saving, charging, network) to the
  diagnostic log each time it changes, so a dropped connection can be matched to what the phone was
  doing (see [login-and-health.md](login-and-health.md)).
- Each dropped connection is logged at info with what the phone was doing.

### Android notifications

- Each conversation with unread messages has one MessagingStyle notification, which lists its recent
  messages with each sender's name and picture. A group shows its title and picture.
- The first eligible message in a burst can sound immediately. Further messages and photos for the
  same conversation and owning profile update the notification quietly while arrivals are less than
  five seconds apart. After a five-second gap or when the conversation is read, the next eligible
  message can alert again. Other conversations alert independently.
- An eligible reaction to your message uses that same conversation notification and its delivery
  settings. The line describes the reaction and item kind, with a generic count on a lock screen
  that hides sensitive content. Tapping opens the original chat.
- **Email** threads are MessagingStyle conversations with their senders, laid out like Gmail's (see
  [email.md](email.md#notifications)): each email is a message from its sender, with the subject at regular weight
  and, on the newest, the body. As conversations, they show the sender's picture in the icon slot,
  never the app's icon. Everything else stays as for a chat.
- Each source (WhatsApp, Telegram, Messenger, Instagram, Google Messages, Signal, LINE, Google Chat, each email source) has its own
  notification channel, so its sound and importance are set in Android's settings per source. A
  network with several accounts has one channel per account (see
  [login-and-health.md](login-and-health.md#several-accounts-per-network)).
- Every message channel (per source, per account, per profile, Global) and the Reminders channel
  alert: high importance, the default sound and the default vibration, so a message is noticed with
  the phone on vibrate. Facebook Marketplace chats use the Messenger channel like any Messenger chat.
- Android keeps a channel's settings once it exists, so channels made before vibration was on are
  replaced once, at start: each old `messages_…` channel becomes a `msg2_…` channel (and
  `reminders` becomes `reminders2`) with the same name and group, keeping the importance and sound
  the user chose, with vibration on; the old channel is then deleted.
- Message notifications are grouped under one summary, so many conversations collapse into one
  stack.
- Each notification has two actions:
  - **Reply** sends the text the user typed inline, only when the user taps send. Nothing is ever
    sent automatically. The sent reply then shows in the notification, or why it failed.
    - Its choices are the learned suggestions that clear the confidence threshold, at most 5. When
      there are none, it has no choices, so the system's own smart replies can show instead (System
      UI shows an app's choices in place of generated ones, not both); contextual actions may show
      either way. **System suggestions in notifications** turns the system's off (see
      [suggested-replies.md](suggested-replies.md#system-suggestions-android)). A choice is sent
      only when the user taps it, like typed text.
    - In Incognito, the Reply action says **Reply · sends a read receipt** when the connector
      supports receipts. The send has to succeed before this can release the earlier receipt.
  - **Mark read** clears the local mark and dismisses the notification. Incognito receipt
    suppression also applies to this action.
- A notification is dismissed when the conversation is read, in `mux` or on another device.
- **Multi-send failures** post one notification for each definite, retryable
  attempt, following the Chat or Email notification switch. A new failure after a retry can post
  again. The lock screen shows a generic failure without the person, account or message.
  Tapping opens the person's conversation in the original profile. **Retry** requires an unlocked
  device and puts only that exact attempt back in the queue. When it queues or becomes unavailable,
  its notification goes away. No action is taken after a stale tap or an uncertain delivery.
- **Tapping** a message, reminder or call notification opens its conversation on top of whatever
  `mux` shows, whether `mux` was open, in the background or not running; tapping it again does
  not open a second copy. A summary opens the hub in the summary's profile. The conversation's
  launcher shortcut opens it the same way.
- **Sharing to mux:** `mux` accepts text, links, images, videos, audio and files from any app.
  It opens the chooser described in [views.md](views.md#sharing-to-mux). It also publishes
  **Direct Share** targets through sharing shortcuts, declared with a `<share-target>` in
  `shortcuts.xml`:
  - The targets are the active profile's chats and people, ranked by recent activity together
    with how often the user opened or shared to them in `mux` during the last 30 days. Usage counts
    are kept on the device only.
  - A one-to-one chat with a person is published as that person. The person's target opens their
    person view on its default route. A group or other chat is published as that exact chat.
  - Each target uses the name and picture the app shows for it (see **Avatars** below). This
    includes the member collage for a group without its own photo.
  - Left out: hidden and blocked people, archived chats, chats set to **Always use Incognito**
    (a chat kept discreet does not appear in other apps' share sheets), and chats nothing can be
    sent to from `mux`. Global Incognito does not change the targets, because it governs receipts
    and typing, not where a chat is listed.
  - At most eight targets are published, fewer if Android allows fewer shortcuts. Notification
    conversation shortcuts are separate and keep their own slots.
  - The targets refresh when the app starts, when the active profile changes, and as chats change,
    at most once a minute. Switching the profile replaces the previous profile's targets.
  - Sharing to a target, from Direct Share or from the chooser, reports the shortcut as used, so
    Android can rank it.
  - Tapping a target as a launcher shortcut opens its chat or person view.
- **Pictures:** an incoming photo, sticker or GIF shows inline in its message. A GIF or a video
  shows its first frame. The picture is a downscaled copy (at most 1024 pixels on its long side) of
  the stored file, kept in the app's cache and shared with System UI through the app's
  FileProvider, read-only. A voice note shows "Voice message" and a file shows "File: <name>". If
  a picture cannot be read, the message shows its text label instead.
- **Lock screen:** every message notification has a public version for a secure lock screen that
  hides sensitive content. It names only the network and the number of new messages, with no
  sender, text or picture; Android's lock-screen settings decide which version is shown.
- **Network icon:** messages, calls, codes, requests, send failures and provider-specific imports
  use the source's monochrome glyph as their Android small icon, including in any redacted version.
  A stack of conversations or a quiet-hours or profile summary uses the source glyph when all its
  entries have the same known source. Mux's general icon identifies mixed-source stacks and
  notifications without a distinct source. Android keeps Mux as the posting app and can show its
  app icon in compact lock-screen views. The vector drawables are generated from the app's glyph
  set by `out/scripts/gen-network-icons.py`.
- **Avatars:** the sender's picture is the one the app shows for them: their chosen, contact or
  network photo, else their sender logo (see [sender-logos.md](sender-logos.md#picture-priority)),
  else the app's letter avatar: the first letter (a phone number's last 3 digits, see
  [views.md](views.md#hub-list)) in bold on the theme's secondary container colour,
  as the in-app avatar draws it, in the phone's light or dark theme. For a one-to-one chat, use the
  newest incoming sender's picture for the sender, conversation shortcut, and private large icon.
  If that picture cannot be loaded, try the chat's picture before using the letter. A one-time
  code's notification shows its sender's picture too, and a
  request's notification shows the requester's (see [requests.md](requests.md#notifications)).
  For conversations with multiple member pictures in the app, the private notification and
  conversation shortcut show the same arrangement of up to four members. A chosen conversation
  photo takes precedence. Member photos come from local storage and a missing photo uses that
  member's letter. Each message keeps its sender's own picture. The public lock-screen version
  stays free of pictures. When the private stack summary shows a single eligible conversation,
  it uses the same collage. Summaries of several conversations use a generic picture.
- The sender's picture and a group's picture carry
  the network's icon as a badge at the lower right, like the hub's avatars, following the network
  icon setting (see [views.md](views.md#network-branding)). With colour icons on, the badge is the
  colour icon: the brand's mark on its brand colour, gradient or white, as in the app. With
  one-colour icons, or for the generic glyph, it is the dark glyph in a light grey circle. The badge
  has a thin transparent ring separating it from the picture. The service reads the setting when it
  starts, so notifications posted after a boot follow it before the app is opened, and follows a
  change at once; a notification already shown keeps its badge until it is posted again.
- **Profiles** (see [views.md](views.md#profiles)): the profile that owns a notification (see
  [chat-networks.md](chat-networks.md#profiles-and-notifications)) decides how it is shown.
  - Each custom profile has its own notification **channel group**, named after the profile, with one
    channel, "<Profile> messages". Its notifications post there, so Android's settings can turn a
    whole profile off or give it its own sound. Renaming a profile renames them; deleting it deletes
    them. Global keeps the per-source channels above.
  - Each custom profile's notifications stack under their own **summary**, with the profile in the
    header. Global has its own stack. The stack summary follows the conversation notifications
    Android reports for that group. With one conversation, it shows the child's title and available
    text and opens the same chat or Blast. With several, it shows the conversation count and opens
    the profile's hub. The lock-screen version hides conversation titles and text when Android
    hides sensitive content.
  - The small icon stays the network's glyph. The header text names the profile before the network
    ("Work · WhatsApp"), and the notification's accent colour is the profile's colour. **[unverified
    on One UI]** whether Samsung shows the accent colour for conversation notifications; the header
    text names the profile either way. Global's notifications carry Global's name and colour in the
    same way while the user has a custom profile; without one they look as before profiles.
  - A message delivered **silently** is posted on the same channel with no sound, vibration or
    heads-up. A held message is not posted, but is kept in the conversation's notification, so the
    next message that does notify shows it too.
  - A **summary** the core announces is posted as one notification in the profile's stack: "Work · 12
    messages in 5 chats", with a line per chat, the latest first. Tapping it opens the hub with
    that profile active.
  - Calls keep the "Calls" channel and reminders the "Reminders" channel.
- The app tells the core the phone's time zone at start and when it changes, for schedules.
- The core decides which messages notify, the same way for every delivery path (see
  [chat-networks.md](chat-networks.md#notifications)). The app shows a notification for each one,
  except for the conversation open on screen.
- **One-time codes** (see [views.md](views.md#one-time-codes)):
  - The conversation notification shows the fresh code and its issuer with the original network
    icon, channel and profile stack. Mute, quiet delivery, held summaries and the open-chat rule
    apply. There is no separate notification or overlay on Android.
  - **Copy code** and **Not a code** are Android notification actions. Copy opens a translucent,
    focused activity to copy the exact fresh code and return to the previous app. It marks the
    clipboard entry sensitive. **Not a code** opens the rule choices and, if saved, removes the
    code and its actions while leaving the source message in the notification.
  - A code expires without marking the message read. While Mux is running, the original
    notification remains with the code removed. Android expires a code-bearing notification as
    a safeguard if Mux cannot update it. The public lock-screen version and notification stack
    preview hide the code. Copy from the lock screen requires an unlocked phone.
  - With **Copy codes automatically** on, Mux tries to copy a high-confidence code when its
    Android window is focused and the phone is unlocked. The notification says **Copied** only
    after Android reports the new sensitive clipboard entry. If automatic copy is unavailable,
    use **Copy code**. Android 13 and later confirm a copy themselves. Android 10–12 get a short
    confirmation.

- **Live Updates** (see [tracking.md](tracking.md#android-live-updates)): deliveries, flights and
  scheduled rides post on the silent "Live updates" channel, one ongoing notification per tracking
  chat, promoted on Android 16 and later when Android allows it.
- **Google Photos import** (see [google-photos.md](google-photos.md#the-import-notification)): while
  an export is downloaded or read, one ongoing progress notification on its own "Google Photos
  import" channel (low importance, silent, alerting once): "Importing Google Photos", "Part 2 of 6 ·
  1.4 of 50 GB · 1,240 photos", with **Stop**. Its waiting, sign-in and error states and the final
  "Imported · …" are dismissible. It is a standard progress notification, not a promoted Live
  Update.

### Reminders and alarms (Android)

- The core tells the app its next exact due time: the earliest snooze, send-later message,
  connection keepalive (every 60 s to 10 min while a connection needs one, as the wake policy sets;
  see [battery.md](battery.md) and [chat-networks.md](chat-networks.md#telegram-keepalive)) or other due work. Polls never count (see
  [architecture.md](architecture.md#timers-and-wake-ups)). The app sets an exact alarm
  for it with `AlarmManager.setExactAndAllowWhileIdle`. The receiver hands the timer pass to
  Android's JobScheduler and returns promptly. It starts the foreground service for notifications
  and connections if the service is not already running with Core open. The timer job asks Core
  to fire due work and re-arms the next wake. An overdue exact wake during Core startup stays
  with the persisted job for Android to retry with backoff. When Core becomes ready, its timer
  loop processes due work and publishes the next wake. A fresh alarm or clock change can request
  a new tick without waiting for the backed-off job. Android may defer the job under resource or
  quota limits. When the core marks the wake-up not exact (a stretched
  connection check; see [battery.md](battery.md#alarms-on-android)), the app sets an inexact
  `setAndAllowWhileIdle` alarm instead.
- The app holds `USE_EXACT_ALARM` (Android 13 and later) and `SCHEDULE_EXACT_ALARM` on Android 12.
  If exact alarms are not allowed, it falls back to an inexact alarm that is still allowed in Doze,
  and Settings → Notifications shows an **Exact alarms** row warning that snoozes, send later,
  reminders and mux's scheduled follow-ups may come late (see [views.md](views.md#notification-settings)). When Android allows
  exact alarms again, the app sets the alarm again as exact.
- After a reboot or an app update, a receiver for `BOOT_COMPLETED` and `MY_PACKAGE_REPLACED` starts
  the service; the service asks the core for its next due time and sets the alarm, and the core
  fires what came due while the phone was off. If Android refuses to start the service, the
  receiver hands the timer pass to the same job.
- The alarm is set for an absolute time, so a time zone change does not move it. When the clock is
  set (`TIME_SET`) or the time zone changes, the app asks the core to fire what is now due and sets
  the alarm again for the core's next due time.
- A snooze that comes due posts a notification on the "Reminders" channel, naming the chat
  ("Snoozed: <chat>"). A snoozed chat with one source uses its network glyph. An event reminder
  uses its calendar account's glyph, or a calendar symbol if the account has no mark. Tapping
  opens the chat or event.
- The same mechanism serves the core's other exact schedules.

### Android incoming calls

- **Cellular calls** ring in `mux` only while it is the phone app (see
  [phone.md](phone.md#in-call-screen)). They use the same ringing screen as chat networks' calls,
  with **Answer** and **Decline** acting on the cellular call itself, from the user's tap.
- When a call rings (see [chat-networks.md](chat-networks.md#incoming-calls-p1)) and its alert is on,
  the app rings like a phone app, whether or not the network's own app is installed. The user may
  have that app's notifications muted; the account's **Incoming calls** switch is how to keep two
  apps from ringing.
- The alert is a CallStyle incoming-call notification on the "Calls" channel, opening full screen
  over the lock screen. It shows the caller's name and picture, "WhatsApp video call" or "Telegram
  voice call", and the account's name when the user has several on that network. The notification's
  line under the app name names the profile, network and account.
  - **Answer** (on the notification and the full-screen view) stops `mux`'s ring and opens the
    network's own app at the caller's chat, where the call is still ringing and is answered. When
    the app is not installed, Answer is **Open chat**, the conversation in `mux`, and the screen
    says the call cannot be answered on this phone.
  - **Decline** only stops `mux`'s ring. It never sends a decline: the call keeps ringing in the
    network's app and on the caller's side until it ends.
- A call delivered silently (outside a profile's schedule) posts the same notification on the silent
  "Calls delivered silently" channel, without the full-screen view.
- The alert is withdrawn after 60 seconds, or when a missed-call or ended item arrives in that
  conversation.
- **Do Not Disturb:** the notification is in Android's call category with the caller as a person,
  with a `tel:` address when the caller's phone number is known, so Do Not Disturb's call rules
  ("calls from starred contacts", repeat callers) decide whether it rings.
- Answer deep-links to the caller's chat in the native app, and falls back to opening the app:

| App | Package | Deep link |
|---|---|---|
| WhatsApp | `com.whatsapp`, then `com.whatsapp.w4b` | `https://wa.me/<phone>`, when the caller's phone number is known |
| Telegram | `org.telegram.messenger` | `tg://openmessage?user_id=<id>` **[unverified]** |
| Messenger | `com.facebook.orca` | `fb-messenger://user/<id>` **[unverified]** |
| Signal | `org.thoughtcrime.securesms` | none: opens the app, which shows the ringing call |
| Discord | `com.discord` | none: opens the app, which shows the ringing call |

- A group call opens the native app itself, because none of these apps has a public deep link to a
  group chat by its id. A Matrix call opens the chat in `mux`; a Matrix client answers it.
- The app declares these packages in `<queries>`, which Android 11 and later require before an app
  can see whether another app is installed.
- **Full-screen intents:** a CallStyle notification needs a full-screen intent, or a foreground
  service tied to the call. On Android 14 and later, `USE_FULL_SCREEN_INTENT` is granted by default
  only to calling and alarm apps installed from Google Play; a sideloaded app keeps it unless the
  user turns it off **[unverified on One UI]**. The app checks
  `NotificationManager.canUseFullScreenIntent()`. When it is off, the call shows as a heads-up
  notification with **Answer** and **Dismiss** instead, and Accounts shows a warning row linking to
  the "Full-screen notifications" setting (see
  [login-and-health.md](login-and-health.md#background-checks-android)).
- The Play edition keeps `USE_FULL_SCREEN_INTENT` and `READ_CALL_LOG` under its Play Console
  declarations: a calling app for incoming calls, and the default phone handler for call history.
- `mux` is not the phone's default dialer and does not screen calls: cellular calls ring in the
  phone's own dialer, and `mux` records them from the call history (see [phone.md](phone.md)).

### macOS incoming calls

- A ringing call whose alert is on posts a notification naming the caller and "WhatsApp video
  call" (or the network and kind), with **Answer**. Answer opens the network's Mac app when it is
  installed (WhatsApp, Telegram, Messenger, Signal, Discord), else `mux`; the call is answered there.
  Dismissing the notification only clears it.

## On-device language tools

Voice-note transcription and translation (see
[views.md](views.md#voice-notes-and-translation)) run entirely on the device. Message text and audio
never leave it for these features; the only network traffic is the one-time model downloads the user
taps.

### Transcription: whisper.cpp

- The engine is **whisper.cpp** (pinned in `deps.lock`), built from source into the app as a JNI
  library, `libmost_whisper.so`, with a **multilingual** Whisper model: `ggml-base-q5_1` (about
  60 MB) or `ggml-small-q5_1` (about 190 MB), downloaded on the user's tap from the whisper.cpp model
  repository on Hugging Face, checked against its pinned SHA-256 and stored in the app's private
  files.
- On Android, **Settings → Messaging → Voice and translation** offers **Fast English (FUTO)** for
  the voice composer and Talk. Mux downloads FUTO Keyboard's English-39 weights only when requested,
  verifies the pinned byte count and SHA-256, and keeps the model in private app files. The model is
  English-only. After downloading it, the user can select it or keep using their multilingual model.
  Switching or deleting the dictation model leaves the voice-note model and transcription languages
  alone. The FUTO weights are the same [Apache-2.0 ACFT tiny.en model](https://huggingface.co/futo-org/acft-whisper-tiny.en)
  that FUTO [publishes for whisper.cpp](https://github.com/futo-org/whisper-acft).
- The voice note's stored media (Opus in Ogg, AAC or AMR, depending on the network) is decoded with
  the platform's media decoders to 16 kHz mono PCM, then transcribed in one pass on a background
  thread.
- The composer's voice panel (see [views.md](views.md#composer)) transcribes while it records, with
  the same engine. It uses the chosen voice-note model unless Fast English dictation is enabled. The
  recorder captures 48 kHz mono PCM once and feeds two consumers: the
  voice-note encoder, and a 16 kHz copy for Whisper. The first live pass can start after one second
  of audio. Later passes update the not-yet-settled tail as more audio arrives, at most 25 seconds; once
  the tail is 25 seconds long its text is settled and a new tail starts. The live transcript is the
  settled text followed by the tail's text. Pause stops both capture and transcription; Stop runs a
  last pass over the tail. Live passes take the same engine lock as voice-note transcriptions.
- Composer and Talk previews size Whisper's encoder window to the audio they cover, return one
  segment and skip temperature fallback. Talk starts showing text while the user is speaking and
  previews up to the latest eight seconds of an unsettled chunk. If the first pass returns no text,
  Talk checks again as more audio arrives. Each completed 25-second chunk goes to the full recognizer
  as soon as it is ready, so less audio remains to recognize when the user stops. Before Talk sends,
  it runs the full recognizer on all remaining audio. Stored voice notes also use the full settings.
  When Talk starts finishing a recording, an unfinished Android preview stops at the next available
  Whisper cancellation check so it can give up the engine to the full recognizer.
- In the composer's voice panel, a pass that has not answered after 30 seconds fails with
  "Transcription is taking too long". The final pass when sending text closes after four seconds
  using the transcript so far. The engine remains busy until the native pass
  has returned, including when a preview has been asked to stop. Decoding a voice note stops after
  about 2 seconds without output once its input ended.
- Why whisper.cpp and not the platform's on-device recognizer:
  - Android's `SpeechRecognizer.createOnDeviceSpeechRecognizer` (API 31+) is built for live
    microphone audio. Since API 33 it can read audio from a file descriptor
    (`RecognizerIntent.EXTRA_AUDIO_SOURCE`), but which languages it covers depends on the
    recognition service and the language packs installed on the phone.
  - ML Kit's on-device speech recognition (GenAI, alpha) takes files, but covers about 15 locales
    in its basic mode and about 20 in its advanced mode.
  - Neither covers Slovak or Mongolian. Whisper's multilingual models cover English, Slovak and
    Mongolian and take an audio file directly on Android.
- Language coverage:

| Engine | English | Slovak | Mongolian |
|---|---|---|---|
| whisper.cpp (multilingual base or small) | Yes, good | Yes; small is clearly better than base | Yes, but weak: expect rough transcripts |
| Android on-device `SpeechRecognizer` | Yes | Not offered as an on-device pack **[unverified]** | No |
| ML Kit GenAI speech recognition | Yes | No | No |

- Cost: `libmost_whisper.so` adds about 1.7 MB to the APK (arm64 only). Transcribing uses several CPU
  cores for a few seconds per minute of audio with the base model, and longer with small.

### Text to speech: sherpa-onnx

Talk mode's own voices (see [talk-mode.md](talk-mode.md#mux-voices)) run on the sherpa-onnx 2.0.3
runtime that friends' voices bundle in the APK (standard edition only); the mux voices add no
native code. Their data is downloaded on the user's tap into the app's private files under
`voices/`, each file checked against its pinned SHA-256 (`deps.lock`):

- **Voices:** `vits-piper-en_US-kristin-medium-int8` and `vits-piper-en_US-john-medium-int8`
  (about 21 MB each, tar.bz2, from the sherpa-onnx `tts-models` release). Kristin and John are
  public-domain Piper voices by Bryce Beattie; voices trained on non-commercial or research-only
  data (lessac, ryan, hfc, semaine, alan) are not offered. From each archive mux keeps the model
  (18 MB) and `tokens.txt`; the archives' espeak-ng data is not kept, because sherpa-onnx 2.x no
  longer reads it. mux decodes the archives with its own bzip2 and tar reader rather than a
  compression library.
- **Pronunciation:** `lexicon-en-us.txt` from the same release (6.3 MB, about 168,000 words with
  IPA phones that match the Piper voices' tokens), generated by the sherpa-onnx project from
  CMUdict and Misaki; its exact provenance is an open upstream question (sherpa-onnx issue #4230)
  **[unverified]**. sherpa-onnx 2.x has no espeak-ng, so a word outside the lexicon would be
  skipped; mux checks each sentence's words against the lexicon first and gives a sentence with an
  unknown word to the system voice.
- **Playback:** the engine's per-sentence callback hands 22.05 kHz float PCM to `AudioTrack`, with
  the same audio focus as the system voice. The mux voices and friends' voices share one speech
  thread (`SherpaRuntime`), so the two never synthesize at once. The JNI looks the callback up as
  `invoke([F)Ljava/lang/Integer;`, which Kotlin 2's lambdas don't have, so callbacks are passed as
  an object with exactly that method.

### Translation: three engines, routed per language pair

The [Gemini Nano translation instruction](prompts/translation/gemini-nano/request.mustache) is rendered by Core before Android passes it to the on-device Prompt API. Source language, target language and message text are inserted verbatim.

Translation uses up to three on-device engines. For each source and target pair the first one that
can do it is used:

1. **Gemini Nano** through ML Kit GenAI's Prompt API (`com.google.mlkit:genai-prompt`), only when
   the phone reports the on-device model as available. It runs in Android's AICore on the device;
   `mux` never calls a cloud model. ML Kit GenAI lists Samsung phones from the Galaxy S25, so on
   the Galaxy S23 it is expected to be unavailable and is skipped. The app checks it at run time.
2. **ML Kit on-device Translation** (`com.google.mlkit:translate`), when it covers both languages.
3. **OPUS-MT** (Helsinki-NLP, Apache-2.0) for Mongolian, which ML Kit lacks: `opus-mt-mul-en` for
   Mongolian → English and `opus-mt-en-mul` (target token `>>mon<<`) for English → Mongolian. A
   pair such as Slovak → Mongolian pivots through English: ML Kit for Slovak → English, then
   OPUS-MT.

The engine that made a translation is stored with it and shown in the message's **Info**.

#### No phone-home from the libraries

The language libraries' own background components were audited in the merged manifest:

- ML Kit's data-transport upload is disabled (see below). Its init provider and component discovery
  only register ML Kit's local components.
- ONNX Runtime's telemetry provider is removed (see OPUS-MT below).
- The GenAI Prompt API (Gemini Nano) adds no components of its own; it talks to Android's AICore
  service on the device.

After a dependency upgrade, the merged manifest is checked again for new providers, services or
receivers that send data.

#### ML Kit

- ML Kit **Language ID** (`com.google.mlkit:language-id`) detects the source language for every
  engine.
- ML Kit's terms state that input data is processed fully on the device and that ML Kit does not
  send the input or its output to Google. Language ID's model ships inside the app; each translation
  model, about 30 MB, is downloaded from Google on the user's tap.
- ML Kit otherwise sends usage metrics (language pair, input size, errors) to Google through the
  Google data-transport library. `mux` removes that library's upload service from the app's
  manifest, so these metrics are not sent.

#### OPUS-MT

- The models are the int8-quantized ONNX exports of `opus-mt-mul-en` and `opus-mt-en-mul` published
  as `Xenova/opus-mt-mul-en` and `Xenova/opus-mt-en-mul` on Hugging Face: an encoder, a decoder,
  the source SentencePiece model and the vocabulary, about 114 MB per direction. Each direction is
  downloaded only on the user's tap with its size shown, from a pinned revision, checked file by file
  against its SHA-256 (`deps.lock`), and kept in the app's private files.
- They run on **ONNX Runtime** for Android (`com.microsoft.onnxruntime:onnxruntime-android`) with
  greedy decoding, one sentence at a time. The SentencePiece tokenization is done in Kotlin.
- ONNX Runtime's Android library starts its own HTTP telemetry client at launch, through an
  androidx-style content provider (`ai.onnxruntime.TelemetryInitializer`). `mux` removes that
  provider from the app's manifest and also turns telemetry off on the ONNX Runtime environment
  before any model is loaded, so ONNX Runtime sends nothing.
- Why these models: per direction, the best Apache-2.0 or CC-BY model by Tatoeba BLEU that exists in
  a format a phone can run. For Mongolian → English, `opus-mt-mul-en` scores 13.5 against 4.2 for the
  dedicated `mon-eng` model. For English → Mongolian, the dedicated `eng-mon` model scores 10.2
  against 8.5, but it exists only in Marian's own format; converting and hosting it would need a
  server, which `mux` does not have. CTranslate2 conversions exist only for `mul-en` (and the
  published `en-mul` one has no weights), so ONNX Runtime is the one runtime that serves both
  directions.
- Mongolian written in Latin letters is transliterated to Cyrillic first by a rule-based
  transliterator with a small chat-slang dictionary, in Kotlin on the device (see
  [views.md](views.md#mongolian-in-latin-letters)). ML Kit Language ID does not recognize
  romanised Mongolian, so this applies whenever the source is Mongolian (set for the conversation,
  picked in the bubble or the composer): Latin-letter words are converted, Cyrillic ones are kept.
- **Quality is low.** Short, simple sentences come out usable; longer or colloquial ones often come
  out wrong. Every OPUS-MT translation is labelled "Low-quality translation (OPUS-MT)" in the bubble
  and in the translate-and-send preview.

#### Coverage

| | English | Slovak | Mongolian |
|---|---|---|---|
| ML Kit Translation (59 languages) | Yes | Yes | No |
| OPUS-MT (`mul-en`, `en-mul`) | Yes | Through English | Yes, low quality |
| Gemini Nano | Where available **[unverified]** | Where available **[unverified]** | Where available **[unverified]** |
| ML Kit Language ID (over 100 languages) | Yes | Yes | Yes (Cyrillic) |

#### Cost

- ML Kit Translation and Language ID add about 22 MB to the APK: the translation engine's native
  library (`libtranslate_jni.so`, about 16 MB), Language ID's library and model (about 1.3 MB), and
  their Java code with Google Play services' base libraries.
- ONNX Runtime adds about 36 MB to the APK (`libonnxruntime.so`, arm64 only), and the GenAI Prompt
  API about 1 MB of code.
- OPUS-MT models: about 114 MB per direction, downloaded on demand. While a model is loaded it uses
  about 250 MB of memory; it is released after a few minutes without use.

### macOS

- The macOS app has no microphone capture or Whisper transcription. Translation on macOS uses
  Apple's on-device Translation framework, because ML Kit is Android only.

## Push fallback

If Android background execution fails the Phase 0 exit criteria, the fallback is push through the
connectors' FCM hooks plus a tiny relay. It is out of scope for v1 otherwise.
