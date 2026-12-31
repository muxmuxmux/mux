# Views

Every view is a query over the store. Nothing is stored twice.

## Threads

The hub is a list of **threads**. A thread is the unit the user thinks in: "Nadja", "Fords group
chat", "that email thread", "dentist appointment". Every conversation and every activity resolves to
exactly one thread:

| What | Thread | Example |
|---|---|---|
| A 1:1 chat on any network, a 1:1 email thread, or an event or meeting with exactly one other person | the **person thread** for that person, with all channels merged into one row | "Nadja" (her WhatsApp + Messenger + emails + 1:1 calls and events) |
| A group chat with more than one other participant | a **group thread**, one per group | "Fords Adam Nadja Eve" |
| An email thread with more than one other participant | a **group thread** | "Re: Christmas plans" (Nadja, Marta, you) |
| An event or meeting whose other attendees are exactly a group's members | that **group thread** | "Fords dinner" in the Fords group |
| An email thread whose counterpart is not a known person | a **standalone thread** | newsletters, receipts, notifications |
| A GitHub issue, pull request or discussion | a **standalone thread**, one per issue (see [github.md](github.md)) | "initech/api#412 Fix login redirect" |
| A tracked delivery, flight or booking | a **standalone thread**, one per item, or one per trip that gathers several (see [tracking.md](tracking.md)) | "📦 Amazon: Wool socks", "✈️ AC 856 YYZ→LHR · Fri 12 Dec", "🧳 Trip to Vienna, Aug 2026" |
| An event or meeting with no other attendees, or with several that are not exactly a group | a **standalone thread** | "Dentist appointment", "Offsite planning" |
| A Facebook Marketplace chat on Messenger | a **Marketplace thread**, one per listing chat | "Dan · Central Vacuum Hose" |

- "Other participants" are the participant identities resolved to persons, excluding the user's own
  accounts.
- The thread is computed once per conversation and activity, and stored as `thread_kind` plus
  `thread_person_id` for person threads.
- It is recomputed whenever a conversation's participants change or persons are merged, split or
  regrouped.
- For chats, the room decides: a 1:1 room is a person thread and a group room is a group thread,
  even when only one other member is known yet. A 1:1 room whose other side is not known yet, or is
  the user's own account (saved messages), is a standalone thread.
