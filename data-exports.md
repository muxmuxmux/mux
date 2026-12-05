# Account data exports

**Settings → Accounts** shows exports beneath the exact LinkedIn, Messenger or Instagram
account. The import opens the provider in Mux on first use. After the correct provider account
is confirmed, **Check status** reconciles the provider's visible exports with the account's
import history. The normal importer stays in one provider WebView with its export list in Mux’s bottom guidance. A pending archive waits and a
recent successful import remains visible after its link expires. Only timestamps and date
ranges shown by the provider appear as provider dates. Import times and totals come from the
last verified local import. **Continue import**, **Check status**, and **Retry** can check or
resume an existing archive. They leave archive creation to a separate **Request new export**
action and its confirmation, or to **Create export** when no export is ready. Only the periodic job can submit a previously enabled and due
monthly request. A first-use or reopened browser that loses a ready page asks to check the
provider again without switching to the request workflow.
Sign-in and download problems stay with the account. The status distinguishes a missing
download handoff from a rejected destination. Re-verifying a browser session clears the
previous recoverable issue while preserving a pending request or completed import.
Diagnostics record browser and download milestones without page text, account identifiers,
links, or authentication data. A main-frame rejection for an HTTPS origin can include a fixed
Accounts Center, Meta host family, IP address, or unknown category. The category records no hostname
and leaves destination checks unchanged. **Open in-app browser** shows the provider
page again from import activity. If **Check status** cannot find a verified browser session, Mux
opens that provider page so the user can sign in. If launching fails, the import activity shows
an error and a retry action. The activity remains open when the user returns from the browser.
Earlier standalone imports and recovery controls remain available separately from the normal flow.

An authenticated export-ready email can offer **Open import** in the email header. Mux
checks the receiving mailbox, recognizes supported ready notices and distinguishes Facebook
from Instagram before offering the shortcut. An authenticated ready notice from Meta's account
service with a generic subject can identify the provider in an explicit ready statement in the
body. Conflicting statements suppress the shortcut. Mux lists only matching provider accounts
in the active profile and lets the user choose which account requested the export. When exactly
one account matches, Mux opens its import page directly without asking. The selected
account opens its existing import page. The email's links remain in the original message.
**Check status** verifies availability directly with the provider.

## Mux archives

**Settings → Accounts → Mux** is the same entry on Android and Mac. It contains two sections,
**Import** and **Export**. Each offers one one-off action and a schedule control beneath it.
**Import** opens a file picker and a single review flow. **Export** asks for the destination
before preparing the archive. On Android, choose a folder for a newly named archive. On Mac,
choose a file name and folder. Mux verifies the private draft before creating the output, then
reopens and verifies the saved file. Cancelling the picker creates no archive.
**Scheduled import** and **Scheduled export** configure their jobs. Their settings use one shared
archive folder on that device. Choose or change that folder from schedule settings.

### Import

Mux stages the file privately and verifies the exact bytes. Supply the export's encryption key
when requested. Review the destination profile, supported categories and counts, and records that
will stay in the file. Everything uses Global as the destination. Choose **Contacts**, **Message
history**, and **Graph & Map** where present. Account descriptors are always included when present.
Confirm only after review. Changing the file, selection, or destination requires a fresh verified
review. Apply verifies the same file and target and commits the selected changes atomically.
An unreadable, empty, incomplete, locked, or unsupported file leaves the library untouched.

Imported data appears in ordinary Contacts, Inbox and chat history, Graph, and Map where supported.
It stays scoped to the chosen profile. Everything can see those profiles' records. History
preserves available source identity, direction, times, supported attachments, chat members, and
email participants including Bcc only on sent mail. Imported-only conversations are read-only.
Missing contacts can be resolved by a later compatible import. An import never establishes a
sending route. Graph and Map use recorded, supported evidence and locations. Existing live data
and relationships take precedence where the source can be matched exactly. Unmatched records keep
their archive provenance. Existing live accounts, preferences, and messages are preserved.
Reapplying the same source adds only records that were missing or omitted from earlier selections.

