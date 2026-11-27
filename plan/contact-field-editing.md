# Typed contact editing

Plan for approval. The [contact field inventory](../contact-fields.md) records what ships today.

**Decision.** Use one typed field and provenance registry in Core for Profile, field capabilities
and downstream projections. Keep an observation distinct from a user choice. Opening a record or
giving a field a recognizable shape does not make it eligible for merge, send, or event deduplication.

## Registry and data

Register each field's stable ID, data shape, recognizable editor, cardinality, display formatter,
comparison rules, validation, sensitivity, allowed sources and eligible consumers. Each source
declares its fields, read scope, create/update/delete support, and who can write. A supporting
adapter and fixture are required before an operation is added. Unknown types remain visible as
read-only values across version changes and do not enter downstream calculations.

A field value keeps the source's original form and a typed form. Where a source supplies an exact
row ID, keep it with its source kind, account, identity anchor, adapter field path, access policy,
observation time and expected revision. A local mux record has a stable ID and an explicit person
or identity anchor. A copy includes its original source reference as history, while the destination
has its own record and evidence. Resolution is computed for the active profile on read. Preserve
source cardinality even when the user sees one display row.

Keep local records with their own stable identity and access scope when the external source goes
away. A temporarily unavailable phone card can be shown as unavailable without losing a separately
saved local field. Never assign an orphaned field to another person by similarity.

| Field or group | Typed editor and value | What feeds from it |
| --- | --- | --- |
| Name | Full display name plus optional prefix, given, middle, family and suffix parts. Keep nickname a separate labeled value. | Profile name override and permitted search. Verified name matching remains separate. |
| Photo | Source photo reference or app-private selected image. Choose or restore Automatic. | Display and local sharing. Only eligible identity images feed perceptual suggestions. |
| Phone | Original number, known region, normalized E.164 when justified, optional extension and Mobile/Home/Work/Other label. | Display/copy. Eligible exact address only after validation and separate routing authorization. |
| Email | Literal address and Home/Work/Other label. | Exact sending or calendar recipient when authorized. Grouping aliases use an explicit matching policy separate from delivery address. |
| Postal address | Labeled street lines, locality, district where present, region, postal code and country. Preserve formatted-only legacy input without guessing the parts. | Profile and optional Graph place projection under existing location settings. Work or other addresses stay labeled and do not become home automatically. |
| Work | One employment entry with organization and optional role/title and label, preserving which provider row paired them. | `works_at` and assisted organization discovery. |
| Birthday | Month and day and optional year, with a date picker and explicit yearless option. | `born_on`, upcoming moments and configured birthday reminders. |
| Anniversary and other date | Month and day and optional year, with event type and label. | `anniversary_on` and configured Graph moments. |
| Web and social links | Validated URL, category and readable label. Network handle remains its own scoped identifier. | Display and user-initiated icon selection for website links. |
| Note and custom detail | Multiline note, or a user-named custom field. Custom values stay local and private. | Details. Add other consumers only by explicit field policy. |
| Relationship | Separate paired person references and concise relation label. | Existing profile-local Graph connection operations. |

Keep the current per-identity local IDs and phone/Graph snapshots readable during migration. Lift
known old string values only when they parse without guessing, for example a valid yearless date.
Keep an invalid or incomplete value visible as legacy data until the user edits it. Upgrade and
backup handling must preserve local values, their provenance and existing user choices.

## Profile UI and exact writes

1. Show the display name and image at the top, with their existing chooser or rename controls.
   Group fields as identity, ways to reach them, addresses, work, dates, links, and notes. Each
   visible row uses that group's control, not a general-purpose kind selector.
2. **Add detail** offers a field type first and opens its specific control. The destination shows
   the exact writable provider account and card, or mux. Remember the selected destination while
   the editor is open. One eligible linked phone card can be the initial choice for supported
   fields. Several eligible cards require an explicit choice. A local-only field goes to mux.
3. A source badge opens the original record and its actions. A read-only source opens evidence
   and can be copied. Edit and remove are available only for operations the exact source allows.
   A typed edit or copy carries the chosen profile, identity, account, record and expected revision
   through confirmation. Losing access or changing the card while it is open produces a refresh
   prompt. It never sends the write to a different card or stores a local value silently.
