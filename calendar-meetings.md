# Calendar and meetings

**Calendar** in the sidebar opens a calendar in the main app area. The same event can appear in
the conversation with its attendees and enter the inbox shortly before it starts.

Calendar providers can mark an attendee as a room or other resource. These entries stay in
the event details and do not create people or Graph co-attendee links.

Calendar events and Zoom meetings become items that deduplicate into activities (see
[dedup.md](dedup.md)). The phone's calendar is P1, pulled forward at the user's request. The Google
Calendar API source and Zoom are P2; [plan/zoom.md](plan/zoom.md) holds the Zoom plan, which is on hold.

## Phone calendar on Android (P1)

The `androidcalendar` source reads the phone's own calendar provider (`CalendarContract`: calendars,
event instances, attendees and reminders). It covers every account the phone syncs (Google,
Exchange, Samsung and local calendars) with no sign-in and no cloud setup.

- **Access.** `mux` reads the calendar only once `READ_CALENDAR` is granted. The permission is
  asked for after the user taps **Use phone calendar** in setup under **Accounts → Calendar → + Add**
  or in Graph's [Add more sources](graph.md#add-more-sources), or restores access for an existing Calendar account. It may already be granted for the
  attachment event picker. An approved [Mux AI](mux-ai.md) request to create a calendar on this
  phone asks for any missing calendar read and edit permissions in Android before attempting the
  write. The request must still be pending in the active profile before the prompt and before the
  write. If Android denies access, Mux reports whether calendar read or edit access is missing.
  When access is turned off, the calendar accounts say "Calendar access off" and nothing is read.
