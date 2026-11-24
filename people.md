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
  - LinkedIn: none, because LinkedIn shows no phones or emails. A LinkedIn identity joins a person
    by a name suggestion or a manual merge.
  - Instagram: none, because the connector reports only the username (`instagram:<username>`), which
    is the identity's handle for search but not a key. An Instagram identity joins a person by a
    name suggestion or a manual merge.
  - Slack: none at the pinned connector, which reports only Slack's internal user ID and not the
    profile email. A Slack identity joins a person by a name suggestion or a manual merge.
  - Every network: the `tel:` and `mailto:` identifiers the bridge reports for a ghost. An
    identifier in the network's own scheme (`instagram:<username>`, `telegram:<username>`) is not a
    key; it becomes the identity's handle, which search matches.

## Merge rules

The rules apply in this order:

1. **Auto-merge on a strong key.** Any two identities that share a normalized phone or email key
   belong to one person.
2. **Contact cards are glue.** A contact card with phone P and email E links every identity that
   carries P or E into one person.
3. **A unique full name in your contacts links too.** A chat or email identity whose full name (at
   least two words, compared case-, accent- and punctuation-insensitively) equals a contact card's
   is linked to that card automatically, but only when the match is unique: exactly one card has
   that name, and the identity is the only one with that name on its network. A network that has
   two identities with the name links neither of them, without affecting other networks. This is how keyless identities, such as
   Messenger's, join the person their phone contact describes. A name that is only a phone number
   never counts.
4. **Suggest, never auto-merge, on name similarity.** When identities on different networks have no
   shared key but similar display names (Messenger "Nadia Nadja" and WhatsApp "Nadja"), `most`
   suggests merging them. One tap accepts a suggestion.
5. **Manual merges and splits always win** over automatic grouping. A pair the user split apart is
   never re-linked by a key or a name; a pair whose name suggestion the user dismissed is never
   linked by name.

Auto-merge uses exact normalized keys and exact unique full names only, never fuzzy matching.

The user's own identities (the identity of each logged-in account, and everything grouped with it)
form the **self** person. It never appears in the hub as a person thread and is never suggested.

### Suggestions

