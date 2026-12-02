# Contact field inventory

A person is a view of linked identities. A contact field is a value supplied by an address book,
a provider, an import, or the user. The same person can have several values and several sources for
one value. Source badges show where the value came from. They do not imply write access.

This inventory describes the adapters in this checkout. It records what mux consumes, even when a
provider exposes more fields elsewhere. See [the typed editor plan](plan/contact-field-editing.md)
for proposed changes and [Contacts](contacts.md) for the shipped interaction.

## Storage and provenance

| Surface | Current data and provenance |
| --- | --- |
| Identity | Network and native ID hold the display name, avatar, handle and normalized phone/email keys. Account-scoped directory provenance records who supplied the identity and whether it came from a chat, directory, email, search, lookup, or card. |
| Android Contacts | A complete sync sends aggregate cards keyed by lookup key. Every card has display name, optional thumbnail, phone/email keys and up to 64 detail values. The address book's exact writable raw entries are resolved separately during a user-initiated edit. |
| Profile Details | `person.details` projects fields from visible linked identities. Android card details and identity phone/email keys retain distinct sources. A local detail is stored under `contact_detail:<uuid>` in an anchor's `most_pref` scope, so it stays with that identity across a split. |
| Graph | Address-book events, postal addresses and employment arrive through a separate payload in the same phone sync. Graph keeps their observations and claims on identity anchors and resolves facts for the current person. Provider, import and inferred facts have their own extractors. |
| User choices | A person rename, chosen photo, exact default send route, and manual connection already have separate local storage and visibility rules. They are not generic Details rows. |

A displayed Details value currently has a type, an optional string label, an original string value
and an optional normalized phone string. The profile collapses equal values of the same type and
keeps each source. Phone comparison prefers E.164 when available. Email comparison at this surface
uses the stored normalized address, not the looser alias comparison used for identity matching.
Website comparison lowercases the host, strips the fragment and inserts a missing root path.
Structured fields are flattened for Details even when another pipeline reads their components.
The Details response identifies a provider source by network and identity. It does not carry a
provider account, field-row ID or field revision for each observed value.
Editing from the same generic Label and Value controls is the result of this projection. Saving a
local detail updates this projection without changing identity keys, send routes, or Graph claims.
Local save validates length, known kinds and URL syntax for websites. It does not validate the
components of a locally entered postal address, phone, email or birthday.

Local detail edits publish `contact.details_changed`. The Details screen also reloads on
`people.changed` after regrouping. Android watches address-book changes and sends a complete
`contacts.device_sync` snapshot. The same sync can independently publish `graph.changed`.
Directory/import refresh and provider profile reads keep their own invalidation events
(`directory.changed`, `directory.import_changed`, `profile.about.changed`).

