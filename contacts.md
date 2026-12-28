# Contacts

Address books link identities on different networks into one person (see [people.md](people.md)).

The [contact field inventory](contact-fields.md) maps each source to the fields mux reads or writes
and where those fields are used.

## Contact details

A profile’s **About** combines contact fields from its visible identities, linked address books,
provider profiles and archives, and values added in mux. The type is on the left. Its values
stack on the right, each with a group of source icons at the far edge. Equivalent values share a
row. Tap the icons to see every source, its account and collection when recorded, how the value
was observed or inferred, and the original supplied value when it was corrected. Network badges
use network icons. A pen identifies local edits, and a magnifying glass identifies inference.
Inferred details keep their review actions.

**Edit** opens the contact fields for editing. **Add field** can store a name, phone, email, address,
organisation, job title, department, birthday, anniversary, relationship, site, handle, pronouns,
language, time zone, note or a custom field. The field vocabulary can grow as sources add new types.
A supported Phone contacts field can be edited or copied to an exact writable card with confirmation.
Editing a provider value in mux records a correction on the identity that supplied it, with the
original available in its source information. Mux edits and custom fields can be removed, and
they follow their anchor identity through merges and splits. A correction leaves the provider
record, identity keys and message routes intact.

Tapping a phone icon calls that exact saved number on Android. The device dialer fills in the number
when direct calling is unavailable. Email opens a draft to that exact visible address in the
person's conversation, using the active profile's email routes. An address can open in the device
map app, and a verified saved coordinate can also open in the mux Map. Link icons copy or open the
exact URL. A full date opens that day in the mux Calendar. A date without a year opens the next
occurrence, including today. A date action creates no event. The same source view offers
**Copy to…** and, for a website, **Use website icon as photo**. The latter uses the site’s public HTTPS host and keeps its
result on the device.