- **Accounts.** Each phone account that has calendars `mux` reads is one `mux` account of kind
  `calendar` and network `androidcalendar`, named after the phone account (`me@gmail.com`,
  "My calendar"). Its health line says "Synced N events". Profiles take calendar accounts as
  members like any other account (see [views.md](views.md#profiles)), so a work Google account's
  events can belong to Work.
- **Which calendars.** By default `mux` reads every visible calendar the user owns or can edit.
  Read-only calendars the user subscribed to (holidays, a colleague's shared calendar, birthdays)
  are off by default. A calendar account's settings (Accounts, then the account) list its calendars,
  each with a **Show** switch; a change syncs at once.
- **Window.** Each sync reads every event instance from 30 days ago to 14 days ahead. Instances in
  that window that are no longer on the phone are removed; older instances stay as history.
  The graph history pass also reads older instances, back 3 years, but keeps only who attended
  together, never the events themselves (see [directory.md](directory.md#history-pass)). A
  calendar switched off, or an account removed from the phone, loses all its events.
- **Working locations.** When Android supplies the exact working-location extended property,
  the inbox sync, Calendar views and event picker omit the matching entry. A recurring exception
  also inherits a marker from its original event. Titles, times and locations do not classify
  entries, so an ordinary appointment named Home still appears. Previously imported entries in
  the sync window clear after the next successful sync. Older history stays outside this cleanup.
- **When it syncs.** At start, when the calendar provider reports a change (after a 5-second settle),
  and every 30 minutes while the service runs. A read identical to the last one is not sent to the
  core again.

### Calendar view

- The **Calendar** heading row has a **⋯** menu for **Schedule**, **Day**, **3 days**, **Week**
  and **Month**, plus **Choose date** and calendar management. Choose a date to jump to it. Tap the year in the month picker to jump to that month in a different year. Choose a
  day to apply the jump. The month picker marks dates with events. A floating bar at the bottom centre groups
  **Previous**, **Today** and **Next**. The arrows move by the current view's period.
  Calendar opens in the last view used on this device, across profiles and app restarts.
  Schedule is the default.
- Schedule groups event times and locations by date. The timed grids keep all-day and spanning
  events above the timed columns, show overlapping appointments side by side, and mark the current
  time. Pinch the timed grid in Day, 3 days and Week to change the height of the hours without
  changing the width of the days. The time under the pinch stays under the fingers as the grid
  scales. The timed grid also offers Zoom in and Zoom out as accessibility actions.
  A short timed event gives its title room at the current text size. Events whose visible
  blocks would collide use separate columns. The grid anchors each block at its start, and event
  details show the actual start and end. Month shows event colours, spanning events and overflow.
- Event text in the calendar grids is never ellipsized. A timed block wraps its title onto as many
  lines as fit in the block, then shows the time below it when room remains, and cuts off text at
  the block's bottom and right edges. A short block shows as much of its first line as fits. The
  one-line strips in the all-day row and Month cells keep a single line and cut it off at the right
  edge.
- The Calendar view reads the phone provider and visible calendar subscriptions for the dates on
  screen, including recurring instances. It can browse dates outside the separate inbox
  synchronization window. Search uses the
  app's search surface and matches event titles, locations, and descriptions across the selected
  calendars, grouping results by date. Calendar search covers one year on either side of today.
  It includes upcoming events before they would surface in the inbox.
- Calendar includes **Delivery estimates** from Tracking in every view and in search. An estimate
  with a date and no window appears above the timed grid on that date. A provider-supplied start
  and end appear in the timed grid, using the displayed time zone. The package marker distinguishes
  estimates from events. It is a small icon inline at the start of the title's first line, in
  grid blocks, all-day and Month bars, Schedule and the estimate's page, and wraps with the title.
  It never takes its own row or a column that narrows the title. They show without access to a phone calendar.
- Open an estimate for its current shipment status, expected date or window, tracking numbers
  when known, and a link to the source message when available in the profile. Back keeps the current
  Calendar date and scroll. Estimates have no guest, alert, edit or move actions. Reading and
  opening them make no calendar writes, send no invitations and schedule no notifications.
- Only source evidence visible in the current profile contributes to an estimate. Calendar uses
  Tracking's existing orders and parcels. An order can supply its own estimate until linked
  parcels are available in that profile. It never adds a second row for the same order once
  those parcels are known. An updated window replaces the old one. Delivered, canceled, archived
  and expired estimates leave Calendar. Tracking retains their history.
- **Calendars** lists the calendars under their provider accounts with a colour and visibility
  control. Visibility and the default calendar for new events belong to the selected profile.
  Global starts with calendars from accounts unclaimed by another profile. A custom profile uses
  the accounts included in it. All uses every phone calendar account. The phone calendar account's
  Show setting supplies the initial visibility, and Calendar can override it in the current
  profile without changing the inbox. A saved default is used while it remains visible and writable.
  Otherwise the first eligible writable calendar is offered.
- In **Calendars**, **Add calendar → From link** adds a read-only iCalendar subscription using
  an HTTPS or webcal link. A subscription can appear in Calendar without phone calendar permission.
  It has a visibility switch in the active profile, a display name and colour, and status based on
  the most recent refresh. The row shows the feed host. It offers **Refresh** and **Remove** with
  confirmation. Subscription events can be opened in Calendar and searched. Event creation,
  editing, moves and RSVP use eligible phone-calendar sources.
- Select an event from Calendar or its standalone Inbox row to open the same event details page.
  The page opens in the detail pane when the layout has one. Back returns to the source with
  its current Calendar date and scroll or chat position. The page leads with the title and
  occurrence date and time, then shows recurrence, location, people, alerts, description and
  calendar when available. For all-day alerts with a time of day, show the number of calendar
  days before the event and the local alert time. **Join** opens a meeting link. **Edit** is
  available when the phone calendar account and event permit it and keeps the original calendar.
- Chat and contact timelines show a compact card with the same title, occurrence time and
  calendar marker. It opens the full event details page. Birthday, anniversary and travel events
  with a known occasion can show bundled Mux artwork on the event page.
- People shows contact cards for the organizer and guests, with their avatar or initials, role and
  response. A card opens the contact profile when the event address uniquely matches an existing
  contact visible in the current profile. The match works even if there is no chat, and is checked
  again when the card is tapped. **Back** returns to the same event occurrence. Unmatched and
  ambiguous addresses keep the event's original label and can be copied. Resources do not open
  contact profiles. Names alone never link an event attendee to a contact.
- Opening the event resolves the participant addresses against the local contact graph and
  prioritizes missing pictures for already-known identities through each eligible connected account's
  existing avatar lookup. Lookup follows directory settings and pacing and remains local in
  Incognito. On Android, an unresolved guest of a saved occurrence opened from the timeline can
  also use the exact address in Phone contacts where Contacts access is already granted. Mux reads
  one unambiguous local card and its thumbnail. The occurrence and guest must still be visible
  in the active profile when Mux stores the result. A new device card uses its normal source
  identity and preserves existing address-book cards. Guests without an eligible match keep their
  event label or initials. People updates refresh the open event's cards and picture.
- Event pictures combine up to four distinct people, including the organizer and guests. An event's
  own picture or calendar icon is used when there are no people to show. A location can open the
  device's Maps app on tap. Joining an online meeting is a separate action.
- Android's **Edit event** offers the scopes the phone provider can apply. **This event**
  preserves the original recurrence link. **Entire series** changes details, guests or alerts
  and keeps the schedule. **This and future events** changes details and alerts on supported
  device-local daily or weekly series, keeping the earlier occurrences and the remaining
  schedule. The provider splits at the selected occurrence in one transaction. An edit from
  the first occurrence can update the existing series. Mux offers this scope only for simple
  rules with no guests, exceptions or extra dates and a verified split point. Weekly rules may
  name the start weekday and a valid week start. A later occurrence of a COUNT-limited series
  is supported only in a fixed-offset zone, including UTC all-day events.
  **Open in calendar** hands off unsupported scopes and schedule changes to the phone calendar.
- **Delete event** in Android event details lists the provider's supported scopes and requires
  confirmation before any write. **This event** removes a standalone event or cancels just the
  selected recurrence occurrence. A recurring occurrence uses this action only when the
  provider supplies a synced series link. **Entire series** removes the recurring event where mux can
  verify the scope, including existing exceptions the provider can remove with the series.
  The confirmation names the scope and warns when the provider may notify guests. Mux verifies
  the active profile, exact calendar, write permission and current provider revision before
  applying the delete. A rejected write leaves the details open. Mac and link subscriptions
  are read-only in mux.
- Long-press an editable event and drag it in **Day**, **3 days** or **Week** to preview a move
  to a visible day and time. Timed starts snap to 15-minute slots. The all-day row and **Month**
  offer date moves for the events they display, keeping timed events at the same displayed clock
  time. A multi-day bar moves by the number of days dragged from its grabbed segment. Timed moves
  preserve elapsed duration and keep the event's time zones. All-day moves preserve the number of
  calendar dates. Times skipped by a daylight-saving change are unavailable. Tap, scroll and pinch
  still work, and **Edit** remains available from event details, including in Schedule.
- Dropping onto a changed, valid target shows the original and proposed times or dates and asks
  for **Cancel** or **Move**. Cancel or dismiss discards the proposal. The original stays in place
  until the provider saves the move. A recurring move applies only to **This event** when the
  phone provider verifies that scope. The confirmation warns when the provider may notify guests.
  Move rechecks the event, calendar and edit scope before saving once through the same native
  editor write path. A stale or failed move is reported without applying the proposed position
  locally. The event stays in its existing calendar and profile.
- Tap or click an empty timed slot in **Day**, **3 days** or **Week** to start a draft when
  a writable calendar is visible. The outlined block starts on a 15-minute slot and initially
  reserves one hour, or the time left in the day. Drag the block to move it or drag its lower edge
  to change its end, with a minimum of 15 minutes. The grid uses the displayed time zone and
  skips selections with unavailable or invalid local times. Events remain tappable and movable.
  The all-day row still shows all-day and spanning events.
- The draft preview at the bottom shows the selected date and time. Tap it or swipe it up to
  open the full event editor with that time. The preview has explicit open and dismiss controls.
  Selecting a time, adjusting it, expanding it, or dismissing it makes no calendar write.
  **Save** in the editor creates the event. **New event** also opens the editor by keyboard
  or accessibility action.
- The floating **New event** plus opens a full event page when a writable calendar is visible.
  **Edit** opens the same page with the event's current details. Back from the people picker or
  a field editor returns to the event draft. Back from an event page with unsaved changes asks
  before discarding the draft. A new event uses
  the selected date and the profile's default writable calendar. The calendar picker groups the
  profile's visible writable calendars by account and uses the same colours as **Calendars**. The editor
  can change the calendar for a new event, title, start and end, all-day state, location, description
  and alerts.
- **Add people** searches existing people and groups in the active profile. Select several and
  add them together. A group contributes its available members to the same guest list as people
  chosen individually. Members outside the active profile appear as a count. Each exact destination
  appears once.
- A new event shows each guest's destination. **Change destination** offers eligible attendee
  emails and verified one-to-one chats from the active profile, labeled with their network and
  sending account. The default prefers a saved eligible email when the organizer calendar
  supports attendees, then another eligible email, then an eligible chat. Choosing a chat sends a
  chat notice only and adds no provider attendee for that guest. An unavailable chosen destination
  stays unresolved until the user changes or removes it. A guest without a usable destination can
  be given an exact email or removed. Existing event edits retain their email-only guest flow.
- Save asks for Android calendar write permission if needed, then writes through the phone calendar
  provider. The editor explains that the calendar service may notify guests when the event is saved.
  Delivery depends on the provider and its sync. Edits keep existing guest responses, organizer,
  recurrence, times and alerts unless the form changes the applicable field. If the event changes
  elsewhere, permission is lost or the provider rejects the write, the editor shows an error and
  keeps the draft.
- **Save and invite** reviews the exact guests and destinations before saving. Email guests are
  attendees on the organizer's calendar. The calendar service handles invitations and responses.
  A direct chat receives an event title and time after the exact provider event is positively
  saved and read back, including events outside the regular sync window. The reviewed destinations
  stay fixed. A review can be used for 15 minutes by the clock, counting time the device slept;
  after that, a new review is needed. An unconfirmed save or send pauses delivery. A confirmed failure can be reviewed
  and retried one recipient at a time. A chat notice whose pre-send check keeps failing for a
  local reason shows **Waiting** with a short reason, then **Needs attention** with **Retry** and
  **Cancel**, as for a [Blast](outbound.md#sending-status-and-retry). Nothing was sent for it.
- Google Tasks has its own API and authorization, separate from Google Calendar and the Android
  calendar provider. The **Google Tasks** entry hands off to Google Tasks to access existing task
  lists. mux leaves those tasks intact. Listing them in mux requires explicit API authorization
  with the Tasks scope.

### Calendars by link

Add a read-only iCalendar subscription under **Calendars** from an HTTPS or webcal link. A
webcal link uses HTTPS. The full link stays in device secret storage. Calendar shows its origin
and last refresh status. The active profile controls visibility in Calendar, and the subscription
supports renaming, color, refresh and removal. While mux is running, subscriptions refresh about
hourly. While the wake policy holds polls for the phone's next wake for the user (see
[battery.md](battery.md#polls)), a due refresh waits for that wake. A valid refresh replaces the saved event snapshot, including retractions. A failed refresh
keeps the last successful snapshot. Subscribed events appear in Calendar, search and the inbox
through the normal event projection. Recurrences are saved from one year back to two years ahead.
The source supports IANA time zones, all-day dates, daily through yearly rules, individual
overrides, and date additions and exclusions. Rules support COUNT or UNTIL, INTERVAL, WKST,
BYDAY, BYMONTH, BYMONTHDAY, yearly BYYEARDAY, and BYSETPOS. Sub-day rules, BYWEEKNO, and
rules exceeding the feed's expansion limit keep the last good snapshot, as do unsupported time zones
and content lines over 64 KiB after unfolding. An occurrence whose local time a daylight-saving
change skips still takes place: it uses the offset from before the change, so a 02:30 event is
shown at 03:30 that day. A local time that happens twice means the first one. Subscription events are read-only, with no invitation or RSVP action.

New iCalendar files generated by mux, including scheduling replies, identify mux in the
product metadata and preserve their existing UID rules.

### Replying to meeting invitations

An incoming meeting request in an email shows its time, location, organizer and the invited account
above the email body. It offers **Accept**, **Maybe** and **Decline** when the receiving account
matches the invitation’s attendee and can send a verified reply. A confirmation shows the account
the reply comes from and the organizer who will receive it. Reading, syncing and opening an invite
leave the response unchanged.

Gmail and Outlook send an iCalendar scheduling reply from the connected account over its existing
mail connection. The reply uses the organizer declared in the invitation and contains the exact
attendee, meeting UID, sequence and occurrence when applicable. A reply applies to the series
unless the request names a particular occurrence. All-day dates keep their calendar dates.
Receive-only accounts and invitations whose source, attendee, time zone or recurrence cannot be
verified show read-only details and explain where to respond.

Calendar shows the reply state for a synced event when its owner, organizer, UID and occurrence
identify the corresponding invitation. Calendar delegates provider-specific actions to the calendar
app when the event cannot be bound to one invitation. If there is no matching phone calendar event,
the email card still shows the response. The mail reply does not add an event to the phone calendar.
mux sends one iCalendar reply to the organizer using the mailing account.

Only the current request revision can be answered. Updated requests and cancellations supersede
earlier copies even when email arrives out of order or a newer email is removed. A cancellation
removes the reply actions.
mux shows the current successful response, a confirmed submission failure, or unknown delivery.
A confirmed failure can be retried after confirmation. An unknown delivery cannot be retried
automatically. When the sent mailbox supplies the same message ID, mux reconciles it as sent.

### Events in threads

- Each event **series** is one conversation of kind `event`: a single event, or a recurring event
  with all its instances. Each instance in the window is one `event` item whose `ts` is its start.
- An event's attendees are linked to its items as `email` identities (role `attendee`, the organizer
  as `host`). They resolve to persons through their email keys, contact cards and the people graph,
  so an attendee address lands on the same merged person as that person's other email addresses,
  chats and Slack. The user's own addresses (the calendar's owner, and every identity of the user's
  own person) are left out.
- The thread is decided by the **exact set of other attendees**, as persons:
  - exactly one other person: that person's thread, the same merged thread as their chats and
    emails (the common case: a 1:1 with Dave appears in Dave's thread, between his emails and Slack
    messages);
  - exactly the other members of an existing group (a merged group's members together): that
    group's thread. A single group an event joins becomes the anchor of its own thread, so the
    group's timeline holds the chat and the event;
  - anything else (no other attendee, or a set no group has): a standalone row titled after the
    event ("Dentist", "Offsite planning").
- Tapping the row opens that thread: the person view, the group, or for a standalone event its
  channel view.
- Profiles apply as to any conversation: an event follows its calendar account's profile, so a
  person's thread in one profile does not show events of a calendar account that is in another.

### Surfacing

- A timed event instance **surfaces** (enters the Inbox and messaging timelines) at its first
  scheduled alert, or at its start if it has no alerts. Each later alert and the start make the same
  occurrence fresh activity again. An alert at the start coincides with that single update.
- The Inbox and messaging timelines order an occurrence by its latest alert or start that has
  already happened. A message received after that moment moves ahead of the occurrence, until its
  next scheduled update. The occurrence still has one history item, and its card and Inbox
  preview retain its actual calendar start. Calendar continues to show the full schedule.
- An all-day occurrence surfaces once, at the beginning of its first day in the calendar source's
  local time zone. Its configured reminders still deliver according to the calendar's settings.
  Reminder delivery settings also apply independently to timed events.
- After an absence, the Inbox and timeline use the latest reached scheduled time, including for
  backfilled events. The shared timer wakes at the next scheduled activity time.
- Events never count as unread and never notify as messages.
- Each item stores the instance's title, start, end, all-day flag, time zone, location, description
  (up to 2,000 characters), organizer, attendees with their RSVP, the user's own RSVP, the
  calendar's name and colour, the reminder minutes, whether it is cancelled, its iCalendar UID, and
  its meeting link.

### Meeting links and Join

- `mux` finds a meeting link in the event's location and description: Zoom (`zoom.us/j/…`,
  `zoom.us/w/…`, `zoommtg://…`), Google Meet (`meet.google.com/abc-defg-hij`) and Microsoft Teams
  (`teams.microsoft.com/l/meetup-join/…`, `teams.live.com/meet/…`). The first one found is the
  event's join link.
- An event card with a join link has a **Join** button labelled with the service ("Join Zoom").
  Join opens the link; Android hands it to the Zoom, Meet or Teams app when installed, otherwise to
  the browser.

### Deduplication

Each event item is attached to an activity (see [dedup.md](dedup.md)) with these keys:

- `ical_uid`: the event's iCalendar UID (the provider's `UID_2445`), plus the instance's start for
  an instance of a recurring series. The first instance of a series also carries the bare UID, so
  the series' invitation email joins it. Whether Google's sync adapter fills `UID_2445` is
  **[unverified]**; the meeting keys below still match when it does not.
- `zoom_id` plus the instance start, for every Zoom meeting id in the location and description.
- `meet_code`, for a Meet link of an event that does not repeat (a recurring event reuses its code).

So the invitation email in Gmail, the calendar event and the meeting are one activity. The event
page shows related sources visible in the active profile as chips ("Invite · Gmail"); tapping
one opens that conversation. Calendar and the Inbox resolve related sources against the same
saved event occurrence.

### Event card

The person view, group or merged group, All activity, and channel view show compact event cards.
A card shows the title (struck through when cancelled), the date and time or **All day**, the
calendar name and colour, and **Join** when a current meeting has a link. The small picture on
event cards, Schedule rows, and event details uses a locally stored image explicitly attached to
the event when available. Otherwise it uses the first cached contact photo that can be matched
by an exact organizer or attendee address in the active profile. Organizer matches come first.
Ambiguous addresses and room resources are skipped. Mux never identifies a person from an event
title or fetches a picture for an event.

When there is no local picture, a themed icon distinguishes birthdays, anniversaries, holidays,
and travel. EventKit's birthday calendar identifies birthdays directly. Title-based styles use
explicit phrases, and holiday title matches require an all-day event. Other events show the
calendar icon. Existing birthday, anniversary, and travel banners remain on event details.

Tap the card to open the shared event page, including participants, location, alerts, related
activity and any matching invitation response. Access to the original occurrence in the active
profile determines edit permissions and recurrence options from either entry point.

### Event reminders

- **Event reminders** are on by default for new and existing installs with no saved choice.
  A saved global choice takes precedence over the default. In a calendar account's settings,
  the **Remind** switch for each shown calendar overrides the global **Event reminders** switch.
  The global setting shows how many shown calendars have reminders off. **Turn on for all**
  enables global reminders and returns those calendars’ saved Off overrides to the global setting.
- On Android, `mux` posts at each of the event's alert times, with **Join** when the event has a
  meeting link. Tapping the notification opens the event's conversation. A later alert for the same
  occurrence and owning profile updates the visible reminder quietly. If the reminder was dismissed,
  the next scheduled alert can sound again.
- Future timed events show the scheduled start and Android's live countdown in layouts that support
  it. The scheduled start stays visible in other layouts. At zero the event has reached its scheduled
  start. A reminder first posted after the start shows the actual start time without a countdown.
  All-day events show their scheduled date. macOS does not post these native calendar-event reminders.
- On Android, the notification's large icon uses the calendar event avatar with the owning
  profile's access. An available local picture takes precedence over the themed event icon.
  An unavailable or slow picture uses the themed icon on the first and only post. The small
  system attribution icon stays the same. Artwork never requires a network request.
- Reminders use the core's timer and Android's exact alarm, like chat reminders (see
  [views.md](views.md#reminders-and-snooze)). A reminder missed while the phone was off fires on the
  next start if the event has not ended. A due reminder remains in the core until the Android
  notification service handles it, including when the app starts from an alarm. Retries use the same
  notification ID.
- Cancelled events and events the user declined do not remind. The Calendar master
  notification switch starts on and takes precedence over the detailed calendar reminder settings.
  Event alerts honor the owning profile's notification schedule and quiet hours. Silent delivery
  shows a silent system notification. Alerts suppressed by quiet hours are skipped.

## Calendar on macOS

**Mac Calendar** in Accounts reads calendars already available in the Mac's Calendar app through
EventKit, using the `maccalendar` network and requiring no separate provider sign-in. The user
grants Calendar access on the Mac. EventKit requires Full Access to read events. Mux uses that
grant to read calendars and events. The dedicated Calendar views read visible native calendars
in the active profile by their EventKit identifiers, including identifiers that contain letters.
These calendars are read-only in Mux, and their visibility follows the workspace's Calendar
settings for the active profile.

Each sync reads a complete window from 30 days before to 90 days after the sync time. Owned or
editable calendars can be included by default. Read-only, subscribed, birthday and explicitly
delegated calendars stay available to opt into. Explicit calendar choices take precedence. A
cancelled or failed read leaves the previous snapshot in place.

Calendar snapshots carry individual occurrences and keep exceptions with their recurring series
when EventKit supplies the series identifier. They preserve local all-day dates, time zones,
event and participant statuses, and Apple Calendar alerts that can be expressed as whole minutes
before the event. Participant identities use email addresses supplied by the provider.

The graph history pass reads Mac Calendar in 90-day pages back three years while the history and
device conditions allow it (see [directory.md](directory.md#history-pass)). It uses the calendar
selection already in effect and retains co-attendee counts. A page with an interrupted read or a
permission change is retried at the same window.

## Google Calendar API (deferred)

The `gcal` source is deferred indefinitely: Gmail has no Google OAuth grant to reuse, so it would
need the user's own Google Cloud project and OAuth client, which is not worth its setup. The phone's calendar provider already holds every Google account the
phone syncs, without a new OAuth scope, a change to the user's consent screen, or polling over the
network. `gcal` is worth building only for a Google account that is on neither the phone nor the Mac,
or for RSVP from `mux`. When it is built:

- `mux` supports several Google Calendar accounts.
- The `gcal` source needs its own Google Cloud project and OAuth client.
- It uses the `calendar.readonly` scope, and later `calendar.events` for RSVP. Both are sensitive,
  not restricted, scopes. The user adds them to their own consent screen; `mux` shows the steps.
- It syncs with `events.list` plus a `syncToken`, polling every few minutes. It does not use
  `events.watch`, which needs a public HTTPS webhook.
- It expands recurring events within the window from 30 days ago to 90 days ahead.
- Its events are stored exactly like the phone calendar's: one `event` conversation per series.

## Zoom (P2)

`mux` supports several Zoom accounts. [plan/zoom.md](plan/zoom.md) holds the plan and its open
questions.

- Each Zoom account authorizes through its own unpublished General (user-managed) OAuth app, because
  Zoom only lets an unpublished app be authorized inside the developer's own account. For an account
  the user owns or administers, a Server-to-Server OAuth app works instead.
- `mux` is not published to the Zoom Marketplace.
- The `zoom` source polls `GET /users/me/meetings?type=upcoming` every few minutes, plus meeting
  details for occurrences and `join_url`.
- Past meetings and participant lists may need a paid Zoom plan **[unverified]**.
- Meetings deduplicate against calendar events on the meeting id plus the occurrence start.