With **Contacts** selected, new archives carry the source's explicit contact merges and splits
alongside its resolved contact groups. Preview counts those decisions separately. Decisions use
the exact network identities and are retained with their source in the destination profile. A
newer authenticated export from the same source can update an earlier archive-only grouping when
it contains the original identities and a later decision. Existing live contacts and another
profile's records keep their own grouping. An archive from an older Mux version can restore its
saved contact groups, but cannot recover the manual decisions that produced them.

### Export and keys

New one-off and scheduled exports write encrypted **.mux** archives with the same generated
export key until the user rotates it. **Export key** opens a protected dialog with **Copy**,
**Rotate**, and **Close**. Save the old key before confirming rotation. The dialog shows the new
key after rotation, and existing archives still need the key that encrypted them. On Android,
the protected import flow can use the previous backup recovery code if it is still on this device.
Keys are stored in protected device storage and omitted from diagnostics and archives.

Portable archives stream as TAR inside the authenticated age envelope. There is no fixed aggregate
gigabyte cutoff. An individual entry must fit USTAR's 8 GiB minus one byte size field. The declared
entry list, manifest, and allowed paths remain bounded, and Mux rejects undeclared bytes,
malformed entries, and failed authentication or hashes. Existing archives remain readable.
Large exports require space for the private draft and temporary projection or verification data.
Mux checks space where available and reports a workspace or destination write failure separately
from a format limit. A destination can impose its own file size limit.

Every new archive includes descriptors for all configured accounts in addition to supported
portable data. A descriptor supplies account setup context and may offer the provider's normal
manual sign-in. It carries no passwords, tokens, cookies, auth material, provider browser sessions,
device identities, or runnable jobs. Neither exporting nor importing signs in, pairs, or disconnects
an account. An existing live account is preserved. There is no separate sign-in export or import.

### Schedules and compatibility

The import and export schedules can be enabled independently. Enabling scheduled import records
the destination profile, selected categories, and permission to import verified archives from the
chosen folder. Supply the import key in schedule settings. The scheduler skips self-origin files,
validates each exact archive and target before applying, and leaves unverifiable files untouched.
Scheduled transfer uses one operation at a time. If both jobs are due, import runs before export.

**Scheduled export** lists detected files with their status, including empty or unreadable files,
and shows how many verified owned exports to keep. **Export now** runs the scheduled export
immediately in the shared folder. Mux first verifies a private staged artifact, then publishes it through the document
provider. It uses a temporary provider object and finalizes it when supported. Mux reopens the output
and streams a SHA-256 and byte count of the saved file. Both must match the authenticated private
draft receipt before Mux reports success
or pruning older owned exports. A failed attempt cleans up only objects proven to belong to that
attempt. Unrelated files and prior valid backups survive an unverified write. Legacy suffixes are
recognized by verified content and ownership, and suffix alone never authorizes deletion.

Legacy encrypted and plaintext archives stay eligible for manual review, including existing
**.age**, **.most**, and **.mux** files. Legacy data that has no supported canonical representation
stays in the archive. Legacy Android fresh-setup recovery remains available during setup.
Previous folder grants, settings, keys and files are preserved during migration. Conflicting
legacy folder choices require explicit selection before scheduled writes. Legacy separate settings
exchange folders remain separate from the shared archive folder.

Google Photos Takeout remains under its own account.

## File imports

