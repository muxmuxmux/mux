# Graph: your people, what is happening with them, and where they are (plan, 2026-11-23)

Research and design in `plan/`, not the contract. Nothing here is intended behavior until it moves
into the root docs. Several parts need Matus's explicit decision first; they are collected in
[Decisions needed](#13-decisions-needed).

**Moved into the docs.** Rollout steps 1–11 (the green steps) are now intended behavior in
[graph.md](../graph.md), redesigned at the user's request: there is no Today feed (section 7's
option C is replaced). Everything about a person is on their profile (stories and statuses played
in most's viewer, About, life events, Keep in touch, a connections graph), birthdays and visitors
are notifications, and a world map and a connections view sit in the channel rail. Graph and every
source are on by default, at the user's decision. Telegram stories and birthdays are read through
the connector's gotd client. Still a plan: the Android notification listener, Instagram stories
through the connector's `FetchReel` (amber, awaiting the user's yes), metadata-only presence, the
LinkedIn DMA API, step 13, and macOS.

**What Matus asked for.** A feature called **Graph**, on-device like the rest of `most`, inspired by
Mesh (me.sh) but better: a feed of what is happening around you (birthdays, events, stories and
posts from every network, job changes, promotions, lost jobs, weddings, reconnect nudges for
relationships that are fizzling out); your people on a map ("who lives in Lisbon"); how they
interconnect; friendships on a timeline as activity; event platforms such as Luma or Eventbrite
crossed with the people graph ("my friend is attending this event"); and **Nearby**: knowing where
you are and where your friends live or currently are, a notification when people are near, and
lookups of the nearest people or the people in an area.

Then, as design constraints:

- **Extensible**: a general way to aggregate facts about contacts, the connections between those
  facts, and the source of every fact.
- **Fully switchable**: Graph on or off. Merged contacts stay part of multi-channel chat either
  way; Graph is the layer that extracts information, builds profiles, links things together and
  produces a feed.
- **An aggregator where bringing content in is risky**: for an Instagram story, record that there
  *is* a story and send the user to Instagram to watch it. No scraping, no re-wrapping of stories
  or videos.
- **On-device**, an important goal of `most`.
- **Where it shows** is open: the main list is chats, emails and events today; birthdays and other
  things may belong there too, the left rail may need to grow, and birthdays may belong in the
  merged contact's chat.

**How this was checked.** Root docs and code on `main`; Mesh's own site, help centre and changelog
plus three outside reviews; official API docs of each network; the pinned connector sources
(release set `v0.2611.0`). Nothing was logged in to and no account was touched. Facts that only a
live account can confirm are marked **[unverified]**.

Not to be confused with [people-graph.md](people-graph.md), the earlier plan for contact
directories and people search, which has since shipped as [directory.md](../directory.md). Graph
builds on it.

---

## 0. Principles