4. Confirm that the read-back matches the authorized write. Recompute the scoped field view after
   confirmation. Preserve the provider's wording and unsupported components. If the result is
   uncertain, refresh before retry, using the same operation identity to prevent duplicate writes.
   Start with Android Contacts and mux. Add any remote adapter only on reviewed evidence of the
   exact supported operation, field, account, and read-back.

For example, Alice has a birthday from Telegram and one stored on her phone card. The profile
keeps both dates with their badges. She can copy the Telegram date to her local details, change the
month there, or pick which birthday Graph should use. None of these actions changes her Telegram
profile. If the phone card already has a different date, the editor shows it before overwriting it.

## Match, send and Graph boundaries

- **Display.** Equivalent values can share a row. Comparison uses field-specific rules and keeps
  every original source and label. Conflicting scalar values display with evidence and the chosen
  value where applicable. Several addresses or jobs may be valid at once. A field conflict does
  not imply duplicate people.
- **Identity merge.** A source must meet the existing key or similarity policy before it can
  propose a link. A manually typed value is initially a private record. A separately reviewed
  identity action may promote an eligible contact key. Never promote a nickname, private website,
  custom label, inferred field, or local photo to source evidence.
- **Send and invite.** Show an eligible address only with an exact sending account and destination
  validated for the active profile. Offer a dedicated, explicit action before using a manual
  phone/email as a recipient. User consent to store or copy a field is not consent to send.
  Preserve exact literals even where an alias comparison collapses two display rows. No fallback
  to a similarly named contact or another account.
- **Deduplication.** Keep provider event IDs, occurrence keys, reply/session IDs, and original
  item evidence separate. A corrected contact field can improve the person label on a timeline.
  It cannot rewrite an event or make separate conversations or event instances equal.
- **Graph.** Project eligible, confirmed structured records into the existing Graph
  observations and claims. Preserve disagreement and link a user choice explicitly as curated
  evidence. Use existing `born_on`, `anniversary_on`, `works_at` and place predicates with their
  source/sensitivity checks. Suppress place lookup, edges, moments and reminders while the
  corresponding source or Graph is off. The local contact record remains on the profile. When
  projection is enabled again, rebuild from current visible evidence without duplicating claims or
  previously emitted reminders. Removing a source retracts its claims; it does not remove
  separately authored local records. A split follows the recorded anchors and asks for review if
  a person-level choice becomes ambiguous.

## Delivery sequence

1. Add the registry, scoped capability query and existing-value compatibility. Run against copied
   data. Keep unchanged behavior for legacy profile reads and every current provider-write route.
2. Ship the typed Profile controls for local mux and exact writable Android cards. Display pending
   and read-only provider evidence without adding write actions for them.
3. Add the typed Graph projection for dates, work and eligible places. Use existing ingestion,
   predicate resolution and notifications. Add search or address eligibility only with its own
   policy and consent.
4. Review any additional provider one operation at a time. Require actual connector support, test
   the claimed provider/field combination and update the inventory before exposing the action.

## Verification and maintenance

- Check the registry and inventory in the same change. A proposed fixture snapshot will compare
  documented field IDs, source IDs and read/write operation pairs with the Core registry and
  flag undocumented additions. Descriptions and provider caveats stay hand-edited. Android and
  Graph use the registry's IDs rather than declaring new sets of field names independently.
- Cover same label on two phone cards, stale revisions, permissions removed mid-edit, duplicates,
  partial snapshots, conflicting labels and no read-back. Verify no write or replacement goes to
  an unselected provider.
- Cover real-shaped fixtures for yearless/leap dates, distinct number extensions, literal email
  aliases, structured/legacy postal values, paired organization and role, and invalid URLs.
  Verify parse/display round trips across source reads, edits and backups.
- Cover a contact merge then split, active profile switches, Graph off/on, and a source removed
  independently of local records. No hidden fields in active results, no repeated notifications,
  and no manual or inferred field becomes a send or merge key without justification.