The field types are informed by the [Google People contact model](https://developers.google.com/people/api/rest/v1/people).
Each connector contributes only fields it actually reads with its existing account access.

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
  Settings → People & contacts, on the Suggestions screen or in Graph's
  [Add more sources](graph.md#add-more-sources). Until then it never reads the address book.
- **Reading.** Kotlin code reads `ContactsContract`: each contact's display name, phone numbers,
  email addresses and thumbnail photo.
- **Graph fields.** The same read also takes each contact's dated events (birthday, anniversary,
  other), postal addresses, company and job title, and labels: the contact groups the user made,
  such as "Family" (system groups such as "My Contacts" and "Starred in Android" are skipped). The core hands them to Graph (see
  [graph.md](graph.md#card-facts)) while Graph is on. The card retains the typed values for
  **About** even while Graph is off. A postal address's country can also hint the country of a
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
  read when a sync ran in the last 10 minutes and nothing changed. A change notice compares the
  same fingerprint and skips the read when nothing changed since the last successful sync, since
  other apps' sync adapters send notices without changing any contact. The fingerprint includes a
  format version, raised when a newer version keeps more of a card, so the first start after such an
  update syncs in full and fills in existing cards. A failed sync is tried once more a minute later.
  Graph reads the address book's dates, addresses and employers from the same sync even when a card
  failed to save.
- **Health.** The Accounts row shows when Phone Contacts last synced or reports **Contact sync
  failed**. The red dot on More and the Accounts count include this failure until a sync succeeds.
  Open the Phone Contacts account for **Sync now**, or **Retry sync** after a failure. Both actions
  reread the full address book with the existing Android read permission. **Contacts access off** offers **Use phone contacts**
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

### Saving and editing phone contacts

mux saves new contacts and changes to the phone's own address book (`ContactsContract`), never
through a cloud API. A contact in a Google account on the phone reaches Google through Android's own
contact sync, which is how an edit made in mux "syncs".

- **Permission.** mux asks for Android's write access only when the user first saves or edits a
  phone contact, with the reason ("To save this contact in your phone's contacts"). When phone
  contacts are not on yet, the same moment also asks to read them, because a saved contact appears
  in mux only through that read. Nothing is asked earlier, and a refusal saves nothing.
- **New contact.** The form takes a given and family name, phone numbers, email addresses, an
  optional note and an optional photo, chosen with the system photo picker, which needs no
  permission and is saved at most 720 pixels on its long side. **Save to** lists the writable accounts on the phone: the
  Google and other accounts that hold or can sync contacts, and **On this phone**. **Choose another
  account** opens Android's account chooser, which only lists account types with an uploading
  contacts sync adapter. On Android 8 and later that chooser lets the selected account become
  visible to mux, including an account that has no saved contacts yet. mux uses the account name and
  type locally as the save destination. It requests no sign-in credentials. The picker defaults
  to Android's default contacts account when available, otherwise the account holding the most
  contacts, otherwise **On this phone**, and remembers the last choice. Saving inserts one new
  contact in that account in a single step, then reads the address book at once, so the person
  appears in mux immediately. If the person has not appeared after about 10 seconds, the form says so
  and stays open; tapping **Save** again with the same details looks for that contact and saves no
  second one. The saved card's phone and email keys join it to the person's
  existing chats by the usual rules (see [people.md](people.md#merge-rules)), so an existing SMS or
  WhatsApp chat with that number shows the new name without a merge suggestion.
- **Add to an existing contact.** The user picks a person. mux adds the number or address to that
  person's writable phone contact entry; with several entries, the user chooses which. A person
  with no writable phone contact gets a new one with the person's name and the value.
- **Editing.** On a person's profile, **Edit** changes names, numbers and email addresses on the
  linked writable phone contact entries and shows which entries a change will update. With several,
  the entries holding the old value are preselected and the user confirms; mux never picks
  silently. Network profiles, imports (Takeout, vCard, LinkedIn and others) and Google Photos names
  are never changed: an edit there stays a correction in mux (see [Contact details](#contact-details)).
  A person without any writable phone contact gets **Save to phone contacts**, which opens the new
  contact form filled in from the person.
- **Safety.** Before writing, mux reads the entry again and writes only if it has not changed since
  it was shown. If it changed, mux shows the current values instead of overwriting them. This flow
  never deletes a phone contact.
- **Changes from elsewhere.** An edit made in the phone's Contacts app or on Google arrives through
  the normal phone contacts sync (above): the change notice and fingerprint catch it, and the next
  read updates the card and its person.

On macOS the same flows save to the Mac's Contacts through the Swift helper's `CNContactStore`
(see [Device contacts on macOS](#device-contacts-on-macos-p2)). **Save to** lists the Contacts
containers (iCloud, On My Mac and others), defaulting to the Contacts default. Saving the first
contact asks for Contacts access and turns on reading Mac Contacts, which is how the saved card
reaches mux. A Mac contact is one entry, so adding a number or address and editing the name go to
that contact; the name edit re-reads it first and writes only if it still holds the name the user
saw. Creating a contact with a note and adding or editing a note on a linked Mac contact require
Apple's Contacts notes entitlement in the signed native helper. When available, mux checks the
current note before editing and verifies the written note. A build without that entitlement leaves
the note field out of its native Contacts save form and keeps regular contact writes available.
Apple requires approval before distributing a build with the entitlement. [Apple Contacts notes entitlement](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.contacts.notes)

## Device contacts on macOS (P2)

- On macOS, the Swift helper reads Contacts.framework (`CNContactStore`) and pushes contacts through
  the same request under the separate `maccontacts` account. Choose **Accounts → Add account → Contacts**
  to opt in. Mux reads names, phone numbers, email and postal addresses, organization, job title,
  department, birthday, websites and available thumbnails. A helper signed with Apple's Contacts
  notes entitlement also reads the note. It reapplies only a complete snapshot.
  While Contacts reports no change, the helper reads it again at most every 10 minutes.
  Thumbnails above the size budget keep their existing mux avatar. A denied or interrupted read keeps the previous snapshot. New contacts, added numbers and addresses, and name edits made in mux are saved to Contacts (see [Saving and editing phone contacts](#saving-and-editing-phone-contacts)); everything else is edited in Contacts.

## Network contact names

Contact names that networks provide, such as WhatsApp push names and Telegram contacts, are used
only for merge suggestions, never for auto-merge.

## Nearby peers

A nearby endpoint is eligible as a contact only when its connector has durable, authenticated
trust for that exact peer in an account visible in the active profile. KDE Connect uses the
paired device ID and pinned certificate. LocalSend requires a reviewed and authenticated
fingerprint. Discovery, reachability, an alias, and past chat activity are insufficient to establish
contact eligibility. Bitchat and Bonjour have no durable peer trust in the current implementation.

An eligible peer can enter the existing manual merge suggestions while it is separate from the
matching person. The usual matching rules and confidence apply. If distinct eligible nearby peers
share the same alias, their aliases do not identify which peer to suggest. Pairing and verification alone
never merge people. Unpairing or revoking verification removes the endpoint from contact and
suggestion eligibility while retaining chat history and existing manual identity links.
The chat header opens the contact profile. Its paired KDE Connect and verified LocalSend
identity rows can mark that exact device as the user's own or remove that mark. This uses the existing self identity
mechanism and leaves pairing, verification and sending permissions as they were.

## Find devices

A saved [Find device](find-devices.md) has its own account-scoped identity and can be linked
through the existing manual contact merge and split controls. After a successful Apple Find My
refresh, Mux can suggest linking a device Apple identifies as belonging to that account when the
verified Apple Account email matches exactly one saved contact. The user reviews and accepts the
suggestion. Device names supply no ownership evidence. A link shares the contact grouping and
leaves all messaging and device actions bound to their original account and exact device or
recipient.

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