1. **On-device.** No server, no enrichment provider, no data broker, no cloud model. Graph's only
   outbound requests are listed per source in a registry the user can read
   ([4.6](#46-registries-how-graph-is-extended)); most sources make none.
2. **Chat does not depend on Graph.** Merged contacts, the hub, search and the People directory
   work exactly the same with Graph off, and with Graph's data deleted
   ([5](#5-turning-graph-on-and-off)).
3. **Pointers where content is risky.** Each source has a *handling*: **ingest** (the content
   already reaches `most` through a connection it holds, such as a WhatsApp status) or **pointer**
   (`most` records that something exists, who it is about and a link, and the network's own app
   shows it). Risky networks are pointer-only ([3.4](#34-pointers-not-copies)).
4. **Every fact has a source.** Nothing is shown without the evidence one tap away, and removing a
   source removes what was learned from it.
5. **Suggest, never act.** Graph never sends, reacts, views or follows on the user's behalf.

---

## 1. What `most` already has

Yes: the merged-contact entity already exists, and it is the hard half of Mesh.

| Mesh capability | In `most` today | Where |
|---|---|---|
| One entity per human, merged across networks, emails and phones | **Yes.** A person is a set of identities, merged by exact phone or email key, by contact cards, by unique full name, by suggestion and by hand; splits are remembered | [people.md](../people.md) |
| Best photo across sources (WhatsApp photo shown on their email) | **Yes.** Card photo, then WhatsApp, Telegram, Messenger, the rest | people.md, Person name and picture |
| Whole contact lists, not only people you chat with | **Yes.** Per-account directories, `Connections.csv` and Facebook friends imports, provenance per identity | [directory.md](../directory.md) |
| Company and title | **Partly.** `identity.extra` keeps handle, profile URL, company and title, for display and search only. No history, so no change detection | [data-model.md](../data-model.md) |
| Full interaction history per person | **Yes, and deeper than Mesh.** Every message, email and event is stored with its content. Mesh keeps only counts and email subjects | data-model.md |
| Reminders | **Per chat** ("Remind me", snooze). Not per person, no cadence | [views.md](../views.md) |
| Labels and profiles (Work, Personal) | **Yes** | views.md |
| Birthdays | **No.** Neither contacts source reads them (`personFields` in `gcontacts.go` is names, emails, phones, photos) |
| Places (home city, current city) | **No** |
| Life events, job-change detection | **No** |
| Stories, statuses, posts | **No.** WhatsApp statuses reach the connector by default (`enable_status_broadcast`); what `localmx` does with them today is **[unverified]** |
| Relationship strength, fading detection | **No** (all inputs are already local) |
| Person-to-person links | **No** (all inputs are already local: shared groups, co-recipients, co-attendees) |
| Map of people | **No.** A small OpenStreetMap view exists for location messages ([chat-networks.md](../chat-networks.md#maps)) |

So the split is clean. **People** (identities, merging, directories) stays what it is: part of
chat. **Graph** is a second, optional layer over it: facts about people that change over time,
links between them, signals when something happens, and views over all three.

---

## 2. Mesh, briefly

Mesh (formerly Clay; bought by Automattic in June 2025, sitting beside Beeper) is a cloud personal
CRM. "Be more thoughtful with the people in your network. Every relationship, remembered."

**What it does**

- Merges contacts from Gmail, Outlook, calendars, address books, iMessage and WhatsApp (counts
  only), Facebook (friends and birthdays), X and Instagram (followers, following), LinkedIn, CSV.
- **Enriches** each contact from unnamed commercial data providers and from the social profile URL
  on the card; profiles refresh every few months on average.
- **Home feed** with card types: News (press mentions), Birthdays, Reconnect, Reminders, Events
  (before, during and after a meeting), Social Changes (new role, new city, new bio) and Posts
  (notable LinkedIn, X and Instagram posts).
- **Reconnect**: a cadence per contact or group (weekly to yearly, or automatic); the clock resets
  on a real interaction; three suggestions a day.
- **Map** of contacts, groups, `#tags` in notes, plain-phrase search over fields such as
  `messageCount` and `lastEmail`, and **Nexus**, an AI that answers questions about your network
  and drafts outreach. REST API and an MCP server.
- Platforms: macOS, Windows, web, iOS, Android (since August 2026), browser extensions.

**Where it is weak** (and where an on-device Graph wins)

| Mesh | Graph in `most` |
|---|---|
| Cloud: recipients, subjects, calendar details and notes live on Mesh's servers; AI goes to third parties | Everything stays on the device; no account, no server |
| Sees message **counts** only, and no Messenger, Telegram, Signal, Slack, Discord | Sees the content of every network `most` bridges, so it can read "I'll be in Lisbon next week" or "I started at Stripe" where they are actually said |
| Enrichment from data brokers: wrong for common names, stale by months, and it builds public profiles of non-users | No brokers. Only what you can already see with your own accounts, each fact with its source and date |
| No relationship score, no network view; a fixed reconnect cadence you must set | Strength and fading computed from real history against each person's own rhythm; a connections view built from shared groups, threads and meetings |
| No event platforms, no travel awareness, no nearby | Events, trips and Nearby are first-class |
| LinkedIn import "floods rather than filters" | Tiers already solve this ([people.md](../people.md#tiers-and-directory-identities)) |
| A separate app you have to go and open | Lives where the conversations are: a birthday shows up in the person's own thread |
| $10–20 a month | Free, yours |

**What Mesh has that we deliberately do not copy:** broker enrichment, press-mention monitoring of
thousands of publications (needs a server-side crawl), public profile pages, team features.

---

## 3. What is possible, source by source

Three classes:

- **Green**: sanctioned, local, or already flowing through a session `most` holds. No added risk.
- **Amber**: needs a request `most` does not make today, on an undocumented endpoint of a network
  whose terms forbid it. A checkpoint would also take down that network's chats in `most`.
- **Red**: not available to an individual at all.

**Graph's default is green only.** Amber appears in this plan in exactly one narrow form
(metadata-only, [3.4](#34-pointers-not-copies)), off unless Matus turns it on per network.

### 3.1 Chat networks

| Network | Green | Amber | Red |
|---|---|---|---|
| **WhatsApp** | Status updates (already delivered to the connector: ingest), "about" text and profile photo changes, live-location and location messages, the address book. Whether receiving a status sends a view receipt before it is marked read is **[unverified]** | — | — |
| **Telegram** | Official MTProto, all in the vendored schema: stories (`stories.getAllStories`; a view is a separate `incrementStoryViews` call, so listing need not mark seen), `contacts.getBirthdays` (birthdays within a day of today; Telegram says poll every 6–8 h), `userFull.birthday`, bio, live location. Whether the connector's client can be reached for these calls without touching upstream is **[unverified]** | — | People Nearby (removed September 2024) |
| **Messenger / Facebook** | Friends export file (names, friend-since dates). What the **Facebook app's notifications** and **Facebook's emails** say: birthdays, events, life events, posts ([3.3](#33-what-the-networks-already-push-to-you)) | — (the birthdays page and "friends going" exist only in the logged-in site; reading them would be scraping, which Graph does not do) | Graph API: friends, birthdays and events all need App Review; the birthday ICS feed is gone since 2019 |
| **Instagram** (P3, not yet connected) | Stories and posts people **send or reply to in DMs** (the connector already resolves them). Instagram-app notifications ("posted for the first time in a while", "added to their story") | **Metadata only:** one stories-tray request on the DM session to learn *who has a story*, no media ([3.4](#34-pointers-not-copies)) | Any official API (Basic Display shut down December 2024) |
| **LinkedIn** | `Connections.csv` re-imports: name, company, position, connected-on, sometimes email. **EU/EEA/Swiss members only:** the official DMA Member Data Portability API (`memberSnapshotData?domain=CONNECTIONS`), the same fields on demand, so title and company changes fall out of a diff; it needs a LinkedIn developer app that Matus creates. **LinkedIn's emails** and **app notifications**: new positions, promotions, anniversaries, birthdays, posts | — (never per-profile fetching: the classic restriction trigger, and forbidden by safety.md) | Connections API; connection location from any sanctioned source |
| **X** (not in `deps.lock`) | X's emails and app notifications | — | Free API; the paid API is pay-per-read |
| **Slack, Discord** | Profile title, status text and time zone of workspace members; Discord presence and custom status | — | — |
| **Gmail** | Everything: signatures, auto-replies, ticket and invite mails, and every network's own notification emails | — | — |

### 3.2 Contact cards and calendars

All green, and the cheapest wins in the whole plan:

- **Google Contacts**: add `birthdays,events,addresses,organizations,biographies,urls,relations` to
  the People API `personFields`. Same `contacts.readonly` scope, no new consent.
- **Android contacts**: `ContactsContract` `Event` rows (birthday, anniversary), `StructuredPostal`,
  `Organization`, `Relation`, `Website`.
- **Phone calendar**: already read. Attendees, locations, the Birthdays calendar.
- **Subscribed ICS feeds**: a new small source (see [Events](#9-events)).

### 3.3 What the networks already push to you

Two channels deliver the networks' own summaries to the user with no request from `most`:

- **Emails.** LinkedIn ("Dave started a new position", "Congratulate Sofia on 5 years"), Facebook
  (birthdays, event invitations, "going" updates), Instagram, X, Luma, Eventbrite and Meetup all
  mail the user. `most` already syncs that mail. Parsing a known sender's template is local work.
- **Notifications of the official apps (Android).** A `NotificationListenerService` (already on the
  roadmap as the P3 chat fallback) reads the title and text of what the installed LinkedIn,
  Facebook and Instagram apps post. Limits: the apps must be installed with those categories on;
  coverage is whatever the network decides to push; text is localized; no backfill; Android only; a
  sideloaded build needs "Allow restricted settings" once.

Both are **zero account risk** (the network does all the fetching and chooses what to tell its own
user), both are partial, and both produce **pointers**: a fact that something happened, plus a link
that opens it in the network's app. This is the default route for LinkedIn, Facebook, Instagram
and X.

### 3.4 Pointers, not copies

For any network where bringing content in is risky, Graph is an aggregator:

- It records **that** something exists ("Nadja has a story", "Dave posted", "Adam is going to an
  event"), **who** it is about, **when**, **where it learned it**, and a **link**
  (`https://instagram.com/stories/<username>/`, the post URL, the event URL) that opens the
  network's own app or site.
- It never downloads, caches, re-hosts or re-renders the story, video, post body or guest list.
  The card in `most` shows the person's own merged picture and a line of text, not the content.
- Viewing, reacting and replying happen in the network's app, under that network's rules, with
  that network's seen receipts.

Where pointers come from, safest first:

1. Something the person **sent the user** (a story or post shared in a DM): already in the chat.
2. The network's **emails and notifications** ([3.3](#33-what-the-networks-already-push-to-you)).
3. **Metadata-only presence** (amber, off by default): one request the network's own web client
   makes when it opens, on the session `most` already holds for DMs, read only for "who has
   something new". For Instagram that is the stories tray: user IDs and timestamps, no media, no
   seen marking **[unverified]**. It is still an undocumented request and still against the terms,
   so it needs Matus's approval per network, runs a few times a day at most, in human hours, and
   stops for good at the first challenge.

There is no in-app browser that extracts pages, and no background page loading, in this plan.

### 3.5 Event platforms

| Platform | What an individual can get | Class |
|---|---|---|
| **Luma** | Personal iCal feed (events you host or registered for, waitlist included), per-calendar feeds, per-city Discover feeds: plain HTTPS, no API key. Guest lists are visible only inside the logged-in site | Feeds green; guest lists not read (the card links to the event page) |
| **Eventbrite** | Public search was shut down in 2019. Only your own orders, by email | Green via ticket emails |
| **Meetup** | API is Pro-only. Per-user ICS feed **[unverified]** | Green via emails and calendar |
| **Partiful, Resident Advisor** | No official API | Emails only |
| **Facebook Events** | The only platform with native "friends going"; web session only | Green via its emails and notifications only |
| **Email and calendar** | ICS invites and schema.org `Event` / `EventReservation` / `FlightReservation` / `LodgingReservation` JSON-LD in confirmation mails. No new session, no risk. Sender coverage is uneven **[unverified]** | **Green, the base layer** |

"Which of my friends is attending" is therefore answered mostly from what `most` already holds:
calendar attendees, people who **said so in a chat** ("see you at Web Summit"), an event link
several people shared, group chats named after the event, tickets forwarded by mail, and what
Facebook or Luma tell the user by mail or notification.

### 3.6 Where people are

| Signal | Precision | Class |
|---|---|---|
| Postal address on a contact card | Address | Green |
| "I live in / moved to / I'm based in …" said in a chat or email; an email signature's address | City | Green (local text) |
| Location and live-location messages | Exact, momentary | Green |
| Calendar event with a place and that person attending | Venue, dated | Green |
| "I'll be in Lisbon 3–7 Dec", "landing tomorrow", a shared flight or booking | City, dated, future | Green (local text) |
| Out-of-office auto-reply ("travelling until the 12th") | Away, dated | Green |
| A WhatsApp status or Telegram story with a place | City or venue, momentary | Green |
| Slack and Discord time zone | Time zone band | Green |
| Phone country code | Country, often wrong for expats | Green, used only as a last guess |
| Hours when they usually write | Time zone band, a guess | Green, shown as a guess only |
| LinkedIn, Facebook, Instagram profile city | City | Not read (would be scraping); the user can type it |

Geocoding stays on the device: GeoNames `cities500` (13.9 MB zipped, about 185,000 places, CC-BY)
with alternate names, in a small in-house lookup (no maintained Go offline geocoder exists).
Addresses on cards fall back to the geocoders `most` already uses for location messages.

---

## 4. The knowledge model

The model is deliberately general: a small graph of **entities** and **claims** with full
**provenance**. A birthday, an employer, "lives in Lisbon", "is going to Web Summit", "is Sofia's
sister" and "has a story on Instagram" are all the same kind of row. New kinds of knowledge are
added by registering them, not by changing the schema.

### 4.1 Four layers

```
 sources ──▶ OBSERVATIONS ──▶ CLAIMS ──▶ FACTS (resolved) ──▶ signals, edges, views
 (adapters)   raw evidence     assertions   current best view     everything the user sees
              immutable        versioned    recomputable
```

1. **Observation**: one sighting by one source. "The Google contact card of 2026-11-20 has birthday
   14 March." "The message `item 88213` on WhatsApp says 'I started at Stripe'." "LinkedIn's email
   of 20 Nov says Dave has a new position." Immutable, never edited, only added or deleted.
2. **Claim**: an assertion derived from one or more observations: *subject, predicate, object,
   when it was true*. "Dave → works at → Stripe, from Nov 2026."
3. **Fact**: the resolved view per subject and predicate, after weighing claims by trust, recency
   and the user's own decisions. This is what the UI shows. It is a cache: it can be dropped and
   recomputed from claims at any time.
4. **Derived**: signals (something happened), edges (who is linked to whom), scores, the feed.

### 4.2 Entities

`g_entity(id, type, key, label, attrs)`: anything a claim can be about or point to.

| Type | Key | Examples |
|---|---|---|
| `identity` | `(network, native_id)` | The subject of every claim about a human |
| `org` | normalized name, or email domain when known | Stripe, a Slack workspace, a school |
| `place` | GeoNames ID, or a venue hash | Lisbon; a venue |
| `event` | iCalUID, or canonical URL | Web Summit 2026; a wedding |
| `content` | canonical URL or network object ID | A story, a post: **a pointer, never the media** |
| `trip` | subject + place + start | The user's own trip, or a person's |
| `topic` | normalized label | Climbing; a `#tag` from the user's notes |

- Claims about a human attach to an **identity**, not to a person. The person's knowledge is the
  union over their identities, exactly as their messages are. So a merge or a split never rewrites
  the graph, and it follows people.md's rule of naming things by `(network, native_id)`.
- Entities are **resolved** like identities are: two `org` entities with the same normalized name or
  domain are one; anything fuzzier is a suggestion ("Is 'Stripe Inc' the same as 'Stripe'?").
- New entity types are added to a registry; unknown types from a newer version are kept and ignored.

### 4.3 Observations: the source of everything

```
g_observation(
  id,
  source,             -- registry ID: gcontacts | androidcontacts | export.linkedin | wa.status |
                      -- tg.birthdays | mail.linkedin | notif.facebook | text.rules | ics | user …
  account_id,         -- which of the user's accounts saw it
  source_ref,         -- the item, card, file row, notification or feed entry it came from
  pointer_url,        -- where to open it, when it lives on a network
  handling,           -- ingest | pointer
  observed_ts,
  extractor, extractor_version,
  raw                 -- the minimal extracted payload, never media
)
```

- `source_ref` always leads back to something the user can open: the message, the email, the card,
  the line of the export.
- `extractor_version` makes extraction **repeatable**: when a rule improves, the observations of the
  old version are dropped and that source's items are read again.
- Deleting is by provenance: "remove everything learned from LinkedIn" deletes the observations
  with that source; claims left without support disappear, and so do their signals. No orphan
  knowledge.

### 4.4 Claims and the links between them

```
g_claim(
  id,
  subject,            -- entity (usually an identity)
  predicate,          -- registry ID: born_on | works_at | has_title | lives_in | located_in |
                      -- attends | related_to | knows | studied_at | posted | interested_in …
  object,             -- an entity, or NULL when the value is a literal
  value,              -- literal JSON: {month:3, day:14, year:1988} | {title:"Staff Engineer"}
  qualifiers,         -- JSON: {status:"going"} | {relation:"sister"} | {role:"host"}
  valid_from, valid_to,   -- when it was true in the world; open-ended while current
  method,             -- stated (a profile or card says so) | observed (seen happening) |
                      -- inferred (worked out from text or timing)
  confidence,         -- 0..1
  status              -- active | superseded | retracted | rejected
)
g_claim_evidence(claim_id, observation_id, role)     -- supports | contradicts
g_claim_link(from_claim, to_claim, kind)             -- supersedes | derived_from |
                                                     -- contradicts | corroborates | part_of
```

**Connections between facts** come in two forms, and both matter:

- **Through shared entities.** Dave `works_at` Stripe and Nadja `works_at` Stripe meet at the same
  `org` node. Adam `attends` Web Summit, which `located_in` Lisbon, where Sofia `lives_in`. Any
  "who else…" question is a walk across entities: same employer, same city, same event, same
  school, same topic. Nothing needs to be precomputed per question.
- **Explicitly, between claims** (`g_claim_link`):
  - `supersedes`: "works at Stripe" supersedes "works at Shopify". The chain is the person's
    history, and a new head on the chain is what raises a job-change signal.
  - `derived_from`: "probably lives in Lisbon" was derived from three located claims; "these two
    are siblings" from a shared surname and a shared home. If the base claims go, so does this one.
  - `contradicts`: the card says 14 March, the wishes in chat say 15 March. Both are kept; the fact
    resolver picks one and the profile shows the disagreement.
  - `corroborates`: the LinkedIn email, the export diff and "I started at Stripe" in a chat are
    three claims about one change; corroboration raises confidence and collapses them into one
    signal.
  - `part_of`: a flight, a hotel and a dinner are parts of one trip.

Claims are **never overwritten**. A change closes the old claim's `valid_to` and adds a new one, so
history, timelines and "what changed" come for free.

### 4.5 Resolving facts, and the user's word

- `g_fact(subject, predicate, …)` is the materialized winner per subject and predicate (or the set,
  for predicates that allow many, such as `attends`).
- Resolution order: the user's decision; then `stated` over `observed` over `inferred`; then the
  source's trust rank from the registry; then corroboration; then recency.
- The user's decisions are an **append-only op log**, like merge ops:
  `g_user_op(op_id, ts, kind, args)` with `set` (type a fact in), `confirm`, `reject` ("not right",
  remembered so the same evidence never re-derives it), `hide` (true, but don't show or notify),
  `mute_subject` ("don't infer about this person"). Ops name identities by `(network, native_id)`
  and entities by key, so the log replays on another device.
- **Why do I see this?** Every fact, signal and edge opens a sheet listing its evidence in plain
  words, each row tappable: "Google Contacts card · updated 20 Nov", "She wrote it on WhatsApp ·
  2 Dec", "LinkedIn email · 20 Nov". Disagreeing sources are listed too.

### 4.6 Registries: how Graph is extended

Everything that varies is a registry entry in the core, described as data:

| Registry | An entry declares | Adding one means |
|---|---|---|
| **Entity types** | Key rule, how it resolves, how it is drawn | A new kind of thing (a pet, a project) |
| **Predicates** | Subject and object types, one or many, whether it has a time range, sensitivity (`normal`, `private`, `sensitive`), trust order of sources, how a change is described in words | A new kind of fact; no schema change |
| **Sources** | Class (green or amber), handling (`ingest` or `pointer`), **every host it contacts** (usually none), the permission or account it needs, default on or off, its budget | A new place to learn from |
| **Extractors** | Which source events or item kinds it reads, which predicates it can emit, version | A new way to read a source (a new email template, a new language's rules) |
| **Detectors** | Which claim changes or clock ticks it watches, which signal kinds it raises | A new kind of "something happened" |
| **Signal kinds** | Sensitivity, default surfaces ([7.2](#72-what-shows-where)), wording, actions | A new card |
| **Edge rules** | Which shared entity or co-occurrence makes a link, and its weight | A new way people are connected |

Consequences:

- **Settings are generated from the source registry.** The Graph settings screen lists every
  source with what it reads, whether it contacts anything and where, its handling, and a switch.
  "On-device" is something the user can audit, not a promise.
- A new network connector contributes Graph knowledge by registering a source and an extractor
  beside its `networks/<name>.go`; nothing in Graph's core changes.
- Pattern tables (email templates, notification phrasings, text rules per language) are data files
  with fixtures, so they can be fixed without touching code paths.
- Unknown predicates and kinds from a newer version are stored and ignored, so a store can move
  between app versions and, later, between devices.

### 4.7 Signals

A **signal** is something that happened, raised by a detector from a claim change or the clock.

`g_signal(id, kind, ts, subjects, entities, title, body, pointer_url, from_claims, sensitivity,
state)` where state is `new | seen | dismissed | acted | snoozed`.

| Kind | Raised when | Sources, safest first |
|---|---|---|
| `birthday`, `anniversary` | The day arrives, and a configurable number of days before | Card; Telegram `getBirthdays`; Facebook email or notification; **inferred**: the user wrote "happy birthday" to this person on the same date in two or more years |
| `job_change` | A `works_at` claim is superseded | LinkedIn export or DMA diff; LinkedIn email or notification; a new email domain or signature; said in chat |
| `promotion` | `has_title` superseded, same employer | Same |
| `job_lost`, `open_to_work` | A work address bounces or auto-replies "no longer with"; `works_at` ends with no successor; a notification says so | Gmail; LinkedIn notification |
| `moved` | `lives_in` superseded | Card; signature; text |
| `in_town`, `trip` | A `located_in` claim puts a person near the user, or the user's own trip puts them near people | See [Nearby](#8-nearby) |
| `engaged`, `married`, `baby`, `graduated`, `bereaved` | A life event | Facebook or Instagram email or notification; a surname change across networks; a burst of congratulations in a shared group; said in chat. `inferred` unless a network said it |
| `story`, `post` | A person has new content | WhatsApp status, Telegram story (ingest); a share in a DM; email or notification (pointer); metadata-only presence (pointer, amber) |
| `event` | An event is coming up that involves the user's people | See [Events](#9-events) |
| `met` | First interaction with a new person | Local |
| `fading`, `reconnect` | See [4.9](#49-strength-and-fading) | Local |
| `milestone` | "10 years since you first talked" | Local |
| `profile_change` | New photo, name, about text or username | Networks |

Corroborating claims make one signal with several sources, never several cards.

### 4.8 Links between people

`g_edge(a, b, kind, weight, first_ts, last_ts)` is a materialized view, recomputed incrementally by
the edge rules. Some edges come from claims through shared entities, some from chat history:

| Kind | From |
|---|---|
| `group` | Share a group chat (weight falls with size: a 4-person group says more than a 400-person one) |
| `thread` | Addressed together on emails |
| `meeting` | Attended the same events (`attends` → same `event`) |
| `org` | Same `works_at` or `studied_at` entity, same email domain, Slack workspace or Discord server |
| `place` | Same `lives_in` city (weak; used for grouping, not for "knows") |
| `family`, `partner` | `related_to` claims: card relation fields, same surname with the same home, or set by the user |
| `introduced` | One introduced the other ("meet Dave", an email adding a third person who then becomes a contact) |
| `mentioned` | Named in the other's chats |

From edges come **circles**: clusters found by community detection, auto-named from their dominant
group chat, employer or city ("Fords", "Stripe", "Lisbon climbing") and renamable. Circles are
suggestions, not structure: a person can be in several.

### 4.9 Strength and fading

All from history already in the store.

- **Strength** (0–100) per person, from a decayed sum over interactions: 1:1 messages weigh more
  than group messages, calls and meetings in person more than messages, both directions count, long
  conversations more than single lines, several channels more than one. Half-life about 90 days.
  The profile explains it in words ("You talk most weeks, mostly on WhatsApp; last met 12 Oct").
- **Rhythm**: each person's own typical gap between conversations (the median over the last two
  years). Nobody sets a cadence by hand, though they can (weekly to yearly, or never).
- **Fading**: someone who mattered (strength in the top fifth at its peak, or starred) whose current
  silence is over about 2.5× their rhythm, and at least 60 days. One `fading` signal, then quiet
  until the user acts or the silence doubles.
- **Reconnect** picks, at most three a day: fading people, ranked up when there is a **reason to
  write** now: a birthday, a job change, they are in town, you are about to be in their city, an
  unanswered message of theirs, a shared memory date. The card states the reason and opens the
  composer. `most` never drafts or sends by itself.
- **One-sided** and **left unanswered** are reported honestly: "You wrote last, 3 times" versus
  "Their message from 4 Nov is unanswered".

---

## 5. Turning Graph on and off

Graph is one switch, **Settings → Graph**, with a second level of switches under it.

### 5.1 What "off" means

| | Graph off | Graph on |
|---|---|---|
| Merged contacts, person threads, reply routing, directories, People directory, search | Unchanged | Unchanged |
| Hub, channel rail, person view, contact profile | Exactly as documented today | Gain the Graph surfaces in [7](#7-where-it-shows) |
| Contact sources | Read names, phones, emails, photos, as today | Also hand birthdays, addresses, organizations and relations to Graph |
| Extraction over messages and mail | Never runs | Runs, per the source switches |
| Location permission, notification access | Never requested | Requested only when the user turns on the part that needs them |
| Graph's outbound requests | None | Only those of the enabled sources, as listed |
| Graph's data | None, or kept but dormant (below) | Maintained |

Turning it off asks one question: **Keep Graph's data** (paused: nothing runs, nothing shows, and
turning it back on catches up from where it stopped) or **Delete Graph's data**.

### 5.2 How the separation is enforced

- **Its own database.** Graph lives in a separate SQLite file, `graph.db`, beside the main store,
  under the same encryption. It refers to identities by `(network, native_id)` and to items by
  their stable IDs, never by foreign key. Deleting Graph is deleting one file.
- **One-way dependency.** The `graph` component reads the main store and its change events. Nothing
  in `store`, `people`, `localmx`, the sources or the chat API reads `graph.db` or imports `graph`
  to decide anything. The UI asks Graph for decorations through one interface (`graph.decorate`,
  `graph.thread_moments`) that answers "nothing" when Graph is off.
- **Graph never writes into chat data.** A birthday shown in a thread is rendered from Graph at read
  time ([7.3](#73-moments-in-threads)); it is not an item in the store, so turning Graph off leaves
  no residue and the main store never has to be cleaned.
- **Tested as such.** The core's whole test suite runs with Graph disabled and `graph.db` absent,
  and a test deletes `graph.db` mid-run and checks that chat, search and merging are unaffected.
- **Default.** Off until the user turns it on, offered once after the first accounts are connected
  with a plain description of what it reads and that nothing leaves the device.

### 5.3 The second level

Under the main switch, generated from the registries:

- **Sources**, each with its switch, what it reads, and what it contacts. Grouped: Contacts and
  calendar · Your messages and mail (reading text for facts) · Network emails and notifications ·
  Stories and statuses · Event feeds · Location.
- **Kinds**, each with where it shows and whether it notifies ([7.2](#72-what-shows-where)).
- **People**: "Don't infer about this person" and "Hide from Graph", per person, from the profile.
- **Sensitive kinds** (job loss, bereavement, health): detect or not; they never notify.
- **Delete what was learned from…** a source, a network, or a person.

---

## 6. Reading text on the device

Several signals come from what people actually write. This is the part Mesh cannot do, and it must
be done with no cloud model.

- **Stage 1, rules** (ships first): multilingual patterns over new 1:1 and small-group messages and
  email bodies: birthday wishes, "started at / joined / last day at", "moved to / based in", "I'll
  be in / landing / flying to" with a GeoNames match and a parsed date range, auto-reply templates,
  "no longer with", signature blocks (title, employer, city), congratulation bursts. English and
  Slovak first; the pattern tables are data.
- **Stage 2, a small local model** (optional, later): the on-device model already planned for
  voice-note transcription and translation could classify the messages stage 1 flags as "maybe", to
  cut false positives. Never a cloud call; off when the device cannot run it.
- Extraction runs once per item as it arrives, and as a slow resumable backfill over history (a few
  thousand items per idle minute, only while charging on Android).
- Each extractor is a registry entry; every claim it makes is `inferred`, carries the item it came
  from, and can be confirmed or rejected with one tap.

---

## 7. Where it shows

The open question. `most` has one main list of threads, a rail of channels that **filter** it, and
a People directory in the overflow menu. Graph has to fit that, not sit beside it as a second app.

### 7.1 The proposal: enrich three places, add one

1. **Inbox (the hub), enriched.** Things that are about one person appear *with that person*: a
   birthday or "in town" lifts the person's row with a moment line, a story shows as a ring on the
   picture, a new job shows as a chip. This is the same idea as events, which already surface into
   the right person's thread an hour before they start.
2. **The person's thread and profile, enriched.** The thread shows moments in its timeline between
   the messages ("Started at Stripe · LinkedIn email", "Birthday"), and the profile gains About,
   links, timeline and notes.
3. **People, enriched.** The existing People directory becomes the person-centric home: its list
   gains sort by strength and a Fading section, and it gains **Map**, **Connections** and
   **Reconnect** tabs. With Graph off it is the directory it is today.
4. **Today, new.** One feed of everything that is not a conversation: this week's birthdays, who is
   in town, upcoming trips and events with people you know, stories and posts, work and life
   changes, reconnect picks. Calm, grouped by day, no infinite scroll.

**The rail grows a top section of places**, above the channels:

```
 ┌────┐
 │ ✉  │  Inbox       all threads (today's first entry)
 │ ✎  │  Drafts      (when any)
 │ ☀  │  Today       the Graph feed, with a dot when something is new      ← new
 │ ☺  │  People      directory · map · connections · reconnect             ← moved from "…"
 ├────┤
 │ WA │  channels, as today
 │ TG │
 │ ✉g │
 ├────┤
 │ ●  │  labels, as today
 └────┘
```

Inbox, Drafts, the channels and the labels keep filtering the hub. Today and People are
destinations. With Graph off, Today is absent and People is the plain directory, so the rail is
what it is now plus one moved entry.

A fourth kind of entry answers "what type of information do I want to see": **kind filters** in the
hub's existing filter chips (Chats, Email, Events, GitHub, and with Graph, **Moments**: threads
that have something happening). That keeps kinds in the filter row, where the network and label
filters already are, and keeps the rail short.

### 7.2 What shows where

Each signal kind has defaults, changeable per kind in settings:

| Kind | Inbox row | In the person's thread | Today | Notification |
|---|---|---|---|---|
| Birthday (today) | **Lifts the row**: "Birthday today" as its preview line | Moment | Yes, pinned in the Today strip | On (morning) |
| Birthday (in the coming week) | — | — | Yes | Off |
| In town / visiting | **Lifts the row**: "In Toronto until Sunday" | Moment | Yes | Off |
| Your trip, people there | — | — | Yes, 3 days before | Off |
| Event with people you know | As events do today | As events do today | Yes | As event reminders today |
| Story, status | **Ring** on the picture; no lift | — | Stories row | Off |
| Post | — | — | Yes | Off |
| Job change, promotion | **Chip** "New job" for 7 days; no lift | Moment | Yes | Off |
| Moved | Chip for 7 days | Moment | Yes | Off |
| Life event (wedding, baby) | Chip for 7 days | Moment | Yes | Off |
| Sensitive (job loss, bereavement) | — | Moment, muted style | Yes, folded | Never |
| Fading, reconnect | — | — | Reconnect card; People → Reconnect | Off (optional daily digest) |
| Milestone, on this day | — | Moment | Yes | Off |
| Profile change (photo, name) | — | Moment, small | Folded | Off |

Rules that keep the Inbox an inbox:

- A lifted row carries a small moment mark, **not an unread count**: unread stays about messages.
- At most one lift per person per day; a lift never re-raises an archived or muted thread (it shows
  in Today instead).
- People in the `directory` tier (never talked to) never appear in the Inbox through Graph; their
  signals are folded in Today ("12 updates from people you don't talk to").
- A person with no thread yet gets a row only for a birthday or in-town moment, and only if they
  are in the `card` tier or starred. Tapping it opens the person view with an empty composer.
- Profiles apply: a moment shows in the profiles where the person has a thread.

### 7.3 Moments in threads

In the person view, moments appear in the timeline at their time, styled like system lines, not
bubbles: an icon, one line, the source in small type. They are rendered from Graph when the thread
is read, not stored as items ([5.2](#52-how-the-separation-is-enforced)).

- A birthday moment sits at the start of the day with the composer one tap away. Earlier years show
  what was said then ("Last year you wrote on WhatsApp").
- A story or post moment is a pointer: "Posted a story on Instagram · Open in Instagram". An
  ingested WhatsApp status or Telegram story opens in `most`.
- Long-press: Why do I see this?, Not right, Hide this kind for this person.
- A "Moments" toggle in the person view's filter hides them all.

### 7.4 Today

- **Today strip**: birthdays today and this week; who is in town; your next trip and who lives
  there; events in the next 7 days with people you know.
- **Stories row**: one ring per person on their merged picture, whatever the network. A WhatsApp or
  Telegram ring plays in `most`; an Instagram ring opens Instagram.
- **Cards**, one per signal: the person, what happened in one line, the source in small type, and
  actions: **Message** (the composer on their default channel), **Open in <network>** for
  pointers, **Remind me**, **Dismiss**, and for inferred facts **Confirm** or **Not right**.
- Filters: All, Life, Work, Birthdays, Posts and stories, Nearby, Events, Reconnect.

### 7.5 People: Map, Connections, Reconnect

- **Map.** Everyone with a `lives_in` fact, clustered by city: a bubble per city with a count and a
  few faces; tapping a city lists its people by strength ("who lives in Lisbon"). Layers: Lives, Is
  now, Upcoming, Events. Area search by name ("Portugal") or a drawn circle ("within 50 km of me").
  A time slider replays where people have lived. People with no known place are listed with "Set
  city"; a country guessed from a phone prefix is shown as a guess, never as a pin. Rendering starts
  on the app's existing OpenStreetMap raster view with clustered markers; a bundled offline vector
  basemap (maplibre-compose, PMTiles) is a later upgrade, since the library is unstable on desktop,
  needs Java 25, and the basemap's size is **[unverified]**.
- **Connections.** A force-directed view, sized by strength, coloured by circle, linked by
  `g_edge`. It opens at the circle level (a dozen bubbles) and a circle opens into its people.
  Tapping two people shows **how they know each other**: the groups, threads, meetings and
  employers they share. **Who do I know at / in…** searches an employer, city, school or topic by
  walking entities. **Bridges** are people who connect two of your circles.
- **Reconnect.** Fading (with last contact, usual rhythm and a reason to write), Waiting on you
  (their last message unanswered), Starred (with cadence). Actions: Message, Remind me, Snooze a
  month, "Fine as it is".

### 7.6 Contact profile and timeline

- **About**: birthday (with age when the year is known), employer and title, home, how you met,
  family and partner links, each row with its source, an edit action, and its history ("Shopify
  2021–2026").
- **Timeline**: a strip of activity across years, one row per channel, with moments as markers:
  first met, jobs, moves, trips, the busiest months, the silences. Scrubbing it jumps the thread.
- **Links**: shared circles, mutual people, upcoming events and trips in common.
- **Notes**: private, with `#tags` that become `topic` entities.
- A whole-network timeline lives in People: who filled your time by month, the year's new, closest,
  faded and returned people, and "on this day".

### 7.7 Alternatives considered

| Option | For | Against |
|---|---|---|
| **A. Graph as its own screen only** (a tab bar inside Graph: Feed, Map, Connections, Reconnect), nothing in the Inbox | Simplest; trivially removable; the Inbox stays pure | It is Mesh: a second app you must remember to open. A birthday never meets the conversation |
| **B. Everything in the Inbox**: signals are rows and items like any message | One list | Floods the Inbox; posts and job changes are not conversations; needs Graph to write into chat data, which breaks the off switch |
| **C. Enrich three places, add Today** (the proposal) | Person-shaped things land on the person; feed-shaped things have a feed; off leaves no residue | More surfaces to design; needs the per-kind matrix to stay disciplined |

Recommendation: **C**, built in the order A → C: Today and the People tabs first (self-contained),
then moments in threads, then row lifts and chips, each behind its own setting.

---

## 8. Nearby

### 8.1 Where you are

- Android: coarse location, read passively when the foreground service is already awake and on
  significant movement; fine location only while the Map or Nearby list is open. macOS: Core
  Location in the Swift helper, on demand.
- Graph keeps **only a city-level trail**: `located_in` claims about the user's own identity. Raw
  coordinates are used in memory for a distance sort and then dropped. Nothing is ever sent to
  anyone.
- Opt-in, asked for the first time Nearby is used. Without it, Nearby works from a city the user
  picks.
- `most` never shares the user's location. Sharing it remains what it is today: a location message
  the user sends by hand.

### 8.2 Where they are

Two predicates per person, from [3.6](#36-where-people-are):

- `lives_in`: long-lived.
- `located_in`: where they are or will be, with a time range. A live-location share is `observed`
  and ends with the share; "I'll be in Lisbon 3–7 Dec" is `inferred` with that range; a status with
  a place is `observed` for a few hours.

### 8.3 What Nearby does

- **Near me now**: people sorted by distance, in bands (this city, within 50 km, within 300 km),
  with what puts them there ("lives here", "here until Friday · said on WhatsApp").
- **In an area**: the Map's area search.
- **Arrival**: when the user's city changes, one notification: "You're in Lisbon. 7 people live
  here, 2 you haven't seen in over a year".
- **Before a trip**: the user's own flight and hotel confirmations in Gmail (schema.org
  `FlightReservation`, `LodgingReservation`) and calendar events with a faraway place become `trip`
  entities. Three days before: "Lisbon, 4–8 Dec: Sofia and 6 others live there. Dave will be
  there too."
- **Visitors**: a person whose home is elsewhere gets a `located_in` claim in or near the user's
  city: "Dave is in Toronto until Sunday".
- **Crossing paths**: your trip and theirs overlap in a third city, or you are going to the same
  event.

Every Nearby card says why it believes it and links to the message, status or event it came from.
An inferred location can be wrong ("I wish I were in Lisbon"), so inferred ones need a dated
statement in a 1:1 or small-group chat, are never notified at night, and one tap marks them wrong.

---

## 9. Events

- **Sources, in build order**
  1. Calendar events already in the store, with attendees resolved to persons.
  2. Mail: ICS invites and schema.org JSON-LD in confirmations (Luma, Eventbrite, Meetup, Partiful,
     Resident Advisor, airline and hotel mail **[unverified per sender]**), and the platforms' own
     "your friend is going" mails.
  3. **ICS subscriptions**: a new source that polls feed URLs the user pastes: their personal Luma
     feed, Luma calendars and city Discover feeds, any Meetup or community calendar. A few hourly
     HTTPS GETs with `If-Modified-Since`; no account. This is one of the few sources that contacts
     a host, and the registry says so.
  4. Event links shared in chats (`lu.ma/…`, `eventbrite.com/e/…`, `facebook.com/events/…`,
     `partiful.com/e/…`): title, time and place from the link preview `most` already makes.
  5. Facebook, LinkedIn and Luma app notifications.
- **Who is going** is the set of `attends` claims on the event: calendar attendees, people who
  shared the link, people who said they are going in a chat (inferred), and people a platform's
  mail or notification named. Names are attached to persons only on an exact unique full-name
  match; anything else is a suggestion on the card.
- **Event card**: title, when, where, distance from you, and faces: "Adam is going · Nadja shared
  it · 3 people you know live nearby". Actions: open the event page, add to calendar, message the
  people going (a group, or a blast with review, both existing flows).
- **Discover**: events from subscribed city feeds are listed only when at least one person you know
  is linked to them, or on the Events filter when you ask. `most` is not an events app.

---

## 10. Privacy and safety

- **On-device, entirely.** The egress of Graph is the union of its enabled sources' declared hosts:
  by default, the networks the user is already logged in to (for what their connections already
  deliver), the ICS feeds the user subscribed to, and map tiles and geocoding as already
  documented. No telemetry, no cloud model, no enrichment lookup.
- **Aggregator on risky networks.** Pointer handling for Instagram, Facebook, LinkedIn and X: no
  media or page content is fetched, stored or re-rendered. The only amber item, metadata-only
  presence, is off until approved per network and follows directory.md's rules: a budget, human
  hours, a stop at the first challenge.
- **safety.md holds as written.** `most` reads from LinkedIn only what the connector needs; Graph
  adds nothing to that. LinkedIn knowledge comes from the user's export, the official DMA API where
  it applies, LinkedIn's emails and its app's notifications.
- **Other people's data.** Graph holds sensitive things about third parties. They live in the
  encrypted `graph.db`, are excluded from logs, are excluded from any future cross-device sync
  unless it is end-to-end, and are deletable whole, per source or per person.
- **No surveillance posture.** Whereabouts come only from what a person told or showed the user.
  Graph never polls presence or last-seen, and keeps no track of another person beyond dated claims
  with a source.
- **Never automate sends** holds: Graph suggests, the user writes. Graph never marks a story seen,
  reacts, or opens a profile on the user's behalf.

---

## 11. Architecture

```
 main store (store.db)                      graph.db  (optional, deletable)
 identities · persons · items ──events──▶  ingest ─▶ observations ─▶ claims ─▶ facts
 contact cards · calendars                    ▲            extractors      resolver
 networks/* (statuses, profiles)              │                               │
 Gmail (templates, JSON-LD)       source adapters                    detectors · edges · score
 notification listener · ICS · location                                       │
                                                                 signals · g_edge · strength
                                                                               │
 UI ◀── graph.* API and graph.decorate / graph.thread_moments (empty when off) ┘
```

- A new core component `graph`, the only reader and writer of `graph.db`. Sub-parts: `ingest`
  (source adapters), `extract`, `resolve`, `detect`, `edges`, `score`, `geo` (gazetteer and
  distance), each driven by the registries in [4.6](#46-registries-how-graph-is-extended).
- It subscribes to the store's existing change events (new item, identity changed, card changed)
  and to a daily tick on the core's shared timer (`nextTimerDue`). It never blocks chat sync: all
  work is queued, resumable and low priority.
- Sources hand Graph **neutral events** ("card X now has these fields", "status from identity Y",
  "notification from package Z with this text"). A source does not know what Graph makes of them,
  and emits nothing when Graph is off.
- Core API: `graph.status` and `graph.set_enabled`, `graph.sources` (the registry, for settings),
  `graph.today`, `graph.signal.act`, `graph.people_map`, `graph.nearby`, `graph.edges`,
  `graph.timeline`, `graph.reconnect`, `graph.facts` and `graph.fact.op`, `graph.why`,
  `graph.events`, `graph.ics.subscribe`, `graph.forget` (by source, network or person), plus
  `graph.decorate` and `graph.thread_moments` for the hub and the person view, and a
  `graph.changed` event.
- Scale: 25,000 persons, perhaps 200,000 observations and claims, a few hundred thousand edges.
  SQLite handles it. Edges are kept only for persons in the `engaged` and `card` tiers and above a
  weight floor; the Connections view never draws more than a few hundred nodes at once.

---

## 12. Rollout

Ordered so each step is useful alone. S = days, M = 1–2 weeks, L = 3+ weeks. Everything through
step 11 is green.

| # | Step | Size | Gives |
|---|---|---|---|
| 1 | **Graph core**: `graph.db`, entities, observations, claims, links, resolver, user ops, registries, the on/off switch with keep or delete, "Why do I see this?", the disabled-Graph test suite | L | The extensible base; nothing visible yet but a settings screen |
| 2 | **Card facts**: richer Google and phone contact fields as the first source; profile **About** with sources, edits and history; notes; starred | M | Birthdays, addresses, employers, relations on every profile |
| 3 | **Strength, rhythm, fading**; People → Reconnect | M | "Who is fizzling out", from history alone |
| 4 | **Today v1** and its rail entry: birthdays, anniversaries, fading, reconnect, milestones; birthday notifications | M | A working feed with no new data source |
| 5 | **Moments in threads**, then **row lifts, rings and chips** in the Inbox, each behind its setting | M | Birthdays and other moments on the person's own thread |
| 6 | **Places and Map**: gazetteer, `lives_in` from cards, People → Map, area search, "Set city" | M | "Who lives in Lisbon" |
| 7 | **Text extraction stage 1** with backfill: birthdays from wishes, jobs, moves, travel plans, signatures, auto-replies | L | Job changes, moves and trips for people on no social network at all |
| 8 | **Nearby**: own location (opt-in), trips from mail and calendar, near-me, arrival, visitor and trip signals | M | Nearby end to end |
| 9 | **Stories and statuses (ingest)**: WhatsApp statuses and profile changes, Telegram stories, birthdays and bios; the stories row and rings (after the two **[unverified]** checks) | M | Live social content from the networks that allow it |
| 10 | **Network emails and notifications (pointers)**: LinkedIn, Facebook, Instagram, X templates in Gmail; the Android notification listener; `Connections.csv` diffing; the DMA API if it applies | M–L | Job changes, promotions, birthdays, posts and stories as pointers, with no session risk |
| 11 | **Edges, circles, Connections view, timelines**; **Events**: mail and calendar parsing, the ICS source, shared links, event cards | L | Interconnections, friendship timelines, "my friend is attending this event" |
| 12 | **Metadata-only presence**, per network, each on Matus's say-so (Instagram stories tray first) | S each, **amber** | "Has a story" without waiting for a notification |
| 13 | Offline vector map, the local model for extraction | later | Polish |

Docs to change first when a step becomes intended behavior: a new `graph.md` (principles, the
knowledge model, registries, on and off, signals, strength, edges, Nearby, events), contacts.md
(card fields handed to Graph), people.md (starred and cadence, and that Graph follows identities),
data-model.md (`graph.db`), views.md (rail, Today, People tabs, moments, row marks, profile, kind
filter, settings), core-api.md, architecture.md (the component and its one-way dependency),
safety.md (pointer handling, location rules, any amber source), calendar-meetings.md (ICS
subscriptions), email.md (structured data, templates and auto-replies), roadmap.md (priority).

---

## 13. Decisions needed

1. **Priority.** AGENTS.md says build only P1 until the MVP is done. *Recommendation:* Graph is P2
   unless Matus pulls steps 1–5 forward, as with earlier pulled-forward items.
2. **Where it shows.** Option C in [7.7](#77-alternatives-considered): Today and People in the
   rail's top section, moments in threads, lifts, rings and chips in the Inbox, a Moments kind
   filter. Agree, or start with option A only?
3. **What may lift an Inbox row.** *Recommendation:* only today's birthday and "in town", once per
   person per day, without touching unread counts.
4. **Default state.** *Recommendation:* Graph off until turned on, offered once; reading message
   text for facts is its own switch, on when Graph is on.
5. **Are you an EU/EEA/Swiss LinkedIn member?** If yes, the DMA portability API is the best
   LinkedIn source there is; it needs a LinkedIn developer app that Matus creates from written
   instructions.
6. **Metadata-only presence** (the one amber item). *Recommendation:* not until step 10 shows how
   much the emails and notifications already cover; then Instagram only, once Instagram is
   connected as a chat network.
7. **Instagram** is P3 and not connected. Its pointers from emails and notifications work without
   connecting it; rings from the tray need it connected, alone and days apart from other Meta
   sessions.
8. **Own location.** Opt-in, coarse, city-level only. *Recommendation:* yes, asked when Nearby is
   first used.
9. **Sensitive life events.** *Recommendation:* detect and list, never notify, with a switch to not
   detect them at all.
10. **Names.** "Graph" for the feature and its settings; "Today" for the feed; People keeps its
    name. Fine?

---

## 14. Risks

| Risk | Mitigation |
|---|---|
| Graph leaks into chat and can no longer be switched off cleanly | Separate database, one-way dependency, no Graph rows in the main store, the disabled-Graph test suite |
| The generic model becomes slow or vague | Materialized `g_fact` and `g_edge` for every read path; predicates are registered and typed, not free text |
| Wrong inferences ("Dave is in Lisbon" when he is not; a wrong birthday) | Method and confidence on every claim, evidence one tap away, confirm or reject, rejections remembered, inferred claims never notify for sensitive kinds |
| The Inbox turns into a feed | Lifts limited to two kinds, once a day, no unread; everything else in Today; every kind switchable |
| The feed floods after a big import | Tiers: directory-only people are folded; their job changes are batched weekly |
| Wrong person on a name match (notifications, emails, guest names) | Only exact unique full-name matches attach automatically; everything else is a suggestion |
| Templates of emails and notifications rot | Pattern tables are data with fixtures and tests; an unparsed message is ignored, never guessed |
| Pointers are partial: the networks decide what to push | Stated honestly in the UI ("from LinkedIn's emails"); metadata-only presence is the optional upgrade |
| An amber source triggers a checkpoint that takes chats down | Off by default, per network, metadata only, budgeted, stops at the first challenge |
| Battery from location and backfill | Passive coarse location only; backfill only while charging; measured on the test phone before default-on |
| It feels like surveillance | Only what people told or showed the user; no presence polling; "Hide from Graph" per person; off is a real off |

---

## Sources

- Mesh: <https://me.sh/>, <https://me.sh/pricing>, <https://me.sh/integrations>,
  <https://me.sh/nexus>, <https://library.me.sh/knowledge-base/home/>,
  <https://library.me.sh/knowledge-base/reconnect/>, <https://library.me.sh/knowledge-base/map/>,
  <https://library.me.sh/knowledge-base/security-and-privacy>,
  <https://library.me.sh/knowledge-base/facebook/>, <https://library.me.sh/whats-new>,
  <https://techcrunch.com/2025/06/12/automattic-acquires-relationship-manager-clay-to-add-an-identity-layer-to-online-tools/>,
  <https://getdex.com/blog/mesh-review/> (a competitor's review).
- Instagram and Facebook: <https://developers.facebook.com/blog/post/2024/09/04/update-on-instagram-basic-display-api>,
  <https://developers.facebook.com/docs/graph-api/changelog/non-versioned-changes/apr-4-2018>,
  <https://github.com/mautrix/meta> (`pkg/instameow`, `pkg/messagix/endpoints`),
  <https://github.com/mobeigi/fb2cal>.
- LinkedIn: <https://learn.microsoft.com/en-us/linkedin/dma/member-data-portability/shared/snapshot-domain>,
  <https://learn.microsoft.com/en-us/linkedin/shared/integrations/people/connections-api>,
  <https://www.linkedin.com/help/linkedin/answer/a566336>,
  <https://www.linkedin.com/help/linkedin/answer/a6214075>, <https://github.com/mautrix/linkedin>.
- Telegram and WhatsApp: <https://core.telegram.org/api/stories>,
  <https://core.telegram.org/api/profile>, <https://github.com/tulir/whatsmeow>,
  <https://github.com/mautrix/whatsapp> (`example-config.yaml`).
- Events: <https://help.luma.com/p/ical-syncing>, <https://help.luma.com/p/event-guest-list>,
  <https://help.luma.com/p/luma-api>, <https://www.eventbrite.co/platform/docs/changelog>,
  <https://help.meetup.com/hc/en-us/articles/41467209211917-What-happens-to-my-API-access-when-my-Meetup-Pro-subscription-expires>.
- Android notification access: <https://www.androidauthority.com/android-15-enhanced-confirmation-mode-3436697>.
- Geo and maps: <https://download.geonames.org/export/dump/>,
  <https://maplibre.org/maplibre-compose/>, <https://docs.protomaps.com/basemaps/downloads>.
