# Contacts

Address books link identities on different networks into one person (see [people.md](people.md)).

## Google Contacts (P1)

- The `gcontacts` source reads the People API connections of each Google account with the
  `contacts.readonly` scope.
- It rides the same OAuth grant as Gmail for that Google account.
- Each contact's phones and emails become identity keys, which drive auto-merge.

## Device contacts (P2)

- On macOS, the Swift helper reads Contacts.framework (`CNContactStore`) and pushes contacts through
  `ingest`.
- On Android, Kotlin code reads `ContactsContract` and pushes contacts through `ingest`.

## Network contact names

Contact names that networks provide, such as WhatsApp push names and Telegram contacts, are used
only for merge suggestions, never for auto-merge.