- The user can merge the same group on several networks into one **merged group** thread (see
  [Merged groups](#merged-groups)).

### Merged groups

The user has groups with the same people on several networks, such as "Fords Adam Nadja Eve" on both
WhatsApp and Messenger. They merge them into one thread themselves; `mux` never merges groups on its
own.

- A merged group is one hub row and one timeline that interleaves the items of all its member
  conversations by `ts`. Received chat messages carry the sender's picture and the exact source
  network beside the name and bubble. They use the channel view's message actions and swipe-left
  reveal. The source label opens the original conversation.
- Its composer is the same Send button with a channel dropdown as the person view's (see
  [Reply channel](#reply-channel)). It lists the member conversations by network, and defaults to
  the one the user last sent in, otherwise the most recently active one.
- Tap a chat group's header to open its **conversation profile** on Android or Mac.
  Single-network and linked groups share the same layout. The page shows its picture, title,
  network badges, original conversations and members. Linked rows say "Linked by you".
  Tap a conversation to open it or a linked member to open their contact profile.
- The profile's **…** menu offers the existing local group actions: **Edit group name**,
  **Choose photo**, **Merge…**, and **Pin** or **Unpin**. The picture also opens **Choose photo**.
  Imported read-only history does not offer group edits. Email and GitHub participant profiles
  use the same conversation-profile layout. Their conversation actions remain in the thread
  header. Individual contacts have their own profile.
- On the profile of a single group or a linked group, **Edit group name** opens the name editor. The Inbox,
  group timeline and profile use the chosen name. **Use network name** restores the current
  automatic title. Other members see the original network names, which also stay visible on the
  linked group's original conversation rows.
- A Messenger group without a network title uses up to three joined members’ names, excluding the
  account owner, with a count when more names are known. The display follows the saved roster and
  uses only conversations in the current view. If no member names are available, it says
  **Messenger group**. The fallback is local and does not rename the conversation on Messenger.
- A single WhatsApp group's profile counts the joined participants in its saved network roster,
  including **You**, and omits the bridge's support account. Distinct WhatsApp recipients remain
  separate in this list even when both lead to the same linked contact profile. A joined
  participant whose contact is unavailable still has a row. A departed participant's old
  messages do not put them back in the roster. If the roster has not synced, the profile labels
  its fallback as known members.
- **Merge…** in the group profile and on a group row's long-press menu open
  [Merge groups](#edit-screen). Select other groups to combine or uncheck conversations to unlink
  them. A group suggestion also offers **Merge**.
- Every merge and split is recorded in the merge-op log (see [people.md](people.md#group-merging)).
- Only group chats take part. 1:1 chats, email threads, events and Marketplace threads are never
  merged into a group.
- A merged group's pin belongs to its anchor conversation, the member with the lowest local row ID.
- A member conversation still opens on its own in the channel view, from its "on …" network
  divider or the group profile.

### Marketplace threads

Messenger delivers Facebook Marketplace chats as group portals under the Marketplace parent (portal
`-12`, thread type Marketplace; see [chat-networks.md](chat-networks.md#facebook-marketplace)). They
are about a listing, not about a person, so they are a thread kind of their own:

- A Marketplace chat is classified as a **Marketplace thread**, never as a group or person thread.
- Its row shows a "Marketplace" label, the listing title and the other party's name. Messenger titles
  these chats "<other party> · <listing title>", which the row splits at the first " · ".
- Marketplace threads never join a person thread and never appear in a person's shared groups or All
  activity. Their participants are kept out of suggestions and the new-conversation contact list
  unless they also take part in some other conversation (see [people.md](people.md)).

## Times

Hub rows, All activity, call items, search results, send-later and broadcast status, reminders,
snoozes and notifications use the same friendly time format. The timeline's swipe-left reveal
shows the clock time ("14:05", with
the date above it when it isn't today: "Mon 23 Nov", plus the year in another year; see
[Message bubbles](#message-bubbles)). Only a message's **Info** shows the exact time to the second.

- Past: "now" (under a minute), "5 min ago", "2h ago" (under a day), "Yesterday", "3 days ago"
  (under a week), then "Mar 14", and "Mar 14, 2025" in another year.
- Future: "in 5 min", "in 2h" (under 6 hours), "Today 18:00", "Tomorrow 9:00", "Mon 9:00" (within a
  week), then "Mar 14 9:00", and "Mar 14, 2027 9:00" in another year.
- Times on screen update every minute.

## Buttons

Navigation and window controls are icons, the same on every screen; actions with a meaning of their
own keep their words.

- A screen's top bar uses a back arrow (described as "Back" for accessibility). A conversation
  opened directly beside the visible Hub omits that arrow. Narrow views and nested destinations
  keep it, and system and keyboard Back remain available. The same goes for full-screen views: the media viewer, album grid, PDF viewer,
  full-screen email and story viewer close with an ✕ icon ("Close").
- Small dismiss and overflow controls are icons too: the ✕ on the one-time code banner and on the
  composer's reply or edit bar, and the "⋯" menus of email attachments and Graph's
  moment lines (described as "More actions").
- Dialog buttons stay text, as Android draws them (Close, Done, Cancel, a dialog's own Back step), and
  so do labelled actions such as Share, Save, Copy, Change or Clear.
- **Menus have icons.** Every item of a dropdown menu starts with an icon for what it does, the same
  icon for the same action in every menu: the hub's "…", a row's long-press menu, the multi-select
  overflow, a message's long-press menu, the person, channel and group "…", the email "⋯", the
  Requests row menu and the settings menus. For example Pin, Mute (a struck bell) and Unmute (a bell),
  Snooze, Archive, Labels (a tag), Profile, Open in app (a box with an arrow
  leaving it), Reply, Edit (a pencil), Copy, Forward, Share, Info and Delete (a bin).
- Chat jumps, pinned rows and shortcut reordering use the same outlined up and down arrows.
  Drop-down and disclosure controls use a caret.
- In a menu of choices (a language, an account, a receipt setting) the current choice has a check
  mark in the icon's place.
- Destructive items (Delete, Delete for me, Exclude, a request's Delete or Decline) have their text
  and icon in the error colour.

## Opening screens

Screens open on a back stack: each screen opens on top of the one it was opened from, and Back
returns to it.

- **The back stack keeps each screen as it was.** Coming back to a screen shows it as it was left:
  its scroll position, the search field with its query and results, the chips and filters, the
  rail's selection and whether it is open, and the blocks that were expanded or collapsed.
- The hub stays alive under every other screen, so coming back to it reloads nothing and its list
  does not jump. Each open [Map](graph.md#map) keeps its loaded viewport and layers. Each open
  [Graph](graph.md#graph-page) keeps its loaded people, camera, filters, selection, and live layout
  while covered. Other covered screens keep their saved state and reload their content when shown.
- A screen that Back closed is forgotten: opening it again starts it afresh (the Map opened again
  from the rail, for example).
- The stack and the screens' state survive Android stopping the app in the background.
- **Screens slide in from the right.** An opened screen slides in from the right edge over the one
  below, which moves a little to the left and dims. Back plays the same motion in reverse. A screen
  that takes another's place (New conversation opening a chat) slides in the same way.
- On Android 14 and later the system back gesture drives that motion (predictive back): the top
  screen follows the finger to the right, uncovering the screen below, and letting go either
  completes Back or settles the screen back in place. A back gesture that starts while a screen is
  still sliding leaves that slide alone.
- **A slide always comes to rest.** However it is interrupted (a second Back during the slide, a
  gesture Android never reports as finished), the screens never stay part-way: anything still
  part-way after about a second with no gesture moving it snaps to its end, and so does a gesture
  that has reported no movement for a few seconds.
- With animations turned off (reduced motion), screens cross-fade without sliding, which Android
  shows as an instant switch.
- Dialogs, bottom sheets, menus and the full-screen viewers open over the current screen, outside
  this motion.
- On a wide window, Settings shows its sections beside its tabs within its own screen; a screen
  opened from a section slides in over Settings.

### Desktop workspace

At 900 dp and wider, the Mac Inbox uses three panes: the existing channel sidebar, the
current Inbox or channel list, and its open conversation, contact, Matter or email. The sidebar
is available while reading and keeps its profile control and collapse preference. The list stays
scrollable and searchable. Picking another row replaces the current detail and its nested pages.
Back closes a nested page before returning to its conversation or list. The conversation and
list keep their selection and scroll when the window is resized. With focus in the Home list or
sidebar, Option+Left and Option+Right move between configured Home pages.

Settings keeps its own sidebar across the full window. Dedicated destinations such as a map,
account setup and editors use the full window and Back returns to the same workspace. Below
900 dp the Mac uses the existing Home strip and screen stack. Android uses the existing layout
at every width.

## Hub list

<a id="follow-ups"></a>
### Matters

A Matter opens in the regular chat layout with the same message list, bubbles
and composer. The toolbar shows its title and avatar. The details card holds
the ongoing goal, short summary, next action, history and connections, including
messages, chats, contacts, calendar events and [tracked deliveries and flights](tracking.md#connections-on-follow-ups).
The same conversation can hold several Matters. A Matter can span several
conversations, and one item can be relevant to more than one Matter.
The shared Inbox rail shows active Matters and a Past divider. Rows show the
next action, or a one-line preview of the latest authorized thread entry while
unread. Inbox rows and threads share the same avatar: an explicit choice, then
a relevant calendar event (including birthdays), then a linked contact photo,
then the Matter glyph. A check badge marks a currently resolved Matter in
its thread header and Inbox row. The inset details card shows its current status
and next action and expands to show the summary, notes and connections.
Reading the thread marks through its last displayed entry. The thread labels
requested actions and recorded outcomes in plain language. The first saved
creation appears as a timeline entry with its original details and connections
when those sources are still accessible. An actual resolution
gets a checkmarked history entry. Reopening clears the avatar badge and preserves
the earlier resolution in history. Dismissal has its own status.
Use the existing composer for manual corrections.

Create Matters through Mux AI, by hand, or through enabled background processing
of incoming evidence. The regular Mux AI chat shows the background turn with its
expandable input, actual tool outcomes and links to any saved Matter. Approval
requests from ordinary Mux AI turns remain in that chat. An eligible local update
made from a Matter reply appears in the timeline after it is saved. Actions
that need review stop before running. The timeline explains where to continue
with the action. Earlier requests show their recorded outcome when available.
See [Matters and incoming processing](mux-ai.md#matters).
The Inbox **Search and add** button opens search for new conversations. A chat row or pin shows a Matter mark when an
active Matter is attached to one of its visible conversations. The mark counts each Matter
once, even if several sources in the row refer to it. A Matter can mark several different chat
rows. Active Matters with no linked chat shown in the current Inbox list have their own row,
ordered by meaningful activity.

The open conversation shows its linked active Matters above the message timeline. A single
Matter shows its title and actions directly. Several Matters can be expanded from one line.
**Open Matter with Mux AI** opens the Matter's chat. Back returns to the conversation and its
current draft. The regular conversation composer continues to talk to the recipient.
An icon dismisses a Matter in one click, including from its standalone Inbox row, and **Undo**
restores the previous status if that dismissal is still the current revision. Dismissed and
resolved Matters stop appearing in the chat. Their history remains available under **Past**.
The **Matters** sidebar filter shows one list, with active Matters first and
completed or dismissed Matters below **Past**. Search covers both sections
within the current scope. The wide detail pane and narrow Back
navigation preserve the Inbox position.

Detail shows the current status, progress, dates, exact permitted sources and
history. **Dismiss** is the only disposition button. Typed commands and dictation
use the same local composer. Dictation inserts reviewable text before Apply.


The hub list is the first screen.

- It shows one row per thread. Saved pins come first when shown (see [Pinning](#pinning)).
  Unmuted rows follow by last activity, newest first, then muted rows in the same order. When the
  sidebar filters to one or more networks, pinned chats appear in that ordinary order as rows
  without a pin mark. The core sorts before paging.
- The chronological chat rows have one compact divider above the first row for each past local
  calendar day represented by the visible rows' last activity. It reads **Yesterday** or a calendar
  date, with a year for dates outside the current year. Today's rows, future rows and days without
  rows have no divider. Rows with no last activity, the pin and story strip, Graph lifts and rows
  raised by due reminders keep their existing positions and do not create dividers. This applies to the main
  list, filtered chat lists and the Muted rail view. Search, Drafts, Snoozed, Archived, Requests and
  the separately expandable Muted and Past blocks keep their own layouts.
- **Me** combines verified self-to-self chats and the chats of nearby devices marked as yours.
  It opens the canonical self person's merged timeline. Send uses the selected chat's original
  account and route, with device names in the channel picker.
  Me uses the same composer, Select multiple picker and message actions as other person threads.
  Existing self-chat routes use their exact logged-in account or verified device. Multi-send
  offers one destination per network, with the same delivery and retry rules as other threads.
  Submitting clears the composer draft before sending, and the Inbox then shows message activity.
  Source badges fit above the bubble and wrap when space is limited. A definite route failure
  offers Retry and shows a short cause when available.
  A network filter narrows the row. Opening the person shows the full timeline within the active profile.
- **Muted rows** are dimmed (about 60% opacity on the picture and text) and show a small bell-off
  icon; their unread badge is grey instead of the accent colour. A row counts as muted when its
  chats are muted, when every account it is on is muted (account settings), or when it belongs to a
  muted profile. When the pin strip is shown, it also holds muted pins.
- Until the first hub list arrives after the app starts, a slim progress bar sits at the top of
  the list, with no words.
- An empty list says what is empty: "No drafts", "Nothing snoozed", "Nothing archived" or "No muted
  chats" under those rail filters, "No chats on <name>" under a network, account or label, "No
  results" for a search, and "Nothing matches these filters." under the filter chips. With no filter,
  "Waiting for chats to sync…" shows only while an account is still connecting or syncing its
  history; otherwise "No chats yet". With no account at all, the hub offers to add one.
- Once a chat account first finishes connecting, the top of the hub shows a one-time card, "Add
  more sources to fill your people graph", with **Add sources** and **Not now** (see
  [graph.md](graph.md#add-more-sources)). It never blocks the list, and either button retires it.
- The muted rows sit behind a **Muted (N)** divider row, where N is the number of muted rows. The
  block starts collapsed; tapping the divider expands or collapses it. The **Muted** filter shows
  only muted rows, expanded.
- A row with an unread message that mentions the user or replies to them shows an **@** badge
  next to its unread count (see [chat-networks.md](chat-networks.md#message-features)). A muted row
  with an unread mention sorts among the unmuted rows, not behind the **Muted (N)** divider, and
  keeps its muted mark. Reading the chat clears the badge, and the row returns to the muted block.
- A timed calendar event enters the hub at its first alert, or at its start with no alerts. Its
  latest reached alert or start sets its activity order, so any later message moves ahead of it.
  An all-day occurrence enters once at the beginning of its first local day. The sidebar's Calendar
  shows the full schedule. See [Calendar surfacing](calendar-meetings.md#surfacing).
- Each row has two lines: the name (with its label dots, pin and time) and a preview of its latest
  item with the unread count. There is no line listing the row's networks or accounts. While the hub
  is filtered to a network or account, a row's preview, unread count and time come only from that
  network's or account's conversations. The unread and mention badges fit on one line and keep
  the row height steady as counts appear, change or clear. Opening a chat or choosing **Mark read**
  or **Mark unread** updates its row immediately, including when returning to the list. Only the
  affected conversations contribute changed counts to a combined row. The list reconciles with
  the saved state, so messages arriving after a read can make the chat unread again.
- A fresh incoming reaction to your message can be that latest activity: the row shows who
  reacted and the kind of item, for example “Alice liked your photo”. It stays the preview until
  later activity replaces it or the target or reaction is removed. A draft still takes precedence.
- When a row's latest item is a call (the phone's call history, or a WhatsApp, Telegram, Messenger
  or other network's call), the preview line starts with the same call mark as the timeline's call
  rows (see [Bubbles](#bubbles)) and the network's icon, followed by the state and the network
  ("Incoming WhatsApp voice call", "Outgoing phone call") with its length when known ("Outgoing
  phone call · 4 min"), "Missed Messenger voice call", "Declined …", "Blocked …" or "Voicemail";
  a video call says "video call" ("Missed WhatsApp video call"). A missed, declined or blocked
  call's mark and text are in the error colour. Lengths read "45 s", "4 min" or "1 h 5 min". A
  draft still replaces the preview.
- While someone is typing in one of a row's conversations, its preview reads "typing…" in the
  accent colour ("Alice is typing…" for a group, "recording…" for a voice note), until they stop,
  send, or the indicator times out. A draft still replaces the preview.
- The avatar's badge says where the row lives. A row on one network shows that network's icon, even
  with several conversations there. A row that spans several networks shows a **network cluster**
  (see "Avatar badges" in [Network branding](#network-branding)). The badges leave the picture
  itself free, so a selection checkmark can sit on it.
- A GitHub row also shows GitHub's reason as a small chip before its time, for example "Review",
  "Mention" or "Assigned" (see [github.md](github.md#sync)).
- Rows have no divider lines between them, in the hub and search results; spacing
  alone separates them.
- A person row shows the person's picture and name; a group or standalone row shows the
  conversation's; a Marketplace row shows the listing as described in
  [Marketplace threads](#marketplace-threads). An email conversation keeps its subject as the title. Its avatar uses up to four other
  participants from stored From, To and Cc headers, most recently present first. A person appears
  once. One participant fills the avatar and several use the same member collage as a group
  chat. Each face uses the available local picture or the participant's initials. A sender's
  local picture follows [the sender logo priority](sender-logos.md#picture-priority): a contact
  or network photo, then the verified BIMI logo, then the domain's website icon while website
  icons are on. Any face still without a picture, sender or recipient, uses its domain's cached
  website icon under the same person, authentication and lookalike rules as the bubble header,
  unless the person pinned initials. The current
  profile limits which identity pictures are used. The account owner, blind recipients and deleted
  messages contribute no faces. The Hub, pins, thread search and email channel header show the
  same participant picture. A thread whose messages have no participant identities builds its faces
  from the From, To and Cc addresses of its visible messages, newest first, without the user's own
  addresses. Each face uses its domain's eligible website icon, else initials. GitHub's own
  notification addresses show the GitHub mark. Only a thread with no other address uses the generic
  mail avatar.
- GitHub issues, pull requests and discussions keep their thread title and use the same
  participant collage in the Hub, pins, thread search and chat header. Up to four other people
  come from locally stored, visible contributions on that exact thread and account. The opening
  author is selected first, followed by commenters and submitted reviewers in order of recent
  activity. The active profile limits which linked identity pictures are used. Each person appears once
  and uses a local photo or their initials. A saved chat picture takes precedence. With no
  eligible participants or saved picture, the avatar uses the GitHub mark.
- An avatar without a picture is a **letter avatar**: the title's first letter or digit, upper-cased,
  in bold. When the title is a phone number (only digits, spaces, `+`, `-`, `(`, `)` and `.`, with at
  least 7 digits, such as "+1 613-555-0123"), it shows the number's **last 3 digits** ("123")
  instead, in a smaller font so the three fit inside the circle at every size. A short code such as
  "69877" has fewer than 7 digits and keeps its first character. Every letter avatar follows this
  rule: hub rows, pins, chat and person headers, map faces, Android notification avatars (see
  [apps.md](apps.md#android-notifications)) and the initial tiles of an email thread's mosaic.
  Incoming mail refreshes mosaics in the affected threads after a burst of arrivals. Changes to
  shared sender names, pictures or groupings can refresh mosaics across threads.
- Person names show in full (see [people.md](people.md#person-name-and-picture)) on hub rows, in the
  person view's and channel view's headers and in the contact profile, ellipsized only when the
  space runs out. Only a group row's preview sender ("Dave: …") may be shortened to the first word.
- A row with an unsent draft previews it as "Draft: <text>" in place of the latest item (see
  [Drafts](#drafts)).
- While a mux assistant turn runs, the mux assistant's row previews its live status in italics,
  for example "Thinking…", "Searching email…" or "Typing…", in place of the latest item, and a
  background rule turn shows "Working…". A draft still takes precedence. The preview returns when
  the turn ends (see [mux-ai.md](mux-ai.md#replies)).
- A row with a pending scheduled message shows a small clock mark at the start of its preview
  line, where a draft's "Draft:" sits, in the same colour as the reminder line (see
  [Pending scheduled messages](#pending-scheduled-messages)).
- Archived rows are hidden from the hub and listed under the rail's [Archived](#archive) filter. A row whose
  snooze has come due sits at the top of the unpinned rows with a "Snoozed" mark (see
  [Reminders and snooze](#reminders-and-snooze)).
- Tapping a row's picture selects the row and starts [multi-select](#multi-select); tapping the
  rest of the row opens it.

### Opening the app

Everything the hub shows is stored on the device, so opening the app never waits for a network.

- The hub draws the list it last showed at once, in its first frame, and replaces it with the
  core's answer when that arrives. The app keeps that last list in memory while its process lives
  and in one file in its private storage for a cold start. It keeps only the first screen (40
  rows) of the unfiltered hub (the remembered channel and profile apply, the filter chips do not),
  and replaces it as the hub refreshes, writing the file at most every few seconds.
- The [pin strip](#pinning) draws cached statuses and Steam activity at once, using the snapshot of
  the remembered profile. Stories appear after local Core has checked the account preferences, even
  on startup. That check uses local data and needs no network.
  - A status past its expiry shows its stored after-expiry text, if any. Steam game activity from
    a snapshot older than 15 minutes is dropped.
  - Online people are never cached: the online tier appears only from live presence.
  - Hiding a person from Graph removes them from every profile's snapshot at once. A live answer
    reflects every other change to who may appear.
- On Android the core opens off the main thread, so the first frame never waits for it: the hub
  and the pin strip draw their snapshots while it opens, and every request the screens make waits
  for the open rather than failing. Notifications and the background service start once it is
  open.
- While the app is in the background, the hub, the rail's counts, profiles, the pin strip's
  online, Steam and nearby tiles, and Graph do not read the core. Changes that arrive meanwhile
  are read once when the app shows again.
- The first request after opening asks for that first screen only. Inbox and filtered chat
  lists load the next bounded page as the user approaches the end. Pages retain the selected
  profile, channel and filters, and extend the existing list without resetting its scroll position.
  The app decodes rows off the main thread. The rail's full chat read follows the first visible chat
  list read. A live refresh displays the newest page when it arrives and keeps already loaded rows
  visible while checking the remaining pages against the current sort and filter.
- The core answers the hub from the store as soon as the store is open, without waiting for any
  network to start, connect or catch up (see
  [architecture.md](architecture.md#the-uis-reads)).
- The first answer is scoped to the remembered profile, so an unscoped list never flashes before
  it.
- The log records, with counts only, when the hub first showed rows and whether they came from the
  snapshot or the core, and how long after the core's start the core first answered the hub list
  itself (not the Archived or Snoozed lists or the rail's counts of them).

### Top bar

- During [multi-select](#multi-select) the contextual selection bar replaces the top bar.
- The top bar shows the lowercase mux wordmark, or the selected
  channel's icon and name (see [Channel rail](#channel-rail)). A **Connect** button (a person with
  a plus) opens [Connect](#connect), followed by a plain person icon labelled **My profile** and a
  "…" overflow menu. **My profile** opens the primary [self profile](people.md#marking-yourself),
  or **My addresses** if none exists. **Message me** opens the same existing scoped self chat as
  **Me** in the Inbox. Search opens from the hub's floating buttons (see [Hub buttons](#hub-buttons)).
  Tapping the wordmark or channel name opens or closes the channel rail. The active profile is
  marked in the rail's [profile switcher](#switching-profile).
- MCP clients with tool or operation activity have chat rows in the Inbox's main list (see
  [mcp-server.md](mcp-server.md#client-activity-chats)). Connections by themselves do not add a row
  or move it.
- The overflow menu is short and holds only quick, frequent actions, in this order:
  - **Changelog**, the offline [version history](apps.md#changelog) with a **NEW** divider when entries were added since the last visit;
  - **Search**, which reveals the search area with the field focused (see
    [Search and filters](#search-and-filters));
  - **Incognito**, a toggle (below);
  - **Scheduled**, only while messages are scheduled (see
    [outbound.md](outbound.md#send-later));
  - **Sharing live location**, only while the user shares a live location, with a green badge
    holding the number of shares. It opens the list of running shares with **Stop** and **Stop
    all** (see [location-sharing.md](location-sharing.md#sending));
  - **Merge suggestions**, only while there are open merge suggestions, with a green badge after
    its name holding their number (the same count as the suggestion cards on the
    [Merge suggestions page](#merge-suggestions-page)).
    Its icon is two lines joining into one. It opens the suggestion cards on their own page;
  - **Accounts**, always, with the Accounts icon (two linked rings). It opens the
    [Accounts page](login-and-health.md#accounts-page) directly, the same screen as Settings →
    Accounts. While any account is [failing](#failing-accounts), it shows a red badge after its name
    with the number of failing accounts;
  - **Settings** (see [Settings](#settings)).
- The overflow button shows a small dot: red (the error colour) while any account is
  [failing](#failing-accounts), otherwise green (the app's accent colour) while merge suggestions
  are present. Accounts and Merge suggestions show their own counts when applicable.

#### Failing accounts

An account is **failing** while it [needs attention](login-and-health.md#needs-attention). The core
decides it with one rule and sends it with each account, so the hub's count and the Accounts page
always agree: every account counted here is red on the Accounts page, with its reason shown on the
row. Account recovery actions are in account settings. Provider archive issues appear in Imports.
The hub reads the accounts again whenever one changes, whenever Google Photos changes, every five
minutes, and each time the hub shows again, such as back from Accounts.
- **Incognito** in the hub overflow toggles privacy for all chats. The menu entry has a checkmark
  while enabled. The current inbox, search, filters and scroll position stay in place.

### Incognito

Long-press a chat and choose **Always use Incognito** to keep that chat in Incognito when the
global switch is off. **Clear chat Incognito** removes that chat's own setting. The chat's menu
offers the same actions. For a merged row with several eligible native conversations, choose
the exact conversation to change. Every chat stays in its usual place.

Settings → Privacy & security → **Incognito** has these switches:

- **Suppress read receipts:** keep read status local when opening an Incognito chat.
- **Suppress typing indicators:** hide your typing from others in Incognito chats.
- **Show “Send receipts now” bar:** put the receipt action above the composer when it applies.
- **Always view stories in Incognito:** keep story views local even when global Incognito is off.
  It is off by default. In story Incognito, **Mark seen** is available where the network supports it.

Incognito never announces your online presence on any network. The page states the WhatsApp
side effect: *While mux is open and Incognito is off, you show as online on WhatsApp, as when
WhatsApp is open on your phone. Incognito keeps you offline there, and WhatsApp may then show
no one's online status in mux.* Others' presence that arrives without your own keeps showing in
the hub's online tier (see [Incognito and presence](safety.md#incognito-and-presence)).

Opening a chat clears its unread count on this device. When an outgoing message is successfully
posted, supported receipts for earlier messages in that same conversation still go out. See
[chat-networks.md](chat-networks.md#incognito).

The **Fetch link previews** switch is on Privacy & security under Links. It is off by default.
When on, links without a preview from their network can get one from the site. The site sees your
IP address and that you got the link. Incognito and Bitchat chats do not fetch previews (see
[chat-networks.md](chat-networks.md#link-previews)).

### Channel rail

The sidebar and Home pages share a horizontal strip on Android and on a Mac window narrower
than 900 dp. Its default
order is **Sidebar · Inbox · Calendar · Sidebar**. Both ends show the same
sidebar at its established platform width. At either end, the adjacent full-width
page remains visible beside the sidebar. It translates by the sidebar width
and clips at the window edge. Inbox and Calendar may both be moved or removed from Home. Calendar
requires availability. If no eligible Home pages remain, the app uses Inbox.

Home pages fill the available width. A horizontal drag moves the already laid-out
adjacent pages with the pointer. Each page keeps its full layout width. In a compact Mac window,
horizontal trackpad scrolling follows the same strip and settles at most one page
per scroll gesture. Mostly vertical gestures and gestures already claimed by content
stay with that content. The selected page stays active through the drag and settling.
A canceled drag keeps its route, scroll position, and active readers. A completed
drag activates the new page once it settles. Sidebar buttons, keyboard navigation,
and accessibility actions reach the same pages. Neighboring pages can draw cached
content while the strip moves. Chat-list reads and refresh work follow the selected
page. The Home strip and its mounted pages share one subscription for the current
profile's sidebar counts. Profile or Incognito changes refresh those counts.
Returning to a Home chat list reuses its loaded rows and paging cursor when the
list has received no changes. Updates while the page is away are picked up when
it settles. Returning to the app after it was in the background refreshes the list.

The sidebar marks **Home pages** above a divider. Reorder pages there, or move
eligible special views, account views and groups across the divider to add or
remove them. A collapsed group is one page. Ungrouping keeps its saved slot for
regrouping and lets its exposed members be configured independently. Hidden or
unavailable items keep their saved placements and reappear when eligible.

Swiping moves between the permanent Home pages and the two sidebar stops. Opening a
destination from a sidebar row, a chat, Settings or a Home button pushes it over
the strip with the regular screen animation from the trailing edge. The strip is
covered while the destination is open. Back takes each screen off that stack
and reveals the same Home page or sidebar stop, with its scroll and filters
preserved. **Browser** is a sidebar destination with its own tab strip and address toolbar.
See [Browser workspace](links.md#browser-workspace). Horizontal navigation does not change profiles. Tap the profile control
to cycle profiles or hold it to pick one.

- The rail's top section holds the hub's own views, in this order:
  1. **Inbox**: the whole active profile (see [Profiles](#profiles)), no channel filter.
  2. **Drafts**, while any draft exists, with a count badge: filters the hub to the threads with a
     draft (see [Drafts](#drafts)). It is hidden when there are no drafts.
  3. **Map**, while Graph is on (see [graph.md](graph.md#in-the-channel-rail)), drawn as a folded
     map: opens the world map. It is absent while Graph is off or paused. While anyone in the
     active profile is sharing a live location with the user, it carries a small green **live
     dot** where other entries have their count badge, with a gently pulsing ring (a still dot
     with the system's reduced-motion setting); at the labels stage its name reads "Map · 2 live".
     The dot goes as soon as no live share remains, whether a share was stopped or ran out.
  4. **Graph**, while Graph is on (see [graph.md](graph.md#graph-page)), drawn as three linked dots:
     opens the Graph page, a live picture of everyone and their links. It is absent while Graph is
     off or paused.
  5. **Photos**, drawn as a picture, appears while anyone has imported photos. It shows people
     and their photo previews in the hub with the rail still available. A person's name opens their
     [contact profile](#contact-profile). Their preview opens **Photos with <name>** (see
     [google-photos.md](google-photos.md#photos-with-a-person)).
  6. **Send later** shows scheduled messages in the hub with the rail still available (see
     [outbound.md](outbound.md#send-later)). It shows a count while messages are pending and an
     empty state when the list is empty. Rows match Inbox chats and open the scheduled message
     panel or the exact sent item in its conversation.
  7. **Snoozed** opens the hub's snoozed chats filter (see
     [Reminders and snooze](#reminders-and-snooze)). It shows the count while any snooze is pending.
     Both entries appear at normal opacity when their count is zero.
  8. **Archived**: filters the hub to the archived threads (see [Archive](#archive)). It has no
     unread badge.
  9. **Muted**: filters the hub to the muted threads, like the **Muted** filter chip (see
     [Hub list](#hub-list)). It has no unread badge.
  10. **Mentions**, while any thread has an unread mention, with a count badge of those threads:
     filters the hub to the threads with an unread message that mentions the user or replies to
     them, muted or not (see [Hub list](#hub-list)). It is hidden when there are none.
  11. **Requests**, while there is something in Requests, with a count badge of pending requests:
     filters the hub to the pending requests, shown in place of the hub's rows with the rail still
     open; the top bar shows "Requests" (see [requests.md](requests.md#requests-view)).

  Drafts, Snoozed, Archived, Muted, Mentions and Requests are filters, like the channels below: tapping one
  narrows the hub list in place, the rail stays open, and the top bar shows the filter's glyph and
  name ("Archived"). Rows under them work as in the hub, with their long-press menu (Unarchive on an
  archived row) and their "Snoozed until …" mark, and the muted rows are not folded away; under
  Requests the rows are the pending requests with their own actions, at most two on the row and the
  rest in its menu (see [requests.md](requests.md#requests-view)). Search under any of them is
  the full search (people, chats, messages and content) scoped to that filter's threads (see
  [Search and filters](#search-and-filters)). Map opens its own screen and leaves the hub's filter as it was.
- Below the top section, under a thin divider, come the channels in **groups**, in this default
  order:
  1. **Phone**: the centered floating dial pad on devices with a dialer. Use the field above it to
     enter or edit the dialed number. Recent numbers and matching contacts scroll behind the pad
     and remain visible above and beside it. **Message** is on the list rows. When Rotary is
     selected, the phone body itself floats over the list and holds the controls beneath the
     wheel. The gap below the floating pad matches the sides where space permits. **Call history**
     opens the filtered call list (see
     [phone.md](phone.md#in-the-hub)).
  2. **Chats**: the messaging networks, WhatsApp, Messenger, Telegram, Signal, Google Messages (SMS
     and RCS), Slack, Discord, Matrix, IRC, XMPP, LINE, Google Chat and any other chat network. Google Messages
     is here, not under Phone: its SMS and RCS threads are conversations with people, read and
     answered like any chat, while Phone holds only calls.
  3. **Social**: Reddit, X, Instagram and LinkedIn.
  4. **Email**: one member per Gmail or Outlook account, Gmail first.
  5. **Developer**: GitHub, with one member per account and its organizations and repositories.
  6. **Nearby**: the local exchanges that need no server: Quick Share (see
     [nearby-share.md](nearby-share.md#what-the-user-sees)), Bitchat, LocalSend, KDE Connect and
     Bonjour.
  7. **Travel**: Tracking's flights, stays, car rentals, rides, bookings and trips, one member per
     type the user has.
  8. **Shopping**: **Orders**, **Deliveries** (Tracking's parcels, see
     [tracking.md](tracking.md#what-the-user-sees)), **Returns** (orders with an open return),
     **Price watch** and **Marketplace** (Facebook Marketplace's chats, see
     [Marketplace threads](#marketplace-threads), and the Kijiji and Craigslist listing chats), one
     member per type the user has (see [shopping.md](shopping.md#sidebar-and-search)). The tracking
     views of what the user buys sit together here; Travel keeps the flights, stays and rides.
     Order, parcel and listing chats show their product pictures, one or a mosaic, else the store's
     logo (see [shopping.md](shopping.md#chat-pictures)).

  Within Chats and Social, the known networks come first (WhatsApp, Messenger, Telegram, Signal,
  Google Messages; Instagram), then any other in alphabetical order. A network with several
  accounts has one member per account. The members come from the accounts themselves (and, for
  Travel and Shopping, from the chats there are), so every connected network shows,
  including ones added later, in its default group and position.
- Empty categories take up no space. **Automatic** groups two or more visible members. One visible
  member appears directly, such as WhatsApp when it is the only chat network. Developer groups
  its GitHub accounts by default, including one account. Edit mode can explicitly group or ungroup
  any category with members. Ungrouped members are separate, movable rows in the network section.
  Organizations, repositories and guilds stay with their parent account.
- A group is one tile with its own glyph (a handset, a speech bubble, two people, an envelope,
  GitHub's mark, radio waves, a plane, a tag) and the summed count of its members. Its tile is the
  group's **header**. It has extra space above and below, the group's name under the tile in a
  heavier weight than an account's tag, and a small chevron on
  the tile's lower corner that points down while the group is folded and up while it is expanded.
- **Tapping a folded group** expands it and filters the hub to everything in it (all email
  accounts, every chat network). **Tapping an expanded group** folds it again. Folding never
  leaves the filter on a member that is no longer visible: if a member of that group was selected,
  the selection becomes the whole group; any other selection stays as it is. Tapping a member
  narrows the hub to that member and leaves the group expanded. Several groups can be expanded at
  once, and selecting something outside a group (Inbox, another group, a label) does not fold it.
  A group whose member is selected is always shown expanded, so Back from a member to its group
  keeps it open. Expanding and folding animate briefly, and happen at once with reduced motion.
- An expanded group reads as one unit: its header and its members share a softly tinted container
  with rounded corners, a thin outline and extra vertical padding. All glyphs share the header's
  center line in both rail widths, and the guide line runs beside the members in the left margin.
  The member tiles are 40 dp with 20 dp glyphs. Other rail tiles are 48 dp with 25 dp glyphs.
  A folded group is just its header.
- Which groups are expanded is a global preference (`hub.rail_expanded`, see
  [data-model.md](data-model.md#preferences)) and survives restarts, like the rail's open state.
- Filtered to Deliveries or Travel, the hub lists trips in place of the items they gather and the
  items in no trip, the active ones first, then a collapsed **Past (N)** section (see
  [tracking.md](tracking.md#trips)). A tracking chat or trip shows the emails and texts it gathers as
  their own bubbles, each under a small "from … email" label; those emails and texts do not also
  show as hub rows unless **Show tracked emails separately in the inbox** is on (see
  [tracking.md](tracking.md#folded-in-the-hub)), under a one-line status pill floating at the top
  that expands to the full card on a tap (see [tracking.md](tracking.md#collapsed-and-expanded)).
- While a custom profile exists, the rail lists the active profile's channels: those with at least
  one conversation in the profile, plus every account that belongs to it even before it has any
  conversation with messages (a freshly linked Signal account has none until a message arrives).
  An account that is a member of a custom profile belongs to it; an account no custom profile
  claims belongs to Global. Labels are listed when they have at least one thread in the profile.
  Groups are made from these, so a group may have fewer members, or be a single member, in one
  profile than in another.
- The unit under a GitHub account is the **organization** (the repository owner, such as
  "initech-inc" or "alice-example"), not the repository. While the hub is filtered to a GitHub account,
  or to one of its organizations or repositories, the rail lists that account's organizations right
  under its member, most recently active first, each a small tile with the organization glyph, its
  unread badge and the owner's name (at most 8 characters) as its tag. Tapping an organization
  filters the hub to all of its repositories, and the top bar shows the owner's name. While an
  organization is selected, its repositories follow it as a finer filter, each with the repository
  glyph and its name as its tag; tapping one filters to that repository and the top bar shows
  "owner/name". Only organizations and repositories with a thread in the active profile are listed,
  at most 12 organizations and 12 repositories. The account is the member used to count groups.
- Discord guilds follow the same pattern: while the hub is filtered to a Discord account (or to
  Discord, with one account), or to one of its guilds, the rail lists that account's bridged guilds
  that have a conversation right under its member, most recently active first, at most 12, each a
  small tile with the Discord glyph, its unread badge and the guild's name (at most 8 characters)
  as its tag. Tapping a guild filters the hub to that guild's channels, and the top bar shows the
  guild's name. DMs and group DMs are under the account's own entry only.
- Hub rows stay one per thread: each GitHub issue, pull request or discussion is its own row titled
  "owner/repo#123 Title", never merged per repository or organization.
- After the groups, under a divider, **each label is its own entry** (see [Labels](#labels)): a dot
  in the label's colour with the same unread badge. Labels are not gathered under a Labels group, so
  each is one tap away and can be moved and hidden on its own. Tapping one filters the hub to the
  threads with that label, and the top bar shows the label's name.
- The rail uses a 48 dp tile for each main entry and a 40 dp tile for a group member. Navigation
  glyphs and provider marks fit within 27 dp on main entries and 22 dp on group members. The tile's
  description names it for accessibility. Counts reflect the active profile.
- The icon-only rail is 64 dp wide. An 8 dp gap separates the tiles and provides the rail's outer
  margins. Both Android drawer stages and desktop sidebar widths use the same icon and tile sizes.
- Every count on the rail (unread on a channel, group or label, and the Drafts, Send later, Snoozed
  and Requests counts) is a small, quiet badge: about 10 sp, in the secondary text colour on a
  neutral pill with even padding and a thin ring in the rail's colour, never the accent fill. It
  reads "99+" above 99. It stays legible in light and dark themes. A group's count is the number of
  unread threads in all of its members together.
- Only where a network has several accounts does a short tag (at most 8 characters) sit under the
  tile, to tell the accounts apart: an email address's local part ("smotana"), a phone number's last
  four digits ("…0980"), or otherwise the start of the account's name (such as a workspace name). A
  label entry has its name's first 8 characters as its tag, since a dot alone does not identify it.
- A group page uses all its eligible members. An individual account or label page uses its
  exact channel filter. Search follows the page scope. Selecting the same page keeps its position.
- Back leaves selection, editing and search before leaving the current page.
- At the very end of the list, a plain **Edit** button (a pencil, drawn on the rail's background
  without a tile) puts the rail in **edit mode**. Long-pressing any tile does the same, as on a
  phone's home screen. In edit mode:
  - The tiles wiggle gently (they stay still with reduced motion) and taps no longer filter.
  - Drag a row by its three-line grip to reorder it. The grip also offers **Move up** and
    **Move down** accessibility actions. Vertical gestures elsewhere scroll the rail. Reorder top
    entries in one sidebar order. Moving a row across the Home divider changes whether it has a
    permanent page. Reorder members separately within an expanded group. A group header tap still folds or expands it
    in edit mode, leaving the filter as it was.
  - A right-side eye toggles **Show** or **Hide** for each optional entry. Hidden views, networks,
    groups and labels stay in their saved positions, dimmed in the edit list. The eye on each row
    restores it. The top entries also appear in edit mode when their data is unavailable. **Inbox**
    and the edit control stay accessible. Hiding affects sidebar presentation.
  - A separate button on each category header switches between **Group** and **Ungroup** in one
    tap. An ungrouped category has a faded header at its saved position in edit mode with the
    Group button. Its member rows stay independently movable. Tapping a grouped header itself
    still folds or expands its panel. A category follows its automatic layout until the first
    explicit switch. The choices preserve visibility, exact destinations and member order.
    Ungrouping a selected group returns to its single visible member or Inbox.
  - A **+** appears after the entries. It offers **Add account**, which opens the Accounts
    screen (see [login-and-health.md](login-and-health.md#accounts-page)), and **New label**, which
    opens the Labels screen. Outside edit mode the rail has no +.
  - The Edit button becomes **Done** (a check mark), which leaves edit mode. Back leaves it too.
- The order, hidden entries and grouping overrides are a global preference (`hub.rail_layout`, see
  [data-model.md](data-model.md#preferences)) and survive restarts. An entry added later (a new
  network, account or label) takes its default place: right after the entry that precedes it in
  the default order, among the user's own order.
- A layout saved while Deliveries was a group of its own is migrated when it is read, keeping the
  user's other choices: the Deliveries group's place in the order is taken by Shopping when the user
  never placed Shopping (otherwise it is dropped, and Shopping keeps its own place); a hidden
  Deliveries group becomes a hidden Deliveries member of Shopping; Deliveries takes its default
  place among Shopping's members (right after Orders) unless the user ordered them; and a selected
  Deliveries group is restored as the Deliveries member. Every other order, member order and hidden
  entry is kept as it was.
- Only the **profile switcher** stays in place, at the very bottom left of the rail under a divider,
  while the list above it scrolls. It shows the active profile (see [Profiles](#profiles)).
- The channel filter combines with the other filters (see [Search and filters](#search-and-filters)).

### Calendar

The sidebar's **Calendar** item focuses its Home page when configured there. The date title opens a
month picker. The bottom-centre date controls go to the previous period, today, or the next
period. **Search** opens the app's search field for calendar events. Back closes search and returns to the same Calendar view and date. Calendar
supports Schedule, Day, 3 days, Week and Month. **Calendars** provides profile-specific visibility
and a default writable calendar. **Add calendar → From link** in Calendars adds a read-only
subscription. The **New event** plus and **Edit** open a full event page. Event text in the grids
wraps to fill its block and is cut off at the edges, never ellipsized. See
[Calendar view](calendar-meetings.md#calendar-view) for the provider and reminder rules.

### Search and filters

Search fields share the Hub's rounded input, keyboard search action, and clear button when text is
present. Screens supply the hint and retain their existing filters, scope, and results. An exit
arrow appears when the field enters and exits a separate search mode.

People pickers use saved people from the active scope. A flow can narrow eligibility to known
contacts, mergeable identities, or candidates for a specific action. Compare keeps its strict
profile selection. Hub and Directory can also show live provider results with their existing
account and network constraints. Candidate eligibility applies before the display limit. For
multi-select, chosen people stay at the top while the query changes. A check in the avatar slot
marks a selected result, and tapping it again removes that selection.

The search field and the filter chips sit in a search area above the list, as part of the same
scrolling page.

- The search area is hidden by default, so the list starts right under the top bar. Pulling the
  list down refreshes it (see [Hub buttons](#hub-buttons)) and never opens search.
- **Search** in the overflow menu focuses the current view's search field and shows the keyboard,
  including with an active rail or filter. The **Search and add** floating button opens the same
  search in Inbox. From a filtered view it opens a separate Inbox Search in the current profile,
  so Back returns to the previous view and its filters.
- While search is open, a query is typed or a filter is active, the area stays shown, and scrolling
  does not hide it. Each filter chip is turned off by tapping it again; there is no Clear chip.
- The search field searches people (including people with no chat, people found by where they
  live, where they work, their groups and circles, and live results from the networks), chats and
  messages, ranked within their result sections (see [Search](#search)). The channel rail filters
  networks, accounts, Gmail and user labels (see [Labels](#labels)), GitHub repositories, Muted,
  Drafts, Snoozed and Archived. Marketplace chats have no filter of their own; they show
  under Messenger and under the rail's Shopping group.
- **One chip row**, the same before and while searching. People and groups are always searched,
  so there is no people or groups chip. Instead, **type chips**, each with its glyph, pick what kind
  of content to find: **Photos**, **Videos**, **Files**, **Audio** (voice notes and audio files,
  searched through their transcripts too), **Locations** (shared locations), **Links**, **Events**
  (calendar events) and **Calls**. They are single-select: none is selected at first, which means
  everything; choosing a type selects only it (choosing Audio while Files is selected deselects
  Files), and tapping the selected type deselects it. There is no All chip. Choosing a type enters
  search mode. A type shows only matching messages of that type, best matches first; with an empty
  query it lists the newest content of that type.
- After those, **tracking chips** pick tracked items (see [tracking.md](tracking.md#in-search)):
  **Deliveries**, **Orders**, **Returns**, **Flights**, **Stays**, **Car rentals**, **Rides** (taxis and ride-hailing, by
  service, place and date), **Bookings** (trains, buses, events and restaurants) and **Trips**. Each shows only while the user has at least one item of its kind,
  and they are in the same single-select row. With an empty query, a tracking chip lists its items
  active first (the soonest upcoming or most recent first), then past ones, newest first.
- The row ends with the hub list's own two filters, which nothing else offers: **Unread** and,
  while Graph is on, **Moments** (see [graph.md](graph.md#inbox-lifts-and-the-moments-filter)).
  They are chips like the others (the same shape, height, corners and glyph slot, with no divider
  before them), and the **whole row is single-select**: choosing Unread clears a chosen type,
  choosing a type clears Unread or Moments, and tapping the selected chip clears it. Unread and
  Moments narrow the hub list only; search results ignore them. There are no network, account,
  label or Muted chips.
- The rail stays usable while searching. Tapping a channel or filter keeps active search open and
  re-scopes the results to it. If search and its list filters are inactive, switching the rail
  leaves the search area fully hidden. Selecting Photos or Send later, tapping a destination (Map, **+**), or opening
  Settings leaves search and goes there.
- Search follows the **channel rail**: while the rail is filtered to a network (Phone included), an
  account, a label, a GitHub organization or repository, a Discord guild, Drafts, Snoozed, Archived
  or Muted, search covers only that channel, with the full ranked search. Local results are only its conversations and the people in them (for a
  network or account, also everyone with an identity on it); live network results ask only that
  network's or account's accounts, and none for a channel that is not a network or account.
- While a custom profile or Global is active, message search covers only that profile's
  conversations, person results cover people with a conversation in it, eligible Google Photos
  people, and local contacts of the selected network or account in that profile, and live network results
  only the profile's accounts (see [Search](#search)). Search always covers the active profile,
  as the hub does; there is no choice of scope in search. To search everything, the user switches
  to **All**.
- **Search mode.** Focusing the field, typing, or choosing a type chip enters search mode. In
  search mode:
  - The field is a rounded, filled bar in the theme's surface colours. A **back arrow** starts the
    field in search mode. Outside search mode the field starts with a search glyph.
  - The back arrow exits search: it clears the query and the type, hides the keyboard and shows
    the hub list again, as it was.
  - On an upward drag from the search controls or an empty search area, the search controls and
    page follow the finger up to the Hub list’s normal position. If a filter keeps the search
    controls pinned, the swipe leaves them in place. A short or canceled drag settles back. A
    completed swipe closes search and dismisses the keyboard, just like the back arrow. Swipes
    that scroll the results leave search open.
  - The **✕** appears when the field has text. It clears the text and leaves search open.
  - The search bar and the type chips stay pinned at the top while the results scroll, so the
    back arrow and any displayed ✕ stay reachable. Scrolling the results hides the keyboard.
  - Before anything is typed, search on a network or account shows its saved local contacts in the
    active profile, including people with no chat. More contacts load as you scroll. An empty
    query makes no live network request. Otherwise the results area says what search finds
    ("Search people, chats and messages"). On Android, while `mux` is the phone app (see
    [phone.md](phone.md#default-phone-app)), the **Dial pad** floating button opens the empty All
    search with the **dial pad** there instead:
    - The search opens without the keyboard and shows recent distinct numbers from saved call
      history, newest first, when call history access is on. A tap fills the number.
    - Digits from the pad and text from the keyboard search only saved contacts with a dialable
      number in the active profile. A contact matches a name word prefix, digits within a
      number, or the letters on the keys (T9: 2 = ABC, … 9 = WXYZ). Number matches come first.
      Accented letters match their base letter. Phone contacts need contacts access.
      A name search gives the results the keypad's space until a number is chosen or the query is cleared.
    - Each match shows its name, the matching number and **Call** and **Message**. Tapping the
      row puts the number in the field. **Call** places the call as the pad's Call does.
      **Message** hides the pad and searches for the number, so the person and their
      conversations show as usual.
    - The pad spans the full width of the screen. The search field is the dial entry, and matching
      contacts sit between it and the keys. The 12 keys form a 3 × 4 grid of equal, large keys,
      each at least 64 dp tall, with the letters under each digit. Holding 0 types +.
    - Below the keys, one row holds the contact button on the left, a large green **Call** in the
      centre, which places a call to the typed number as on the dial pad, and ⌫ on the right,
      which deletes a digit (holding it clears them) (see [phone.md](phone.md#placing-a-call)).
      **Text**, above the matching contacts, hides the pad and searches for the number, as a
      match's **Message** does.
    - With **Dial pad style** set to **Rotary** (the Phone account's settings; Keypad by default,
      see [phone.md](phone.md#rotary-dial)), a drawn rotary phone replaces the keys and the green
      **Call**. The number, the matches, **Text**, the contact button and ⌫ stay where they are. Digits are dialled
      on the wheel, and lifting the handset places the call.
    - Clearing the field shows recent numbers again. A search with no matches says **No matching
      contacts**. **Regular dial pad** below the rotary pad switches to Keypad for that opening
      and keeps the typed number and matches. Reopening uses the saved style.
  - Entering and leaving search fade the hub list and the results into each other.
- **System Back** (gesture or button) in search mode dismisses search in one step, whether the
  field has focus or not: it clears the query and the type, hides the keyboard and closes the area.
  When the system closes the keyboard by itself, search stays open, unfocused, and the next Back
  closes it. Back never closes the app while search mode is on.
- The hub keeps its state while the user is in another screen: after opening a thread (or any other
  screen) and coming back, the query, the filters, the selected channel, whether the search area and
  the rail are shown, and the list's scroll position are as they were.
- The search area and the channel rail are independent and can be open at the same time, opened and
  closed in any order: the rail takes horizontal swipes.
- Back first leaves search (in one step), then returns a rail selection to Inbox (see [Channel rail](#channel-rail)); it never closes the rail.
- Revealing, hiding, opening and closing animate with a non-bouncy spring at the display's frame
  rate, without stutter on a long list.

### Hub buttons

- Floating controls share the hub's trailing edge with 12 dp between them. From the bottom:
  1. The round search-and-add icon opens search with the field focused. Its accessibility label
     is **Search and add**. Search finds existing chats and starts [new conversations](#new-conversation),
     Groups, and Blasts.
  2. **Dial pad** opens `mux`'s dial pad in search while `mux` is the phone app (see
     [phone.md](phone.md#default-phone-app)). Otherwise on Android it opens the phone's dialer with
     no number. It is absent where nothing can dial, such as the Mac.
- When **Floating Mux AI** is enabled, its launcher has its own bottom slot on the same edge.
  It stays available when the ordinary controls hide on scroll. Away from the hub's button area
  it uses its floating position.
- An absent button leaves no gap. Opening or returning to the hub shows the available ordinary
  controls at the saved list position. A deliberate downward scroll hides them and an upward
  scroll shows them. Restoring or moving the list in code leaves the controls alone. The list has
  room below its last row. The ordinary controls are hidden while rows are selected and in
  Photos, Calendar and Scheduled.
- Tapping an ordinary button hides the other ordinary controls while the surface it opened is
  showing. Search and the dial pad open in the hub, so those controls stay away until they close
  and never cover the dial pad, its Call button or a sheet.
- Pulling the hub list down from its top is a standard pull-to-refresh: its spinner shows while
  `mux` runs the checks in [What refresh does](#what-refresh-does), then the hub reloads.
- On the Mac, where pulling is not a gesture, **Refresh** in the top bar and **View → Refresh**
  (⌘R) do the same.

### What refresh does

A refresh asks each source for new items the cheapest way it offers. It never backfills history and
never sends a burst of requests.

- All checks run at once. The spinner stops when they finish, or after 15 seconds even if some still
  run.
- A second pull within 30 seconds of the last one runs nothing, though the spinner still shows
  briefly. Each source also keeps its own minimum interval, listed below, and a source pulled
  sooner is skipped.
- A source that fails doesn't stop the others. After the refresh a short note names the networks
  that couldn't refresh ("Messenger couldn't refresh"). It never blocks the hub.

| Source | What a pull does | At most every |
|---|---|---|
| WhatsApp, Messenger | The connection check from after a wake only, reset by the keepalive's rules when it goes unanswered (see [safety.md](safety.md)) | 5 minutes |
| Telegram, Signal, Matrix, IRC | The connection check from after a wake. A reconnect catches up as it does after a wake (see [battery.md](battery.md)) | 1 minute |
| Instagram, LinkedIn, X, Slack, Discord, Google Chat, LINE, XMPP, Google Messages | Nothing: the connector keeps its own connection and catch-up, so a pull adds no request | — |
| Reddit | Nothing: its long-poll sync is always running | — |
| Email (Gmail, Outlook, IMAP, POP3) | An immediate check of every account: Gmail's history, or an IMAP or POP3 poll (see [email.md](email.md)) | 30 seconds |
| Calendar on Android | The app asks the phone's calendar accounts to sync and reads the calendar provider again | 30 seconds |
| Calendar feeds by link | A refetch of each feed last fetched over an hour ago | 1 minute |
| SMS on Android, phone call log | The app reads the phone's providers again | 30 seconds |
| GitHub, message requests | Their next poll starts now | 1 minute |
| Stories and statuses | A refresh of active stories where the source has a cheap one | 5 minutes |
| Tracking | A poll of active parcels whose carrier limits allow one now | 1 minute |
| LocalSend, KDE Connect | A new announcement and discovery on the local network | 1 minute |
| Bonjour chat, Bitchat | Nothing: they listen only while the app wants them | — |
| Google Photos, imports and exports, the mux assistant, MCP | Nothing: too heavy, or nothing to fetch | — |

### Network branding

Network identity is shown by each network's icon. mux uses the mux mark in both styles,
with a white mark on mux teal (#17645A) in colour mode. The Mux backup, archive import
and assistant provider rows in Accounts follow the same appearance setting.

- Text labels for networks use the normal secondary text colour, never the network's brand colour.
- Every network icon in the app is one style. WhatsApp, Telegram, Messenger, Instagram, Google
  Messages, Signal, Discord, Reddit, X, LINE, Google Chat, GitHub, Gmail, Matrix, XMPP and LocalSend show their real marks, from Simple Icons
  (see [apps.md](apps.md#network-marks)). With colour icons on, Gmail, Slack, Google Messages,
  Messenger, Telegram and LinkedIn show their owners' current official marks instead (see below).
  With one-colour icons, LinkedIn and Slack, whose owners had their marks removed from Simple Icons,
  and Bitchat, KDE Connect, IRC and Bonjour chat, which have none there, keep the app's own simple glyph (KDE
  Connect's is a phone beside a monitor, not KDE's logo; IRC's is a speech bubble with a hash; Bonjour
  chat's is a speech bubble with two radio arcs, not Apple's logo).
  With colour icons on, Bonjour chat shows Apple's Bonjour mark, a bitmap the project owner supplied,
  unaltered on white (its source and checksum are in `out/deps.lock` and NOTICE).
  iMessage uses the macOS Messages app icon in colour and a filled Messages speech bubble in
  one-colour mode. Account setup and sign-in headers use the same shared mark as account rows.
  Outlook, whose owner's marks are not in Simple Icons either, keeps the app's own glyph (an
  envelope with an "O" tile) in both styles.
  Things that are not brands keep the app's glyphs: phone, contacts, calendar, Marketplace, generic
  email and Quick Share arrivals (a tray with an arrow coming into it), and a neutral generic glyph for other sources. Avatar badges, the rail, the timeline's swipe-left reveal, the Send
  dropdown, Accounts headers, Connect chips, profile and edit rows, new conversation, filters and
  search results all use it.
- **Colour network icons** (on by default; Settings → Appearance turns them off). Each icon is the
  brand's own logo, in a circle for avatar badges and inline icons and in a rounded square for the
  rail's tiles. Most are the mark in white on the shape filled with the brand colour: WhatsApp
  #25D366, Signal #3B45FD, Discord #5865F2, X black, Matrix black, LINE #00C300, Google Chat #34A853 (Simple Icons' colour, the same green as phone, told apart by its mark), XMPP #002B5C, LinkedIn #0A66C2 (its white "in"), Outlook
  #0078D4 (the app's Outlook glyph), Bitchat
  green on black, KDE Connect #1D99F3, LocalSend #008080, IRC teal #00897B, Bonjour chat amber #F57C00 (distinct from Reddit #FF4500), generic email #EA4335, phone and calls green #34A853, calendar Google blue
  #4285F4, contacts slate #546E7A, Marketplace #0866FF and Quick Share arrivals blue #1E88E5. The
  brand colours from Simple Icons are its official colours ("hex"). The generic glyph has no brand and stays in a neutral circle.
  - Instagram is its white glyph on its official gradient: a yellow, orange-red and magenta radial
    glow from the bottom left, with a blue-violet wash at the top left (the 2016 logo).
  - Telegram is its white paper plane on its official blue gradient, #2AABEE at the top to #229ED9
    at the bottom.
  - Multi-colour marks sit on white, as the brands show them: Gmail's red, blue, green and yellow
    "M" envelope (the 2020 logo), Slack's four-colour hash (the 2019 logo), Google Messages' three
    blue bubbles (the 2022 icon) and Messenger's bubble filled with its blue-to-purple-to-coral
    gradient and a white lightning bolt (the 2020 logo).
  - Reddit's mark (the round bubble with the Snoo cut out) and GitHub's (the round Octocat disc) are
    drawn in the brand colour, Reddit #FF4500 and GitHub #181717, on white.
  - On a dark theme, near-black brands (X, GitHub, Matrix, Bitchat) are lightened slightly, so the shape
    stays visible on the dark surface.
  - An avatar's badge has a thin ring in the surface colour around it, separating it from the
    picture.
  - The selected rail tile keeps its brand colour and gets an accent ring with a thin gap inside it.
- **One-colour network icons** (colour icons off): each icon is the single-colour mark alone, drawn
  in the main text colour of the theme, as in the channel rail, and never in a brand colour, so it
  reads the same in light and dark themes.
- **Avatar badges.** An avatar on one network has that network's icon as its badge at the
  bottom right. An avatar that spans several networks has a **network cluster** instead: small
  round network icons along the avatar's bottom-right edge, overlapping like a fanned stack, each
  with the thin surface-coloured ring. Hub rows (Archived included), the person view's header,
  search's people and chat results and person rows in search and merge use it.
  - A person's avatar spans every network they can be reached on in the active profile, not only
    the networks with a conversation: a network counts when an account of it in the profile knows
    one of the person's identities, other than from a live search or lookup. After a merge or a
    new account, the person's row and header show the added networks.
  - The networks are ordered by their latest activity, most recent first; the first sits on top.
    Networks without a conversation follow those with one.
  - An avatar of 40 dp or more shows up to 4 icons. With 5 or more networks it shows the first 3
    and a "+N" badge of the same size for the rest. An avatar of 32 to 39 dp shows up to 3 icons,
    otherwise the first 2 and "+N". A smaller avatar shows up to 2, otherwise the first one and
    "+N". So the cluster never covers more than a quarter of the avatar's edge.
  - The "+N" badge is the count in the inverse surface colour (with one-colour icons, in the
    neutral circle).
  - The cluster is described as one item listing the networks: "WhatsApp and Telegram",
    "WhatsApp, Telegram and Signal", or with 4 or more the first two and the rest counted,
    "WhatsApp, Telegram and 2 more".
  - A story ring sits behind the badges. Every badge and its surface-coloured stroke stays on top of
    the ring, for any badge count and in both its new and viewed states. This applies on hub rows,
    pins, story tiles, chat headers and the contact profile.
- With one-colour icons, an avatar's badge is that icon in a small neutral circle. Where an icon sits
  on a coloured surface, such as the Send button, it sits in the same neutral circle.
- Android message and request notifications' avatars carry the same badge and follow the same
  setting (see [apps.md](apps.md#android-notifications) and
  [requests.md](requests.md#notifications)).
- **Several accounts on one network.** When the user has more than one account on a network, the
  account a conversation is on is named next to the network, as a short account label such as
  "WhatsApp · +1 613…" (the account's phone, address or name, shortened). This shows on the channel
  view's header, the Send dropdown's entries and the channel rail, which then has one
  entry per account of that network. With a single account per network, nothing extra shows.

### Long-press menu

Long-pressing a hub row opens its menu:

- **Pin to top** or **Unpin**, and **Move left** and **Move right** for pinned chats (see
  [Pinning](#pinning)).
- **Edit…** on a person row opens the contact [Edit screen](#edit-screen). **Merge…** on a group row
  opens [Merge groups](#edit-screen). Standalone and Marketplace rows omit these actions.
- **Snooze…** (see [Reminders and snooze](#reminders-and-snooze)). While a snooze is pending the
  menu offers **Unsnooze** and labels Snooze… as **Change snooze time…**; once the snooze has come
  due it offers **Clear**.
- **Archive**, or **Unarchive** on an archived row (see [Archive](#archive)).
- **Labels…** (see [Labels](#labels)).
- **Profile…** (see [Profiles](#profiles)), when the user has a custom profile.
- **Always use Incognito** or **Clear chat Incognito** (see [Incognito](#incognito)).
- **Mute** or **Unmute** applies to every chat conversation of the thread. **Mark unread** applies
  to the thread's most recent conversation. **Delete chat…** appears only when the thread has one
  conversation, and asks for confirmation first (see
  [chat-networks.md](chat-networks.md#chat-actions)). Rows of email threads have none of these.
- **Hide** and **Forget…** on a person row (see [Person actions](#person-actions)). Hide acts at once
  with **Undo** in its snackbar; Forget… opens the Forget confirmation.

### Multi-select

The user acts on many hub rows at once.

- Tapping a row's picture starts selection with that row selected. Long-pressing a row still opens
  its [long-press menu](#long-press-menu), which stays the way to act on one row.
- While selecting, tapping a row or its picture selects or deselects it instead of opening it, and
  long-pressing a row does the same. A selected row's picture turns into a check mark in a filled
  circle, and the row gets a subtle highlight. Deselecting the last row ends selection.
- The top bar becomes a contextual bar on one line: **✕**, which ends selection, the number of
  selected rows ("3") as its title, never wrapped (cut with an ellipsis if it ever had to be), at
  most three action icons, and a "⋮" overflow with the rest. It fits a 360 dp wide phone with the
  channel rail open. Back ends selection.
- Selection survives scrolling. When the list changes (a filter, the channel rail, a sync), only the
  rows still in it stay selected. Opening search ends selection.
- The actions are the long-press menu's, applied to every selected row exactly as the single-row
  action applies them; a person row spanning several networks acts on all of its conversations.
  Which actions are offered follows the states of the selected rows, so each filter of the channel
  rail gets the actions that undo it: Unsnooze under Snoozed, Unarchive under Archived, Unmute under
  Muted. An action that undoes a state is offered when any selected row has that state and applies
  only to those rows; its forward action is offered when any selected row lacks the state and
  applies only to those. A mixed selection can offer both.
- The icons are:
  - **Mark as read** when every selected row has unread messages, otherwise **Mark as unread**
    (while some selected chat row has none unread). Mark as read marks every conversation of each
    unread row read, as the user's Mark as read does (receipts follow the chat's receipt mode, see
    [Incognito](#incognito)). Mark as unread marks the most recent conversation of each read chat
    row unread. When the selection is mixed, Mark as read is in the overflow.
  - **Pin to top**, which pins the unpinned rows in list order at the end of the pinned rows, or
    **Unpin** when every selected row is pinned.
- The overflow lists, each entry with its icon, first the actions that undo a state of the selected
  rows, then the rest:
  - **Unsnooze**, while a selected row's snooze is pending: cancels the pending snoozes and brings
    those chats back to the hub, through the same call as a single row's Unsnooze. Its snackbar
    says "Unsnoozed 3 chats", and its **Undo** restores each chat's previous snooze time.
  - **Clear**, while a selected row's snooze has come due: removes those rows' "Snoozed" mark.
  - **Unarchive**, while a selected row is archived.
  - **Unmute**, while a selected chat row is muted.
  - **Select all**, which selects every row of the currently filtered list (the muted block's rows
    only while it is expanded), unless every row is selected.
  - **Mark as read**, when the icon is Mark as unread and a selected row has unread messages.
  - **Archive**, while a selected row is not archived.
  - **Snooze…**, which opens the same Snooze sheet as a single row (see
    [Reminders and snooze](#reminders-and-snooze)) and snoozes every selected row until the time
    picked. While a selected row's snooze is pending it is labelled **Change snooze time…**.
  - **Mute**, while a selected chat row is not muted.
  - **Labels…** shows every label with a check box: checked when every selected row has it,
    half-checked when some do. Saving adds the checked labels to every row, removes the unchecked
    ones from every row and leaves the half-checked ones as they are.
  - **Profile…**, when the user has a custom profile, assigns every selected row to the picked
    profile, or **Automatic** returns them to automatic.
  - **Unsubscribe…**, while a selected row is an email thread: one confirmation for every distinct
    sender of the selected email threads that offers Unsubscribe (see
    [email.md](email.md#several-senders-at-once)); nothing is sent before it is confirmed. Its
    snackbar says "Unsubscribed from 3 senders", and has no Undo.
  - **Delete chats…**, only when every selected row has Delete chat… on its own menu (a single chat
    conversation). The confirmation states the count, and how many are deleted on their network
    and how many only on this device; nothing is deleted before it is confirmed.
  - Rows of email threads are skipped by Mute and Unmute, as their menu has no Mute.
- Under Requests the rows are requests with their own actions, and Send later shows rows of
  scheduled messages; neither has multi-select.
- After an action, selection ends and a snackbar says what was done ("Archived 5 conversations").
  For Archive, Unarchive, Mute, Unmute, Pin, Unpin, Unsnooze and Labels the snackbar offers
  **Undo**, which restores each row's previous state. When some rows fail, the snackbar says how
  many.

### New conversation

**Search and add** opens [Hub search](#hub-search) for existing chats and new
conversations. Tap a saved person or group to open its existing chat, available
composer, or contact profile. In Inbox search, a valid typed email address opens
its contact conversation with an inline email composer. A typed phone number
opens local history or a composer on an eligible route, and shows an error if
neither exists. Email and phone routes use the active profile. Incognito still
allows saved contacts and direct address entry, with the normal chat privacy
settings. Opening a result does not send a message.

Tap the **Select contacts** icon next to the search field, or long-press an
eligible result, to select recipients. Tap rows to select or deselect them.
Selected rows keep their checkmarks as the query changes and can be removed
from the selection bar. Use **Add phone recipient** to explicitly add or reuse
a typed phone number as a local recipient. **Cancel** or **Back** leaves
selection mode and keeps the query. Changing the profile, rail or content
filter clears the selection. Incognito pauses recipient selection.
**New blast** in Broadcasts opens search with recipient selection active for a Blast.

Select at least two people or an existing group to show **Group** and **Blast**.
The Broadcasts entry shows only **Blast**. Each opens **Select network**, and
**Back** from that review returns to the same search and selection. For a Group,
compatible accounts and exact existing groups are shown, with recipient identity
choices when needed. For a Blast, choose a preferred network and adjust each
recipient's route as needed. A Group shares a conversation with all members.
A Blast sends separately to each selected chat.
Creating a Group requires **Create group**. **Create blast** saves its audience
locally and opens the composer. Only the separate Send review starts deliveries.

### Pinning

The user pins the chats and groups they care about to the top of the hub.

- Any hub row can be pinned or unpinned from its long-press menu: a person thread, a group thread or
  a standalone thread. Supported chat headers offer one **Pin** or **Unpin** action in their
  "…" menu, including the email and GitHub channel menus. In a channel view this pins the
  thread the conversation belongs to.
- Open **Pin settings** from **Settings → Appearance → Pins** or a pinned chat's long-press
  menu. The layout, shortcut choices and avatar size are remembered on this device.
  - **Avatar strip** is the default. Pinned chats are the first avatars, in saved order. Long-press
    a pin to move it left or right. Each avatar shows the chat's network badges, unread count
    (up to “99+”) and name. A muted pin is dimmed. Tapping a pin opens its chat; during selection
    it selects the chat.
  - **Pinned rows** puts standard chat rows with a pin glyph at the top, in the same saved order.
    Long-press a pin to move it up or down. Each pin appears once, even when the Avatar strip
    setting below is on. Other enabled shortcuts still have their own strip below these rows.
    A newly pinned chat goes to the end of the saved pins in either layout.
  - **Show pinned chats in the Inbox** is off by default. In Avatar strip layout, turning it on
    also shows each pinned chat in normal Inbox activity order. New messages move those rows like
    any other chat. The Inbox's profile, filters and muted section still apply. The existing
    setting is kept when moving it to Pin settings and when switching between layouts.
  - **Avatar size** offers Standard and Compact for the strip. The active profile's pinned chats
    still match the current filters. Sidebar network views show them as ordinary rows.
- The unfiltered Inbox shows shortcuts in the following default order after the saved pins. In
  Pin settings, the user can show, hide and reorder each category independently.
  1. **Nearby**: eligible local peers and devices, including LocalSend and Bitchat.
  2. **Online and live location**: contacts currently online on a verified scoped account, or
     contacts whose current live location the active profile can see. The tile shows online
     network badges when available and opens the contact profile. An expired location does not
     supply a shortcut. A device-only GPS fix for My profile stays in its existing private scope.
  3. **Stories and statuses**: unviewed stories, current custom statuses, then viewed stories.
     Stories interleave across networks one tile at a time, round-robin. Within each network,
     newest comes first, and a person belongs to the network of their newest story. Networks
     take turns in order of their newest story. Statuses include current Discord and Slack
     custom text or emoji, Discord activity, and LINE status messages.
  4. **Activity**: current Steam game activity.
- A contact appears in the first enabled category that includes them. A pin already showing the
  contact suppresses their extra shortcut in either layout. A pinned avatar keeps the story ring
  and green dot and still opens the chat. The story viewer opened from the strip plays only
  visible story tiles, in their strip order. Viewed stories have a dimmer ring. A status or online
  tile does not carry a provider receipt. Shortcuts use the active profile's accounts and are
  absent during selection, searching or filtering. The shortcut strip appears without pins when
  an enabled category has a visible tile.
- Hub rows, pins, chat headers and contact profiles use the same contact avatar, story ring and
  green dot as the Map. The dot shows when a verified network reports the person online or the
  active profile can see their current location. A fresh Find My observation on a family device
  linked to the contact supplies the same **Live location** dot, including while the device is
  offline. The saved point can still show its report age after the dot expires.
  - Nearby endpoints come from the live rosters of enabled Bitchat, LocalSend, Bonjour chat, and
    paired, connected KDE Connect devices in the active profile. Paired Mux devices with a
    direct-message grant appear here with the same start-side green dot and **Online**, and the
    Mux badge at the end, while their authenticated connection is fresh. Incognito hides the Mux
    devices. An endpoint already linked to a visible contact uses that contact’s name and avatar.
    Verified own devices grouped under **Me** appear as one **Me** tile. A pin or earlier tier that
    already shows the contact takes that place in the strip. An unlinked endpoint uses its own name
    and network, and a pin for its exact chat suppresses its extra tile.
    Tapping a nearby tile rechecks the exact endpoint and opens its merged contact chat if it
    belongs to one, or its exact conversation otherwise. The currently connected Mux endpoint also
    supplies the normal online dot to the same contact across the app. Pairing, sending and
    discovery settings stay in their existing flows. Endpoints leave the row when the connector
    stops or no longer reports them. The row adds no network scans, and past Quick Share arrivals
    and Graph location estimates supply no live endpoints.
  - The strip fills the width beside the channel rail, like the rows below it: when the rail opens,
    closes or widens, the strip narrows or widens with the hub. Its first avatar lines up with the
    rows' avatars.
  - With more pins than fit, the strip scrolls sideways, with a subtle fade at its end while more
    pins are hidden there; it never wraps to a second row, so its height never changes and the pins
    read in one order left to right. A small arrow and unread dot at either edge indicate unread
    pins hidden in that direction. The hint still shows when only story or nearby tiles are in view. It
    disappears once the unread badges on its side come into view.
- A pin belongs to the thread, not to one conversation. A pinned person thread stays pinned when the
  person's identities are merged with another person or split: after a split, the pin stays with
  the identities that were not split off.
- Pins are user-curated state: they are stored by a stable thread key (see
  [data-model.md](data-model.md)) so they can later sync between devices (see [sync.md](sync.md)).
- A network's own pinned or favourite flag on a chat is kept on the conversation, and its changes
  reach the hub pins. See [Network pins and archives](#network-pins-and-archives).

#### Story viewer header

- The story viewer's header shows the author's network and name, the story's time and the ✕.
  Tapping the name closes the viewer and opens that person's chat: the merged person
  conversation when the person has a chat route, otherwise their contact profile. Opened from a
  profile, it uses that profile's **Message**. Opened from inside a chat with that person, it just
  closes the viewer and returns to the chat.
- The header takes its own taps and holds. They never move to the next or previous story, which
  only the story area beneath it does.

### Drafts

Text typed in any composer is kept as a draft until it is sent.

- Every composer keeps its draft: the channel view's (chats and email replies) per conversation,
  and the person view's and a merged group's per thread.
- The core saves the draft as the user types, a moment after typing pauses, and at once when the
  app leaves the screen or shuts down, so it survives closing the app, Android stopping it in the
  background, or the phone restarting. Reopening the conversation or thread restores the text.
  When a saved draft cannot be read as the composer opens, it stays saved. Text typed meanwhile is
  added after it once it can be read.
- The hub row of a thread with a draft shows "Draft: <text>" as its preview. When a thread has
  several drafts, the newest from its thread composer or a conversation in the filtered row is
  shown. When the preview comes from a child channel with its own draft, opening the row opens
  that channel's composer.
- Sending clears the draft. If the send fails, the text returns to the composer and stays a draft.
- Clearing the text in the composer deletes the draft.
- Email drafts also sync with Gmail (see [email.md](email.md)): a reply draft of an email thread
  is that thread's draft, and drafts of new emails are listed in the Drafts view.
- Drafts are user-curated state, stored by a stable thread key like pins (see
  [data-model.md](data-model.md#drafts)).
- While any draft exists, the [channel rail](#channel-rail) shows a **Drafts** entry directly below
  Inbox, with a badge counting the drafts. Tapping it filters the hub to the threads that have a
  draft (the core's `has_draft` filter on the hub list); the top bar shows "Drafts". The entry
  disappears when the last draft is sent or cleared, and the hub goes back to Inbox if it was
  selected.
- A draft of a new email that has no thread yet (a synced Gmail draft) also counts, and shows in
  the Drafts list as its own row; tapping it opens the composer with the draft.

### Archive

Archive hides a chat from the hub without leaving or deleting it.

- **Archive** on a hub row's long-press menu hides the whole thread: for a person thread, every 1:1
  channel of the person.
- Archive in `mux` never reaches the networks: the chat stays where it was in WhatsApp, Telegram
  or Gmail. A chat the network archives does archive its thread here (see
  [Network pins and archives](#network-pins-and-archives)).
- A new message in an archived thread unarchives it, so it returns to the hub sorted by its new
  activity. Messages older than the archive (history arriving later) do not.
- The channel rail's **Archived** filter (see [Channel rail](#channel-rail)) lists the archived
  threads in the hub list itself, sorted as the hub, each with **Unarchive** on its long-press menu.
  Opening one works as from the hub.
- Archived threads are user-curated state, stored by a stable thread key (see
  [data-model.md](data-model.md#archive-reminders-and-labels)). A mail or tracking thread the source
  itself removes (a Gmail thread out of the Inbox) stays hidden as before and is not listed under
  the Archived filter.

### Network pins and archives

Chat networks report their own pins, favourites and archives. `mux` follows what changes on the
network, and never overrides a choice the user made in `mux`.

- The networks that report them are those whose connector tags chats: WhatsApp (pinned, archived),
  Telegram (pinned), Google Messages (pinned, archived) and Signal (pinned, archived; see
  [chat-networks.md](chat-networks.md#signal-p1)). Each conversation remembers the network's last
  state: pinned, archived or neither.
- Only a change in that state acts on the hub. The connectors repeat the same state on every
  reconnect, and a repeat does nothing. So a chat the user unpinned or unarchived in `mux` stays
  so while the network still has it pinned or archived. A later change on the network, such as
  unpinning it in WhatsApp and pinning it again, applies again: the newest change wins.
- The first time `mux` learns a conversation's network state, it applies the state like a change,
  unless the user has already pinned, unpinned, archived or unarchived that thread in `mux`.
- Pinned on the network pins the thread at the end of the pin strip. Unpinned on the network
  unpins the thread, unless another of its conversations is still pinned on its network.
- Archived on the network archives the thread when each of its chat conversations is archived on
  its network, so a person stays visible while one of their chats is active. Unarchived on the
  network unarchives the thread. A new message unarchives the thread here as with any archive,
  even if the network keeps the chat archived.
- Pins and archives set in `mux` stay in `mux`; they are not sent to the networks.
- Mute follows the network separately, through the chat's own mute (see
  [chat-networks.md](chat-networks.md#chat-actions)).

### Labels

The user sorts chats and people with their own labels, such as "Family" or "Climbing".

- A label has a name and a colour from a fixed palette of eight. Two labels cannot share a name,
  whatever the capitalisation.
- The **Labels** screen, in Settings → Messaging → **Labels**, lists the labels with how many threads
  each has. It creates a label, and renames, recolours or deletes one. Deleting a label removes it
  from every thread; it never deletes a chat.
- At the top of the Labels screen, a short explainer in the secondary text colour says what labels
  are for: "Labels are your own tags for chats and people, like Family or Climbing. A label works
  across every network, so labelling a person tags their WhatsApp, Telegram and email together. Use
  them to filter the inbox from the sidebar, or as the recipient list for a broadcast. Labels stay
  on this device and never reach the networks." With no labels yet, it adds: "Long-press a chat →
  Labels… to add one, or tap New label."
- **Labels…** on a hub row's long-press menu, and in the person view's and the channel view's
  header menu, shows every label with a check box, and **New label…**. It labels the whole thread,
  so labelling a person thread labels the person on every network. A thread can have several
  labels. With no labels yet, it shows "No labels yet." followed by the same explainer.
- A labelled row shows its labels as small coloured dots after its name.
- The hub filters by label from the filter panel or the channel rail's Labels section (see
  [Channel rail](#channel-rail)).
- A label can be a broadcast's recipient list (see [outbound.md](outbound.md#broadcasts)).
- Labels are local to `mux`; they never reach the networks, and a Gmail label is not a user label.
  They are user-curated state, stored by a stable thread key (see
  [data-model.md](data-model.md#archive-reminders-and-labels)).

### Reminders and snooze

**Snooze…** hides a chat until a set time, then brings it back with a notification. It is the
only reminder action; there is no separate "Remind me".

- It is on a hub row's long-press menu and in the "…" menu of the person view, the channel view and
  a merged group, and applies to the whole thread.
- Snooze… opens a sheet. At its top, in large text, is the selected time (for example "Tomorrow
  10:00"); it starts at the first preset. Below it are the presets, each showing the time it
  resolves to, computed in local time:
  - **In 1 hour** and **In 3 hours**, from now, to the minute;
  - **This evening** (18:00 today), offered only before 17:00;
  - **Tomorrow morning** (10:00 tomorrow);
  - **This weekend** (Saturday 10:00), offered Monday to Thursday;
  - **Next week** (Monday 10:00 of the following week);
  - **Custom…**, which picks a date and then a time, starting from the selected time.
- Under the presets is a row that nudges the selected time: **−1 h** and **+1 h**, **−1 d** and
  **+1 d**, **−1 w** and **+1 w**. Days and weeks keep the wall-clock time across a daylight saving
  change. A minus button is disabled when its step would put the time in the past.
- Tapping a preset selects it; **Snooze** confirms the selected time. Long-pressing a preset
  snoozes to it at once.
- The chat is hidden from the hub until the time comes, like an archived chat, and listed under the
  Archived filter with its "Snoozed until …" mark.
- The channel rail's **Snoozed** filter (see [Channel rail](#channel-rail)) lists every chat with a
  pending snooze in the hub list itself, whether it is hidden or came back early, each with its
  "Snoozed until …" mark and **Unsnooze** on its long-press menu. Opening one works as from the hub.
  A chat leaves it when its snooze comes due or is cancelled.
- A new message brings the chat back early, like any archived chat, still marked "Snoozed until
  …". Opening the chat after that new message ends the snooze, so nothing fires. Otherwise the
  notification still comes at the set time.
- At the due time the core posts a local notification naming the chat, and the row moves to the
  top of the unpinned rows with a "Snoozed" mark until the user opens the chat or taps **Clear**.
- While a snooze is pending the menu offers **Unsnooze**, which cancels it and brings the chat back
  to the hub; once it has come due, the entry is **Clear**, which removes the mark.
- A thread has at most one snooze; snoozing again replaces it.
- Times are kept by the core, so they survive restarts. On Android an exact alarm wakes the core at
  the due time, even in Doze. Anything that came due while the device was off fires when the core
  next starts.
- Snoozes are user-curated state, stored by a stable thread key (see
  [data-model.md](data-model.md#archive-reminders-and-labels)).
- Earlier versions had two actions, Remind me (optionally archiving) and a notification-less
  Snooze, which could also wait "until a new message". On upgrade, every timed snooze becomes a
  snooze that notifies at its time, and a reminder that did not archive keeps firing at its time
  without hiding the chat. An "until a new message" snooze was a plain archive, so it stays hidden
  until a new message arrives; it can no longer be created.

## Profiles

Profiles split the hub into slices such as "Work" and "Personal". The user adds whole channels (the
work Gmail account, the LinkedIn account) or single people (a colleague who texts by SMS) to a
profile, and switches between profiles from the channel rail or with a swipe.

### Global, custom profiles and All

- Every profile has a name, an icon from a fixed set, a colour from the labels' palette of eight,
  and notification settings (see [Profile notifications](#profile-notifications)).
- **Global** is built in and cannot be deleted. It holds every conversation that no custom profile
  claims, plus the threads the user explicitly put into Global; it has no members. Otherwise it is a
  profile like any other: the user can rename it (for example to "Personal") and choose its icon and
  colour, and it shows with that name, icon and colour in the switcher, the top-bar chip and
  notifications. It is called Global here; its default name is "Global".
- A **custom profile** also has a place in the user's order, after Global. Its members are
  **accounts**, **persons** and **GitHub organizations or repositories** (every repository of one
  owner, such as all of `initech/*`, or a single repository).
- **All** shows every thread across profiles. It is a secondary entry in the switcher, with no
  members or notification settings. The profile swipe skips it.
- With no custom profile, Global holds everything and the app looks as it did before profiles.

### Which profile a conversation is in

Membership is decided per conversation:

1. **An explicit assignment wins.** When the user has assigned the conversation's thread to a profile
   (a custom one or Global), every conversation of the thread is in that profile only.
2. Otherwise the conversation is in every custom profile that **claims** it and does not **exclude**
   its thread. A profile claims a conversation when:
   - the conversation's **account** is a member of it, or
   - the conversation belongs to a **person thread** (a 1:1 chat, 1:1 email or 1:1 event) whose
     **person** is a member of it, or
   - the conversation is a GitHub thread whose **repository** (on that account) is a member of it,
     or whose owner is a member as `owner/*`.
3. **The most specific scope wins.** An account holds its GitHub organizations, and an organization
   its repositories. When several profiles claim a conversation through its account, its
   organization or its repository, only the profiles with the most specific of these claims keep
   it; the broader claims give way and are not a conflict. A profile that excludes the thread takes
   no part, so excluding it from the most specific profile hands it to the next most specific claim.
   A person member is not on this ladder: it claims the person's thread alongside whichever profile
   the ladder gives it to.
4. A conversation that no custom profile claims is in **Global**.

- **Group chats follow their account**, never their members: a group, a group email thread or a
  merged group is claimed through the accounts of its conversations (or an explicit assignment), not
  because a member person is in a profile. Standalone and Marketplace threads likewise follow their
  account, except GitHub threads, which also follow their repository.
- Example: with the work GitHub account's `initech/*` in Work and the user's own repositories in
  Personal, an issue in `initech/api` is in Work, and one in `alice-example/most` is in Personal, even
  when both accounts see them.
- Example: with the whole GitHub account in Personal and `initech/*` on the same account in Work,
  every `initech` thread is in Work only and the rest of the account is in Personal. Nothing is
  ambiguous. Adding `initech/api` to a third profile moves that repository's threads there and leaves
  the rest of `initech` in Work.
- The same ladder applies to any account with sub-scopes a profile can hold; today GitHub
  organizations and repositories are the only ones.
- A thread is listed in each profile that holds at least one of its conversations. In a profile, its
  row's preview, unread count, time and avatar badge come only from its conversations in that
  profile, as when the hub is filtered to an account. Example: with the work Gmail in Work, Nadja's
  work emails show in Work, and her WhatsApp chat (on an account no profile claims) shows in Global.
- A person member covers the person through merges and splits (see
  [people.md](people.md#profiles)).
- A conversation that two custom profiles still claim after the most specific scope wins is
  **ambiguous**: it shows in both until the user resolves it (see
  [Matches and ambiguity](#matches-and-ambiguity)). That happens only when the claims are equally
  specific, or on different ladders:
  - both profiles hold the same account, the same organization or the same repository;
  - one holds the person and the other the account (or organization or repository) of the
    person's conversation, such as a colleague who is a member of Personal texting on the work
    WhatsApp that is in Work. A person and an account are different kinds of scope, neither more
    specific than the other, so the user decides;
  - both hold the same person.

### Switching profile

- The [channel rail](#channel-rail) shows the active profile's icon and name. Tap it to
  move to the next profile in the saved order, from Global through the custom profiles and
  back to Global. From **All**, the next profile is Global. With only Global selected and
  no custom profiles, a tap leaves the selection alone.
- Hold the control to open the profile menu with unread counts, **All** and **Edit profiles…**.
  With keyboard focus on the control, use normal activation to cycle and Shift+F10 or the
  Menu key to open the menu. Choosing a profile uses the same selection path as a tap.
- Switching profile scrolls the hub list, its search results, the pins and stories strip and
  an open People directory back to the top. Loading the remembered profile at start keeps
  the restored scroll position.
- The active profile is remembered across restarts and per device (see
  [data-model.md](data-model.md#preferences)). If it was deleted, Global is active.

### What a profile scopes

| | In a profile |
|---|---|
| Hub list, Inbox and the rail's channels, labels and badges | Only the profile's conversations |
| Archived and Snoozed filters | The profile's archived or snoozed threads |
| Requests filter and its badge | The profile's requests (see [requests.md](requests.md#in-the-hub-and-the-rail)) |
| Search | The profile. **All** searches across profiles (see [Search and filters](#search-and-filters)) |
| Pins, labels, archive, reminders, drafts, mute | Global state. A pinned thread shows pinned in every profile it is in |
| New conversations and Blast audiences | Search and route checks use the active profile |
| Person view, contact profile, its shared groups and All activity | Only the profile's conversations |
| Forward and Send receipts now | Only chats in the profile |
| Broadcasts history | Global history |
| Notifications | Each profile's own settings (see [Profile notifications](#profile-notifications)), never the active profile |

### Profile editor

**Edit profiles…** opens the list of profiles: Global first, then the custom profiles, which can be
reordered by **Move up** and **Move down**, and **New profile**. Open this list through the
profile switcher menu. A custom profile's editor holds:

- its name, icon and colour;
- **Accounts:** every account, each with a switch that makes it a member;
- **People:** the person members, each removable, and **Add person…**, which searches contacts;
- **Organizations** (only when a GitHub account exists): the organization and repository members,
  each removable, then the organizations seen so far (grouped by account when there are several),
  with a search field. Each organization's row is "All of <owner>" with a switch that adds the
  organization member `owner/*`, the default way to claim GitHub threads. An expand arrow on the
  row reveals that organization's repositories, collapsed by default, each with its own switch for
  a single-repository member;
- under an account, organization or repository row, a **scope note** when another custom profile
  holds an overlapping scope, so the user sees the outcome before and after flipping the switch:
  - the same scope: "Also in Personal, so its chats show in both" in the error colour while this
    profile holds it too, or "In Personal" while it does not;
  - a narrower scope in another profile: "Org initech is in Work; this profile gets the rest of
    GitHub" (or "Org initech is in Work" while this profile does not hold the row); several are
    joined, as "Org acme and org initech are in Work";
  - a broader scope in another profile, while this profile holds the row: "Personal has the rest of
    GitHub". The row's chats are this profile's; this is not a conflict.
  - An account is named by its network alone ("GitHub") while the network has one account, else
    with the account ("GitHub · alice").
- **Matches** (below);
- **Notifications** (see [Profile notifications](#profile-notifications));
- **Delete profile**, after a confirmation. Deleting never deletes a chat, person or account; what
  the profile claimed falls back to the other profiles or Global.

The Global entry of the list opens Global's editor: its name, icon and colour, its notification
settings and its assigned threads, with no Accounts, People or Delete.

### Matches and ambiguity

The **Matches** section of a profile's editor lists the threads the profile holds, each with how it
got there: **account** (with the account's name), **person**, **repository** (with the repository's
name), **both** (more than one of these), or **assigned**.

- **Ambiguous** threads come first and are highlighted: a thread with a conversation that another
  custom profile also holds after the most specific scope wins (see
  [Which profile a conversation is in](#which-profile-a-conversation-is-in)), such as a person
  member of this profile whose conversation is on an account that belongs to another profile.
- Each ambiguous thread says why, naming both profiles and what each holds: "In both Work and
  Personal because both include GitHub org acme" when they hold the same scope, or "In both Work
  and Personal: Work includes WhatsApp · +1 613…, Personal includes the person" when they hold
  different kinds of scope.
- A thread this profile holds through a more specific scope than another profile's says so, in
  the normal colour: "Through GitHub org initech, ahead of Personal's GitHub". It is not
  ambiguous. Threads a more specific scope in another profile takes are not listed.
- Each ambiguous thread offers one-tap resolutions: **Keep in <this profile>**, **Move to <other
  profile>** (one per other profile), **Move to Global** and **Exclude**. The first three assign the
  thread; Exclude keeps it out of this profile only.
- Every thread in the list also has **Move to Global** and **Exclude** in its menu, and assigned and
  excluded threads are listed with **Undo**, which removes the assignment or exclusion.
- The editor's lists update as members change, so the user sees what a new member would bring in
  before leaving the screen.

### Profile on a row

- **Profile…** on a hub row's long-press menu shows Global and every custom profile, the ones the
  thread is in checked and the thread's current assignment marked. Tapping a profile assigns the
  thread to it; **Automatic** removes the assignment so the members decide again.

### Profile notifications

Each profile, Global included, has notification settings; which profile is active on screen never
changes notifications.

- **Notifications:** **On**, **Silent** (listed in the notification shade, with no sound, vibration
  or heads-up) or **Off**.
- **Mute for…** 1 hour, until 8:00 tomorrow, or until turned back on. A timed mute ends by itself.
- **Schedule** (optional): weekly windows in which the profile notifies normally, with a **Business
  hours** preset (Monday to Friday, 9:00 to 17:00). Windows may cross midnight. **Outside the
  schedule** the profile is **Muted**, **Silent** or **Summarised**.
- **Quiet hours**, in Settings → Notifications (Edit profiles… shows them with a shortcut there),
  apply to every profile: daily windows (for example 22:00 to 7:00) during which notifications are
  at most **Silent**, or **Summarised**, or **Muted**.

How an incoming message notifies is described in
[chat-networks.md](chat-networks.md#notifications) and presented as in
[apps.md](apps.md#android-notifications).

## Person view

Clicking a person opens the person view: the person's 1:1 conversation across every network, merged
into one chat.

- It shows every item of the person thread: the person's 1:1 chats on every network, 1:1 emails,
  and 1:1 events and meetings, collapsed by activity and sorted by `ts`.
- Saved [Find My device observations](find-devices.md) from the shown channels appear by time in
  the same history. Each opens its own device chat and leaves message counts and read state alone.
- It never shows group chats, group email threads or group events. Those are in the contact
  profile's shared groups and in [All activity](#all-activity).
- When the person was merged into another one or no longer exists, the view closes. Any other
  failure to load it keeps the view open with the error and a **Retry** action.
- While the person is typing in any of their 1:1 chats, the view shows the same typing bubble as
  the [channel view](#channel-view).

### Earlier messages

Opening a chat shows one bounded page of saved history. A merged person chat can
make one bounded initial check for a linked source with no cached messages and no
previous check. It remembers empty checks and provider-proven exhaustion across
openings. Sources with saved messages do not fetch older history on open.

The app decodes history pages off the main thread. In a channel, the first page of saved messages
loads before the app checks composer features or refreshes the network theme.
In a merged person chat, the app checks the person and the selected profile before showing the
first saved page. The composer loads its eligible sending routes separately. Changing the profile
clears the previous chat's results and composer choices.

The current chat shows a thin horizontal bar above its timeline while loading that
page or refreshing it on return, including in merged and read-only history views.
Messages already shown remain usable while the read runs. A chat with no saved
messages shows its empty state when the read and any initial check finish. A
failed read offers a retry.

Reaching the oldest edge while scrolling toward earlier messages, or choosing
**Load earlier messages**, shows at most one earlier page. The list keeps its
visible position as older rows arrive. A continued drag or re-layout does not
request a second page. Once the saved timeline is exhausted, a demand can check
the person's exact eligible linked sources whose local frontier has been reached.
Coverage belongs to the current profile, account and linked source independently
of the display filter. Failed requests can be retried explicitly. Loading stops in
Incognito. It never starts a provider chat, joins a room, matches on a name or
brings group messages into this timeline.

Matrix and Reddit use the existing exact-chat older-history page for connected logins
with older history enabled. An existing exact room without a saved message
uses the same provider page from its saved cursor or the latest edge. The [email lookback](email.md#earlier-mail-in-a-person-chat)
is scoped to that person. Providers without a supported targeted route keep their existing
sync and history behavior.

### Opening a person

A person can be written to when they have a 1:1 chat or email thread, an email address, or a
network where a 1:1 can be started. A chat account in the active profile that found the person
through its own live search or lookup can start that 1:1: the person view then shows the empty
conversation with the composer on that exact account, and the first send starts the chat. Opening
the person view never starts a chat. A person with none of these, such as one known only from
Google Photos (a name the user gave a face, with no chat channel), never lands on an empty chat or
a composer:

- Every place that opens a person opens the person view only when the person can be written to,
  and their [contact profile](#contact-profile) otherwise: hub search's people and live
  results, a merge or **Add to…** that finishes, the Graph page and the Map, the photo viewer's
  and the photo timeline's people, and [New conversation](#new-conversation).
- A candidate on the [Merge suggestions page](#merge-suggestions-page), including **Show
  dismissed**, always opens their [contact profile](#contact-profile): the user is deciding who
  the person is.
- The person's name in the rail's Photos view opens their [contact profile](#contact-profile).
- If the person view is opened anyway (a notification, or the person's last channel went away),
  it shows its header and, in place of the conversation, "No chats with Alice yet · **View
  profile**", with no composer. The line uses the first word of the same display name the header
  shows.
- In search results and New conversation, a person with nothing to open says "No chats with Alice
  yet" above **View contact**.

### Header

The header shows the person's picture and name, a **Call** button (see [Call](#call)) and a "…"
menu next to the [search icon](#search-in-conversation). The menu has Pin or Unpin (see
[Pinning](#pinning)), Snooze… (Unsnooze or Clear while one is set) and Archive (see
[Reminders and snooze](#reminders-and-snooze)). Tapping the name or picture opens the
[contact profile](#contact-profile).

- The header shows a known provider-supplied About line and an active story preview under the
  name when available. Story previews show the text or caption, or the kind of media if it has
  no caption. The person's networks stay reachable through **Open in <Network>**
  in the "…" menu, the Send dropdown and the timeline's swipe-left reveal.
- In any chat with one person, the person view or a network's own one-to-one chat, the header
  avatar shows the story ring while that contact has an active story. The ring and the preview
  only mark the story: tapping the avatar, the name or the preview always opens the
  [contact profile](#contact-profile), which shows the stories. Group chats show the group's
  picture and have no story action.
- The "…" menu ends with **Open in <Network>** (see [Open in app](#open-in-app)).

### Open in app

**Open in <Network>** in a conversation header's "…" menu opens that exact chat or person in the
network's own app (or its site when the app is not installed). It shows an "open in another app"
icon.

- The links are the ones Requests uses, built by the core from the IDs it holds (see
  [requests.md](requests.md#open-in-app)), so `mux` has a single place that knows each network's
  link form.
- The person view offers one entry per network the person has a 1:1 chat on ("Open in WhatsApp",
  "Open in Telegram", …), each for that network's most recently active chat. With several accounts
  on one network, each entry names its account ("Open in WhatsApp · +1 613…").
- A channel view offers the entry for its own conversation. A merged group offers one per member
  conversation with a link.
- A group chat has a link only where the network's thread ID is its link: Messenger, Instagram,
  LinkedIn, X and Reddit. WhatsApp, Telegram and Discord servers have no public link to a group by
  its ID.
- An email thread's entry is in its "⋯" menu: **Open in Gmail** opens the thread on the Gmail site,
  which the Gmail app also claims, at `https://mail.google.com/mail/u/<address>/#all/<thread>`, the
  thread's Gmail ID (`X-GM-THRID`) in hexadecimal. This form is **[unverified]**: Gmail does not
  document it. Outlook threads have no link, because Outlook's mail server gives no thread ID.
- A network without a link for this conversation shows no entry: Signal without a phone number,
  Outlook, and so on. When no app opens a link, a note says so.

### Call

The **Call** button collects the ways the user can call the person and hands the call to the app
that places it. `mux` never dials on its own. When `mux` is the phone app (see
[phone.md](phone.md#default-phone-app)), a phone number opens `mux`'s own dial pad with the number
filled in, and the user taps **Call** there. The call then runs on `mux`'s in-call screen: a large
avatar and name, a grid of round toggle buttons, and one red End button (see
[phone.md](phone.md#in-call-screen)).

- The options, in this order:
  - each of the person's phone numbers, from any identity (the phone's contacts, call history,
    WhatsApp, Signal, Google Messages, …), once per number. Tapping the Phone option calls that
    number on Android, following the phone's permission and SIM rules. The device dialer fills in
    the number when direct calling is unavailable;
  - WhatsApp, Signal, Telegram and Messenger, once per identity the person has there with a usable
    number, username or ID. It opens the person's chat in that app, whose own call button places the
    call. None of these apps documents a link that starts a call, so `mux` never tries one;
  - **Open chat in app to call** on Instagram, Matrix, Slack, Discord and X, where the chat's header
    has a one-tap call (Slack's huddle). The option's line under its name says "Open chat in app to
    call", because the link only opens the chat. Instagram, Matrix and Slack build it from the
    person's identity; Discord and X from the person's 1:1 chat's Open in app link (see
    [Open in app](#open-in-app)), so they need a 1:1 chat in `mux`.
- No link starts a call on any of these networks: Telegram documents no call link (`tg://call` is
  an undocumented Android scheme that does not place a call), Discord's and Slack's documented links
  open a chat or channel only, and Matrix clients open a `matrix.to` user, not a call. LinkedIn,
  Reddit, IRC, XMPP and Bonjour chats have no calls; Google Chat and LINE have no link to a person's
  chat that `mux` can build (Google Chat's needs the space ID of a DM that may not exist; LINE's
  needs the LINE ID). Their reasons are recorded in [networks.md](networks.md).
- In a 1:1 channel view the options of that channel's network come first.
- With one option, tapping Call goes straight to it. With several, a bottom sheet "Call <name>"
  lists them, each with its network icon, its name (Phone, WhatsApp, …) and the number or handle.
- With no option the button is hidden. A group (a group channel view or a merged group) has none,
  because none of these apps has a public link to a group's call or chat by its ID.
- When no app on the phone opens a link, a note says so.
- Which links are known to work:

  | Option | Link | Opens | Verified |
  |---|---|---|---|
  | Phone | Android Telecom or the device dialer | the selected call on Android, or the number filled in the dialer | [Phone call behavior](phone.md#calling-and-messaging-a-number) |
  | WhatsApp | `https://wa.me/<number>`, digits only | the chat | link: WhatsApp docs; on the phone: unverified |
  | Telegram | `https://t.me/<username>`, else `https://t.me/+<number>`, else `tg://openmessage?user_id=<id>` | the chat | `t.me` links: Telegram docs; `tg://openmessage`: unverified |
  | Signal | `https://signal.me/#p/+<number>` | the chat | unverified (the link form is not documented) |
  | Messenger | `https://www.messenger.com/t/<id>`, else `https://www.messenger.com/t/<username>` (the Connect code's link, see [Connect](#connect)) | the chat | Messenger claims `/t/*` in `assetlinks.json`; on the phone: unverified |
  | Instagram | `https://ig.me/m/<username>` | the chat | link: Instagram docs |
  | Matrix | `https://matrix.to/#/<Matrix ID>` | the user in a Matrix client, which offers the chat | unverified |
  | Slack | `slack://user?team=<team ID>&id=<user ID>` | the DM, with its huddle button | link: Slack docs (deep linking) |
  | Discord | `https://discord.com/channels/@me/<channel id>` | the DM | Discord's own link form |
  | X | `https://x.com/messages/<conversation id>` | the DM | unverified (the web client's URL) |

### Bubbles

- In chat, a compact source badge sits on the incoming sender's avatar or across the top edge
  of the first outgoing bubble in a run. Reactions have their own space at the bubble's lower
  edge. Delivery and edit status stay below the bubble decorations. Tapping the badge selects
  its exact send route in the current composer when available. Email also shows its badge in
  single-source timelines. The badge names its network and account for accessibility. Swipe
  left for the message time and date, or press **Info** for its source and other details.
- In received email and GitHub messages, the sender uses the standard left avatar and name.
  Tapping a linked sender opens their contact profile. Email bubbles and the reader show a
  subject, **Report email**, and the participants grouped under **To**, **Cc** and **Bcc**
  labels. The user's own address appears only as "You" under Cc or Bcc. In an email thread, the
  first bubble lists the baseline participants. Later bubbles show only added, removed or moved
  participant chips where the participants change, as defined in
  [email.md](email.md#thread-participants). Tapping a participant shows their exact addresses
  and roles, with Copy and a contact profile when available. Bcc is shown only on the user's own
  outgoing message when its cached header contains it.
- Tapping the title or avatar of an email conversation or GitHub thread opens its profile,
  which lists the visible participants and opens their contact profiles. An email thread's
  profile lists every participant of the thread with their name, email address and roles across
  the thread (From, To, Cc, and Bcc from the user's own sent mail). The baseline participants come
  first, in From, To, Cc, Bcc order. Participants who joined later follow, marked **Added later**.
  A participant who matches a visible contact opens their contact profile. Any other participant
  opens their address with Copy. A calendar chat header opens the event details and its
  organizer and guest list.
- HTML mail fills the timeline width with a fixed-height preview of 60% of the screen, up to 480 dp.
  Pinching, tapping **Show more** on an overflowing email, or choosing **Open email** opens the
  full-screen reader. Plain-text email uses a text bubble. See [email.md](email.md#rendering).
- A call (a chat network's or the phone's) is a compact row, not a bubble: its **call mark** (a ↗
  arrow for an outgoing call or ↙ for an incoming or missed one, then a phone glyph, or a video
  glyph for a video call, in the error colour when missed, declined or blocked), the network's
  icon, and a line that says where the call came from: the state, the network and voice or video,
  then the time for a missed call or the length when known, then the account when the user has
  several on that network. For example "Missed WhatsApp video call · 2 min ago", "Incoming
  Messenger voice call · 4 min · Work", "Outgoing phone call · 45 s", "Declined Signal voice call
  · 1 h ago" or "Telegram group call · 12 min". Every call row, the phone's included, has the icon.
  - **Tapping** a call row calls back where the call happened: a phone call opens the phone app
    with the number filled in (`ACTION_DIAL`, which reaches `mux` when it is the phone app); another
    network's call opens the caller's chat in that network's app (the person's Call option link,
    else the conversation's Open in app link), whose header calls in one tap. A row with neither
    opens its menu. `mux` never places a call by itself (see [phone.md](phone.md)).
  - **Long-press** opens a menu: **Call back in <app>** (**Call back** for a phone call),
    **Message** (a phone call's number in the SMS app; another network's call points the
    composer at that chat in a person's view), **Copy number** when the number is known, and, for
    a phone call, **Manage blocked numbers** where Android offers it.
- A file received by Quick Share or AirDrop (see [nearby-share.md](nearby-share.md)) is a media
  bubble like a chat's, with **Open** and **Show in Files** under it.
- Chat messages use the channel view's bubbles and long-press menu (see
  [Message bubbles](#message-bubbles) and [Message actions](#message-actions)), and the same
  swipe-left timestamp reveal. Each message offers the actions of its own conversation's network. Reply
  points the composer at that message's conversation; Edit puts the text into the composer. The
  composer has the same attachment, emoji and microphone buttons, for the chosen channel.

### Search in conversation

- A search icon beside the overflow menu opens a focused search field above the timeline. Back
  or the close button dismisses search. The field and type chips use the hub search style.
- Search reads the on-device index for the current conversation. A merged person or group searches
  its timeline members, All activity uses the contact's activity scope, and Blast searches within
  the current Blast timeline.
- **Photos**, **Videos**, **Files**, **Audio**, **Locations**, **Links**, **Events** and **Calls** can
  narrow results, including without typed text. When more than one distinct network is available
  in the chat's search scope, a separate row shows the eligible networks. No chip is selected at
  first, so search includes all eligible networks. Tap a network to narrow the results and tap it
  again to clear the restriction without changing the query or content type.
- Opening a chat from a filtered hub keeps the originating network or account scope. Search results
  exclude hidden Stories and deleted messages. Selecting a result closes search and reveals the
  item in the current timeline.

### Reply channel

The composer sends through the eligible routes for the open person and profile. The **Send**
button carries a network dropdown listing existing conversations, accounts that can start a chat,
and verified email addresses. Network and account labels identify the actual sending route.
Phone calls and imported SMS are history sources. SMS/RCS sending in the composer requires an
eligible in-app account such as paired Google Messages.

- **Select multiple** at the top of **Send on** changes the available network rows to checkboxes.
  It appears whenever the person has eligible routes on two or more networks in the active
  profile, even when the person view was opened from a hub filtered to one network: the filter
  narrows the timeline, never the routes a message can go to.
  Choose one exact account and chat or address for each network. Eligible routes include direct
  chats, configured email, paired Google Messages, exact Google Chat email addresses, and each
  permitted Mux messages device chat. Linked KDE Connect and trusted LocalSend chats can supply
  their normal direct device route when the chat belongs to this person. A paired Mux route
  retains its own source message and records delivery when its exact device acknowledges it.
  Android can also include an existing Steam chat with a confirmed friend on the selected account.
  Find My, phone history and other sources with no text route stay out of the picker. The options
  include a network where the person has no chat yet, when an account of that network in the
  profile knows the person's identity there directly, not from a live search or lookup: the send
  starts that one-to-one chat on that exact account and identity (see
  [outbound.md](outbound.md#sending-status-and-retry)). The
  round Send button shows the selected network marks. One tap on Send queues the draft on the selected routes. The
  checkboxes keep their selections after a successful send and reset when the person or profile
  changes.
- The composer offers attachments and actions available on every selected route. The optional
  **Subject** field appears when email is selected and applies to email only. The message body
  goes to every selected route. The user adds an attachment to the draft before tapping Send.
- The merged timeline shows one outgoing bubble fitted to the content, with its network badges
  across its top edge. Confirmed read positions appear as reader avatars below the bubble.
  The newest outgoing bubble shows the delivery summary for the remaining routes, including
  failures and unconfirmed sends. Tapping the summary or choosing **Delivery details** from the
  bubble's menu opens a compact block with each status followed by its network icons. The
  block starts with **Delivered** and **Sent** when present. Tapping the first status collapses
  it. Tapping a network icon selects its exact account and destination in the current composer.
  The bubble's menu also offers failed-route actions.
  Each source chat keeps its own
  message and replies. If a contact split
  separates the routes, their source messages appear in their respective timelines. Editing,
  deleting, reacting, and quoting use the individual source message. A route whose recorded copies
  have all been deleted drops out of the combined bubble. The subject appears when an email route
  remains visible. When all copies are gone, the source chats retain their normal deletion markers.
- The channel chosen when the view opens, in order:
  1. when opened from a network-filtered hub, that network's 1:1 (filtered to
     Email means email);
  2. otherwise the contact's **default send channel**, if the user set one;
  3. otherwise the 1:1 channel the user last sent on, and when the user never sent to the person,
     the most recently active 1:1 channel.
- In **Profiles & chats**, an eligible exact destination's ⋮ offers **Make default**.
  The selected recipient and sending account show **Default** and offer **Clear default** in
  that row's menu. A saved choice applies only while the exact route is eligible in the current
  profile. The composer otherwise uses its normal route rules. A network name alone never
  resolves an ambiguous default.
- Sending on a "new chat" channel first starts the 1:1 through the connector (see
  [chat-networks.md](chat-networks.md#starting-chats-and-groups)), then sends the message there.
  The tap on Send is the explicit action; nothing is started earlier. The same holds for a photo,
  file, location or voice note: the 1:1 starts when the user taps Send in its preview or dialog.
- After a single-channel send, the channel used is the default for the next message.
- For email, the dropdown lists one **Email · <address>** entry per email address of the person. It
  composes a new email with a Subject field, from the address's default sending account (see
  [email.md](email.md)); it replaces listing each email thread separately.
- When emails in the view have blocked remote images, one banner at the top of the timeline offers
  **Load once** for the blocked emails shown. It offers **Always for this contact** when those
  emails share one verified sender (see [email.md](email.md#rendering)). Email bubbles carry no
  image buttons of their own.
- An email bubble's **Reply** and **Reply all** in the long-press menu put the composer
  in reply mode for that message: a context bar reads "Replying to: <subject>" with a close button,
  the Subject field is hidden, and the reply goes out with its threading headers. Closing the bar
  returns to the dropdown's channel.

### Composer

The same composer serves the channel view, the person view and the merged group view.

- **Toolbar.** A slim row above the text field holds the attachment actions as consistent outline
  icons: camera, gallery, file, location, contact and event, then emoji (a smiley outline) and the
  microphone. The icons are plain, on the screen's background, with no container or tint behind
  them; each touch target is at least 40 dp. Only what the chat's network supports shows, and the
  toolbar follows the channel chosen in the Send dropdown. A "new chat" channel shows what the
  network takes in a 1:1. While a chat's list is still loading, or when the core knows none,
  the toolbar shows camera, gallery and file rather than emoji alone; an email or GitHub thread
  shows no attachment actions. "+" appears only when not every action fits
  (narrow screens), and its sheet then lists just the actions that aren't inline; nothing shows twice.
  Stickers and GIFs are in the emoji picker. The text field gets the full width below the toolbar.
- **Field.** A rounded text field with the placeholder "Message"; the placeholder never names the
  channel. It grows smoothly, line by line, up to about six lines, then scrolls. The composer is
  compact: tight paddings and a small toolbar row.
- **Mentions.** In chats that can send native mentions, type a standalone `@` to pick from the
  selected chat's joined participants. Names tolerate small typos, with exact and prefix matches
  first. Handles match the text typed. Tap the result or use the arrow keys and Enter. Escape closes the picker. Picked names stay highlighted while typing.
  Selection replaces only the current token and preserves the rest of the draft. An address such
  as `alice@example.com` stays plain text. A typed `@name` becomes a mention only after a pick.
  Mux keeps selected mentions in the local draft. They belong to the exact chat and profile where
  they were picked. A different send route, editing, translating, scheduling, or sending to several
  chats requires using the selected names as plain text first. Changing the text inside a mention
  unlinks that name. The chat confirms current membership again when sending.
- **Send.** The Send button sits to the right of the field and shows a send icon (a paper plane), no
  text. It carries a compact channel control: just the chosen channel's network icon, with no
  chevron, which opens the dropdown on tap. Its content description names the channel ("Send via
  WhatsApp, change"). The dropdown starts with the available **Send later…**, **Translate…** and
  **Expiring messages…** actions, then a divider, the channels and the other features. A chat
  with one channel still has the dropdown when it offers any of these actions.
- **Expiring messages.** The Send dropdown and [Chat info](#chat-info) use the network's timer
  for the selected conversation and account. The action is greyed out until Mux can verify that
  the network supports setting expiry for everyone in that chat. The dialog names the route and
  closes when the route or profile changes. A draft is optional. Translation and Send later stay
  independent. The network applies its timer to a scheduled message when that message is sent.
- **Matching corners.** The field and the Send button share one shape: every corner of both,
  outer and inner, has the same radius (half the one-line height), with a small gap between them,
  so nothing looks nested. A multi-line field keeps the same corner radius as it grows, and the
  Send button stays anchored at the bottom. This holds in the light and the dark theme.
- **Mode badges.** The send icon stays a paper plane. Translate and Send later keep their badges.
  An active, confirmed expiry timer adds a small badge at the opposite top corner for the selected
  conversation. The Send control's accessible label includes the active duration.
- **Space above the composer.** The timeline keeps about 10 dp of space between the last message
  and the composer, in the channel, person and group views.
- **Send later mode.** Send later… turns the mode on at once with a default time that is never in
  the past: the next 9:00, which is today when it is before 8:00 and otherwise tomorrow (weekends
  included). A bar above the field shows two chips, the date ("Mon 24 Nov ▾") and the time
  ("9:00 ▾"), and the relative hint ("in 18 h"). Tapping the date chip opens only the date picker;
  tapping the time chip opens only the time picker. Preset chips, resolved in local time like the
  Snooze sheet's, set both at once: **In 1 hour**, **This evening** (18:00, before 17:00 only),
  **Tomorrow 9:00**, **Monday 9:00** (the next Monday) and **Custom…** (a date, then a time,
  starting from the selected time). A time in the past, from a chip or Custom…, is refused with
  "Pick a time in the future." and the previous time stays. **Randomize up to 5 minutes after this time** is off for every new
  schedule. When checked, pressing Send chooses one time in that window and saves it. Editing an
  already scheduled message uses its exact time unless the user changes it. Its × leaves the mode.
  While it is on, pressing Send schedules the message.
- **Translate mode.** Translate… shows a bar above the field with the language pair as two chips,
  "English ▾ → Slovak ▾" (the conversation's stored pair by default). The left chip picks the source,
  or **Detect**; the right chip picks the target. An explicit source is never overridden by
  detection. The live preview of the translation follows below as the user types; its × leaves the
  mode. Send
  sends the translation, and the original is kept on the sent message (see
  [Translating what the user sends](#translating-what-the-user-sends)).
- **Translate and send later together.** The two modes combine: with both bars showing, Send
  schedules the translation (only a ready preview, as in translate mode) for the chosen time, and
  never the original. Turning one mode on leaves the other as it is.
- **After scheduling**, the composer clears and a brief snackbar reads "Scheduled for Tomorrow
  9:00" with **Undo**, which cancels that scheduled message. The message shows at once as a
  pending bubble (see [Pending scheduled messages](#pending-scheduled-messages)). Saving an edit of
  a pending message reads "Rescheduled for …", with no Undo.
- **After sending**, the timeline scrolls to the newest message, also when it arrives a moment
  later. Scheduling in send-later mode doesn't scroll.
- **Subject.** While an email address is the target, a Subject field shows above the text field.
  Drafts keep the subject too.
- **Context bar.** Replying to a message or email, or editing one, shows a bar above the toolbar
  that names it, with a close button.
- **Suggested replies.** When suggestions are on for chats and the last message in the
  target chat is someone else's, a row of small chips sits above the toolbar, one per suggestion
  (see [suggested-replies.md](suggested-replies.md#where-learned-suggestions-appear)). In the
  channel view the target chat is the channel; in the person and merged group views it is the chat
  the Send dropdown targets, and only that chat's messages count. Tapping a chip immediately sends
  that exact text to the selected existing conversation/account route, using the normal validated
  send path. When Mux AI prepared a current suggestion for this exact chat, its chip comes first.
  Long-press copies a suggestion into an empty composer for editing. A chip shows its whole text, never
  shortened, and the row scrolls sideways. Generation never sends.
  Revalidate the active profile, route and incoming turn at activation; never choose a fallback
  route or transmit stale reply/edit/attachment context. Keep unsent custom drafts and show send
  failures. Disable repeated activation while in flight and suppress the accepted chip for that
  turn. A tap sends exactly what typing the text and pressing Send would send in that chat, in
  every chat type the composer sends in: 1:1 chats and groups on every network, SMS and RCS
  through Google Messages, LocalSend, KDE Connect, Bitchat and the mux assistant, where it is the
  user's next message. The row shows only while the core reports that the chat's Send works now
  (`send` in `channel.features`); otherwise it hides, and a tap that finds Send no longer working
  says why in the core's words, such as "This chat is read-only on LinkedIn." or "Not connected to
  WhatsApp.", never a generic failure. The row hides while the field has text, while replying to
  or editing a message, for a new chat or an email address, and in email and GitHub threads. Incognito successful-post receipt
  behavior is identical to the normal Send action.
- The composer sits on the screen's background, with no tinted or raised surface and no line; the
  field and the Send pill carry the only fills.

### Query

The person view is the items of the conversations whose `thread_kind` is `person` and whose
`thread_person_id` is the person.

## Contact profile

The contact profile shows who a person is and what links their identities. It opens by tapping the
name in the person view's header, the name in a 1:1 channel view's header, or a sender's name in a
group chat. It is one calm page: a compact header with a few actions, everything else in one ⋮ menu,
and a short, fixed list of titled sections.

It closes when the person was merged into another one or no longer exists. Any other failure to load
it, from the core or the connection to it, keeps the page open with the error and a **Retry** action.

Saved details appear while the app checks linked networks through the active profile's
exact connected accounts. Use one shared progress indicator for this work. Apply only
fields that the connector provides through its existing profile route. A missing result
leaves the saved fields in place. The imported LinkedIn exact-profile check is part of
this same progress when it applies.

### Header

- **Picture.** The person's picture, with a story ring while they have a status or story (see
  [graph.md](graph.md#stories-and-statuses)). Tapping a saved picture opens the fullscreen media
  viewer. Tapping the ring plays the stories. For an initials avatar, tapping opens
  [Choose photo](#choose-photo). A sender logo from a Verified Mark Certificate carries a small
  "verified" tick at the picture's foot (see [sender-logos.md](sender-logos.md#bimi)).
- **Name**, at most two lines.
- **Status and stories.** Under the name, show any known provider About and the current story
  strip. A story carries its own text or caption, with the source shown once. Opening a contact
  makes no automatic provider profile lookup.
- The user's own profile says "You · Settings › People & contacts › My addresses". Other profiles
  show photo history, locations and network identities in their sections.
- **Actions**: round tonal icon buttons with a word under each, only the ones used mux:
  - **Message** opens the person view with its normal reply channel selection, including the
    person's default send channel. A person with no chat yet but a network where one can be
    started gets Message too. The user's own profile and a person who cannot be written to have no
    Message (see [Opening a person](#opening-a-person)).
  - **Call** (see [Call](#call)), when there is a way to call them.
  - **Star** or **Starred**, when Graph offers Keep in touch for this person. Tapping toggles the
    same star used by Graph's Keep in touch.
- **Connect row**: below the actions, an external-open glyph leads a scrollable row of network
  icons. Each icon has an accessible action or state label. Actions that add someone or start a
  chat confirm the exact network and account. Opening an existing provider profile, verified
  Discord chat, or exact Android contact card takes one tap. If the platform cannot open the card,
  Mux shows the verified saved address-book source and its fields. When a destination cannot be
  verified, the relevant icon explains this on tap. The user's own profile has no Connect row.
- **Edit details** opens one editor for contact fields, including adding, editing, and correcting
  sourced values. A section title expands or collapses the section.
- The connections graph appears below the header actions when it has connections to show.

### Profile menu

Everything secondary is in the header's ⋮ menu, in groups separated by dividers. Every item has its
icon (see [Buttons](#buttons)); a group with no item shows nothing.

1. **Pin** or **Unpin** (see [Pinning](#pinning)); **All activity** (see [All activity](#all-activity)).
2. **Choose name**, **Choose photo**, and **Merge with…**. **Merge with…** opens the [Edit screen](#edit-screen), where
   identities can be linked or unlinked. On the user's own profile, it appears when there is more
   than one identity row.
   Where phone contacts can be saved (see [contacts.md](contacts.md#saving-and-editing-phone-contacts)),
   a person with a number or address but no phone contact also gets **Save to phone contacts** and
   **Add to existing contact**, and a person with a phone contact gets **Edit name in phone
   contacts**.
3. **Mute** or **Unmute**, for every chat conversation of the person (none for a person reached only
   by email); **Snooze…**, with **Unsnooze** while a snooze is pending or **Clear** once it has
   come due; **Archive conversation** or **Unarchive conversation**. Archiving confirms that the
   thread moved to the hub's **Archived** filter, where it can be restored (see [Archive](#archive)).
4. **Labels…** (see [Labels](#labels)); **Translation** when translation is available for the
   person's conversations; **Remote images** when automatic image loading is approved for the person;
   **Voice clone** on Android, which opens the person's Voice clone page, or the user's own on their own profile (see
   [talk-mode.md](talk-mode.md#the-voice-clone-page)).
5. **This is me** (see [people.md](people.md#marking-yourself)); on the user's own profile instead
   **This isn't me** when it holds identities the user marked, and the note **From your accounts:
   can't be undone**, never tappable, when it holds identities from accounts.
6. **Share contact** opens [Connect](#connect) showing the person's codes; **Copy details** copies
   their name and every phone number and address, one per line.
7. The [person actions](#person-actions): **In mux** and **On <network>**.

The user's own profile has no thread, so groups 1 (except All activity), 3, 4 (except Voice clone) and 7 and This is me
are not there; group 5 has This isn't me and the accounts note instead.

A hidden or blocked person's profile says "Hidden" or "Blocked in mux" under the name, with
**Unhide** or **Unblock** beside it.

### Person actions

The contact profile's ⋮ menu and a 1:1 chat header's ⋯ menu end with the person actions, in two
titled groups (see [people.md](people.md#hiding-blocking-and-forgetting)):

- **In mux**, never told to any network:
  - **Hide** or **Unhide**.
  - **Block in mux** or **Unblock in mux**.
  - **Archive** or **Unarchive** the person's thread (the same action as in group 3; the chat
    header's menu has it here).
  - **Forget…**, which opens the Forget confirmation.
- **On <network>**, one group per network and account of the person's 1:1 conversations, titled
  with the network and, with several accounts on it, the account label ("On WhatsApp · +1 613…"):
  the network-side actions that account's connector supports, such as **Block…**, **Report…** and
  **Delete chat…** (see [chat-networks.md](chat-networks.md#block-and-report-spam)). A network with
  none shows no group. Each opens its own confirmation that names the network-side effect.

Hide, Unhide, Unblock in mux and Archive act at once and show a snackbar with **Undo**. **Block in
mux** confirms first: "Block Alice in mux? Their messages will be kept but won't notify, and their
chats stay archived. WhatsApp and Telegram aren't told." The networks named are the person's.

**Forget…** opens a confirmation sheet titled "Forget Alice?" that lists:

- **Removed**: each identity Forget removes, with its network and how it is known ("Found by
  search", "Looked up by you"), and "Graph data and suggestions about them";
- **Kept**: everything that stays, each with why ("In your contacts", "In your LinkedIn
  connections", "From your LinkedIn import", "Has chat history"); when anything is kept, the sheet
  says "What's kept stays hidden";
- **Also delete chat history on this device**, a switch that is off, shown when the person has 1:1
  conversations, with their count and message counts ("2 chats · 48 messages"). It says "Chats stay
  on WhatsApp", naming the networks;
- "This can't be undone." and the buttons **Cancel** and **Forget**.

After Forget, the profile and any view of the person close. A snackbar says "Forgot Alice".

### Sections

Under the header come the sections, always in this order. Each is a rounded card with its title;
tapping the title collapses or expands it, and a collapsed section stays collapsed on every profile
while the app runs. A section with nothing to show is not there at all, except for an eligible Map
that is loading or has no available locations.

1. **Connections**: the connections graph (see [graph.md](graph.md#connections)), directly after
   the header actions. **Open Graph** at the lower right opens the main Graph focused on this
   person. The graph's connections and avatar reads stay with the open profile across scrolling
   and collapsing. Changes to contacts, Graph or source access refresh the connections, and
   a changed avatar refreshes its picture.
2. **Map**: one cached preview for this contact, immediately after Connections while Graph is
   on and Incognito is off. A restricted profile still shows the section, including its empty
   state. Combined places and photos require access to their combined sources. Find device
   observations and active live shares use the visible conversations of the current profile.
   My profile also shows the same private current phone fix as the main Map when one is available.
   Its avatar is shown alongside the other visible device points. The phone fix expires and stays
   on this device. Each device keeps its provider, saved time and reported last-seen time. A device's position
   is separate from the contact's addresses. An active live share shows the contact's avatar
   with the same small green dot used for online presence. **Open Map** opens the interactive
   Map for the current profile, selects this contact and fits their visible locations. This also
   works when the profile can see device locations or active live shares alone. A visible device's
   **Show on map** opens its exact observation.
3. **About**: other names, dates, bio, status, language, notes and custom fields. A fact shows its
   type on the left, with its values stacked on the right and source icons at the end of each value.
   Tapping the icons explains the sources. The section keeps review actions and
   shows **Life events** and **Keep in touch** when available. If the details cannot load,
   the section says "Couldn’t load details."
4. **Contact info**: phones, email addresses and websites from the visible sources.
5. **Work**: employers, titles, workspace and professional activity. The GitHub section stays here.
6. **Profiles & chats**: profile links and handles, connected-since dates, identities, and send routes.
   - one compact row per identity: the network glyph, the display name, and the handle (a phone
     number, an email address, or the network's user name or ID) when that identity's handle has no
     sourced entry above it. The row keeps why it belongs to the person and how it is known.
     Identities on one network that share a phone number are one
     row; a WhatsApp phone number and the LID WhatsApp pairs with it are the same account, so they
     show once. When the person has more than one identity, a row can explain an automatic link,
     in plain language: "Linked automatically (same phone
     number)", "Linked automatically (same email)", "Same phone number in your contacts", "Same
     email in your contacts" or "Same name in your contacts" (linked through a contact card). The
     card itself shows "In your contacts";
   - each row's ⋮ has **Copy** (its handles) and **This address is mine** (see
     [people.md](people.md#marking-yourself));
   - exact send destinations offer **Make default** or **Clear default** in their ⋮;
   - an identity that can be detached offers **Unlink**. Confirming separates
     the identity into its own contact and preserves its original chats and accounts. Signed-in
     account identities and their verified aliases are protected;
   - the networks where the person is known but has no conversation yet, each with **Message** (see
     [directory.md](directory.md));
   **All activity** is available in the contact menu.
7. **Photos**: known photo history with source, a thumbnail strip, separate potential matches and
   one **See all** link.
8. **Recent places together**: saved addresses and cities, inferred locations, and places from
   photos with their dates, counts and evidence.

### Layout

- On a narrow phone the page is one column edge to edge, with 8 dp margins at the sides and 8 dp
  between cards. On a wide window or the Mac, the column is at most 720 dp wide and centred.
- Detail rows use standard list density: 12 dp inside the card, a narrow type column, and rows at
  least 40 dp tall with even spacing. A value such as an email address or a phone number stays on
  one line, ellipsized only when it cannot fit. Its source icons and compact 40 dp action buttons
  sit in one row at the end of the value and never wrap onto a second line. Longer free text, such
  as an address, a note or a bio, may wrap. Up to two source icons show, then a "+n" count.
- Cards use the theme's surface colours and type scale, so they follow dark mode.

### Choose name

**Choose name** opens from the profile name or the contact menu. Choose **Automatic**, a name
from a linked identity with its network shown, or **Custom name** to enter your own. The picker
marks the saved choice and applies it on **Save**. The choice changes the name in Mux.

### Choose photo

**Choose photo** picks the person's picture (see
[people.md](people.md#person-name-and-picture)). It opens from **Choose photo** in the contact
profile's menu, from its initials avatar, or from the picture on a group's profile for that group.

A group uses its existing group picture in **Automatic**, falling back to a circular
collage of known current members. Its picker also offers **Members**, even when the group has a
picture. Hub rows and pins, group headers and the group profile use the selected picture. Each
canonical member contributes once, with initials when their own picture is unavailable.
One member fills the circle, two sit side by side, and three or more overlap around the
circumference. In a crowded circle, finer details can give way to a colour for each member.

- At the top, **Choose from gallery…** and **Take photo**. Below them a grid of every candidate, in
  this order, with the current choice marked:
  1. **The network pictures the person already has**, one tile each: each identity's picture
     (WhatsApp, Telegram, Signal, Messenger, Instagram, the phone's contact card and so on) with its
     network glyph as a badge, then the person's sender logos:
     - the person's **BIMI logo**, when one of their authenticated domains has a valid one, labelled
       "Brand logo", with a ✓ when it comes from a Verified Mark Certificate. It is offered for a
       shared domain too, where it is never shown without this pin unless the person is a brand
       sender on it;
     - **Website icon from <domain>**, when the person has exactly one email domain, it is a
       candidate for the person (used by no other person, or the person is a brand sender on it,
       see [sender-logos.md](sender-logos.md#the-domain-heuristic)), it has an authenticated
       sender and it is no [lookalike](sender-logos.md#lookalike-domains). The icon is fetched when the screen opens, even while Settings' website icons are
       off (within the daily cache of [sender-logos.md](sender-logos.md#lookups-and-caching)); the
       tile shows "Loading…" until then, or "No icon" when the site has none. A risk note sits under
       the grid: "Any website can use another company's logo as its icon. Website icons are shown
       only for authenticated mail, and never for a domain that imitates one you already write to."
       While the person's automatic picture is a face cut from Google Photos, **Shuffle** under the
       grid picks another photo of them for Automatic (see
       [google-photos.md](google-photos.md#every-google-photos-name-is-a-person)).
       When the grid offers a brand logo, a note above it reads: "Brand logo: published by the
       sender's domain and shown only when the email passes the domain's authentication checks. It
       is the automatic picture; you can pick another one here." Automatic keeps the brand logo
       ahead of the website icon; the website icon, Initials and the person's other pictures stay
       available to pin.
  2. **Your photo**, while the current choice is a photo of the user's own.
  3. **Automatic**, which restores the default: the best available network picture, then a sender
     logo (see [sender-logos.md](sender-logos.md#picture-priority)), then the Google Photos
     picture (see [google-photos.md](google-photos.md#every-google-photos-name-is-a-person)), then
     initials (see [people.md](people.md#person-name-and-picture)). The tile shows the picture
     Automatic gives: the person's picture while Automatic is the choice, otherwise the best
     identity picture, and the person's initials only when there is none.
  4. **Initials**, which keeps the person's initials whatever pictures appear later.
  5. **From Google Photos**, a headed section at the bottom, while the person has a Google Photos
     identity with photos on this phone: every photo on the phone they are tagged in (see
     [google-photos.md](google-photos.md#avatars)), each as its own thumbnail labelled with its city
     and date. Photos where they are the only person tagged come first, then group photos by
     fewest people tagged (3 people before 5 before 13), each newest first. A group photo's label says how many people are tagged ("4 people"). The first
     12 show, then **Show all (N)** shows the rest.

  A Google Photos-only person has no network pictures, so the grid starts with Automatic and
  Initials and the Google Photos section follows right after them. For a group, the candidates are
  its conversations' pictures, followed by Automatic.
- **Choose from gallery…** opens the system photo picker (no storage permission is needed), then a
  simple crop screen: the photo with a square frame and a circle preview, dragged to move and
  pinched to zoom, with **Use photo** and **Cancel**. The square crop is stored on the device as a
  local media file and never uploaded. On Mac, the native file chooser opens a local image for the
  same crop and save flow.
- **Take photo** takes one with the camera where the app supports capture, then opens the same crop
  screen. Cancel keeps the current photo. If a selected image cannot be opened, show an error with
  a way back to choose another image. If the crop cannot be saved, keep the preview available to
  retry or cancel.
- **A Google Photos photo** opens the same crop screen after on-device face detection:
  - for a photo where the person is the only one tagged, the crop starts framed on the largest
    face found;
  - for a group photo, every face found is drawn as a ring, and the hint reads "Tap the face of
    <name>, or drag to move and pinch to zoom." Tapping a ring frames the crop on that face; the
    user can still drag and pinch. A group photo in which detection finds exactly one face starts
    framed on it;
  - with no face found, the crop starts centred.

  **Use photo** stores the crop as the person's own photo, which wins over every other picture.
- Tapping a candidate, or Use photo, applies at once and closes the screen.

### Compare people

Open a person's profile menu and choose **Compare** to pick other people in the active profile.
In Graph, **Select** lets you tap multiple people and then choose **Compare**. A circle's
**Compare circle** action uses every member that is visible under the current Graph filters.
The comparison keeps the chosen order and allows adding and removing people. The picker
finds eligible saved contacts, including Google Photos names without conversations, within
the active profile. It tolerates small typos in visible names and aliases, with exact and
prefix matches first. The selected and mutual people use their saved, locally available
pictures from eligible sources across the comparison. Checked contacts appear first as full
contact rows and stay visible as the search changes. Tap the checked row again to deselect it.

Person headers appear side by side. Shared evidence is visible beneath them, with each person's
individual details available separately. Direct connections show their recorded
evidence. Shared groups distinguish current membership from people observed in the chat, and
shared group rows use the inbox's group presentation. Shared details such as a company show
the matching people and the sources that supplied the value.

The **Graph** and **Map** tabs use the comparison's results. Graph shows the selected people,
mutual people and their recorded connections to the selection. Graph shows direct
connection evidence and groups people by shared chat or recorded place when possible. Map shows their available places and keeps the usual
location precision and profile rules. Both can expand and let you open the people shown.
Selecting a Graph node highlights it and shows its connections with an Open profile action.

Overview shows one photo with everyone selected. For two people it prefers a locally matched
image with no additional known named tags. The preview opens the shared gallery in the existing
media viewer. The Map’s photo stacks show the same shared set at its recorded coarse locations.
Photos without a recorded point remain available from the preview gallery.
Empty sections describe the available evidence in the active profile.

### All activity

All activity is everything the person did or took part in, across 1:1s and groups, in one timeline.

- It lists, oldest at the top and newest at the bottom like a chat:
  - every item of the person thread (their 1:1 chats, emails, events and meetings);
  - every message the person sent in a group chat;
  - group email threads, and group events and meetings, that include the person.
- It leaves out other people's group messages, so a busy group never drowns the person.
- Each group item carries a chip naming where it happened ("in Fords Adam Nadja Eve") with the
  network's glyph. Tapping the chip opens the group's channel view.
- Days are separated by date headers.
- All activity is read-only. Replies go through the person view or the group.

## Edit screen

The contact **Edit** screen links and unlinks identities. **Merge groups** manages the conversations
of a group using the same layout.

- Open the contact screen from **Merge with…** on its profile or **Edit…** on its hub row.
  Open **Merge groups** from **Merge** on a group profile or **Merge…** on its hub row.
- At the top, a pinned section **In this contact** (for a group: **In this group**) lists what is
  linked now: the person's identities, one row per account as in the contact profile, or the merged
  group's member conversations. Each is checked; unchecking one splits it off.
- Below, a search field lists other local people (with their identities) or other group threads.
  Checking an item merges it in.
- To apply contact changes, tap **Save** in the toolbar or the summary button at the bottom, such
  as **Link 2, unlink 1**. A group's **Merge** or **Unlink** shows the requested changes and applies
  them after confirmation. Group membership on each
  network stays intact. The change is written to the merge-op log (see
  [people.md](people.md#the-merge-op-log)). Unlinked contact identities stay together as a person of
  their own, and each unlinked group conversation goes back to being a group of its own.
- Suggestions are not edited here. Everything that looks like the same person (or group) shows as
  one suggestion card on the [Merge suggestions page](#merge-suggestions-page), where the user ticks the members to merge
  (see [people.md](people.md#suggestions-1)).

## Channel view

The channel view shows a single conversation (one network chat, one email thread or one event),
exactly like a normal chat app. It opens from a network divider in a person or group view, a group row or a standalone row.

- A direct chat and a group chat share the same avatar-and-name header. The avatar carries the
  network badge. When the same network has multiple accounts, a separate line identifies this
  chat's account. Email, events, and other standalone channels can show their source below the title.
- In a 1:1 chat, tapping the header opens the other person's [contact profile](#contact-profile),
  and a **Call** button sits next to the "…" menu (see [Call](#call)).
- In the mux assistant's chat, tapping the title or avatar opens the
  [mux profile](mux-ai.md#profile): the assistant's avatar, name and selected account and model,
  then its settings. The chat's "…" menu has no account, model or rules items.
- The "…" menu (an email thread's "⋯") ends with **Open in <Network>** where the conversation has
  a link (see [Open in app](#open-in-app)).
- A received group message run starts with the sender's name. The sender's avatar sits alongside
  the bottom edge of the last bubble in a received run, with its network badge on the avatar.
  The picture follows the sender's contact profile, falling back to their network photo and then
  initials. Tapping the picture or name opens the sender's contact profile when available.
- A Marketplace chat's header shows the listing title, the other party's name and a "Marketplace"
  label.
- An email thread's header has a menu with the thread actions of [email.md](email.md#actions):
  archive or move to Inbox, delete, mark read or unread, star or unstar, label, move to label and
  report spam. Long-press an email bubble for these actions on its individual message. A starred
  message displays a star.
- The **Report email** icon on the email bubble and full-screen reader opens the same popup. When Gmail Spam also removes the email from Inbox, the checked Archive row
  explains that the move covers it. **Apply** confirms the selection for that email
  (see [email.md](email.md#report-an-email)).
- When the latest email from the thread's sender offers it and passed the authentication gate (see
  [email.md](email.md#unsubscribe)), the thread's menu offers **Unsubscribe…** or **Unsubscribe
  again…**. Once the sender is unsubscribed, a line at the top of the thread says
  "Unsubscribed on <date>", or "Still receiving after unsubscribing on <date>" with **Mute** and
  **Report spam**. The menu offers **Mute sender** or **Unmute sender** for that sender.
- A reply shows a quote at the top of its bubble: the quoted message's sender ("You" for the user)
  and the first line of its text, or "Original message not loaded" when it is not on this device.
  Tapping the quote scrolls to the quoted message when it is loaded.
- **Jumbo emoji.** A message whose text is only emoji, one to six of them with spaces ignored, shows
  them large with no bubble behind them, as Messenger does. The emoji themselves are the bubble.
  Unicode emoji count as one each, including ZWJ sequences, skin tones, flags and keycaps. So does a
  network's custom emoji (see [chat customizations](chat-networks.md#chat-customizations)) when the
  message is only emoji. One emoji shows at 56 sp, two at 48 sp, three at 40 sp, and four to six at
  32 sp. Animated custom emoji keep moving at that size. Everything around the bubble stays: the
  network indicator, the sender's name and avatar in groups, the time and delivery status, reactions
  anchored to the emoji, the long-press menu, the edited mark and the search highlight. A reply
  (which shows a quote), seven or more emoji, or any text, link or media beside the emoji shows a
  normal bubble.
- Reactions show as chips that overlap the bubble's bottom edge, one per emoji with its count when
  more than one person used it, with the emoji large enough to read at a glance. The user's own
  reaction chip is highlighted; tapping a chip adds that reaction, or removes it when it is the
  user's own. A custom emoji reaction shows its image at the emoji's size, and its shortcode until
  the image loads (see [chat customizations](chat-networks.md#chat-customizations)). The person
  view's one-line reaction summary names a custom emoji by its shortcode.
- A **poll** bubble shows its question in bold, then one row per option. Each row has the option's
  text, its vote count, and a bar filled in proportion to the number of voters. The option the
  user chose in the network's own app is checked. A line below reads "N votes", plus "· Closed"
  once the poll ends. An undisclosed poll shows no counts until it closes. Results update in place
  as votes arrive (see [chat-networks.md](chat-networks.md#message-features)). Options cannot be
  tapped; `mux` does not vote.
- A message that mentions the user has a thin accent bar along its leading edge, so the mention
  is easy to find in a busy group.
- A regular text chat bubble has an 80 dp minimum width where the available space permits.
- Images and videos fill the bubble's width edge to edge, with no inner padding and with the
  bubble's rounded corners. A caption, if any, goes below the media.
- Conversation timelines in the channel, person and merged group views use the Inbox day
  divider’s label and rule. A heading starts each loaded local calendar day, including Today.
  Yesterday and earlier dates use the same wording as Inbox. Screen readers get the full date.
  An album stays together under the day of its first message. Incoming turns in the Mux AI chat
  share the message timeline’s day headings and show their dispatch time in the same swipe gutter.
- Consecutive chat bubbles form a run when the sender and exact network, account, conversation,
  and delivery state agree. Neighbours must be no more than two minutes apart and on the same
  local day. Unread dividers, timeline moments, and other rows such as media albums start a new
  run. The channel, person, and merged group views use the same rule.
- Each message keeps its bubble, reactions, actions, edit label, and its own reader receipts.
  Incoming bubbles keep a consistent sender gutter. An outgoing run shows its source icon at
  the top of its first bubble. The icons name the source for accessibility and select the exact
  send route where the current composer supports it. Each message retains its own timestamp
  and source details.
- A chat shows **Sending**, **Retrying**, **Sent**, **Delivered**, **Failed** or **Unconfirmed**
  as text on its newest outgoing message. Older failed or unconfirmed sends keep their own label
  attached to the attempted text or attachment. **Retry** appears on an eligible definite failure
  and dispatches from that message. A synced outgoing message without a receipt shows **Sent**.
  **Delivered** requires a network receipt. Reader avatars replace the inline **Seen** text.
  Email shows the sending result. A scheduled bubble keeps its existing time and actions, with
  the schedule or sending label below its text. See [Failed chat sends](outbound.md#failed-chat-sends).
- Swiping the message list left slides every bubble over together. The gutter shows each
  message's clock time ("14:05") and the date when it isn't today. The source stays in the
  message's badge and **Info** view.
  The reveal follows the finger and springs back on release. With reduced motion it snaps back.
  It is a horizontal drag on the whole list, decided by the first movement, so it never fights
  vertical scrolling. There is no swipe-right gesture on the timeline, so nothing competes with it.
  This holds in the channel view, the person view and the merged group view.
- When a chat opens with unread messages, a divider labelled "New messages" (or "3 unread") marks
  where they start. The chat opens scrolled so the divider is at the top of the screen with the
  first unread message right below it, or as far up as the messages allow; with nothing unread it
  opens at the newest message. If the first unread message is older than the first page, the
  divider marks the unread boundary available on that page. Older pages load on demand.
  The position holds while pictures and emails take their size, until the user scrolls. The divider stays where it is while the chat stays open, even as the messages
  are marked read.
- The person view and merged groups open the same way, with the divider above the oldest unread
  message of any of their conversations.
- When the new-messages divider is above the visible timeline, **Jump to new messages** floats at
  the top center, below any chat header overlay. It brings the divider back to the top of the
  timeline. **Jump to latest message** floats at the bottom center when the timeline is scrolled
  up and returns to the newest message. The same controls appear in channel, person and merged
  group chats. Jumping leaves read state unchanged.
- Pictures and videos take their final height before they load, from the size the network sends.
- A system line from the network, such as a WhatsApp message still waiting to be decrypted or a
  view-once message, shows as a small centred line of muted text without a bubble, sender or
  actions (see [chat-networks.md](chat-networks.md#whatsapp-messages-waiting-for-decryption)).
- A message deleted for everyone shows "Message deleted" in italics in the bubble.
- While someone in the chat is typing, a bubble with three animated dots shows under the newest
  message, with "typing…" in a 1:1, "Nadja is typing…", "Nadja and Ivo are typing…" or "Nadja, Ivo
  and 2 others are typing…" in a group, and "recording…" when the network says they are recording a
  voice note. It goes away when they stop, when their message arrives, or when the network's
  indicator times out without a refresh (a few seconds; each network sets its own). Typing is never
  stored. The hub row and the person view show the same state.
- In the mux assistant's chat, a reply renders as Markdown in an ordinary received bubble that
  starts at the normal left margin: no avatar sits beside replies, so no space is kept for one. Its
  streaming text and the stored reply are one bubble with one list key, so the reply grows in
  place and keeps its width and position when it is stored. A stored reply that is only emoji
  follows **Jumbo emoji**; a reply never changes to jumbo while it streams. The bubble shows the
  turn's live status, and the header's subtitle shows the same label while the turn runs (see
  [mux-ai.md](mux-ai.md#replies)).
- If receipts are suppressed and the Incognito bar is enabled, the composer offers
  **Send receipts now**. The action applies to the eligible Incognito conversations in view.
  While sending it reads "Sending…", and reports the result.

### Find device chats

A Google Find Hub or Apple Find My device opens an exact device chat from its account's device
list, the contact profile's **Channels and identities**, or a single-device Inbox thread. When a
device is linked to a contact, the profile keeps a separate entry for each device. The contact's
other chats and sending routes stay independent. Use the profile's **Merge** or **Unlink** actions
to manage the link.

The device chat shows the exact device’s picture or type icon, provider and account. It shows
the saved status and last seen when supplied, and whether its location is live, last reported,
unavailable, or disabled. Previous status changes appear as timeline entries. A check that leaves
the status unchanged updates the saved observation without adding a timeline entry. **Account settings** opens the device account to update its saved details.
**Show on map** opens the [Map](graph.md#layers) centered on the device's latest recorded
position under its contact. If the position is unavailable, the Map explains why.

**Open in Google Find Hub** or **Open in Apple Find My** opens the provider dashboard, where the user selects
the device and can use the provider's Play Sound action if available. **Link paired device** lets the
user choose an existing KDE Connect or Mux messages pairing by its exact route. An available KDE
Connect pairing adds **Ping**, which reports the send result. A Mux messages pairing adds **Open
paired chat**, where the user can write messages. Removing a pairing or losing its capability
disables its action. Linking a contact grants no permissions to the device's pairings.

### Channel threads

On a chat with native [channel threads](chat-networks.md#channel-threads), a parent message with
synced replies shows **View thread** with the number saved here. A reply opens the same thread.
**Reply in thread** in a supported message's menu can open a thread before it has any replies.

The thread view shows the parent first and its own replies in order. More saved replies load above
the newest page. When the parent has not synced, the view shows that it is unavailable and still
shows replies already saved here. A removed parent shows its tombstone and cannot be used to start
a send. The thread's text composer is scoped to the original account, conversation and native root.
The main composer and its draft are separate. Connection or route failures appear in the thread.
Closing the thread returns to the same spot in the channel.

A Telegram forum topic shows **Topics** when other topics from that forum have synced in the same
profile. The picker marks the current topic and opens a selected topic as its own channel.


### Message actions

Long-pressing a message opens its menu. Each action appears only where the conversation's network
supports it (see [chat-networks.md](chat-networks.md#message-features)); nothing is sent until the
user taps an action.

- A quick-reaction row: 👍 ❤️ 😂 😮 😢 🙏. Tapping one reacts with it, or removes it when it is
  already the user's reaction. Where the chat has its own quick reaction on its network (see
  [chat customizations](chat-networks.md#chat-customizations)), it takes the first place instead of
  👍, and an emoji already in the row is not repeated.
- **Reactions** opens the people and counts for each reaction on the message. Touch and hold a
  reaction chip, or secondary-click it on Mac, to open its emoji first. A normal tap on a chip
  still adds or removes the user's reaction where sending is available. Photos grouped in an album
  show their combined reactions. Names and pictures come from the selected chat's saved provider
  identities. The view marks partial or count-only results when actor names are unavailable.
- **Reply** puts a "Replying to <sender>" bar with the quoted text above the composer, with a close
  button. The next message sent is a reply to it.
- **Edit** (own text messages) puts the text into the composer with an "Editing" bar; sending
  saves the edit. Where the network takes no edits, or the message is past the network's time limit
  or edit count, Edit stays in the menu, greyed out, with the reason under it ("WhatsApp allows
  edits for 15 minutes", "Messenger allows 5 edits", "Google Messages does not support editing",
  "Not connected to Signal"). In the person view and merged groups it applies to that message's
  conversation. The menu follows the network's connection: what the chat supports is read again
  when an account connects or disconnects.
- **Delete for everyone** (own messages, within the network's time limit) asks for confirmation,
  then deletes the message on the network. A confirmed deletion shows **Message deleted**.
  When **Settings → Privacy & security → Keep deleted messages** is on (the default), a supported
  delete for everyone can preserve previously available text and in-app media previews on this device.
  **Show deleted message** on the tombstone opens that content deliberately in the conversation.
  Turning the setting off stops keeping new deletions and hides earlier kept content. Turning it on
  again can show earlier kept content. The setting applies as each deletion arrives.
- **Copy** copies the message text.
- **Forward…** opens a list of recent conversations; tapping one sends a copy of the message there.
- **Delete for me** asks for confirmation, then removes the message from this device only.
  An outgoing message with a confirmed failure offers **Discard**, which removes its failed
  local copy after confirmation.
- **Mark unread** (labelled "Mark unread (this device)" where the network has no unread mark)
  marks the conversation unread from that message: the "New messages" divider moves to it, and the
  unread count becomes the number of messages from others from it to the end (at least one). In
  the person view and merged groups it applies to that message's conversation. Marking unread
  keeps the conversation open. Refreshes, a back gesture, and returning to an opening that stayed
  on the navigation stack keep the mark. A later opening shows the divider and follows the read
  policy. **Mark as read** clears it immediately.
- **Info** shows the message's exact sent date and time ("Mon 23 Nov 2026, 14:05:32"), its status,
  and the network and account it is on. It is the only place that shows an exact time.

### Pending scheduled messages

Every message scheduled with Send later (see [outbound.md](outbound.md#send-later)) shows in its
chat until it goes out, so the user can see that it worked.

- In the channel view, the person view and the merged group view, each pending scheduled message
  of the shown conversations sits at the bottom of the timeline, after the newest message, soonest
  first. It is an outgoing bubble drawn outlined and dimmed, with a clock icon and "Sends Tomorrow
  9:00" (the Snooze sheet's time format: "Today 15:40", "Tomorrow 9:00", "Sat 9:00", "Mon 7 Dec
  9:00"). A translated one carries the translate badge. In a person or group view whose
  conversations span several networks, it shows its network's icon. While it is going out it
  reads "Sending…".
- The bubbles follow the queue live: one that is sent disappears as its normal sent message
  arrives, and cancelling or editing one in the conversation updates it at once.
- Tapping or long-pressing a pending bubble opens a menu with these actions:
  - **Send now** sends it at once;
  - **Edit** puts its text back in the composer in send-later mode at its time, on its
    conversation; Send then saves the change in place of the scheduled message, and closing the
    send-later bar abandons the edit;
  - **Change time** opens the composer's presets (In 1 hour, This evening, Tomorrow 9:00, Monday
    9:00, and Custom…, which starts from the message's current time); a time in the past is
    refused;
  - **Cancel** asks "Cancel this scheduled message?" first, and never sends it.

### Attachments and emoji

The composer has an attachment button and an emoji button in channel, group and person chats.

- The attachment button opens a sheet with **Camera**, **Gallery**, **File**, **Location**,
  **Contact** and **Event**. An entry appears only when the conversation's network takes that kind
  (see [chat-networks.md](chat-networks.md#sending-media)).
- On Android, the composer's **Paste** action and hardware Control+V insert text from a text-only
  clipboard or add an attachment when the clipboard contains an image. Android keyboards
  can also insert images through their image action. On Mac, Command+V pastes an image-only clip,
  and **Paste image** in the context menu or attachment controls can pick the image from a mixed
  clipboard. Paste does not send or start a chat.
- On Mac, drop local photos, videos or files from Finder onto the active chat pane to add them
  to its composer in drop order. Mixed selections use the chat’s existing attachment capabilities.
  The composer keeps its text and shows the same previews and removal buttons as the picker.
  Dropping leaves the originals in place and waits for Send. An unreadable or unsupported file
  leaves the draft unchanged, and a drop for a route that has since closed is discarded.
- Picked photos, videos, GIFs and files appear above the existing message field, with a preview or
  filename and a removal button for each item. The message field holds their caption or accompanying
  text. Picking, pasting, reviewing and removing an attachment do not send it.
- **Gallery** in an existing chat can select several photos or videos. The composer keeps the
  selected order and appends more picks to that draft. Its existing **Send** submits each item to
  the selected conversation. The first caption-capable item carries the text and the first item
  carries the reply. Mux AI gets the text after the files so it can use them before replying.
  If the destination takes messages but the attachments take no caption, the text is sent
  separately to the same conversation after the files. A definite rejection keeps the
  rejected item in the composer and reports the failure. Accepted items leave the inline draft.
  The composer never retries an unconfirmed submission. Files stay bound to their selected chat and
  profile. A picker result for a previous destination is discarded.
- **Location** is one entry, shown where the network takes a location or a live location, and
  hidden where it takes neither. It opens one full-screen sheet (see
  [chat-networks.md](chat-networks.md#maps)). On Android it asks for location permission when needed,
  tries the enabled sources, and offers **Retry location** if no fix arrives. On Mac, drag the map
  to place a pin. Its choices:
  - **Send current location**: the map at the user's point, with its address.
  - **Share a location**: the map with a pin fixed in its centre; the user pans and zooms to the
    place. On Android the user can search for an address, or tap **Here** to move the map back to
    the device’s position. The place’s address, when available, shows under the map.
  - **Share live location**, only where the network keeps a live location moving (Telegram and Matrix, see
    [location-sharing.md](location-sharing.md#sending)): the user's point and the durations
    **15 min**, **1 h** and **8 h** (1 h picked), and **Until I stop** where the network keeps one
    with no end (Telegram). While Incognito is on it carries a warning that sharing sends the
    location until it ends.
  - The map takes the space that is left, so the choices and the primary button always stay on
    screen, above the keyboard and the navigation bar. The primary button is **Send** for a point
    and **Share for 1 h** (the picked duration, **Share until I stop** for no end) for live. Nothing is sent before it; the sheet
    closes once it has sent.
- **Contact** adds one phone contact as a card in the composer.
- **Event** lists the user's upcoming events from the device calendar (asking for the calendar
  permission the first time), and offers **New event**: a form with title, start, end and
  location. Picking an event or saving the form adds it to the composer as an `.ics` file.
- **Voice.** A microphone button sits at the end of the toolbar of every composer that can send
  text: chats on every network, SMS, email threads and email bodies, GitHub threads, nearby
  devices and the mux assistant. Tapping it opens no dialog: the toolbar and Send turn into an
  inline **voice panel** above the text field, and recording starts (asking for the microphone
  permission the first time). The panel holds:
  - a red recording dot, the elapsed time and a live level display: bars that scroll in from the
    right as the microphone's level is sampled, about ten times a second. While paused the bars
    stop and the dot turns grey;
  - the live transcript, which goes straight into the composer's text field as the user speaks.
    It is **added** at the cursor where recording started, joined to the text around it by a
    space, and never replaces text already there. The user can edit it in the field at any time;
    an edit inside the transcript becomes the transcript, and new speech continues after it. An
    edit to the user's own text around it keeps everything typed so far and adds new speech at the
    end. Without a speech model the panel says so and offers **Get a speech model**, the same model
    choice and download that Transcribe offers; the recording works without one;
  - **Pause** (then **Resume**), **Stop** and **Clear**. Pause stops both the recording and the
    transcript; Resume continues the same recording. Stop ends the recording and finishes the
    transcript; nothing is sent. Clear discards the audio and removes only this recording's
    transcript from the field, leaving text the user typed before or around it, and closes the
    panel; when there is more than 10 seconds of audio or an edited transcript it asks first;
  - two send buttons, each sending only on the user's tap:
    - **Send text** finishes the transcript ("Finishing transcript…", at most about 4 seconds,
      then what was transcribed so far), closes the panel and sends
      the whole text field with the composer's own Send, so it goes as the reply, email body,
      scheduled or translated message the composer would send, with any earlier text included.
    - **Send voice** sends the audio as a voice note (see
      [chat-networks.md](chat-networks.md#sending-media)), replying to the message being replied
      to, if any, and removes this recording's transcript from the field, leaving the user's own
      text. It is disabled, with the reason on hover or long-press, where the chat takes no voice
      notes ("This chat doesn't take voice messages") or takes them only in a format the app can't
      record ("This chat takes voice messages only as …"). There the panel records for the
      transcript alone and keeps no audio file.
  Recording stops at the network's maximum voice-note length, or after 30 minutes where there is
  none, and the panel says so. Leaving the app (the app going to the background) pauses the
  recording. Leaving the chat or switching the Send channel discards the panel; the transcript
  already in the field stays there. The voice panel sends no typing or recording indicator to the
  chat, so it needs nothing from Incognito; the system's own microphone indicator shows while it
  records. Media pauses while it records, and it does not record during a phone call. Audio stays on the device until a send.
- **Talk.** Beside the microphone, a **Talk** button (a head with sound waves) turns the chat's
  composer into Talk mode: one large hold-to-talk button that sends on release, with replies read
  aloud (see [talk-mode.md](talk-mode.md)).
- **Dictate** below the body of the email compose dialog opens the same panel for the body alone:
  the subject and recipients are never touched, Send voice is disabled ("Voice notes can't be sent
  by email"), and **Insert** takes the place of Send text: it finishes the transcript, leaves it
  in the body and closes the panel. The dialog's own Send sends the email.
- The emoji button opens one picker with three tabs: **Emoji** (tapping one inserts it into the
  draft), **Stickers** and **GIFs** (tapping one asks to send it). Emoji uses the bundled Unicode 17
  catalog, with category buttons and **Search** for names, keywords and pasted emoji. Search
  works on the device. **Recently used** shows selections in order of use, newest first, once
  each, and remembers them on this device across visits and restarts. Stickers and GIFs
  are the ones the user has received, newest first, shown only where the network takes them. An
  empty tab says how it fills ("Stickers you receive show up here."). The GIFs tab has a search
  field once a Giphy key is set, and otherwise a short note on how to add one.
- The message menu's reaction row has a **+** that opens the picker's Emoji tab to react with any
  emoji the network allows. Search and Recently used offer only reactions the selected chat accepts.
- Voice notes play inside the bubble with a play button, a waveform and their length. Tapping a
  video opens the media viewer. A received GIF shows its first frame until tapped.
- Received HEIC and HEIF photos can show a picture preview even when the sender shares them as
  files. The original file stays available to open or share. Preview decoding uses system image
  support and leaves the saved attachment untouched.
- Tapping a picture, video, GIF or sticker opens the **media viewer** (below), in the channel view, the
  person view and merged groups, and from an email's image attachment. Long-pressing a chat photo
  directly opens that message's actions. A photo without a caption fills the bubble down to its
  bottom edge. Edits, delivery status and reader avatars sit below the bubble. A swipe reveals
  the message time.
- While media or a preview is loading, its visual placeholder shows progress. Keep captions and
  file names available. When media is unavailable, show that state instead of continuing to
  show progress. Keep the reserved frame for a picture with known proportions.
- Files show a preview by type, in chat bubbles and as email attachments:
  - **PDF:** the first page as a thumbnail, with the name, the page count and the size. Tapping it
    opens the **PDF viewer**: its pages in a scrolling list, zoomable, with **Share**, **Save** (to
    Downloads) and **Open with**.
  - **Video:** its first frame with a play mark and its length.
  - **Audio file:** the voice note player, inline.
  - **Text and code** (`.txt`, `.md`, `.json`, `.csv`, `.log` and the like, up to 256 KB): the first
    lines inline; tapping shows the whole text, in a monospace font for code and data.
  - **Word, Excel and PowerPoint:** a card in the application's style (a "W", "X" or "P" mark), with
    the name and size; tapping opens it in the phone's app. No document is rendered in the app.
  - Contact cards and calendar events keep their cards; other files show a plain file card.
- A message with a link shows a **link preview card** under its text: the picture, the title, two
  lines of description and the site's domain (see
  [chat-networks.md](chat-networks.md#link-previews)). The network's own preview is used when it sent
  one; otherwise the card appears only when **Fetch link previews** is on. A YouTube link shows the
  video's thumbnail with a play mark. Tapping the card opens the link, as any link does, and
  long-pressing it shows the link sheet (see [links.md](links.md)).
- **Links in a bubble's text** are underlined. Tapping one opens it at once, unless it looks
  suspicious, which shows the warning sheet first; long-pressing one shows the link sheet with the
  full real address, Open, Copy link and Share (see [links.md](links.md#tap-and-long-press)).
  Long-pressing elsewhere in the bubble still opens the message menu.

#### Camera capture on Android

Accepting a **Camera** photo adds it to the chat draft. If Android recreates Mux while the camera is
open, Mux can add the photo once the original chat, send route and profile are verified again.
Cancelling leaves the draft alone. If the camera returns without a readable photo, the composer
explains how to try again.

### Albums

Photos and videos sent together (see [chat-networks.md](chat-networks.md#albums)) show as one bubble:

- The bubble shows a stack of up to three of the pictures, each slightly turned and offset, with
  "+N" for the rest and a video mark when the album has videos. A caption shows under the stack.
- Tapping the stack opens the album: a grid of its pictures and videos, two columns (three on wide
  screens), videos with their length, and the sender and time at the top. Tapping one opens the
  media viewer at it, swiping through the album only; videos play there.
- Long-press the stack to open the message menu. Reactions and replies apply to the album's first
  item. The bubble shows the reactions of all its items together. A caption forms part of the album
  bubble. Standalone images, standalone videos, and media-only stacks have no bubble fill.
  Captions and text keep their bubble treatment. Message status sits below the bubble.
- Choose **Save all** in the open album’s header or in the stack’s message menu to export its
  available photos and videos. The album shows progress and reports how many were saved, already
  saved, unavailable, or failed. Closing the album stops the remaining exports and keeps files
  already saved. You can retry without creating another copy of an unchanged export.

### Media viewer

- A black screen with the picture fitted to it. Pinch zooms up to 5×; while zoomed, dragging pans,
  and a double tap zooms in or back out.
- It shows the picture already in the bubble (or the strip's or grid's thumbnail) at once, then
  crossfades to the picture decoded from the file or the phone's photo at the screen's size, upright
  as its EXIF orientation says. Zoomed in past that size, the visible part is decoded again at full
  detail once the gesture settles. A decoded copy never holds more than about 12 MP, so a 50 MP
  photo cannot run the phone out of memory. The pictures beside the shown one are decoded ahead,
  at screen size only, and a picture's copies are let go once it is swiped away. Only the selected, settled video page
  plays on Android and macOS. Swiping away or closing the viewer stops and releases its player.
  **Open with** can open a separate system player. This holds for chat media, email attachments,
  search results and phone photos alike.
- GIFs and stickers move, as they do in the network's app, including Lottie stickers. With the
  system's animations off or Battery Saver on they show their first frame (see
  [chat customizations](chat-networks.md#animated-emoji-and-stickers)).
- Swiping left and right goes through the conversation's media, oldest first, newest last; from
  an album, through the album's photos and videos.
- Swiping down (when not zoomed) or Back closes it.
- The top bar shows the sender and the friendly time, and has **Share**, **Save**,
  **Open with** and **Forward…** (the message's forward picker; an email attachment has no Forward).
  Share opens the system share picker for the local file. mux leaves target selection to the user.
  Save preserves the original bytes and uses the media format to name the saved file.
- Android publishes images to MediaStore in **Pictures/Mux** and videos in **Movies/Mux**, with no
  storage permission. Android indexes the original capture metadata where available. Without it,
  mux supplies the message date or save date, and Android may display the file's date instead.
  Find the Mux folder in Google Photos under **Collections → On this device**, or in
  Samsung Gallery under **Albums**. Google Photos controls whether other apps' media appears in its
  main Photos view and whether device folders are backed up. On macOS both actions export to
  **Pictures/Mux**. On upgrade, Android moves previously published media owned by mux from the
  old gallery folders into the new folders.
- **Photos with a person** open in the full-screen viewer from a profile, a **Photos with <name>**
  timeline, or a shared-photo strip. The viewer opens at the tapped tile and swipes through the
  gallery in its order. The tagged people appear at the top and open their contact profiles. The
  source (Google Photos Takeout or the phone photo library), capture date and place appear near
  the bottom when known. When there is no matching local file or a matched file cannot be opened,
  the viewer explains that and keeps the details available. Swiping includes those entries.
- A single tap on the photo or its background hides the viewer controls, tagged people and details
  together, and another tap restores them. The Android viewer window also hides its system bars
  while the controls are hidden. The picture's size, position and zoom stay the same. The chosen
  visibility stays as the user swipes through the gallery. A new viewer opens with details shown.
- Readable local photos and videos open by content URI. **Share**, **Save**, **Open
  in…**, and **Set as <name>'s photo** require readable media. **Show on map** opens the in-app
  Map when the photo has a location and a place the Map can open, including a photo with details only.
- A location shows a small map with a pin and the place's name or address. Tapping it opens the
  point in the phone's maps app.
- A live location shows the live card instead: the map and "Live · updated 2 min ago · until
  14:30", updated in place, then "Live location ended · last seen 14:32"; one from a network mux
  cannot follow says where to follow it (see [location-sharing.md](location-sharing.md#in-the-chat)).
- A calendar event (an `.ics` file) shows as an event card: its title, when it is, where, and **Add
  to calendar**, which opens the phone's calendar with the event filled in.
- A calendar event from the phone's calendar shows a compact title, occurrence time, and
  calendar marker. Tap the card to open the same event details page as in Calendar and the
  standalone Inbox event row. **Join** remains available for its meeting link.
  [Event card](calendar-meetings.md#event-card)
- A message the app cannot render shows "Unsupported message (<type>)". Every message's long-press
  menu has **View raw data**, which shows the message's stored event JSON, scrollable, selectable
  and with **Copy**.

### Chat status bar

The standard status panel above a chat's messages: one framework for every chat that shows the
state of something running or arranged in it (a Google Photos import today; deliveries, flights,
trips and rides, live location, unsubscribe status and scheduled sends are to move onto it). It is
`ChatStatusBar` in the shared app code; a feature only maps its data to a `StatusBarState`.

- **Collapsed**: one line. A leading icon (the network's), the title and a summary ("Importing · 3
  of 13 · 21%"), an optional progress bar under it (with an end, or without one) in a tone colour,
  an optional primary action ("Resume (fast)"), and a chevron. Tapping the line or the chevron
  opens and closes it.
- **Expanded**: below the line, rows, each with an optional icon, a label, its state, its own
  progress and an action; an optional details text; and a row of actions. At most 40% of the screen
  high; the rest scrolls inside it.
- **Remembered per kind**: the bar of a kind (its `key`, such as `gphotos`) opens expanded the first
  time that kind is seen and collapsed after that, unless the user left it expanded; the choice
  survives a restart.
- **Never covering the chat**: it sits above the timeline and takes its own room, so the messages
  start below it.
- **Done**: an ended state is one line with **Dismiss**; dismissed, it does not come back for that
  item (`dismissKey`).
- **Tones**: normal, warning, error and success, the Live Update colours
  ([tracking.md](tracking.md)) for the first three; light and dark themes alike.

The API, in short:

- `StatusBarState(key, title, summary, icon, progress, tone, primary, rows, details, actions,
  done, dismissKey)`;
- `StatusRow(key, label, state, progress, tone, detail, action, icon)`;
- `StatusProgress(fraction)`: `null` for no end; `StatusTone`: `Normal`, `Warning`, `Error`,
  `Success`; `StatusAction(label, onClick)`;
- `ChatStatusBar(state)` draws the bar; `StatusRows(rows)` draws the rows alone, as Settings → Google
  Photos does; `StatusBarMemory` keeps the expanded, seen and dismissed choices.

### Chat menu

A chat conversation's header "…" menu holds **Mute** or **Unmute**, **Mark unread** and **Delete
chat…**, next to the thread actions. Each says when it stays on this device ("Mute (this device)").
**Delete chat…** asks for confirmation: "Delete this chat on WhatsApp and on this device?", and in a
group, "You will leave the group." After a delete the view closes.

A chat whose network delivered a theme or chat colour offers **Use network theme**, a check item
that is on by default. Turning it off shows that chat in mux's own colours. The choice is kept per
chat on this device (the chat preference `network_theme`, `off` when turned off). Nicknames and the
quick reaction stay either way. See [chat customizations](chat-networks.md#chat-customizations).

A person's 1:1 chat menu ends with the [person actions](#person-actions). An eligible direct chat
offers **Block…** or **Unblock…** in its **On <network>** group. In an unblocked
paired Google Messages chat, **Report…** opens a choice between **Block** and **Block and report
spam**. In a person conversation, the same dialog identifies each available network and account,
and acts on the one route selected. The user confirms the selected action. See [Block and report
spam](chat-networks.md#block-and-report-spam).

### Chat info

Chat networks keep some state about a chat that is not a message: its topic or description, its
pinned messages, its disappearing-message timer and whether only admins can send. A chat with
network room state or an available network expiry control offers **Chat info** in its header "…" menu.
The core reads network values from stored room state (see
[chat-networks.md](chat-networks.md#chat-state)).

- **Topic** (or description): the full text, selectable; links in it open as in messages.
- **Expiring messages** shows the network's timer and whether it counts from sending or reading.
  Mux can change it for verified, connected Telegram direct chats between people. It shows the
  new timer once Telegram confirms it. Use the network's app when its timer is available there.
- **Only admins can send**: shown when the network reports it; the composer stays as it is, and a
  send the network refuses fails as usual.
- **Pinned messages**: one row each, newest pin first, with the sender and the first line of the
  text, or "Message not loaded" when it is not on this device.

Telegram expires applicable messages for the participants after sending. Previously exported copies
remain separate. Mux stops running older device-only timers, keeps messages still present, and
retains the existing replay fence for messages those timers already removed.

**Message encryption** appears in Chat info on networks where Mux can check the linked route.
It shows whether Mux can confirm native end-to-end encryption for messages in this chat. The
status holds for that account and chat, even when the same person is reachable through other
accounts. See [Message encryption](chat-networks.md#message-encryption).

### Typing and read receipts

- Opening a conversation marks it read on this device. A message that arrives in an open
  conversation while mux is in the background stays unread until mux is on screen again. On the
  Mac, mux is in the background while its window is closed or minimized or the app is hidden; a
  window that is only behind another app still counts as on screen. While Incognito is active, the
  three [Incognito settings](#incognito) apply. In a merged view, each conversation's own selection
  determines its behavior. Once an outgoing message has been posted,
  supported earlier receipts go out on that conversation.
- Small reader avatars sit at the bottom right below the messages they read, including incoming
  messages with exact receipt targets. Each message is already read by its author, so the author's
  own avatar is omitted from its reader list and count. The remaining avatars stay at their
  reported positions. An album shows receipts for its photos and videos together. A newer receipt
  moves the reader's avatar within that source conversation. A merged timeline keeps each
  conversation's positions separate and follows the account and network filter.
- Group avatars require a provider receipt with an identified reader and message. In a direct chat
  with one established remote participant, that person's avatar can also mark the latest outgoing
  message the provider reports as read. An aggregate group status or delivery alone gives no
  avatar. Reader pictures use the contact photo when available, then the network photo or initials.
- When the chat's settings allow it, typing in the composer sends "typing" at most every few
  seconds and "stopped" after a pause or when the message is sent. It never goes out while
  Incognito suppresses typing (see [safety.md](safety.md#incognito-and-presence)), in a pending
  request, or on a network whose Typing capability is No (see
  [chat-networks.md](chat-networks.md#typing-indicators)).

## Voice notes and translation

Voice notes can be transcribed and messages translated. Both run **on the device only**: no message
text or audio is ever sent to a cloud service for them. The engines and their language coverage are
in [apps.md](apps.md#on-device-language-tools).

They work in every timeline that shows chat bubbles: the person view, a merged group and the
channel view. Email bubbles are not transcribed or translated.

### Transcribing voice notes

- A voice note's bubble (an audio message the network marks as a voice message) shows a
  **Transcribe** action. Other audio files and videos have no Transcribe action.
- Tapping Transcribe transcribes the note on the device and shows the text inside the bubble under
  the voice-note label, with the language it was heard in ("Transcript · Slovak").
- The language is detected automatically. The bubble's long-press menu offers **Transcribe again
  as** English, Slovak, Mongolian or Auto, for when detection picked the wrong language.
- While it runs, the bubble shows "Transcribing…". A failure shows its reason and **Retry**.
- A transcript is stored locally per item (see [data-model.md](data-model.md#item-texts)), so it is
  done once and shows immediately the next time.
- **Auto-transcribe** is a setting, off by default. When it is on and a speech model is installed,
  every voice note is transcribed without a tap as soon as it is shown in a timeline.

#### Speech model

- Transcription needs a speech model that is not part of the app. The first Transcribe tap, or the
  **Voice and translation** screen, offers the models with their download sizes:
  - **Base**, about 60 MB: faster, good for English;
  - **Small**, about 190 MB: slower, noticeably better for Slovak and Mongolian.
- Nothing is downloaded until the user taps **Download** for a model. The download shows its
  progress and can be cancelled. The file is checked against its known SHA-256 and kept in the app's
  private files. The Voice and translation screen shows the installed model and can delete it.

### Translating what the user receives

- A long-press on a message bubble with text opens a small menu with **Translate**.
- Translate translates the message into the conversation's incoming target language (see
  [Per-conversation translation settings](#per-conversation-translation-settings)), which defaults to
  the **translation language**, a setting that defaults to the device's language when it can be
  translated into, and English otherwise. The source language is the conversation's incoming source
  when one is set; otherwise it is detected on the device. A set source is never overridden by
  detection.
- The translated text replaces the bubble's text, with a line under it, "Translated from Slovak ·
  Show original". Tapping it switches between the original and the translation.
- When the message is already in the target language, or it cannot be translated on the device, the
  bubble says so and keeps the original.
- When its language cannot be recognized, the bubble offers **Translate as Mongolian** and
  **Choose language…** instead, and translates the message from the language picked.
- A translation made by OPUS-MT, the engine used for Mongolian (see
  [apps.md](apps.md#translation-three-engines-routed-per-language-pair)), says "Low-quality
  translation (OPUS-MT)" in the line under it, so it is never mistaken for a reliable one.
- The message's **Info** names the engine that translated it (Gemini Nano, ML Kit or OPUS-MT) and,
  for a voice note, the speech model that transcribed it. For Mongolian written in Latin letters it
  also shows the Cyrillic text the translation was made from.
- The same menu holds **Always translate incoming**, a per-conversation setting. While it is on,
  every incoming message with text in that conversation is shown translated, with the same toggle
  back to the original. The user's own messages are left as they are.
- Translations are stored locally per item, like transcripts. A transcript can be translated too.

#### Mongolian in Latin letters

Mongolian is often written in Latin letters in chats, with abbreviations and slang ("oor gazar ymar
unetei bga bol"). Language detection does not recognize it, and the Mongolian engine expects
Cyrillic. Mongolian is one language choice, whatever the script: when the source is Mongolian,
every word written in Latin letters is transliterated to Cyrillic on the device, words already in
Cyrillic are left as they are, and then the message is translated ("өөр газар ямар үнэтэй байгаа
бол"). There is no separate "Mongolian (Latin)" choice.

- The transliteration is rule-based: digraphs (kh, ch, sh, ts, zh, ya, yo, yu, ye), vowel pairs,
  "i" after a vowel as "й", ö and ü, and Mongolian vowel harmony for o/ө and u/ү (front-vowel words
  take ө and ү). Word-initial "y" before a consonant is read as ү.
- A small dictionary covers common chat abbreviations and slang first, such as bga → байгаа,
  bn → байна, ym → юм, bol → бол, uu → уу, sn → сайн, bh → байх and bhgu → байхгүй.
- The Cyrillic intermediate is stored with the translation and shown in the message's Info, so the
  user can judge it. The result keeps the "Low-quality translation (OPUS-MT)" label.

#### Per-conversation translation settings

A contact's **About** shows their language when the user has chosen one or when recent messages
give a clear signal. It labels a choice as **Chosen** and an inference as **Likely** or
**High confidence**, with the number of agreeing samples. Without enough agreement it shows
**Unknown**. The app checks a bounded sample of recent incoming original plain text from linked
identities in this person's 1:1 chats, using the installed on-device language identifier.
It skips group activity, email and provider notices, media, forwarded and quoted material,
repeated text and fragments too short to identify reliably. It does not use a person's name,
location or phone number as a language signal. The sample and its confidence stay in memory while
the profile is open.

Open **⋮ → Translation** on a contact profile to choose **My language** and **Their language**.
An existing explicit language choice takes precedence. Otherwise **Automatic** suggests the
inferred language when the translation engine supports it. In Automatic, incoming translation
still detects the source per message. Enabling **Always translate when sending** uses the
suggested language as the outgoing target if it differs from **My language**. That target stays
set while the switch is on. Changing the language alone does not enable either switch. The same
pair applies across the person's existing 1:1 conversations when saved, and outgoing translation
still previews the message before sending.

The group profile has its own **Translation** section with incoming source and target, outgoing
source and target, and the two switches. The settings agree with the composer and bubble menu.

#### Translation models

- Each language needs its own translation model, downloaded once: about 30 MB per ML Kit language
  (English is always needed, because translations go through English), and about 114 MB per
  direction for Mongolian (OPUS-MT, Mongolian → English and English → Mongolian).
- When a translation needs a model that is not installed, the app asks first, naming the languages
  and the size ("Download Slovak and English translation models, about 30 MB each?"). Nothing is
  downloaded before the user taps **Download**. The Voice and translation screen lists the
  installed models and can delete them.

### Translating what the user sends

The composer's Send dropdown (see [Reply channel](#reply-channel)) offers **Translate and send…**.

- It opens the translate-and-send sheet: the source and target languages, the translated text as a
  preview, which the user can still edit, and a choice between **Once** and **Always for this
  conversation**.
- A language the user picked is used exactly. The sheet starts with the pair last picked in this
  conversation, which the Send dropdown also shows ("Translate and send (English → Slovak)…").
  Only a source the user has not set is detected from the draft, falling back to the user's
  translation language; only a target not set yet defaults to the language of the conversation's
  latest incoming message. Detection never replaces a picked source, and the target is never
  swapped.
- Nothing is sent until the user taps **Send** in the sheet. Cancel keeps the draft.
- An OPUS-MT preview carries the same "Low-quality translation (OPUS-MT)" label above the text.
- **Send** is enabled only once a translation was made. The draft is never sent untranslated in its
  place: when the source and target are the same language, a language cannot be translated on the
  device ("Mongolian can't be translated on this device"), a model is missing or the engine fails,
  the sheet says so and Send stays disabled.
- **Always for this conversation** stores the language as a per-conversation setting. From then on,
  each tap on the composer's Send in that conversation opens the sheet with the translation preview
  first, and the dropdown offers **Stop translating** instead.
- Sending on a channel with no conversation yet (a "new chat" channel) offers only Once.
- The message the network receives is the translation. The user's original text is kept locally
  on the sent item, and its bubble says "Translated from English · Show original".
- The channel view's plain Send button follows the conversation's Always setting in the same way.

### Voice and translation settings

The **Voice and translation** screen, in Settings → Messaging, holds:

- the multilingual voice-note model: installed or not, its size, **Download** and **Delete**;
- on Android, optional **Fast English (FUTO)** for the voice composer and Talk, with its own
  **Download**, **Delete**, and switch. The voice-note model still controls stored voice messages;
- **Auto-transcribe voice notes**, on or off;
- the **translation language**;
- the installed translation models, each with its size and **Delete**, and the two OPUS-MT
  Mongolian models with **Download** or **Delete**;
- whether Gemini Nano is available on this phone;
- a line saying that transcription and translation run on the device and never send message text or
  audio anywhere.

## One-time codes

`mux` finds one-time codes (verification, sign-in, 2FA and login codes) in new incoming messages
from every source: SMS and RCS, email, WhatsApp, Telegram, Signal and the other chats. It offers each
code where it can be used at once. The research and the options weighed are in
[plan/one-time-codes.md](plan/one-time-codes.md).

- **Which messages:** an incoming message from someone else that notifies (or is held for a
  profile's summary) and is less than 10 minutes old when it arrives. History, backfill and
  lookback mail, the user's own messages and muted chats never offer a code.
- **What is read:** a chat message's whole text; an email's subject and the first 1,000 characters
  of its text. A code lower in a long email is not offered. For an email whose plain-text part
  joins the digits of a code label to the next word, the core can confirm the same digits in the
  visible text of a cached HTML alternative. The usual code checks and freshness rules still apply.
- **Detection** is on the device, in the core. A code is 4–8 digits (also written `123-456`,
  `123 456` or `G-123456`) or 4–10 uppercase letters and digits. It must be within 40 characters of
  a code word in one of several languages: "code", "verification code", "security code", "login
  code", "one-time", "OTP", "passcode", "2FA", "kód", "overovací kód", "Bestätigungscode",
  "código" and others. "PIN" and "TAN" count for less, because they also name things that are not
  codes. Never a code:
  - amounts and currencies, dates, times and years, phone numbers, card endings, links and
    addresses;
  - order, tracking, booking and reference numbers, including every order, parcel, booking and
    flight number that [Tracking](tracking.md) finds in the same message;
  - numbers longer than 8 digits.
- **Calendar mail is never a code:** an email with a `text/calendar` part or an `.ics`
  attachment, an invitation subject ("Invitation:", "Updated invitation", "Accepted:",
  "Declined:", "Tentatively accepted:", "Canceled event" and their Slovak forms), or a Google
  Calendar or Outlook invitation template.
- **Meeting dial-ins are never codes:** a message that speaks of a Zoom, Google Meet, Teams or
  Webex meeting (a meeting link, "Meeting ID", "Join by phone", "dial-in") offers no code, so a
  meeting passcode or PIN is never offered.
- **Score:** each candidate gets a score from its keyword's distance and strength, a typical
  length (6 digits), the code alone on its line or in bold, a "do not share" or validity phrase, a
  code-sending sender (an SMS short code or sender name, a no-reply or security address,
  Telegram's service account), and a short message. Long messages, a weak keyword, several
  candidates and an order or delivery message lower it. A code is offered only at score 4 or
  more: high confidence at 6 or more, medium below.
- **Never a code from…** (user rules): the user can turn off codes from a **sender address**, a
  **sender domain**, a **subject** (its normalised start, such as "updated invitation") or a
  **chat**. A message that matches a rule offers no code, notification, banner or automatic copy.
- **The issuer** is the service the code is for ("Your Revolut code…", "G-" for Google, an SMS sender
  name, the email's sender), shown with the source: "Revolut · SMS".
- **Expiry:** the validity the message states ("valid for 10 minutes", "platný 5 minút"), or 10
  minutes. After it, the code is no longer offered; the message stays.
- **On Android:** the fresh code and its issuer appear in the source message notification,
  with **Copy code** and **Not a code** (see [apps.md](apps.md#android-notifications)).
  Tapping the notification opens the conversation. The notification follows the conversation's
  alert and privacy settings.
- **On Mac:** while `mux` is open, a banner slides in with the code, source, expiry,
  **Copy**, **Not a code** and **✕**. Tapping the text opens the chat. The banner goes away when
  the code is copied, dismissed, ruled out or expired. **Copy** writes a concealed, transient
  clipboard entry on this Mac. If the clipboard write fails, the banner shows an error and lets
  the user try again while the code is fresh.
- **Not a code** opens rule choices. It offers what to rule out: **This sender** (the address or
  number), **This domain** (emails only), **This subject** ("Emails starting “Updated invitation”",
  emails only) and **This chat**. Choosing one stores the rule, removes the offer and says what
  was ruled out. The source message stays.
- **Copying** marks the copy sensitive, so Android's copy preview and the keyboard's clipboard
  suggestion show dots. Copying changes nothing else: it leaves the message and its read state
  as they were. Opening the chat later follows the receipt policy.
- **Copy codes automatically** (off by default) tries to copy high-confidence codes as they arrive
  while Mux has focus and the phone is unlocked. Telegram's own login code and codes ruled out
  by the user or below the threshold are excluded. The notification says **Copied** after the
  clipboard write is verified. Android manages how long its clipboard entry stays available.
- On Mac, the same switch enables automatic copying for eligible live SMS received through
  [Device Sync](sync.md#live-sms). Mux marks the copy transient and concealed. On expiry it
  clears only the clipboard entry it wrote, leaving any subsequent copy alone.
- **Privacy:** codes are never logged. The message itself is kept, previewed and searchable like
  any other message. The recent detections keep only a masked code ("•••• 56").
- **Settings → Notifications → One-time codes** (see [Notification settings](#notification-settings)),
  also reached from Settings → Privacy & security, has:
  - **One-time codes** (on) and **Copy codes automatically** (off);
  - **Never a code from**: the user's rules, each with what it matches ("Sender
    no-reply@example.com", "Domain example.com", "Subject “updated invitation”", "Chat Alice")
    and a delete button;
  - **Recent detections**: a read-only list of the last 20 codes offered, newest first, each with
    its sender, time, masked code and detection reason.

  The channel's sound and lock-screen behaviour are Android's own channel settings.

## Search

Full-text search uses the FTS5 index over item summaries, stripped bodies, voice-note transcripts
(see [Voice notes and translation](#voice-notes-and-translation)), person names, and identity
names and handles. Hub search and people pickers share typo-tolerant name matching. Exact and
prefix name matches rank above typos. An edited word needs at least four letters, and two edits
are allowed from eight letters. A swap of adjacent letters counts as one edit.

Hub search also joins adjacent parts of group titles across punctuation and spaces. The query
`cedarridge` finds “Cedar-Ridge 4 Alumni”. It searches the merged group's display name and the
native titles visible in the current account and profile scope, then ranks and limits results.
Digits in a title can match literally. Phone numbers, addresses and provider identifiers keep
their literal lookup.

When a search is open in a conversation or merged conversation, writes outside its known
source conversations do not refresh its results. Related writes are grouped into serialized
refreshes. New arrivals leave valid results visible while the search catches up. Edits and
removals invalidate affected results, and a scope change clears results from the old scope.
Each search still applies its current profile, account, network and type filters.

### Hub search

The account and network rail scopes which search results appear. A person result opens their full timeline within the active profile. A result for a specific message or conversation opens that message or conversation. A contact with no conversation or messaging option opens its profile.
A complete email address can find a local person by the exact address observed in synced mail or
saved contact data within the search scope, even when there is no one-to-one thread. Separate
people with the same address remain separate. This lookup uses the device's stored evidence.

Group chats also match their visible participants' names. Each term must match a member, so
`Alice Bob` can find a group with both people. Merged groups appear once and only use visible
source conversations. Self, hidden and blocked identities do not contribute participant matches.

For a typed **All** search in the Inbox or on an account or network rail, saved contacts that
match an indexed name appear as you type, using their saved names and pictures. The search adds
matching messages, chat titles and details as their lookups finish. Saved contacts stay first in
**Your contacts**. The selected profile and rail constrain these results from the first row.
The list shows that searching is still in progress until the ranked local response arrives. That
response incorporates people, Graph and other ranked matches, may reorder the initial rows and
shows each result once. Changing or closing the search discards pending results for the old
criteria. Network results keep their existing eligibility and search policy.


With **All**, the result list has small headings for the sections that have results.
**Your contacts** shows people linked to a local contact card or saved account contact.
Tapping a local person result opens their contact conversation directly, with the active profile
and network scope. An own-profile or Photos-only result opens its profile. A long press on an
eligible recipient enters [Group or Blast selection](#new-conversation). Use the row’s **More** menu
for actions such as **Open profile**, **Edit contact**, **Hide** and **Forget…** (see [Person actions](#person-actions)).
When selection is unavailable, long press opens those actions. Hidden and blocked people never
appear in the results. When a scoped chat is available, the same menu also offers that chat's inbox
actions. **Group chats** comes next and shows matching group conversations. **On this device**
keeps the remaining local people, chats, messages and content together by relevance.
**Network results** shows live network matches and account search status.
Content-specific searches keep their own layout.

- In the unfiltered Inbox, Hub search also finds Settings pages and named accounts. A search
  for **Accounts** opens the Accounts page. An account name, label, or network can open that
  account's settings directly. Account results follow the active profile and show their
  network. Settings results use the same destinations and keywords as Settings search,
  with one result per destination. Matching shortcuts appear above the content results.
- **People** are found by name, handle, email address or phone number, and, while Graph is on, by
  what Graph knows (see [graph.md](graph.md#connections)): the city, region or country they live
  in ("Bratislava", "Slovakia"), their employer ("Initech"), the title of a group chat they are in,
  and the name of a circle they belong to. This answers "Who do I know at…" questions in the main
  search.
- Imported Google Photos names are searchable as local people, including people with no chat or
  contact card. Search uses the identities already linked to the person and labels a match from
  Photos. People without a chat are eligible when the Photos account is in the active scope.
  A Photos-only result opens the person's profile and its gallery. An existing merged conversation
  follows the same opening rules as other person results.
- Each person result says **why it matched** under the name: "Lives in Bratislava", "Works at
  Initech", "In the group 'Climbing'", "In the circle 'Climbing'", a handle or email address that
  matched, or, for a name match, how the person is known ("In your LinkedIn connections"). It
  shows the glyphs of the networks the person can be reached on. A person result can list their
  channels, with **Open** for an existing chat and **Message** for a network with no conversation yet.
- With **All** and the Inbox selected, a merged contact has one person result. A name, handle or
  title from a member chat can match it. Tapping the result opens the person's full conversation
  across networks and accounts. An explicit profile or sidebar filter keeps its search scope and
  channel choices.
- With no channel or content type selected, a search by your own name or exactly **Me** or **You**
  shows one **Your profile** result, even under a custom profile. Names from the self person’s linked identities point to
  the same profile as the top bar. Tapping the result opens the profile directly.
- **Chats** are group and other threads whose title matches; a 1:1 chat whose person is already in
  the list is not listed again. Tapping one opens it.
- **Messages** show the sender, the conversation and the snippet with matching words in bold.
  The original punctuation and brackets stay visible. Tapping one opens
  its conversation. Other content shows as itself, with the existing bubble components:
  - **Photos and videos** are thumbnails. With no type chosen, the matching photos and videos sit together
    in one compact horizontal strip of thumbnails, at the place of the best of them in the list;
    with **Photos** or **Videos**, the chosen type fills a thumbnail grid. Tapping one opens the media viewer, which
    swipes through the search's photos and videos.
  - **Audio** rows have a play button, the length and the matching transcript snippet.
  - **Locations** are a small map with the pin, on the OpenStreetMap tiles location messages use,
    and the place's name.
  - **Files** show a file-type icon, the name and the size; tapping one opens it.
  - **Links** show the link preview card under the snippet.
  - Events and calls are rows with their snippet.
  - **Tracking items** (deliveries, flights, stays, car rentals, rides, bookings and trips) are their own
    result type: the status card's one line, such as "✈️ AC 856 YYZ→LHR · Fri 12 Dec · Landed"
    or "📦 Example Shop: Wool socks · Out for delivery", with the code that matched when it is not
    in that line. Tapping one opens its tracking chat, and a trip opens its trip chat. Under the
    rail's Tracking entry, search covers the tracking chats.
- **Network results** (people the networks return as the user types, see
  [directory.md](directory.md#live-search)) are ranked together across accounts as they arrive.
  Each shows its network's glyph and picture, with no **Message** button: tapping the result opens
  the person's conversation, with the composer on the exact network account, or their contact
  profile when nothing can be written (see [Opening a person](#opening-a-person)). A result can
  show its verified picture already saved on this device.
  A network still searching, one whose budget is spent (**Search <network> for "<query>"**) and
  one backing off each have a one-line note in this section.
- Results stay scoped to the active profile as described in
  [Search and filters](#search-and-filters); **All** searches across profiles.
- A typical query answers in under 100 ms on a device with about 15,000 items and 1,600 people.

#### Ranking

Every result gets one score. The weights are constants in one place in the core
(`api/searchrank.go`):

```
score = 100 × type × match × field × (1 + 0.6 × closeness + 0.5 × recency) × diversity
```

- **match**, how well the text matched, from best to worst:

  | Match | Weight |
  |---|---|
  | exact (the whole name or field is the query) | 1.00 |
  | prefix (the name starts with the query) | 0.85 |
  | word prefix (a word starts with each query word) | 0.70 |
  | typo (each query word of 4 or more letters within 1 edit, or 2 edits from 8 letters, of a word) | 0.45 |
  | substring (inside a word) | 0.30 |

  Messages match through the full-text index: a whole-word match counts 0.75, a word-prefix match
  0.65.
- **field**, where it matched: an exact tracking number, order number, booking code (PNR),
  confirmation or flight number 1.3 (spacing, dashes and case ignored), name or chat title 1.0
  (and a tracking item's store, item, airline, hotel, company or trip name), handle, email or
  phone 0.8 (and a tracking item's carrier, airports, airport cities and address), a Graph fact
  (city, employer, group, circle) 0.7, message text, file name or transcript 0.5. A query of at
  least 4 characters that starts a code matches it as a prefix, in the 0.8 field.
- **type**: person 1.0, chat and tracking item 0.95, file 0.65, message, media, audio, location,
  link and event 0.6, call 0.5. So an exact code ranks above everything else.
- **closeness**, for people, and for messages and chats through their conversation's person
  (0 to 1, capped):
  - how the person is known: someone the user chats with 0.5, a contact card 0.35, a directory
    friend or connection 0.15, another directory member 0.05, a search result 0; a group chat
    starts at 0.3;
  - how much they talk: up to 0.2, growing with the number of messages (full at 1,000);
  - how recently: up to 0.2, fading over about three months since the last activity;
  - Graph's Keep in touch: starred +0.15, a hand-set cadence +0.05;
  - a tracking item still under way (not delivered, done or archived, and not over by more than
    a day) 0.5, a past one 0.
- **recency**, for messages only: 1 for now, fading over about a month (`e^(−age in days ÷ 30)`).
  With type chips and no query, messages are listed by time alone, newest first, with no
  per-conversation limit.
- **diversity**: within one conversation, each further message counts 0.6 times the one before
  it, and at most 5 messages of one conversation are listed, so one long thread does not flood
  the list. A person found several ways is listed once, with their best reason.
- Ties go to the most recent, then the name. The list holds at most 60 results.
- **Live results** score half of what the same match would score locally (`0.5 × score`, with
  closeness from how the person is known on that network), and never more than **45**. These
  scores rank the mixed accounts within **Network results**.

### Search in other screens

New conversation shows its results in groups (see
[directory.md](directory.md#people-search)):

1. **Chats**: threads whose title or person matches.
2. **People**: persons, including people with no chat, each with their name, picture, the glyphs of
   the networks they can be reached on and how they are known ("In your LinkedIn connections").
   Tapping one lists their channels as in [New conversation](#new-conversation): **Open** an
   existing chat or **Message** on a network with no conversation yet.
3. **More on <network>**: live results from each logged-in network that can search, as they arrive,
   with a small spinner per pending network. Tapping one opens the person as in
   [Opening a person](#opening-a-person); there is no **Message** button. Each offers **Add to…**
   (which opens the Edit screen of a chosen person with the result checked). While a custom profile is active, only
   that profile's member accounts are asked; while Global is active, only the accounts no custom
   profile claims. **All** asks every account (see
   [Search and filters](#search-and-filters)). When the network's budget is spent the
   section shows **Search <network> for "<query>"**, and a network that is backing off says so in
   one line.
4. **Messages**: matching items.

## Settings

**Settings**, from the hub's overflow menu, is the one home for everything that is not a quick
action. It shows its sections with icons under a search field.

- On a phone, Settings is the search field and the list of groups. Tapping a group opens its page;
  a group that is a single screen (Accounts, Profiles, Graph, Logs) opens that screen directly.
- On a wide window (600 dp or wider, such as a tablet or the Mac app), the list is on the left and
  the selected group's page is beside it. A page reached from a row of that page (a
  profile, an account) opens on top.
- Back leaves a page, then Settings.

### Sections

The groups, in order, and what each page holds:

- **Accounts:** the [Accounts page](login-and-health.md#accounts-page) groups saved accounts by type and shows
  their status. Account and import rows open their respective views, where the available recovery
  actions live. **Global settings** opens the shared inbox sync and default history controls.
  A Messenger account's settings hold **Restore encrypted chat history**, a PIN dialog with the
  attempts Messenger reports left and the restore's progress (see
  [login-and-health.md](login-and-health.md#account-settings)).
  The assistant account's **mux assistant** row opens [Mux AI settings](mux-ai.md#settings).
  The **Mux** row directly below Global settings opens [Mux archives](data-exports.md#mux-archives)
  with **Import** and **Export** sections. It shows the white Mux mark on its teal tile in light
  and dark themes. LinkedIn, Facebook and Instagram import rows in **Imports** open the
  exact owning account’s importer. On Android the row and a matched export-email shortcut
  go straight to the embedded provider browser. The bottom bar shows the live step, an
  **Import** button for each verified ready export, and one persistent **Export** button.
  Each enabled button starts its exact action after account and provider evidence are checked.
  Wait states advance automatically. Provider sign-in, password and security prompts remain
  visible, with recovery controls when needed. Platforms without the embedded provider browser
  keep manual files and watched folders.
- **Mux AI:** a [configuration menu](mux-ai.md#settings) with separate pages for **Accounts and
  models**, **Approvals**, **Rules**, **Scheduled**, **Background AI**, and **Phone and Mac tools**.
  In wide Settings, the menu and its pages use the right pane.
- **MCP server:** availability, access grants, clients, authorization requests and the activity log.
- **Device Sync:** [paired-device history and account sync](sync.md), marked with a two-arrow sync icon.
  Pairing review, QR scanning, and removal confirmations open within the Device Sync page's
  viewport. Each combined pairing shows background processing ownership inline.
- **Import:** Google Photos Takeout setup and mux archive restore. See
  [Data exports](data-exports.md).
- **Notifications:** the [notification settings](#notification-settings) page: everything that
  decides what notifies, on one page.
- **Messaging:**
  - *Sending:* **Send later** (see [outbound.md](outbound.md#send-later)), **Broadcasts** (see
    [outbound.md](outbound.md#broadcasts)) and **Drafts**, which shows how many threads have a
    draft and, while there is one, opens the hub on the rail's Drafts entry (see [Drafts](#drafts)).
  - *Writing and reading:* **Suggested replies**, which opens the
    [Suggested replies](suggested-replies.md#settings--messaging--suggested-replies) page (system suggestions in
    notifications, learned suggestions with their options and the **Only show confident
    suggestions** slider, live examples, a field to try a message, the current suggestions, every
    tracked phrase, pinned replies, Rebuild and Clear), and **Voice and translation**, which opens
    the [Voice and translation](#voice-and-translation-settings) screen.
  - *Organising:* **Labels**, which opens the Labels screen (see [Labels](#labels)).
- **People & contacts:**
  - **Merge suggestions**, with how many there are, opens the [Merge suggestions](#merge-suggestions-page)
    page (see [people.md](people.md#suggestions)). This is the one place for merging and splitting
    people.
  - **Search everyone** opens the [People directory](#people-directory).
  - **My addresses** lists the user's own identities and the "Is this you?" candidates (see
    [people.md](people.md#marking-yourself)).
  - **Hidden and blocked**, with how many people, lists the people the user hid or blocked in mux
    (see [people.md](people.md#hiding-blocking-and-forgetting)). Each row shows the picture, the
    name, its networks and "Hidden" or "Blocked in mux" with the date, and **Unhide** or
    **Unblock**. Tapping a row opens the person's profile. "No hidden or blocked people" when empty.
  - Under **Contacts**, the [contact settings](#contact-settings): **Phone contacts**, the global
    **Search networks while typing** switch and each account's directory status. Each account's
    own contacts sync is in that account's settings.
  - **Graph history**, with one summary line such as "Building your graph history: WhatsApp done,
    Messenger 40%, Gmail 12%", opens the [Graph history](directory.md#history-pass) page: the
    **Build graph history** switch, **Pause** or **Resume**, and a row per account with its state
    and progress.
- **Profiles:** the profile list and editor (see [Profile editor](#profile-editor)). Each profile's
  notifications are in its editor; **Quiet hours** there is a shortcut to Notifications.
- **Graph:** the Graph settings screen (see [Graph settings](#graph-settings)).
- **Storage:** measured local usage and rebuildable cache controls (see [Storage settings](#storage-settings)).
- **Tracking:** Tracking's settings (see [tracking.md](tracking.md#what-the-user-sees)): **Track
  deliveries and flights**, the lookback, the services and their keys, and the scan state. The
  Tracking account's settings have a **Tracking settings** shortcut here.
- **Privacy & security:**
  - *Read receipts and typing:* **Incognito** opens settings for read receipts, typing indicators,
    the receipt bar and private story viewing.
  - The **Links** section (see [links.md](links.md#settings)): **Warn about suspicious links**, on
    by default; **Open links in**, the in-app browser by default or the browser app; **Check links
    with Google Safe Browsing**, off by default, with its key and privacy note; and **Unwrap
    tracking redirects when showing the link**, on by default; and **Fetch link previews**, off
    by default.
  - *Email:* **Remote images**, a note that remote email images are approved per sender, from the
    email itself (see [email.md](email.md#rendering)); **Product pictures from shop emails**, off
    by default, which lets order and parcel chats fetch their item pictures (see
    [shopping.md](shopping.md#chat-pictures)); and the **Sender logos** section (see
    [sender-logos.md](sender-logos.md#settings)): **Brand logos (BIMI)**, on by default; **Use
    website icons for email contacts**, on by default, with its risk note. The page explains that
    Gmail authentication is required for senders, that website icons also accept aligned DKIM and
    that a recipient on an authenticated domain can show one. Each domain is checked at most once a
    day.
  - *Screen sharing* (see [safety.md](safety.md#screen-sharing)): **Hide mux from screen
    sharing**, on by default, a setting of this device that is not in backups or the settings
    exchange. On Android 15 and later its note says mux is hidden from screen sharing, recording
    and casting while the user's own screenshots still work. On the Mac its note reads "On the Mac
    this also hides mux from your own screenshots", and **Help → Show mux in Screenshots for 1
    Minute** lifts the hiding for one minute (see [safety.md](safety.md#screen-sharing)). On Android 14 and earlier its note says nothing is
    hidden unless **Also block screenshots** is on. That second switch appears only there, below
    the first, off by default and enabled only while the first is on. Its note says that on this
    Android version blocking screenshots is the only way to hide mux from screen sharing and that
    screenshots of mux stop working. Changes apply at once, without a restart.
  - *Elsewhere:* shortcuts to **One-time codes** (in Notifications), and, while those accounts
    exist, **Bitchat nickname and identity** and **LocalSend name and visibility**, which open the
    Bitchat and LocalSend accounts' own settings.
- **Battery & background:** the [Settings → Battery & background](battery.md#settings--battery--background)
  page: the wake policy right now with its active effects, the Wake-ups slider, Longest interval
  and Night, every background feature with how often it runs, the in-memory wake history, and the
  background checks.
- **Appearance:** **Colour network icons**, a switch, on by default, between the colour network
  icons and the one-colour ones (see [Network branding](#network-branding)). The choice is kept
  across restarts. **Pins** opens [Pin settings](#pinning) for the pin layout, Inbox appearance,
  avatar size and shortcut order.
- **Developer:** local experimental switches, **Shake to send feedback** (Android, on by
  default) and its **Shake sensitivity** (Low, Normal or High; see [Feedback](login-and-health.md#feedback)), **Logs**, including the app and network
  logs and debug level, and **Performance & battery**, the health summary and recent issues (see
  [diagnostics.md](diagnostics.md#settings--developer--performance--battery)).
- **About:** the app's name and what it is, and its licences (see [About](#about)).

### Storage settings

On Android and Mac, **Search index** shows whether the local index is ready or being checked.
While a check runs, it shows the number of entries checked from the saved checkpoint. **Repair
search index** starts a background check that repairs missing entries and removes stale entries
from the index. At launch, the check waits for the initial chat network startup attempts to
finish. Repair requests made during startup stay queued. Saved messages stay available, and new
and edited messages are indexed during startup and repair.

Storage reports file counts and measured file lengths for app-private data and cache roots, using
a coloured segmented bar and labelled rows with the total. SQLite database, WAL and SHM files
are included; the MCP server's `mcp.db` counts with the main database. A physical file is counted once even when several records or hard links refer to it.
File lengths describe content on disk and may differ from filesystem allocation. The scan skips
symbolic links and excludes the shared gallery, external originals and remote archives. It runs in
the background, stops when the page closes, and can be refreshed. Show a warning when part of
the scan could not be measured.

Android Storage shows the installed app (APK, splits and separately installed native files),
reclaimable cache, retained and other private data, and on-device models below the usage bar.
File categories sort by descending measured size with a stable order for ties. The models row
links to Voice and translation settings. It includes the downloaded mux voices (see
[talk-mode.md](talk-mode.md#mux-voices)), whose size and **Delete** are in Talk settings.

Map tiles, link-preview text and images, recoverable email attachments, and closed diagnostic
logs share one persisted cache budget. Caching stays enabled. The slider runs from 1 GiB to 30 GiB and saves in 32 MiB
increments, with a 5 GiB default. Saved unified choices within the range carry forward, and
smaller choices rise to 1 GiB. If there is no unified choice and all three older per-cache
limits were finite, their previous combined limit carries forward within the new range. Files remain until the budget needs space. The cache evicts the least recently
used eligible file across all buckets, using the file's last write time when no recent use was
recorded in the app process. The same policy trims after a new closed log segment appears.

An email attachment is reclaimable after exact extraction from a verified retained MIME
message, or after an explicit successful fetch from its recorded IMAP mailbox, UID validity,
message UID and MIME part. A cached file remains usable offline until evicted. A preview only uses
local bytes. Opening an evicted IMAP part needs that original source. Older saved copies and
parts without proved recoverability stay in retained storage.

**Clear cache** asks for confirmation and clears the reclaimable files together. An attachment
in an active preview, viewer or save is cleared after the operation releases it. External
viewers and shares use a separate private, bounded staging area, reusing the same staged copy
until its handoff expires. Current diagnostic logging continues in the active file, which rolls
over at 4 MiB. Notification thumbnails can still be borrowed
by System UI and follow their existing expiry. Picked files, share and import staging, retained
media, databases, models, and other temporary files are measured without deletion controls.

Settings → Graph manages source switches and forgetting learned data, and links to Storage.
Graph's database files have a single size because
sources share SQLite pages. Source rows can show the number of stored Graph observations where
available, separate from source data that lives in the main database. Forgetting a source asks
for confirmation and may leave SQLite file lengths unchanged.

#### Portable backups

The [Mux account](data-exports.md#mux-archives) is the archive entry on Android and Mac.
Its one-off import verifies and previews the exact file and destination before adding selected
data to the current library. Its one-off export writes an encrypted archive and allows explicit
key reveal. The schedule controls share a folder. Scheduled export reports detected files,
retention and export verification. Legacy fresh-setup restore remains available during setup.

The decoded archive is a USTAR stream containing `manifest.json`, `storage.sqlite`, optional
`settings.json`, and verified files under `blobs/`. Plaintext documents prefix the stream with
`MOST-PORTABLE-PLAIN/1` followed by a newline. Encrypted documents wrap the stream in age.
The manifest names each file with its size and SHA-256 hash. The SQLite schema uses ordinary
typed tables. Its source record IDs and provider identifiers are scoped to the archive. Partial
selections retain reference values even if a referenced record belongs to an unselected section.
Documents support up to 1 GiB of decoded file contents. Version 3 carries recovery-only rows
and their verified files forward on later exports. Carried rows retain their original archive
namespace and remain available under the same category and network filters. The manifest reports
how many rows in each selection came from recovery. Fresh activation keeps carried rows dormant.
When activation changes a portable field, the original row stays in recovery and counts as
recovery-only. A carried reference can retain an archive-scoped identity lookup containing the
original network and native ID when the corresponding contact was selected. These lookups
follow the Contacts and network selections and are metadata rather than restored contact rows.

The older Google Photos restore shows the verified file count and size before confirmation.
It checks archives from SQLite schema 38 onward against their historical schema and migrates
the staged database offline. Backups from a newer app version require an update. Grant photo
access on the new phone to match its local gallery to the restored index. Original archive and
gallery files remain with their providers.

A folder must grant persistent read and write access and support creating and reopening documents.
Drive works only when its Android document provider supplies these capabilities. Verification
checks the provider's reopened bytes. It cannot establish when a provider finishes remote sync.
If the provider explicitly reports that a folder listing is still loading, the job makes a
bounded requery before writing. A loading timeout, permission denial, or unconfirmed listing
stops the attempt. If the same scheduled run can prove it created an empty document and never
attempted to write archive bytes to it, it removes that document and verifies its absence.
If that cleanup cannot be verified or any archive bytes were attempted, review tracking before
another write.
Before opening a write descriptor, the app compares the returned document ID with its tracked
files and the folder's complete prior listing. An unknown or reused target pauses the schedule.
A record is considered missing only when both the folder listing and an exact document query
agree. Turning the schedule off stops its use of the folder. Android grants belong to the app
and may also be in use by another feature. **Review backup tracking** can resume an
interrupted schedule or forget records for copies that are absent from a complete folder
listing and can no longer be verified. The user confirms this local change. Existing provider
files are kept, and forgotten files become ineligible for automatic cleanup.
After a new document verifies and is recorded locally, pruning considers only older records from
the same schedule. It checks the identity and bytes of each direct child before deleting it and always
keeps the latest verified backup. If access or verification fails, Storage reports the outcome
and manual export remains available.

### Rows and search

Every page uses the same kinds of row:

- a **section header** in the accent colour above each group of rows;
- a **switch row**: the title, at most one line under it, and a switch; tapping the row flips the
  switch unless the row has more options, which it then opens;
- a **value row**: the title and the current value on the right ("Allowed", "On", "3");
- a **navigation row**, with a chevron, that opens the page or screen its title names;
- a **shortcut row**, with an arrow out, for a setting whose home is elsewhere: its line under the
  title ends "Set in <where>" ("Set in Messaging › Suggested replies"), and it opens that place.

Each setting has one home. A row never opens something other than what its title says: a
navigation row's title is the title of the page it opens. Pages are described by a route table
(every page and row with its key, title and where it leads), which links from the rest of the app
and notifications use by key, so a link keeps working when a page moves. An unknown key opens
Settings.

The **search field** at the top of Settings finds any row by its title, its page or a keyword
("otp", "read receipts", "bimi", "unrestricted"). Each result shows the row's title and where it is
("Notifications › Quiet hours"); tapping it opens that page, or the screen the row opens. On a wide
window a result in Settings opens beside the list.

### Notification settings

Settings → **Notifications** holds every setting that decides what notifies:

- **Categories** starts with separate switches for **Chat**, **Email**, **Calendar**,
  **Shopping & deliveries**, **Flights**, **Rides** and **Stays**. All start on, including for
  existing installations. Turning a category off silences that category's phone notifications
  and Live Updates, including notices being held for a summary. The app still syncs and shows
  the items, badges and their details. Turning a category back on keeps its previous detailed
  settings and starts alerts for new activity. It does not replay held or missed alerts.
  - Chat includes chat messages, chat requests, calls and codes from chats. Email includes
    ordinary mail and codes from mail. A tracking update has its own category even when it
    came from mail or SMS. The original mail or chat remains in its own category.
  - Calendar includes event reminders and the Graph's birthday and in-town notices. Shopping
    and travel use the app's recorded tracking types. Stays covers lodging notices, when the
    tracking data provides one.
- **This phone:** **Android notification settings**, Allowed or Blocked, which opens Android's
  notification settings for `mux` (sound, vibration and the lock screen are per channel there);
  on Android 14 and later, **Full-screen calls**, Allowed or Off, which opens Android's full-screen
  permission; and, only while Android does not allow `mux` exact alarms, **Exact alarms**, Off
  ("Snoozes, send later, reminders and mux follow-ups may come late"), which opens Android's alarms permission
  (see [apps.md](apps.md#reminders-and-alarms-android)). All are read again on return.
- **This Mac:** **macOS notification settings** shows authorization and banner status. Request
  permission here when macOS has yet to decide, or open System Settings if permission is denied
  or banners are off. Mux reads the status again when its window regains focus.
- **Live updates** (Android; see [tracking.md](tracking.md#android-live-updates)): ongoing
  notifications for a delivery on its day, a flight around its departure and a scheduled ride.
  - **Live updates**, the master switch, on by default.
  - **Deliveries** (on), **Flights** (on) and **Rides** (off), switches, greyed out while the master
    switch is off. Rides' note says the ride app shows its own once the driver is on the way.
  - **Android**, the promotion status: **Allowed** ("Pinned at the top, with a status-bar chip"),
    **Blocked** ("Shown as ordinary ongoing notifications"), with **Open Android settings**, which
    opens Android's Live Updates switch for `mux` (`ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS`),
    or, before Android 16, **Not on this Android version** ("Shown as ordinary ongoing
    notifications"), with no button. Read again on return.
  - While Tracking is off, the section says "Needs Tracking to be on" and the switches are greyed
    out.
- **Quiet hours:** the daily window and its mode (Silent, Summarised or Muted), for every profile
  (see [Profile notifications](#profile-notifications)).
- **Profile notifications:** one row per profile, Global first, with its current state ("Notifications
  on", "Muted for now", "Mon–Fri 9:00–17:00, silent outside"); tapping it opens that profile's editor.
- **Account notifications:** one switch row per account that notifies, with its network: on, or
  muted (messages still arrive, silently; calls still ring unless the account's **Incoming calls**
  is off). Tapping the row opens the account's settings, where
  **Sound and importance…** is.
- **What else notifies:**
  - **Incoming calls**, a switch, on by default: ringing calls on every network that can ring alert
    full screen (see [chat-networks.md](chat-networks.md#incoming-calls-p1)). Each account's
    settings have their own **Incoming calls** switch.
  - **Requests**, a switch: new message requests, friend requests and invitations (see
    [requests.md](requests.md#notifications)); the same switch as the Requests view's.
  - **One-time codes** opens the [One-time codes](#one-time-codes) page.
  - **Birthdays** and **Someone in town**, switches, on by default, which need Graph to be on (see
    [graph.md](graph.md#notifications)).
  - **Event reminders** (while there is a phone calendar) and **Missed calls** (while call history
    is on), each with its value, are shortcuts to the calendar's and the call history's settings.
  - **GitHub team mentions**, one row per GitHub account, is a shortcut to that account's
    settings, where each organisation's **Mute team-only activity** is (see
    [github.md](github.md#team-activity)). Settings search finds it by "team", "mention",
    "organisation" and "github".
  - **Suggested replies in notifications**, On or Off, is a shortcut to Messaging › Suggested
    replies.

### About

The About page says what `mux` is and meets the AGPL's offer of source. It shows:

- **mux**, the one-line description, and the version. Android shows the version name, Android
  build number (versionCode) and the Git commit when available ("0.1.0 (build 1, 802c6d9)").
  The packaged Mac app shows the visible release version configured for its bundle. The updater
  uses its own internal bundle version.
- **Licence:** "mux is free software under the GNU AGPL-3.0". Tapping it shows the full licence text
  in the app.
- **Website** opens https://getmux.app in the browser.
- **Android downloads** opens https://github.com/muxmuxmux/mux/releases in the browser.
- **Source code on GitHub** opens https://github.com/muxmuxmux/mux/releases in the browser: every
  public release there carries the complete corresponding source as `mux-source.zip`.
- **Report an issue** opens the [feedback sheet](login-and-health.md#feedback), which emails a
  redacted report to `mux.feedback@smotana.com` once the user sends it. Every edition uses the same
  links.
- **Open-source licences:** opens the list of every third-party component bundled in the APK.

**Updates** (the sideloaded direct Android edition only; see
[Direct Android updates](apps.md#direct-android-updates)). The Play and F-Droid editions and the
desktop app show none of these rows:

- **Check for updates** checks the public release feed now and shows the result under it ("mux is
  up to date", "Checked 2 h ago", or the error).
- **Automatically check for updates**, on by default, a switch kept on this device. Off, mux checks
  only when the user taps Check for updates.
- **Install updates automatically** ("Without asking, when mux is idle and nothing is sending"), on
  by default, a switch kept on this device, shown on Android 12 and later. Off, a ready update waits
  on the card for the Install tap. See
  [automatic installs](apps.md#direct-android-updates).
- While an update is known, an **Update available: 1.2.0** card sits at the top of About and of the
  hub, with the release notes and one action: **Download**, **Download (uses mobile data)** on a
  metered network, or **Install** once the verified APK is ready. With automatic installs on, the
  ready card adds one line: "Installs by itself when mux is idle" and what it waits for. The first
  update after a browser install instead says "The first update needs your OK: tap Install, allow
  mux to install apps, then confirm. Later updates install by themselves." If Android asks to
  confirm anyway, the line reads "Android asked to confirm this update. Tap Install." A failed check shows the error on
  the card ("The download did not match the release; it was deleted") and never offers Install.
  **Not now** hides the card until the next version.
- A debuggable build shows only "Updates are off for development builds" in place of these rows,
  and no card.

The **Open-source licences** screen groups the components by kind: the Go modules compiled into the
core (the mautrix bridges, mautrix-go, gotd, whatsmeow, signalmeow and the rest), the Android and
Kotlin libraries, the native libraries (libsignal-ffi, whisper.cpp), and the data, models and
artwork (the speech and translation models, ML Kit, the GeoNames gazetteer, OpenStreetMap tiles and
the Simple Icons network marks with their trademark note). Each row shows the component's name,
version and licence; tapping it shows its link (opened in the browser) and its full licence text.
A search field filters the list by name or licence.

- The list is generated at build time, never maintained by hand: the Go modules from `go list` over
  the packages linked into `libmost.so` with each module's own licence files, the Android libraries
  from their Maven metadata (the AboutLibraries Gradle plugin), and the native, data and model
  entries from a short checked-in list beside `out/NOTICE`. `out/NOTICE` carries
  the same attributions in text.
- The list and the texts ship inside the APK as one compressed file, so both screens work offline.
  Only the GitHub links need the network.

### Where the old menu items went

| Old overflow menu item | New home |
|---|---|
| Search | Overflow menu |
| Incognito | Overflow menu, and Settings → Privacy & security |
| Archived | The channel rail's Archived filter |
| Send later list | Overflow menu, the channel rail's **Send later** and Settings → Messaging |
| People | Settings → People & contacts |
| Suggestions | Settings → People & contacts → **Merge suggestions** |
| Merge contacts | Settings → People & contacts → **Search everyone**: select people in the directory and tap **Merge**, or start from a person's Edit screen |
| Labels | Settings → Messaging → **Labels** |
| Broadcasts | Settings → Messaging, or **Blast** after selecting recipients in Search |
| Accounts | Settings → Accounts (also the channel rail's **+**) |
| Voice and translation | Settings → Messaging → **Voice and translation** |
| Logs | Settings → Developer → Logs |

The other entry points stay: the rail's **+** opens Accounts, the profile switcher opens Edit
profiles…, a hub row's long-press **Edit…** opens the Edit screen, and New conversation's **Browse
all people** opens the People directory.

## Graph settings

- **Map** opens from the rail's top section (see [graph.md](graph.md#in-the-channel-rail)); how
  its people, photos and live layers merge is in [graph.md](graph.md#layers);
  Graph's people facts are also found by hub search (see [Hub search](#hub-search)); everything
  else Graph shows is on the contact profile, the person view and the hub (see
  [graph.md](graph.md#on-the-profile)).
- **Graph** in Settings (its own section) opens the Graph settings screen:
  - the main switch with the state (On, Paused or Off) and a plain description of what Graph reads
    and that nothing leaves the device; turning it off asks **Keep Graph's data** or **Delete
    Graph's data**;
  - one row per registered source, grouped, with what it reads, "Contacts nothing" or the hosts it
    contacts, what it needs, its switch, and **Forget** (what was learned from it);
    **Find exact addresses on the map** (Location) is the one source that is off until the user
    agrees, and its row says that each contact's address text goes to the phone's geocoding
    service (Google, through Google Play services); the Map asks about it once (see
    [graph.md](graph.md#exact-addresses));
  - **Your city**, typed or from **Use my location** (see [graph.md](graph.md#in-town-and-trips));
  - the people hidden from Graph, each with **Show again**;
  - **Calendar feeds**: the ICS links the user added, each with its host and last fetch, **Add** and
    **Remove**;
  - **Birthday and in-town notifications**, with their state, a shortcut to
    [Notification settings](#notification-settings), where the two switches are (see
    [graph.md](graph.md#notifications));
  - **Delete Graph's data**, which asks for confirmation.
- While Graph is on, hub rows can be **lifted** by a moment and carry a story ring, the filter
  chips gain **Moments**, and the person view shows moments in its timeline and a story ring on its
  header picture (see [graph.md](graph.md#moments)).

## Merge suggestions page

Settings → People & contacts → **Merge suggestions** opens the **Merge suggestions** page.
The page can show the recent suggestions already read for that profile’s badge while it refreshes.
People and group cards load independently. Ordinary changes refresh the existing list in place,
including during a burst of changes from a merge. Unchanged cards keep their selections and the
list keeps its scroll anchor while that card is present. A background refresh or its failure keeps
the last successful result for that scope. The loading message is for the first read. A profile,
Incognito, or access change clears the previous cards and checks the new scope before showing
results. A person card includes only contacts whose identities and direct conversations are fully
available in the current profile. The merge checks the same scope before saving. When a contact
moves outside that scope, the page refreshes the card in the current profile.

- The top bar's **More** menu has **Force recalculate**, **Show dismissed**,
  **Suggestion settings**, and **How it works**. **Show dismissed** opens suggestion cards for
  recorded person and group pairs, most recent first. The cards offer **Merge**.
  A group merge still requires review and follows the active profile. Merged pairs leave the list. **Force recalculate** uses local data, shows
  progress during the refresh, and reloads
  both the person and group cards when complete. A failure is shown on the page and can be retried.
- **Suggestion settings** applies across profiles. It defaults to **Standard** people suggestions
  and includes **Possible** group matches. The user can choose **Stricter** people suggestions
  and hide **Possible** matches while keeping verified group matches. Saving refreshes the lists.
  **How it works** explains the evidence for people, verified groups, and possible group matches.
  In Standard mode a person card can show **Similar profile pictures** after comparing
  source identity photos saved on the device, including directory entries and the same network. Blank, generic-looking, and widely shared pictures
  are excluded. The user reviews the card and chooses whether to merge. Stricter mode uses exact
  full names of at least two words in the same order or matching saved GitHub handles.
  Recalculating and changing settings preserve prior merge, split, and dismiss decisions.
- The page shows the open merge suggestions as cards (see [people.md](people.md#suggestions-1)),
  one card per cluster of persons or groups that look alike, under a header that says how many
  ("3 suggested merges").
- At most 4 cards show at once, in their usual order (group cards first, then person cards by
  rank). Under them a line counts the rest ("6 more suggestions"); there is no show-all control.
  When the user merges or dismisses a card, the next one moves up, so up to 4 stay visible.
  This only limits what is shown: the suggestions themselves and the header's count are unchanged.
- **Merge** is on the left of each open suggestion card and **Dismiss** is on the right.
- **Merge** and **Dismiss** take the card away at once and the next one moves up while mux saves.
  If saving fails, the card returns to its place with a short error. If the selected contacts have
  already changed, mux refreshes the suggestions without restoring the stale card.
  A successful save keeps the acted suggestion removed while the fresh list is being read.
- While a merge is saving, a refreshed card omits the same selected people even if the card's
  membership changes. After a successful merge, those stale selections stay hidden until Mux
  receives a successful People read that started after the merge completed. Other candidates stay
  available.
- When a selected pair was dismissed or marked reviewed by an imported archive, **Merge** first
  names the selected contacts and asks the user to confirm linking them across profiles. Only the
  exact, fully visible contacts in the active profile can be confirmed. A contact pair the user
  previously split on this device stays separate in Suggestions. Its message points to **Merge
  with…** in the contact profile to manage those links deliberately.
- If every selected identity already belongs to one contact, mux refreshes the list and offers to
  open it when the whole contact is visible in the active profile. The contact can include other
  identities that were linked after the card appeared. This writes no new merge or Undo entry.
- Whenever the shown cards change (one leaves, arrives or moves), the cards' buttons ignore taps for
  half a second, so a tap meant for one card never lands on the card that moved under it.
- After a person card's **Merge** or **Dismiss**, a bar above the bottom of the page offers
  **Undo** for about 10 seconds, until the next merge or dismiss replaces it. **Undo** restores
  exactly what was there before: the separate people with their links and names, and the card in
  its place (see [people.md](people.md#suggestions-1)).
- Tapping a person candidate's row or picture opens their [contact profile](#contact-profile),
  never their chat.
- Name and handle suggestions use the usual known-person rules (see [people.md](people.md#suggestions)).
  Searching in Search everyone, or opening a search result, never makes a suggestion.
- Group suggestions use the active profile and show the title, network, and account of each
  conversation where needed to tell them apart. A **Same verified members** card includes distinct
  chats on the same network. Other group suggestions are marked as possible matches and show
  their evidence (see [people.md](people.md#group-merging)).
- Select the groups and choose **Review merge** to see the exact conversations before confirming.
  The merge changes how those conversations appear in mux. Each original chat stays on its
  network. Canceling review keeps the selection. Confirmation checks the suggestion again and
  dismisses pair suggestions between the groups being merged and the groups left unchecked.
- With no open suggestions, the page says "No suggested merges right now."
- The standalone Suggestions route still opens from links with the same cards and More menu.

## People directory

The **Search everyone** page (the People directory) lists everyone `mux` knows, across every
network, chat or no chat. It opens from Settings → People & contacts → **Search everyone** and
from New conversation's **Browse all people**. It shows no suggestion cards.

- A search field at the top searches like hub search, with live network results under **More on
  <network>**.
- Filter chips narrow the list by network, account, how people are known (Chats, Address book,
  Friends and connections, Workspace, Email, Search results) and **People you talk to** or
  **Everyone**.
- Each row shows the person's picture, name, the glyphs of the networks they can be reached on, and
  how they are known. A person with open suggestions shows a small badge.
- The list is sorted by tier (see [people.md](people.md#tiers-and-directory-identities)), then by
  recent activity, then by name.
- Tapping a row opens its contact or channel options. Long-pressing a row or tapping its avatar
  selects the person. Their avatar becomes a checkmark, and selected people stay above other
  results while searching or filtering. **Merge** merges the selected persons in one operation.
- At the top, one line per account with a directory says its state, for example "LinkedIn · 1,240
  people · updated 3 days ago"; tapping it opens the account's contact settings.
- **+ New contact** in the top bar opens the new phone contact form (see
  [contacts.md](contacts.md#saving-and-editing-phone-contacts)). Browse all people in New
  conversation opens this page.

### Contact settings

Each chat account's settings page has a **Contacts sync** section (see
[directory.md](directory.md#sync-modes) and
[login-and-health.md](login-and-health.md)):

- **Sync contacts:** Off, On demand or Weekly, the account's contacts-sync setting, shown when the
  network has a directory; Messenger and LinkedIn instead say that `mux` only searches them while
  the user types, with one additional check when opening an imported LinkedIn profile.
- Its status: how many people, the last full pass, the next step, today's requests and the last
  error.
- **Remove synced contacts** drops the account's directory and search provenance.
- LinkedIn and Messenger offer separate **LinkedIn Import** and **Messenger Import** entries under
  their network on Accounts. Each opens the file import, its status and **Forget**. The setup
  directions say which export to request. See [Data exports](data-exports.md). Under the status, a
  completed import shows how its records matched, such as "12 joined contacts · 3 suggestions ·
  40 unmatched" (see [Matching after an import](data-exports.md#matching-after-an-import)).

#### Provider export browser

On Android, opening a Facebook import or export shows the Mux-owned **Facebook exports** list.
Verified available exports have their own **Import** buttons. **New export** is a separate row
with **Export**, including when the list is empty, loading, or needs a retry. The list offers
**Sign in** when Facebook needs the linked account.

Import and Export each open a separate Mux wizard. The wizard shows a **Continue** action with
its purpose, then progress and any provider control the user needs to use. **Cancel** at the top
and the system back gesture return to the list at every step. The top menu also opens import
history, setup guidance and local diagnostics.

The Android in-app export browser for LinkedIn and Instagram keeps the provider page
between a slim top bar and the automation guide:

- **Top bar:** a back arrow at the left closes the browser, the title names the provider import,
  and a single ⋯ menu at the right holds **Import history**, **Show setup guide** and **Open in
  browser**. There is no separate Close or Options button. The system back gesture still steps
  back within the provider page first.
- **Automation guide:** the bottom bar is mux's guide for navigating the provider site. It sits on
  a distinct tinted surface with a sparkle automation icon at its left and short text, so it
  reads as mux helping rather than as part of the provider page. It shows the export list, the
  current instruction or progress, or the outcome.
- **Terminal outcomes:** when an import completes, fails or automation is stopped, the guide adds
  **Close** beside any recovery action such as **Retry** or **Back to exports**.

Settings → **People & contacts**, under **Contacts**, holds what concerns contacts across accounts:

- **Phone contacts:** whether the phone's address book is used, with the **Use phone contacts**
  opt-in while it is not (see [contacts.md](contacts.md#phone-contacts-on-android-p1)).
- The global **Search networks while typing** switch, on by default.
- **Email signatures:** "Read contact details from email signatures, on this device", on by
  default, with how many people it read signatures for, how many are linked and whether it is still
  reading older email (see [email.md](email.md#reading-signatures)).
- One status line per account's directory.
- **Graph history** (see [directory.md](directory.md#history-pass)): one line with the pass's
  progress. Its page has the **Build graph history** switch, on by default, and **Pause** or
  **Resume**. Each account with a history source has a row with its network and state: Running,
  waiting with the device's reason in plain words (for example "Waiting for Wi-Fi" or "Waiting
  until the phone is charging or not in use"), Paused, Done, Off or the last error. Progress is a
  percentage where the total is known, otherwise how many threads were read and the year reached,
  such as "120 threads read, back to 2019".
- **Photos with <name>** on the contact profile, and a person's inferred city with **Accept** and
  **Not right** (see [google-photos.md](google-photos.md#photos-with-a-person)); **Photos taken
  near <name>**, phone photos that may show them, each with **Accept** and **Not right** (see
  [google-photos.md](google-photos.md#may-be-in-this-photo)).
- **Google Photos**: a Google Photos export email's thread shows an export chip in the hub and an
  import bar pinned at the top of its conversation (see
  [google-photos.md](google-photos.md#in-the-emails-conversation)).
- **The Takeout browser** (see [google-photos.md](google-photos.md#the-takeout-browser)) uses the
  shared provider browser layout. The Google page sits above a compact footer with the current
  step, any needed sign-in or account confirmation action, and import progress. **Continue to
  Takeout** resumes the selected export or checks the account when a direct file arrived first.
  **More** offers external Takeout, file import and a copyable report with only local stage and
  error information. **Continue in background** closes the browser after hand-over. **Details** expands the part
  progress. The footer makes room for the keyboard.
- **Google Photos**: opens the Google Photos screen (see
  [google-photos.md](google-photos.md#settings)). Before Setup it shows only what Google Photos in
  mux does and a large **Set up**, which starts the Setup wizard (what this does, permissions, then
  the Takeout browser that signs in and creates the export; see
  [google-photos.md](google-photos.md#setup)). After Setup it is a simple status page: photos,
  people and places, the last import, the next export expected and any import in progress; the
  Google account ("Signed in until …" with **Sign out**, or "Needs sign-in" with **Sign in
  again**); **Name people**; **Forget Google Photos data** and the privacy note; and a collapsed
  **Advanced** section with Wi-Fi only, the watched folder, Import an export file…, Delete after
  reading and Match photos now.

## Sharing to mux

On Android, `mux` is a share target for anything another app shares: text, links, images,
videos, audio and other files, one item or several (`ACTION_SEND` and `ACTION_SEND_MULTIPLE`, any
type). Sharing never sends anything. It fills a composer, and the user reviews and taps **Send**.

- **Direct Share targets.** The system share sheet lists `mux` chats and people as direct targets.
  See [apps.md](apps.md#sharing-to-mux) for how they are chosen. Picking one skips the chooser: a
  chat target opens that exact chat, and a person target opens their person view on its default
  route (see [Reply channel](#person-view)), the same route that opening them from the hub picks.
  If the shared text cannot be saved to that chat's draft, the chooser opens with the error and
  everything that was shared.
- **The chooser.** Sharing to the `mux` app itself opens **Share to**. It shows what is being
  shared (the text, or the number and names of the files), a search field, the recent chats of
  the active profile, and the people and groups that match the search. Hidden people never appear.
  Blocked people are left out of the recent list.
  - Tapping a row selects it. A row that cannot take the shared files says why under its name
    ("This chat doesn't take files", or the network's own send reason). When only files are shared,
    such a row cannot be selected.
  - With one row selected, **Open** opens that chat or person view with the composer filled in:
    shared text is added to the composer (after any draft already there), and shared files appear
    in the same composer for review and **Send**. A file
    the route cannot take is not attached, and the composer says why.
  - With several rows selected, **Next** opens **Share to <n> chats**, a review in the style of a
    Blast. Each chosen chat is listed with its exact route: the network, the account and, for a
    person, the default route the person view would use. A person whose default route is an email
    address, or who has no route in the active profile, cannot be sent to from the review, and the
    row says to open them alone instead. The review has one text field filled with the shared text,
    and the list of shared files. **Send** sends a separate copy to each route: the text, then
    each file the route can take. Each row then shows **Sent** or **Failed** with the reason. A
    failed or uncertain row is never retried by itself; the row offers **Open chat**.
  - A newer share opens its own chooser with nothing carried over. While a review is sending, it
    cannot be closed, and a newer share waits until that review is closed.
  - When LocalSend is on, a **Send with LocalSend** row opens LocalSend's device picker
    ([localsend.md](localsend.md#sending)) for the same content.
- Shared files are copied into the app's cache as soon as the share arrives, because the sending
  app's permission to read them ends with the share. Copies older than a day are deleted.
- The shared content waits only for this share. Closing the chooser or backing out of the review
  discards it.
- The Mac has no Share menu extension yet.

## Connect

Connect trades contact details in person by QR code, like LinkedIn's connect: the screen shows one
of the user's codes and at the same time scans the other person's. It opens from the **Connect** button
in the hub's top bar, beside the "…" menu (one tap).

- **Layout.** The live preview of the back camera fills the whole screen, edge to edge behind the
  top bar, and scans continuously. The code card floats over it near the top, with a margin of
  about 24 dp on each side: a solid white card that keeps the code scannable whatever the camera
  shows. It has whose codes they are, the person's picture (their chosen photo when they have one,
  see [people.md](people.md#person-name-and-picture)) and name, one large QR code, and the network
  and the handle it encodes under it. The user's own codes show the self person's picture and name.
  Under the card the network chips, in the [network icon](#network-branding) style, pick which
  network's code the other person should scan. The chips fit as many as the available width
  allows, wrap naturally, and center each row. Each chip keeps its full tap target and translucent
  backdrop. The picked chip is solid white with dark text. Chips animate in unless system
  animations are off.
  The first chip is picked by default; the last picked one is remembered.
- **Camera.** Android asks for camera permission when the screen opens. Mac uses the system
  camera and asks when the user chooses **Allow camera to scan**. If access is denied, that
  button opens macOS Camera settings. Until it is granted the
  background is dark, the code card and chips show as usual, and under them a line says scanning
  needs the camera, with an **Allow camera to scan** button that asks again, or opens the app's
  settings when the system no longer asks. When the device has no camera, the line says so and
  there is no button. Frames are decoded on the device and never stored or sent (see
  [safety.md](safety.md#rules)).
- **Tap to share (NFC).** On an Android phone with NFC and host card emulation, the screen also
  offers the picked code over NFC while it shows the code. Another phone held back to back reads it
  as an ordinary NFC tag and opens it natively, with no `mux` needed there.
  - **What it sends.** One NDEF record with exactly what the QR code holds. A code with a scheme
    (`https:`, `tel:`, `mailto:`, `xmpp:`, `bitchat:`) is a URI record, so the other phone opens the
    link in the network's app or the browser, the dialer or a draft. A Google Chat address, which
    is not a link, is a text record. There is no second record and no Android Application Record,
    so the other phone is never sent to `mux` or a store page. A card without a code (Google Chat
    before its address is known) sends nothing.
  - **How.** `mux` answers as an NFC Forum Type 4 Tag: its card emulation service answers only the
    NDEF Tag Application (AID `D2760000850101`), its capability container and its read-only NDEF
    file. The service is switched on, and made the preferred service, only while the screen is open
    in the foreground. It is switched off when the user leaves the screen, the app goes to the
    background or the screen turns off. Picking another chip changes what the next tap reads. It
    never registers as a payment service, so Google Wallet and other payment cards keep working,
    and outside this screen no reader can select it. Android runs card emulation only while the
    screen is on and the phone is unlocked.
  - **Reading.** While the camera scans (Connect, not share mode), an NDEF
    tag or another phone that the phone touches is read like a scanned QR code: its URI or text
    record, or a vCard record, opens the same result sheet. Reading uses the system's foreground tag
    dispatch, not reader mode, because reader mode turns card emulation off and the phone would
    stop offering its own code. So between two phones both on this screen, whichever phone's NFC
    controller polls first reads the other, and often both do **[unverified]**. Share mode sends
    the contact's code but does not read, as it does not scan. In share mode a tag the phone
    touches is ignored, and the system does not open it over the screen either.
  - **Indicator.** Under the chips, a small line with an NFC mark says "Tap phones to share". When
    NFC is turned off it says "NFC is off" instead, with a **Turn on NFC** button that opens the
    system's NFC settings, and it follows NFC being turned on or off. A device without NFC or
    without host card emulation, and the desktop app, show nothing and offer nothing over NFC.
  - A live check needs two phones. Whether recent iPhones read the tag in the background is
    **[unverified]**.
- **The user's codes** come from their logged-in accounts and own identities (see
  [people.md](people.md#connect-codes)). Only networks with a usable identifier show a chip:
  - WhatsApp: `https://wa.me/<number>`, the account's number without the `+`;
  - Telegram: `https://t.me/<username>`, or `https://t.me/+<number>` without a username;
  - Signal: the account's username link, `https://signal.me/#eu/…`, the code Signal itself shows
    under Profile → QR code or link, read from the account record the device already synced; or
    `https://signal.me/#p/<number>` (E.164) when the account has no username;
  - Messenger: `https://www.messenger.com/t/<id>`, the account's numeric ID, or
    `https://www.messenger.com/t/<username>` without one. Messenger claims `messenger.com/t/` as an
    app link on both systems: on iPhone through the association file Apple's CDN serves for
    `www.messenger.com`, and on Android through its `assetlinks.json` for `com.facebook.orca`.
    `m.me` is not used: Apple's CDN has no association file for `m.me` (it fails to fetch it, so
    an iPhone opens `m.me` in Safari, which offers the App Store instead of the installed app), and
    Meta documents `m.me` only for Pages. A `facebook.com/profile.php` link opens the Facebook
    profile instead of a chat;
  - LinkedIn: `https://www.linkedin.com/in/<slug>?fromQR=1`, the form LinkedIn's own QR code holds,
    with the account's public profile slug. The connector knows only the member ID, which no
    profile link accepts, so the core reads the slug once with the account's own session (one
    request to LinkedIn's own profile endpoint, kept for hours). Without a slug there is no
    LinkedIn code;
  - Instagram: `https://www.instagram.com/<username>`; X: `https://x.com/<username>`, or
    `https://x.com/intent/user?user_id=<id>` without a username;
  - Discord: `https://discord.com/users/<id>`;
  - Reddit: `https://www.reddit.com/user/<username>`;
  - GitHub: `https://github.com/<login>`;
  - XMPP: `xmpp:<bare JID>` (RFC 5122), which XMPP apps open as a chat; a group's anonymous occupant
    has no code. Bonjour chat has none: its names are local to the Wi-Fi;
  - Matrix: `https://matrix.to/#/<Matrix ID>`, the account's full Matrix ID
    (`@name:example.org`), the link Matrix clients share and open as the user (see
    [matrix.md](matrix.md#connect));
  - Google Chat: the account's Google email, the address the connector learned at login, as the
    bare address (not `mailto:`, which is the email chip's code), with "Start a chat with me in
    Google Chat" under it. Google documents no link that opens a chat with a person by email: its
    help page starts a chat with **New chat** and a typed name or email
    ([support.google.com/chat/answer/7652736](https://support.google.com/chat/answer/7652736)),
    finding a DM by email needs the Chat API with an OAuth client (`spaces.findDirectMessage`,
    [developers.google.com](https://developers.google.com/workspace/chat/api/reference/rest/v1/spaces/findDirectMessage)),
    and a DM's web address names its space, which exists only once the chat does
    (`chat.google.com/dm/<id>`, **[unverified]**). So the code is the address itself: `mux`'s
    scanner reads it as an email and offers **Message on Google Chat**, and a phone camera shows the
    text. Until the connector has learned the address the chip still shows, and the card says
    "Your Google Chat address shows here once Google Chat has connected" instead of a code;
  - email: `mailto:<address>`, one chip per address;
  - phone: `tel:<number>`;
  - Bitchat: Bitchat's own verification code, `bitchat://verify?…`, signed by the device's Bitchat
    key, so a Bitchat app can verify the peer (see [bitchat.md](bitchat.md)). It shows only while
    Bitchat has an identity.
  There is no all-in-one code: each code shares one way to reach the person, the one the user picks.
  Slack has no profile link that works outside a workspace, so it has no code. Google Messages is
  reached by phone number, so its code is the phone chip. IRC nicks belong to one server and are
  not reserved, and LINE's add-friend link needs the LINE ID the connector doesn't know, so none of
  them has a code. LocalSend, KDE Connect and Quick Share find devices on the Wi-Fi and have no address to
  share. Which networks have a code is listed in [networks.md](networks.md).
- **Captions.** A code that only works when the other person can do something about it has one
  line under the handle on the card: "Works if they can find you by phone number" (a Telegram phone
  link), "Works if your number is findable on Signal" (a Signal phone link), "Scan with Bitchat
  to verify" (a phone camera can't use it) and "Start a chat with me in Google Chat" (an address,
  not a link). A contact's codes say "their" instead of "your", and "Start a chat with them in
  Google Chat".
  Profile links carry no caption.
- **Share and Copy.** Under the code the card has **Share** and **Copy link** (**Copy number**,
  **Copy address** or **Copy code** for a phone, email or Google Chat address, or Bitchat code). A
  card without a code (Google Chat before its address is known) has neither button.
  - **Share** opens the system share sheet with a picture and a text. The picture is the code
    1024 px wide on white with a margin, and under it the person's name and the network and handle,
    so it makes sense on its own. The text is a short line with the link, which the receiver can
    tap without scanning: "Add me on WhatsApp: https://wa.me/…", "My email: …", "Start a chat with
    me in Google Chat: alice@example.com", or for Bitchat, whose code is not a link, "Verify me on
    Bitchat: bitchat://verify?…". The cache keeps one `mux-qr-<network>.png` per network. Each share
    overwrites that network's file. Other networks' pictures expire after a day.
  - On a contact's codes the button names whose code it is, "Share Nadja's WhatsApp", and the
    text reads "Nadja on WhatsApp: …".
  - **Copy link** puts the link, or the bare number or address, on the clipboard as a normal clip.
- **Which apps open the codes.** What each code does when scanned, from the networks' documentation;
  none of it has been tried on a phone yet, and no network documents what its in-app scanner does
  with a plain link. A network's code is an `https` link on a host whose app-link files (the
  association file Apple's CDN serves, and `assetlinks.json`) claim that path for the network's
  app, so a phone with the app opens it there, and one without opens the web page. Codes never use
  an app's own scheme, which does nothing on a phone without the app. As of 2026-12-03 every code
  host is claimed this way: `wa.me`, `t.me`, `signal.me`, `www.messenger.com/t/`,
  `www.instagram.com`, `x.com`, `www.linkedin.com/in/`, `discord.com/users/`,
  `www.reddit.com/user/`, `github.com` and `matrix.to` (fragment links, by Element). Bitchat's code
  is the exception: it has no web link.

  | Code | Phone camera or Lens | The app's own scanner | Opens | Limits | Verified |
  |---|---|---|---|---|---|
  | WhatsApp `wa.me/<number>` | opens WhatsApp | not documented for plain `wa.me` links | a chat | the number must be on WhatsApp | link: docs; scanner: unverified |
  | Telegram `t.me/<username>` | opens Telegram | Telegram's own username codes are this link | a chat | a public username | docs |
  | Telegram `t.me/+<number>` | opens Telegram | not documented | a chat | only when the user's privacy settings let others find them by number | docs; setting name: unverified |
  | Signal username link `signal.me/#eu/…` | opens Signal | Signal's own code | a chat | stops working when the user resets their link | docs |
  | Signal `signal.me/#p/<number>` | opens Signal | not documented | a chat | "Who can find me by my number" must allow it | setting: docs; link form: unverified |
  | Messenger `messenger.com/t/<id or username>` | opens Messenger (the app claims `/t/*` on iPhone and Android) | not documented | a chat | none | app-link files: Apple's CDN and `assetlinks.json`, checked 2026-12-03; on a phone: unverified |
  | LinkedIn `linkedin.com/in/<slug>?fromQR=1` | opens LinkedIn | LinkedIn's own code holds this URL | the profile, with Connect | a public profile slug | the code's URL: decoded from LinkedIn's own code; slug: docs |
  | Instagram `instagram.com/<username>` | opens Instagram | not documented for plain links | the profile | a private account shows little | unverified |
  | X `x.com/<username>`, `x.com/intent/user?user_id=` | opens X | X has no scanner | the profile | none | intent link: docs |
  | Discord `discord.com/users/<id>` | opens Discord | the scanner is for signing in | the profile | Profile Privacy can hide details from non-friends | privacy: docs; link: unverified |
  | GitHub, Reddit profile links | opens the browser or app | none | the profile | none | unverified |
  | Matrix `matrix.to/#/<Matrix ID>` | opens a Matrix client that claims matrix.to links, else matrix.to's page listing clients | not documented | the user | none | unverified |
  | `tel:`, `mailto:` | offers to call or write | none | the dialer or a draft | never dials or sends by itself | unverified |
  | Google Chat address (bare email) | shows the text, may offer to write an email | Google Chat has no scanner | nothing by itself; `mux`'s scanner offers Message on Google Chat | the other person types it into **New chat** | no link: docs; camera: unverified |
- **Sharing a contact.** **Share** on a contact profile opens the same screen in share mode: its
  title is the person's name, and the chips and codes are built the same way from that person's
  identities (phones, emails, usernames and network IDs), with the same card, wrapping chips and
  Share and Copy buttons.
  Share mode does not scan, so its background is dark instead of the camera: the screen is held out
  for someone else to scan a friend's details, and a scan there would leave it unclear whose details
  it belongs to.
- **Scanning.** Any QR code is read, also while the user's own code is shown. A code that doesn't
  open a person (see Opening the person below) opens a **result sheet**: a modal bottom sheet over
  the screen. It is never part of the screen's layout, so the camera preview, the code card and
  the chips keep their size and place while it is open, and nothing moves. Swiping the sheet down
  or tapping outside it closes it. The camera keeps scanning underneath: a different code replaces
  the sheet's, while the code it shows is ignored, also for 5 seconds after it closes. The codes
  read:
  - `wa.me/<number>` and `api.whatsapp.com/send?phone=`: WhatsApp, the number;
  - `t.me/<username>`, `t.me/+<number>`, `tg://resolve?domain=` and `tg://resolve?phone=`:
    Telegram;
  - `signal.me/#p/<number>` and `signal.me/#eu/…` usernames: Signal;
  - `linkedin.com/in/<id>`: LinkedIn; `instagram.com/<username>`: Instagram;
    `x.com/<username>`, `twitter.com/<username>` and `x.com/intent/user?user_id=`: X;
    `discord.com/users/<id>`: Discord, and
    `discord.gg/<code>` or `discord.com/invite/<code>`: a Discord invite;
    `facebook.com/profile.php?id=`, `facebook.com/<username>`, `m.me/<username or id>` and
    `messenger.com/t/<username or id>`: Messenger; `github.com/<login>`: GitHub;
    `reddit.com/user/<name>` and `reddit.com/u/<name>`: Reddit; `matrix.to/#/@<user>:<server>` and the Matrix URI
    `matrix:u/<user>:<server>`: a Matrix user, and `matrix.to/#/#<alias>`, `matrix.to/#/!<room>`,
    `matrix:r/…` or `matrix:roomid/…`: a Matrix room invite; `xmpp:<address>`: an XMPP address;
  - `mailto:`, `tel:`, `sms:` and `smsto:`: an email address or a phone number;
  - vCard (2.1, 3.0, 4.0) and MECARD: a contact with a name, phones, emails and URLs;
  - `bitchat://verify?…`: a Bitchat peer, with its fingerprint; the core checks the signature and
    the sheet says whether it is valid;
  - any other `http` or `https` URL: a link; anything else: plain text.
  `mux` has no code format of its own: its codes are the networks' links above. An NFC tag or
  phone read on this screen is handled the same way (see Tap to share above).
- **Opening the person.** A recognised code that matches exactly one person opens that person's
  profile right away, instead of the sheet. Back returns to Connect, which scans again; the code
  whose person opened last shows its sheet when scanned again, so it does not reopen the profile
  while it is still in front of the camera. A Bitchat code always shows its sheet, which says
  whether it verifies. A code matches a person by the phone, email, network ID or
  username of one of their identities, a Bitchat fingerprint, or the code's canonical key: a live
  identity's own handle or ID, or the same profile link or IM address on one of the user's contact
  cards (see [people.md](people.md#connect-codes) and
  [Identifier matching](people.md#identifier-matching)). A LinkedIn link whose slug is on a
  contact's card opens that contact. The match is looked up on the device only. A code that
  matches several people opens the sheet, which lists them.
- **The result sheet** shows the network glyph, the name or handle, and the existing people it matches,
  each opening their profile. Its actions:
  - **Add to contact…** saves the code as a card on the device, linked to a person the user picks
    from a search, or as a new contact when they pick none (see [people.md](people.md#connect-codes));
  - **Message on <network>** starts the 1:1 on that network (see
    [New conversation](#new-conversation)), only when the user taps it, and opens the chat. For a
    phone number (a `tel:` or `sms:` code, or a contact card) it is offered on each logged-in
    network that starts chats by phone: WhatsApp, Signal, Telegram and Messages. The tap looks the
    number up on that network; when it has no account there the sheet says so ("Not on Signal").
    Signal's lookup is one contact discovery request (see
    [directory.md](directory.md#signal-contact-discovery)). For an email address (a `mailto:` code,
    a bare address, a Google Chat code or a contact card's email) it is offered on each logged-in
    network whose connector starts a 1:1 from an email (the core's `start_by_email` capability):
    Google Chat. Google Chat has no lookup that only checks an address, so the tap asks Google
    to open the DM with that address, and when Google refuses the sheet says it couldn't start the
    chat. A profile link
    that names only a username the network can't look up (a LinkedIn or Instagram profile) offers
    no **Message on**;
  - **Open profile**, when the code matches no one and names someone its network can identify. A
    network ID the code carries (a Discord user ID, a Messenger or X numeric ID, a LinkedIn member
    ID) is recorded on the device as that network's identity, "Looked up by you", with no request.
    A phone number (`wa.me`, `t.me/+`, `signal.me/#p/`) or username (`t.me/<username>`, X) is
    looked up once on a logged-in account through the network's identifier lookup, as in
    [New conversation](#new-conversation), under the directory's lookup budget, gap and backoff
    (see [directory.md](directory.md#rate-limits)). The profile then opens; its **Merge with…**
    joins it to an existing contact, and the sheet's **Add to contact…** stays available after Back.
    When the lookup finds no one the sheet says so ("Not on Telegram"), and when the network is
    limiting lookups it says to try again later. A code the network can't look up (a LinkedIn
    slug, an Instagram, GitHub or Reddit username, a Matrix or XMPP address), or one whose network
    has no logged-in account, has no **Open profile**;
  - **Open link** opens the URL through the app's link handling (see [links.md](links.md)), so a
    suspicious link shows the warning sheet first;
  - **Close**, like a swipe down or a tap outside, closes the sheet.
- Nothing is sent and no chat is started on a scan; the only network calls are a tapped **Message
  on <network>** and a tapped **Open profile**'s lookup.