**LinkedIn Import** reads the provider's ZIP or an extracted `Connections.csv`. Connections belong
to the selected LinkedIn account, with the export recorded as their source. The import keeps the name,
profile URL and connection date. Older archives can include a shared email, company and position.
LinkedIn says it will omit those three fields starting December 20, 2026.
[Download your data](https://www.linkedin.com/help/linkedin/answer/a1339364)

The ZIP can also contain `messages.csv` and `Invitations.csv`. **View archive** in LinkedIn Import
shows a read-only history of exported messages and invitations, with their date, participants and text.
A live LinkedIn chat with an exact account conversation ID match also offers **Archived messages**
in its menu. The archive view keeps historic messages read-only and can open the imported history
without changing the live conversation or its unread state.
Importing an archive updates the sections it contains. A section missing from a later ZIP stays
available. Mux reads `Connections.csv`, `messages.csv` and `Invitations.csv` independently. A
malformed row or a row with an unrecognized date is skipped and counted, and never discards the
rest of its file. A section that can't be read, for example because its header changed, keeps its
earlier import while the other sections still import. The import row shows how many rows were
skipped and names any section it couldn't read. **Forget** removes the connection snapshot and
archive history for that account.

Mux associates an archived profile with a live LinkedIn identity when the exact account conversation ID
and a uniquely matching message time establish who the two participants were. A qualifying
match uses only a one-to-one conversation and consistent participant profile URLs and directions.
Unresolved or conflicting matches stay separate. Mux makes no new requests to LinkedIn for matching,
and compares no names.

A live LinkedIn identity also joins an imported connection when its public profile slug, the
`<slug>` of `linkedin.com/in/<slug>`, equals the slug of the connection's profile URL. LinkedIn's
search results can omit the slug, and LinkedIn often returns several members with the same
name, so a name never decides which one is the user's connection. When the user explicitly opens
a LinkedIn result, or opens a person or chat holding a LinkedIn member whom LinkedIn reports as a
first-degree connection or whom the user looked up, mux reads that member's slug with one request
to LinkedIn's profile endpoint, so the connection the user expects is recognized and namesakes
stay separate. That request runs only for the explicit open, never during search, backfill or
sync. It counts against the
account's lookup budget and follows its backoff.

So that these links happen without a manual merge, mux also reads slugs in the background, for
the only live LinkedIn records that could be the user's connections: those in an open merge
suggestion with a person holding that account's imported connection, and members LinkedIn
reports as first-degree. One request reads up to 10 members. Each account runs at most 4 such
batches per local day, at least 30 minutes apart, so at most 40 members a day. A batch runs only
while the account is logged in, connected for at least 15 minutes, past its initial sync and not
in use for sending. Each batch also counts as one lookup against the account's budget and follows
its backoff; a spent budget, cap or gap defers the batch to a later wake. When a slug equals the
connection's profile URL slug, the records join and the suggestion disappears; a different slug
leaves the suggestion, so a namesake is never merged. Its answer is remembered per member and account,
so the same member is never requested again. A slug a chat participant already carries needs no
request, and a slug that is only the member ID does not count. Both slugs are compared
percent-decoded and without regard to case, a trailing slash or a regional host. Both must belong to
the same LinkedIn account: the live identity to that account, the connection to that account's
import. The link needs exactly one live identity and exactly one imported connection with the
slug in that account; a slug shared by more stays unlinked. Like every key, it never re-links a
pair the user split apart.

When the user opens the profile of an imported connection with no matching live identity, mux
can run one messaging typeahead request for the archived name on the importing account, if that
account is available in the active profile. The name only finds candidates. Mux checks their public
slugs and, if necessary, makes one batched read for candidates missing slugs. It considers at most
10 distinct candidates and attaches a live result only when the imported slug verifies exactly one
member. Unresolved, conflicting or ambiguous results leave the archive contact available. A profile
shows whether LinkedIn details are available, being checked, or unavailable. The check shares the
account's search and lookup budgets and backoff. Repeated opens share an in-flight check and cache
unsuccessful outcomes for five minutes. Only the visible profile triggers this check. If typeahead
supplies a photo for the verified member, mux uses the existing live-result avatar cache and
refresh cooldown to save it. The archive and other available photos remain usable if the result
has no photo or its download fails.

**Messenger Import** reads Facebook's JSON export ZIP or the extracted friends JSON. It accepts the
friends list as `friends.json`, `your_friends.json` or numbered `your_friends_N.json` files, wrapped
or as a bare list. It keeps the names and friendship dates. Friends that share a name are kept apart. A current friend can link to
Messenger through a unique exact full name on both sides, as described in
[people.md](people.md#merge-rules).

**Instagram Import** reads the JSON export ZIP for the selected Instagram profile. It reads the
Followers and following lists, including numbered follower files and files with one unwrapped relationship, and records the username, profile
link and date for each direction. An account in both lists appears once. Mux links an imported
entry to an Instagram identity only when its username uniquely matches a locally known Instagram
handle. The import adds directory entries and relationship dates to profiles and makes no network
requests.

A Facebook or Instagram archive requested in HTML format has no data Mux can read. The import
recognizes it and asks the user to request a JSON export. An archive without the friends or
relationship list says which list to include in a new request.

Provider evidence records the selected account's Facebook friends and Instagram relationships.
A monthly import updates the evidence it contains, including the direction and date supplied by
Instagram. Omitted people, the other direction of an Instagram relationship and fields absent from
a monthly entry keep their previous evidence. A complete imported snapshot replaces its older
evidence. Forget removes the import's evidence alongside the imported directory, leaving live
messages and contacts from other sources in place.

The import belongs to the selected provider account. The file picker opens the archive through a
document descriptor and reads only the entries used for the import. It never extracts an archive
onto the device. An import is applied only after parsing succeeds. A newer file replaces that
account's imported directory data. **Forget** removes that import's data and leaves the chat
account and its conversations in place. Removing the account from the device also removes its
import. Imports created before account scoping remain accessible as **Earlier Import** entries
until the user chooses to forget them.

A removed-friend entry has no stable profile identifier. A removed name alone cannot link to a
contact or appear in the directory. Showing its history requires a verified way to identify
the person.

### Matching after an import

Every import ends with the same matching step: LinkedIn, Messenger (Facebook), Instagram, Google
Takeout and any import added later. It tries to match each imported record with the live records
of the same account's network and with the user's other contacts, using the identifier table in
[people.md](people.md#identifier-matching). After the records are stored, and before the import
reports done:

1. **Join on strong identifiers.** A record joins a live record or contact automatically when
   they share a phone or email key, or the same network key (a LinkedIn profile slug, an Instagram
   username, a profile ID) that both sides got from the provider and that only one record on each
   side carries.
2. **Read missing live identifiers where the network has a cheap lookup.** For LinkedIn, the live
   records that could be the import's connections (first-degree members, members with a
   connection's exact full name in that account, and members in an open suggestion with one) get
   their public profile slug read in batches of 10. An import reads at most 5 batches, under the
   account's lookup budget and backoff; any rest is left to the background reads. A network
   without such a lookup skips this step.
3. **Suggest on weaker evidence.** An exact full name, a typed profile link, a picture match or a
   one-word name follow the usual suggestion rules ([people.md](people.md#suggestions)), so the
   user reviews them.

The import's result shows how many records **joined** a contact, how many became **suggestions**,
and how many are **unmatched**, and keeps those counts with the import's status. A later import of
the same account repeats the step for its records.

## Guided exports

Google Photos Takeout signs in through its in-app browser, confirms the account, and requests the
export after it verifies each selection. Its export schedule and download flow are described in
[Google Photos](google-photos.md#setup).

On Android, LinkedIn, Facebook and Instagram use the same in-WebView importer. The
provider page stays visible above compact bottom guidance. If no usable session
is present, the guidance explicitly asks the user to log in on the provider page. After login,
Mux verifies the exact linked account, using the existing provider identity verification; a
name, display label or Instagram EIMU is insufficient. Once verified, the same authenticated
WebView automatically opens the provider’s official export settings or activity and scans
existing exports without creating one.

On the verified export list, the guide contains dated per-export rows. It distinguishes **No exports** from
**Processing**, **Ready**, **Unavailable**, and an unrecognized or ambiguous provider page.
Only provider-observed dates are presented as provider dates. Each row shows provider availability
and adds **Partial** with file progress or **Imported** when an exact receipt is known.
Ready exports offer **Import**, **Continue** for a
matching partial import where it can safely resume, or **Re-import** when already imported.
Each action revalidates the exact linked account, current export and semantic control before
using the existing bounded import machinery. A deliberate **Re-import** authorizes one attempt
for that exact current row and browser session; it is not reusable by another row, a changed
account, navigation or archive. Re-import keeps earlier receipts and imported data, and applies
receipt and content deduplication rather than duplicating data or inferring identity from a date.
Provider Download controls remain usable and belong to the same verified export. A metadata-only
scan may retain an already-proven row/receipt binding only while the account, document generation
and complete observed document signature remain unchanged. Navigation, a new request, changed
account/session, processing or changed document evidence invalidates that binding; a date alone
cannot restore it. If a completed export’s provider file dialog still covers the export list,
the guide asks the user to close the file dialog on the provider page. Mux automatically
checks the list after the dialog closes and restores the exact bound receipt when verified.
An unscoped file Download control cannot authorize another export.

In Meta's Accounts Center, an empty selected **Current activity** tab beside a unique **Create
export** control is a verified empty list, as is a list whose only rows for the linked profile
are expired or unavailable. Expired rows are recognized whatever format they were requested in.
Once the same listing has been observed twice, the guide shows **No export ready** with a single
**Create export** action instead of rows or a verification failure. LinkedIn's guide does the same
when its page offers a new archive request and nothing is ready, with the action named **Request
export**. When the list cannot be classified but the page shows the provider's own unique, enabled
**Create export** (Meta) or **Request archive** / **Request new archive** (LinkedIn) control and no
Download control, the guide offers the same single action rather than only a verification failure.
That fallback is never used after an account change, a password or security prompt, or
duplicated controls. **The export list couldn't be verified** appears only when no such control is
available. Export-list diagnostics record the classification, a fixed issue code and the page's
structure: root heading, activity tab and request, download and empty-state counts and selection
states, never page text. Selecting it starts the
request workflow below without a further confirmation. Mux drives the provider's form for the
linked profile with **Export to device**, **JSON**, **All time** and Meta's default **All
available information**, which includes the **Followers and following** lists the importer reads.
When the provider shows the new request in its list, Mux saves the receipt itself and the guide
shows that the provider is preparing the export and that Mux will check back. While any export is
processing and none is ready, the guide shows that same message in place of the rows. The saved
receipt is accepted like **Save confirmed request**: the background export check looks at the
provider list again later and imports the export when it is ready. For Facebook and Instagram it
also schedules the monthly follow-up requests described below. LinkedIn offers no recurring export
and Mux does not re-request it in the background, so its accepted request is watched until the
archive is imported.

The guide includes one **Request new export** list item when the provider exposes a
verified request control. Only deliberately selecting it and
confirming the request, or selecting **Create export** when no export is ready, starts the
provider’s request workflow. After a failed LinkedIn
download, **Back to exports** restores access to a separate replacement request if the provider
still offers it. Login, routing, checking, scanning, continuing, retrying and parser recovery
never submit a new export. A provider that does not expose a verified request control stays
open for manual review; Mux does not guess or silently reuse import or re-import authorization
to request. During account verification, sign-in, a password or security prompt, or an active
download, a single instruction or progress line takes the place of the list. Ready rows show
an action only when it can run. Processing and unavailable exports remain visible without an
import action. A terminal import failure shows one explanation and one **Back to exports**
action. That explanation is specific to the failure, never a bare "failed". When importing the
same verified archive again can succeed, such as after a stalled or interrupted download, a
response that wasn't a ZIP, or a failed save, the action is **Retry** instead. Retry verifies the
account and the same ready archive again and never requests a new export. An HTML-format export,
an archive without the imported lists, a changed archive format or an account mismatch keeps
**Back to exports**. During page loading, sign-in, and return from provider confirmation, the guide shows
only instruction or progress. A listing that has not yet settled shows checking guidance.
It leaves verified receipts and imported data intact, discards the stale browser pickup,
and opens the official list again in Mux using the existing provider sign-in.

Provider adapters recognize anchored semantic controls and corroborated structured state,
including known alternate layouts, SPA changes and password returns. They preserve exact
account/export binding and reject ambiguous, changed, unsupported-version and unrecognized
states. **⋯ → Import history** shows saved receipts separately from current provider
rows. An earlier provider-only ready observation is not displayed as a local import.
A parser failure never becomes an empty export list. The compact bottom guide reserves the same
minimum height for short instructions and progress, and longer content scrolls within its height cap.
While the Android IME is
visibly expanded, the entire bottom export pane, including its guidance, list and actions,
is hidden so the authenticated WebView uses the available space. Actual IME visibility, not
field focus alone, controls this. On IME dismissal the same guide returns immediately with
its prior scroll/list selection, progress and blocker state. Hiding/restoring the
pane never recreates or reloads the authenticated WebView. The ⋯ menu retains the setup
guide and optional regular-browser handoff; normal actions and recovery stay in Mux. The top-left
back arrow closes the browser. A completed, failed or stopped import adds **Close** to the guide.
The screen layout is described in [views.md](views.md#provider-export-browser).

When it recognizes the export form, **Automate export** starts the verified sequence after the user
confirms the intended account. During automation, the toolbar shows the current step and **Stop**
cancels further actions. In Accounts Center, mux can open the profile chooser, choose a matching
profile and **Export to device**, then set and save **JSON** and **All time** on their form steps. Whenever Accounts Center asks
the user to choose a profile, including after the user opened the form themselves, Mux selects the
one profile that exactly matches the linked account. On Facebook's **Select a profile to export
your information** dialog, mux matches the name and the **Facebook** subtitle within the same visible
row, then rechecks the row before selecting. A same-name **AI, devices and more** or **WhatsApp**
row is a different choice. If none or several Facebook rows match, the user chooses.
Selecting a profile never submits an export.
Mux can start the export once the Meta review shows the expected profile, device destination,
settings and the supported category. The user can explicitly choose **Include all available
information** when starting automation to keep Meta's broader selection. When the expected
review or a unique control cannot be verified, the browser shows the manual next step.
A verified requested export offers **Accept and close**. The import row shows that it is waiting for
the export after the user accepts it. When the user accepts a verified Facebook or Instagram
export in Android setup, mux also schedules monthly follow-up requests for the same provider
profile and category selection. Each follow-up uses a Custom start and end date based on the
last confirmed request. Mux checks both fields again after saving and verifies the exact range,
profile, format and category selection on the final review before submitting. It records the
attempt before submission and advances the date only after it verifies the provider's receipt.
If the session expires or the account changes, setup asks the user to sign in again. If the
provider cannot verify the range or receipt, the import row and sheet show that the export needs attention.
A selected category has to match the saved scope. If Meta opens a broader scope by default,
a narrower recurring setup needs review. A ready archive stays visible while Facebook asks for
password confirmation. **Continue in Facebook** reopens that export in the provider browser,
where the user can finish the check. The completed import is recorded after verification.
The provider page scrolls above a compact bottom guide. The guide shows the export list
or the current instruction, progress or failure. When
the keyboard visibly opens, the entire bottom bar and export pane hide; the provider page can
scroll in the available space. The pane returns with its prior state when the IME closes.
After **Import**, **Continue** or **Re-import** on an exact ready export, Mux selects the
ready archive and its verified files in order. A verified provider **Download** control can still
start the same import when used directly. If the provider does not hand off a selected file,
the guide reports the missing file handoff and offers recovery inside Mux. An uncertain
selection is never clicked a second time by the same attempt. Mux verifies
the authenticated account and the selected archive before reading the ZIP. A provider password
prompt stays visible for the user. When the same verified account and archive return, the bottom
bar clears the password guidance and continues the same verified import. The bar shows progress until the
provider page appears. If loading fails or the page stays blank, the guide offers **Back to exports**.
The user can also open the provider page in their
regular browser at any point, including on platforms without the in-app setup.

A Meta ready archive can open a **Download your files** page containing numbered files.
That page belongs to the original ready archive only when it is reached from its verified
card in the same browser session and the authenticated provider profile still matches.
Mux verifies a complete, unambiguous numbered file list before automating a file selection.
Manual **Download** on a verified file row also imports that exact file. Password confirmation
stays on the provider page; a return must match the original archive and file collection.
A changed account, ambiguous file list or unrelated ready archive cannot reuse this authorization.

A foreground Instagram or Facebook file selection can hand its verified WebView navigation to the
Android download transport. Facebook also uses it when its download leaves Facebook's front hosts
for its bigzipfiles host or a Meta file CDN. Mux keeps the linked profile, ready archive and file bound throughout the
import. The transport reuses the URL, WebView user agent, and available navigation headers.
Where Android does not expose them, Mux uses browser navigation defaults and an origin-only
referrer from the verified provider page. It reads destination-scoped cookies directly from
the WebView jar for each hop. Redirects stay on approved hosts for the same provider: Instagram
and its CDNs, or facebook.com hosts, `fbcdn.net` and `fbsbx.com`. The archive is validated as a
ZIP before Core imports the local file; Core never fetches a Facebook delivery itself. Diagnostics
record a fixed host class for the destination, never a hostname or path.
A login or checkpoint stops the download and asks the user to sign in again on the provider page.
Download hosts do not expand where the WebView can browse or sign in. A selected file stays bound
across the provider's redirect from its front-host download link to the file host. Only that
redirect, within a few seconds and before any further input, can take the selection. A file tap
while another file is still downloading says so instead of starting a second transfer.
The transfer requests the complete response once without a range header and streams a response
with a ZIP signature into an unlinked app-private temporary file, subject to available space.
Core verifies the ZIP and records the receipt for the exact verified file using that open
descriptor. HTML or invalid ZIP responses preserve earlier receipts. Mux logs approved request
header names, cookie count, final host category, status, declared media and body prefix
classes. URL values, request header values, cookies and response text stay out of logs.

Mux imports the supported data in each part through bounded authenticated ZIP reads when the
provider supports them. It never downloads a large archive solely to find out whether it can
be read. Unsupported range responses, unavailable files and expired links report a concrete
limitation and retain earlier imported data. An import has no fixed time limit while its transfer
progresses. It stops after 90 seconds without progress, or after 30 minutes overall, and reports
that the download stopped making progress. Import failure diagnostics record the stage, the
supported file name and a fixed error class, never row contents, URLs or names. Android
browser-destination, file-selection, transfer and import-stop diagnostics are also recorded in
Core's persistent log, keeping only fixed event names and enum-shaped field values. Per-part receipts belong to the original archive
collection and make repeated taps and interrupted imports safe to resume. The import shows
completed and remaining files and stays partial while any required file is missing, skipped,
unavailable or failed. Only verified successful processing of every part completes the collection.
A provider date, file count and file sizes alone do not identify an archive across browser sessions.
Without a stable provider archive ID, a fresh selection rechecks bounded contents rather than
inheriting another collection’s completed parts or labeling the row Imported. The original bound
collection survives same-session retries and password returns; earlier receipts remain visible.
An empty supported-data part can be recorded as checked without replacing earlier relationships.
Starting a new collection marks the account's earlier failed collections that have no verified
file as superseded. They stay in **Import history** with their failure evidence and **Not
imported** label, but no longer count as partial or keep the import waiting. A collection with any
verified file stays resumable.
Partial collections add data; they do not replace the account's existing directory. Neither a
file selection nor a failure creates a new provider export.

LinkedIn setup checks its **Download my data** page for the most recent archive. Mux shows the
request time and reuses an available archive while it is fresh. A partial archive may become
available ahead of the larger archive for the same request. A pending request or uncertain date
does not trigger another request. After the user confirms the account, mux can request a fresh
archive once when the latest verified request is older than the provider's download window.
The browser verifies the exact request control, its dated archive summary, and the account again
before applying the request. A changed or unrecognized page stays available for manual setup.
After the user accepts the deferred download, mux checks the verified LinkedIn session for the
selected account even after the setup page closes. The same setup can pick up a larger ready archive
after importing a first archive and retry transient download failures. It skips a request and category
set already imported for that account. The ready-only check can download an existing archive when
its dated summary and download control are verified. It cannot submit a request. Import first tries
to read the required ZIP entries directly. A complete private copy is possible only within the
download limit and available device space. The receipt is saved only after successful import.
The import shows whether the session, provider page, download, or archive needs attention.

LinkedIn's larger archive includes Connections. In Facebook Accounts Center choose the Facebook
profile, a device export in JSON, and Friends if offered. For Instagram choose the Instagram profile
and a JSON device export for All time with Followers and following. The user downloads the completed
archive. For an accepted Facebook or Instagram setup, **Choose full archive** imports a complete
snapshot and **Choose monthly archive** adds the date-limited export while keeping earlier people.
A watched Meta folder reports a new file and asks the user to choose its type before importing.
Opening the browser or choosing a form option does not set up folder watching or an export schedule.

On Android, each connected LinkedIn, Messenger or Instagram account can watch a dedicated folder chosen by
the user. After downloading the export, save it in that folder or move the completed file there.
Mux checks the folder on startup, on resume, and every 15 minutes while its service runs. A full
archive can replace the previous imported directory only after the provider parser succeeds.
For a Meta monthly archive, use **Choose monthly archive**. It adds entries to the account's
existing import and preserves people and relationships absent from the smaller date range. Mux
skips files already checked and copies older than the last successful import. A separate folder is
required for each account. **Import options** exposes the file picker, watched folder controls,
and **Forget**. **Check folder** shows whether a new export was found and retries a previously
unreadable export. **Stop watching** stops future folder imports. **Forget** stops the watcher as well.

The [export survey](plan/data-exports.md#2-what-each-provider-exports) records potential sources
and their verification gaps.


### Provider templates

A provider supplies the visible form checks, its signed-in account and ready-email evidence, the
HTTPS destinations for its archive and redirects, and the archive entries its parser needs.
Setup clicks only an unambiguous control on the expected signed-in page. The browser rechecks the
control immediately before acting, confirms the effect from the next page snapshot and submits
the export request at most once. Missing or changed evidence leaves the web form open for manual
completion.

A ready email can start a background download only when the receiving mail provider authenticates
the sender and the destination matches the account confirmed in the import browser. When the provider uses
a numbered account selector, the selector must also agree. A legacy
email with no authentication metadata can still be opened manually. Secrets and signed
download URLs are kept in the existing encrypted secret store. Background requests use the
provider's allowed HTTPS hosts, including when following redirects. A sign-in challenge waits
for the user to sign in again.

The ready email and provider archive ID correlate the work. Repeated lookups cannot duplicate the
same part. The durable per-part queue and archive checkpoints let interrupted imports resume
after restart. Limited retries cover transient request failures. Precision ZIP reading uses
validated central-directory ranges for the entries the parser selects. Providers that permit
streaming can fall back to it when a ZIP range response is unusable or the archive is a TGZ.
