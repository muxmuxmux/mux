# Contacts

Address books link identities on different networks into one person (see [people.md](people.md)).

## Google Contacts (P1)

- The `gcontacts` source reads the People API connections of each Google account with the
  `contacts.readonly` scope.
- It rides the same OAuth grant as Gmail for that Google account (see
  [email.md](email.md#oauth)). Adding it is a sign-in that asks for `contacts.readonly`
  incrementally; a Gmail account on an app password needs this OAuth sign-in for its contacts.
- Each Google account's contacts are one account, `gcontacts:<address>`, of kind `contacts`.
- It syncs at start and every 30 minutes, since the People API has no push. A sync token makes later
  syncs fetch only changes; when Google expires the token, the next sync reads everything again.
- Each contact is a contact card (see [data-model.md](data-model.md#contact-cards)):
  - its name is the card's display name;
  - its picture is the card's photo, unless Google marks it a generated default, kept as a blob;
  - its phones (the People API's canonical E.164 form, otherwise normalized in the default region)
    and emails become identity keys, which drive auto-merge;
  - a card deleted in Google, or no longer returned by a full sync, is removed.

## Phone contacts on Android (P1)

The phone's own address book is the easiest way to link SMS/RCS, WhatsApp and Telegram contacts by
phone number, and it needs no sign-in. Google Contacts needs "Sign in with Google" (OAuth); a Gmail
account added with an app password has no contacts access.

- **Opt-in.** `most` asks for `READ_CONTACTS` only after the user taps **Use phone contacts**, on the
  Accounts screen or the Suggestions screen. Until then it never reads the address book.
- **Reading.** Kotlin code reads `ContactsContract`: each contact's display name, phone numbers,
  email addresses and thumbnail photo.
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
  - a card never takes part in a conversation.
- **Staying current.** It syncs when the app starts and whenever the address book changes (a
  `ContentObserver`, debounced so a burst of changes is one sync). Each sync is complete, so a
  contact deleted on the phone loses its card. Only one sync runs at a time. At start it first
  compares a cheap fingerprint (the contact count and the latest change time) and skips the full
  read when a sync ran in the last 10 minutes and nothing changed.
- **Health.** The Accounts screen shows the phone contacts account as "Synced <N> contacts · <time>"
  after a sync, "Contacts access off" (needing attention) when the permission is revoked, and an
  error when a sync fails.
- **Turning it off.** If the permission is revoked, the next start removes every phone-contact card.
- The connection doctor (see [login-and-health.md](login-and-health.md)) shows **Contacts access**:
  on, off, or not granted, with a button that leads to the same opt-in.

## Device contacts on macOS (P2)

- On macOS, the Swift helper reads Contacts.framework (`CNContactStore`) and pushes contacts through
  the same request.

## Network contact names

Contact names that networks provide, such as WhatsApp push names and Telegram contacts, are used
only for merge suggestions, never for auto-merge.

## Network directories and file imports

Each chat account's own contact list (WhatsApp's synced address book, Telegram contacts, Google
Messages' phone contacts, Slack workspace members) and the user's own LinkedIn and Facebook exports
are imported as described in [directory.md](directory.md). An export is stored as contact cards, on
the contacts networks `linkedinexport` and `fbexport`.