[Details API](deliverable/core/api/contact_details.go) · [Local storage](deliverable/core/store/contact_details.go) ·
[Identity summary](deliverable/core/people/persons.go) · [Directory provenance](directory.md#provenance) ·
[Graph observations and facts](graph.md#resolving-facts)

## Source capabilities

**Editable** below means a field write is implemented and exposed in mux. An address lookup,
a contact record returned by a connector, and editing one's own account profile are independent
capabilities.

| Source | Fields mux reads today | Writable from mux |
| --- | --- | --- |
| mux | Locally chosen display name and photo. Details accepts phone, email, address, company, job title, birthday, nickname, website, note and custom text. Graph also stores manually chosen relationships. | Local edits. Details can add, edit and remove on an exact visible anchor. The other local actions keep their own contracts. |
| Android Contacts, including Google contacts synced by Android | Display name and labeled name parts, including phonetic names; thumbnail; labeled phone/email; formatted postal value; birthdays and other labeled dates; company, title, department, job description, office location, website, nickname, note, contact relationships and IM handles. Graph separately receives postal components and birthday, anniversary and other dated events. | Add and edit phone, email, formatted-only postal value, birthday, company, title, website, nickname and note on an explicitly selected writable raw entry. Additional fields are display only. Structured postal edits and changing a shared company/title label belong in Android Contacts. |
| WhatsApp | Contact and push names, cached avatar when the connector supplies it, phone from a phone JID or a verified LID pairing. A LID alone is not a number. | Read-only. Use Android Contacts or mux for a private address-book alias or additional field. |
| Telegram | Contact/ghost name, handle, cached avatar and a phone when supplied. Exact-DM bio refresh and provider birthdays are separate read paths. | Read-only. |
| Signal | Ghost profile display name and cached avatar, known phone when supplied; exact phone lookup and cached About for eligible DMs. | Read-only. |
| Google Messages | Paired phone contact name and any supplied phone/email identifiers. Directory pass is suppressed when mux already has the Android contact source. | Read-only in the bridge. A writable source contact can be targeted through Android Contacts. |
| Messenger and Instagram | Ghost profile name, supplied avatar and handle. The contact row Meta already sends also supplies the username, which becomes the handle, a phone and email when Meta includes them, and work company and job title. Searches return connector results. Only phone/email identifiers actually received can become keys. | Read-only. |
| LinkedIn live | Ghost name, supplied avatar and handle, and typeahead directory search. Messaging participants also carry a headline, occupation and pronouns, which the patched connector exports with the ghost profile. The typeahead result exposes no headline. | Read-only. |
| LinkedIn connections export | Connection's name, profile link, supplied email, company, position and connection date. | Read-only snapshot. Replace or forget the import to update its evidence. |
| Facebook friends export | Friend's name and supplied friendship date. | Read-only snapshot. Replace or forget the import to update its evidence. |
| Instagram followers and following exports | Account-scoped handle, profile URL if supplied, relationship and its date. The export has no full contact card or provider avatar. | Read-only snapshot. |
| Slack | Workspace member name, username, email, phone, pronouns, timezone, title and source workspace when supplied on the existing member page. Live profile changes also update the timezone, title and pronouns between member pages. The phone is display-only. Profiles retain their exact workspace account. Custom status still comes from the exact-DM profile refresh with Slack's expiration. | Read-only. |
| Discord and LINE | Identities, names and avatars supplied through chat, and connector-supplied handles. The pinned LINE parser sees a status message on its internal contact object. Its exported user profile and directory responses omit the status. | Read-only. |
| X | Identities, names, avatars and handles supplied through chat, X handle lookup, and the bio, location and verified mark on the user objects X includes with inbox and polling responses. | Read-only. |
| Reddit and Matrix | Chat profile name, avatar and network handle when appropriate. Matrix IDs are handles. | Read-only. |
| IRC, XMPP, and Bonjour | Network-scoped handle and display name. The pinned XMPP vCard reader exposes full name or nickname as a display-name fallback, plus a photo. It does not expose separate vCard fields. Bonjour uses the nearby instance name. | Read-only. |
| Google Chat | The existing exact-account profile refresh supplies name, email, and avatar. Name and email are also recorded as typed evidence for that account. The bridge cannot supply job title, organization or phone from this refresh. A separately known email can start an exact route on a compatible account. | Read-only. |
| Gmail, Outlook, IMAP and POP3 | Sender and recipient names and email addresses from stored mail; correspondents from sent mail. Signatures are a separately sourced suggestion. | Read-only contact evidence. A mail send or reply is not a contact store write. |
| GitHub | Profile name, login, usable public email, avatar excluding identicons, company, location, blog URL, bio, social links, pronouns, user status with its expiry, and creation date when returned. Several of these are profile/Graph inputs outside Details. | Read-only for contact fields. |
| Steam | Account-scoped confirmed friend roster, friend request state, Steam identity, persona name and supplied avatar. The Android Steam persona callback has no postal address, phone, email, or contact card. Presence is session state. | Read-only. Respond to requests in Steam. |
| Connect codes and manually added recipient addresses | Saved code identity and selected phone/email when present. An exact recipient address saved from a composer has its own local route semantics. | The existing Connect and recipient actions are local. Details does not edit a provider profile through them. |
| Phone call history and SMS handles | Number or exact sender handle, with a cached caller name when available. | Read-only identity evidence. |
| Phone Calendar and subscribed events | Organizer/attendee names and email when the event supplies them. Meeting records and events have their own editors. | Read-only contact evidence. Editing an event does not rewrite a contact. |
| Google Photos Takeout | Named people and their face pictures. Dates and places are photo observations. | Read-only import evidence. Local details can be added to a visible photo-only profile. |
| Bitchat, LocalSend, KDE Connect and Quick Share | Nearby peer nickname or transfer/device name on their own surfaces. No general person contact card is supplied here. | Contact Details does not write to these networks. Existing own-device setting controls stay separate. |
| macOS Contacts and iMessage | Core has a `maccontacts` snapshot route and recognizes an iMessage phone/email handle. Current checkout has no shipping macOS UI or Contacts adapter. | No macOS contact editor is implemented. |

Provider scope matters even on the same network. A linked identity may expose a field to one account
without exposing it to another. A blank directory response establishes neither a new value nor an
ability to remove an existing one. Transient search and proximity observations are also distinct
from saved contact records.

Slack member pages write their typed fields in the same transaction as the exact identities and
directory provenance, in the account's `slack.profile` collection and `directory` scope. A partial
page leaves omitted values intact. A completed roster pass and **Remove synced contacts** remove
directory-supplied profile evidence for the affected account. The Google Chat refresh writes its
observed name and email to the known account and identity in `googlechat.profile`, `refresh` scope.
Typed observations preserve their source and support display without creating matching keys.

[Bridge directory adapter](deliverable/core/api/directorytargets.go) ·
[Connector profile input](deliverable/core/localmx/intent.go) ·
[Identifier rules](deliverable/core/people/keys.go) ·
[Android field adapter](deliverable/app/android/src/main/kotlin/io/most/app/PhoneContactFields.kt) ·
[Android write adapter](deliverable/app/android/src/main/kotlin/io/most/app/PhoneContactWrites.kt) ·
[Profile About](deliverable/core/api/profile_about.go) ·
[GitHub profile reader](deliverable/core/sources/github/profile.go) ·
[File import](deliverable/core/sources/fileimport/fileimport.go)

## Field consumers

| Field | Current profile and downstream uses |
| --- | --- |
| Display name and nickname | Identity display names and explicit local renames feed the canonical person label, search and eligible name suggestions. A nickname saved as a detail is display-only. |
| Avatar | Contact and provider photos can supply a displayed avatar. The similarity index uses eligible verified saved blobs from chat/mail networks to suggest a merge across networks. It ignores unsuitable images. An explicit person photo choice or a generic fallback is not a new identity photo. |
| Phone | Provider and card keys support exact person matches, directory lookup, address search and eligible direct send routes. Raw unreadable numbers stay visible without becoming keys. A validated postal country can help normalize an Android card number. Graph can infer a place from a phone region without treating it as someone's home. |
| Email | Provider/card/correspondent keys support identity linking, lookup, search, compatible mail or Google Chat routes, and exact calendar attendee expansion. Equality for a stored field, alias matching for grouping, and the literal address used to send are separate. |
| Network handle and profile URL | Identify a provider account, open its profile, make an existing route selectable, or support network lookup where declared. A profile URL or handle cannot be used as a replacement phone or email address. |
| Postal address and place | Android keeps a flattened value in Details and separate components for Graph. Card address claims and other sources feed place facts, Maps and proximity under Graph and geocoding settings. |
| Company and title | Android Organization rows and supported provider/import evidence contribute Work on Profile. Android card claims and other active employer claims can contribute shared-employer connections. Free-text titles do not establish an organization. |
| Birthday | Android card events and eligible Telegram provider birthdays yield `born_on`. Text inference may supply a separate claim. Graph uses active facts for birthday moments and reminders. Yearless dates are supported by the source adapter. |
| Anniversary and other dated events | Android card events yield `anniversary_on` with the original event type and label. They support Graph moments. The Details editor does not currently list or edit them. |
| Website | Displays the stored URL. A Details website can be chosen explicitly as the source of a person icon through a bounded public HTTPS icon lookup. A website is not a verified identity link. |
| Note, About and custom detail | Local notes/custom fields are private Details text. Provider bios/status use their separate exact-account reads. Generic values do not infer identities or destinations. |
| Live profile fields | Headline, occupation, pronouns, bio, location, timezone, title, company and a verified mark that a chat connector exports with a ghost profile are typed evidence for each account that has that identity as a source. Details shows them. They are never keys and never support a merge or a merge suggestion by themselves. A connector that omits a field leaves the earlier value. |
| Connection date or relationship | Imports contribute connection dates in About. Manual relationships use separate person anchors and profile-local Graph edits, with no provider write. |
| Calendar and message evidence | Attendees and item metadata may match existing people and support timeline grouping or Graph evidence. Calendar event deduplication uses event/conversation evidence independently of editable contact values. |

[Contact matching](people.md#merge-rules) · [Cached avatar index](deliverable/core/people/avatar_index.go) ·
[Search](deliverable/core/api/hubsearch.go) · [Direct addresses](deliverable/core/api/newchat_address.go) ·
[Calendar audience](deliverable/core/api/calendar_audience.go) · [Calendar deduplication](dedup.md) ·
[Graph card claims](deliverable/core/graph/cards.go) · [Website icon action](deliverable/core/api/contact_website_icon.go)

## Keeping it current

Update this inventory when a provider adapter, field type, permission, normalizer, or downstream
consumer changes. Cite the implementation and distinguish new data from newly supported writes.
The [network checklist](networks.md#adding-a-network) covers general connector capabilities. A
contact-field change also needs coverage for exact source and account, missing or stale evidence,
read-only entries and multi-value conflicts. Keep provider-specific edge cases in the adapter's
tests and shared semantics in the contact projection tests.
