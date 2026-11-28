# Contacts

Address books link identities on different networks into one person (see [people.md](people.md)).

The [contact field inventory](contact-fields.md) maps each source to the fields mux reads or writes
and where those fields are used.

## Contact details

A profile's **Details** section combines the supported fields from its visible identities, the
phone address book, and values added in mux. Equal values of the same type appear once with a
storage badge for each source. The badges describe where the value is stored or observed, and
opening them shows the exact sources and available destinations. For example, a number from
WhatsApp can be copied to a linked writable phone card with confirmation and then shows both badges.
Copying a field preserves its original source. A directory or account can be edited only when its
connector supports the exact field and write operation. Imported and inferred facts remain read-only
in their source and can be copied to a writable destination.

**Add detail** offers phone and email, postal address, organization, job title, birthday,
nickname, website, note, and a custom label. It starts with Phone contacts for a supported field
when there is one writable linked card. The user can choose among verified phone cards when there
are several. **mux** stores a value locally when the field is custom, there is no writable card,
or the user chooses it. The same storage is available on a photo-only profile. A mux detail can be
edited or removed and follows the identity it was
saved with during merges and splits. Manually recorded details do not change identity merge keys
or send destinations. A stored website can supply an avatar through **Use website icon as photo** in the
field’s storage menu. The request uses the site's public HTTPS host and keeps its result on the device.

## Google contacts

`mux` has no Google Contacts source. Google contacts reach it through the phone's own address book:
Android syncs every Google account's contacts to the phone, and `mux` reads them as phone contacts
(below). A direct People API source would need the user's own Google Cloud project and OAuth client,
which is not worth its setup for a personal app when the phone already holds the same contacts.

## Phone contacts on Android (P1)

The phone's own address book is the easiest way to link SMS/RCS, WhatsApp and Telegram contacts by
phone number, and it needs no sign-in. It is also how Google contacts arrive: keep contact sync on
for the Google account in the phone's settings.

- **Opt-in.** `mux` asks for `READ_CONTACTS` only after the user taps **Use phone contacts**, in
  Settings → People & contacts or on the Suggestions screen. Until then it never reads the address book.
- **Reading.** Kotlin code reads `ContactsContract`: each contact's display name, phone numbers,
  email addresses and thumbnail photo.
