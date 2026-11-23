# Calendar and meetings

Calendar events and Zoom meetings become items that deduplicate into activities (see
[dedup.md](dedup.md)). The phone's calendar is P1, pulled forward at the user's request. The Google
Calendar API source and Zoom are P2; [plan/zoom.md](plan/zoom.md) holds the Zoom plan.

## Phone calendar on Android (P1)

The `androidcalendar` source reads the phone's own calendar provider (`CalendarContract`: calendars,
event instances, attendees and reminders). It covers every account the phone syncs (Google,
Exchange, Samsung and local calendars) with no sign-in and no cloud setup.

- **Access.** `most` reads the calendar only once `READ_CALENDAR` is granted. The permission is
  asked for only after the user taps **Use phone calendar** (on the Upcoming screen or the Accounts
  screen), or was already granted for the attachment event picker. When access is turned off, the
  calendar accounts say "Calendar access off" and nothing is read.
- **Accounts.** Each phone account that has calendars `most` reads is one `most` account of kind
  `calendar` and network `androidcalendar`, named after the phone account (`me@gmail.com`,
  "My calendar"). Its health line says "Synced N events". Profiles take calendar accounts as
  members like any other account (see [views.md](views.md#profiles)), so a work Google account's
  events can belong to Work.
- **Which calendars.** By default `most` reads every visible calendar the user owns or can edit.
  Read-only calendars the user subscribed to (holidays, a colleague's shared calendar, birthdays)
  are off by default. **Calendars…** on the Upcoming screen lists every calendar of every account
  with a switch, and a change syncs at once.
- **Window.** Each sync reads every event instance from 30 days ago to 14 days ahead. Instances in
  that window that are no longer on the phone are removed; older instances stay as history. A
  calendar switched off, or an account removed from the phone, loses all its events.
- **When it syncs.** At start, when the calendar provider reports a change (after a 5-second settle),
  and every 30 minutes while the service runs. A read identical to the last one is not sent to the
  core again.

### Events in threads

- Each event **series** is one conversation of kind `event`: a single event, or a recurring event
  with all its instances. Each instance in the window is one `event` item whose `ts` is its start.
- An event's attendees are linked to its items as `email` identities (role `attendee`, the organizer
  as `host`), so they group with the same people's email, chats and contact cards. The user's own
  address (the calendar's owner) is left out.
- The thread follows [views.md](views.md#threads): an event with exactly one other attendee joins
  that person's thread; more than one makes a group thread named after the event; none makes a
  standalone thread ("Dentist").
- The hub sorts an event conversation by the start of its latest instance that has already started.
  A series whose instances are all in the future is not a hub row yet; it shows in the Agenda and on
  the Upcoming screen, and inside the person's or group's thread.
- Events never count as unread and never notify as messages.
- Each item stores the instance's title, start, end, all-day flag, time zone, location, description
  (up to 2,000 characters), organizer, attendees with their RSVP, the user's own RSVP, the
  calendar's name and colour, the reminder minutes, whether it is cancelled, its iCalendar UID, and
  its meeting link.

### Meeting links and Join

- `most` finds a meeting link in the event's location and description: Zoom (`zoom.us/j/…`,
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
card shows the other sources of its activity as chips ("Invite · Gmail"); tapping one opens that
conversation.

### Event card

An event item shows as an event card in the person view, a group or merged group, All activity and
the channel view:

- the title (struck through when cancelled), when it is ("Tomorrow 14:00–15:00", "All day"), and
  where;
- the calendar's colour as a small mark, with the calendar's name;
- the attendees, up to three names and "+N", and the user's own RSVP (Going, Maybe, Declined, or
  "Not answered");
- **Join** when it has a meeting link, the source chips of its activity, and **Open in calendar**,
  which opens the event in the phone's calendar app.

### Agenda and Upcoming

- The hub shows a pinned **Agenda** strip at the top while any event is in progress or starts in
  the next 24 hours: up to three rows of time and title, each with **Join** when it has a link, and
  "+N more" which opens Upcoming. Tapping a row opens the event's thread.
- The **Upcoming** screen (in the hub's overflow menu) lists events from now to 14 days ahead,
  grouped by day ("Today", "Tomorrow", "Thursday 27 Nov"), each row with its time, title, calendar
  colour, place and **Join**. Tapping a row opens the event's thread.
- Both follow the active profile, like the hub.
- Upcoming offers **Use phone calendar** while access is not granted, and in its menu
  **Calendars…** and **Event reminders**.

### Event reminders

- **Event reminders** is off by default, because the phone's calendar app already reminds. When it
  is on, `most` posts a reminder at each of the event's alert times ("Team sync in 10 min"), with
  **Join** when the event has a link; tapping the notification opens the event's thread.
- Reminders use the core's timer and the platform's exact alarm, like chat reminders (see
  [views.md](views.md#reminders-and-snooze)). A reminder missed while the phone was off fires on the
  next start if the event has not ended; nothing fires twice.
- Cancelled events and events the user declined do not remind.

## Phone calendar on macOS (P2)

The Mac app reads the macOS Calendar store through EventKit as the `maccalendar` network, the same
way and with the same behaviour as the Android source. This gives the Mac every account the Mac's
Calendar app syncs, without Google sign-in.

## Google Calendar API (P2)

The `gcal` source is deferred. The phone's calendar provider already holds every Google account the
phone syncs, without a new OAuth scope, a change to the user's consent screen, or polling over the
network. `gcal` is worth building only for a Google account that is on neither the phone nor the Mac,
or for RSVP from `most`. When it is built:

- `most` supports several Google Calendar accounts.
- The `gcal` source reuses the Gmail Google Cloud project and the same Google account's grant.
- It uses the `calendar.readonly` scope, and later `calendar.events` for RSVP. Both are sensitive,
  not restricted, scopes. The user adds them to their own consent screen; `most` shows the steps.
- It syncs with `events.list` plus a `syncToken`, polling every few minutes. It does not use
  `events.watch`, which needs a public HTTPS webhook.
- It expands recurring events within the window from 30 days ago to 90 days ahead.
- Its events are stored exactly like the phone calendar's: one `event` conversation per series.

## Zoom (P2)

`most` supports several Zoom accounts. [plan/zoom.md](plan/zoom.md) holds the plan and its open
questions.

- Each Zoom account authorizes through its own unpublished General (user-managed) OAuth app, because
  Zoom only lets an unpublished app be authorized inside the developer's own account. For an account
  the user owns or administers, a Server-to-Server OAuth app works instead.
- `most` is not published to the Zoom Marketplace.
- The `zoom` source polls `GET /users/me/meetings?type=upcoming` every few minutes, plus meeting
  details for occurrences and `join_url`.
- Past meetings and participant lists may need a paid Zoom plan **[unverified]**.
- Meetings deduplicate against calendar events on the meeting id plus the occurrence start.
