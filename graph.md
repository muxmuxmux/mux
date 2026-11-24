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
| **Conversation rhythm** (`history`) | Your messages and mail | When the user and each person talked, and who wrote last. It reads times and directions only, never message text | Fading and reconnect | Nothing | On |

- Each source has its own switch under the main one. A source that is switched off is not read and
  its cards do not show; what it already gave is kept until the user forgets it.
- **Forget what was learned from…** a source deletes its observations, the claims they supported,
  and the card states of its signals.
- Reading message **text** for facts ("I started at Stripe", "I'll be in Lisbon") is a later
  source with its own switch (see [plan/graph.md](plan/graph.md#6-reading-text-on-the-device)).
  Nothing in Graph reads message text today.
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

## Today

**Today** is the feed: one screen of what is coming up with the user's people that is not a
conversation. It is calm and finite: grouped by day for the coming week, then Reconnect, with no
infinite scroll.

- **Where.** While Graph is on, the channel rail shows a **Today** entry directly below Inbox (and
  below Drafts when it shows), with a dot while Today has a card the user has not seen. Unlike the
  channels, it is a destination, not a filter: tapping it opens the Today screen. With Graph off or
  paused the entry is absent, so the rail is exactly as without Graph.
- **Sections.** *Today*, *Tomorrow*, then one section per day of the coming week (named by its
  weekday and date), each with that day's birthdays, anniversaries and events with people; then
  *Reconnect*. An empty day is left out. When nothing is coming up, Today says so and how Graph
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

## Places

**Places** answers "who lives in Lisbon" from the addresses on contact cards (`lives_at`). It opens
from the Today screen's top bar.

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
- Nothing is geocoded and no map is drawn yet: placing people on a map needs an on-device
  gazetteer (see [plan/graph.md](plan/graph.md#36-where-people-are)), which is a later step.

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
