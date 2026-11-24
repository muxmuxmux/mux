# Deduplication

The `dedup` component clusters items from different sources that are the same real-world thing into
one **activity**. The UI shows one row per activity, which expands to show its sources.

## Match keys

Each item yields zero or more match keys, stored in `activity_key(activity_id, type, value)`:

| Key | Extracted from |
|---|---|
| `ical_uid` + recurrence instance start | the Google Calendar `iCalUID`; the `UID` in `.ics` attachments of invitation, update and cancellation emails |
| `zoom_id` + occurrence start, rounded to 1 minute | the Zoom API `id` and `occurrences[].start_time`; calendar `conferenceData.conferenceId` or `entryPoints[].uri`; Zoom notification emails |
| `meet_code` | Google Meet `conferenceData` |

When a calendar event carries no structured Zoom data, `dedup` finds the Zoom meeting id in its
location and description with the patterns `zoom.us/(j|w|s)/(\d{9,11})` and `zoommtg://…confno=(\d+)`.

## Rules

- A `zoom_id` key always includes the occurrence start time. Personal Meeting IDs and recurring
  meetings reuse one id for many meetings, so matching on the id alone would merge unrelated
  meetings.
- When an item arrives, `dedup` computes its keys. A key that matches an existing activity attaches
  the item to that activity.
- When one item's keys match two different activities, the two activities merge into one.
- The canonical display of an activity prefers the calendar event, because it has attendees and
  RSVP, enriched with the Zoom join URL and host.
- Invitation and update emails show as "source: email" chips on the activity, never as separate hub
  rows.
- A cancelled event or a deleted Zoom meeting marks the activity cancelled. The activity stays in
  history.

## Example

A "Coffee with Nadja" Google Calendar event that has a Zoom link, the matching Zoom meeting, and the
Gmail invitation email form one activity. It appears once in the hub and once in Nadja's timeline,
with a Join button.

## Priority

The phone calendar source is P1 (see [calendar-meetings.md](calendar-meetings.md#deduplication));
the Google Calendar API and Zoom sources are P2. The Gmail source extracts `ical_uid`, `zoom_id` and
`meet_code` keys from `text/calendar` parts, so an invitation joins its calendar event.

- The event card shows the other items of its activity as source chips (see
  [calendar-meetings.md](calendar-meetings.md#event-card)). Hiding the invitation email's own hub row
  once its event exists is not built yet.
