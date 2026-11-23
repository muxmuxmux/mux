# Profiles (plan)

Status: approved and moved into the root docs (views.md "Profiles", chat-networks.md "Profiles and
notifications", apps.md, data-model.md "Profiles", people.md "Profiles", core-api.md). The docs are
the contract; this file is background. Matus changed the plan on approval:

- **Global replaces "All"**: a conversation that a custom profile claims (through its account, or
  its person for person threads) belongs to that profile unless the thread is explicitly assigned to
  Global; Global holds the unclaimed rest plus its assigned threads. **Everything** (no profile
  filter) stays as a secondary switcher entry.
- **Ambiguity view**: a profile's editor lists its matches (account, person, both, assigned) and
  highlights threads another custom profile also claims, with one-tap resolutions.
- **Group chats follow their account's profile**, never their members'.
- Label members are not part of the first version. Quiet hours are a global setting rather than
  All's schedule. Thread assignments replace thread members.

Matus's request, in his words: "Profiles, so I can have one profile for Work/Personal/whatever. I can
add either entire channels, like a work email, or individual people, like a work person from my SMS.
On the channel list left sidebar, at the bottom I want a switcher. Swiping the opposite direction
would switch the profile too. This works well with notifications, e.g. mute notifications for a
profile outside business hours."

Priority: **P1, at the user's request** (roadmap.md gets a "Profiles" row, like LinkedIn's pull
forward).

## 1. Model

A **profile** is a named slice of the hub: "Work", "Personal", "Climbing club".

- It has a **name**, an **icon** from a fixed set (about 16 glyphs, drawn in the style of D's icon
  set: briefcase, house, heart, star, people, ball, book, plane, …) and a **colour** from the same
  palette of eight that labels use.
- It has an **order**: the switcher and the swipe cycle follow it.
- It has **members** and **exclusions** (below) and **notification settings** (section 4).
- **All** is built in: it is always first, has every thread, cannot be renamed, deleted or given
  members, and holds the global notification settings (quiet hours).
- There is no limit on the number of profiles. With no profile besides All, the app looks and
  behaves exactly as it does today.

### Members

A member is one of:

| Member | Key | Example | What it brings in |
|---|---|---|---|
| **Account** | `acct:<account_id>` | the work Gmail account, the LinkedIn account, the second WhatsApp number | every conversation on that account, now and in the future |
| **Thread** | the stable thread key: `person:<network>/<native_id>` or `conv:<native_id>` | Nadja (a person), "Team lunch" (a group or merged group), one standalone email thread | every conversation of that thread: for a person, all of their 1:1 channels on every network |
| **Label** | `label:<id>` | the "Clients" label | every thread that carries the label, as the label changes |

An **exclusion** is a thread key that is never in the profile, whatever brings it in: "everything on
the work Gmail except the HR newsletter".

Account IDs (`gmail:<address>`, `<bridge>:<login>`) and thread keys are stable across devices, so
profiles can sync later (P2) like pins and labels. Label members use the local label ID, exactly as
`label_thread` does today; both change together when labels get stable IDs for sync.

### Inclusion rules

Membership is decided **per conversation**, then rolled up into threads:

1. A conversation is **in** a profile when
   - its account is a member, **or**
   - its thread's key is a member, **or**
   - its thread carries a member label,
   - **and** its thread's key is not excluded.
2. A thread is **in** a profile when at least one of its conversations is.
3. Inside a profile, a thread's row is built from **only its in-profile conversations**: preview,
   time, unread count and network glyphs, exactly as the hub already does while it is filtered to an
   account (views.md "Hub list").

What that means for the two mixed cases:

- **The person is a member, their account is not.** Example: Marta, a colleague, is added from
  SMS. Every 1:1 channel of Marta is in Work: her SMS, her WhatsApp, her work emails. A person
  member always means "this person, wherever they write". Group chats she is in are **not** brought
  in; a group is added as its own thread.
- **The account is a member, the person is not.** Example: the work Gmail is in Work, and Nadja
  sometimes emails the work address but mostly writes on WhatsApp. In Work, Nadja's row shows only
  her work-Gmail threads, with their preview and unread count. Her WhatsApp stays out of Work. Opening
  her row opens the person view filtered to that account (the existing "opened from a filtered hub"
  rule; the chips can switch back to All).
- **Both.** The union: all of the person's channels.
- **Exclusion beats every include.** Adding a thread as a member removes its exclusion, and excluding
  a thread removes its member row, so a key is never both.

### Following merges and splits