- **Graph fields.** The same read also takes each contact's dated events (birthday, anniversary,
  other), postal addresses, and company and job title. The core hands them to Graph (see
  [graph.md](graph.md#card-facts)) while Graph is on. The card retains the typed values for
  **Details** even while Graph is off. A postal address's country can also hint the country of a
  number (below).
- **Cards.** It hands them to the core in one `contacts.device_sync` request, which writes each
  contact as a contact card (see [data-model.md](data-model.md#contact-cards)):
  - network `androidcontacts`, `native_id` `device/<lookup key>`, under one account
    `androidcontacts:device` of kind `contacts`;
  - its name is the contact's full display name. When the phone's display name has fewer words than
    the structured name (prefix, given, middle, family, suffix), the structured name is used; when
    the name is a single word and the contact has a company, the company follows in parentheses
    ("Dave's (Auto Repair)"). Its picture is the thumbnail, kept as a blob;
  - phones become `phone` keys through `NormalizePhone`, read in the SIM's country, else the locale's;
    emails become `email` keys through `NormalizeEmail`;
  - a number written without a country code that is not a possible number in that country, such as
    a foreign number, is read in a country the contact itself hints, in this order:
    1. **address**: the country of one of the contact's postal addresses, as written on the address,
       else its city or full text placed through Graph's on-device gazetteer (see
       [graph.md](graph.md)). The address remains sourced to the phone card;
    2. **identity**: the countries of the full international numbers of the other identities in the
       person the card belongs to at the time of the sync (a WhatsApp or Signal number, say).

    A hinted country counts only when the number is a valid number there (libphonenumber's validity
    check, not merely a possible length). The number then becomes a `phone` key like any other, so
    it merges, and the card's `extra.phone_country_hint` records which hint gave its country
    (number → `address` or `identity`; a number with no entry was written with its country code or
    read in the SIM's country). When hints give different valid numbers, or no hint gives a valid
    one, no country is guessed;
  - a number no country reads that way, such as a foreign number with no hint or a short code, is
    kept on the card as written (whitespace collapsed, once each) and shown on the profile after the
    card's phone keys. It is never a key, so it never merges; adding the country code on the phone,
    or a hint appearing, turns it into a key on the next sync. A value with no digit at all is
    dropped;
  - a card never takes part in a conversation.
- **Staying current.** It syncs when the app starts and whenever the address book changes (a
  `ContentObserver`, debounced so a burst of changes is one sync). Each sync is complete, so a
  contact deleted on the phone loses its card. Only one sync runs at a time. At start it first
  compares a cheap fingerprint (the contact count and the latest change time) and skips the full
  read when a sync ran in the last 10 minutes and nothing changed. The fingerprint includes a format
  version, raised when a newer version keeps more of a card, so the first start after such an update
  syncs in full and fills in existing cards.
- **Health.** Accounts shows when Phone Contacts last synced. A failed read or save shows
  **Contact sync failed** and **Retry sync**. The red dot on More and the Accounts count include
  this failure until a sync succeeds. The Phone Contacts account row and its settings offer
  **Sync now** while access is on. **Sync now** and **Retry sync** reread the full address book
  with the existing Android read permission. **Contacts access off** offers **Use phone contacts**
  to restore permission.
- **Turning it off.** If the permission is revoked, the next start removes every phone-contact card.
- Settings → People & contacts (see [views.md](views.md#contact-settings)) shows **Phone contacts**: on, or
  not granted with the **Use phone contacts** button.

### Android detail fields and editing

The complete Android sync includes labelled phone numbers, email addresses, postal addresses,
birthdays, companies, job titles, websites, nicknames and notes. The displayed phone value keeps
its original spelling and punctuation. Country-aware phone matching remains separate. The sync
keeps up to 64 detail values per contact, with up to 2,048 UTF-8 bytes per value and 80 per
label. The legacy address and Graph reads retain their own scope.

Adding a detail to a linked Android contact requires a direct user action and Android write
permission. mux lists the writable address-book entries that make up that contact, so the user can
choose exactly where to save it. Android may sync the updated entry to its owning account. mux checks
the chosen entry again, avoids adding a duplicate on it, and verifies the saved field. An edit can
update a single writable field when its original value and label identify exactly one Android row.
Edits to structured postal components or a label shared by a company and title belong in Android
Contacts.

## Device contacts on macOS (P2)

- On macOS, the Swift helper reads Contacts.framework (`CNContactStore`) and pushes contacts through
  the same request.

## Network contact names

Contact names that networks provide, such as WhatsApp push names and Telegram contacts, are used
only for merge suggestions, never for auto-merge.

## Network directories and file imports

Each chat account's own contact list (WhatsApp's synced address book, Telegram contacts, Google
Messages' phone contacts, Slack workspace members) and the user's own LinkedIn and Facebook exports
are imported as described in [directory.md](directory.md). Each export supplies directory people
with provenance from the import, and leaves the user's address book alone. See [Data exports](data-exports.md).

## Email signatures

People's email signatures (see [email.md](email.md#signatures)) are a contact source of their own,
read on the device from the email `mux` already holds, with no permission and no network. They give
suggestions on the sender's person and, for a phone or email seen in many of their signatures, an
`emailsig` identity that links like a contact card's keys (see
[people.md](people.md#email-signatures)). Settings → People & contacts → **Email signatures** turns
it off.

## Google Photos names

The names the user gave face groups in Google Photos arrive from Takeout exports as identities on
the `gphotos` network, not as contact cards: they carry no phone or email, and a name alone never
merges, so they are only suggested (see [google-photos.md](google-photos.md)).
