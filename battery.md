# Battery

Every wake-up of a sleeping phone costs battery. `mux` keeps its wake-ups in one place, the **wake
policy**, a pure function in the core (`out/core/wakepolicy`). It reads what the phone and
the user are doing and decides how often each kind of background work may wake the phone, with a
reason for each decision. Settings → Battery & background shows the policy, its inputs, every background feature
and a history of recent wake-ups.

## Kinds of wake-up

The core's schedules fall into three kinds (see
[architecture.md](architecture.md#timers-and-wake-ups)):

- **Exact schedules** are work the user expects at its time: snoozes, send later, profile summary
  edges, calendar surfaces and event reminders, Graph's 9:00 announcement, Tracking's check-in
  and leave-for-the-airport reminders, and mux's scheduled follow-ups. They always wake the
  phone on time, with an exact alarm, whatever the policy says.
- **The connection check** (the keepalive) keeps chat connections open while the CPU sleeps (see
  [chat-networks.md](chat-networks.md#telegram-keepalive)). The policy sets its interval, between
  60 s and the cap.
- **Polls** (GitHub's inbox, message requests, the contact directory's steps, Graph's Telegram
  stories and birthdays and its calendar feeds, sender-logo lookups, Tracking's lookback, live
  updates, Android Live Update ticks and the import of Gmail's drafts) never wake the phone
  themselves. The policy decides whether they run at
  the passes the phone makes anyway, at most every 30 minutes, or only when the phone wakes for the
  user.

## The cap

**The connection check never waits longer than 10 minutes**, or the user's lower **Longest
interval** (1 to 10 minutes). A connection that dropped therefore reconnects and catches up within
the cap.

## Inputs

The platform reports the phone's state with `device.state` (see [core-api.md](core-api.md)); the core
adds what it knows itself.

| Signal | Source on Android | Source on macOS |
|---|---|---|
| App open | `app.visible` | `app.visible` |
| Screen on, and since when it is off | `ACTION_SCREEN_ON` / `OFF`, `PowerManager.isInteractive` | Display sleep notifications |
| Last unlock | `ACTION_USER_PRESENT` (reported with reason `unlock`) | Session unlock notification |
| Do Not Disturb | `NotificationManager.getCurrentInterruptionFilter`, and whether a message channel of `mux` may bypass it | Focus state, when readable |
| Battery Saver | `PowerManager.isPowerSaveMode` | Low Power Mode |
| Charging, battery level | `BatteryManager.isCharging`, `BATTERY_PROPERTY_CAPACITY` | IOKit power source |
| Doze | `PowerManager.isDeviceIdleMode` | Not applicable |
| Network, metered | `ConnectivityManager` active network, `isActiveNetworkMetered` | Network framework path |
| Notification channels off | Each `msg2_<network>` and `msg2_<account>` channel with importance none, and `areNotificationsEnabled` | Not applicable |
| Night | Settings → Battery & background **Night** hours (default 23:00–07:00) in the phone's time zone | Same |
| Quiet hours | The notification quiet hours (see [chat-networks.md](chat-networks.md#profiles-and-notifications)) | Same |
| Network muted | The account is muted, every one of its chats is muted, or its notification channel is off | Same, without channels |

The core records when the screen went off and the last unlock itself, from the reports' changes and
reasons. After a core start, the screen-off time counts from the start and the last unlock is
unknown until the next one.

On macOS the screen counts as on while any display is awake, and charging means running on AC
power. The helper reports after a display, unlock, wake or network change, and notices battery,
power source and Low Power Mode changes on its 20-second heartbeat.

Each Android device report reads the package's notification channels once and
uses that snapshot for both Do Not Disturb bypass and muted channel IDs. If
Android cannot supply the channels, the report has no bypass and no muted
channel IDs.

## Settings

They are kept in the `battery` preference scope (keys `level`, `max_minutes`, `night` and
`nearby_minutes`).

- **Wake-ups:** a slider with three stops.
  - **Instant**: every connection check every 60 s, always; polls run whenever due.
  - **Balanced** (default): 60 s while the phone is in use or charging, stretched by the rules
    below while it is not.
  - **Battery saver**: like Balanced but starting from 3 minutes, and polls only when the phone
    wakes for the user.
- **Longest interval:** 1 to 10 minutes (default 10), the cap for Balanced and Battery saver.
- **Night:** a start and end time (default 23:00–07:00), or off.
- **Keep nearby features on after leaving the app:** Off, 1, 3, 5 or 10 minutes (default 3; see
  [Nearby features after leaving the app](#nearby-features-after-leaving-the-app)).

## The policy

The policy is evaluated whenever an input or setting changes and at each timer pass. It is a table
of rules, applied in this order.

### Connection check

| # | Rule | Effect | Reason shown |
|---|---|---|---|
| 1 | Level is Instant | 60 s, nothing else applies | Instant → every 60 s |
| 2 | App open | 60 s, nothing else applies | App open → every 60 s |
| 3 | Screen on | 60 s, nothing else applies | Screen on → every 60 s |
| 4 | Charging | 60 s, nothing else applies | Charging → no stretch |
| 5 | No network | the cap | No network → checked every cap |
| 6 | Start | 60 s (Balanced) or 3 min (Battery saver) | Balanced starts at 60 s |
| 7 | Last use (the later of the last unlock and the screen going off) under 15 min ago | ×1 | Screen off for 5 min → no stretch |
| 8 | Last use 15 min to 2 h ago | ×2 | Screen off for 40 min → ×2 |
| 9 | Last use over 2 h ago | ×4 | Screen off for 3 h → ×4 |
| 10 | Night | ×2 | Night (23:00–07:00) → ×2 |
| 11 | Quiet hours | ×2 | Quiet hours → ×2 |
| 12 | Do Not Disturb on, and no message channel of `mux` may bypass it | ×2 | Do Not Disturb on → ×2 |
| 13 | Battery Saver on | ×4 | Battery Saver on → ×4 |
| 14 | Battery at 15 % or less | ×2 | Battery 12 % → ×2 |
| 15 | Doze | ×2 | Doze → ×2 |
| 16 | Metered network | ×1 (each check is one small packet) | Mobile data → no change |
| 17 | The product, capped | at most the cap | Capped at 10 min |

- The factors multiply: screen off for 3 h at night with Do Not Disturb on is 60 s × 4 × 2 × 2 = 16
  min, capped to 10 min.
- **Per network:** an account whose network is muted (see Inputs) is not kept alive between
  checks: its own interval is the cap ("All Telegram chats muted → Telegram checked every 10 min").
  Rules 1 to 4 still apply to it. The next account due determines the connection-check wake.
  A scheduled check probes eligible accounts on their own cadence. A screen or network wake
  still checks every connection for recovery.
- **Idle timeouts:** a network whose server closes an idle connection after about two minutes
  (Telegram, about 115 s) is never checked between 100 s and 5 minutes apart. An interval in that
  band, stretched or the muted cap, becomes 100 s for its accounts ("Telegram closes idle
  connections after about 2 min → Telegram checked every 100 s"). Just past the timeout every
  check would find the connection closed and reconnect, which costs more than the extra pings; from
  5 minutes on the reconnects are few enough to save. With no network (rule 5) the band does not
  apply: there is no connection to keep open, so the cap stands. Only Telegram is in the table: the other
  networks' drops on the test phone were network changes and Doze, not idle timeouts.
- A signal that applies to nothing (Night outside its hours, Battery Saver off) is still listed,
  inactive, so the page shows what is considered. Under rules 1 to 4 the stretching signals are
  listed inactive with "(not while App open)" and the like.
- The shared UI's tests read the policy's own decisions for a few input combinations from a fixture
  file the Go tests generate (`go test ./wakepolicy -update`) and fail on when it is stale, so the
  page and the policy cannot drift apart.

### Polls

| Rule | Polls run | Reason shown |
|---|---|---|
| Level is Instant, app open, screen on or charging | when due | Screen on → polls when due |
| Battery saver level, or Battery Saver on, Night or battery at 15 % or less | only when the phone wakes for the user (screen on, unlock, network change, Doze exit) | Battery Saver on → polls on wake only |
| Otherwise (Balanced) | when due, at most one poll pass every 30 minutes | Screen off → polls at most every 30 min |

A poll pass runs every poll that is due. GitHub's own timer waits for the next allowed pass the same
way. A poll that waits runs on the next allowed pass; nothing is skipped. The time of the last poll
pass is kept, so a restart of `mux` does not start a pass before the 30 minutes are up.

The import of Gmail's drafts (see [email.md](email.md)) is due every 5 minutes per account, and at
once when the app opens. It also repeats draft saves and deletions that failed, so those wait for the
same passes and are kept until they succeed.

### Exact schedules

Always on time: "Snoozes, send later, reminders and calendar always wake on time." Tracking's
reminders are among them.

## Alarms on Android

- An exact schedule, or a connection check under 5 minutes, sets an exact alarm
  (`setExactAndAllowWhileIdle`).
- A connection check of 5 minutes or more is not time-critical: the core asks for an inexact alarm
  (`setAndAllowWhileIdle`), which Android may batch with other apps' wake-ups. Android may deliver an
  inexact alarm up to 75 % of its delay late, so the core requests it at 4/7 of the interval after the
  last check; it then lands no later than the interval. Counting from the last check keeps the time the same
  however often the alarm is re-armed. **[unverified on One UI]** that Samsung keeps
  this window.
- When an exact schedule falls before the inexact alarm's latest delivery, the core sets the exact
  alarm for it instead.
- Any wake-up in the last half of the check interval runs the connection check early, so the phone
  wakes once rather than twice.
- The core announces its next wake-up after every change, so several announcements come at once
  around a start. The app sets the alarm only when the time or exactness differs from the alarm it
  holds (or after it fired), so the phone holds one alarm. Android serializes
  setting or cancelling that alarm with updating its recorded state. If the
  platform write fails, a subsequent report can retry it. A time read from the core never replaces a
  wake-up the core announced during that read.
- A schedule that was due before a timer pass and is still due after it, for example because its work
  failed, does not set the alarm for the past again. The alarm tries it a minute later. While the
  phone is awake, the core's own timer retries it sooner.
- A device recovery check or an already-awake Core timer pass that claims a connection check
  updates Android's alarm from the new deadline. The alarm still uses any earlier exact reminder
  or scheduled action.
- The core logs the policy's outcome at info ("Wake policy": level, interval, exactness, poll mode,
  active signals, muted account count and the reasons) each time it changes, and "Device state"
  carries every signal above, the muted channels only as a count.
- An exact schedule that is still overdue after the alarm's pass ran it, such as one whose write
  keeps failing, asks for the next alarm a minute later, or when an exact schedule of another kind
  is due if that is sooner, so it cannot fire the alarm again and again without a pause.
- `timers.next` and the `timers.next` event carry `exact` (true or false) with `due_ts`.
- Doze limits allow-while-idle alarms: a battery-exempt app may fire them about once a minute, others
  once per 9 minutes **[unverified on One UI]**. Stretched intervals stay well within both.

## Stretched checks and Telegram

Telegram closes a socket idle for about 115 s. Its check is therefore never 100 s to 5 minutes
apart (see Idle timeouts above). With the check stretched to 5 minutes or more, the connection drops
between checks; this is the accepted trade-off:

- At the next check the ping goes unanswered and the connection reconnects with a fresh client (see
  [chat-networks.md](chat-networks.md#telegram-keepalive)). The network catches up: Telegram's
  `getDifference` and WhatsApp's offline queue deliver what was missed.
- A missed message arrives once: a message the store already has (the catch-up overlaps what
  arrived before the drop) is dropped as a duplicate and never notifies again. A missed message
  under an hour old notifies as usual (see [chat-networks.md](chat-networks.md#notifications)).
- Between checks, while the phone happens to be awake for something else, the core pings Telegram
  every 90 s without waking the phone (see
  [chat-networks.md](chat-networks.md#telegram-keepalive)). Without it, gotd reopened a dropped
  connection at once and Telegram closed the idle new one about two minutes later, over and over: on
  the test phone, drops every 2 minutes under a 10-minute check interval.
- Messages therefore arrive up to one interval late while the phone is unused. They arrive at once
  when the screen turns on, because turning the screen on runs a wake check.
- Each reconnect costs a TCP connect and a catch-up: several kilobytes and round trips. At a 10-minute
  interval that is 6 reconnects an hour, against 60 pings an hour at 60 s. At 2 minutes it would be
  30 reconnects an hour, against 36 pings an hour at 100 s, which is why that band is skipped.

## Nearby features after leaving the app

Features with an **Only while the app is open** mode (LocalSend, KDE Connect, Bonjour and the
Wi-Fi multicast lock they share, Bitchat's radio, and IRC direct connections) do not stop the
moment the user switches to another app. They follow one shared signal, **nearby visible**, kept in
the core:

- The app becoming visible (`app.visible` true, with the screen on) turns it on at once.
- The app leaving the screen, or the screen turning off, starts the grace period. Coming back
  within it cancels the stop; when it ends, the signal turns off and the features stop. On macOS a
  sleeping display does not start it while `mux` is open.
- The grace is the setting **Keep nearby features on after leaving the app**: Off, 1, 3, 5 or 10
  minutes, default 3 (preference key `nearby_minutes` in the `battery` scope). Off stops them at
  once.
- No feature keeps its own timer. The core applies the signal to KDE Connect, LocalSend and IRC
  itself, and publishes `nearby.visible` (`visible`) for the platform, which runs Bitchat's radio and
  the multicast lock for Bonjour from it.
- The grace is counted on the wall clock: if the CPU slept past its end, the next wake-up ends it.
- It touches only these features. The wake policy's App open rule (the 60 s connection check) and
  GitHub's on-screen cadence follow the app's real visibility.
- The policy's decision carries the grace as `nearby_reason`, such as "App closed 1 min ago → nearby
  features stop in 2 min", and as the `nearby` factor.

## Live location

Sharing a live location ([location-sharing.md](location-sharing.md#sending)) is the one feature
that reads the phone's position repeatedly, and only while the user has a share running:

- A foreground service of type `location` holds it, with its notification and **Stop**; it ends at
  the share's end time at the latest.
- It asks the platform's fused location provider for balanced power (network and Wi-Fi first,
  GPS only when those are not enough), with a minimum distance of 25 m and a minimum interval of
  30 s, so a phone lying still asks for nothing.
- The core sends an update only after moving at least 25 m and at most once every 30 seconds, and
  a heartbeat every 5 minutes while still, so the chat does not show the share as stale.
- With Battery Saver on or the battery at 15% or below it asks for low power instead, with a
  minimum distance of 100 m and a minimum interval of 2 minutes, and goes back when either ends.
- Cost: an estimated 1–3% of the battery per hour while moving and under 1% per hour while still,
  from balanced-power fixes and one small send per update **[unverified]**. To measure it, the
  user starts a share themselves (mux never sends one for a test), then on the attached phone:
  `adb shell dumpsys batterystats --reset`, an hour of the share, and
  `adb shell dumpsys batterystats --charged io.most.app` for the app's estimated mAh and its
  location and wake lock time, compared with an hour without a share.
- Receiving live locations costs nothing extra: Telegram's updates arrive on the connection that is
  already open, and the Map and chat cards redraw only while on screen.

### Background avatar backfill

On Android, while Mux is out of the foreground and the device is on battery, an
avatar backfill round with no recovered or newly resolved picture sets one
in-process timer for the retry a minute later. Mux still checks one account per step and keeps its
place in each account. A productive round keeps the usual cadence. Opening Mux
or plugging in restores that cadence, and pictures requested by an open view
or a selected search result are handled immediately. Backfill still checks
for locally stored pictures and uses the existing permissions and cooldowns
for provider lookups. Its timer runs only while Core is awake.

## Settings → Battery & background

The page (see [views.md](views.md#settings)) has four parts, top to bottom. While it is open it
reads `battery.status` every 3 seconds, so it updates live.

1. **Right now**, built only from the policy's output and reason strings, so the page never
   decides anything itself:
   - **Current wake-up level:** which slider level is in force ("Balanced, up to 10 min"), the
     connection check's interval ("Connections checked every 8 min"), polls ("Polls: on wake only")
     and exact schedules ("on time").
   - **Active effects:** one row per signal with its state and effect, such as "Battery Saver on →
     ×4" or "Last unlock 14 min ago". Inactive signals are listed below the active ones, greyed out.
   - Per account that needs a check: its network, account and interval with its reason.
   - **Nearby features:** "App closed 1 min ago → nearby features stop in 2 min", or whether
     they are on or off.
   - The slider, **Longest interval**, **Night** and **Keep nearby features on after leaving the
     app** (Off, 1, 3, 5, 10 minutes).
2. **Background features**, one row each with its state, how often it runs, when it last ran and
   when it runs next, and a link to its settings:
   - Connection check (which networks need it);
   - Bitchat (Bluetooth, its run mode);
   - LocalSend, KDE Connect and Bonjour (the Wi-Fi multicast lock, run mode);
   - Quick Share arrivals (the folder observer and its 15-minute scan);
   - IRC direct connections (open while `mux` is open, or Always);
   - Matrix sync (the 30-second long-poll);
   - Email (IMAP IDLE; Gmail's drafts are a poll every 5 minutes);
   - Graph's Telegram stories (every 45 min) and birthdays (every 7 h);
   - GitHub, message requests and the contact directory (polls);
   - Sender logos (a poll at most hourly, looking up each due domain at most once a day, see
     [sender-logos.md](sender-logos.md#lookups-and-caching));
   - The graph history pass (polls paced per account, only while charging or not in use, on an
     unmetered network, Battery Saver off and the battery above 20% or charging, see
     [directory.md](directory.md#history-pass));
   - Email signatures (a poll every 30 minutes, brought forward to about 30 seconds after new email;
     older email only while charging or not in use, see [email.md](email.md#reading-signatures));
   - Tracking: reading new emails and texts (when they arrive), the one-time server lookback (a
     poll, never in Doze), live updates (polls at the cadence in
     [tracking.md](tracking.md#live-updates), shown only while a service is set), Android Live
     Update ticks (a poll every 3 minutes while an item is near its window, see
     [tracking.md](tracking.md#how-it-updates)) and reminders (exact);
   - Transcription and translation: only when asked, never in the background.
   - Suggested replies: computed only when a notification is posted or a chat is opened, the bank
     and its similar-message vectors updated once per sent message, and Rebuild only when asked or
     once after the model's layout or embedder changes, on its own goroutine. The optional
     language model downloads once, only on Wi-Fi, and is trimmed once; computing its vectors is a
     table lookup, with no ML runtime (see
     [suggested-replies.md](suggested-replies.md#battery)).
3. **Wake history:** the core keeps the last 200 wake-ups since it started, in memory only (never
   stored). Each shows the time, the trigger (alarm, connection check, screen on, network change,
   Doze exit, or "while awake" for a timer pass when the CPU was already running), what ran,
   how long the core stayed awake for it, and the policy's reason at the time. Above the list: the
   wake-ups in the last hour and in the last 24 hours (since the core started, if later), the
   average time between wake-ups that woke the phone ("while awake" passes do not count), and a
   sparkline of wake-ups per hour.
4. **System:** the background checks (see
   [login-and-health.md](login-and-health.md#background-checks-android)) with their state, passing
   ones included: the battery exemption, Samsung's Never sleeping apps and the rest.

## Core API

- `battery.status` answers the settings, the inputs the policy saw, its decision (the interval per
  kind and per account, each with reasons, and every factor with `active`, `label` and `effect`),
  the next due time of each schedule, and the background features.
- `battery.history` answers the wake history, newest first.
- `battery.set` changes `level`, `max_minutes`, `night` and `nearby_minutes`; it answers
  `battery.status`.
- `nearby.visible` (event) carries the shared nearby signal.
- `device.state` takes the inputs above: `screen_on`, `idle`, `power_save`, `charging`, `network`,
  `metered`, `battery_pct`, `dnd` (`off`, `priority`, `alarms`, `none`), `dnd_bypass`,
  `notifications_off`, `muted_channels` (network or account IDs whose channel is off) and `reason`
  (`unlock` for the last unlock).