Thread members and exclusions use the same stable keys and the same resolver (`keyResolver` in
`store/curated.go`) as pins, drafts, archive and labels:

- A `person:` key follows the person that holds its anchor identity. When two persons merge, the
  merged person is in the profile if either was a member. Two keys of one person collapse to one row
  in the editor.
- When a split moves the anchor identity off the person, the key is re-anchored to an identity that
  stayed, as pins are (data-model.md "Pins"). The split-off identities leave the profile unless their
  account brings them in.
- A merged group's key is its anchor conversation's, so adding one member conversation of a merged
  group adds the whole group.
- A thread whose key no longer resolves (the chat was deleted) keeps its member row, which is
  harmless and comes back if the chat does.

## 2. UI

### Active profile

- One profile is **active** at a time; All is the default. The choice is remembered across restarts
  (device-local; see Storage).
- The **hub** shows only the active profile's threads, with rows scoped as above. Every other hub
  filter (rail channel, filter panel, unread only, kinds) narrows further inside the profile.
- The **top bar** shows the active profile, except All: a small chip in the profile's colour with its
  icon and name next to the wordmark (or next to the selected channel's title). Tapping it opens the
  switcher.

### Channel rail

- **Inbox** at the top means "the whole active profile".
- The channel entries are the channels that have at least one conversation in the active profile:
  a member account always shows; a person member added from SMS makes the Google Messages entry show,
  filtered to that person. Under All, the rail is as today.
- The **Labels** section lists the labels with at least one thread in the profile.
- Every badge counts unread threads **within** the profile.

### Switcher (bottom of the rail)

- It fills H's rail bottom slot: `HubScreen(railBottomContent = { ProfileSwitcher(…) })`, which H
  passes to `ChannelRail(bottomContent = …)`. The slot sits under a divider, directly above the
  "+ Add account" entry. It shows the active profile's icon in its colour with its name under it.
- Tapping it opens a small list upward: every profile in order, each with its icon, name and a badge
  with its number of unread threads, the active one checked; then **Edit profiles…**. Tapping a
  profile makes it active, closes the rail and clears the rail's channel selection (a channel may not
  exist in the new profile).
- Long-pressing it opens the profile editor for the active profile (or the list, under All).

### Swipe to switch (gesture contract for H)

H owns the hub gestures and the rail container, and has built the hook (branch `dd64135`, landing on
main): `HubScreen(profileSwipe: ProfileSwipe? = null)` with

```kotlin
class ProfileSwipe(
    val onSwitch: (direction: Int) -> Unit,
    val indicator: @Composable (progress: Float) -> Unit = { DefaultProfileIndicator(it) },
)
```

How H's gesture behaves, and what Profiles plugs in:

- **Swipe right** on the hub with the rail closed opens the rail, as today.
- **Swipe left** is active while the rail is closed, or always on a wide window (where the rail is
  docked). The hub follows the finger left up to 96 dp; the indicator fills the uncovered strip with
  `progress` 0 to 1. On release at full distance, or a flick past 30%, H calls `onSwitch(+1)`.
- Profiles passes `profileSwipe` only when there is at least one profile besides All, so with only
  All the hub does not move at all.
- `onSwitch(+1)` makes the next profile in order active, wrapping from the last back to All;
  `onSwitch(-1)` the previous one, for any later reverse gesture or keyboard shortcut.
- **Indicator:** `ProfileSwipeIndicator(progress)` replaces the default. In the uncovered strip it
  shows the next profile's icon in its colour, its name below when the strip is wide enough, and the
  strip's background tinted towards the profile's colour as `progress` grows; at 1 the icon gets a
  check mark to say "release to switch". After the switch, the top-bar chip (below) shows the new
  profile, with a short fade in its colour.
- Hub rows must not claim a horizontal left swipe of their own (relevant to C's row redesign).
- The message-list "swipe left to reveal times" gesture lives in the chat screens, not the hub, so it
  does not conflict.

What P adds in its own file, `ProfileSwitcher.kt`, so H's files only get the two parameters filled
in from `App.kt`:

```kotlin
class ProfileState            // profiles, active, unread per profile; select(id), cycle(direction)
fun ProfileState.swipe(): ProfileSwipe?                     // null with only All
@Composable fun ProfileSwipeIndicator(state: ProfileState, progress: Float)
@Composable fun ColumnScope.ProfileSwitcher(state: ProfileState, onEdit: () -> Unit) // rail slot
@Composable fun ProfileChip(state: ProfileState, onClick: () -> Unit)                // top bar
```

The top-bar chip needs one more small additive slot in the hub's top bar, agreed with H.

### Adding to and removing from profiles

- **Profiles…** on a hub row's long-press menu and in the person view's, channel view's and group
  profile's header menu: every profile with a check box. Checking adds the thread as a member;
  unchecking removes its member row, or, when the thread is in via an account or label, adds an
  exclusion ("Removed from Work. It came in through work@company.com.").
- The **Accounts** screen offers **Profiles…** per account.
- The **Labels** screen offers **Profiles…** per label.

### Profile editor

Opened from **Edit profiles…** and the switcher's long-press. A list of profiles (drag to reorder,
**New profile**), and per profile:

