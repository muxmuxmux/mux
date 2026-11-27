# Account data exports (plan, 2026-11-25)

Research and design in `plan/`, not the contract. Nothing here is intended behavior until it moves
into the root docs ([google-photos.md](../google-photos.md), [directory.md](../directory.md),
[contacts.md](../contacts.md), [people.md](../people.md), [graph.md](../graph.md),
[login-and-health.md](../login-and-health.md), [safety.md](../safety.md),
[data-model.md](../data-model.md)). The [open questions](#7-open-questions) need Matus's decision
before any doc changes; two of them (Q1 and Q2) contradict rules in safety.md as written today.

**What Matus asked for.** Several services let the user download their own data, and `most`
already imports a few of those downloads. Find every import that exists, and every service whose
export would add to the people graph. Then design one flow for all of them, modelled on Google
Photos. When the user adds an account (Facebook, say), they first sign in as today. Setup then
offers to also import that service's data export, once or on a schedule. Use this only where the
export holds what the bridge or client cannot give, and feed it into the graph.

**How this was checked.**

- Code on `main` at `77390061`:
  - `deliverable/core/sources/fileimport`, `core/sources/gphotos`, `core/api/directoryapi.go`,
    `core/people/engine.go`, `core/graph/edges.go`;
  - `PeopleDirectory.kt`, `GooglePhotos*.kt`, `TakeoutBrowserActivity.kt`,
    `ImportNotification.kt`.
- The root docs listed above, and the plans [people-graph.md](people-graph.md),
  [ai-chats.md](ai-chats.md) and [networks-catalogue.md](networks-catalogue.md).
- Providers' official help pages, linked in the [survey](#2-what-each-provider-exports).

No provider page was signed in to and no export was requested. Help pages from X, Discord, Signal
and PayPal refused the fetcher, so the claims about them come from search snippets of those pages.
Anything not confirmed on an official page is marked **[unverified]**. Meta rarely documents file
names, so every Facebook and Instagram file name and JSON key below is **[unverified]** until it is
checked against a real export.

All examples are fictional: Alice Example, Bob Example, example.com, +1 613 555 0100.

---

## 1. What exists today

Three imports read a file the user downloaded from a service. Two more plans propose more, and
neither is built.

### 1.1 Inventory

| Import | Source and what it reads | Trigger | Code | Into the graph and people | Docs |
|---|---|---|---|---|---|
| **Google Photos Takeout** | Google Takeout, Google Photos only: the JSON sidecar per photo (`title`, `photoTakenTime`, `geoData`, `people[].name`). Media is skipped | **Automated download:** the export-ready email in Gmail → card or bar → in-app Takeout browser (WebView, user signs in) → the core streams each part. **Also** a watched folder (SAF) and a file picker. The export itself is requested by the user, guided by a strip above Google's page | `core/sources/gphotos` (`email.go`, `download.go`, `archive.go`, `parts.go`, `sidecar.go`, `index.go`), `core/api/gphotos*.go`, `TakeoutBrowserActivity.kt`, `TakeoutBrowserPanel.kt`, `ImportNotification.kt`, `GooglePhotos*.kt` | A photo index in `most.db`. Each named face is an identity on `gphotos`, relation `photo`, suggestion-only. `photo` edges, places together, known since, last seen together, an inferred home city, avatars | [google-photos.md](../google-photos.md), [graph.md](../graph.md#from-google-photos), [people.md](../people.md#keys), [safety.md](../safety.md) |
| **LinkedIn `Connections.csv`** | LinkedIn "Get a copy of your data" → Connections: first and last name, profile URL, email | **Manual file pick** of the extracted `Connections.csv`. The **Import connections** button is in the LinkedIn account's directory settings | `core/sources/fileimport/fileimport.go` (`ParseLinkedIn`), `core/api/directoryapi.go` (`directory.import`, `directory.remove_import`), `PeopleDirectory.kt` | **Contact cards** on LinkedIn's own export contacts network (`fileimport.LinkedInNetwork`), through `devicecontacts.Sync`. Keys: email only. Native ID: the `/in/<slug>`, else `name/<name>` | [directory.md](../directory.md#file-imports), [contacts.md](../contacts.md#network-directories-and-file-imports) |
| **Facebook friends** | Facebook "Download your information" → Friends (JSON): `friends_v2[].name`, or the older `friends[].name` | **Manual file pick** of the extracted `your_friends.json`. The **Import friends** button is in the Messenger account's directory settings | Same package (`ParseFacebook`, with UTF-8 mojibake repair) | **Contact cards** on `fbexport`, name only, native ID `name/<lower-case name>` | Same |
| *(adjacent)* **ICS feeds** | ICS calendar feeds the user pastes (Luma, Meetup) | Hourly fetch of a URL | `core/graph/ics.go` | Events with attendees → `meeting`-like evidence | [graph.md](../graph.md#events-from-email-and-calendar-feeds) |
| *(plan only)* ChatGPT and Claude exports | Conversation JSON in a ZIP | Planned manual pick | none | Not people-graph | [ai-chats.md](ai-chats.md) |
| *(plan only, declined)* Amazon `Retail.OrderHistory` | Order history CSV | Planned manual pick ("Phase D") | none | Not people-graph. **Matus declined Amazon order import** | [networks-catalogue.md](networks-catalogue.md) |

No other import exists. A search for vCard, `.mbox`, WhatsApp `_chat.txt`, Telegram `result.json`,
`.csv` and `archive` import paths finds only attachment previews and the ICS parsers.

### QA after the next completed differential Google Photos import

- Before the next **Only new and updated items** import finishes, choose a few people the user
  recently named in Google Photos. Use older photos already indexed in Most and privately note
  which tags and counts are present. Include an unchanged photo as a control if available.
- After all parts of that export finish, check the **Photos** rail and the relevant photo details.
  Compare the number of newly visible names, the number of sampled photos tagged as expected,
  and the corresponding per-person photo counts. A details-only entry is enough to check its
  tags. Opening or downloading an original is unnecessary.
- Record only aggregate results and whether coverage was complete. If an expected tag is absent,
  check its sidecar only if the completed export's metadata is already available. Distinguish
  a missing sidecar, a sidecar with no edited tag, and a delivered changed tag that Most did
  not show. If the metadata is unavailable, leave the cause undetermined.

Most keys a photo by normalized title and capture time in seconds. It has no capture-date
watermark for accepting sidecars in a new part. If Google delivers an older capture with the
same key and changed people, the importer replaces that photo's tags. Part completion and
resume offsets govern archive progress. A changed title or capture time can produce a different
key. The synthetic overlapping-import test verifies the same-key tag update without media
bytes. Whether Google includes old captures after a face-label-only edit is a provider-delivery
question for this QA check.

### 1.2 Rough edges of the two file imports

These were added on 2026-11-23 (`6725d9e4`). They work, but they are hidden and thinner than the
docs say:

1. **Hard to find.** The buttons appear only under the directory settings of a connected LinkedIn
   or Messenger account, below **Remove synced contacts**. Neither is offered at Setup or on the
   Accounts page, which explains why Matus did not know about them.
2. **The user has to unzip the export.** The picker wants the extracted `Connections.csv` or
   `your_friends.json`. The core then reads the whole file into memory (`os.ReadFile`) by path. It
   does not use the descriptor path or the zip reader that Google Photos has.
3. **The dates are dropped.** `Connected On` (LinkedIn) and each friend's `timestamp` (Facebook)
   are not read, though they are the most valuable fields: "since when".
4. **The docs promise more than the code reads.** directory.md says company and position are read
   from `Connections.csv`. `ParseLinkedIn` keeps only the name, URL slug and email. Company and
   position never become `works_at` claims.
5. **Name-only cards act as glue.** Both imports become contact cards. The people engine treats
   both export networks as address books (`contactNetworks` in `core/people/engine.go`). So people.md
   rule 3 applies: a chat identity whose full name uniquely equals a Facebook friend's name is
   **linked automatically**. Google Photos names are deliberately kept out of rule 3 because "a name
   alone never merges". A Facebook name is just as weak. Every friend also lands in the `card`
   tier, so 1,500 Facebook friends become 1,500 "address book" people in search, suggestions and
   Graph.
6. **Same names are deduplicated away.** `ParseFacebook` drops a second friend with the same
   display name, since the native ID is the name. Two friends both called "Alice Example" become one.
7. **One account per network.** directory.md says "one account per import file's owner". The code
   writes one fixed account per export network, so a second LinkedIn or Facebook profile's import
   replaces the first.
8. **Shown as "In your contacts".** The provenance is `card`, not `directory` with relation
   `friend` or `connection`, as directory.md's table says.
9. **No refresh.** Nothing reminds the user, and nothing notices a newer export.

The framework below fixes all nine by moving these two imports onto it.

### 1.3 What the bridges already give, and the gap

| Network | Bridge or client gives | Gap an export fills |
|---|---|---|
| Messenger / Facebook | Chats and their participants. Live friend search while typing; paging friends is forbidden (safety.md) | The **whole friends list with "friends since" dates**. History from before the bridge (non-E2EE threads). Event responses, groups |
| Instagram | DMs and their participants | **Followers and following with dates**, close friends, older DM threads |
| LinkedIn | Conversations. Live typeahead search; paging connections is forbidden | **All 1st-degree connections with "connected on" date, company and position**, invitations, endorsements and recommendations |
| Telegram | Contacts (`contacts.getContacts`, no dates), chats, birthdays, stories | **When each contact was added**, a frequent-contacts rating, history of left chats |
| X | DMs | **Followers and following** (IDs only) |
| WhatsApp | Address book, chats, statuses | Little. Per-chat exports give old history counts |
| Discord | DMs and the guilds the user picks | **Friends list** **[unverified]** and the full DM history |
| Google | Phone contacts (Android sync), Gmail, phone calendar | Little that the phone lacks. Google Chat history before the bridge. On-device Timeline places |
| Services without a bridge (Snapchat, Steam, Strava, Venmo, Splitwise, Airbnb) | Nothing | Friends with dates (Snapchat, Steam), counterparties (Venmo, Splitwise), trips (Airbnb, Uber) |

---

## 2. What each provider exports

### 2.1 Survey table

"Schedule" means the provider repeats the export by itself. "Auto" says how far a WebView flow is
plausible:

- **G**: guided, where the user clicks on the provider's page under `most`'s guide strip, as Google
  Photos does today;
- **D**: `most` catches the download in the WebView and streams it;
- **R**: `most` could script the request itself, which is a terms-of-service question (see
  [Q1](#7-open-questions)).

| Provider | Useful for the people graph | Format, size | Request → delivery | Schedule | Time | Expiry | Auto | Terms concern |
|---|---|---|---|---|---|---|---|---|
| **Facebook** "Download / Export your information" (Accounts Center) | Friends with timestamp; sent, received and removed requests; followers and following; own profile (birthday, work, school, places, family members); non-E2EE Messenger threads (participants, messages); groups; event responses; tagged photos; comments and reactions | **JSON** or HTML ZIP. Pick categories, date range and media quality. Without media, tens to hundreds of MB **[unverified]** | Web or app form; the password is asked first, maybe a checkpoint → email and notification → "Available downloads" | **No** for a download to the device. "Transfer to an external service" can repeat | minutes to days **[unverified]** | **4 days** | G, D; R risky | Meta Terms §3.2(3): no automated collection "regardless of whether logged-in" |
| **Instagram** (same Accounts Center) | `followers_1.json`, `following.json` with timestamps, close friends, synced contacts (names and phones), DM threads, own date of birth | JSON or HTML ZIP | Same, password-protected; "can take up to 30 days" | No | hours to 30 days | 4 days | G, D | Same as Facebook |
| **Messenger E2EE** | Encrypted chat history, which Facebook's export does not include after the E2EE cut-over **[unverified]** | ZIP **[unverified]** | messenger.com → Privacy & safety → E2EE chats → Message storage → **Download secure storage data**, with the PIN | No | minutes | n/a | G, D | Same |
| **WhatsApp** account info | Own profile, group names (no members), contacts as numbers only **[unverified]** | ZIP report | Settings → Account → Request account info (phone) | No | ~3 days | limited, shown in app | none (in-app only) | Low value. Skip |
| **WhatsApp** Export chat | One chat's messages as `_chat.txt`, with sender names | TXT or ZIP, through the share sheet | Per chat, in the app | No | instant | n/a | **Share target** | none. Counts only |
| **Google Takeout**: Contacts, Calendar, Chat, Maps saved places, Mail | Contacts as vCard (birthdays, orgs, addresses); Calendar as ICS with attendees; Google Chat `group_info.json` (members with email) and `messages.json`; saved places | `.zip` or `.tgz`, parts of 1 to 50 GB | takeout.google.com → email link | **Every 2 months for 1 year** | minutes to days | **~7 days, 5 downloads** | G, D (built) | Google's terms only forbid automation that violates robots.txt. The in-app sign-in may be refused (`disallowed_useragent`) **[unverified for takeout.google.com]**, though it works today for Google Photos |
| **Google Timeline** (on device since 2024 to 2025) | Visits and trips | `Timeline.json` | Android Settings → Location → Timeline → Export **[unverified path]** | No | instant | n/a | file pick | none |
| **LinkedIn** "Get a copy of your data" | `Connections.csv`: First Name, Last Name, URL, Email Address (when shared), Company, Position, **Connected On**. Also `Invitations.csv`, `messages.csv`, `Endorsement_Received_Info.csv`, `Recommendations_Received.csv`, own `Positions.csv` and `Education.csv`, `ImportedContacts.csv` **[file names unverified]** | ZIP of CSVs, KB to a few MB | Settings → Data privacy → Get a copy. **"Fast file"** (pick categories, ready in ~10 minutes) or the full archive (24 to 48 hours) → email and the same page. "Not available on mobile" | No | 10 minutes for the fast file | **72 hours** | G, D (desktop-mode WebView) | **Highest.** The User Agreement bans "scripts, robots … browser plugins". Do not script |
| **X** archive | `follower.js`, `following.js` (account IDs only, **no dates**), `direct-messages*.js`, `contact.js` | ZIP of `window.YTD…` JS-wrapped JSON plus an HTML viewer, MB to GB | Settings → Your account → Download an archive; password and code → email and in-app notice | No; about once per 30 days **[unverified]** | 24 hours or more | ~7 days **[unverified]** | G, D | Automation rules forbid non-API browser automation |
| **Telegram** | `contacts.list[]` (name, phone, **date added**), `frequent_contacts` (rating), chats, left chats, profile pictures | JSON (machine-readable) or HTML, made locally | **Telegram Desktop only** → local folder. Also the official **Takeout API** (`account.initTakeoutSession`) | n/a | instant; a 24-hour hold on a new session **[unverified]** | n/a | **Through the existing MTProto session**, no file | Low: an official API |
| **Discord** data package | Per-channel and DM messages, servers, friends and block list (`account/user.json` `relationships`) **[unverified]** | ZIP of JSON and CSV | Settings → Data & Privacy → Request data → email | No; one pending request | up to 30 days | 30 days | G, D | Bans self-bots. Do not script |
| **Reddit** | Messages, chat history, subscribed subreddits, pseudonymous usernames | ZIP of CSVs | reddit.com/settings/data-request → Reddit inbox | No | 1 to 30 days **[unverified]** | ? | G | Low value. Skip |
| **Slack** | Workspace export is admin-only (Free/Pro: public channels only) | ZIP of JSON | Admin only | Business+ only | – | – | none | Not for members. Skip; the bridge already lists members |
| **Signal** | Account data report (no messages). Backups are end-to-end encrypted; there is no portable export | TXT/JSON | In the app | – | – | – | none | Nothing beyond the bridge. Skip |
| **Snapchat** "My Data" | `friends.json` (display name, **creation timestamp**) **[unverified]**, saved chats, Snap metadata, location history | ZIP, JSON or HTML, small without memories | accounts.snapchat.com or the app → email and "See exports" | No | ≤ 7 days | ? | G, D | Terms bar automation **[unverified]** |
| **TikTok** | Following and followers with dates, DMs **[unverified]** | TXT or JSON | **In the app** → download in the app | No | hours to days | ~4 days **[unverified]** | file pick | Low value |
| **Apple** privacy.apple.com | iCloud Contacts (vCard), Calendars (ICS), Photos (with EXIF), Game Center **[unverified]**. No iMessage | Parts of 1 to 25 GB | Web form with 2FA → notice | No | ≤ 7 days | 14 days | G | On macOS, Contacts.framework, EventKit and `chat.db` are better. Skip |
| **Microsoft / Outlook.com** | **Outlook contacts CSV** (People → Manage → Export contacts: names, emails, phones, birthday, company); Teams Free contacts CSV; the privacy dashboard has no contacts. Skype export closed on 15 Jun 2026 | CSV, instant | One click → direct download | No | instant | n/a | G, D (easy) | Low; the Outlook account already uses IMAP |
| **Steam** | Friends with **`friend_since`** (Web API `GetFriendList`, the user's own key) | JSON API | API key from steamcommunity.com/dev/apikey | n/a | instant | n/a | API, no WebView | Steam Web API terms; fine for one's own key |
| **Strava** | Activities with GPS (places, trips); followers and clubs **[unverified]** | ZIP of CSV plus FIT/GPX | Settings → Download or delete your account → email | No | hours | ? | G, D | Low |
| **Spotify** | `Follow.json` holds **counts only** | JSON | Privacy page → email | No | 5 to 30 days | ? | – | **No people value. Skip** |
| **Uber** | Trips (times, places), saved places; no co-riders | ZIP **[unverified]** | Privacy Center → email | No | 1 to 3 days **[unverified]** | ? | G, D | Places only |
| **Airbnb** | Reservations, **messages with hosts and guests**, reviews | HTML, JSON or Excel | Account → Privacy → Request your personal data → email | No | days to weeks | limited | G, D | Trips and some people |
| **Booking.com** | Trips | ? | EEA: Privacy & Data Management. UK: a data-portability API for registered recipients | No | ? | ? | G | Trips only |
| **Amazon** | Orders, ship-to names | CSV | Privacy Central → email | No | hours to a month | ? | – | **Declined by Matus. Not planned** |
| **Venmo** | Statement CSV per month: **counterparties**, dates, notes | CSV | Statements page or the app | No | instant | n/a | file pick | Payment apps fight bots hard. Never script |
| **PayPal** | Activity download: name and email of counterparties **[unverified for personal accounts]**, up to 7 years in 12-month requests | CSV | Activity → Download | No | minutes | ? | file pick | Same |
| **Splitwise** | Per-group and per-friend CSV of shared expenses; an official OAuth API too | CSV or API | Export as spreadsheet | n/a | instant | n/a | file pick or API | Low. Real friend groups and trips |
| **Mastodon** | Follows, lists, blocks (instant CSV) | CSV | Settings → Import and export | n/a | instant | n/a | G, D | Low risk, low value |
| **Bluesky** | Follows in the repo `.car`; also public through the API | CAR | Settings → Export my data | n/a | instant | n/a | API better | Low |
| **Luma, Partiful** | Guest list CSV, **only for events the user hosted** | CSV | Host's Guests tab | n/a | instant | n/a | file pick | Low. ICS feeds already cover attended events |
| **Tinder, Hinge** | Matches and messages | ZIP | Data request → email | No | days | ? | – | **Highly sensitive.** Not proposed |

Sources:

- Facebook: <https://www.facebook.com/help/212802592074644>,
  <https://www.facebook.com/help/930396167085762>, <https://www.facebook.com/terms>,
  <https://developers.facebook.com/docs/development/terms-and-policies/automated-data-collection/>
- Instagram: <https://www.facebook.com/help/instagram/181231772500920>
- Messenger E2EE: <https://www.messenger.com/help/820525008940780/>
- WhatsApp: <https://faq.whatsapp.com/526463418847093>,
  <https://whatsapp.com/faq/en/android/23756533>, <https://faq.whatsapp.com/1180414079177245>
- Google: <https://support.google.com/accounts/answer/3024190>,
  <https://support.google.com/contacts/answer/7199294>,
  <https://support.google.com/maps/answer/14169818>,
  <https://developers.googleblog.com/2021/06/upcoming-security-changes-to-googles-oauth-2.0-authorization-endpoint.html>
- LinkedIn: <https://www.linkedin.com/help/linkedin/answer/a1339364>,
  <https://www.linkedin.com/help/linkedin/answer/a566336>,
  <https://www.linkedin.com/help/linkedin/answer/a1341387>
- X: <https://help.x.com/en/managing-your-account/how-to-download-your-x-archive>,
  <https://help.x.com/en/rules-and-policies/x-automation>
- Telegram: <https://core.telegram.org/import-export>, <https://core.telegram.org/api/takeout>,
  <https://telegram.org/blog/export-and-more>
- Discord: <https://support.discord.com/hc/en-us/articles/360004027692>,
  <https://support.discord.com/hc/en-us/articles/360004957991>
- Reddit: <https://www.reddit.com/settings/data-request>
- Slack: <https://slack.com/help/articles/201658943-Export-your-workspace-data>
- Signal: <https://support.signal.org/hc/en-us/articles/5538911756954-Requesting-your-account-data>,
  <https://signal.org/bigbrother>
- Snapchat: <https://help.snapchat.com/hc/en-us/articles/7012305371156>
- TikTok: <https://developers.tiktok.com/doc/data-portability-api-download>
- Apple: <https://support.apple.com/en-us/102208>
- Microsoft:
  <https://support.microsoft.com/en-us/outlook/export-contacts-from-outlook-com-or-outlook-on-the-web>,
  <https://support.microsoft.com/en-US/teams/free/settings/export-or-delete-your-data-in-microsoft-teams-free>,
  <https://support.microsoft.com/en-us/skype/skype-is-retiring-in-may-2025-what-you-need-to-know-2a7d2501-427f-485e-8be0-2068a9f90472>
- Steam: <https://partner.steamgames.com/doc/webapi/ISteamUser>
- Strava:
  <https://support.strava.com/hc/en-us/articles/216918437-Exporting-your-Data-and-Bulk-Export>
- Spotify: <https://support.spotify.com/us/article/understanding-my-data/>
- Uber: <https://help.uber.com/h/3d476006-87a4-4404-ac1e-216825414e05>
- Airbnb: <https://www.airbnb.com/help/article/3255>
- Booking.com: <https://www.booking.com/content/dma.en-gb.html>
- Amazon: <https://www.amazon.com/hz/privacy-central/data-requests/preview.html>
- Venmo: <https://help.venmo.com/hc/en-us/articles/360016096974>
- PayPal: <https://developer.paypal.com/docs/reports/online-reports/activity-download/>
- Splitwise: <https://splitwise.uservoice.com/knowledgebase/articles/88333>
- Mastodon: <https://docs.joinmastodon.org/user/moving/>
- Luma: <https://help.luma.com/p/download-guest-csv>
- Partiful: <https://help.partiful.com/hc/en-us/articles/26506705696155>
- Tinder: <https://www.help.tinder.com/hc/articles/115005626726>

### 2.2 What the survey means for the design

- **Only Google repeats an export by itself.** For every other provider, "monthly" means `most`
  starts a new request each time: either the user taps through a guided page, or `most` scripts it
  (Q1).
- **The usual shape is: a request in a web form, then an email when it is ready, then a download
  behind a sign-in.** `most` already reads the user's Gmail, so the Google Photos pattern of
  spotting the email and downloading in the WebView carries over directly. Expiry is short: 72 hours
  for LinkedIn, 4 days for Meta, about 7 days for Google. So the notification "Your Facebook data is
  ready" matters.
- **Every high-value provider's terms forbid automated collection**: Meta §3.2(3), LinkedIn, X and
  Discord. Downloading one's own export with a session the user signed in to by hand is the
  provider's own feature used as intended. Scripting the clicks that request it is the grey part.
- **Telegram is the odd one out.** Its export is an official API (Takeout) on the session `most`
  already holds, so no file or WebView is needed.
- **Minimal selection works everywhere it matters.** Meta, LinkedIn (fast file), Snapchat and
  Discord let the user pick categories, and Meta lets them skip media. A
  friends-and-connections-only export is kilobytes to a few MB, not GB.

---

## 3. The framework: optional data exports per account

### 3.1 Shape

An **export** is an optional extra on an account, with its own schedule, sign-in, progress and
status. Google Photos becomes the first export, provider `google`, product `photos`. Its code
generalises into a shared package with one **provider recipe** and one or more **parsers** per
provider.

```
 Setup ─▶ schedule ─▶ request (guided, or scripted after Q1) ─▶ wait for the "ready" email
   ▲                                                              │
   │                           remind if no email in N days ◀─────┤
   │                                                              ▼
 next due ◀── done ◀── parse entries (streamed) ◀── download in core ◀── WebView sign-in and confirm
```

Accounts fall into two kinds:

- **On a connector account** (Facebook through Messenger, Instagram, LinkedIn, X, Discord,
  Telegram): the export shows as a section of that account's settings and a second line on its
  Accounts row.
- **Export-only** (Snapchat, Steam, Venmo, Splitwise, Airbnb, Google Photos today): an Accounts
  card of its own, like Google Photos (`<provider>:export`), listed under **Add a network** as
  "Snapchat (data export)".

### 3.2 Setup

After a sign-in succeeds (or when an export-only account is added), Setup shows one more step for
providers with a recipe:

> **Also import your Facebook friends?**
> Facebook can send you a copy of your data. most reads only your friends list and when you became
> friends, and nothing else, so it can show who you know and since when. It keeps no messages or
> photos from it.
> ○ Every 3 months (recommended) ○ Every month ○ Once ○ Not now

- The choice is per account, and changeable later in the account's **Data export** section.
- **"Not now"** offers it again only from that section, never as a nag.
- **Default cadence per provider:** friends lists change slowly, and every request costs the user a
  password prompt.

  | Provider | Default | Options |
  |---|---|---|
  | Google | the provider's own schedule, every 2 months for a year | as Takeout allows |
  | Facebook and Instagram | every 3 months | monthly, every 3 months, once |
  | LinkedIn | every 3 months | monthly, every 3 months, once |
  | X, Snapchat, Discord | once, then **Remind me** every 6 months | once, remind |
  | Telegram (API) | monthly, silent | monthly, weekly, off |
  | File-only providers (WhatsApp chats, Venmo, PayPal, Splitwise, Timeline) | none | Import a file… |

- **Meta's two profiles share one export.** Accounts Center exports Facebook and Instagram from
  one form (pick the profile). A Facebook export and an Instagram export are two requests, but one
  sign-in.
- **Safety rules apply first.** Setup never offers the export step in the same session as a new
  Meta sign-in. The first export request on a Meta account waits at least a day after its sign-in
  (safety.md's "sessions added days apart" spirit), and the step says "We'll ask Facebook
  tomorrow".

### 3.3 The provider recipe

A recipe is data plus a small amount of code per provider. Its fields:

| Field | Example (Facebook friends) |
|---|---|
| `id`, `title` | `facebook.friends`, "Facebook friends" |
| `account` | the Messenger account, or `facebook:export` |
| `request_url` | `https://accountscenter.facebook.com/info_and_permissions/dyi/` **[unverified]** |
| `selection` | the steps the guide strip shows: Download to device → profile → **Select types** → *Connections* only (Friends, Followers) → date range **All time** → format **JSON** → media quality **Low** → Create files |
| `ready_email` | sender `security@facebookmail.com` or `notification@facebookmail.com` **[unverified]**, a subject pattern, a link host allowlist (`facebook.com`, `bigzipfiles.facebook.com` **[unverified]**), DMARC pass required |
| `download_page` | "Available downloads", on which `most` reads the file links (as on Takeout's Manage page) |
| `reauth` | the password is asked before the download |
| `entries` | which archive paths the parsers want (`connections/friends/*.json`) |
| `parsers` | `facebook.friends`, `facebook.removed_friends`, `facebook.profile` (optional) |
| `expiry` | 4 days |
| `user_agent` | the desktop UA, or the mobile one, whichever the page needs |

**Automation levels.** Each recipe declares the highest level it supports, and the user's
decision (Q1) caps it:

1. **File**: pick a file, share it into `most`, or use a watched folder. Always available.
2. **Guided**: a WebView on the provider's page with the guide strip; the user clicks every
   choice. This is today's Google Photos setup.
3. **Download**: after the user signs in and confirms the account, `most` takes the export's file
   links from the page and the WebView's download listener, then downloads in the core. This is
   today's Google Photos download.
4. **Request**: `most` fills the request form itself (JS in the WebView, clicking the minimal
   selection), and the user only confirms the password. Not built anywhere today: safety.md says
   `most` "never asks Takeout for an export". **Off unless Matus approves it per provider.**

`most` never types a password, solves a captcha or clears a checkpoint. Those always stop for the
user.

### 3.4 The cycle and its states

One row per account export, plus one per requested export:

- **States:** `scheduled` (next due date) → `requested` (when, by whom) → `ready` (email seen,
  expiry) → `downloading` (per part: bytes, offset, state, as in `gphotos` parts) → `done` (counts)
  | `needs_sign_in` | `expired` | `failed`.
- **Due.** When an export is due, `most` posts a notification: "Time to refresh your Facebook
  friends: tap to ask Facebook (1 minute)". At level 4 it requests by itself when the stored session
  still works, and only notifies when it does not.
- **Waiting.** A `requested` export with no ready email after the provider's typical time plus a
  margin (Facebook 3 days, LinkedIn 2 days, X 5 days, Discord 35 days) shows "Facebook hasn't sent
  your data yet" with **Open Facebook's page**.
- **Ready.** The email gets the Google Photos treatment: a chip on its thread, an import bar at the
  top of the conversation, a card in the account's settings, and **a notification "Your Facebook
  data is ready: tap to import"**. That notification is designed but not yet built for Google
  Photos, and here it matters more, because of expiry.
- **Expired** before download: "Links expired on 2 Dec" with **Ask again**.

### 3.5 Stored session

These are the Google Photos rules, extended from "one export" to "the schedule":

- The WebView's cookies for the provider's export host are kept only in the encrypted secret store
  (`secrets.enc`, Keystore-wrapped key) under `export/<provider>/<account>`, never in the database,
  the log, a crash report or an error message.
- They are kept **until the schedule ends**: for "Once", until that export is read or expires; for
  a schedule, until the user turns it off, removes the account, taps **Sign out of the export**, or
  **Forget**. This is longer than Google Photos' "at most a week", and needs a safety.md change (Q2).
- **Reuse versus a new session.** For connector accounts whose login was a WebView cookie login
  (Messenger, Instagram, LinkedIn, X), the export WebView can start from the connector's own
  cookies with the same user agent, so no new device session appears. Otherwise each export
  sign-in is one more "browser" on the account. For Meta that is exactly the checkpoint risk
  safety.md limits (Q3).
- **Every sign-in ends with Confirm account**, naming the profile the page is signed in to, as
  every cookie step does (safety.md).
- **Sign-in needed** (a login page, 401 or 403, or a checkpoint): the cookies are deleted. For an
  export-only account, the account turns **red** on the Accounts page with **Sign in again**. For a
  connector account, the chat badge stays as the connection is, and the row gets a second line in
  the error colour: "Facebook export: sign in again" with **Fix** (Q4). The notification and the
  account's export section say the same.
- **Sign out of the export**, in the export section, deletes the stored cookies and stops the
  schedule. It never signs the account out on the provider's side and never touches other
  sessions.

### 3.6 Download and parsing (shared core infrastructure)

The `gphotos` reader becomes a package `core/sources/exports` (the name is open), with:

- **`archive`**: today's `Visitor`, `ReadStream`, `ReadTgz`, `ReadZipAt` and the streamed-zip
  local-header reader, moved as they are. Each parser declares the entry names it wants, and every
  other entry is skipped without buffering.
- **Range, wanted entries only.** When the server answers `Accept-Ranges: bytes` and knows the
  length, `most` reads the zip's end record and central directory with two small `Range` requests,
  then fetches only the wanted entries by their offsets. A Facebook export with media, or an X
  archive with GBs of media, then costs a few MB. Without `Range`, it falls back to the streamed
  read. This is the "sidecar-only Range fetch" google-photos.md lists as a later step. Building it
  here serves both.
- **`download`**: today's `Downloader` (cookie jar from the secret store, user agent, Wi-Fi-only
  wait, retries 5 s → 5 min, `Range` resume, a stored queue that survives restarts, nothing written
  to disk).
- **`mail`**: a recogniser per recipe (sender, subject, DMARC, the link host allowlist, the expiry
  date), generalised from `gphotos/email.go`. English first, as there.
- **The parser interface:**

  ```go
  type Parser interface {
      ID() string                       // "linkedin.connections"
      Version() int                     // raised when it reads more; triggers a re-read offer
      Wants(path string) bool           // archive entry names, e.g. "Connections.csv"
      Read(ctx context.Context, path string, r io.Reader, out Sink) error // streamed, bounded
  }

  type Sink interface {
      Identity(Ident)                   // network, native ID, name, keys, handle, relation, since
      Claim(Claim)                      // predicate, value, valid_from, method, confidence
      Edge(Edge)                        // two identities, kind, evidence, when
      Interaction(Interaction)          // identity, channel, first/last time, count (no text)
      Place(Place)                      // city from the gazetteer, time span, coarse point
  }
  ```

  The sink batches writes, as `gphotos` writes every 500 sidecars. Parsers never see the network
  or cookies, and are pure functions over bytes, so they are tested with small fictional archives.
- **Generation and removal.** Each finished, complete import is a generation. Identities and
  claims from earlier generations of the same parser that the new one did not see lose their
  export provenance (the directory rule "a finished pass removes what it did not see").
  A partial or failed import removes nothing.
- **Progress and notification.** One notification channel, "Data imports", generalised from
  `ImportNotification.kt`: "Importing Facebook friends · 1,204 people". On finish: "Facebook
  friends · 1,204 friends · 37 new since last time".
- **Accounts status line.** "Export: 1,204 friends · 3 Nov · next ~3 Feb". While it runs:
  "Export: reading". When it waits: "Export: waiting for Facebook's email".
- **The log.** One line per entry read, with counts only (rows, identities, claims, skipped), never
  a name, URL or cookie, as `gphotos` does.
- **Privacy.** Only the fields a parser maps are kept. Message bodies are never stored: message
  threads give **counts and first and last dates per person**, nothing else. Profile data about the
  user themself (their own birthday and employers) is not imported unless a parser needs it for
  "worked together" (Q6).
- **Forget.** **Forget Facebook export data** deletes the parser's identities' export provenance
  (so identities that nobody merged disappear), every observation and claim it supported, the
  edges' evidence, the progress rows and the stored cookies. Removing the account offers the same.

### 3.7 Into people and the graph

**Where export identities live.** An identity goes on the **network the provider's chats already
use**, wherever the export gives that network's native ID or handle. Otherwise it goes on an export
network.

- Instagram usernames go on `instagram`, as the identity's handle. X account IDs go on `x`.
  Telegram contacts go on `telegram`, matched by phone.
- Facebook friends (names only) and LinkedIn connections (slug and URL; the connector's native ID
  is a URN, **[unverified]** whether it can be resolved from the slug without a lookup) go on
  `fbexport` and LinkedIn's export network.
- **Facebook and LinkedIn identities are no longer contact cards.** They become `directory`
  identities with relation `friend` and `connection`, shown as "Facebook friend since 2012" and
  "Connected on LinkedIn since 2019". They leave `contactNetworks` and `addressBooks`.

**Merging: strong versus suggestion-only.**

| Evidence | Strength |
|---|---|
| Phone or email from the export (Telegram contact phones, LinkedIn shared emails, Google Chat member emails, vCard, Outlook CSV) | **Strong key** (rule 1) |
| Same network, same handle or ID (Instagram username = the bridge's `instagram:<username>`; X account ID = the X identity's native ID; Steam ID) | **Same identity**: it is the one the bridge knows, and the export adds facts to it |
| **Same provider, unique exact full name** (a Facebook friend "Alice Example" and the user's only Messenger identity "Alice Example", unique on both sides) | **Proposed strong** (Q5): it is the same Facebook account in all but name collisions; uniqueness guards those |
| A name against other networks (a Facebook friend and a WhatsApp contact) | **Suggestion only** (rule 4), never rule 3, as for Google Photos names |
| Counterparty names (Venmo, PayPal, Splitwise), Airbnb hosts | Suggestion only, and only against `engaged` or `card` people |

**Facts and claims.** New predicates go into the registry:

| Predicate | From | Shown as |
|---|---|---|
| `connected_since` (qualifier: provider, kind friend, connection, follower, following, contact) | Facebook, LinkedIn, Instagram, Snapchat, Telegram, Steam | "Friends on Facebook since Mar 2012", "Connected on LinkedIn since 2019", "Follows you on Instagram since 2021" |
| `works_at` (`observed`, from the connection's Company and Position at export time) | LinkedIn | "Product lead at Initech (LinkedIn, Nov 2026)" |
| `born_on` | Google Contacts vCard, Outlook CSV | birthday, the same as card facts |
| `talked` (interaction counts, first and last) | Facebook, Instagram and Discord threads, WhatsApp chat exports, Telegram `frequent_contacts` | "4,200 messages on Messenger 2011–2019" |
| `ended` (removed friend or unfollowed, with date) | Facebook `removed_friends`, Instagram `recently_unfollowed` | private; shown only on the profile's history |

- **"Known since"** on the profile becomes the earliest of these, Google Photos' first photo and
  the first message: "Known since 2009 (Facebook friends)".
- **Keep in touch** and **fading** use the `talked` history, so a person the user talked to for
  years before the bridge existed does not look new.

**Edges between two other people.**

- Old group threads from Messenger, Instagram and Discord exports, and Google Chat `group_info`
  members, give `group` edges with the same weights as group chats today, at most 50 members, and
  marked "(history)".
- Calendar ICS attendees give `meeting` edges.
- Splitwise groups give `group` edges ("Lisbon trip, Splitwise").
- Followers, friends and connections are user-centred. They are evidence of a relationship (tier
  and suggestions), **not** edges, as in [github-people-graph.md](github-people-graph.md).

**Tiers and flood control.**

- An export person with no conversation is `directory` tier, with relation `friend`,
  `connection` or `follower`. They count as "people the user knows" for suggestions, as Facebook
  friends and LinkedIn connections already do in people.md.
- They become Graph nodes only with a `connected_since` claim **and** some other evidence (a group,
  a meeting, a photo, a message count). A bare 2,000-follower list never floods the Graph page.
- **X and Instagram followers that the user does not follow back** are kept only as counts by
  default (Q7).

**Places and trips** come from Timeline, Uber, Airbnb and Strava. They belong to the user, not to
people: they feed [Tracking](../tracking.md) trips and "In town". They give "places together" only
when a trip's dates and city match a person's photos or messages. Coarse cities only, as for photos.

### 3.8 Where Telegram differs

Telegram needs no export file:

- The bridge's own MTProto session can open a Takeout session (`account.initTakeoutSession`, which
  needs the user's confirmation on another device **[unverified]**) and call
  `contacts.getSaved` (imported contacts with the date added **[unverified]**).
- `contacts.getTopPeers` gives a frequent-contacts rating without Takeout **[unverified]**.
- These run within directory.md's Telegram budget (4 requests a day), a few calls a month, through
  `localmx` without changing the upstream bridge (AGENTS.md), or as a native call like
  `tg.birthdays`.
- A Telegram Desktop `result.json` export is also accepted as a file.

---

## 4. What to build first

### 4.1 Value against effort

| Rank | Provider and parser | Value | Effort | Why |
|---|---|---|---|---|
| 1 | **LinkedIn connections** (fix the existing import) | High: every professional tie with a date and an employer | **S** | Parser exists. Add the dates, company and position, the ZIP, and directory identities instead of cards. The fast file is ready in 10 minutes |
| 2 | **Facebook friends** (fix the existing import) | High: the biggest list, dates back to 2007-era friendships | **S–M** | Parser exists. Dates, removed friends, ZIP, the same-provider name rule (Q5) |
| 3 | **Instagram followers and following** | Medium-high: usernames join the bridge's identities exactly | S | Same Accounts Center export and JSON family as Facebook |
| 4 | **Telegram contact dates and top peers** | Medium: dates and closeness for contacts already merged by phone | S–M | No file. API calls on the existing session |
| 5 | **Shared framework**: recipes, Range wanted-entries, email recognisers, schedule, notification, status | Enabler | **M–L** | Extracted from `gphotos`, which becomes recipe #0 |
| 6 | **Messenger and Instagram thread counts** (`talked`) | Medium: pre-bridge history for Keep in touch and Known since | M | Large inbox folders. Read the JSON for participants and counts only; Range keeps media out |
| 7 | **X followers and following** | Low-medium: IDs only; names need the bridge's lookups within budget | M | Huge archives without Range; the follows list is valuable for people the user already DMs |
| 8 | **WhatsApp "Export chat" share target** | Low-medium: history counts for old chats | S | No WebView. A share target reads `_chat.txt` and keeps counts per sender |
| 9 | **Discord friends** | Low-medium | S once confirmed | 30-day wait; check `relationships` first |
| 10 | **Snapchat friends** | Low-medium | S | Only if Matus uses Snapchat |
| 11 | **Steam friends** (API) | Low | S | Only if used |
| 12 | **Splitwise, Venmo, PayPal counterparties** | Medium for real friends; sensitive | S each, file only | Opt-in; never automated |
| 13 | **Google Takeout extras** (Contacts, Calendar, Chat) | Low: the phone already syncs contacts and calendar | S | Add as optional products on the existing Takeout schedule; Google Chat `group_info` for history only |
| 14 | **Timeline, Uber, Airbnb** (places and trips) | Medium for Tracking, low for people | M | A separate trips plan |
| – | Spotify, Reddit, Slack (member), Signal, Apple, WhatsApp account info, TikTok | none or low | – | Not proposed |
| – | Amazon | – | – | **Declined by Matus** |
| – | Tinder, Hinge | – | – | Too sensitive; not proposed |

### 4.2 Phases

**Phase A: fix what exists (S, no new network access).**

- Move `fileimport` onto the parser interface and the shared archive reader. Accept the provider's
  ZIP (and the bare file), by descriptor, streamed.
- LinkedIn gets `Connected On`, Company and Position: `connected_since` and `works_at` claims.
  Facebook gets `timestamp` and `removed_friends`. Keep friends with the same name apart.
- Both become `directory` identities (`friend` and `connection`), not contact cards. They leave
  rule 3 (and `contactNetworks` and `addressBooks`). Add the same-provider name rule if Q5 says yes.
- One account per export owner.
- Surface it: a **Data export** section in the LinkedIn, Messenger and Instagram account settings,
  and an "Import your … export" row on the account after sign-in. **File** level only.
- Docs: directory.md "File imports", contacts.md, people.md rule 3, graph.md (predicates), a new
  `data-exports.md` root doc.

**Phase B: the framework with Google Photos as recipe #0 (M–L).**

- Extract `core/sources/gphotos/{archive,download,email,parts}` into `core/sources/exports` with
  the recipe, cycle and session model.
- Generalise `TakeoutBrowserActivity` into an export browser (guide strip, confirm account, catch
  downloads), and `ImportNotification` into "Data imports".
- Add the Range wanted-entries reader, which also gives Google Photos its later "faces from the
  export" step.
- Add the **ready** notification. No behaviour change for Google Photos besides that notification
  and the shared code.

**Phase C: Meta and LinkedIn at Guided and Download levels (M).**

- Recipes for Facebook friends, Instagram follows and LinkedIn connections (fast file): guided
  request, the email recogniser, WebView download, schedule reminders, the stored session to the
  schedule's end, account status lines and failing states.
- Request level (4) only if Q1 says yes, and then per provider.
- Respect the Meta pacing rule (Q3).

**Phase D: Telegram through the API, and Instagram and Messenger thread counts (M).**

- The `talked` predicate, Known since and Keep in touch using history.

**Phase E: the long tail, on demand (S each).** WhatsApp chat share target, X, Discord, Snapchat,
Steam, Splitwise, Venmo and PayPal, Google Takeout extras, places from Timeline, Uber and Airbnb,
each only after Matus says he uses it.

### 4.3 Tests (for every phase)

- Go tests build fictional archives in memory (Alice and Bob Example, example.com, +1 613 555
  01xx) for each parser.
- They check:
  - that unwanted entries are never read (a reader that fails on them);
  - the Range wanted-entries path against a fake server with and without `Range`;
  - email recognisers on fictional emails;
  - generations: what disappears from a later export loses its provenance;
  - that Forget deletes identities, claims, progress and secrets;
  - cookies never in the database or the log;
  - strong versus suggestion-only merges;
  - no rule-3 link from a name-only export.
- Kotlin tests check the Setup step, the export section and the status line as pure functions of
  state.

---

## 5. Risks

- **Account safety.**
  - Meta and LinkedIn watch automated traffic. The download itself is the provider's own feature.
    Scripted requests (level 4), a new browser session per export and odd user agents raise
    checkpoint risk on the user's real accounts.
  - Mitigations: Guided by default, reuse the connector's session, the Meta pacing rule, no retries
    after a checkpoint, and the directory backoff rules applied to export sign-ins.
- **Terms.** Meta §3.2(3), LinkedIn's User Agreement, X's automation rules and Discord's self-bot
  ban all cover scripted access. Level 4 is a deliberate choice against those terms on the user's
  own account (Q1).
- **Brittle pages.** Accounts Center and LinkedIn's settings change often. Guided recipes degrade
  gracefully: the user still sees the real page. Scripted ones break silently, so they must verify
  the selection before submitting, and stop on doubt.
- **A long-lived full session on the phone.** Keeping Meta or LinkedIn cookies for months, not
  days, is a bigger exposure than Google Photos' week (Q2).
- **Flooding.** Thousands of followers or friends. Tiers, Graph's evidence threshold and
  counts-only followers keep the people list usable.
- **Privacy of others.** Removed friends, unfollows and payment counterparties are sensitive.
  They are private predicates, never in search, and each has its own switch.

---

## 6. Doc changes this would need (when approved)

- New root doc `data-exports.md` (the framework, recipes and states). google-photos.md keeps its
  photo-specific parts and points to it for download, session, notification and setup.
- **safety.md**: the export rules (levels, sessions, pacing). Today's "never asks Takeout for an
  export, never changes the schedule" needs rewording if Q1 allows level 4. The session lifetime
  needs a change if Q2 allows keeping it to the schedule's end.
- **directory.md**: "File imports" replaced by "Data exports". The Messenger and LinkedIn
  directory rows name the export. Provenance relations get "since".
- **people.md**: export identities in Keys and Merge rules, the same-provider name rule (Q5), and
  name-only exports kept out of rule 3.
- **graph.md**: the predicates `connected_since`, `talked` and `ended`; export sources in the
  source registry; history `group` edges.
- **login-and-health.md**: the Setup step, the export line on account rows, and failing states.
- **data-model.md**: the export, request and part tables.
- **networks.md**: export-only accounts get `NetworkSpecs` rows like `gphotos`.

---

## 7. Open questions

1. **May `most` request exports itself (level 4)?** Clicking through Accounts Center, LinkedIn or
   X to request the export goes against their terms on automated access, and against safety.md's
   "never asks Takeout for an export". The alternative is Guided: a monthly notification, and the
   user taps through the page in about a minute while `most` handles everything after the email. A
   per-provider answer is fine, for example yes for Google, no for LinkedIn.
2. **How long may an export sign-in be kept?** Google Photos keeps it at most a week. Keeping it
   until the schedule ends (months) avoids a password prompt each cycle, but leaves a full Meta,
   LinkedIn or Google session encrypted on the phone the whole time.
3. **Meta sessions.** Should export WebViews reuse the Messenger and Instagram connectors' cookies,
   so there is no new session but the same session is used from a second client? Or should they
   sign in fresh, which counts as a new Meta session under the days-apart rule? Or should Meta
   exports stay at the File level only?
4. **Health on connector accounts.** When the chat connection is fine but the export needs a
   sign-in, should the account's badge turn red as Google Photos' does? The proposal keeps the
   badge for the chat connection and adds an error line with **Fix**.
5. **The same-provider name rule.** May a Facebook friend whose exact full name is unique among
   both the friends and the user's Messenger identities link to that Messenger identity
   automatically? The alternative is suggestion-only, which means hundreds of suggestion cards
   after the first import.
6. **Own profile data.** Should exports also read the user's own employers and schools (LinkedIn
   `Positions.csv` and `Education.csv`, Facebook profile), to derive "worked together at Initech
   2015–2018" when a connection lists the same org? Or should `most` keep only data about other
   people?
7. **Followers.** Should X and Instagram followers the user does not follow back be kept as
   identities, or only as counts?
8. **Which long-tail services are worth it?** Does Matus use Snapchat, Discord (with a friends
   list), Steam, Splitwise, Venmo or PayPal, Strava or Airbnb enough to build their parsers? And
   should payment counterparties be in the graph at all?
9. **Message history.** Is "counts and first and last dates per person" from Messenger, Instagram
   and WhatsApp exports wanted? Or should no message data from exports be read at all, even as
   counts?
10. **Cadence defaults.** Is every 3 months right for Facebook, Instagram and LinkedIn, or monthly
    as for Google Photos?


## Provider recheck (2026-11-26)

- LinkedIn documents a desktop Settings & Privacy → Data Privacy request, with a ready email and
  a 72-hour download window. Its connection-specific instructions put Connections in the larger
  archive, so a connections-only form option is unverified. The landed Connections.csv importer
  can read that file inside the archive. Sender details, archive URL paths and WebView controls
  need verification. LinkedIn restricts unauthorized automation, and its consent-based Member
  Portability API is limited to members in the EU, EEA and Switzerland.
  [Download your data](https://www.linkedin.com/help/linkedin/answer/a1339364),
  [Export connections](https://www.linkedin.com/help/linkedin/answer/a566336),
  [Member Portability APIs](https://www.linkedin.com/help/linkedin/answer/a6214075),
  [Prohibited automation](https://www.linkedin.com/help/linkedin/answer/a1341387).
- Meta documents a shared Accounts Center and separate or combined Facebook and Instagram
  requests. Meta's workshop materials show **Export your information** under **Your information
  and permissions**. The live Facebook Help article required sign-in in the public browser
  used for this research. Ready-email sender, link and expiry, per-account session reuse, and
  current archive layout still need verification. The landed Facebook friends importer can
  read its supported friends JSON member from a ZIP.
  [Meta Accounts Center announcement](https://about.fb.com/news/2023/10/manage-your-information-across-apps/),
  [Meta portability workshop](https://digital-markets-act.ec.europa.eu/document/download/5b4104fe-5c59-4ecd-8e8e-939104dd0295_en?filename=Meta+Compliance+workshop+-+3+July+2025_slides.pdf).
