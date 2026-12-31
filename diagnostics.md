# Diagnostics

`mux` watches its own health on the device, so a slow screen, a crash or a battery drain can be
found after the fact. Everything stays on the device: nothing is uploaded, and nothing leaves it
unless the user copies or shares a report. Settings → Developer → **Performance & battery** shows it.

## What is recorded

The core keeps a **recorder** of issues and counters. The platforms report what only they can see.

| Issue | Who records it | When |
|---|---|---|
| Slow call | Core | A core call from the UI takes 500 ms or more. The issue names the method, not its parameters. |
| Event burst | Core | The core publishes more than 200 events of one type within 10 seconds. |
| Reconnect | Core | An account's connection drops (`TRANSIENT_DISCONNECT`). It is counted per network, and the issue names the network and the error code. |
| Startup | Platform | Each start, with its phases in milliseconds: on Android, process start to the core opening, the core opening, and the first hub rows. |
| Slow frames | Android | Once a minute while the app is visible and frames were slow: the count of frames over 50 ms, of frozen frames (700 ms or more), the worst frame, and the screen. |
| Crash | Platform | An uncaught exception in the app. The exception's class, and the top frames of its stack, are written synchronously to a file before the process dies and recorded at the next start. |
| App exit | Android | At the next start, each exit that Android reports since the last one (`ApplicationExitInfo`): an ANR, a native crash, a kill for low memory, or an excessive resource use, with its time and Android's description. |
| Battery drain | Core | From the battery level that `device.state` reports: the percent used per hour while the phone is not charging, over each stretch with the screen off and with it on. Plugging in ends a stretch. A stretch of at least 30 minutes that uses more than 4 % per hour with the screen off is an issue. |

Issues never carry message text, names, addresses, account or chat IDs: only methods, networks,
counts, durations, error codes and class names. A crash's message is dropped and its frames name
only classes and methods.

## How it is kept

- The newest 500 issues are kept in memory and appended to a rolling file beside the logs
  (`logs/diagnostics.jsonl`). When the file passes 256 KiB it rolls to `diagnostics.1.jsonl`,
  replacing the older roll. The core reads them back at start, so the history survives restarts.
- A hub list that takes 500 ms or more also logs where its time went ("Hub list slow"): the
  milliseconds of each step (the query, membership, mentions, tracking, people and pins, sender
  pictures, photos and titles, decoration, sorting, group avatars, thread members and calendar
  avatars) and the number of rows, never their content.
- Counters (calls and slow calls per method, events per type, reconnects per network, wake-ups,
  and the bytes Google Photos' Takeout downloads fetched) count since the core started and stay in
  memory.
- Clearing the diagnostics removes both files and the in-memory issues.

## Settings → Developer → Performance & battery

- **Health:** since when the core runs, the wake-ups in the last hour and the last 24 hours (from
  the [wake history](battery.md#settings--battery--background)), the last battery drain with the
  screen off and on, reconnects per network, the bytes Takeout downloads fetched, and the slowest
  methods with their count of slow calls.
- **Recent issues**, newest first, each with its time, kind, source and detail.
- **Copy report** copies the health summary and recent issues as text. **Clear** asks first.

## Google Photos export browser

**Copy diagnostics** in the Takeout browser’s More menu copies the current setup or download
step, part counts, and the latest 24 browser events. The events name fixed categories for page
navigation, foreground and focus changes, recovery actions, and errors. Their times are elapsed
since the browser opened. This helps tell whether Google returned to Takeout after verification.
Mux keeps the report in memory for the current browser only. The report excludes addresses, URLs,
account details, verification data, cookies, page content, and exception messages.

## Core API

- `diagnostics.snapshot` answers the health summary (`summary`) and the recent issues (`issues`,
  newest first, at most `limit`, default 100). Another feature, such as a feedback report, uses
  the same answer to attach the diagnostics.
- `diagnostics.record` takes one issue from the platform: `kind` (`startup`, `frames`, `crash`,
  `exit`), `source`, `detail`, `duration_ms`, `count` and `ts`. Unknown kinds are refused.
- `diagnostics.clear` removes the issues.
