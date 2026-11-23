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

## Device contacts (P2)

- On macOS, the Swift helper reads Contacts.framework (`CNContactStore`) and pushes contacts through
  `ingest`.
- On Android, Kotlin code reads `ContactsContract` and pushes contacts through `ingest`.

## Network contact names

Contact names that networks provide, such as WhatsApp push names and Telegram contacts, are used
only for merge suggestions, never for auto-merge.