- name, icon and colour;
- **Accounts:** every account with a switch;
- **Labels:** every label with a switch;
- **People and chats:** the thread members, each removable, and **Add…**, which searches persons and
  groups like the Edit screen's lower half;
- **Excluded:** the exclusions, each with **Include again**;
- **Notifications** (section 4);
- **Delete profile**, with confirmation. Deleting never touches a chat, label or account.

## 3. Interactions with other features

| Feature | Behaviour with an active profile |
|---|---|
| **Pins** | Pins stay global: one pinned order. A pinned thread shows pinned in every profile it is in. |
| **Labels** | Labels are global. A label can be a member. The rail's label entries and badges are scoped to the profile; the Labels screen's counts are global. |
| **Archive** | Archive is global. The Archived view lists the active profile's archived threads. |
| **Reminders, snooze** | Global. A due reminder's row returns in every profile the thread is in; its notification always fires (section 4). |
| **Search** | Hub search searches the active profile first, with a **Search everywhere** chip under the field that widens it to All. Person search is scoped the same way. |
| **New conversation** | Not scoped: the user can start a chat with anyone. |
| **Default channels** | In a profile, the person view's Send defaults to the person's most recently used channel **inside the profile** (so in Work, Marta's reply goes to work email, not WhatsApp), otherwise the usual default. A new email's From defaults to a member Gmail account of the profile. |
| **Blasts** | Not scoped, unchanged. A profile is not offered as a recipient list (an account member can be thousands of threads). |
| **Drafts, incognito, mute** | Unchanged and global. A conversation's own mute always wins over any profile setting. |
| **Unread counts** | The switcher badges each profile with its unread threads (same rule as the rail's Inbox badge). |
| **Sync (P2)** | Profiles, members and exclusions are user-curated state and join the sync list. The active profile is per device and never syncs. |

## 4. Notifications per profile

Notifications never depend on which profile is **active** on screen; they depend on the profiles a
conversation is **in**. The core decides whether and how an item notifies; the app decides how it
looks. This section covers both.

### 4.1 Settings, per profile (All included)

- **Notifications:** **On**, **Silent** (listed in the shade, with no sound, vibration or heads-up)
  or **Off**.
- **Mute for…:** 1 hour, until tomorrow 8:00, or until turned back on. A timed mute ends by itself.
- **Schedule** (optional): weekly windows when the profile notifies normally, such as **Business
  hours** (Mon–Fri 9:00–17:00, a preset) or custom windows per weekday. Windows may cross midnight.
  **Outside the schedule** the profile is **Muted**, **Silent** or **Summarised**, the user's choice.
- On **All**, the schedule is presented as **Quiet hours** (for example every day 22:00–7:00), with
  **Silent**, **Summarised** or **Muted** as the quiet behaviour. It is stored like any schedule,
  inverted (the windows are the not-quiet time), so one evaluator serves both.

### 4.2 Delivery levels

At any moment each profile has one level, from its setting, its timed mute and its schedule:

| Level | What the user gets |
|---|---|
| **loud** | A normal notification: sound, vibration and heads-up as the profile's Android channel says. |
| **silent** | The notification is posted and updated in the shade, but never alerts. |
| **summary** | Nothing is posted now; one summary per profile at the next schedule start (4.6). |
| **off** | Nothing is posted, now or later. The chat is still unread in the hub. |

### 4.3 A thread in several profiles

Profiles overlap by design: a colleague who is also a friend is in Work and Personal. The rule:

1. The conversation's own mute (in `most` or on the network) silences it, as today.
2. Every profile the conversation is in gives its level (4.2).
3. **The most permissive level wins:** loud > silent > summary > off. A friend in Work and Personal
   still rings at 20:00 because Personal allows it; Work being off-hours does not hide them.
4. **All's level is a ceiling** over the result: during All's quiet hours even Personal is at most
   silent (or summarised, or off, as All's quiet behaviour says).
5. A conversation in no profile gets All's level.
6. The **winning profile** owns the notification's presentation (4.4): its channel, group, colour
   and name. On a tie the earliest profile in the user's order wins, so the choice is stable and a
   notification does not jump between stacks as messages arrive.

The `item.added` event carries the outcome: `notify` (as today), `delivery` (`loud`, `silent`,
`held` or `none`), `profile_id` (the winner; empty for All or no profile) and `profiles` (every
profile the conversation is in).

Alternatives considered:

- **Strictest wins** (off beats loud). Simpler for Work hours, but a Work membership would silence a
  friend at the weekend. Rejected.
- **Post in every profile's stack**, one copy per profile. Duplicates in the shade, and Reply and
  Mark read would have to cancel every copy. Rejected.
- **The active profile wins**, like iOS Focus. Ties notifications to what is on screen, which a stray
  swipe changes. Kept as a possible later per-profile switch, "Only notify while active".

### 4.4 Android presentation

Today every message notification posts on its source's channel ("WhatsApp messages", or one per
account) in one channel group, "Messages", and in one stack (`GROUP_KEY`) with one summary. Agent B
is making the **small icon** the network's glyph, one per notification.

**Recommended design:**

- **Channels.** Each profile other than All gets its own **notification channel group** named after
  the profile, holding one channel, **"<Profile> messages"** (`profile.<id>`, importance HIGH). A
  notification whose winning profile is Work posts on Work's channel. A conversation with no winning
  profile keeps its per-source or per-account channel in the "Messages" group.
  - Android's own settings can then silence a profile: the user turns off the "Work" group or
    changes the Work channel's sound. An app cannot change a channel's sound or importance after
    creating it, so these stay the user's.
  - The profile editor shows "Turned off in Android settings" when the group is blocked
    (`NotificationChannelGroup.isBlocked`, API 28) or the channel's importance is NONE, with a link
    to `Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS`.
  - Renaming a profile renames its group and channel; deleting it deletes the group.
  - Android 11+ per-conversation settings (priority, own sound) hang off the parent channel. When a
    conversation's winning profile changes, they stay with the old parent **[unverified]**; rare and
    acceptable.
- **Grouping.** One stack per profile: `setGroup("io.most.app.MESSAGES.<profileId>")`, with one group
  summary per profile (its ID derived from the profile) on the profile's channel, titled "Work",
  InboxStyle with a line per chat. Conversations with no winning profile keep today's stack and
  summary. A profile's summary is cancelled when its last notification goes. `GROUP_ALERT_CHILDREN`
  stays, so only the child alerts. **[unverified]** how One UI's Conversations section bundles
  conversation notifications by group key.
- **Showing the profile on each notification.** The small icon belongs to the network (B), so the
  profile goes in the two places Android leaves free:
  - **Header subText:** "Work · WhatsApp", plus the account when there are several ("Work · WhatsApp
    · +1 613…"). The profile comes first because it is the stack; the network is also in the glyph.
    With no winning profile the subText is today's.
  - **Accent colour:** `setColor(profileColor)` tints the small icon and the header's app name, so a
    glance tells Work from Personal while the glyph still tells WhatsApp from Gmail. **[unverified on
    One UI]**: Samsung may ignore the accent for conversation notifications; then the subText alone
    carries it.
  - The profile's icon itself is not drawn: the small-icon slot is the network's and the large icon is
    the person's picture, which `most` does not alter.
- **Silent delivery** posts on the same channel with `NotificationCompat.setSilent(true)`, so it
  stays in the profile's stack and the Conversations section with no sound, vibration or heads-up.
  **[unverified on One UI]** that it suppresses heads-up there; if not, the fallback is a second,
  LOW-importance channel per profile, "<Profile> · silent", in the same group.
- **Held messages** (summary level) are not posted, but the app adds them to the conversation's
  notification history, so when a later message does notify, its MessagingStyle shows what came
  before.
- **Calls** keep the "Calls" channel (CallStyle needs it) and **reminders** the "Reminders" channel;
  calls show the profile in subText and colour.

Alternatives considered:

| Option | For | Against |
|---|---|---|
| **A. One channel per profile** (recommended) | Android's settings silence or re-sound a whole profile; few channels | Per-source sounds no longer apply to chats in a profile |
| B. One channel per profile × source ("Work · WhatsApp") | Keeps per-source sounds inside a profile | Channels multiply (5 profiles × 8 sources = 40); hard to manage in settings |
| C. Keep per-source channels; profile only as stack and subText | No channel changes | Android cannot silence a profile; schedules work only inside `most` |
| Profile dot drawn into the large icon | Visible even where the accent colour is ignored | Alters people's pictures; groups without a picture need a generic one |
| Shortcut categories (`ShortcutInfo.setCategories`) | Free metadata | Shown nowhere in the shade; meant for share targets |
| Android Modes / `AutomaticZenRule` per schedule | System-wide Do Not Disturb integration | Needs notification-policy access, silences other apps too, One UI support varies |

### 4.5 Schedules and quiet hours

- Most decisions need no timer: the core evaluates the schedules when an item arrives.
- Messages delivered **silent** stay silent: when the schedule opens they do not re-alert. The next
  message in that conversation alerts normally, and its notification includes the earlier lines.
- When **quiet hours** end, likewise nothing re-alerts; a summary is posted only if All's quiet
  behaviour is Summarised.
- **Timers** are needed for summaries (at a window's start) and timed mutes ending. The core adds the
  next such edge to `nextTimerDue`, so the existing `timers.next` event and F's `Alarms.kt` wake it in
  Doze, and `timers.tick` fires the summaries. No new alarm plumbing.
- Schedules are wall-clock times in the device's zone, so "9–17" stays local when travelling. The
  app tells the core its IANA zone at start and on `ACTION_TIMEZONE_CHANGED` (`device.timezone`).
  **[unverified]** Go's `time.Local` on Android is UTC because apps get no `TZ`; the core must not
  rely on it.
- **Reminders** the user set always notify loud; they are explicit requests.
- **Incoming calls** ignore schedules and quiet hours but follow **Off** and timed mutes: in a
  schedule's off time a call shows as a silent heads-up, seen but not heard. The network's own app,
  when installed, rings by itself regardless.

### 4.6 Summaries

- A profile at **summary** level posts nothing while outside its schedule.
- At the next schedule start the core emits `profiles.summary`: the profile and its conversations
  that got new messages in the off window and are still unread, with counts.
- The app posts one notification for it, on the profile's channel and in its stack, alerting once:
  "Work · 12 messages in 5 chats while you were away", InboxStyle with one line per chat ("Marta:
  4", "Team: 8"). Tapping it opens the hub with that profile active; **Mark all read** marks those
  conversations read.
- Nothing is posted if everything was read meanwhile. Conversations that already have their own
  notification (they were also in a loud profile) are left out.
- No table is needed: the core counts unread items with `ts` in the off window, and `summary_ts`
  records how far the last summary reached, so a restart never repeats one.

### 4.7 macOS (when the desktop app lands)

The same core decision applies. Presentation maps to `UNNotificationContent`: `threadIdentifier` per
profile for the stack, `subtitle` "Work · WhatsApp", and `interruptionLevel = .passive` for silent.

## 5. Storage

Profiles need lists and orders, so `most_pref` alone is a poor fit; it holds only the active profile.
The curated tables' pattern (stable keys, new tables only, `IF NOT EXISTS`) is reused.

Schema **v8**, appended after main's last entry (v7, item texts and prefs), new tables only, safe on
a live database and renumberable at merge:

```sql
CREATE TABLE IF NOT EXISTS most_profile (
	id           TEXT PRIMARY KEY,          -- 'all', or a random 16-hex ID (stable for sync)
	name         TEXT NOT NULL,
	icon         TEXT NOT NULL DEFAULT '',
	color        TEXT NOT NULL DEFAULT '',
	position     INTEGER NOT NULL,
	notify       TEXT NOT NULL DEFAULT 'on',   -- on | silent | off
	muted_until  INTEGER NOT NULL DEFAULT 0,   -- ms; 0 = no timed mute; -1 = until turned on
	schedule     TEXT NOT NULL DEFAULT '',     -- JSON: [{"days":[1,2,3,4,5],"start":"09:00","end":"17:00"}]
	outside      TEXT NOT NULL DEFAULT 'mute', -- mute | silent | summary
	summary_ts   INTEGER NOT NULL DEFAULT 0,   -- when the last summary covered up to
	created_ts   INTEGER NOT NULL,
	updated_ts   INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS most_profile_member (
	profile_id TEXT NOT NULL REFERENCES most_profile(id) ON DELETE CASCADE,
	member_key TEXT NOT NULL,                  -- acct:… | person:… | conv:… | label:<id>
	mode       TEXT NOT NULL DEFAULT 'include', -- include | exclude
	added_ts   INTEGER NOT NULL,
	PRIMARY KEY (profile_id, member_key)
);
CREATE INDEX IF NOT EXISTS most_profile_member_key_idx ON most_profile_member(member_key);
INSERT OR IGNORE INTO most_profile(id, name, icon, color, position, created_ts, updated_ts)
	VALUES ('all', 'All', 'all', '', 0, 0, 0);
```

- The active profile is `most_pref('', 'profile.active')`; no row means All.
- Deleting a label deletes its `label:<id>` member rows; removing an account keeps its `acct:` rows
  (it may be logged in again).
- A split re-anchors `person:` member rows like pins.

## 6. Core API

Additive requests and events (core-api.md gets a "profiles" bullet):

- `profiles.list`: every profile in order with its settings, members, exclusions and unread thread
  count.
- `profiles.create`, `profiles.update` (name, icon, colour, notification settings), `profiles.delete`,
  `profiles.reorder`.
- `profiles.set_member` (profile, key, include | exclude | none).
- `profiles.of_thread` (thread ID → the profiles it is in, and why: member, account, label) and
  `profiles.set_thread` (thread ID, profile IDs), which applies the include/exclude rules above for
  the Profiles… check boxes.
- `hub.threads`, `search` and `people.search` take an optional `profile_id`.
- The active profile uses the existing `prefs.get` / `prefs.set`.
- `device.timezone` (IANA name).
- Events: `profiles.changed`; `item.added` gains `delivery`, `profile_id` and `profiles`
  (section 4.3); `profiles.summary` (section 4.6).

The core computes a profile's conversation set once per hub read (account IDs, resolved thread keys
and label threads, minus exclusions) and filters conversations before rolling them into threads, the
same place the account filter is applied in `ListThreads`.

## 7. Build order (after approval)

1. Docs: views.md (Profiles section, rail, switcher, gestures, interactions), people.md (person
   members follow merges), data-model.md (tables), core-api.md, chat-networks.md and apps.md
   (notification decision, Android channels, summaries), sync.md (P2 list), roadmap.md (P1 row).
2. Core: schema v8, `store/profiles.go` (CRUD, membership, scoping, re-anchoring), the hub/search
   filter, the notification decision in `sink.go`, summaries and edges in the timer loop, API and
   tests.
3. App: `ProfileSwitcher.kt` (state, switcher, chip, swipe indicator), `ProfileEditor.kt`, the
   Profiles… check boxes, the additive hooks in HubScreen/ChannelRail, Android channels and summary
   notifications in `Notifications.kt`, `device.timezone` from `MostService`.

## 8. Open questions for Matus, with recommended answers

1. **Account in a profile, person not: show the person's whole thread, or only that account's
   conversations?** Recommended: only that account's conversations (conversation-level scoping), so
   Work never shows personal WhatsApp.
2. **Does adding a person also bring in the group chats they are in?** Recommended: no. Groups are
   added on their own (or arrive through an account).
3. **A chat in two profiles with different notification rules: who wins?** Recommended: the most
   permissive profile wins, and All's quiet hours cap everything.
4. **Should the active profile itself silence other profiles (like iOS Focus)?** Recommended: no for
   now; notifications follow each profile's own settings. A per-profile "notify only while active"
   switch can come later.
5. **Per-profile Android notification channel instead of the per-source channel for chats in a
   profile?** Recommended: yes, one channel per profile in its own channel group (option A in 4.4),
   so Android's settings can silence or re-sound a whole profile.
   - **And how does a notification show its profile next to B's network small icon?** Recommended:
     subText "Work · WhatsApp" plus the profile's accent colour; no badge drawn on avatars.
6. **Pins global or per profile?** Recommended: global; per-profile pin order later if missed.
7. **Calls outside business hours?** Recommended: shown silently (seen, not heard); hidden only by
   **Off** or a timed mute.
8. **When does a summarised profile's summary arrive?** Recommended: once, at the next schedule
   start, listing what is still unread.
9. **Search scope?** Recommended: the active profile, with a one-tap **Search everywhere**.
10. **Swipe left with only All?** Recommended: no-op (no `ProfileSwipe` is passed, so the hub does
    not move). Creating profiles stays in the switcher.
11. **Members by network ("all WhatsApp accounts, now and future")?** Recommended: not now; members
    are accounts, threads and labels. A new account is added to a profile explicitly.
12. **A built-in "Unsorted" view of threads in no profile?** Recommended: not now; All covers it.
