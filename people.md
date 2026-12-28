# People

The `people` component groups identities into persons. A person's identities are what the person
view, the hub's person threads and reply routing all build on.

## Contact sources

Contact sources are essential. A WhatsApp identity carries only a phone number and an email carries
only an address, so linking one person's WhatsApp to the same person's Gmail needs something that
knows both: an address book. [contacts.md](contacts.md) describes the sources:

- The Android phone's own address book (P1) is the primary seed, because one contact card holds
  phones and emails together, and it carries the Google contacts the phone syncs. It needs no
  sign-in; the macOS address book is P2.
- Contact names that networks provide (WhatsApp push names, Telegram contacts) are a weak signal,
  used only for suggestions.
- Each chat account's **directory** (its address book, contacts, friends, connections or workspace
  members) is imported as identities without conversations (see [directory.md](directory.md)).
  Directory identities group like any other identity: Telegram contacts and WhatsApp address-book
  entries bring phone keys, so they auto-merge by phone.

A contact card is stored as an identity on its contacts network (`androidcontacts`, and at P2
`maccontacts`), with the card's phones and emails as its identity keys (see
[data-model.md](data-model.md)). A card never takes part in a conversation; it only glues identities
and names the person.

## Keys

- Phones are normalized to E.164. A number written without a country code is read in the default
  region: the `default_region` in the core configuration, otherwise the device locale's country.
  A contact card's number that is not a number there may still be read in a country the contact
  hints (its address, or its person's other international numbers) when it is a valid number in
  that country; it is then a key. Otherwise it is no key, and the card keeps it as written for
  display only. No country is ever guessed without a hint (see
  [contacts.md](contacts.md#phone-contacts-on-android-p1)).
- Emails are lowercased. For Gmail addresses (`gmail.com`, `googlemail.com`) the matching form also
  drops dots and `+tags` in the local part, and other domains drop `+tags`; the stored address is
  never rewritten.
- Each network's identity yields its keys:
  - WhatsApp: the phone of a phone JID; a LID yields the phone that WhatsApp's LID map pairs with it.
    The core reads the connector's LID map (`whatsmeow_lid_map`) read-only at startup and whenever
    identities change, because a LID ghost's own contact info can lack the phone when the pairing
    arrives later.
  - Telegram, Signal: the phone, when the contact shares it.
  - Google Messages (SMS, MMS and RCS): the phone or email of the handle.
  - LinkedIn: no phone or email key, because LinkedIn shows neither. A LinkedIn identity joins a
    person by its public profile slug (see [Identifier matching](#identifier-matching)), a name
    suggestion or a manual merge.
  - Messenger and Instagram: the phone and email Meta includes on a contact row, when it does. The
    username (`instagram:<username>` or `facebook:<username>`) is the identity's handle for search
    but not a key. Without a phone or email, the identity joins a person by a name or handle
    suggestion or a manual merge.
  - Slack: none at the pinned connector, which reports only Slack's internal user ID and not the
    profile email. A Slack identity joins a person by a name suggestion or a manual merge.
  - Google Photos: none. A name the user gave a face group in Google Photos is an identity on
    `gphotos` that joins a person only by a suggestion the user accepts or a manual merge (see
    [google-photos.md](google-photos.md#people)).
    A person's photos and the city their photos suggest show on their profile (see
    [google-photos.md](google-photos.md#photos-with-a-person)), and phone photos taken where they
    were may be suggested as theirs (see [google-photos.md](google-photos.md#may-be-in-this-photo)).
  - GitHub: the login (`github:<login>`), and `email` keys from the public profile email and from
    commit emails GitHub linked to the login, never a `noreply` address or an email linked to two
    logins (see [github.md](github.md#matching)).
  - Every network: the `tel:` and `mailto:` identifiers the bridge reports for a ghost. An
    identifier in the network's own scheme (`instagram:<username>`, `telegram:<username>`) is not a
    key; it becomes the identity's handle, which search matches.
  - Other ghost profile fields, such as a headline, bio, pronouns, location, timezone, job title or
    verified mark, are display evidence on the person (see
    [contact-fields.md](contact-fields.md)). They are never keys, and they never suggest a merge on
    their own.

- **GitHub system addresses are not identities.** `notifications@github.com`, `noreply@github.com`
  and every address on `noreply.github.com` or `reply.github.com` stand for a repository or a thread,
  not a person: no source makes an identity or a key of them, and GitHub bots are not identities
  either (see [github.md](github.md#github-addresses-are-not-people)).

## Identifier matching

Besides phones and emails, many identities carry an identifier for an account on some network: a
LinkedIn profile URL on a contact card, a GitHub profile's X username, a link in an email
signature. Each is normalized to that network's **canonical key** and compared with the keys of
that network's identities.

A value is **verified** when the provider states it as the identity's own identifier: a live
identity's handle or ID, an imported record's own profile URL or username, a phone or email the
provider attaches to the account. A website, profile or IM link the user typed on their own
address-book card counts as **user-verified**. Anything else someone typed into a free field is
**text**: a bio, an email signature, a GitHub profile's blog or social links. An account key
(every row below but phone and email) joins identities automatically only when both sides are
verified or user-verified and the key is on exactly one identity on each side (one card, one
identity); otherwise a match only suggests a merge. Phones and emails join by the
[merge rules](#merge-rules), which keep a number or address several contacts share from joining
anyone. Text only ever suggests. Splits and dismissals apply as always.

| Identifier | Canonical key | Verified sources | Text sources | Match |
|---|---|---|---|---|
| Phone | E.164 (see [Keys](#keys)) | cards, chat networks, exports | signatures | auto-join (a signature phone after enough signatures, see [Email signatures](#email-signatures)) |
| Email | lowercased, Gmail dots and `+tags` folded (see [Keys](#keys)) | email, cards, GitHub, exports | signatures | auto-join |
| LinkedIn profile | `linkedin:<slug>` from `linkedin.com/in/<slug>`, any official host, percent-decoded, lowercase | export profile URL, live public slug, the user's cards | GitHub, signatures, bios | auto-join when verified on both sides and one to one, else suggest |
| Instagram | `instagram:<username>`, lowercase, no `@` | live handle, export username, the user's cards | GitHub, bios | same |
| X | `x:<handle>` from `x.com` or `twitter.com`, lowercase | live handle, the user's cards | GitHub's X username, bios | same |
| GitHub | `github:<login>` from `github.com/<login>`, lowercase | GitHub identity login, the user's cards | signatures, bios | same |
| Reddit | `reddit:<user>` from `reddit.com/u/` or `/user/` | live handle, the user's cards | GitHub, bios | same |
| Telegram | `telegram:<username>` from `t.me` or `telegram.me`, lowercase | live username, the user's cards | bios | same |
| Facebook | `facebook:<vanity>` or `facebook:id:<number>` from `facebook.com` | Messenger username or ID, the user's cards | bios | same |
| Matrix | `matrix:@user:server`, from `matrix.to` links or an MXID, lowercase | Matrix identity ID, the user's cards | bios | same |
| XMPP | `xmpp:<bare JID>`, lowercase, no resource | XMPP identity JID, the user's cards | bios | same |
| Exact full name | folded words (see [Suggestions](#suggestions)) | — | — | suggest only, except the unique full-name links in [Merge rules](#merge-rules) |
| Profile picture | picture fingerprint | — | — | suggest only (see [Suggestions](#suggestions-1)) |

Not used: Signal usernames and safety numbers, because the connector does not expose another
person's; Gravatar or other email hashes, because looking them up is a request that would reveal
the user's contacts and adds nothing beyond the email key; Mastodon and other fediverse handles,
until `mux` has a network for them.

A matching canonical key on text says why in the suggestion, for example "LinkedIn profile on
their contact card" or "Same X account on GitHub".

## Merge rules

The rules apply in this order:

1. **Auto-merge on a strong key.** Any two identities that share a normalized phone or email key
   belong to one person, unless the key is **shared** (below). Document notification routes
   contribute no contact keys or names (see [Email](email.md)).
2. **Contact cards are glue.** A contact card with phone P and email E links every identity that
   carries P or E into one person.

   **Shared numbers and addresses.** A phone or email on two or more contact cards whose names
   differ (a household landline, a family email, an office switchboard) is shared. It never joins
   the cards to each other or to anyone else. An identity that carries it joins the one card of
   those whose full name equals its own, if exactly one does; identities that match no card stay
   together as one person of their own, and each is suggested with each card that holds the key
   ("Shared number in your contacts", or "Shared email in your contacts"). Two cards of one
   person under the same name still join through it.
3. **A unique full name in your contacts links too.** A chat or email identity whose full name (at
   least two words, compared case-, accent- and punctuation-insensitively) equals a contact card's
   is linked to that card automatically, but only when the match is unique: the cards with that
   name are one person by their phone and email keys (a SIM copy and a Google copy of one contact
   count as one card), and the identity is the only one with that name on its network outside that
   person. A network that has two such identities links neither of them, without affecting other
   networks. When the person already holds an identity of the name on that network, only a keyless
   one links (a WhatsApp privacy ID whose phone number WhatsApp has not shared yet); a namesake with
   a number of their own never does. A name link never joins anyone to the user's own person, so a
   namesake of the user's own card stays apart. This is how keyless identities, such as
   Messenger's, join the person their phone contact describes. A name that is only a phone number
   never counts. A Google Photos name (network `gphotos`) never links this way: it is a name and
   nothing else, so it is only ever suggested. Neither does a GitHub identity known only from the
   GitHub people pass (see [github.md](github.md#matching)): GitHub names are free text.
   LinkedIn connection, Facebook friends and Instagram follower exports also stay out of contact-card
   full-name matching. Linking a LinkedIn connection to a live LinkedIn account can use the verified
   archived conversation evidence or the exact public profile slug described in
   [data-exports.md](data-exports.md#file-imports). An Instagram export entry can link by username to a unique known Instagram
   handle. A current Facebook friend may link to a Messenger identity when the
   exact full name occurs once among current imported Facebook friends and once among Messenger
   identities. This name link respects splits and dismissed suggestions like other name links.
4. **Suggest, never auto-merge, on name similarity.** When identities on different networks have no
   shared key but similar display names (Messenger "Nadia Nadja" and WhatsApp "Nadja"), `mux`
   suggests merging them. Suggestions that share persons show as one card (see
   [Suggestions](#suggestions-1)), where the user ticks the members to merge.
5. **Manual merges and splits always win** over automatic grouping. A pair the user split apart is
   never re-linked by a key or a name; a pair whose name suggestion the user dismissed is never
   linked by name.

Auto-merge uses exact normalized keys and exact unique full names only, never fuzzy matching.

The user's own identities belong to one canonical self person, shared by **My profile**,
[hub search](views.md#hub-search), and the Graph You node. Existing self groups converge on the
earliest existing self profile when People recomputes. Saved identity links and histories stay
with their original identities. The hub's **Me** thread gathers verified self-to-self chats and
the exact chats of paired KDE Connect or verified LocalSend devices marked as yours, as well as
Apple Find My devices verified as yours. Each chat
keeps its account and recipient. Removing the device mark returns its chat to the device's
ordinary person thread. Groups and other chats keep their own threads.

### Marking yourself

Some of the user's own addresses belong to no connected account: an alias, a forwarding address, an
old address, their own contact card. Until marked, each shows up as another person.

- **Mark.** A person's profile ⋮ menu has **This is me**, which marks every identity of the person.
  An identity row on the profile has **This address is mine**, which marks that identity only; when
  the person has other identities, the unmarked identities keep their ordinary grouping.
  The **This device is mine** switch on a paired KDE Connect or verified LocalSend identity
  marks only that exact device. These marks join the canonical self profile while they are active. Removing
  a mark restores usual grouping, including saved manual links. A nearby device name is used
  for the automatic self profile name only when no other linked identity has a name. Marks
  grant no routes or trust.
- **Unmark.** On the user's own person, the profile ⋮ menu has **This isn't me**, which removes the
  marks on that person's marked identities, as Remove does in My addresses. Identities that come
  from accounts cannot be unmarked: when the person holds any, the menu shows "From your accounts:
  can't be undone" as an item that cannot be tapped, next to This isn't me when it has both.
- **My Apple devices.** Mux groups an Apple Find My device into My profile when the latest verified
  roster identifies it as owned and the exact Apple Account address matches a connected Gmail or
  Outlook login already in My profile. That address must be available in each scope of the Find My
  account. A device name or a saved contact address supplies no proof of ownership. Each device
  keeps its original account and channel, and the Find My observation stays in that account's
  profile scopes. **Remove** in My addresses keeps that device separate across refreshes. If it had
  a manual contact link before, that link resumes when the device leaves My profile.
- **What a mark does.** A marked identity counts as the user's own, like an account's login: the
  canonical person is flagged `is_self`. Verified self-to-self chats are shown together under **Me**.
  The self person is never in merge suggestions, never offered in the directory or a new
  conversation as someone to message, and never counted in people counts or statistics. With Show
  me on, [Graph](graph.md) represents the self person as the You node. Email from a marked address
  counts as sent by the user (see [email.md](email.md)); email to it counts as to the user.
- **My addresses.** Settings → People & contacts → **My addresses** lists every identity of the
  self person, each with its network and address. An account's own identity says "From your
  account" and cannot be removed. A marked one has **Remove**, which undoes the mark: the identity
  is grouped and shown as before.
- **Your own card.** A contact card that carries one of the user's own phone numbers or email
  addresses (an account's login, or a marked identity) joins the self person through those only.
  Its other numbers and addresses, such as a home landline or a family email, never pull anyone
  into the self person, and a name link never does either (see [Merge rules](#merge-rules)).
- **Is this you?** The same screen suggests candidates, never applying them: email addresses that
  no account owns and that the user sends from, found in the `From` of email the user sent (in a
  sent folder) and in the `Reply-To` of email from the user's own addresses, and identities that
  carry one of the other numbers or addresses on the user's own card and belong to no one with a
  contact card. Each shows how many
  messages it was seen on, with **This is me** and **Not me**. Not me hides the candidate for good.
- **Storage.** Marks and dismissed candidates are user-curated state in
  `self_identity(network, native_id, state, ts)` (`state` is `mine` or `not_mine`), keyed by the
  identity's network and normalised native ID (a lowercased address for email), so they survive
  restarts, regrouping and a rebuild of the derived tables, and mean the same on every device. An
  identity matches a mark by the same normalised key, whatever the case of its stored native ID.
- **Graph follows at once.** Marking or unmarking drops Graph's cached network, in the core and in
  the app, and an open Graph page refetches it, so a marked person leaves the page without waiting
  for a cache to expire. Graph has no node for the user, except the one You node of Show me (see
  [graph.md](graph.md#graph-page)).

### Unanswered callers in discovery

A person with an identifiable, normalized public phone number may be left out of automatic
discovery after a successful Phone history sync. Across the person's phone identities, the
recorded calls must all be missed, declined or blocked, except for at most one confirmed incoming
answer lasting 1–14 seconds. There must be at least one incoming call. A message alone is
insufficient. A callback, another answered call, an answer of 15 seconds or more, or any sent
direct message or email to the person across their linked identities keeps them visible.

A matching saved contact, a manual identity link, a star, or **Always show** in the profile menu
keeps the person visible. **Use automatic visibility** removes that override. The choice follows
the phone identity through regrouping. The filter uses synced data. Missing call access,
unavailable or unfinished relevant account history, ambiguous call type or number, or an
uncertain match leaves the person visible. A dialer's cached name is a display label and does
not prove that the person is a saved contact for this rule.

The rule applies to person merge suggestions, the main Graph and Connections, Map people markers,
counts and automatic live pins, and proactive Today and Keep in touch suggestions. Phone history,
Inbox, unread state, ordinary notifications, direct location messages, photo browsing, deliberate
search, the People directory and manual linking remain available. The rule is reevaluated as
calls, messages, contacts, account readiness or linked identities change.

### Suggestions

- A suggestion proposes merging two persons whose identities are on different networks, share no
  key, and have similar names: the words of one name all appear in the other ("Nadja" and "Nadia
  Nadja"), comparing case-, accent- and punctuation-insensitively, with words of at least three
  letters. A WhatsApp privacy ID without its phone number counts as a network of its own here,
  so it can be suggested with the person that holds the phone-number identity.
- A one-word name matches an expanded name only when the word occurs in one distinct expanded
  name among eligible contacts. A surname shared by people with different full names cannot
  connect them into one suggestion. An exact one-word match and stronger contact evidence still
  work.
- **Names in another order or with a nickname.** Two names also match when they share at least two
  words in any order, counting nickname forms as the same word (Ann, Anne and Annie; Bob and
  Robert; Slovak diminutives such as Janko and Ján, Zuzka and Zuzana) and allowing one word of at
  least four letters to differ by one letter. At least one of the shared words must be distinctive:
  a word shared by many of the user's people ("John", "Smith") is weak on its own, and a rare word
  that exactly these two persons share (a native given name such as "Yiming") ranks the suggestion
  higher. The reason names the words: "Same names in a different order: Yiming, Chen", or
  "Similar names: Ann and Anne" when a nickname or spelling made them match.
- **Before comparing,** a name's parenthesized part counts as more of its words ("Ann (Yiming)
  Chen" has the words Ann, Yiming and Chen), and words that only annotate the name are dropped:
  network and source names (LinkedIn, WhatsApp, Facebook, FB, Messenger, Instagram, Telegram,
  Signal, Gmail), and labels such as Work, Home, Mobile, Cell, Office and Private. Emoji and
  punctuation never count.
- **Google Photos faces.** A face the user named in Google Photos is compared like a contact card's
  name: it can be suggested with a chat person, a contact card or a directory connection, ranked
  below the same match between two chat or card persons.
- An imported export record counts as its export, not as the live network it is filed under, so a
  contact holding the user's LinkedIn connection from an export can still be suggested with that
  person's live LinkedIn record. This holds for every export: LinkedIn, Facebook, Instagram and
  Google Takeout.
- Contact cards count as names but not as networks: a person's card name is compared like any
  other name, and two persons that both have a card can still be suggested. Two persons that are
  only contact cards, with no chat or email identity, are never suggested: that is the address
  book's own business. Display names that are only a phone number are never compared.
- Pairs that share an exact key, or a unique full name with a card, are linked automatically and
  never appear as suggestions.
- A LocalSend device's reviewed alias can contribute to merge suggestions only after the user
  compares the exact peer certificate and chooses **Mark verified**. Its alias is never used for
  automatic linking. Unverified LocalSend devices remain available for manual linking.
- **Apple Find My devices.** Mux can suggest a device reported as belonging to the signed-in
  Apple Account in the latest successful device refresh. The verified Apple Account email must
  exactly match one saved contact. Devices with the same label on that account are kept for
  manual linking. Family-shared devices, devices without an ownership signal and the self person
  never qualify. Accepting the suggestion groups the contact and keeps the original device channel.
- Every suggestion says why, in plain words: "Similar names", or "Name in your contacts" when the
  matching name is a contact card's.
- **GitHub profiles.** A GitHub identity's profile adds a suggestion, never an automatic link:
  "Same X account on GitHub" (or LinkedIn, Instagram, Reddit) when the profile's Twitter username
  or a social account URL names an identity's handle on that network, even without similar names.
  Both persons must be people the user knows, as for every suggestion.
- Persons the user split apart are never suggested again.
- **Only people the user knows.** Both persons of a suggestion, and so every member of a
  suggestion card, must be people the user has a real relationship with. A person counts when one
  of its identities is:
  - someone the user chats with: in a 1:1 conversation, or in a group of at most 50 people
    counting the user, including a group the account's roster lists (see
    [directory.md](directory.md#rosters));
  - on a contact card;
  - someone the user emailed or got email from, including email the history pass counted from
    headers (see [directory.md](directory.md#history-pass)), but not bulk mail;
  - in a network's own chat list (directory `chat` provenance);
  - a directory friend, connection or contact: a Facebook friend, a LinkedIn connection, a
    Telegram contact, an address-book entry;
  - a LinkedIn chat participant whom LinkedIn reports as a first-degree connection of the user,
    or a Messenger contact whom Messenger reports as the user's Facebook friend; this counts as a
    connection like an imported one, and never as a key;
  - a face the user named in Google Photos (relation `photo`, see
    [google-photos.md](google-photos.md#people));
  - a GitHub participant who opened, commented on, or reviewed an issue or pull request where
    the account owner also participated (see [github.md](github.md#who-becomes-an-identity)).

  Everyone else is a stranger and never takes part in a suggestion, so a stranger is never pulled
  into a card either: people known only from a live search, including a search result the user
  tapped or looked up; workspace members and other directory members; and people seen only in
  groups of more than 50. Suggestions are recomputed from scratch, so suggestions that involve
  strangers disappear at the next recomputation, which runs at every start.
- Identities that take part only in Facebook Marketplace chats (see
  [views.md](views.md#marketplace-threads)) are never suggested: a Marketplace buyer or seller is
  not a contact.
- A suggestion has a stable ID derived from its members, so it survives recomputation.

### Tiers and directory identities

Directories add thousands of identities, so persons have a **tier**:

- `engaged`: the person has a conversation or an email with the user;
- `card`: the person has a contact card but no conversation;
- `directory`: the person has only directory, search or lookup identities (see
  [directory.md](directory.md#provenance)). An identity a network only reported a name for, with
  no provenance, conversation or item (a WhatsApp push name synced from a big group), counts as a
  directory identity too.


Search and the person's details can use account-scoped provider observations from all three tiers.
A person whom the active profile's accounts know only through their own live search or lookup
still has a contact profile with its details in that profile. Such an observation never makes a
phone number or email address a sending address.
The default Graph and Map use known people, contact cards and confirmed roster relationships.
Search results, lookups and incidental provider observations stay discoverable in their account
without making a person eligible for those views. Actual shared GitHub issue or pull request
activity supplies known-person evidence for its exact account. Explicit user links and profile
scope continue to govern where that person can be shown.

Suggestions treat directory identities as networks, but not as chats:

- Two persons that are both `directory` are never suggested, like two card-only persons.
- A `directory` person is suggested only against an `engaged` or `card` person, and only when it
  is a friend, connection, contact or named Google Photos face (see [Suggestions](#suggestions)).
- When the shorter name is a single word, it must match exactly one `directory` person; otherwise
  the match is too weak and is not suggested.
- A person shows at most 3 open suggestions, the highest ranked.
- Identities known only from a live search or a lookup (`search` or `lookup` provenance) are
  never suggested. A live LinkedIn search result or opened profile takes part only once it has
  joined the user's imported LinkedIn connection by its exact public profile slug (see
  [data-exports.md](data-exports.md#file-imports)); a name alone never makes it a connection.

Suggestions are ranked, highest first, by:

1. the names: a full-name match before a word-subset match;
2. a contact card on either side;
3. the directory relation: friends, connections, address-book entries and Google Photos names
   before workspace members;
4. the more recent activity of either person.

The suggestion cards (see [Suggestions](#suggestions-1)) are sorted by the highest rank of their
pairs.

### Graph

Graph (see [graph.md](graph.md)) is an optional layer over persons. It names people by identity,
`(network, native_id)`, so its facts follow a person through merges and splits the way their
messages do, and nothing here depends on it: grouping, tiers, suggestions and the merge-op log are
the same with Graph off.

Where a person lives is Graph's too (see [graph.md](graph.md#where-people-live)): it reads the
person's keys (a phone number's country and area code), identities (a GitHub profile's location)
and cards, and keeps the user's choice of place by identity, so it follows the person through
merges and splits like a pin. Graph and Map use the same known-people rules, including conversations,
contact cards, confirmed contacts, and verified GitHub discussion participation.

## Email signatures

Contact details in people's email signatures (see [email.md](email.md#signatures)) feed the people
grouping, for every email provider. Settings → People & contacts → **Email signatures** turns it on
and off (on by default).

- **Whose.** A signature belongs to the sender of the email it closes: only the email's new text is
  read, never its quoted or forwarded blocks, which are other people's. Details are kept per sender
  address.
- **Suggestions.** Each field of a sender's signatures is a suggestion on the person who holds that
  address, with its evidence: "From their email signature, seen in 7 emails". Its confidence is the
  field's own (see [email.md](email.md#signature-fields)), weighed by the sender's signature
  confidence (× (0.6 + 0.4 × signature confidence)) and raised by the number of the sender's emails
  that ended with its line. Suggestions under 0.5 are not shown, the name is never shown (the person
  has one), and the rest show in the contact profile's **From email signatures** (see
  [views.md](views.md#sections)): title, company, phones, other emails, website, LinkedIn, X, GitHub
  and location, one title, company, website and location per address, best first.
- **Strong identifiers become identities, conservatively.** A phone number or another email
  address becomes a key only when all of these hold:
  - it is a mobile number (labelled mobile, or a number libphonenumber knows as mobile; a North
    American number, which libphonenumber cannot tell apart, needs the mobile label; never a fax)
    or an email address that is not a role or machine address;
  - it was in the signatures of at least 3 of the sender's emails;
  - the sender's signature confidence is at least 0.8 and the field's at least 0.85;
  - no other sender's signature holds it (a shared switchboard or office address never links);
  - it is not a key of the user's own person;
  - the user has written to the sender.

  Such keys, and those the user links by hand, are kept on one identity per sender address on the
  `emailsig` network (native ID: the address), whose keys are the address and those identifiers.
  The grouping then links it by the usual rules: the address joins it to the sender's email
  identities, and a phone to the WhatsApp, Signal or contact card with that number ("Linked
  automatically (same phone number)"). An `emailsig` identity takes part in no conversation, never
  makes a person "known" on its own (it counts as email), and shows on the profile as "Email
  signature". Manual splits win over it as over any key.
- **Link and Not right.** A phone or email suggestion offers **Link**, which makes it a key at
  once whatever the bar, and **Not right**, which removes it as a suggestion and as a key for good.
  Other fields offer **Correct** and **Not right**. The decisions are user-curated state (see
  [data-model.md](data-model.md#email-signatures)) and survive turning the setting off.
- **Location.** A sender's best place (a street address or a city) goes to Graph's location
  framework (see [graph.md](graph.md#where-people-live)) as a `located_in` claim about their email
  identity, from the **Email signatures** Graph source: certainty 0.45 for a city and 0.6 for a
  street address in one email, each further email taking a third of the remaining doubt, at most
  0.84, so a signature alone is never certain. Its evidence reads "In the signature of 5 of their
  emails · 2 Dec". Forgetting that source in Graph removes the places; Not right on the location
  removes it from Graph too.

## Person name and picture

- A custom name or a chosen linked identity's current name wins. The source choice is tied to
  the identity, so it follows changes to that name. If the identity leaves this person or has no
  name, the person uses the automatic name. **Automatic** clears any saved choice.
- Otherwise the person takes a contact card's full display name. With several cards, the most
  complete name wins (the most words, then the longest).
- Otherwise the most complete identity name wins: the one with the most words, so a Messenger
  "Sofia Kovac" beats a WhatsApp push name "Sofia". With the same number of words, the network
  order decides (Google Messages, WhatsApp, Telegram, Signal, Messenger, then the rest), then the
  longer name.
- A name that is only a phone number is used only when nothing better exists.
- Names are shown in full: a name with an apostrophe or a business name ("Dave's Auto Repair") is
  never cut at the first word or at the apostrophe. When names are compared for the full-name link,
  an apostrophe is part of its word ("Dave's" is one word, not "Dave" and "s").
- Manual and automatic links recompute the person's automatic picture from the identities in the
  resulting contact. A photo whose local file is unavailable is skipped so it cannot hide another
  linked account's picture. A saved photo choice still takes priority when it is available.
- Identity pictures include those saved for a network result the user opened (see
  [directory.md](directory.md#live-search)), so a person who is not a contact yet still has an
  automatic picture.
- The person's picture is the best available identity picture: a contact card photo first, then
  WhatsApp, Telegram, Messenger, Google Messages, the rest of the chat networks except Steam, and a GitHub avatar
  after those (it is often a logo or a cartoon; default identicons are never used, see
  [github.md](github.md#profiles-and-pictures)). A Steam friend avatar follows existing identity pictures. With no identity picture, an email
  sender on a domain no other person uses, an automated sender such as `noreply@` on its brand's
  domain, or a sender on a domain where the user knows nobody can show a **sender logo**: its domain's BIMI logo, or,
  when the user allows it, its website icon (see [sender-logos.md](sender-logos.md#picture-priority)); otherwise initials. This
  is the **Automatic** choice.
- **A face from Google Photos.** A person with a Google Photos name and no picture of their own
  gets one cut from a phone photo of them (see
  [google-photos.md](google-photos.md#every-google-photos-name-is-a-person)). It is that identity's
  picture, so it ranks with identity pictures, after contact card and chat photos and **before** a
  sender logo: a named face is always a person, and their face says more than a company logo or
  website icon on their email domain. Organisations never get one, since only named faces become
  Google Photos people.
- **A chosen photo wins.** On the contact profile the user can pick the photo of one of the
  person's identities, a photo of their own (from the gallery, the camera or a Google Photos photo
  the person is tagged in), the person's BIMI logo or website icon, or initials
  (see [views.md](views.md#choose-photo)). A chosen
  identity photo follows that identity's picture as it changes, but no other identity's picture
  replaces it; a photo of the user's own never changes. If the chosen identity leaves the person
  (a split) or loses its picture, the Automatic choice applies. **Automatic** clears the choice.
- The choice is stored like the default send channel, anchored on one of the person's identities
  (see [data-model.md](data-model.md#chosen-photo)), so it survives merges and splits; after a
  merge, the most recently made choice of the merged persons wins.
- The chosen photo is the person's picture everywhere: the hub, the person view, the contact
  profile, search results and notifications. Open Connections, Graph, Map and member
  collages update when the person's picture changes. Their view, selection and scroll position
  stay in place.
- A photo of the user's own is kept on the device as a local media file. It is never uploaded to
  any network.
- **Sender domains.** The people grouping also feeds the sender-logo domain heuristic: per
  organisational email domain, the number of distinct persons with an address on it (see
  [sender-logos.md](sender-logos.md#the-domain-heuristic)). It is recomputed with the grouping, so
  a merge or split changes which domains are shared.
- Groups work the same way: a group thread's picture can be chosen from the pictures of its
  conversations or a photo of the user's own, or left Automatic (the newest conversation's picture).

## The merge-op log

- Manual changes are stored as an append-only log:
  `merge_op(op_id, ts, kind, args)`, where `kind` is `merge`, `split`, `rename` or `dismiss` for
  persons, and `group_merge`, `group_split` or `group_dismiss` for groups (see
  [Group merging](#group-merging)).
- Ops name identities by `(network, native_id)`, never by local row IDs, so a log replays the same
  on another device.
  - `merge` lists identities that belong together.
  - `split` lists the identities split off and the identities they were split from. The split-off
    identities stay together as one new person.
  - `rename` lists the person's identities and the custom name or the chosen source identity. It names the person holding most of
    those identities.
  - `dismiss` lists the identities of the two persons of a dismissed suggestion. A dismissed
    suggestion stays dismissed. A suggestion card writes one `dismiss` op per pair it rejects (see
    [Suggestions](#suggestions-1)).
- A later op wins over an earlier one for the same pair of identities.
- Replaying the log reproduces the user's manual grouping, so it can later sync between devices
  (see [sync.md](sync.md)).
- A split is remembered. Identities the user split apart are never re-merged automatically, even
  when they share a key, such as a shared family phone or email.

## Determinism

Auto-merges are a deterministic function of the identities and contact cards. Two devices that see
the same contacts produce the same automatic grouping.

## Contact profile

The contact profile (see [views.md](views.md#contact-profile)) lists the person's identities by
network and offers merge, split, rename and pin.

- **Default send channel.** The user can set which channel a person's messages go to by default: a
  specific 1:1 (network and account) or an email address. It is kept per person, anchored on one of
  the person's identities like a pin (see [data-model.md](data-model.md#default-send-channel)), so
  merges and splits carry it along. An active network filter still wins over it, and the last-used
  channel applies when there is none.
- **Voice clone.** A person can have a synthetic voice for Talk mode, built on the device from
  their own voice notes with the user's consent (see
  [talk-mode.md](talk-mode.md#friends-voices)). It is stored on the device only, keyed by the
  person and the identities whose clips built it. After a merge or split it follows the person
  that holds those identities.

- Identities on one network that share a phone key are one entry. On WhatsApp, a phone JID and the
  LID that WhatsApp's LID map pairs with it are the same account; once the LID yields the phone key
  (see [Keys](#keys)) they auto-merge and show once.
- How an identity is linked is shown in plain language, from its `person_identity.source`:
  - `manual`: "Linked by you";
  - `auto`: "Linked automatically (same phone number)" or "Linked automatically (same email)",
    by the key it shares with another identity of the person;
  - `contacts`: "Same phone number in your contacts", "Same email in your contacts" or "Same name
    in your contacts", by what the identity shares with the contact card (the card itself shows
    "In your contacts").
  A person with a single identity shows no link label.
- Each identity also shows how it is known, from its provenance (see
  [directory.md](directory.md#provenance)), for example "In your LinkedIn connections" or "Found by
  search".

## Merge management

Every action below writes to the merge-op log, so it is deterministic and later syncable.

### Merge contacts

The **Merge contacts** screen merges contacts chosen together. It opens from the People
directory's **Add to…**; to merge any contacts without starting from
one, select them in the [People directory](views.md#people-directory) and tap **Merge**. Starting
from a person, the [Edit screen](views.md#edit-screen) does both merging and splitting.

- A search field finds existing local people by name, phone, email or handle, including identities
  from synced directories and imported contacts (see [directory.md](directory.md#people-search)).
  Cached search or lookup results alone do not qualify. Each person appears once.
- The user selects several results and merges them into one person.
- Opened from a person, the person is preselected, so the screen adds contacts to that person.

### Suggestions

The open suggestions show as **suggestion cards**, one card per **cluster**: everything that looks
like the same person. A cluster is a connected component of the suggestion graph, whose nodes are
persons and whose edges are the open pair suggestions, so "Tesla" (contact card), "Tesla" (Gmail)
and "Tesla" (Messages) form one card even when two of them were never paired directly. Merging is
always manual: a card only proposes.

**Force recalculate** rebuilds suggestions from saved identities, committed people and native
group membership. It preserves manual decisions and makes no provider request. The device-wide
settings govern suggestions only. **Standard** compares folded name words, including shorter
names, ranks stronger name and contact evidence first, and can match a saved GitHub social
handle. It can suggest a spelling variant when two eligible people share an unchanged name
word and every other word agrees except one name word with a single edit. These proposals rank
below exact name or handle evidence and require the same manual review. Standard can also
suggest **Similar profile pictures** from locally saved source identity
avatars, including directory identities and identities on the same network. Contact-card photos
saved with an identity are eligible. Search-only results, generated photo crops, chosen person
photos and temporary display images are excluded. Blank, transparent, tiny, low-detail and mostly monochrome pictures are skipped. A matching picture family shared by three or more people is skipped, including resized
or recompressed copies. Several identities already linked to one person count once. An existing
name or handle suggestion shows matching picture evidence as an additional reason and keeps its rank.
Picture-only matches rank lower, preserve earlier dismissals and splits, and never link identities
on their own. This compares pictures without identifying faces. The local index fingerprints
48–768 px JPEG, PNG and WebP pictures up to 1 MiB in background batches. Picture copies can
match with up to 20 differing gradient bits, 16 differing luminance bits and an RGB
root-mean-square colour difference of 20. The index groups identical fingerprints and compares
the remaining fingerprint pairs in resumable background batches. It publishes photo matches
after the current set finishes, once it can account for everyone who shares a photo family.
**Force recalculate** advances the same index.

**Stricter** keeps eligible pairs with the same full name of at least two words after
normalization, or an exact GitHub social-handle match. **Include possible group matches** is on
by default. Turning it off leaves verified joined-roster suggestions in the active profile.

- **Header.** The card names the cluster by its most likely display name, the name of its anchor,
  with the number of possible matches: "Tesla · 4 possible matches". A compact line under it gives
  the distinct reasons ("Similar names · Name in your contacts"). The anchor is the member of the
  higher [tier](#tiers-and-directory-identities) (`engaged`, then `card`, then `directory`); within
  a tier, the member in the most pairs; on a tie, the more recently active one. It is listed first,
  and the rest follow in the same order.
  Cards with equal match scores keep a stable order by their source identities across a merge
  and its undo, even if regrouping assigns a different internal person ID.
- **Candidates.** Every member of the cluster is listed with its network glyph, display name and
  the detail that identifies it on that network. Cards with three or more candidates start with
  every checkbox checked. The user can uncheck individual candidates. A two-candidate card shows
  the pair without checkboxes.
  - the email address for Gmail and other email ("Tesla" and `noreply@tesla.example`);
  - the phone number for Messages (SMS), WhatsApp, Signal and the phone;
  - the @handle or username for Telegram, Instagram, X, Reddit, GitHub and Discord;
  - the workspace (the account's name) for Slack;
  - "In your contacts" with the card's phone or email for a contact card.

  A member with several identities shows one line per network. When known, the member also shows
  when it was last active ("Active 3 days ago"). A `directory` member says how it is known in plain
  words, for example "In your LinkedIn connections" (see [directory.md](directory.md#provenance)).
  Tapping the name opens the contact profile.
- **Merge.** Merge joins only the selected contacts. The selected rows leave the card. Two or
  more remaining candidates stay together, and a single remainder does not form a card. If a
  previously capped match becomes eligible after the merge, the card can bring it in alongside
  the merged contact once, within the original card's visible size. Only current, in-scope matches
  qualify. Contacts left unchecked have no review or dismissal recorded for them.
- **Undo** reverses the latest merge or dismissal and restores the card's previous candidates.
- **Dismiss** rejects the rest of the card: every remaining member is dismissed against every other
  (one `dismiss` op per pair), so none of them is suggested against another again, directly or
  through the cluster.
- **Show dismissed** in the page's **More** menu shows saved dismissals as suggestion cards,
  including pairs dismissed when the user merged part of a card. The user can merge the pair. Groups must be reviewed before the merge.
- There is no edit step on a card. To link a person by hand, the user uses the People directory's
  **Merge** or the [Edit screen](views.md#edit-screen).
- Group suggestions (see [Group merging](#group-merging)) are clustered the same way, as cards of
  groups: "Fords · 3 possible matches", each candidate with its network glyph and title, with the
  same **Merge** and **Dismiss**. Merging ticked groups dismisses their pair suggestions
  with the unticked ones; **Dismiss** dismisses every pair suggestion left in the card.

### Editing a person

From the contact profile, the [Edit screen](views.md#edit-screen) shows all of the person's
identities checked, and searches the same local people as Merge contacts. In one save the user can:

- uncheck identities to split them off, which become a person of their own,
- check identities or persons to merge them in.

The save writes one `merge` op of everything checked, then one `split` op of the unchecked
identities from the rest. The profile also renames the person.

## Group merging

The user merges the same group on several networks into one merged group (see
[views.md](views.md#merged-groups)). Group merges are always manual: `mux` suggests, the user
decides.

- Only group chats (`kind = 'group'` with thread kind `group`) take part. 1:1 chats, email threads,
  events and Marketplace threads never do.
- **Ops.** Group ops name conversations by their native ID (the room ID, which is derived from the
  network's portal key and the account), never by local row IDs:
  - `group_merge` lists conversations that belong together. Merging into a merged group lists all
    of its members plus the new ones.
  - `group_split` names the conversation split off and the conversations it was split from. It goes
    back to being a group of its own.
  - `group_dismiss` lists the conversations of a dismissed group suggestion.
  - Replaying the ops in order gives the merged groups; a later op wins over an earlier one for the
    same pair of conversations.
- A local group name belongs to the anchor conversation, like the group's pin. If the anchor
  changes when conversations are linked or unlinked, the preference stays with its original room.
- **Complete member lists only.** A group is suggested only when both groups' member lists are
  complete. A list is complete when the group's network hands `mux` the full member list and
  that list has arrived (at least two other members are known). Per network:
  - complete: WhatsApp, Signal, Google Messages, Messenger, Instagram, LinkedIn, X, Matrix and
    Reddit send every member of a group chat;
  - never complete: Telegram syncs only the first 20 members of a bigger group and none of a group
    that hides its members, and `mux` cannot tell which case it has; Slack caps channel member
    lists; Discord channels, IRC channels and XMPP rooms list who is present rather than who is a
    member; LINE does not say. Their groups are never suggested, and the user merges them by hand
    with **Merge** in the group profile.
- **Verified group suggestions** compare exact joined rosters of visible, distinct rooms in the
  active profile. Rooms can use the same network. At least two other canonical people must
  match, after excluding the local owner and collapsing only verified provider aliases.
  An already-linked group qualifies only when every source room's roster is complete and equal.
  Complete evidence comes from an observed ordinary WhatsApp join snapshot with every provider seat
  accounted for, or a full Matrix room-state read from normal sync. The saved roster must still
  match the snapshot. Provider evidence that omits seats or conflates invitations with joins
  does not qualify. The review rechecks every chosen pair and its source rooms before linking.
- **Possible group suggestions** retain the cross-network comparison of saved contact membership.
  The reasons describe their evidence: the same saved members, all but one in common, or the
  same title with most saved members shared. A verified suggestion takes precedence for its
  pair. Possible suggestions appear separately from verified ones.
- Group suggestions appear among the same suggestion cards as person suggestions, clustered into
  one card per set of groups that look alike (see [Suggestions](#suggestions-1)), with the reasons.
  **Merge** merges the ticked groups; **Dismiss** hides the rest of the card for good.
- Pairs the user dismissed, or split apart, are never suggested again. A suggestion's ID binds its
  scope, both groups' native rooms, and, for a verified match, their joined seats. The same
  evidence survives recomputation.
- Suggestions are re-evaluated whenever group membership, person grouping or the group ops change.

## Hiding, blocking and forgetting

A person the user does not want around can be hidden, blocked in mux or forgotten. These are mux-side
actions: none of them tells a network anything. Network-side actions (block, report and delete on
the network) are separate, explicit taps per conversation (see
[chat-networks.md](chat-networks.md#block-and-report-spam)). Archive and Mute keep working as before
(see [views.md](views.md#archive)). A wrong merge is undone with **Unlink** or the
[Edit screen](views.md#edit-screen), not with these actions.

### Marks

- Hide and Block in mux are marks on the person's identities, kept in the user-curated table
  `person_mark(network, native_id, mark, ts)`, where `mark` is `hidden` or `blocked` (see
  [data-model.md](data-model.md#person-marks)). Like the merge-op log, they name identities by
  `(network, native_id)`, so they follow the person through merges and splits.
- Marking a person marks every identity it holds at that moment. A person is hidden while any of its
  identities is hidden, and blocked while any is blocked. A blocked person is also treated as hidden.
- Undoing a mark (**Unhide**, **Unblock**) removes it from every identity of the person. A split
  keeps the mark on both parts, and each part can be undone on its own.
- The user's own person (`is_self`) and identities of the user's own accounts can't be marked.

### Hide

Hide takes a person out of view without changing anything about their conversations.

- A hidden person is left out of: hub search and every other people search (the New chat picker,
  Merge with…, Connect matching), the hub's person rows whose last activity is from before the hide,
  Graph and Map (the person and their links), stories and statuses, merge suggestions and
  suggestion cards, Keep in touch, and the directory's "Not in contacts" requests.
- A new message from a hidden person still arrives, notifies and brings the thread back to the hub
  as usual. The person stays hidden everywhere else. Hide is for people the user does not want to
  browse. To stop hearing from someone, use **Block in mux**.
- Opening the person (from a notification, a group sender or the Hidden list) still works. Their
  profile shows "Hidden" under the name with **Unhide**.
- Group conversations are not hidden. A hidden person still shows as a sender in a group.

### Block in mux

Block in mux silences a person on this device. The networks are not told: they still deliver the
person's messages, and the person sees no change. To block on the network as well, use the
network's **Block…** (see [chat-networks.md](chat-networks.md#block-and-report-spam)).

- Messages from a blocked person, in their 1:1 conversations, are stored but never notify and do not
  count as unread. The person's threads are archived when blocked and stay archived: a new
  message does not unarchive them. Their calls neither notify nor ring.
- In groups, a blocked person's messages are stored and shown, but never notify, even when they
  mention the user.
- Block in mux changes nothing on the network. Opening a blocked person's chat behaves like opening
  any chat, including its usual read receipts.
- A blocked person is left out of everything a hidden person is left out of.
- **Unblock** removes the mark. The messages that arrived while blocked stay, read and archived.

### Forget

Forget removes what mux learned about a person only by searching or looking them up, such as a
stranger who shares a name with someone the user knows. Data mux did not learn by searching is
never deleted silently.

- **Removable:** for each identity of the person, its `search` and `lookup` provenance (see
  [directory.md](directory.md#provenance)), the cached profile from those lookups (the identity's
  extra profile fields and avatar), its Graph observations and links, and its merge suggestions.
- **Kept, and named in the confirmation:** contact cards, directory rows (`directory` provenance:
  address books, friends, connections, workspace members), `email` provenance, data from file
  imports and archives, and the user's own identities. An identity with any of these stays.
- **Chat history:** the confirmation lists the person's 1:1 conversations with their message counts
  and offers **Also delete chat history on this device**, off by default. When it is on, those
  conversations and their items are deleted from this device only, never on the network. Group
  conversations are never deleted. When it is off, identities with a conversation stay with their
  history.
- An identity left with no provenance, no conversation and no item is deleted (see
  [directory.md](directory.md#provenance)). Whatever Forget cannot remove stays and is hidden, so
  the confirmation's "Kept" list is what still appears under Hidden people.
- Each forgotten identity is remembered in `forgotten_identity(network, native_id, ts)`. A later
  live search leaves the forgotten identity out of its results and stores nothing about it, so
  searching the same name again finds only the others. An explicit lookup (a typed phone number or
  username), a chat the network delivers or a new message from them stores them again and clears
  the remembered entry.
- The merge-op log is append-only and keeps ops that name forgotten identities, so an identity that
  comes back rejoins its manual grouping.
- Forget can't be undone. The confirmation says so and shows exactly what is removed and kept.

### On the network

Network-side actions act on one 1:1 conversation of one account, with that network's own call,
and follow [safety.md](safety.md#person-actions-on-a-network): one explicit tap, a confirmation
naming the effect on the network, pacing, and an entry in the person's action history. Each
network's `block`, `report_spam`, `delete_chat` and `remove_connection` capabilities say which are
offered, or why not (see [networks.md](networks.md#capabilities)).

| Network | Block and unblock | Report spam | Delete chat | Remove connection |
|---|---|---|---|---|
| WhatsApp | Yes | No: the connector has no report call | Yes | No |
| Telegram | Yes | Yes, together with block | Yes | **Remove from Telegram contacts** |
| Google Messages | Yes | Yes, together with block | Yes | No: phone contacts |
| Signal | Yes | Yes, together with block | Yes | No |
| Messenger | Yes | No: no report call | Yes | Not offered yet |
| Instagram | Yes | Yes, together with block; it deletes the thread and sends their future requests to spam | Yes | Not offered yet |
| LinkedIn | No: unblock only in LinkedIn's settings | No | Yes | Not offered yet |
| X | DMs only | No: X's terms | Yes | Not offered yet |
| Discord | Yes | No: Discord's terms | Closes the DM | **Remove friend** |
| LINE | Yes | No | Yes | No |
| Slack | No: Slack has no user block | No | Closes the DM | No |
| XMPP | Yes, where the server supports blocking | No | This device | **Remove from contacts** |
| Matrix | **Ignore** (the account's ignore list) | No | This device | No |
| Steam | **Ignore** (Steam's ignored friends) | No | No | **Remove friend** |

Networks not listed (email, SMS, iMessage, IRC, GitHub and the nearby networks) have none. Email
keeps its own **Report spam** and **Unsubscribe** (see [email.md](email.md)).

- The contact profile and a 1:1 chat header show one **On <network>** group per account that has
  any of these, with **Block…** or **Unblock…**, **Block and report…**, **Delete chat…** and the
  network's remove action. Each opens its own confirmation.
- Blocking on the network leaves the chat and its history in `mux`. Mux's own Block in mux is
  independent of it: neither sets the other.
- An action the network does not confirm shows an error and changes nothing in `mux`.

### Where the actions are

The contact profile's ⋮ menu and the chat header's ⋯ menu hold them (see
[views.md](views.md#person-actions)). A hub row's or search result's long-press menu offers Hide and
Forget…. **Settings → People & contacts → Hidden and blocked** lists marked people, with Unhide and
Unblock.

An assistant or MCP client can propose these actions only through the approval policy (see
[safety.md](safety.md#rules)): Hide, Unhide, Block in mux and Unblock are **Contacts** actions,
and Forget is a **Delete** action.

## Connect and add

A person's profile can add them on the networks they are on: a friend request, a contact, a
roster entry or a new chat. It is the counterpart of [On the network](#on-the-network) and follows
the same rules (see [safety.md](safety.md#person-actions-on-a-network)): one explicit tap on one
person's profile, a confirmation that says what happens on that network, the same pacing, and an
entry in the person's action history. `mux` never adds anyone by itself, from a suggestion, a
search result, Graph or a rule, and never in bulk.

Each network's `add_contact` and `follow` capabilities say what is offered, or why not (see
[networks.md](networks.md#capabilities)).

| Network | Action | What happens there | State shown |
|---|---|---|---|
| Telegram | **Add to Telegram contacts** | `contacts.addContact` with the name Telegram knows; the user's own phone number is never shared | **In Telegram contacts** |
| Discord | **Add friend** | A friend request to that user | **Friends**, or **Request sent** |
| XMPP | **Add to roster** | A roster entry and a presence subscription request | **In roster**, or **Request sent** |
| Matrix | **Start chat** | A new direct chat with that user, who is invited | — |
| Steam | **Add friend** | A friend request to that Steam account | **Friends**, or **Request sent** |
| WhatsApp, Signal, Google Messages, SMS and email | **Add to phone contacts** | Android's own new-contact screen opens with the name and the number or address filled in; the user saves it there | **In your contacts**, when a contact card already has it |
| LinkedIn | **Open in LinkedIn** | The member's profile opens in the LinkedIn app, where the user can Connect or Follow | **Connected** (1st degree), when LinkedIn says so |
| Facebook / Messenger | **Open in Facebook** | Their profile opens in the Facebook app, where the user can add them | **Friends**, when Messenger says so |
| Instagram | **Open in Instagram** | Their profile opens in the Instagram app, where the user can follow them | — |
| X | **Open in X** | Their profile opens in the X app, where the user can follow them | — |
| GitHub | **Follow** where the account granted the `user:follow` scope, otherwise **Open on GitHub** | `PUT /user/following/{login}` | **Following** |

- LinkedIn invitations, Facebook friend requests and Instagram and X follows are not sent from
  `mux`: none of the pinned connectors makes those calls, and making them from an unofficial client
  is what those networks restrict accounts for. The profile opens in their own app instead.
- An action is offered only for an identity the person really has on that network and for an
  account the active profile includes, signed in and able to make a network change. For an
  existing Discord conversation, the external action uses the saved one-to-one chat whose
  peer and account match the visible identity and profile. Its state remains available in the
  accessible label. An existing device contact opens only when the local platform can verify
  the exact card.
- When the network does not confirm, the profile shows the error and nothing is retried.
- Add to phone contacts writes nothing itself. Once the user saves the card, it is a contact card
  like any other and links the person as usual (see [Merge rules](#merge-rules)).

## Profiles

A person can be a member of a profile (see [views.md](views.md#profiles)). The membership names one
of the person's identities, like a pin, so it follows the person:

- When two persons merge, the merged person is a member of every profile either was a member of.
- When a split moves the named identity off the person, the membership is re-anchored to an
  identity that stayed, so the person keeps it and the split-off identities do not.
- A person member claims only the person's own thread (their 1:1 chats, 1:1 emails and 1:1 events),
  never the groups they are in.

## Event attendees

Calendar event attendees are `email` identities, grouped like any other identity: by their email
key with the person's other addresses, chats and contact cards, and by manual merges. The thread an
event joins is decided by its exact set of other attendees as persons, after grouping (see
[calendar-meetings.md](calendar-meetings.md#events-in-threads)): one person is that person's thread,
exactly a group's members is that group's thread, anything else stands alone. Events never take part
in group merging or group suggestions.

## Connect codes

[Connect](views.md#connect) builds QR codes from what the core knows about a person and saves what
it scans as contact data on the device.

- **The user's identifiers.** `connect.self` lists, per logged-in account, the network, the account,
  the account's own network ID (its login ID) and, from the connector's remote profile, the phone,
  email, username and name. Gmail and GitHub accounts give their address and login, and Bitchat its
  signed verification code. The self person (`is_self`) adds its phones and emails, and gives its
  ID, name and picture, the chosen photo included. The UI builds the codes from this list.
- **A contact's identifiers** are their identities: the phone and email keys, the network ID, and the
  username the directory learned (the identity's `handle`), shown as `username` on each identity.
- **Matching a scan** (`connect.match`) looks up, on the device only, the persons with an identity
  that has a scanned phone or email key, the scanned network ID, the scanned username as its handle,
  or, for Bitchat, the fingerprint of the scanned Noise key. It also matches by canonical key (see
  [Identifier matching](#identifier-matching)): the key of each scanned profile link, and of each
  scanned username on its network, equal to an identity's own verified key (a live handle or ID, an
  imported record's own profile link) or to a profile link or IM address on one of the user's
  contact cards. The user's own person never matches.
- **Opening a scan's profile** (`connect.open`) records the identity a scan names when no person
  matches it, and returns its person. A network ID the code carries (a Discord user ID, a Messenger
  or X numeric ID, a LinkedIn member ID) is recorded on the device as that network's identity with a
  `lookup` source for a logged-in account of the network, and makes no request. A phone number or
  username is looked up once through the network's identifier lookup on a logged-in account, the
  way New conversation looks one up (see [directory.md](directory.md#live-search)), under that
  account's lookup budget, gap and backoff; the hit is stored with a `lookup` source. A network with
  no identifier lookup for that kind, or no logged-in account, gets an error and records nothing.
- **Saving a scan** (`connect.save`) writes it as a contact card on the `qrcontacts` network (account
  `qrcontacts:device`, "Scanned codes"): the name, the phone and email keys, and the URLs and
  username in the card's extra data. Like any card it glues identities with the same phone or email
  (see [Merge rules](#merge-rules)). When the user picked a person, the card joins that person by a
  manual merge op (`Linked by you`); otherwise it becomes a person of its own. Saving makes no network
  call.

