# Account data exports

**Settings → Import**, directly below **Accounts**, is the home for import setup, progress,
errors, schedules and **Forget**. **Accounts** connects provider accounts. After a supported
sign-in, the user can finish setup or open Import. The import remains optional. A sign-in
problem in Import shows there without marking an otherwise working chat account as needing
attention.

Import opens Google Photos Takeout setup and its archive picker. It lists each saved LinkedIn
or Messenger account's file import and any earlier standalone import. On Android it also opens
review and restore for mux data archives.

## File imports

**LinkedIn Import** reads the provider's ZIP or an extracted `Connections.csv`. It keeps the first
and last name, profile URL and connection date. Older archives can also include a shared email
address, company and position. LinkedIn says it will omit those three fields starting December 20,
2026. [Download your data](https://www.linkedin.com/help/linkedin/answer/a1339364)

**Messenger Import** reads Facebook's JSON export ZIP or the extracted friends JSON. It keeps the
names and friendship dates. Friends that share a name are kept apart. A current friend can link to
Messenger through a unique exact full name on both sides, as described in
[people.md](people.md#merge-rules).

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

## Guided exports

During guided setup, the user signs in and confirms their account. For supported providers, mux
fills the export form and submits it in the WebView after checking each selection. If it cannot
verify a step, the WebView switches to manual guidance. For Meta, the import can reuse the chat
account session if accepted by the provider. An import keeps its encrypted sign-in until its
schedule ends, with **Sign out** available. The default schedule is every three months.

Google Photos Takeout uses the shared guided flow first. On LinkedIn's Download your data page,
choose **Download larger data archive** and **Request archive**. The larger archive includes
Connections. If LinkedIn directs the user to a desktop browser, use the profile menu, Settings,
Data Privacy, then Download your data. In Facebook Accounts Center, request a device export in
JSON and select Friends if offered. The provider controls account verification and delivers the archive.

On Android, each connected LinkedIn or Messenger account can watch a dedicated folder chosen by
the user. After downloading the export, save it in that folder or move the completed file there.
Mux checks the folder on startup, on resume, and every 15 minutes while its service runs. A completed
archive can replace the previous imported directory only after the provider parser succeeds. Mux
skips files already checked and copies older than the last successful import. A separate folder is
required for each account. **Check folder** requests a scan, **Stop watching** stops future folder
imports, and **Choose file** can import a file manually. **Forget** stops the watcher as well.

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
