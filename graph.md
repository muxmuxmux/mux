# Graph

**Graph** is an optional layer over [people.md](people.md). It collects facts about the user's
people (birthdays, anniversaries, where they live, where they work), the source of every fact, and
signals when something happens. It shows them in a feed, **Today**. Graph is P1 at the user's
request (see [roadmap.md](roadmap.md)). The research and later steps are in
[plan/graph.md](plan/graph.md).

People (identities, merging, directories) is part of chat and stays exactly as it is whether Graph
is on or off.

## Principles

These are hard rules for every part of Graph:

1. **On-device.** There is no server, no enrichment provider, no data broker and no cloud model.
   Every source lists the hosts it contacts in the [source registry](#sources), and the settings
   screen shows that list. Every source built so far contacts none.
2. **Chat does not depend on Graph.** Merged contacts, the hub, search, reply routing and the
   People directory work the same with Graph off, paused, or with its data deleted.
3. **Every fact has a source.** Nothing is shown without its evidence one tap away (**Why do I see
   this?**), and forgetting a source removes everything learned from it.
4. **Suggest, never act.** Graph never sends, reacts, views, follows or marks anything seen on any
   network. Its actions open the composer or the network's own app; the user does the rest.
5. **No scraping.** Graph reads only what already reaches `most` through a connection or a device
   source the user turned on. For a network where bringing content in is risky (Instagram,
   Facebook, LinkedIn, X), a later source may record only *that* something exists, who it is
   about, when, where it learned it, and a link that opens the network's own app (a **pointer**).
   It never downloads, caches or re-renders a story, post, video or guest list.

## On and off

Graph has three states, set in **Settings → Graph** (the hub's overflow menu, **Graph**):

| State | What runs | What shows | Graph's data |
|---|---|---|---|
| **Off** (default) | Nothing | Nothing; the app is exactly as without Graph | None: `graph.db` does not exist |
| **On** | The enabled sources | Today and the Graph settings | Kept current |
| **Paused** | Nothing | Nothing but the Graph settings | Kept as it was |

- Graph is off until the user turns it on. Turning it on shows what it reads and that nothing
  leaves the device.
- Turning it off asks one question: **Keep Graph's data** (paused; turning it on again catches up)
  or **Delete Graph's data** (off; the file is deleted).
- **Delete Graph's data** is also a button of its own while Graph is on or paused. It deletes
  `graph.db` and turns Graph off.
- While Graph is off or paused, contact sources hand it nothing: the core discards the extra card
  fields (see [contacts.md](contacts.md)), and no Graph source reads anything.
- Turning Graph on asks the platform to read the phone's contacts again, so card facts arrive at
  once instead of at the next address-book change.

### How the separation is kept

- **Its own database.** Graph lives in `graph.db` beside `most.db` in the app's data directory (see
  [data-model.md](data-model.md#graph-database)). Its state (on or paused) is stored in that file,
  so "off" is the file's absence and deleting the file is a complete off.
- **One-way dependency.** The `graph` component reads the main store; nothing in `store`, `people`,
  `localmx`, the sources or the chat API reads `graph.db` or asks Graph anything to decide what
  they do.
- **Graph never writes into chat data.** Today and every card are rendered from Graph and the main
  store when asked for. Nothing Graph makes is an item, conversation or identity in `most.db`.
- **Names, not row IDs.** Graph names a human by an identity's `(network, native_id)` and an item
  by its native ID, never by a local row ID, so a merge, a split or a store rebuild never
  invalidates Graph, and Graph follows people across merges the way their messages do.
- **Tested as such.** The core's test suite runs with Graph off; a test turns Graph on, deletes
  `graph.db` under it, and checks that the hub, search and merging still answer, and that Graph
  reports itself off.

## The knowledge model

Graph is a small graph of **entities** and **claims** with full **provenance**. A birthday, an
employer, a home address and "is going to Web Summit" are all the same kind of row; new kinds of
knowledge are added by registering a predicate, not by changing the schema.

```
 sources ──▶ observations ──▶ claims ──▶ facts ──▶ signals and cards
             raw evidence     assertions  resolved   what the user sees
             immutable        versioned   computed
```

1. **Observation**: one sighting by one source, such as "the phone contact card `device/3f2a` as
   read on 20 Nov had these fields". It records the source, the account, a reference back to the
   thing it came from (the card, the item), a link to open when it lives on a network, its
   handling (`ingest` or `pointer`), when it was observed, the extractor and its version, and the
   minimal extracted fields, never media. Observations are only added or deleted, never edited.
2. **Claim**: an assertion made from one or more observations: a subject, a predicate, an object
   entity or a literal value, qualifiers, when it was true (`valid_from`, `valid_to`), a method
   (`stated`, `observed` or `inferred`), a confidence and a status (`active`, `superseded`,
   `retracted` or `rejected`). Each claim lists the observations that support it.
3. **Fact**: the resolved view per person and predicate. It is computed from the active claims of
   all the person's identities when it is asked for, so it is always current with the grouping.
4. **Signal**: something that happened or is about to, raised from facts, the calendar or the
   clock, and shown as a card in Today.

### Entities

An entity is anything a claim can be about or point to, keyed by its type and a stable key:

| Type | Key | Used for |
|---|---|---|
| `identity` | `<network>/<native_id>` | The subject of every claim about a human |
| `org` | normalized name | An employer from a card |

Claims about a human attach to an **identity**, not to a person: a person's facts are the union
over their identities, exactly as their messages are. Two entities with the same type and key are
one. Further types (`place`, `event`, `content`, `trip`, `topic`) are added with the steps that
need them; unknown types and predicates from a newer version are kept and ignored.

### Claims change, never overwrite

When a source says something different about the same subject and predicate (a card's birthday is
corrected), the old claim is closed (`valid_to` is set, status `superseded`), a new claim is added,
and a `supersedes` link joins them, so the history of a fact is kept. When a source stops saying
something (the birthday is removed from the card), its claim is `retracted`. When a source's thing
disappears (the card is deleted), its observations are deleted, and every claim left with no
supporting observation is deleted with them: no orphan knowledge.

### Resolving facts

A person's fact for a predicate is chosen from the active claims of their identities in this
order: the user's own decision; then `stated` over `observed` over `inferred`; then the source's
trust rank in the registry; then the most recently observed. Claims that disagree are kept, and the
fact lists the other values with their sources ("Also 15 March, from another contact card").

### The user's word

The user's decisions about Graph are an append-only log, `g_user_op`, like the merge-op log (see
[people.md](people.md#the-merge-op-log)). They name identities by `(network, native_id)`, so the
log means the same after a merge or split. Kinds so far:

- `hide_person`: **Hide from Graph**. No card is shown about the person, and nothing new is
  learned about them. Undone by `show_person`.
- `signal`: the state of one card: dismissed, snoozed until a time, or "fine as it is" (see
  [Reconnect](#reconnect)).
- `star` and `unstar`: **Star** a person (see [Starred and cadence](#starred-and-cadence)).
- `cadence`: the person's hand-set **Keep in touch** cadence in days, `0` for automatic or `-1`
  for never.

### Registries

Everything that varies is a registry entry in the core, described as data:

| Registry | An entry declares |
|---|---|
| **Sources** | Its name, group, what it reads, its class (green), its handling, every host it contacts, what it needs (a permission or account), whether it is on by default, and the predicates or signals it gives |
| **Predicates** | Subject type, one value or many, sensitivity (`normal` or `private`), the trust order of its sources, and how it is described in words |
| **Signal kinds** | What raises it, where it shows, and its actions |

The Graph settings screen is generated from the source registry. "On-device" is something the user
can audit there, not a promise.

## Sources

Every source built so far is green: local, sanctioned, and adding no account risk. None contacts
any host.

| Source | Group | Reads | Gives | Needs | Default |
|---|---|---|---|---|---|
| **Phone contacts** (`androidcontacts`) | Contacts and calendar | The birthday, anniversary and other dates, postal addresses, company and job title on each phone contact card | `born_on`, `anniversary_on`, `lives_at`, `works_at` claims | Phone contacts on (see [contacts.md](contacts.md)) | On |
| **Phone calendar** (`calendar`) | Contacts and calendar | The events `most` already holds from the phone calendar, and their attendees | Upcoming events with people | Phone calendar on (see [calendar-meetings.md](calendar-meetings.md)) | On |
| **Your city** (`nearby`) | Location | The city you set for Nearby, typed or from one on-demand coarse location read | Who is here, in town, trips | Nothing, or location once when you tap Use my location | On |
| **Facts from your messages** (`text.messages`) | Your messages and mail | The text of 1:1 and small-group (up to 10 people) messages people send you, read by on-device rules | Moves, new jobs, engagements and weddings, birthdays | Nothing | **Off** |
| **Facts from your emails** (`text.email`) | Your messages and mail | The subject and text of emails people send you, read by the same rules | The same | Nothing | **Off** |
| **Network emails** (`mail.networks`) | Network emails and notifications | The emails LinkedIn, Facebook and Instagram send you, already in Gmail, read by their templates | Pointers: new positions, work anniversaries, birthdays, posts and stories | Nothing | **Off** |
| **WhatsApp statuses** (`wa.status`) | Stories and statuses | That a person posted a WhatsApp status, from the status chat the WhatsApp connection already receives; never its content | Status pointers | Nothing | **Off** |
| **Event emails** (`mail.events`) | Event feeds | Registration and ticket emails from Luma, Eventbrite, Meetup and Partiful already in Gmail, and the invitations of Facebook events | Events you are going to, and who else is | Nothing | **Off** |
| **Calendar feeds** (`ics`) | Event feeds | The ICS feeds you subscribe to by pasting their link (a Luma calendar, a Meetup group) | Events with the people who attend them | **The feed's host**, hourly, only for feeds you added | On |
| **Conversation rhythm** (`history`) | Your messages and mail | When the user and each person talked, and who wrote last. It reads times and directions only, never message text | Fading and reconnect | Nothing | On |

- Each source has its own switch under the main one. A source that is switched off is not read and
  its cards do not show; what it already gave is kept until the user forgets it.
- **Forget what was learned from…** a source deletes its observations, the claims they supported,
  and the card states of its signals.
- Reading message and email **text** for facts is opt-in, off by default, with one switch per
  source (see [Facts from text](#facts-from-text)).
- A source that would contact a host (ICS feeds, a geocoder) must list it in the registry before it
  is built, and it is shown under the source in the settings screen.

### Card facts

- Each phone contact card is one observation per distinct set of fields, with `source_ref`
  `androidcontacts/device/<lookup key>`, the card's identity. A sync that finds the same fields
  adds nothing.
- A card's **birthday** gives a `born_on` claim with the month, the day and, when the card has one,
  the year. Android writes a yearless date as `--MM-DD`; both forms are read.
- A card's **anniversary** gives an `anniversary_on` claim; other dated events (custom labels) give
  an `anniversary_on` claim with their label as a qualifier.
- A card's **postal address** gives a `lives_at` claim with the formatted address, city, region
  and country as written on the card. It is not geocoded.
- A card's **company** gives a `works_at` claim with an `org` entity and the job title.
- Every card claim is `stated`, with confidence 1.

## Facts from text

On-device rules read what people tell the user. They are opt-in: **Facts from your messages** and
**Facts from your emails** are off until the user turns them on, each on its own. No cloud model
is used; the rules are English and Slovak pattern tables in the core.

- **What is read.** Messages a person sends the user in a 1:1 chat or a group of at most 10
  people, and emails a person sends the user. The user's own messages are read only for birthday
  wishes. Each item is read once, as it arrives, and history is read back once (the last 3 years,
  a few thousand items at a time in the background).
- **What is found.**
  - **Moved**: "I moved to Lisbon", "I live in Lisbon now", "I'm based in Lisbon", "presťahoval(a)
    som sa do …", "bývam v …". The place must match the gazetteer. Gives `lives_in`.
  - **New job**: "I started at Stripe", "I joined Stripe", "my first day at Stripe", "I got a job at
    Stripe", "nastúpil(a) som do …", "začal(a) som robiť v …". Gives `works_at`.
  - **Engaged, married**: "we got engaged", "I got engaged", "we got married", "I got married",
    "zasnúbili sme sa", "zobrali sme sa". Gives `life_event`.
  - **Birthday**: the person writes "it's my birthday" or "mám narodeniny" on a day, or the user
    wished them "happy birthday" (or "všetko najlepšie") on the same day in two or more years.
    Gives `born_on` without a year.
- **How it is kept.** Every fact found is an `inferred` claim with the message or email as its
  evidence ("She wrote it on WhatsApp · 2 Dec"), confidence 0.6. It shows as a moment in the
  person's thread at the message's time, and for 14 days in Today's **Recently** section and as a
  line on the person's hub row (never a lift). A card-stated fact always wins over an inferred one.
- **Confirm or Not right.** Each such moment and card offers **Confirm** (the claim becomes
  certain) and **Not right** (it is rejected, and the same item never gives it again). Both are the
  user's ops.
- Sensitive life events (job loss, illness, bereavement) are not looked for.

## Network emails, statuses and events

These sources are **pointers**: Graph records that something happened, about whom, when and where
it learned it, and a link that opens the network's own app. It never fetches the post, story or
page.

### Network emails

- **Network emails** reads the emails already in Gmail from LinkedIn
  (`*@linkedin.com`), Facebook (`*@facebookmail.com`) and Instagram (`*@mail.instagram.com`), by
  their subjects:
  - LinkedIn: "<Name> started a new position", "Congratulate <Name> on starting a new position (as
    <title>) (at <company>)", "Congratulate <Name> on <N> years at <company>", "Wish <Name> a happy
    birthday", "<Name> posted", "<Name> shared a post";
  - Facebook: "<Name>'s birthday is today", "Today is <Name>'s birthday", "<Name> posted",
    "<Name> added to their story", "<Name> is going to <event>";
  - Instagram: "<Name> shared a post", "<Name> posted", "<Name> added to their story", "<Name>
    posted for the first time in a while".
- A name is attached to a person only on an exact, unique full-name match among the user's people
  (case and diacritics ignored); otherwise the email is skipped.
- Each gives a pointer: a new position (`job_change`, with title and company when the subject
  says), a work anniversary, a birthday today (`born_on`, stated by the network, trusted below the
  phone card), a post or a story (`posted`), or going to an event (`attends`). The card's **Open
  in LinkedIn** (or Facebook, Instagram) opens the network's notifications in its app or site, and
  **Open email** opens the email in `most`.

### WhatsApp statuses

- WhatsApp's own connection already receives statuses into its status chat. **WhatsApp statuses**
  reads only who posted and when from that chat; never the content.
- A status gives a `posted` pointer: a ring-style line "Posted a status" in Today's Recently and on
  the person's row for the day. **Open in WhatsApp** opens WhatsApp; `most` does not open the status
  itself, so it never sends a view receipt.

### Events from email and calendar feeds

- **Event emails** reads registration and ticket emails (Luma `*@lu.ma` and `*@luma-mail.com`,
  Eventbrite `*@eventbrite.com`, Meetup `*@meetup.com`, Partiful `*@partiful.com`) by their
  subjects ("You're registered for <event>", "Your tickets for <event>", "Registration confirmed:
  <event>", "You're going to <event>", "Order confirmation for <event>"): the user `attends` that
  event. Facebook's "<Name> is going to <event>" gives that person's `attends`.
- **Calendar feeds**: the user pastes an ICS link (Settings → Graph → Calendar feeds → Add). The
  core fetches it hourly with `If-Modified-Since`, from that host only, and reads its events of the
  coming 30 days: title, time, place, link and attendees (matched to people by email). A repeating
  event counts by its first instance. Removing a feed deletes what it gave.
- **Crossing with people.** An event is one `event` entity, keyed by its link or by its title and
  day. Its people are everyone with an `attends` claim on it, everyone attending its calendar event
  and attendees of a feed's event. Today shows each upcoming event (the coming 7 days) that the
  user or at least one shown person attends: "Web Summit · Adam is going", with its source; a
  feed's event that nobody the user knows attends is not shown.

## Today

**Today** is the feed: one screen of what is coming up with the user's people that is not a
conversation. It is calm and finite: grouped by day for the coming week, then Reconnect, with no
infinite scroll.

- **Where.** While Graph is on, the channel rail shows a **Today** entry directly below Inbox (and
  below Drafts when it shows), with a dot while Today has a card the user has not seen. Unlike the
  channels, it is a destination, not a filter: tapping it opens the Today screen. With Graph off or
  paused the entry is absent, so the rail is exactly as without Graph.
- **Sections.** *Today*, *Tomorrow*, then one section per day of the coming week (named by its
  weekday and date), each with that day's birthdays, anniversaries, events with people, in-town
  people and trips; then *Reconnect*; then *Recently*: the last 14 days' facts from text, network
  pointers and statuses, newest first. An empty section is left out. When nothing is coming up, Today says so and how Graph
  learns things.
- **Card.** Each card shows the person's merged picture and name, what is happening in one line
  ("Birthday · turns 38", "Anniversary", "Lunch with Sofia and Dave · 12:30"), the source in small
  type ("From your phone contacts"), and its actions.
- **Why do I see this?** Every card's menu opens a sheet that lists its evidence in plain words, one
  row per source: "Phone contact card 'Nadja Ford' · read 20 Nov", "Phone calendar 'Work'", "Your
  message history: 41 conversations, usually every 9 days; last 12 Jun". Disagreeing values are
  listed too.
- **Actions.** **Message** opens the person view (its composer on the default channel); an event
  card's **Open** opens the event's thread; **Dismiss** hides the card. Graph never drafts or sends
  anything. Every card also offers **Hide from Graph** for its person.
- **Seen.** Opening Today marks every card on it as seen; the rail's dot is about unseen cards
  only, never a count, and never touches unread counts.
- People in the `directory` tier (see [people.md](people.md#tiers-and-directory-identities)) and the
  user's own person are never shown. People hidden from Graph are never shown.

### Birthdays and anniversaries

- A birthday card shows on the day and in the 7 days before it, in its day's section. With the year
  known it says the age the person turns ("turns 38"); otherwise just "Birthday".
- A birthday on 29 February is shown on 28 February in years that are not leap years.
- A person with several identities shows one card; the date comes from the resolved fact.
- Dismissing a birthday card hides it for that year only.

### Events with people

- An event card shows each phone calendar event of the coming 7 days that has at least one
  attendee or organizer, other than the user, who belongs to a person shown in Today. Cancelled
  events and events the user declined are left out.
- It shows the title, the time, the place when the event has one, and the people's faces and names
  ("with Sofia and 2 others").
- **Open** opens the event's thread, as the hub row does (see
  [calendar-meetings.md](calendar-meetings.md#events-in-threads)). Today does not change when or
  how events surface in the hub.

### Reconnect

Fading relationships, found from history alone (the `history` source):

- **Sessions.** A person's messages, calls and emails in their person thread are grouped into
  conversations: a gap of more than 6 hours starts a new one. Only the last 3 years are read.
- **Rhythm** is the person's typical gap: the median gap between consecutive conversations.
- **Strength** is a decayed sum over conversations: each counts 1, or 1.5 when both sides wrote,
  halving every 90 days. Its **peak** is its highest value at any conversation.
- **Fading**: a person with at least 4 conversations whose peak is in the top fifth of everyone's
  peaks, whose current silence is at least 2.5 times their rhythm and at least 60 days, and at
  most 3 years.
- **Picks.** Reconnect shows at most 3 fading people a day. The day's picks are fixed the first
  time Today is built that day. Picks are ranked first by a **reason to write now**, then by peak:
  a birthday in the coming week, then their last message being unanswered ("Their message from 4
  Nov is unanswered"); otherwise the card says "You wrote last".
- The card says the rhythm and the silence in words ("You used to talk every 2 weeks; last 4
  months ago").
- **Actions.** **Message**; **Snooze a month** hides the person from Reconnect for 30 days; **Fine
  as it is** hides them until their silence doubles from what it was then.

### Starred and cadence

- The contact profile's About section has **Star** (or **Unstar**) and **Keep in touch**:
  Automatic, every week, 2 weeks, month, 3 months, 6 months, year, or Never. Both are the user's
  ops, kept by identity, so they follow the person through merges.
- A **starred** person counts as someone who mattered whatever their peak: they are fading once
  their silence passes 2.5 times their rhythm and 60 days, with at least 2 conversations.
- A hand-set cadence replaces the rhythm rule: the person is due once their silence passes the
  cadence, whatever their peak or number of conversations, with at least 1 conversation. Never
  keeps them out of Reconnect.
- Due people are Reconnect candidates like fading ones; a starred or hand-set person ranks above
  one found only from history.

### The Reconnect screen

The row of views at the top of Today opens **Reconnect**, with every candidate rather than the day's three:

- **Fading**: everyone fading or due, with their rhythm (or cadence), silence and reason to write.
- **Waiting on you**: people whose last message, in the last 30 days, the user has not answered,
  newest first.
- **Starred**: every starred person with their cadence and when they last talked.

Each row opens the person view, and fading rows carry Snooze a month and Fine as it is.

### Birthday notifications

- **Settings → Graph → Notify me of birthdays** is off by default. While it and Graph are on, at
  9:00 each morning (the phone's time) the core announces today's birthdays of people shown in
  Today, once per day, as one notification per person: "Nadja's birthday · turns 38". Tapping it
  opens Today.
- A dismissed birthday card is not notified. Nothing is notified at night: after 21:00 the day's
  notification is skipped.

## Moments

A **moment** is a fact about a person that has a date and is worth showing where the person
already is: today's birthday or anniversary, and (from later sources) a new job, a move, a life
event, a story or post pointer, or being in town. Moments are read from Graph when a view is drawn;
they are never items in the main store.

### Moments in threads

- The person view shows the person's moments in the timeline at their time, styled like system
  lines, not bubbles: an icon, one line ("Birthday today · turns 38") and the source in small type.
  A moment newer than the last message sits at the bottom, just above the composer.
- Tapping a moment opens Why do I see this?; its menu offers **Dismiss** and, for an inferred
  fact, **Confirm** and **Not right** (see [Facts from text](plan/graph.md#6-reading-text-on-the-device)
  once that source exists).

### Inbox lifts and the Moments filter

- Only two kinds **lift** a person's row in the hub: their birthday today, and their being in town
  (see [plan/graph.md](plan/graph.md#8-nearby) for Nearby). A lifted row moves up to just below the
  pinned rows and shows the moment ("Birthday today") as a line above its preview, with a small
  mark. It never gets an unread count and its unread state is unchanged.
- A row lifts at most once per person per day, and never when it is muted or archived, or the
  person is in the `directory` tier or hidden from Graph. People with no thread get no row.
- Lifts follow the active profile: they only reorder rows the hub already shows.
- The hub's filter chips gain **Moments** while Graph is on: it shows only the threads whose person
  has a moment today.
- With Graph off, the hub has no lifts, no moment lines and no Moments chip.

## Places

**Places** answers "who lives in Lisbon" from the addresses on contact cards (`lives_at`). It opens
from the row of views at the top of Today.

- People are grouped by **city** as written on their card, with its country; the same city written
  with different case or spacing is one place. A place's row shows the city, the country, how many
  people live there and a few faces; places are sorted by that count, then by name.
- An address with no city is grouped under its country alone; one with neither is not placed.
- Tapping a place lists its people, each with the address and its source; tapping a person opens
  their contact profile.
- A search field filters places by city, region or country ("Portugal" lists every Portuguese
  city).
- People are shown under the same rules as Today: never the user's own person, `directory`-tier
  people or people hidden from Graph. A person with addresses in several cities is listed in each.
- Each place is matched to the on-device [gazetteer](#the-gazetteer) and, when it matches, gets
  coordinates: those places are drawn on the [Map](#map).

### The gazetteer

- Graph carries an on-device gazetteer built from GeoNames `cities15000` (every place with at least
  15,000 people, about 34,000 places; CC-BY 4.0, credited in `deliverable/NOTICE` and pinned in
  `deliverable/deps.lock`): each place's name, Latin-script alternate names (so "Lisboa" and "Wien"
  match), coordinates, country, region and population, and the country names and codes.
- **Matching a city.** The city, folded (case, spacing and diacritics ignored), is looked up among
  names and alternate names; with a country written on the card (its name, or its two- or
  three-letter code) only places in that country count; the most populous match wins. A free-text
  place, such as a calendar event's location, is tried part by part from its last comma-separated
  part to its first.
- **Coordinates to a city.** A point is matched to the nearest gazetteer place within 50 km.
- Geocoding never leaves the device. A city the gazetteer does not know stays in Places by name,
  without a pin.

### Map

- **Places** has a **Map** view beside its list: one bubble per matched city at its coordinates,
  sized by how many people live there, with the count. Tapping a bubble selects that city's people
  in the list below the map. Pinch and drag move the map.
- The map draws OpenStreetMap raster tiles the way location messages do (see
  [chat-networks.md](chat-networks.md#maps)): tiles only for what is on screen, cached, with the
  attribution shown. The tile request carries only the tile's coordinates, never who is there.
- With no matched city, the map says so and the list is shown.

## Nearby

**Nearby** answers "who is in this city" and notices people coming to town. It is opt-in and
city-level only.

- **Your city.** Nearby opens from the row of views at the top of Today. The first time, it asks for **your city**:
  typed and matched to the gazetteer, or **Use my location**, which asks the phone once for its
  location (coarse is enough), matches it to the nearest gazetteer city and keeps only that city.
  Coordinates are never stored. The city can be changed or cleared at any time; `most` never asks
  for location in the background and never shares it.
- **Who is here.** People who live in your city (their card address), sorted by name, and people
  whose city is within 100 km ("near Bratislava"), each with the address's source.
- **In town.** A person is **in town** when a phone calendar event in the coming 7 days (or now)
  has them as an attendee or organizer and a location that matches your city, while their home (a
  card address) is elsewhere. The card says when and where it learned it: "In Bratislava on
  Thursday · from your phone calendar". Today shows it in its day, the person's thread shows it as
  a moment, and on the day itself it **lifts** their hub row (see
  [Inbox lifts](#inbox-lifts-and-the-moments-filter)).
- **Your trips.** A calendar event of yours in the coming 7 days whose location matches a city
  other than yours is a **trip**: Today shows "Lisbon on Friday: Sofia and 2 others live there",
  listing the people whose home is there or within 100 km.
- The Graph source **Your city** (`nearby`) holds the chosen city; forgetting it clears the city.
  It contacts nothing.

## Connections

Graph links the user's people to each other from what `most` already holds. A link is an **edge**
between two persons, with its kinds, a weight and the evidence behind it. Edges are computed from
the main store and Graph's claims when asked for and kept in memory for an hour; nothing about them
is sent anywhere.

### Edge kinds

| Kind | From | Weight |
|---|---|---|
| `group` | Both are members of the same group chat with at most 50 members | 1 for a group of 3, falling with size (2 ÷ log₂ of the member count) |
| `thread` | Both were addressed together on an email (from, to or cc, at most 20 people on it) | 0.5 per email, at most 3 |
| `meeting` | Both attend the same phone calendar event | 1 per event, at most 4 |
| `org` | Both work at the same `org` (card company) | 1.5 |
| `introduced` | An email whose subject is an introduction ("Intro", "Introduction", "Introducing", "Meet …", "Connecting you", Slovak "Zoznámenie", "Predstavujem") names both | 1 |

- Only persons in the `engaged` or `card` tier count, never the user, people hidden from Graph, or
  group chats the user archived. A pair's weight is the sum over its kinds.
- Each edge keeps up to 5 named pieces of evidence per kind (the group's title, the email's subject,
  the event's title, the org's name), so **how they know each other** can be said in words.

### On the profile

The contact profile's About section gains **Connections**: the person's strongest links, up to 12,
each with the other person's picture and name and a line saying how ("3 groups: Fords, Climbing ·
2 meetings · both at Stripe"). Tapping one opens Why do I see this? with every piece of evidence;
the person's own row opens their profile.

### Circles

- **Circles** opens from the row of views at the top of Today. Circles are clusters of people who
  are linked to each other, found by greedy modularity merging over the weighted edges, run in a fixed
  order so the result is the same every time for the same data. Circles of fewer than 3 people
  are not shown.
- A circle is named after what most of its links share: the group chat that links the most of its
  members, else their most common employer, else their most common city, else "<first member>'s
  circle". It lists its members, strongest first.
- **Bridges** are people with links into two or more circles; Circles lists them with the circles
  they connect.
- **Who do I know at…** searches employers (card companies), cities (Places) and group chat
  titles: "Stripe" lists everyone at Stripe, "Lisbon" everyone who lives there, "Climbing" every
  member of a group chat with that in its name, each with the reason.
- Circles are suggestions, not structure: nothing in chat changes, and a person can show up in a
  circle and as a bridge.

## Profile

While Graph is on, the contact profile (see [views.md](views.md#contact-profile)) shows an
**About** section under its header with the person's facts: birthday (with the age when the year is
known), anniversaries and other dates, work (title and company) and addresses. Each row names its
source in small type; tapping it opens Why do I see this?, which also lists disagreeing values
("Says 15 March"). With Graph off or paused, or the person hidden from Graph, the section is absent.

## Privacy

- Graph's data about other people lives only in `graph.db`, is never logged (the log never
  holds names, dates or addresses from Graph), is never sent anywhere, and is deleted whole with
  **Delete Graph's data**, per source with **Forget**, or per person with **Hide from Graph**.
- Graph keeps no track of where anyone is and polls no presence or last-seen.
- Graph adds no request to any network. It reads only the main store and what the platform hands
  it from device sources the user already turned on.