- A suggestion proposes merging two persons whose identities are on different networks, share no
  key, and have similar names: the words of one name all appear in the other ("Nadja" and "Nadia
  Nadja"), comparing case-, accent- and punctuation-insensitively, with words of at least three
  letters.
- Contact cards count as names but not as networks: a person's card name is compared like any
  other name, and two persons that both have a card can still be suggested. Two persons that are
  only contact cards, with no chat or email identity, are never suggested: that is the address
  book's own business. Display names that are only a phone number are never compared.
- Pairs that share an exact key, or a unique full name with a card, are linked automatically and
  never appear as suggestions.
- Every suggestion says why, in plain words: "Similar names", or "Name in your contacts" when the
  matching name is a contact card's.
- Persons the user split apart are never suggested again.
- Identities that take part only in Facebook Marketplace chats (see
  [views.md](views.md#marketplace-threads)) are never suggested: a Marketplace buyer or seller is
  not a contact.
- A suggestion has a stable ID derived from its members, so it survives recomputation.

### Tiers and directory identities

Directories add thousands of identities, so persons have a **tier**:

- `engaged`: the person has a conversation or an email with the user;
- `card`: the person has a contact card but no conversation;
- `directory`: the person has only directory, search or lookup identities (see
  [directory.md](directory.md#provenance)).

Suggestions treat directory identities as networks, but not as chats:

- Two persons that are both `directory` are never suggested, like two card-only persons.
- A `directory` person is suggested only against an `engaged` or `card` person.
- When the shorter name is a single word, it must match exactly one `directory` person; otherwise
  the match is too weak and is not suggested.
- A person shows at most 3 open suggestions, the highest ranked.
- Identities known only from a live search (`search` provenance) are never suggested.

Suggestions are ranked, highest first, by:

1. the names: a full-name match before a word-subset match;
2. a contact card on either side;
3. the directory relation: friends, connections and address-book entries before workspace members;
4. the more recent activity of either person.

The Suggestions list is sorted by this rank.

### Graph

Graph (see [graph.md](graph.md)) is an optional layer over persons. It names people by identity,
`(network, native_id)`, so its facts follow a person through merges and splits the way their
messages do, and nothing here depends on it: grouping, tiers, suggestions and the merge-op log are
the same with Graph off.

## Person name and picture

- A rename always wins.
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
- The person's picture is the best available identity picture: a contact card photo first, then
  WhatsApp, Telegram, Messenger, Google Messages and the rest. This is the **Automatic** choice.
- **A chosen photo wins.** On the contact profile the user can pick the photo of one of the
  person's identities, or a photo of their own (see [views.md](views.md#choose-photo)). A chosen
  identity photo follows that identity's picture as it changes, but no other identity's picture
  replaces it; a photo of the user's own never changes. If the chosen identity leaves the person
  (a split) or loses its picture, the Automatic choice applies. **Automatic** clears the choice.
- The choice is stored like the default send channel, anchored on one of the person's identities
  (see [data-model.md](data-model.md#chosen-photo)), so it survives merges and splits; after a
  merge, the most recently made choice of the merged persons wins.
- The chosen photo is the person's picture everywhere: the hub, the person view, the contact
  profile, search results and notifications.
- A photo of the user's own is kept on the device as a local media file. It is never uploaded to
  any network.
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
  - `rename` lists the person's identities and the new name. It names the person holding most of
    those identities.
  - `dismiss` lists the identities of the two persons of a dismissed suggestion. A dismissed
    suggestion stays dismissed.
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

The **Merge contacts** screen merges contacts chosen together. It opens from a suggestion's
**Edit** and from the People directory's **Add to…**; to merge any contacts without starting from
one, select them in the [People directory](views.md#people-directory) and tap **Merge**. Starting
from a person, the [Edit screen](views.md#edit-screen) does both merging and splitting.

- A search field finds persons and identities across all networks by name, phone, email or handle,
  including directory identities and live network results (see
  [directory.md](directory.md#people-search)). A live result is stored as an identity before it is
  merged.
- The user selects several results and merges them into one person.
- Opened from a person, the person is preselected, so the screen adds contacts to that person.

### Suggestions

The **Suggestions** list shows every open suggestion, for example "Nadja (WhatsApp) and Nadia Nadja
(Messenger) look like the same person".

- **One card per anchor.** When one person has several candidates ("Matt" could be "Matt A" or
  "Matt B"), they form one matching card: "Is Matt (WhatsApp) the same as…", with the candidates
  listed beneath. Each candidate shows its picture, name, networks, how it is known (its identities)
  and the reason. A `directory` candidate says how it is known in plain words, for example "In
  your LinkedIn connections" (see [directory.md](directory.md#provenance)).
  - The anchor is the person of the higher [tier](#tiers-and-directory-identities) (`engaged`, then
    `card`, then `directory`); within a tier, the person in the most suggestions; on a tie, the
    more recently active one. Each person anchors at most one card. The core's ranking (see
    [Tiers and directory identities](#tiers-and-directory-identities)) orders the cards and the
    candidates.
  - The user checks the candidate to merge, or several if they are truly one person, then taps
    **Merge**: the checked candidates are merged into the anchor and the unchecked ones are
    dismissed for this pair. **Dismiss all** dismisses every candidate; **Skip** hides the card until
    the screen is opened again.
- A suggestion with a single candidate keeps the simple card:
  - **Approve** merges the suggestion with one tap.
  - **Edit** opens the proposed group: the user can remove members, add more contacts by search,
    and then approve the edited group.
  - **Dismiss** hides the suggestion for good.
- Group suggestions (see [Group merging](#group-merging)) are grouped the same way, around the
  group with the most suggestions: "Is Fords (WhatsApp) the same group as…".

### Editing a person

From the contact profile, the [Edit screen](views.md#edit-screen) shows all of the person's
identities checked, and everything else by search. In one save the user can:

- uncheck identities to split them off, which become a person of their own,
- check identities or persons to merge them in.

The save writes one `merge` op of everything checked, then one `split` op of the unchecked
identities from the rest. The profile also renames the person.

## Group merging

The user merges the same group on several networks into one merged group (see
[views.md](views.md#merged-groups)). Group merges are always manual: `most` suggests, the user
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
- **Group suggestions** compare the members of group chats on different networks, resolved to
  persons through person grouping and leaving out the user's own identities:
  - the same set of at least 2 other members ("Same members");
  - one member different, with at least 2 shared ("All but one member in common");
  - the same title, ignoring case, accents and punctuation, with at least half of the smaller
    group's members shared ("Same name, most members in common").
- Group suggestions appear in the same **Suggestions** list as person suggestions, as "Fords Adam
  Nadja Eve (WhatsApp) and Fords Adam Nadja Eve (Messenger) look like the same group" with the
  reason. **Merge** merges them with one tap; **Dismiss** hides the suggestion for good.
- Pairs the user dismissed, or split apart, are never suggested again. A suggestion's ID derives
  from its conversations' native IDs, so it survives recomputation.
- Suggestions are re-evaluated whenever group membership, person grouping or the group ops change.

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
  or, for Bitchat, the fingerprint of the scanned Noise key. The user's own person never matches.
- **Saving a scan** (`connect.save`) writes it as a contact card on the `qrcontacts` network (account
  `qrcontacts:device`, "Scanned codes"): the name, the phone and email keys, and the URLs and
  username in the card's extra data. Like any card it glues identities with the same phone or email
  (see [Merge rules](#merge-rules)). When the user picked a person, the card joins that person by a
  manual merge op (`Linked by you`); otherwise it becomes a person of its own. Saving makes no network
  call.

