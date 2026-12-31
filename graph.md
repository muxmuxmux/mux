# Graph

**Graph** is an optional layer over [people.md](people.md). It collects facts about the user's
people (birthdays, anniversaries, where they live, where they work, their stories and statuses,
their life events), the source of every fact, and how people are connected. It shows all of it where
the person already is: on their contact profile, in their thread and on their hub row, plus a
birthday notification on the day, a world map in the channel rail, and people found by city, employer,
group and circle in hub search. Graph is P1 at the user's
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
5. **No scraping.** Graph reads only what already reaches `mux` through a connection or a device
   source the user turned on. For a network where bringing content in is risky (Instagram,
   Facebook, LinkedIn, X), a later source may record only *that* something exists, who it is
   about, when, where it learned it, and a link that opens the network's own app (a **pointer**).
   It never downloads, caches or re-renders a story, post, video or guest list.

## On and off

Graph has three states, set in **Settings → Graph**:

| State | What runs | What shows | Graph's data |
|---|---|---|---|
| **On** (default) | The enabled sources | Everything below | Kept current |
| **Paused** | Nothing | Nothing but the Graph settings | Kept as it was |
| **Off** | Nothing | Nothing; the app is exactly as without Graph | None: `graph.db` does not exist |

- Graph is on by default, with every source on (the user's decision) except **Find exact
  addresses on the map**, which sends contacts' addresses to the phone's geocoder and so waits
  for the user's yes (see [Exact addresses](#exact-addresses)): it starts the first time the core
  runs. Settings → Graph says what each source reads and which hosts it contacts.
- A source's switch is stored only when the user flips it; a source with no stored switch has its
  default, on for every source but exact addresses. So a source added in a later version is on in
  an install whose Graph already ran.
- Turning it off asks one question: **Keep Graph's data** (paused; turning it on again catches up)
  or **Delete Graph's data** (off; the file is deleted).
- **Delete Graph's data** is also a button of its own while Graph is on or paused. It deletes
  `graph.db` and turns Graph off.
- Off is remembered by a small marker file, `graph.disabled`, beside `most.db`, so an off Graph
  stays off; without the marker and without `graph.db`, the core turns Graph on. An install that
  had no `graph.db` before this default (Graph was never on, or its data was deleted) is turned on
  once, since the two cannot be told apart.
- While Graph is off or paused, contact sources hand it nothing: the core discards the extra card
  fields (see [contacts.md](contacts.md)), and no Graph source reads anything.
- Turning Graph on asks the platform to read the phone's contacts again, so card facts arrive at
  once instead of at the next address-book change.

### How the separation is kept

- **Its own database.** Graph lives in `graph.db` beside `most.db` in the app's data directory (see
  [data-model.md](data-model.md#graph-database)). Its state (on or paused) is stored in that file;
  "off" is the file's absence plus the `graph.disabled` marker, and deleting the file is a complete
  off.
- **One-way dependency.** The `graph` component reads the main store; nothing in `store`, `people`,
  `localmx`, the sources or the chat API reads `graph.db` or asks Graph anything to decide what
  they do.
- **Graph never writes into chat data.** The profile's sections, moments and lifts are rendered from
  Graph and the main store when asked for. Nothing Graph makes is an item, conversation or identity in `most.db`.
- **Names, not row IDs.** Graph names a human by an identity's `(network, native_id)` and an item
  by its native ID, never by a local row ID, so a merge, a split or a store rebuild never
  invalidates Graph, and Graph follows people across merges the way their messages do.
- **Tested as such.** A test turns Graph off and checks that a contacts sync creates no `graph.db`;
  it then turns Graph on, deletes `graph.db` under it, and checks that the hub, search and merging
  still answer, and that Graph reports itself off.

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
   clock, and shown where the person is: a moment, a lift, a life event or a notification.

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

People the user hid or blocked in mux (see
[people.md](people.md#hiding-blocking-and-forgetting)) are left out of Graph, Map, stories,
Keep in touch and Compare people the same way, from the main store's person marks, while the mark
lasts. Forget deletes the observations and links of the identities it removes.
- `signal`: the state of one signal: dismissed, snoozed until a time, or "fine as it is" (see
  [Keep in touch](#keep-in-touch)).
- `star` and `unstar`: **Star** a person (see [Keep in touch](#keep-in-touch)).
- `cadence`: the person's hand-set **Keep in touch** cadence in days, `0` for automatic or `-1`
  for never.
- `manual_connection`: add, edit or remove a local relationship in its active profile. Each end
  records the selected person's identity anchors. A relationship is shown only while the
  recorded anchors still resolve unambiguously to two distinct, visible people in that profile.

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

Every source built so far is green: local or sanctioned, and adding no account risk. Every source
is on by default except **Find exact addresses on the map**, which waits for the user's yes; each
has its own switch. The only hosts Graph contacts are Telegram's (through the connection the
Telegram account already holds), GitHub's (`api.github.com` and `avatars.githubusercontent.com`,
through the token the GitHub account already holds), the ICS feeds the user adds, map tiles, and,
only while exact addresses are on, the phone's geocoder.

| Source | Group | Reads | Gives | Needs | Default |
|---|---|---|---|---|---|
| **Phone contacts** (`androidcontacts`) | Contacts and calendar | The birthday, anniversary and other dates, postal addresses, company and job title on each phone contact card | `born_on`, `anniversary_on`, `lives_at`, `works_at` claims | Phone contacts on (see [contacts.md](contacts.md)) | On |
| **Phone calendar** (`calendar`) | Contacts and calendar | The events `mux` already holds from the phone calendar, and their attendees | Upcoming events with people | Phone calendar on (see [calendar-meetings.md](calendar-meetings.md)) | On |
| **Find exact addresses on the map** (`geocode`) | Location | The street addresses on phone contact cards (the address text only), each sent once to the phone's geocoder (see [Exact addresses](#exact-addresses)) | People at their own address on the Map's closer zooms | **Android's Geocoder** (Google, through Google Play services) | Off, asked once |
| **Your city** (`nearby`) | Location | The city you set (Settings → Graph), typed or from one on-demand coarse location read | In town, trips | Nothing, or location once when you tap Use my location | On |
| **Account data exports** (`file_exports`) | Contacts and calendar | LinkedIn connection dates and work details, Facebook friendship dates and Instagram follow dates from file imports | Sourced profile About facts | Nothing | On |
| **Facts from your messages** (`text.messages`) | Your messages and mail | The text of 1:1 and small-group (up to 10 people) messages people send you, read by on-device rules | Moves, new jobs, engagements and weddings, birthdays | Nothing | On |
| **Facts from your emails** (`text.email`) | Your messages and mail | The subject and text of emails people send you, read by the same rules | The same | Nothing | On |
| **Network emails** (`mail.networks`) | Network emails and notifications | The emails LinkedIn, Facebook and Instagram send you, already in Gmail, read by their templates | Pointers: new positions, work anniversaries, birthdays, posts and stories | Nothing | On |
| **WhatsApp statuses** (`wa.status`) | Stories and statuses | The statuses the WhatsApp connection already receives into its status chat: text, photos and videos | The person's current statuses on their profile | Nothing | On |
| **Messenger and Facebook stories** (`fb.stories`) | Stories and statuses | The active tray and any Note text returned there | Stories and Notes in the person viewer | **Facebook**, through the linked Messenger account | On |
| **Instagram stories and Notes** (`ig.stories`) | Stories and statuses | The active tray and available inbox Notes from the linked account | Stories and Notes in the person viewer | **Instagram**, through the logged-in account | On |
| **Telegram stories** (`tg.stories`) | Stories and statuses | The active stories of the user's Telegram contacts, through the Telegram connection (`stories.getAllStories`), at most every 45 minutes; their photos and videos are downloaded into the blob store | The person's current stories on their profile | **Telegram**, through the logged-in account | On |
| **Telegram birthdays** (`tg.birthdays`) | Contacts and calendar | Contacts' birthdays as Telegram shares them (`contacts.getBirthdays`), at most every 7 hours | `born_on` claims | **Telegram**, through the logged-in account | On |
| **Event emails** (`mail.events`) | Event feeds | Registration and ticket emails from Luma, Eventbrite, Meetup and Partiful already in Gmail, and the invitations of Facebook events | Events you are going to, and who else is | Nothing | On |
| **Calendar feeds** (`ics`) | Event feeds | The ICS feeds you subscribe to by pasting their link (a Luma calendar, a Meetup group) | Events with the people who attend them | **The feed's host**, hourly, only for feeds you added | On |
| **Google Photos** (`gphotos`) | Photos | The photo index of the Google Photos exports you imported: when each photo was taken, its city and the names you gave the people in it (see [google-photos.md](google-photos.md)) | Photo links, places together, known since, last seen together | A Google Photos export imported | On |
| **GitHub people** (`github.people`) | Contacts and calendar | Exact activity already saved for each account's issues and pull requests, with a paced profile read for verified participants (see [GitHub](github.md#people-from-github)) | Shared participants and `gh_thread` links | **GitHub**, through a signed-in account | On |
| **Places from phone numbers** (`location.phones`) | Location | The phone numbers `mux` already holds for people: their country code and, for North American numbers, the area code and prefix, looked up in libphonenumber's offline data | Guesses of the country, region or city people live in (see [Where people live](#where-people-live)) | Nothing | On |
| **Shared locations** (`location.shared`) | Location | The live and static locations people sent the user in chats in the last 2 years | Cities people are often in | Nothing | On |
| **Places on profiles** (`location.profiles`) | Location | The location a LinkedIn identity carries, when a connector or import holds one (GitHub's location belongs to GitHub people) | Cities people live in | Nothing | On |
| **Email signatures** (`mail.signatures`) | Your messages and mail | The city or street address in the signatures of emails people send you, as read on the device by Email signatures (see [email.md](email.md#signatures)) | Where people live or work (see [Where people live](#where-people-live)) | Email signatures on | On |
| **Conversation rhythm** (`history`) | Your messages and mail | When the user and each person talked, and who wrote last. It reads times and directions only, never message text | Fading and reconnect | Nothing | On |

- Each source has its own switch under the main one. A source that is switched off is not read and
  its cards do not show; what it already gave is kept until the user forgets it. Switching off
  **Phone calendar** also hides meeting links derived from synced events and Graph history.
- **Forget what was learned from…** a source deletes its observations, the claims they supported,
  and the card states of its signals.
- Reading message and email **text** for facts is on by default, with one switch per source (see
  [Facts from text](#facts-from-text)).
- A source that would contact a host (ICS feeds, a geocoder) must list it in the registry before it
  is built, and it is shown under the source in the settings screen.

### Card facts

- Each phone contact card is one observation per distinct set of fields, with `source_ref`
  `androidcontacts/device/<lookup key>`, the card's identity. A sync that finds the same fields
  adds nothing.
- A card's **birthday** gives a `born_on` claim with the month, the day and, when the card has one,
  the year. Android writes a yearless date as `--MM-DD`. mux also reads day-month-year dates
  with periods, dates with English month names, and slash dates when the day and month can be
  distinguished without guessing.
- A card's **anniversary** gives an `anniversary_on` claim; other dated events (custom labels) give
  an `anniversary_on` claim with their label as a qualifier.
- A card's **postal address** gives a `lives_at` claim with the formatted address, city, region
  and country as written on the card. It is geocoded only while exact addresses are on (see
  [Exact addresses](#exact-addresses)).
- A card's **company** gives a `works_at` claim with an `org` entity and the job title.
- Each **label** on a card (a contact group the user made, such as "Family") gives a `labelled`
  claim with the label's name.
- Every card claim is `stated`, with confidence 1.

## Facts from file imports

With **Account data exports** enabled, the About section shows sourced Facebook friendship dates,
Instagram follow dates, and LinkedIn connection dates, company and position. These facts come from the current
[import](data-exports.md). The import's **Forget** action removes the data that supports the facts.

## Facts from text

On-device rules read what people tell the user. **Facts from your messages** and **Facts from your
emails** are on by default, each with its own switch. No cloud model is used; the rules are English
and Slovak pattern tables in the core.

- **What is read.** Messages a person sends the user in a 1:1 chat or a group of at most 10
  people, and emails a person sends the user. The user's own messages are read only for birthday
  wishes. Each item is read once, as it arrives, and history is read back once (the last 3 years,
  a few thousand items at a time in the background). A failed source keeps its cursor for the next
  pass. The other enabled sources continue and publish the facts they found.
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
  evidence ("She wrote it on WhatsApp · 2 Dec"), confidence 0.6. It shows in the profile's
  **Life events**, as a moment in the person's thread at the message's time, and for 7 days as a
  line on the person's hub row (never a lift). A card-stated fact always wins over an inferred one.
- **Confirm or Not right.** Each such moment and life event offers **Confirm** (the claim becomes
  certain) and **Not right** (it is rejected, and the same item never gives it again). Both are the
  user's ops.
- Sensitive life events (job loss, illness, bereavement) are not looked for.

## Network emails, statuses and events

Network emails and event emails are **pointers**: Graph records that something happened, about
whom, when and where it learned it, and a link that opens the network's own app; it never fetches
the post or page. WhatsApp statuses and Telegram stories are **content**: they already reach `mux`
through a connection it holds, and the profile plays them.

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
  phone card), a post or a story (`posted`), or going to an event (`attends`). Its life event's
  **Open in LinkedIn** (or Facebook, Instagram) opens the network's notifications in its app or
  site, and **Open email** opens the email in `mux`.

### WhatsApp statuses

- Only the exact WhatsApp `status@broadcast` portal supplies these stories. Already received text,
  photos and videos belong to the person of the verified poster identity for 24 hours. A status
  feed has no chat row, search result, unread badge or message notification. Other broadcast and
  group chats keep their regular chat behavior.
- WhatsApp's separate About profile field can show in the chat header (see
  [WhatsApp status and About](chat-networks.md#whatsapp-status-and-about)).
- A story shared in a message remains part of its chat and a network email stays a pointer.

### Messenger and Facebook stories

The Messenger and Facebook Stories source uses the existing linked Messenger account when its
account switch and Graph source are on. Graph settings preserve an explicit off choice. A background
refresh starts after one minute of eligibility and then runs at most hourly.
Each refresh reads the provider's tray once. The viewer loads media from
each story's exact tray bucket and item. Mux retains the provider's expiry and seen
state. Opening a loaded story sends one provider seen receipt under the
same privacy settings as WhatsApp and Telegram. Incognito keeps automatic
viewing local. An explicit **Mark seen** uses the same receipt rules.
A challenge stops
further story reads for that account. Rate limits defer tray and media reads.

Mux associates tray authors with their Messenger identity and displays Notes
when the provider returns text for a Note card. Stories appear in the person
viewer. Tray authors without conversations gain no sending route.

### Instagram stories and Notes

The Instagram account's **Stories** switch shows this warning before activation.
**Experimental, this is known to cause temporary account suspension.**

The Instagram source uses the existing linked Instagram login when its account switch and Graph
source are on. Turning either off is remembered across restarts and updates. It reads
the active tray on the first allowed background poll at least one minute after
the linked account is first eligible, then at most once per hour. Foregrounding
Mux can refresh a tray at least 30 minutes after its last attempt. An explicit
refresh can do so after five minutes. The triggers share the same account-specific
attempt marker, and overlapping refreshes do not queue more reads. On upgrade, an older
refresh marker may record scheduling alone. The first background refresh can
use the shorter delay once, at least five minutes after that marker. A story can load its media on demand
through the same login. Only active items from the provider tray and inbox
appear on the corresponding person's story viewer. When a tray author has no
known chat identity, Mux creates an Instagram profile from the provider user
ID without offering a chat route. Normal person grouping rules apply. Mux keeps the provider's
expiry and combines the provider seen state with local viewing. When a story is presented, Mux marks it seen through the receiving Instagram account
only if Incognito permits it. Each item gets one receipt attempt.

The Notes inbox lookup reads the audience Instagram returned for that login. It
runs after a successful tray read, at most once per hour per account even if the
tray refreshes sooner.
Mux skips unsupported or expired items and leaves cached Notes to expire if
the session cannot read them. A challenge or checkpoint stops refreshes
for that login. A bare redirect or refusal without a challenge defers story
reads for a day. Rate-limit responses defer further requests for at least a day
and honor any longer Retry-After for the tray, Notes, media metadata or CDN.
Mux does not schedule a retry when the deferral ends. Story media loads when
the viewer opens the item and the account is eligible. Mux starts at most one
media read every three seconds for that account and waits at least 30 seconds
before attempting the same item again. Concurrent opens of the same active item
share a read. Moving to another story cancels the previous load and lets the new
selection wait for the remaining account spacing once. The viewer keeps cached media available
during delays and allows an explicit retry if an active item could not load. If a tray placeholder
has already been replaced or expired, the viewer uses the refreshed list rather than retrying the
old entry. If a media
rendition cannot be used, Mux can try another advertised rendition of the same
item and media type. It considers at most three distinct nonempty URLs under one
20-second download deadline, stops on a rate limit, and accepts only approved CDN
URLs and media within the download size limit. The request
contracts are source-backed by maintained open-source clients and have yet to
be verified live with the linked mux login.

### Signal stories

The receiving Signal account supplies personal stories to their authors’ entries.
Group stories appear under the group conversation’s own entry in the stories strip
while the linked account is a member. The viewer identifies the author of each
group story. Both scopes expire 24 hours after the original send and use the active
profile’s accounts. Opening a story may send a viewed receipt only with Signal
story view receipts enabled and Incognito off.

### Telegram stories and birthdays

- **Telegram stories** asks Telegram, through the connection the Telegram account already holds,
  for the active stories of the user's contacts (`stories.getAllStories`), at most every 45
  minutes and only while Graph and the source are on. One fetch reads at most 3 pages of that list
  and makes no directory-wide per-contact calls. Push and polling both exclude channel and
  group stories. A partial result preserves active stories it did
  not cover. An explicit deletion removes that story. A complete result reconciles missing stories.
  Photos or videos without cached media can be retried on the next poll (at most 20 MB each, at
  most 10 downloads per fetch). Updates to story metadata preserve cached media until a replacement
  is available. An active story stub can be opened and loaded with one explicit **Load story**
  action, using only its known account, author and story ID. This lookup shares Telegram's flood
  backoff and never sends a view receipt. A story is dropped when it expires.
- The existing Telegram connection also delivers story additions, edits and deletions in update
  order for the receiving account. Push stores metadata without fetching media. The bounded poll
  and the existing **Load story** action supply media. A poll or explicit load that overlaps a
  story update leaves the newer push state in place.
- Telegram's read updates and story lists advance the local seen state through the provider's
  latest read story ID for that account and author. Applying this state does not send a receipt,
  including in Incognito.
- **Telegram birthdays** asks for the contacts' birthdays (`contacts.getBirthdays`, one call) at
  most every 7 hours, as Telegram recommends; each gives a `born_on` claim (with the year when
  shared), trusted below the phone card.
- Listing stories does not mark them seen. The viewer calls `stories.readStories` when it shows
  a story normally or the user taps **Mark seen** in Incognito.
- **Spacing that survives restarts.** When each fetch may next run is kept in `graph.db` per
  account, and recorded before the call is made, so starting the app, a crash or a restart never
  causes a fetch: one runs only once its spacing (45 minutes, 7 hours) has passed since the last
  attempt. The first time Graph sees an account (a fresh install, or an install from before this
  rule), its first fetches wait an hour.
- **FLOOD_WAIT.** When Telegram answers a Graph call with FLOOD_WAIT, Graph keeps a "not before"
  time in `graph.db` of 1.5 times the asked wait and makes no Graph call to Telegram for any
  account until then, logging it once. Chats and the Telegram connection itself are not affected.
- Each fetch is bounded (3 minutes for stories, 45 seconds per story file, 1 minute for
  birthdays), so a stuck call never stops the next one, and each writes one log line with its
  counts (stories, people, media, list calls, downloads, birthdays), never names.

### Events from email and calendar feeds

- **Event emails** reads registration and ticket emails (Luma `*@lu.ma` and `*@luma-mail.com`,
  Eventbrite `*@eventbrite.com`, Meetup `*@meetup.com`, Partiful `*@partiful.com`) by their
  subjects ("You're registered for <event>", "Your tickets for <event>", "Registration confirmed:
  <event>", "You're going to <event>", "Order confirmation for <event>"): the user `attends` that
  event. Facebook's "<Name> is going to <event>" gives that person's `attends`.
- **Calendar feeds**: the user pastes an ICS link (Settings → Graph → Calendar feeds → Add). The
  core fetches it hourly with `If-Modified-Since`, from that host only, and reads its events of the
  coming 30 days: title, time, place, link and attendees. The hourly fetch is a poll
  ([battery.md](battery.md#polls)): it runs at the passes the wake policy allows, and a new feed is
  fetched when it is added. The day's first fetch reads the whole feed again, so an event the 30 days
  have just reached is read from a feed that did not change. A redirect to another host is not
  followed: the feed shows the link it was sent to, which the user can add instead. A time without a
  zone, or in a zone the phone does not know, is read in the phone's zone. An attendee email matches saved email
  identities and contact-card addresses when they resolve to a single person. A repeating event
  counts by its first instance. A cancelled event is left out, and an event that two feeds list is
  one event. Removing a feed deletes what it gave. After **Forget what was learned from**
  Calendar feeds, the next hourly fetch reads each whole feed again.
- **Crossing with people.** An event is one `event` entity, keyed by its link or by its title and
  day. Its people are everyone with an `attends` claim on it, everyone attending its calendar event
  and attendees of a feed's event. Each upcoming event (the coming 7 days) that a person attends is
  in that person's life events on their profile ("Going to Web Summit · Thursday"), with its
  source; a feed's event that nobody the user knows attends is not shown.

## On the profile

Graph has no feed of its own. What it knows about a person shows on their contact profile (see
[views.md](views.md#sections)) while Graph is on. The stories strip sits under the name. The
connections graph follows the header actions. The profile's About section shows facts, Life events and Keep in touch.
Recent places together shows the map preview and the places together. With Graph off or paused, or the person hidden from Graph, these
sections are hidden.

- People in the `directory` tier (see [people.md](people.md#tiers-and-directory-identities)) and
  the user's own person get no Graph sections, except About on the user's own profile. A person
  with a Google Photos name is the exception: it gets them, merged or not; so is a GitHub
  participant in an issue or pull request the account user took part in (see
  [github.md](github.md#who-becomes-an-identity)).

### Stories and statuses

- **Stories** starts off for each WhatsApp, Messenger, Instagram, Telegram and Signal account,
  including existing accounts. Turning it on in the account settings makes that account eligible
  within the existing Graph source, profile and pacing rules. Turning it off hides cached items for
  that account and stops Mux’s story-specific fetches and receipts. Providers can still push story
  events over their chat connection. Mux keeps that connection available for chats and ignores
  pushed stories while the switch is off. The WhatsApp bridge may process media attached to a
  pushed status before Mux can discard it. Other account data and cached stories keep their normal
  retention rules.
- A person's unexpired stories span the enabled sources and opted-in accounts in the active profile
  while Graph is on. The profile shows a
  ring and one thumbnail per story, oldest first, with its source glyph and time. New stories get
  a bright ring and viewed stories stay available on the profile until they expire.
- Opening the app or returning it to the foreground requests a refresh of the polled story trays,
  currently Instagram and Messenger/Facebook. Instagram uses the 30-minute foreground interval
  described above. Messenger/Facebook reads at most once per five minutes. Neither bypasses a
  rate-limit deferral or a challenge stop. When the
  account's connection is not ready yet, the refresh waits and runs once it connects. New stories
  appear when a tray answers. Telegram stories keep their own 45-minute spacing and are not
  read on open.
- Discord friend status appears on the contact and chat profile. The unfiltered hub can show a
  recent Discord or LINE status preview when Graph is on. The strip preview carries only the
  custom text and emoji or the playing, listening or streaming activity. It never shows online,
  idle, do not disturb or offline as a status. Its tile opens the contact profile and has no
  provider read receipt. If the person has an active story, the story keeps its viewer shortcut.
- The unfiltered hub shows active stories posted in the last 24 hours directly on matching
  person pins. Every other person with such a story or WhatsApp Status gets a story tile. Slack,
  Discord, LINE and GitHub custom statuses get status tiles after the stories. The order follows
  [Pinning](views.md#pinning): stories round-robin across networks, newest first within each
  network. A story outranks a status for the same person, and the preview names the network of
  that newest story. A provider's earlier expiry
  or deletion still removes its story. Viewed state only dims the ring. WhatsApp About remains a
  separate profile field. Slack custom status comes from existing one-to-one DMs on the active
  profile’s Slack accounts and has no provider seen receipt. GitHub status comes from the active
  profile's GitHub accounts while the GitHub people source is on, counts as posted at GitHub's
  update time, and has no provider seen receipt (see [github.md](github.md#profiles-and-pictures)). A tile or ring opens the viewer at the
  first unviewed story. A preview or thumbnail opens its exact story. Tapping the author's name in
  the viewer's header closes the viewer and opens the chat with that person (see
  [views.md](views.md#story-viewer-header)).
- The viewer plays a person's stories in order. One bar per story along the top fills as it
  plays: a video's bar follows its playback position and length, and a photo or text story
  shows for five seconds. A video that is still loading does not move its bar. When a story
  ends, the viewer moves to that person's next story. After their last story, a viewer opened
  from the hub's strip continues with the next person in the strip's order (new story tiles, then statuses,
  then viewed story tiles; a pinned person's pin opens their chat, so pins are not part of it)
  and closes after the last one. Opened from a
  profile, a chat or a single person's ring, it closes after that person's last story.
- Tapping the right side moves to the next story and tapping the left side to the previous
  one. From an author's first story, Previous opens the last available story of the previous
  author in the strip. From the last story, Next opens the next author as usual. The arrow buttons
  do the same as taps. Swiping left or right moves between authors with the same entry points.
  Authors whose stories are no longer available are skipped. Holding pauses the story and its
  bar until release. Swiping down, the close button and system Back close the viewer.
  Each story shown marks itself viewed and can send its receipt under the rules below.
- The unfiltered hub appends current Steam game activity after pinned chats and recent stories.
  A tile names the friend and shows **Playing <game>** or **In game** while Steam supplies an app
  ID without a title. Tap the tile to open the contact profile. It disappears when the friend
  stops playing or the connected account can no longer see the activity.
- The viewer plays cached photos and videos or shows text and captions. While a story is open,
  it prepares local media for the next story, including the next author's entry story, and for
  the preceding story. It prepares photos for display and resolves the local files for videos.
  The viewer can fetch the next Messenger item's media through its existing read, within that
  account's spacing and backoff. Instagram makes a provider media read only for the current
  item. Local preparation for cached neighboring items continues on both networks. The viewer
  automatically loads the selected story if its media is missing, including Telegram stubs,
  and offers **Retry** if the load fails or the feed does not update. Moving to another story
  cancels the previous selection. Closing the viewer, leaving the foreground or changing
  profiles cancels the selected load and prefetch.
  The viewer distinguishes loading from unavailable media and keeps the original caption visible
  when playback fails. Returning to the foreground restores the current video's playback surface. On Android the story viewer
  draws video into its own view, so playback does not wait for a separate window surface. A
  video counts as shown after
  the active viewer renders a frame or its playback position advances. While a video is starting,
  the viewer shows that it is loading. When no frame arrives within ten seconds and the player
  reports no error, it restarts the player once. It shows the video as unavailable only after a
  player error or a second silent start. For active story videos on Android, failure diagnostics
  record only media classes, a file size bucket, cache and playback stages, and native player
  error codes when available. Showing a story updates its local viewed state and sends the
  supported read receipt in normal viewing.
  Global Incognito and **Always view stories in Incognito** both keep the view local. In those
  modes the viewer offers **Mark seen on WhatsApp** or **Mark seen on Telegram** where supported.
  A later normal reopen can send a receipt for a story previously viewed only in Incognito.
  The viewer never sends a receipt for a preloaded or unopened story. Source expiry and deletions
  apply to the viewer, rings and tiles. Telegram marks the author's stories through the selected
  post, as defined by its provider API.
- **Mark seen on WhatsApp** uses the account and status that received the post. It honors the
  account's read-receipt setting. With receipts off, the request is private to that account. The
  viewer distinguishes a submitted request from one it cannot confirm, and explains when the
  connection or privacy setting cannot be verified. A receipt attempt is recorded separately
  from local viewing and is not repeated after an uncertain send.

### About

About shows the person's birthday (with the age when the year is known), anniversaries and other
dates. Work shows title and company. Recent places together shows cities and addresses. Tapping a
row's source opens its evidence and disagreeing values ("Says 15 March"). A city row has
**On the map**, which opens the [Map](#map) centred on that city. The **Lives in** row is where
the person lives as [Where people live](#where-people-live) combines it, with its tier and source;
tapping it opens the location picker.

Confirmed Steam friends also appear in the Graph’s Steam network without a conversation. This eligibility follows the account’s current friend provenance. Removing that relation leaves existing chats and other network links intact. The contact profile shows [current Steam friend activity](steam.md#steam-friends-chat) beside the stories and statuses strip.

### From Google Photos

While the **Google Photos** source is on, Photos and Recent places together show what the photo index (see
[google-photos.md](google-photos.md)) says about the person, from the photos their Google Photos
identity is tagged in. It is computed from the main store when the profile is drawn; nothing is
copied into `graph.db`:

- **Known since**: the month of the first photo: "Mar 2015 (photos)".
- **Photos**: the number and the newest, followed by the photo strip, **See all** and any
  eligible photo suggestions. For example, "34 photos · last together Aug 2026".
- **Recent places together** shows one row per city, most photos first, at most 5: "Vienna · 14 photos · Aug
  2026"; the first place together is marked "first".

Each row's source is "Your Google Photos export". Under them, **Photos with <name>** shows the
photos themselves (see [google-photos.md](google-photos.md#photos-with-a-person)), and a person with
no address may show **Probably lives in <city>**, inferred from their photo days, with **Accept** and
**Not right** (see [google-photos.md](google-photos.md#where-they-probably-live)). A city row also says when it matches the
person's city from a contact card ("also where they live"), which confirms it.

### GitHub

For a person with a GitHub identity, the profile can show the login, saved public profile fields,
and the repositories where both people participated in the same saved issue or pull request.
Participation is verified for the exact GitHub account before it contributes to Graph. The
person's other sourced observations remain available through their profile and Search.

### Life events

The person's facts and pointers, newest first: moves, new jobs and positions, work anniversaries,
engagements and weddings (from text and from network emails), posts and stories the networks
mailed about, and events they are going to. Each row has its source and time, **Why?**, and its
actions: **Open in <network>** for a pointer, **Open email** or **Open message** for its item,
**Confirm** and **Not right** for an inferred fact, and **Dismiss**. The list shows the 5 newest
with **See all**.

### Keep in touch

- The profile header's **Star** button toggles the person's star. **Keep in touch** sets the
  cadence to Automatic, every week, 2 weeks, month, 3 months, 6 months, year, or Never. Both are the
  user's ops, kept by identity, so they follow the person through merges.
- Keep in touch shows the person's rhythm in words: "You usually talk every 2 weeks; last 4 months ago",
  and, when they are **fading** or **due**, a line saying so with **Snooze a month** and **Fine as
  it is**.
- **Rhythm and fading.** A person's messages, calls and emails in their person thread are grouped
  into conversations (a gap of more than 6 hours starts a new one; only the last 3 years are read).
  Their **rhythm** is the median gap between conversations. **Strength** is a decayed sum (each
  conversation counts 1, or 1.5 when both sides wrote, halving every 90 days), and its **peak** is
  its highest value. A person is **fading** with at least 4 conversations, a peak in the top fifth
  of everyone's, and a silence of at least 2.5 times their rhythm and 60 days (at most 3 years).
  A **starred** person is fading under the same silence rule with at least 2 conversations, whatever
  their peak. A hand-set cadence makes the person **due** once their silence passes it; Never keeps
  them out.
- **Snooze a month** hides the line for 30 days; **Fine as it is** hides it until the silence
  doubles from what it was then.

### Connections

A small interactive graph of the person's links (see [Connections](#connections-1)):

- The person is pinned in the centre, including when they have no links. People they connect
  to in the active profile surround them, with manually added links first and inferred links
  filling the remaining places up to 14. Each person is shown as their picture and first name.
  Each line's thickness shows the link's weight, and
  a stronger link is shorter. It is the same live picture as the [Graph page](#graph-page): people
  can be dragged about and spring back as it settles. The picture itself stays put: it does not
  pan or zoom and is kept fitted and centred in its box, and a drag that starts on empty space
  (not on a person) scrolls the profile page as anywhere else on it.
- Tapping someone in the graph opens **How they're connected**: every piece of evidence (shared
  groups, emails together, meetings, the employer, an introduction), and **Open profile**, which
  opens that person's profile with their own graph, so the user can walk from person to person.
- **Add connection** lets the user find another person visible in the active profile and enter a
  relationship label. It saves one link between those people in mux. The link can be opened from
  either profile and the **Added by you** source in **How they're connected** offers **Edit** and
  **Remove**. Removing it leaves independent evidence in place. This never contacts a provider or
  merges identities. The saved link is specific to the profile selected when it was added.
  Pausing Graph keeps these links. **Delete Graph data** also deletes them.
- **Open Graph**, at the lower right, opens the main Graph and focuses this person while keeping
  the usual Graph settings. The person can be shown even if they are outside the visible cap
  or have no links.

## Notifications

- **Birthdays.** On the day, at 9:00 (the phone's time), one notification per person whose birthday
  it is: "Nadja's birthday · turns 38", from phone cards, Telegram, network emails or wishes. Tapping
  it opens the person view, with the composer ready. A birthday is not notified after 21:00, nor
  for the user, `directory`-tier or hidden people. On by default; **Settings → Notifications →
  Birthdays** turns it off.
- **In town.** On the day someone is [in town](#in-town-and-trips), at 9:00, "Dave is in
  Bratislava today", opening the person view. On by default, with its own switch, **Settings →
  Notifications → Someone in town**.
- Both use one **Birthdays and visitors** notification channel and are announced once per person and
  day. The core asks the phone to wake it at 9:00 only on a day with a birthday or visitor to
  announce.

## Moments

A **moment** is a fact about a person that has a date and is worth showing where the person
already is: today's birthday or anniversary, a new job, a move, a life event, a story or status,
or being in town. Moments are read from Graph when a view is drawn; they are never items in the
main store.

### Moments in threads

- The person view shows the person's moments in the timeline at their time, styled like system
  lines, not bubbles: an icon, one line ("Birthday today · turns 38") and the source in small type.
  A moment newer than the last message sits at the bottom, just above the composer.
- Tapping a moment opens Why do I see this? (or a pointer's app); its menu offers **Dismiss** and,
  for an inferred fact, **Confirm** and **Not right**.

### Inbox lifts and the Moments filter

- Only two kinds **lift** a person's row in the hub: their birthday today, and their being in town
  today. A lifted row moves above the ordinary rows, below the pin strip when shown, and shows
  the moment ("Birthday today") as a line above its preview, with a small mark. It never gets an
  unread count and its unread state is unchanged.
- A row lifts at most once per person per day, and never when it is muted or archived, or the
  person is in the `directory` tier or hidden from Graph. People with no thread get no row.
- A fact from the last 7 days shows as the row's moment line too, without a lift.
- Lifts follow the active profile: they only reorder rows the hub already shows.
- The hub's filter chips gain **Moments** while Graph is on: it shows only the threads whose person
  has a moment.
- With Graph off, the hub has no lifts, no moment lines and no Moments chip.

## In the channel rail

While Graph is on, the channel rail's top section (see [views.md](views.md#channel-rail)) has a
**Map** entry right below Drafts, and a **Graph** entry right below Map (see
[Graph page](#graph-page)). Both are destinations, not filters: tapping one opens its screen. With
Graph off or paused both entries are absent. While anyone is sharing a live location with the user
(see [location-sharing.md](location-sharing.md#on-the-map)), the Map entry shows a green live dot,
and "Map · 2 live" at the rail's labels stage (see [views.md](views.md#channel-rail)); it is read
again when a live share starts, updates or stops, and when the soonest one runs out. Circles and Who do I know at… have no screen of their own:
they are part of hub search (see [In search](#in-search)).

## Map

A world map of where people live.

- **Data.** Each person is placed where they live, as [Where people live](#where-people-live)
  works it out from every location source: a card address matched to the on-device
  [gazetteer](#the-gazetteer) (at its street address on closer zooms when
  [exact addresses](#exact-addresses) found it), their GitHub profile, their phone number's area
  or country code, their photos, the places they shared, and the user's own choice. Everyone with
  a place is on the map, drawn by how certain the place is.
- **The map.** OpenStreetMap raster tiles, as location messages draw them (see
  [chat-networks.md](chat-networks.md#maps)): pan with a drag and zoom with a pinch or a double tap,
  from the whole world to a street. **Zoom is smooth**: a pinch zooms by any fraction around the
  fingers, and a double tap, Zoom in, Zoom out, search and My location glide there over about a
  third of a second (a jump with the system's reduced-motion setting). Zoom stays between 1 and 19
  (the tile server's range). Tiles come from the nearest whole level and are drawn scaled to the
  current zoom. Tiles, people and gestures share one projection, so people stay on their place at
  every zoom, and the map draws only inside its own area, below the search field. Tiles load only
  for what is on screen, are cached, carry only the tile's coordinates, and show the attribution.
- **Map loading.** The base map and controls open while the app loads the visible tiles and enabled
  layers. A thin progress line leaves the map usable. Opening from a profile uses the available
  preview places and photos to start the view while the world people layer loads. The Map reads
  settings separately from people, tiles, photos and live positions. On a cold open with many
  contacts, the core can resolve a first batch for the opening viewport while leaving the rest
  for later. It uses the same location and visibility rules for every batch. Marker packing
  runs in the background and completed layouts replace one another
  without clearing the map. On opening the Map, optional photos start after the first visible
  contact marker has drawn, or once the people layer has finished with no visible marker. Explicit
  photo requests can start immediately. Tiles and live positions load independently. Refreshes
  keep the available layers until replacements arrive. When people change (a sync adds or merges
  people, or a group's members change), an open Map and Graph page refresh once the changes
  settle: 15 seconds after the last one, and at least once a minute while a first sync keeps
  changing them. Once
  you pan or zoom, background results leave the camera where you put it. A failed read retries
  after 1, 2 and 4 seconds while the map is open.
  A visibility change during a read restarts marker paging from the first page. A one-shot
  Map overview or people search retries directly against the updated visibility. A change in
  profile access clears previously loaded activities, focused places, live shares and Find device
  positions in the Map and contact preview. A failed read leaves those results cleared.
- **Tiles fill in while loading.** While a tile of the current level loads, the nearest wider
  level's tile that is already loaded stands in, scaled up to cover it; when zooming out, the
  closer level's four tiles stand in, scaled down. A visible tile that fails retries after 1, 2
  and 4 seconds. Moving away cancels its pending retry. Returning to the tile starts a fresh
  request if it is still missing.
- **People markers.** Each eligible person with a located place has a face or initials at every
  zoom. It anchors to their recorded city, region, or country, and at zoom 11 or closer uses the
  exact address when available. Tapping a face selects the person and opens their map card
  (see [Directions](#directions)).
  The world Map shows each distinct address on that person's eligible contact cards. Tapping
  its marker opens that address and lists the cards that supplied it, with their original
  Home, Work, Other or custom label when available. An address shared by multiple cards keeps
  each source. Distinct addresses can share the same city point until exact coordinates are
  available. The active profile and contact source determine which cards can appear. Looking at
  the Map uses the saved points and the existing exact-address setting.
  World views at zoom 2 and wider use 9 dp faces before selection emphasis. The standard
  face size returns smoothly by zoom 4. A selected person's faces stay in their packed slots and
  draw above other faces, including My profile. Tapping an overlapping face picks the one shown on
  top. Just outside the faces, the map picks the nearest one within the tap area.
- **Marker layout.** People who share or nearly share a place keep separate faces and tap targets.
  Markers follow their geographic anchors as the map pans or zooms. During the gesture, nearby
  markers also make room for one another and move gently toward their updated positions, carrying
  their motion as the view changes. After a brief settle they stop. Dense views keep their faces
  in stable screen positions, with every person reachable by panning. The Map draws and loads
  pictures for the viewport. With reduced motion, markers snap to their settled positions.
- **Layer controls.** Two icon toggles float at the lower left. **Photos** shows the photos
  (see [Layers](#layers)). **Guesses** includes people whose place is a guess (see
  [Where people live](#where-people-live)). Each shows its selected state and has a tooltip.
  Photos is off by default and Guesses is on, so a fresh install whose people are placed only
  by their phone numbers still shows them. Both remember your choice for the next time the Map
  opens.
- **Floating controls.** Both bottom control groups stay above the measured location card,
  including while switching contacts or changing detail. The right stack scrolls when space
  is short. Over the map's bottom right corner, a vertical stack of round buttons on a
  translucent surface that follows the light or dark theme, top to bottom:
  - **Search**: opens a focused field at the top of the map. As the user types, local people
    matches become larger and the other people fade. After a brief pause the camera fits the
    matches. The same field finds a city, region or country ("Portugal"). Tapping a result moves
    the map to the place or selects the person. The back arrow and system Back close the field;
  - **Share**: see [Sharing a picture](#sharing-a-picture).
  - **My location**: on tap, reads the device position once using the existing location permission.
    It shows a distinct marker at the result and centres at neighbourhood zoom (16) or keeps a
    closer zoom. If permission is denied or the current position is unavailable, the map reports
    it and keeps its view. This action leaves the saved city alone.
  - **Zoom in** (+) and **Zoom out** (−), one whole level each tap, disabled at 19 and at 1. From
    a fractional zoom (after a pinch) a tap goes to the next whole level that way, and a tap while
    the map is still gliding steps on from where the glide is heading, so quick taps add up. A
    double tap likewise zooms in to the next whole level.
  The stack stays inside the map, clear of the system bars and the rail, with tap targets of at
  least 48 dp.
- People with no place from any source, or whose only place the gazetteer does not know, are left
  off the map without a notice.
- **Empty map.** When no person marker is visible and the Map is not searching, focused on a
  person or picking a place, a short note at the top says why:
  - When people are placed but every one is a guess hidden by the Guesses toggle: "N people
    placed from their phone numbers are hidden", with **Show guesses**, which turns the toggle on.
  - Otherwise: "Nobody on the map yet: people appear here from their addresses, profiles, phone
    numbers and photos." While a chat or email account is still on its first sync (as for the hub's
    "Waiting for chats to sync…", see [views.md](views.md#hub-list)), it adds "Still syncing
    <network names>…". An **Add more sources** button opens [Add more sources](#add-more-sources).
- **On the map**, from a profile's city row, opens the map centred on that city at city zoom.
  **Open Map** in Recent places together opens the Map focused on the profile's person. A selected
  person shows their known home and alternative locations and linked map photos. Selecting a
  person while browsing preserves the camera. The card's **Fit person on map** button fits their
  points above the card. **Open Map** from a profile selects that contact and fits their visible
  places, device locations and active live shares above the card and clear of the Map controls,
  including My profile's private
  phone fix when available. Combined places are checked against the current profile on entry and
  when its source access changes. The first fit waits for the initial scoped reads. Later observations
  do not recenter the map. Other people stay visible but subdued. The compact profile preview
  frames its displayed places and photo sample. Its photo stacks stay within the preview and close
  to their coordinates.
  Place pins keep accessible touch targets around compact symbols. The contact's photo markers
  have a visible outline. The Map omits a broad marker when a more specific location has the same
  verified administrative hierarchy. Both pins and the contact summary omit those broad places.
  Distinct addresses and places with uncertain hierarchy remain. The more specific place's
  detail retains the enclosing place's evidence.
  Tapping a place or photo marker replaces the card's detail. Back or tapping blank map restores
  the contact summary at the same camera position. The header's close button dismisses the contact
  and its detail together. Returning from the photo viewer returns to the selected photo set.
  Standalone places and photo sets use the same nonmodal card.
- **Returning keeps your place.** Opening a profile from the map and coming back restores the map
  centre, zoom, search, focused contact, selected location and layer choices. The same Map entry
  keeps its already-loaded layers and tiles in memory and refreshes affected data when it changes.
  A change of the app's active profile resets this entry's map state. A view centred on the
  device position stays in memory while the Map is open. Its camera is left out of saved
  navigation state. Closing the Map forgets its view.

### Where people live

Where a person lives is worked out from every **location source** Graph has. Each source gives
**candidates**: a place, its **precision**, a **certainty** from 0 to 1, the evidence in words and
the source. The candidates are then combined into one place per person with one certainty.

- **Precision** is how fine the place is: **exact** (a street address that was geocoded), **city**,
  **region** (a state, province or the gazetteer's first-level division) or **country**. A city,
  region or country is placed at its gazetteer point: the city's own point, the
  population-weighted centre of the region's places, or the country's most populous place.
- **Candidates**, each only while its source's switch is on and only for a person Graph places
  (below):

  | Candidate | Source | Precision | Certainty | Evidence |
  |---|---|---|---|---|
  | A place the user chose in the picker (a candidate, or **Custom**) | The user | As chosen | 1 | "You chose it" |
  | A contact card address | Phone contacts | Exact when geocoded, else city (region or country when the card has only those) | 0.95 | "Phone contact card 'Alice'" |
  | A city the user accepted from photos | Google Photos | City | 1 | "You accepted it, from your Google Photos" |
  | "Probably lives in", from photo days (see [google-photos.md](google-photos.md#where-they-probably-live)) | Google Photos | City | 0.6 | "In 18 photos on 9 days across 5 months, from your Google Photos" |
  | **Most seen in**: the city with the most of their photo days, when "Probably lives in" does not qualify | Google Photos | City | 0.2, plus 0.05 per further month it spans, at most 0.45 | "Most photos with you are in Vienna: 6 days across 3 months" |
  | A move they wrote about ("I moved to Lisbon", see [Facts from text](#facts-from-text)) | Facts from your messages or emails | City | 0.6 | "She wrote it on WhatsApp · 2 Dec" |
  | Their GitHub profile's location | GitHub people | City, region or country, as it matches | 0.6 for a city, 0.5 for a region or country | "From their GitHub profile" |
  | The location a LinkedIn identity carries, when a connector or import holds one | Places on profiles | As it matches | 0.6 for a city, 0.5 otherwise | "From their LinkedIn profile" |
  | A phone number's North American area code, by libphonenumber's offline prefix data | Places from phone numbers | City when the prefix names one ("Ottawa, ON"), else region | 0.3 for a city, 0.35 for a region | "Guessed from phone number: area code 613" |
  | Any phone number's country code | Places from phone numbers | Country | 0.4 | "Guessed from phone number: country code +421" |
  | Live and static locations the person sent in a chat in the last 2 years, matched to the nearest gazetteer city within 50 km | Shared locations | City | 0.25, or 0.4 when sent on 2 or more days | "Shared a location in Lisbon · 2 Dec" |
  | Phone calendar events with a location that the person attended with the user | Phone calendar | City | 0.15, plus 0.1 per further event in that city, at most 0.45 | "At 2 events with you in Lisbon" |
  | A place another extractor found, such as an email signature's city or address (a `located_in` claim) | The extractor's own source | As found | The claim's confidence | The claim's evidence |

  The same place from one kind of candidate is one candidate, so many photos or events in one city
  count once, with their number in the evidence. Tracking trips are not a source: a booking has no
  person it is shared with.
- **Combining.** Two candidates **agree** when the coarser one contains the finer: the same
  country, the same region of that country, or cities (and exact points) within 50 km of each
  other. Each candidate's **support** combines its own certainty with the others' as independent
  evidence (1 − the product of 1 − certainty): a candidate that agrees at the same or a finer
  precision counts in full, a coarser one that agrees counts half, and one that disagrees at the
  same or a coarser precision, and is at least as certain, takes away half its certainty (so a
  phone's country code never casts doubt on a card address). Each candidate is scored by its
  support times its precision's weight (exact 1, city 0.9, region 0.6, country 0.4), so a likely
  city beats a certain country. The highest score is the person's **place**; on a tie, the finer
  place, then the higher certainty. Its support is the place's certainty. If that place is a guess
  and an agreeing region or country has likely or certain support, the highest-scoring such
  coarser place wins. The finer guess is still available in the picker. If a location source fails,
  the Map can show the locations it could read. A new read retries the failed source; pages
  already in progress finish against the same set of locations.
- **Tiers.** The certainty reads as one of three words: **certain** (0.85 or more), **likely**
  (0.5 or more) or **guess** (below 0.5). A card address is certain on its own; GitHub or a photo
  home is likely; a phone's area or country code alone is a guess. Agreeing sources lift a place: a
  GitHub city in the region of the person's area code is likelier than either alone.
- **The user's word wins.** A place the user chose is the person's place with certainty 1 whatever
  the sources say. **Confirm** on a guess or likely place chooses it, so it becomes certain.
  **Automatic** forgets the choice. Choices are the user's ops (`location`), kept by the person's
  identities so they follow merges.
- **Never over a real address.** With a contact card address, no other source can place the
  person elsewhere: only the user's own choice can.
- **Who is placed.** Everyone Graph shows on a profile (see [On the profile](#on-the-profile)):
  people with a conversation or a card, named Google Photos people, confirmed roster relationships,
  and verified participants in shared GitHub issues and pull requests. The call log's one
  "Private number" for withheld callers, and SMS sender IDs and short codes, are threads, not
  people: never placed and never on the Graph. Discovery alone, the user and people hidden from
  Graph are never placed. [Unanswered callers in discovery](people.md#unanswered-callers-in-discovery) are omitted
  from the main Graph and Connections, Map people and automatic live pins, and proactive Today
  and Keep in touch suggestions.
- **On the map**, everyone with a place is drawn, styled by tier:
  - **certain**: the face as it is (a pin at an exact address on closer zooms);
  - **likely**: the face with a dashed ring;
  - **guess**: the face slightly faded inside a wide, soft halo.

  A region or country place is drawn at its point like a city, with the same styling, so a
  guess from a country code sits at the country's point, never at a made-up street or city.
  The [Guesses](#map) toggle, on by default, shows the guesses while selected. A guess's map
  card and Lives in row name its evidence ("Guessed from phone number: country code +421"). A shared picture of the Map shows
  people at their city or coarser place, never an exact one.
- **On the profile**, About's **Lives in** row shows the place, its tier and its source ("Ottawa ·
  likely · From their GitHub profile"). Tapping it opens the **location picker**, a sheet like
  [Choose photo](views.md#choose-photo):
  - **Automatic**, first: the combined place and its tier, checked while no choice is stored;
  - one row per candidate, best first: the place, its precision and tier in words ("City ·
    likely"), and its evidence; tapping one chooses it, and the chosen one is checked;
  - **Custom**: a search field that finds a city, region or country as the Map's search does, and
    **Pick on the map**, which opens the Map in picking mode (a crosshair in the middle and **Use
    this place**, which keeps the nearest gazetteer city to the crosshair, else the country);
  - while the place is a guess or likely and not the user's, **Confirm** under the sheet's title.

  The row keeps **On the map** and **Directions**; Directions to a place coarser than an exact
  address says "Approximate".

### Map filters

**Mine only** keeps the device location and activities verified as yours, and hides other people’s
markers, live positions, and person search results. For Find device observations, it keeps only
devices verified in My profile. The Photos layer
remains a separate choice.
One circular **Map filters** button opens the choices for Photos, Guesses, Mine only and the
activity period. **Upcoming and recent** is the default activity view. Choosing **Past** starts
loading all eligible older results in pages. Results appear as they arrive. Leaving the map or
changing the filter cancels the pending read. Both periods preserve the map’s position and zoom.
See [Tracking on the Map](tracking.md#on-the-map) for ownership and the time windows.

Tracking pins distinguish parcels, flights, rides and stays. Tapping a pin opens the Map’s detail
pane with the activity’s date, its available points and its source. Pins that are close together
keep their type icon, or a place icon for mixed types, and offer each activity in that pane. When
the two resolved endpoints differ, the map connects them
with a direct line. The line marks the endpoints, while the map offers the source conversation for
the underlying itinerary or update. Shared map pictures omit these activities.

### Layers

The Map shows **people** (where they live), **photos** (see
[google-photos.md](google-photos.md#photos-on-the-map)) and **live** locations (see
[location-sharing.md](location-sharing.md#on-the-map)). People are the subject and photos are
context, so the layers merge instead of piling up.

- **People and live locations always show**; they have no switch.
- **Photos** is a toggle in the floating Map filters. Opening the Map
  from a profile's places, or from a photo's Show on map, shows Photos for that visit without
  changing the remembered choice.
- **Device locations** use the normal contact marker layout and contact card. A marker
  shows its representative device’s picture or a recognizable type icon. Apple Find My
  devices linked to one contact share a pin when every pair of points is within 25 metres.
  Devices farther apart keep separate pins. A grouped pin shows how many devices are there
  and opens their exact names, types, accounts, report ages and device chats. Directions use
  the representative device's point. A fresh iPhone is preferred, then another fresh device,
  then the most recent last report. The contact card defaults to its preferred fresh Find My point.
  Selecting an exact device or a live share uses that source's own location. Fitting the contact
  includes its other visible locations. A last reported pin
  cannot inherit another device's **Live** indicator. These locations follow Graph and the
  active profile and are omitted in Incognito and shared map images. **Show on map** from a
  device chat centers that exact device’s latest available point.
- **Loading photos.** Turning Photos on or changing its person filter shows its
  progress at once: a progress ring around Map filters and a thin progress line along the top of the map,
  until the first photos are drawn. A failed read retries after 1, 2 and 4 seconds for the current
  view. Photos already shown for the same person stay visible during a refresh.
  If a first read still fails, "Couldn't load photos" appears for a few seconds.
- **Only what is on screen.** The core counts photos per grid cell and returns the cells in
  view and half a screen around it. Each cell has a count, a mean point, and up to three
  available recent thumbnails. Panning within those cells asks for nothing new. The counts
  per zoom are kept until the photo index changes. Only previews on screen load thumbnails.
  Tapping a group reads its photos from the core (see [google-photos.md](google-photos.md#photos-on-the-map)).
- **Photo history.** The Map shows photos from all time. When opened for a person, **Photos
  with Alice ✕** at the top left shows that filter while Photos is on. Tapping it shows photos
  for everyone.
- **Drawing order**, bottom to top: tiles, photos, people, then the controls.
- **Photo stacks.** Photos stay in their own layer, including at a place shared with people.
  Each stack shows up to three available thumbnails and a count. Tapping it opens the photos,
  each with its existing viewer action. Thumbnails enlarge gently with zoom.
- **Styles**, in light and dark themes alike, with soft edges and no hard outlines:
  - **people**: round face pictures with a thin white ring and a subtle shadow;
  - **an exact home**: a pin: the face in its ring with a short pointer below it, whose tip is the
    address;
  - **photos**: rounded-square thumbnails, smaller than faces and slightly translucent, with a
    hairline edge in the surface colour and a subtle shadow;
  - **a likely place** (see [Where people live](#where-people-live)): a dashed ring around the
    face; **a guess**: the face slightly faded inside a wide, soft halo;
  - **online or live location**: the same small green dot at the lower start of the avatar as in
    the Hub. It reflects verified online presence or a current, profile-visible live location for
    the person. Chat headers, contact profiles and Hub rows use that same contact avatar and
    presence. An incoming live share or a current linked device observation has an avatar at
    the reported point, even when the person has no saved place;
  - **my live location**: when permission is already granted, the foreground Map can show a recent
    phone fix on the verified My profile avatar, with the same green dot and no camera jump.
    My profile’s Map uses that same private point alongside its visible devices.
    **My location** requests a fix explicitly and centers the Map. When the point expires while
    the Map or My profile’s Map stays visible, Mux checks once for a newer fix already cached by
    Android, using the fix’s original time. If no new fix is available, the marker disappears
    and **My location** can request a fix again. This check uses existing permissions and does
    not start GPS. The point clears when access changes and is never saved as an address or shared;
  - **a story**: the contact’s usual colorful story ring while a direct personal story is active and
    visible in the current profile. The ring can appear with the green dot.
- A shared picture of the Map shows people only, each at their city. It omits photos, live
  positions, presence dots, story rings and exact homes. A camera centered on the phone’s current
  location uses the ordinary public Map framing for sharing and is unavailable to Mux AI capture.

### Exact addresses

Contact addresses are placed at their city by the on-device gazetteer. **Find exact addresses on
the map** places them at the street address instead, by asking the phone's geocoding service. It
is off until the user turns it on.

- **Who receives the addresses.** Android's built-in geocoder (`android.location.Geocoder`), which
  on a phone with Google Play services is Google's geocoding service. It receives the text of each
  address (street, city, postcode, country as written on the contact card), never the person's name
  or anything else from the card. It is free and needs no key or account. No other service is used:
  OpenStreetMap's Nominatim asks its users not to send personal data, so it is not used for
  contacts' addresses.
- **Asked once.** The first time the Map shows people from contact addresses with a street part,
  while the setting is off and was never answered, a dialog asks: "Find exact addresses on the
  map?", with the text "Right now people are placed at their city. To place them at their street
  address, mux sends each contact's address, once, to your phone's geocoding service (Google,
  through Google Play services). Only the address text is sent, never names. The points found stay
  on this phone." and the buttons **Find exact addresses** and **Not now**. Either answer is kept,
  and the dialog never shows again. The setting is the **Find exact addresses on the map** source
  in Settings → Graph (see [Sources](#sources)).
- **Which addresses.** Only a card address with more than a city: one whose written text is more
  than its city, region and country. A city alone stays on the gazetteer.
- **Once per address.** Each distinct address is looked up once. Its result, found or not found,
  is kept in `graph.db` under a key that is the SHA-256 of the normalised address (lowercase,
  whitespace and line breaks collapsed to single spaces, separators unified), so two contacts at
  the same address share one lookup. An address is looked up again only when its text changes;
  a result no current address needs any more is deleted.
- **In the background, gently.** The app looks addresses up while it is open, when the Map opens
  and when the setting is turned on: only on an unmetered network (Wi-Fi), in batches of 10, at
  most one request every 1.5 seconds, with a pause between batches. A lookup that fails (no
  network, a timeout, no geocoder on the phone) is not recorded and is tried at the next run.
- **Kept precisely, and only for this.** A found point is kept at full precision, because it is
  where the person lives as their own card says. This is unlike photos, whose places are rounded.
  Only contacts' own addresses are geocoded: never photos, the user's own city, or calendar
  places.
- **Never logged.** Addresses and points never appear in the log.
- **Fallback.** While the setting is off, or for an address not found yet or not found at all, the
  person stays at their city as before.
- **Turning it off** deletes every point found and every lookup result; **Forget what was learned
  from it** does the same. **Delete Graph's data** deletes them with the rest of `graph.db`.

### Directions

Places open in the device's maps app, which the user chooses; `mux` hands over the place as an
intent and sends nothing anywhere itself.

- **The map card** sits at the bottom while the map stays interactive. A selected person's picture,
  name and close button stay in place while the body changes. The picture and name open
  the profile. The summary shows their locations and a compact row of rounded-square thumbnails
  that opens Photos with that person. A selected place shows its location, precision and evidence,
  with an **Open in Maps** button. A photo-derived place can show thumbnails from the linked
  Google Photos records that supplied its city evidence. Each available thumbnail opens that
  photo fullscreen. A selected photo set shows larger thumbnails that open the tapped
  photo in the fullscreen viewer. A photo point uses the approximate location from the local
  photo index. An address is exact only with the existing geocoding opt-in.
- **The profile.** The address row (and a city row), the Lives in row and each Places row in About
  have **Directions** beside **On the map**.
- **Where to.** The card's address as written when there is one (the exact address when it was
  found), else the point; a live location goes to its current point. A place that is not a card
  address (see [Where people live](#where-people-live)) goes to its point and says "Approximate:
  city only" (or "region only", "country only").
- **Open in maps** sends `geo:0,0?q=<address>`, or `geo:0,0?q=<lat>,<lng>(<name>)` when there is
  no address, so any maps app can show it.
- **Directions** opens Google Maps' navigation (`google.navigation:q=…`) when Google Maps is
  installed, else the `geo:` intent for any maps app, else Google Maps on the web
  (`https://www.google.com/maps/dir/?api=1&destination=…`). On macOS it is Apple Maps
  (`maps://?daddr=…`).
- With no maps app at all, a short note says so.

### The gazetteer

- Graph carries an on-device gazetteer built from GeoNames `cities1000` (every place with at least
  1,000 people, about 170,000 places, so small towns and larger villages are placed at their own
  point; CC-BY 4.0, credited in `out/NOTICE` and pinned in `out/deps.lock`): each
  place's name, Latin-script alternate names (so "Lisboa" and "Wien" match), coordinates, country,
  region and population, and the country names and codes. It loads once, on first use, and stays
  within about 30 MB of memory.
- **Matching a city.** The city, folded (case, spacing and diacritics ignored), is looked up among
  names and alternate names; with a country written on the card (its name, or its two- or
  three-letter code) only places in that country count; the most populous match wins. A free-text
  place, such as a calendar event's location, is tried part by part from its last comma-separated
  part to its first. A last part that names a country, or the card's own country, limits the match
  to that country, so a small town is never placed at a namesake abroad. The first part of a
  longer address with a number in it is the street ("12 Paris Road"), never the city, and a word
  taken out of a longer part needs at least four letters, so "St" or "Rue" never matches a town.
- **Coordinates to a city.** A point is matched to the nearest gazetteer place within 50 km.
- A city the gazetteer does not know is left off the map, except that a card address naming a
  country places the person in that country.

### In town and trips

- **Your city** is set in Settings → Graph: typed and matched to the gazetteer, or **Use my
  location**, which asks the phone once for its location (coarse is enough), matches it to the
  nearest gazetteer city and keeps only that city. Coordinates are never stored. `mux` never asks
  for location in the background and never shares it.
- A person is **in town** when a phone calendar event in the coming 7 days (or now) has them as an
  attendee or organizer and a location in your city, while their home is elsewhere. It is a life
  event on their profile ("In Bratislava on Thursday"), a moment, a lift on the day, and a
  notification on the day.
- A calendar event of yours in another city is a **trip**: the profiles of the people who live
  there or within 100 km show "You'll be in Lisbon on Friday" in their life events.

## Imported Graph and Map data

The **Graph & Map** category in [Mux archive import](data-exports.md#import) restores recorded
relationship evidence and valid saved location claims into the destination profile. They
appear in the ordinary Graph and Map. Everything includes all owning profiles. Archive-only
people and relationships are read-only. A person that matches an exact live native identity
uses the ordinary person, and live relationships take precedence. Recorded evidence does not
reconstruct a missing layout or guarantee that a location has a corresponding Map pin.

## Graph page

The **Graph** page draws people and their [connections](#connections) as one live picture.

- **What is on it.** The picture starts with up to 5,000 of the most connected people and their
  positive links, including links with strengths below 1. Use **Show people with no links** to
  include people without a qualifying link. When the cap hides people, a subdued yellow warning with a triangle floats at the bottom
  center of the available graph. It shows how many of the eligible people are drawn after the
  current filters. **Dismiss** hides the warning. **Show all** removes the cap for this view.
  Imported LinkedIn connections appear under **LinkedIn** when people with no links are shown.
  The **Profile** filter uses the LinkedIn account that owns the import as well as any existing
  conversations. A connection already linked to a person appears on that same node.
  A person is their picture in a ring of their circle's
  colour, sized by [Sizing](#sizing): the more connected are up to 1.3 times larger, a selected
  person 1.5 times; a person with no picture shows their initial. Links within a circle take the circle's colour, links across
  circles are faint grey, and a stronger link is thicker and more opaque. Zoomed out, names sit near the visible
  circles, using each circle's existing name and colour. Labels avoid covering one another and
  yield when space is tight. As the user zooms in, names show under people, the most connected
  first (from a zoom of 0.45) and everyone's by a zoom of 0.8. A soft halo keeps names legible
  over links.
- **Small or empty graph.** When the picture drawn after the filters has fewer than 10 people,
  a small card floats at the bottom: "Your graph grows from group chats, emails, meetings and
  photos you share with people." Its buttons are **Show people with no links** while that filter
  is off, **Show me** while [Show me](#links-to-the-user) is off, and **Add more sources**, which
  opens [Add more sources](#add-more-sources). While a chat or email account is still on its first
  sync, the card also says "Still syncing <network names>…". **Dismiss** hides it for this visit.
  When nobody is drawn at all, the same card sits in the centre instead of a blank picture. It
  stays out of search, selection, comparison and a shared picture.
- The main Graph also draws manual connections saved in the active profile. A person can appear
  through a manual connection alone. These links use the normal display filters and leave inferred
  circle membership and weights intact. A selected person with a visible manual link shows an
  **Added by you** badge. Open their profile to read, edit or remove its stated relationship.
- **The colours are circles**, not networks: each colour is one circle, a group of people found
  from how they are linked (see [Circles](#circles)). The filter panel says so and lists every
  circle's colour, name and size, each a filter; nothing over the picture labels the colours.
- **It is alive.** The picture is a force simulation: people push each other apart and links pull
  them together like springs, a stronger link shorter and stiffer, with a soft pull to the middle
  so separate circles stay in view. A new layout **starts at a random place**, a tangle, and the
  page shows the picture **untangling** into its circles on its own (no tug needed). Reopening
  the same graph restores its last saved positions, including after an app restart, when the profile,
  people, links and layout settings still match. Positions are saved when the graph settles and
  when the user leaves the page. A saved layout still settling resumes from its visible positions on
  opening. A saved layout that has settled stays at rest. The graph keeps up to four recent
  snapshots in its private database and deletes them with Graph data. The motion is
  liquid: speed is mostly kept from step to step and the simulation cools slowly (about 500
  steps). The first untangle is shown slowly so it can be enjoyed: one step every 2.5 frames, with
  the picture drawn smoothly between steps, so it lasts about 20 seconds at 60 frames a second; a
  settle after a drag runs a step a frame. There is no hidden warm-up, except a short one (20
  steps) for more than 1,500 people. After the final draw and layout save, a settled simulation
  stops requesting display frames until a drag, a grouping change, or a layout setting wakes it.
  Panning and zooming still update the view. While it settles the view follows it so everyone
  stays on screen, until the user pans or zooms. Dragging a person pulls
  them and, through their links, their neighbours along; letting go lets the picture settle again.
  Dragging the background pans, and a pinch zooms around the fingers (on this page; the small
  graph on a profile neither pans nor zooms, see [On the profile](#on-the-profile)). With the system's
  reduced-motion setting on, the picture is laid out at once and only moves while dragged.
- **Sizing.** The Graph page starts with a face radius of 48 world units, repulsion of 300, and
  base link distance of 63. Profile graphs use a reference radius of 34 − 3.5·g, with g = log10 n
  for n people and the radius kept between 22 and 32. Their base link distance is 2.8 times the
  reference radius and their repulsion is 0.2 link lengths squared.
  - **connection strength**: how strongly two people are linked moves them closer or further
    apart. A link's weight becomes a strength s from 0 to 1 by its rank among the links drawn (the
    weakest 0, the strongest 1, equal weights share their middle rank), so one huge chat does not
    squash every other link to the weak end. On the Graph page, **Link strength multiplier**
    multiplies that rank by m (0× to 10×, automatically 5×). It changes the spring without
    changing the saved link weight or the **Minimum link strength** filter. With k from the
    **Connection strength** slider (0 to 3, default 0.65 on the Graph page and 1 on profiles),
    the rest length is the base × (1 − k·0.25·(2ms − 1)), kept between 0.45 and 1.75 of it.
    Spring stiffness is 0.25 × (1 + k·ms), at most 0.9, divided by the smaller of the two
    people's link counts so a hub is not yanked about. At k = 0 every link uses the base spring.
    At m = 0 all ranks have equal effect. With m = 1 and k = 1, the strongest sit at 0.75 of the
    base and the weakest at 1.25. The no-overlap rule still holds however short a link gets.
    Stronger links are drawn thicker and more opaque within fixed bounds, using their rank
    and relative weight. Selected links stay highlighted and unrelated links still fade.
    The factor was tested with m = 1 by settling
    made-up pictures (40 people in 2 circles; 300 in 3 and 600 in 4 with hubs, mostly weight-1
    links, a few much stronger ones and one huge chat), three starts each. The settled length of
    the strongest quarter of links over the weakest quarter, and the circles' separation (mean
    distance between circle centres over the mean distance of people to their own centre), for
    300 people: k = 0: 0.95 and 2.72; 0.5: 0.84 and 2.86; 1: 0.76 and 3.00; 2: 0.66 and 3.20;
    3: 0.62 and 3.43 (40 and 600 people follow the same trend). Every run settled in the usual
    500 steps with no overlaps and the separation varied by at most 0.07 between starts; past 2
    the length bounds make each step count for less. At 1 strong ties are visibly closer and
    circles a little clearer, while a circle's weak members stay near it;
  - **Gravity** pulls each person toward the middle. **Cluster pull** moves each circle toward
    the middle as a whole. On the Graph page gravity defaults to 0.15 and cluster pull to 0 (off).
    Profile graphs use 0.03 + 0.015·g for gravity and 0.006·g for cluster pull, up to 0.016;
  - **no two faces overlap**: faces closer than their radii plus a padding of 6 are pushed apart on
    every step, and again until clear when the picture stops;
  - the view never fits closer than 0.8 dp per world unit, so a handful of people is not blown up
    to fill the page.
- **Advanced** (in the filter panel, folded by default and marked experimental): a playground of
  live sliders over these values: **spacing**, **avatar size**, **link distance**, **connection strength**
  (how much a link's strength sets its length and stiffness, 0 for all alike),
  **link strength multiplier** (scales each link's rank before the spring is calculated),
  **repulsion** ("magnetism"), **gravity** (centre pull), **cluster pull**, **collision padding**, **fluidity**
  (the share of speed kept per step) and **cooling speed**. Each slider shows its value, and changes
  apply live and wake the picture gently.
  **Spacing** ranges from 0.5 to 2.5 and defaults to 2.5. It scales link length by that value
  and repulsion by its square. Spacing changes spread or tighten the existing picture while
  keeping the same people. Cached layouts distinguish spacing values.
  The app saves changes in `graph.physics` across restarts. **Reset to auto** clears saved changes
  to these sliders and restores the Graph page defaults, including spacing 2.5, repulsion 300,
  base link distance 63, connection strength 0.65, link strength multiplier 5×, and cluster pull 0.
- **Show me** (a switch in the Advanced group, **off by default**) adds the user to the picture as
  one node, **You**. Turned off, the page is exactly as without it. On:
  - there is a single You node with the user's own picture (the self person's, as on their own
    profile; their initial without one), 1.45 times a least connected face, in a double ring in the
    text colour rather than a circle's colour, named "You" whenever names show. Every self person
    (each account's own identity and everything marked **This is me**, see
    [people.md](people.md#marking-yourself)) is this one node; none is ever drawn as a person;
  - it is linked to everyone drawn whom the user has a direct relationship with, each link weighed
    from the same evidence as links between people (see [Links to the user](#links-to-the-user)).
    These links never change who is drawn, the circles, or anyone's size: the filters, Max people and
    the circles are worked out without them, and the You node is added to whoever they leave. The
    **Minimum link strength** slider hides the user's weaker links as it does other links, and the
    **Connection strength** slider shapes them too, by their rank among the user's links only (so
    the links between people keep their own ranks). They are drawn fainter than other links;
  - the node moves with the graph's forces and can be dragged like any other node. It keeps its
    position when the filters change, then settles with the rest of the graph;
  - since it is linked to almost everyone, its links pull with 0.3 of a link's usual stiffness,
    so the circles around it stay apart instead of collapsing onto it. Tapping it selects it like a
    person; its card opens the user's own profile.
  - The 0.3 comes from settling the made-up pictures used for connection strength (40 people in 2
    circles, 300 in 3 and 600 in 4) with the user linked to 85% of them and pinned at the centre,
    three starts each, for factors 1, 0.5, 0.3, 0.2 and 0.1, measuring circle separation (as in
    Sizing), the settled length of the user's strongest quarter of links over their weakest quarter,
    and how far the people's centre ends up from the user (in link lengths). For 300 people:
    without the user, separation 2.99; factor 1: 2.84, 0.79, 0.39; 0.5: 2.91, 0.85, 0.15; 0.3:
    2.95, 0.92, 0.09; 0.2: 2.97, 0.96, 0.11; 0.1: 2.98, 0.96, 0.13. For 600 people separation goes
    3.25 without, 3.05 at 1 and 3.22 at 0.3, with the picture best centred on the user at 0.3
    (0.06); 40 people follow the same trend. At 1 the user drags whole circles towards themselves
    and off-centre; from 0.3 down the circles are within about 1% of their separation without the
    user, and 0.3 is the strongest factor there, so the user's closest people still sit visibly
    nearer them. Every run settled in the usual 500 steps with no overlaps.
  The switch is kept in the app's settings (`graph.me`) and survives restarts. Reset to auto
  leaves it.
- **Scale.** The push between people is computed with a Barnes–Hut quadtree (θ = 0.9): distant
  groups of people push as one, so a step costs about n·log n and a few thousand people stay smooth.
- **Selection.** Tapping a person selects them: they and the people they are linked to (first
  level) stay at full strength with their names shown, their links are drawn highlighted and
  thicker, and everyone and everything else fades to about a fifth. A card at the bottom shows
  their picture, name, how many connections they have on the page, and **Open profile**; Back
  or closing the profile returns to the same Graph camera, selection and layout. The simulation
  pauses while Graph is covered. Tapping the background clears the selection.
  At overview zoom, tapping a visible circle label selects that circle without moving the view.
  A label takes precedence over a person under it. Only the circle's currently shown people and
  links between them stay prominent. A bottom card shows the circle's name and how many of its
  people are shown under the current filters and cap. A horizontal row shows those people's
  pictures or initials. Tapping one opens their profile, and closing it returns to the selected
  circle. The card states which source supplied the name: the winning group chat, an employer,
  a city, or the member used as a fallback. **Open group chat** opens the exact source chat when
  it and any merged conversations are in scope. **Open profile** opens the naming member when
  they are among the people shown and in scope. Missing provenance leaves the source line absent.
  Returning from either destination preserves the circle selection. Tap another label or person
  to switch selection, or tap the background or close the card to clear it.
- **Floating controls**, bottom right, round translucent buttons like the [Map](#map)'s:
  - **Search** opens focused and finds people already visible on the page. It ignores case
    and accents, tolerates small typos in names, and ranks exact and prefix matches first.
    **As the user types**, only matching people are highlighted. Other people and their links
    are dimmed. Picking a
    result from the list selects that one person, moves the picture to them and zooms in, and
    closes the search. Clearing the text or closing the search restores the picture;
  - **Filters**: opens or closes the filter panel (below);
  - **Share**: see [Sharing a picture](#sharing-a-picture);
  - **Zoom in** and **Zoom out** change magnification around the visible graph's centre.
- **The filter panel** keeps the picture in view while filters change. It is not modal: there is
  no scrim, and the picture stays fully interactive (drag, pan, pinch, tap) beside it. On a phone
  it is docked at the bottom, at most 40% of the page's height; on a window at least 600 dp wide it
  is a side panel on the right, 340 dp wide. It scrolls inside itself. It closes with the Filters
  button again, its ✕, or the system Back. The floating controls and a selected person's card move
  so they stay clear of it.
- **Account shortcuts** open from the round button at the bottom left. They start collapsed. The
  account circles open above the button, with the account that has the most people closest to it
  and smaller accounts above. Scroll to reach accounts that do not fit. Each circle represents one
  account available in the active profile that has people in Graph, including imports owned by
  that account. Each person counts once per account, before the view filters and people cap apply.
  Tap an account to show its people, and tap it again to clear the filter. The bottom button shows
  the selected account while collapsed. Selection combines with the other filters and clears
  with Reset.
- **Filters apply live.** Every chip and slider changes the picture at once. People who stay keep
  their places and the picture settles gently around the change (no new tangle), and the view
  follows so the filtered people stay in view in the free part of the page, until the user pans or
  zooms.
- **Filters** (the panel), each narrowing who is drawn; links are kept only between people still
  drawn. Each group of choices (circles, networks, profiles, places) is **one row of chips that
  scrolls sideways** rather than wrapping; a row whose chips go past an edge fades out at that
  edge, hinting there is more. Within a group, **one chip at most** is chosen: choosing another
  replaces it, and tapping the chosen chip again clears it, which means everyone (there is no
  "All" chip). Chips show how many people on the page they have, the largest first:
  - **Circles**: one circle, with its colour, name and size. **Circle size** ranges from smaller,
    tighter circles to larger circles across 41 positions, with **Balanced** at the centre. Fine
    adjustments bias the grouping without setting a member count. The range runs from splitting dense circles into
    smaller ones to joining circles connected by weaker links. It uses the active profile's
    inferred links before the display filters and leaves link weights, manual relationships and
    pinned people intact. A different profile starts at Balanced. While grouping runs, the
    current graph stays visible. The newest result updates membership, names and circle forces
    together. People already on screen start from their visible positions, and the simulation
    settles with the current camera framing.
    A circle filter or selection stays only while its members remain the same.
  - **Networks**: people reachable on that network (WhatsApp 182, Telegram 96, email, …);
  - **Profile**: people in a profile (Personal, Work, …), by the profile's membership;
  - **City or country**: one of the places people on the page live in, with its count;
  - sliders: **Max people** (the most connected first, 5,000 by default) and **Minimum link
    strength**. The default, **Any positive link**, includes links weaker than 1.
    **Show people with no links** also keeps people without a qualifying link, subject to the other
    filters and the people cap. Higher whole steps hide weaker links and people left with none
    by the filters.
  - **Reset** returns every filter and Circle size to its default.
- The simulation is mux's own code (no library): no maintained Compose Multiplatform force-graph
  library exists.
- **Opening quickly.** The first computation after the app starts is the slow one (on a copy of a
  real phone's data, about 0.8 s on a Mac, most of it loading the gazetteer for people's cities;
  the edges and circles take under 0.1 s). So the core computes the network in the background 20
  seconds after it starts, once, when the [wake policy](battery.md) allows background work; and
  while the rail offers Graph, the app fetches the network 25 seconds after the hub shows and
  decodes the 60 most connected people's pictures. The page then opens from the app's copy, which,
  like the core's, is kept for 10 minutes.
- The data comes from the core's `graph.network` (see [core-api.md](core-api.md)), computed from
  the same in-memory edges as the profile's connections: each person with their circle, how
  connected they are, the networks they can be reached on, whether the user chats with them, star
  and cadence, city and country, and the profiles they are in; and each circle with its name. It
  also carries **the user**, for Show me: the self person to draw (the lowest-numbered self person,
  with the first picture any self person has) and the user's links to the people in the result.
- In the unlinked view, Graph also includes stored directory-only people known to the selected
  profile's accounts. It uses the same account and directory evidence as account search. A contact
  can show here before any chat exists. Merely finding someone through a lookup or a search does
  not add them. Hidden people remain hidden and this view adds no conversation or inferred link.

## Add more sources

One sheet lists the sources that feed the people graph and are not on yet, each with one line on
what it adds and the action that already turns it on elsewhere. It never turns anything on by
itself: the user taps each source, and each asks for its own permission or sign-in.

| Source | What it adds | Action |
|---|---|---|
| Phone contacts | Links chats and email to the same person by number and address, with birthdays, addresses and employers | **Use phone contacts**, which asks for the contacts permission ([contacts.md](contacts.md#phone-contacts-on-android-p1)) |
| Call history | Who called whom, beside their chats | **Use phone call history** ([phone.md](phone.md)) |
| Phone calendar | Meetings, which link the people in them | **Use phone calendar** ([calendar-meetings.md](calendar-meetings.md)) |
| Text messages | SMS conversations from the phone | **Use phone SMS**, only where Accounts offers it ([phone.md](phone.md)) |
| Google Photos | Faces, places and dates from a Takeout export | Opens the Google Photos settings page ([google-photos.md](google-photos.md)) |
| Email | Shared email threads and signatures | Opens Accounts with **Add account** ([email.md](email.md)) |

- Sources the device cannot offer (phone sources off Android) are left out. A connected source
  shows as **On**.
- The sheet opens from the [Map](#map)'s empty note and the [Graph page](#graph-page)'s card.
- **Once, after the first chat account connects.** When a chat account first finishes connecting,
  the hub shows one non-blocking card, "Add more sources to fill your people graph", with
  **Add sources** and **Not now**, while at least one source is still off. Either button, like
  opening the sheet from it, retires the card for good on this device.

## Sharing a picture

The Graph page and the Map each have **Share**. It opens a **framing mode** over the live view:

- **The frame.** A frame over the view marks what will be shared. It starts square, as wide as
  the view allows (with a margin) and centred in the space above the controls. Dragging the handle
  on its top or bottom edge moves **both** edges together, so the frame always stays centred; its
  height goes from a third of its width up to the space available. Under the frame the view stays live: the user pans and pinch-zooms the graph or the
  map to choose what is inside. Outside the frame is slightly dimmed, and a camera badge on the
  frame's top left corner shows that this area is the picture.
- There is no text over the framing mode.
- **Floating controls** at the bottom: **Names**, a chip with a check mark while names show and
  none when they are hidden (circle and person names on the Graph page, place names on the Map,
  applied live while framing; names show by default, and the choice is kept while the page is open),
  **Cancel** (also the system
  Back) and **Share**. The page's usual floating controls hide while framing.
- **Share** renders exactly the framed area, drawn again at up to twice the screen's resolution
  (at most 2,048 pixels on its longer side, never below the screen's own), adds the branding and
  opens the phone's share sheet. Each share overwrites the cached `mux-share.png` and gives the
  receiving app a read-only `content://` link.
- **Branding**, only in the shared image (never while framing): the `mux` logo mark and the
  wordmark "mux" in the bottom right corner, sized to the picture (the mark about a fifteenth of
  its shorter side, between 32 and 160 pixels), with no box behind them; a soft shadow keeps them
  readable on any picture. There is no other footer. A shared Map picture also carries the small
  "© OpenStreetMap contributors" attribution at its bottom left, as the tile licence asks. While
  framing the Map, people are drawn at their city and photos, live locations, presence dots,
  story rings and exact homes are hidden. If a live share or a Find device positioned the current
  camera, the share frame starts with the world view
  (see [Layers](#layers)).
- Nothing is uploaded by `mux`; what the user shares it with is up to them.

## Connections

Graph links the user's people to each other from what `mux` already holds. A link is an **edge**
between two persons, with its kinds, a weight and the evidence behind it. Edges are computed from
the main store and Graph's claims when asked for and kept in memory for an hour; nothing about them
is sent anywhere.

### Edge kinds

| Kind | From | Weight |
|---|---|---|
| `group` | Both are members of the same group chat, or of the same group on an account's roster (see [directory.md](directory.md#rosters)), with at most 50 members; a group either left counts for the time they were both in it | 1 for a group of 3, falling with size (2 ÷ log₂ of the member count) |
| `thread` | Both were addressed together on an email (from, to or cc, at most 20 people on it), including email the history pass read only the headers of (see [directory.md](directory.md#history-pass)) | 0.5 per email, at most 3 |
| `meeting` | Both attend the same device calendar event, unless it was cancelled or the user declined it, including events the history pass counted (see [directory.md](directory.md#history-pass)) | 1 per event, at most 4 |
| `org` | Both work at the same `org` (card company), a company on at most 50 people | 1.5 |
| `photo` | Both are tagged in the same Google Photos photo (at most 20 people tagged in it) | 0.25 per photo, at most 3 |
| `introduced` | An email whose subject is an introduction ("Intro", "Introduction", "Introducing", "Meet …", "Connecting you", Slovak "Zoznámenie", "Predstavujem") names both | 1 |
| `gh_thread` | Authored activity in the same GitHub issue or pull request that the authenticated account also took part in (at most 10 writers for edges) | 0.25 per thread, at most 1.5 |
| `family` | A relation on one's contact card ("Spouse", "Mother", "Brother", any label) names the other: the relation's name equals exactly one other person's contact card name, or, with no such card, exactly one known person's full name | 3 |
| `household` | Their contact cards carry the same street address (compared as normalised text, an address with a street and not only a city), shared by at most 8 people | 2 |
| `label` | Their contact cards carry the same label the user made ("Family", "Climbing club"), a label on at most 50 people | 1 per label, at most 1.5 |

- The group-size limit includes the user once. If a linked roster reports more than 50 members or
  cannot establish the group size, a partial chat member list does not make that group small. A
  complete current roster supplies the members of its linked chat, including members missing
  from the chat’s initial sync.
- Mail marked as bulk by its headers does not establish a relationship, create a Graph link, or
  become a source of general facts from email text. The dedicated event and network email readers
  still use their own templates.
- Graph and Map admit known people, contact cards, named Google Photos people and confirmed
  roster relationships such as friends and connections. Incidental observations stay searchable.
  An issue or pull request contributes GitHub contacts only when its exact account has an authored
  item in it. The user and people hidden from Graph are excluded. Nodes are people. A repository,
  organization or thread supplies evidence rather than a node. Explicit saved links remain
  available for in-scope contacts.
- A `thread` edge and the user's `chat` link count each email once. For a pair of people the
  `thread` count is the larger of the stored emails that name both and the history pass's
  co-recipient count (`mail_pair`, see [data-model.md](data-model.md#email-correspondents)); the
  `chat` count is the person's messages plus the larger of their stored emails and the history
  pass's correspondent count (received plus sent). A history row counts when its last message is
  within the window; its count is the whole history's. A header-only count has no subject, so it
  adds no named evidence.
- A `meeting` edge and the user's `meeting` link count each event once the same way: the larger of
  the stored events and the history pass's count from the calendar accounts' rows. A history count
  has no title, so it adds no named evidence.
- Each edge keeps up to 5 named pieces of evidence per kind (the group's title, the email's subject,
  the event's title, the org's name, the photos' cities, the repository, team or organization), so
  **how they know each other** can be said in words: "Both participated in example-org/api#12",
  "Both wrote in example-org/api#212".
- A `photo` link says how many photos and the month of the last: "12 photos together, last in
  Aug 2026".
- A `family` link says the relation and whose card states it: "Spouse on Bob's contact card". A
  `household` link names the address: "Same address on their contact cards: 12 Example Street". A
  `label` link names the label: "Both labelled Family in your contacts".

### Links to the user

The user's own links, kept beside the edges and used only by the Graph page's **Show me**. A person linked to two of the user's addresses has one link to the canonical self person,
and an item that holds several of them counts once. The people are the same as for
edges (never a self person, never someone hidden from Graph). A link's weight is the sum over its
kinds:

| Kind | From | Weight |
|---|---|---|
| `chat` | Messages and emails in the user's own thread with the person (the last 3 years, as for emails and meetings), including email the history pass counted from headers; a one-to-one thread the history pass found without a chat in `mux` counts as one message, with evidence "Chatted (2019–2022)" | log₂(1 + n) ÷ 2 for n of them, at most 4 (1 gives 0.5, 3 give 1, 15 give 2, 255 give 4) |
| `call` | Calls in that thread (the last 3 years) | 1 per call, at most 3 |
| `group` | A group chat the user has not archived, or a roster group the account is still in, with at most 50 members (the user is in each) | as `group` above |
| `thread` | An email with at least two other people on it, at most 20 (a one-to-one email is `chat`) | as `thread` above |
| `meeting` | A device calendar event the person attends, unless it was cancelled or the user declined it, including events the history pass counted | as `meeting` above |
| `photo` | A Google Photos photo the user is tagged in with the person | as `photo` above |
| `gh_thread` | The user and this person authored activity in the same saved GitHub issue or pull request | as above |
| `family` | A relation on the user's own contact card names the person, or a relation on the person's card names the user | as `family` above |
| `household` | The person's card carries the same street address as the user's own card | as `household` above |

They are never part of circles, bridges, Connections or a person's strength.

### Circles

The user's whole network falls into circles:

- **Circles** are clusters of linked people, found by greedy modularity merging over the weighted
  edges, run in a fixed order so the result is the same every time for the same data. Circles of
  fewer than 3 people are not shown. A circle is named after the group chat that links the most of
  its members, else their most common employer, else their most common city, else "<first
  member>'s circle".
- **Bridges** are people with links into two or more circles.
- Circles are suggestions, not structure: nothing in chat changes.

### In search

While Graph is on, hub search (see [views.md](views.md#hub-search)) also finds people by what Graph
knows, which answers "Who do I know at…":

- **Employers** (card companies): "Initech" finds everyone at Initech, "Works at Initech".
- **Places**: a city, region or country from the people's card addresses: "Lisbon" finds everyone
  who lives there, "Lives in Lisbon".
- **Group chats**: "Climbing" finds every member of a group chat with that in its title, "In the
  group 'Climbing'".
- **Circles**: a circle's name finds its members, "In the circle 'Climbing'".
- Starred people and people with a hand-set cadence rank a little higher (see
  [views.md](views.md#ranking)).
- The core keeps an index of these terms in memory, built when Graph opens and rebuilt in the
  background when Graph's data changes or after an hour, so a search never waits for circles to be
  recomputed; until the rebuild finishes, search uses the previous index. With Graph off or
  paused, search finds none of these and works as before.

## Privacy

- Graph's data about other people lives only in `graph.db`, is never logged (the log never
  holds names, dates or addresses from Graph), is never sent anywhere except contacts' address
  text to the phone's geocoder while exact addresses are on, and is deleted whole with
  **Delete Graph's data**, per source with **Forget**, or per person with **Hide from Graph**.
- Graph keeps no track of where anyone is and polls no presence or last-seen. The hub's online
  tier uses the presence the connected sessions receive (see
  [contact presence](chat-networks.md#contact-presence)). The user's own presence follows
  [Incognito and presence](safety.md#incognito-and-presence): in Incognito nothing of the user's
  is broadcast, and others' presence is still read when it arrives. Presence is held in memory or
  in the existing provider status snapshot and is never a Graph fact. Places are city
  centroids from the gazetteer; the one precise point Graph keeps is a contact card's own address,
  geocoded only while the user has turned on [exact addresses](#exact-addresses). The Google
  Photos index keeps a photo's city and its location rounded to about 10 km, never the precise
  point.
- Graph's only requests are Telegram's story and birthday calls on the Telegram connection, within
  the limits above, the GitHub people pass on each GitHub account's token (paced at a tenth of
  GitHub's limits, see [github.md](github.md#pacing)), the ICS feeds the user adds, map tiles, and,
  while exact addresses are on, contact addresses sent to the phone's geocoder.
- The GitHub people pass keeps its sync state (each repository's contributors and reviews, the
  organizations' members and teams, cursors and ETags) in the GitHub account's source state in
  `most.db`, as every source keeps its cursors; Graph reads it from there. Forgetting the source,
  Delete Graph's data and removing the account delete it. That pass only reads GitHub source data.

## Compare people

Select two or more people in the active profile to compare their typed contact details,
direct links, mutual acquaintances, shared groups and selected places. Each connection
cites its evidence. A mutual person, group or shared detail counts each selected person
once, even when several sources support the same result. Shared details use the same
typed value normalization as contact details. The Graph view uses the selected people
and their supported direct and mutual links. The Map view uses places from the selected
people's visible, typed location details and resolves them on-device.

Compare uses only accounts, conversations and details available to the active profile.
People excluded from Graph discovery are unavailable in the comparison. Current saved
membership and observed participation have distinct labels. Group email participation is observed. The same group can have both
kinds of evidence, for different selected people. Compare preserves the complete
selected membership and matching counts. Groups, email and meeting records, and
shared company values with more than 50 eligible people do not generate pairwise Graph
links or mutual acquaintances. Compare marks this limit when it applies. Exact
manual links and support from smaller records remain available. Compare reads
saved data and leaves people, groups and links intact.
