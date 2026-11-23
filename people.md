# People

The `people` component groups identities into persons. A person's identities are what the person
view, the hub's person threads and reply routing all build on.

## Contact sources

Contact sources are essential. A WhatsApp identity carries only a phone number and an email carries
only an address, so linking one person's WhatsApp to the same person's Gmail needs something that
knows both: an address book. [contacts.md](contacts.md) describes the sources:

- Google Contacts, per Google account, is the primary seed (P1), because one contact card holds
  phones and emails together.
- The macOS and Android device address books are added at P2.
- Contact names that networks provide (WhatsApp push names, Telegram contacts) are a weak signal,
  used only for suggestions.

A contact card is stored as an identity on its contacts network (`gcontacts`, and at P2
`androidcontacts` or `maccontacts`), with the card's phones and emails as its identity keys (see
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
  - Telegram, Signal: the phone, when the contact shares it.
  - Google Messages (SMS, MMS and RCS): the phone or email of the handle.
  - Every network: the `tel:` and `mailto:` identifiers the bridge reports for a ghost.

## Merge rules

The rules apply in this order:

1. **Auto-merge on a strong key.** Any two identities that share a normalized phone or email key
   belong to one person.
2. **Contact cards are glue.** A contact card with phone P and email E links every identity that
   carries P or E into one person.
3. **Suggest, never auto-merge, on name similarity.** When identities on different networks have no
   shared key but similar display names (Messenger "Nadia Nadja" and WhatsApp "Nadja"), `most`
   suggests merging them. One tap accepts a suggestion.
4. **Manual merges and splits always win** over automatic grouping.

Auto-merge uses exact normalized keys only, never fuzzy matching.

The user's own identities (the identity of each logged-in account, and everything grouped with it)
form the **self** person. It never appears in the hub as a person thread and is never suggested.

### Suggestions

- A suggestion proposes merging two persons whose identities are on different networks, share no
  key, and have similar names: the words of one name all appear in the other ("Nadja" and "Nadia
  Nadja"), comparing case-, accent- and punctuation-insensitively, with words of at least three
  letters.
- Persons the user split apart are never suggested again.
- A suggestion has a stable ID derived from its members, so it survives recomputation.

## Person name and picture

- A rename always wins.
- Otherwise the person takes the name of a contact card, then of an identity in network order
  (Google Messages, WhatsApp, Telegram, Signal, Messenger, then the rest). A name that is only a
  phone number is used only when nothing better exists.
- The person's picture is the best available identity picture: a contact card photo first, then
  WhatsApp, Telegram, Messenger, Google Messages and the rest.

## The merge-op log

- Manual changes are stored as an append-only log:
  `merge_op(op_id, ts, kind, args)`, where `kind` is `merge`, `split`, `rename` or `dismiss`.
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

## Person header

The person view's header lists the person's identities (phones, emails, network handles) and offers
merge, split and rename actions.

## Merge management

Every action below writes to the merge-op log, so it is deterministic and later syncable.

### Merge contacts

The **Merge contacts** screen opens from the hub and from the person view.

- A search field finds persons and identities across all networks by name, phone, email or handle.
- The user selects several results and merges them into one person.
- Opened from a person, the person is preselected, so the screen adds contacts to that person.

### Suggestions

The **Suggestions** list shows every open suggestion, for example "Nadja (WhatsApp) and Nadia Nadja
(Messenger) look like the same person".

- **Approve** merges the suggestion with one tap.
- **Edit** opens the proposed group: the user can remove members, add more contacts by search, and
  then approve the edited group.
- **Dismiss** hides the suggestion for good.

### Editing a person

From the person view's header (or a person in the merge screen) the user sees all of the person's
identities and can:

- split off one or more identities, which become a person of their own,
- add more identities or persons by search, which merges them in,
- rename the person.
