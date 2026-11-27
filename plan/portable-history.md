# Broader portable history

The current manual format covers the Google Photos index, completed import records, linked
people, saved face crops and selected preferences. Scheduled copies use the same format.
Keep that format readable while developing a distinct history scope.

## Start with offline history

Project explicitly selected message and conversation fields from a SQLite read transaction.
Assign archive-local row keys and keep account ownership in separate records. Preserve typed
historical content and retained-media references. Exclude pending/failed sends, calendar and
broadcast dispatch records, connector SQLite tables, login metadata, sync cursors, secrets,
media permissions, account-specific tokens and arbitrary raw payloads. Validate each new
content decoder by network and message type before adding it. Restore into a private offline
archive so historical rows cannot accidentally start sync or enter a send queue.

Resolve an attachment only from a verified projected row. Content-addressed media can be
included once per SHA-256 digest when the file is present and its digest matches. A missing
remote or evicted attachment needs a truthful unavailable state. Quick Share arrival rows can
hold Android content URIs, which require a new user grant and are outside this inventory.
Gmail also has derived attachment paths in `blobs/files`. Derive these from verified saved MIME
parts or project them into the hash store. Avoid following paths or filenames supplied by data
rows. Keep separately retained deleted-message media when its retention policy and underlying
blob can be established.

## Fresh authorization and linking

The target must sign in through its normal connector flow. Before linking any archive rows,
compare a proven stable provider principal in the archive against a principal obtained from
that fresh authorization. Namespace the principal by the provider and, where applicable, the
verified tenant or server. Preserve reservations and local-only device identities as offline
archive owners until a connector can prove equivalence. Treat duplicate or mismatched principals
as unresolved. Link in one transaction using connector-specific immutable message keys.

Current candidates require different evidence:

- Core creates bridge account IDs from the network and an opaque connector login ID. Verify the
  identity and namespace semantics per connector before accepting it as proof on another phone.
- Gmail's current account ID uses a normalized email address. An address or display label alone
  does not prove the same account, especially for a managed mailbox. Keep Gmail history offline
  until the fresh authorization supplies a suitable stable principal and namespace.
- LocalSend's account ID uses this device's fingerprint. A new phone must have a new fingerprint.
  Preserve its backed-up conversations offline.
- Imported calendars and provider grants are device-specific. Back up eligible history or
  explicit user state, then let the user reconnect to the target device's calendar independently.

A synthetic test should cover unchanged, mismatched and ambiguous principals, account removal,
duplicate immutable message keys, old-to-current archive migration, unavailable attachments,
and confirmation interrupted before any relink. No fixture needs real accounts or credentials.

## First encrypted history document

The first history document is an offline export of projected summaries, retained-message
content and verified local message attachments. It has its own manifest scope and index
version, independent of the Photos database schema. Opening a history document validates and
stages it privately for an offline viewer. It cannot replace or open the active store.


Matrix is a candidate for a narrowly proven link. Its login response supplies a full Matrix
user ID and a resolved homeserver endpoint. A future history scope must capture the trusted
original namespace and require an exact match with a fresh authenticated response, including
the HTTPS endpoint, before proposing attachment. Existing history documents carry no such
proof. Keep them offline. Provider-specific immutable message keys and explicit confirmation
are still required before changing a live store.
