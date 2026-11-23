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

## The merge-op log

- Manual changes are stored as an append-only log:
  `merge_op(op_id, ts, kind, args)`, where `kind` is `merge`, `split` or `rename`.
- Replaying the log reproduces the user's manual grouping, so it can later sync between devices
  (see [sync.md](sync.md)).
- A split is remembered. Identities the user split apart are never re-merged automatically, even
  when they share a key, such as a shared family phone or email.

## Determinism

Auto-merges are a deterministic function of the identities and contact cards. Two devices that see
the same contacts produce the same automatic grouping.

## Person header

The person view's header lists the person's identities (phones, emails, network handles) and offers
merge and split actions.
