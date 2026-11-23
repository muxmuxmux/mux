# Calendar and meetings (P2)

Calendar events and Zoom meetings become items that deduplicate into activities (see
[dedup.md](dedup.md)). Both sources are P2.

## Google Calendar

`most` supports several Google Calendar accounts.

- The `gcal` source reuses the Gmail Google Cloud project and the same Google account's grant.
- It uses the `calendar.readonly` scope, and later `calendar.events` for RSVP. Both are sensitive,
  not restricted, scopes.
- It syncs with `events.list` plus a `syncToken`, polling every few minutes. It does not use
  `events.watch`, which needs a public HTTPS webhook.
- It expands recurring events within the window from 30 days ago to 90 days ahead.
- Each subscribed calendar is a conversation, and each event is an item.
- Events appear in their attendees' person timelines and, when upcoming, in the hub's Agenda strip.

## Zoom

`most` supports several Zoom accounts.

- Each Zoom account authorizes through its own unpublished General (user-managed) OAuth app, because
  Zoom only lets an unpublished app be authorized inside the developer's own account. For an account
  the user owns or administers, a Server-to-Server OAuth app works instead.
- `most` is not published to the Zoom Marketplace.
- The `zoom` source polls `GET /users/me/meetings?type=upcoming` every few minutes, plus meeting
  details for occurrences and `join_url`.
- Past meetings and participant lists may need a paid Zoom plan **[unverified]**.
- Meetings deduplicate against calendar events on the meeting id plus the occurrence start.
