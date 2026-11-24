# Zoom integration plan (P2, on hold)

**On hold:** Matus is thinking about it. Nothing here is being built.

What Zoom in `most` can be with no `most` server, which Zoom API options it needs, and a
recommended scope. This is a plan, not a requirement; [calendar-meetings.md](../calendar-meetings.md)
holds the behaviour that is built.

## What already works, with no Zoom setup

- **Meeting links are detected** in mail, chat and calendar. The phone calendar source finds
  `zoom.us/j/…`, `zoom.us/w/…`, `zoom.us/my/…` and `zoommtg://` links in an event's location and
  description; the Gmail source finds Zoom ids in `text/calendar` invitations (`dedup` keys
  `zoom_id` + occurrence start).
- **Join** on event cards and event reminders opens the link,
  which Android hands to the Zoom app.
- **One activity**: the invitation email, the calendar event and (later) the Zoom meeting are
  merged on `zoom_id` + start, so a meeting appears once.

So for "see my Zoom meetings and join them", the phone calendar already does the job: almost every
Zoom meeting Matus joins is on a calendar.

## What more Zoom could give, without a server

| Feature | API | Works for Matus's own account | Notes |
|---|---|---|---|
| Upcoming meetings not on any calendar (ad-hoc, PMI) | `GET /users/me/meetings?type=upcoming` | Yes, any plan | Little gain over the calendar |
| Host, `join_url`, passcode, occurrences | `GET /meetings/{id}` | Yes, any plan | Enriches the event card |
| Past meetings and participants | `GET /past_meetings/{uuid}/participants`, `/report/…` | Participants and reports need a paid plan **[unverified]** | Would show "who was there" in person threads |
| Cloud recordings and transcripts | `GET /users/me/recordings`, recording files incl. `TRANSCRIPT` / `CC` | Needs cloud recording: a paid plan (Pro or higher) | Transcript text could be an item text and searchable (FTS) |
| Team Chat messages (DMs and channels) | `GET /chat/users/me/messages`, `GET /chat/users/me/channels` | Yes; Team Chat is on free accounts too **[unverified]** | Real chat network: a person's Zoom DMs in their thread. Sending would be possible but stays manual |
| Presence (Available, Away, In a meeting) | `GET /users/{id}/presence_status`, or contacts with `query_presence_status=true` | Own account and its contacts | Reported unreliable ("Available (mobile)" returns Offline) |
| Real-time events (new chat message, meeting started, recording ready) | Webhooks (need a public HTTPS endpoint: **not possible**) or **WebSockets** event subscription | WebSockets work for General and Server-to-Server apps, bound to the creating account | An outbound `wss://` connection from the phone, like the chat networks' sockets |
| The Zoom desktop or mobile apps' local data | none | No | Android sandboxes it; the macOS app's local databases are encrypted and undocumented. Not pursued |

## Zoom API options

`most` never creates cloud resources; Matus creates the app and pastes its credentials.

1. **General app, user-managed (OAuth authorization code)** — recommended.
   - Matus creates it at marketplace.zoom.us in his own account, unpublished. An unpublished app can
     be authorized only by users of the developer's own account, which is exactly Matus's case. A
     second Zoom account (a work account in another organisation) needs its own app created in that
     account, or Zoom's beta sharing (with Zoom's approval).
   - Redirect URI: a loopback or custom-scheme URI the app catches (`most://zoom/callback`, or
     `http://127.0.0.1:<port>/` on the Mac) **[unverified: Zoom's acceptance of custom schemes]**;
     PKCE where supported. The refresh token is kept in the secret store like Gmail's.
   - Granular scopes (names to confirm when creating the app): `meeting:read:list_meetings`,
     `meeting:read:meeting`, `user:read:user`, later `cloud_recording:read:list_user_recordings`,
     `team_chat:read:list_user_messages`, `team_chat:read:list_user_channels`,
     `team_chat:read:user_message`, `chat_contact:read` (presence).
2. **Server-to-Server OAuth (client credentials)**: only for an account Matus administers. No user
   consent screen and no refresh token, but the credentials act for the whole account; a work
   account's admin would have to create it. Not recommended for a personal client.
3. JWT apps are gone (retired in 2023).

**Rate limits.** Each endpoint is labelled Light, Medium, Heavy or Resource-intensive. Per-second
limits are roughly Light 30/s and Medium 10–20/s on Pro, with Heavy and Resource-intensive sharing a
daily cap (about 30,000/day on Pro, 60,000 on Business) **[unverified: the published tables
disagree]**. A 429 says when to retry. A personal client polling a few endpoints every few minutes
is far below all of them.

**Webhook versus polling.** Webhooks need a public HTTPS endpoint, which `most` does not have.
Options without a server:

- **Polling**: meetings every 15 minutes, chat every 1–2 minutes while the app is open and every
  15 minutes in the background, recordings hourly. Simple and robust; chat feels slow.
- **WebSockets event subscription**: the app's Event subscription is set to WebSocket; `most` opens
  `wss://ws.zoom.us/ws?subscriptionId=…` with an access token and receives events live. This is the
  right fit for Team Chat. Zoom documents it for General and Server-to-Server apps, but the token
  must come from the client-credentials grant of the app's own account, so it may in practice need a
  Server-to-Server app **[unverified]**. Keepalive and reconnect follow the chat networks' socket
  rules.

**Paid plans.** Cloud recordings and transcripts need a paid plan with cloud recording (and audio
transcripts turned on). Reports and past-meeting participants likely need a paid plan. Meetings
lists, meeting details and Team Chat work on a free account **[unverified]**.

## Recommended scope

Phase A (about 3–4 days), only if Matus wants more than Join:

1. A `zoom` native source (`sources/zoom`) with the General-app OAuth flow, its in-app setup steps
   (create the app, set the redirect URI and scopes, paste Client ID and secret), and health on the
   Accounts screen.
2. Upcoming meetings polled every 15 minutes as `meeting` items in a `meetings` conversation,
   attached with `zoom_id` + start, so they merge with calendar events; meetings with no calendar
   event get their own Agenda rows and Join.

Phase B (about 1 week): **Team Chat** as a chat network: DMs into person threads (Zoom user email
gives the `email` key, so they group with the same person's mail and chats), channels as group
threads, polling first, then WebSockets if the token question resolves. Reading only at first;
sending later and only by a human tap.

Phase C (about 3 days, needs a paid plan): **recordings and transcripts** listed on the meeting's
event card; the transcript as searchable item text.

Not recommended: presence (unreliable and noisy), local app data, Server-to-Server for a personal
account.

## Open questions for Matus

1. Is Join from the calendar enough, or does he want Zoom Team Chat in `most`? Chat is the only part
   that adds something the calendar cannot.
2. Which Zoom accounts: only his own, or also a work account in another organisation (that needs an
   app created inside that organisation, or its admin)?
3. Which plan is each account on? Recordings and transcripts need a paid plan.
4. Is he willing to create the unpublished General app (about 10 minutes, steps provided)?
5. Phone, Mac or both for the Zoom source? (The OAuth redirect differs.)
