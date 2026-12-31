# Google Photos

`mux` reads the user's Google Photos library **metadata** from Google Takeout exports: when each
photo was taken, the city it was taken in and the people the user named in it. It uses that to
suggest merging people, to link people who appear in photos together, and to show on a person's
profile how long the user has known them and where they have been together. It is P1, at the
user's request.

It never stores a photo, never uploads anything and never writes an archive to disk when it
downloads one. The only thing kept is a small index row per photo (see [The photo index](#the-photo-index)).

## Why Takeout

The Google Photos Library API no longer gives an app read access to the user's library or to the
people in it: since 31 March 2025 an app may read only the photos it uploaded itself, and the API
never exposed face groups. The only complete source is the user's own Takeout export.

The user has a **scheduled export**: Google Photos only, repeating for a year, the first one
complete and the rest "only new and updated items". Google's help describes the schedule as every 2
months for 1 year; a monthly choice ("Export every month for 1 year") is **[unverified]**: it was
seen only partly hidden on the user's screen. Takeout emails a download link for each export.
Archives can be `.zip` or `.tgz`, split into parts of a chosen size (1, 2, 4, 10 or 50 GB). Both are
read; **`.zip` in 50 GB parts is recommended**:

- A `.zip` part can be resumed mid-way, after a broken connection or an app or phone restart, with an
  HTTP `Range` request from the first entry not yet written (see
  [Surviving a restart](#surviving-a-restart)). A `.tgz` part always starts again from its first
  byte, because a gzip stream cannot be picked up in the middle.
- A `.zip` part ends with a central directory that lists every entry and where it starts, so mux
  can fetch only the small JSON sidecars and skip the photos and videos (see
  [Only the sidecars](#only-the-sidecars)).
- Because a `.zip` part resumes, a large part costs little when interrupted, and 50 GB parts keep
  the export to few parts.

Both depend on Takeout's download URLs honouring `Range`, which is **[unverified]**. If they do not,
an interrupted 50 GB part starts again from the beginning, and every part is streamed in full.

## What an export holds

Each photo or video in the archive (`Takeout/Google Photos/<album or "Photos from 2019">/…`) has a
JSON **sidecar** beside it. The fields `mux` reads:

| Field | Meaning |
|---|---|
| `title` | The photo's original file name, such as `IMG_20190704_181501.jpg` |
| `photoTakenTime.timestamp` | When it was taken, in Unix seconds as a string |
| `geoData`, `geoDataExif` | `latitude`, `longitude` (and altitude); `0, 0` means no location. `geoData` is Google's (which the user may have edited), `geoDataExif` the camera's; `geoData` wins |
| `people` | `[{"name": "…"}]`: the face groups the user named that appear in this photo |
| `description` | The user's caption; not read |

Everything else (`imageViews`, `url`, `creationTime`, `googlePhotosOrigin`, album `metadata.json`
files, `print-subscriptions.json`, `shared_album_comments.json`,
`user-generated-memory-titles.json`) is skipped. A JSON file counts as a sidecar only when it has a
`title` and a `photoTakenTime`.

**[unverified]** on the user's own export (the first one is on its way):

- the field names and the `people` array as above, as community parsers describe them;
- that `people` lists only face groups the user **named**: community reports agree that an unnamed
  face group leaves no trace in the sidecar (no ID, no bounding box), see
  [People without a name](#people-without-a-name);
- that Takeout splits a multi-part export only between files, so every entry is whole in one part
  and each part can be read on its own. A sidecar and its photo may still land in different parts.

### Sidecar names

The sidecar's name is the media file's name plus a suffix, and Takeout cuts long names:

- current exports: `IMG_1234.jpg.supplemental-metadata.json`;
- older exports: `IMG_1234.jpg.json`;
- names cut to fit Takeout's limit of about 51 characters, which cuts the suffix first
  (`….jpg.supplemental-metad.json`, `….jpg.suppl.json`, `….jpg.s.json`) and then the media name
  itself (`IMG_20190704_181501_HDR_very_long_na.json`);
- a duplicate name in one folder carries a counter at the end of the sidecar but inside the media
  name: the sidecar `IMG_1234.jpg.supplemental-metadata(1).json` belongs to `IMG_1234(1).jpg`.

The photo's identity never depends on the sidecar's name: it is read from the JSON (`title` and
`photoTakenTime`). The name only pairs a sidecar with its media entry in the same folder, to learn
the media file's size: the media name is the sidecar name without `.json`, without a counter, and
without any leading part of `.supplemental-metadata`, with the counter put back before the media
name's extension; a cut name pairs with the one media entry in its folder that starts with it.

## On the Accounts page

Google Photos has a row on the Accounts page. Its stored Google sign-in is used to read Takeout
exports.

- In **Settings → Import → Google Photos**, **Set up** starts [Setup](#setup) and creates the
  account `gphotos:takeout` ("Google Photos").
- While an export waits for a new Google sign-in, the account is in the "needs sign-in" state
  (`BAD_CREDENTIALS`, "Sign in to download the new Google Photos export"), and
  its fix is **Sign in again** (see [The stored Google session](#the-stored-google-session)).
- The account's card shows its status: "934 photos · 11 people · 32 places · last import 25 Nov",
  and while parts are read, "Reading part 3 of 12". Tapping it opens Settings → Import →
  Google Photos, where **Forget Google Photos data** also removes the account.
- The account also appears on its own once an export has been read in any other way.

## Setup

**Set up** in **Settings → Import → Google Photos** starts one
guided flow: two short screens in the app, then the
[Takeout browser](#the-takeout-browser), where the user only signs in and mux asks Takeout for the
export.

**What this does.** One screen, in plain words:

- mux reads who's in your photos, and where and when they were taken, so it can show photos with
  people, the places you've been together and how long you've known someone;
- Google offers this only through Takeout, so mux asks Google for a monthly export;
- only the photo info is kept; photos and videos are never stored;
- with .zip exports mux downloads just the small info files when Google allows it; otherwise it
  streams the whole export once and discards the photos as it reads.

Then **Continue**.

**Permissions.** The first setup shows **Photos** and **Videos** separately, with the current
scope for each. **Allow photos and videos**, **Allow photo access**, or **Allow video access**
opens Android's permission prompt for the media that still needs full access. On Android 14+,
the user can grant access to selected items. Setup can continue with limited access or without any
grant. Google Photos settings shows both scopes and lets the user change phone media access later.
Photo locations and download notifications are optional and have a separate permission action.
Audio in a video is played through access to that video. The importer does not request access to
the phone's separate audio library.

**Continue** creates the account `gphotos:takeout` and opens the Takeout browser on Google's
account chooser, continuing to Takeout's start page (`https://takeout.google.com/?pli=1`). Its panel
is one list of steps:

1. **Sign in to Google**: the user picks the account that holds the photos and completes any
   Google verification on Google's own page. The browser checks the Takeout page again when the
   user returns from a Google prompt. If Google leaves them on the sign-in page, **Continue to
   Takeout** opens the original destination in the same session. Google can still require sign-in.
2. **Confirm the account**: once the current Takeout page displays a verifiable account, Mux names it and
   holds **Confirm account** and **Pick another**, with one line on the sign-in: "mux keeps this
   Google sign-in encrypted on the phone so new exports download by themselves. Sign out anytime in
   Settings → Google Photos." This is the only question; there is no choice about keeping the
   sign-in (see [The stored Google session](#the-stored-google-session)).
3. **Choosing Google Photos**: mux deselects every product and selects only **Google Photos**,
   with **All photo albums included**, then taps **Next step**.
4. **Settings**: destination **Send download link via email**; frequency **Export every month for 1
   year**, or **Export every 2 months for 1 year** when monthly is not offered, which the step then
   says; after the first export, **Only new and updated items**; file type **.zip**; size **50 GB**.
5. **Creating export**: mux taps **Create export**. The user started Setup to create the export,
   so this click needs no further question.
6. **Done**: "Export requested. Google will email you when it's ready, and mux will download it
   automatically. The first export can take hours to days." The browser's session is stored for the
   schedule, and later exports need no setup again.

The shared provider browser shows the Google page above compact Mux guidance. During Setup the
footer shows the current step and action. **Do it myself** stops automation and shows the remaining
steps. While Mux fills the settings, it shows which step it is working on.

**How the page is worked.** A script in the browser reads the page as its accessible controls: each
button, link, checkbox, radio, option and drop-down with its role, its accessible name (its
`aria-label`, the element it is labelled by, its `<label>`, else its text) and whether it is checked
or selected, plus the page's visible text. mux never selects by CSS class. For each step a pure
function picks the control to click from that snapshot, and the next snapshot checks that the click
took effect (the product unchecked, the radio checked, the drop-down showing `.zip`). A step that is
already in place is not clicked. When a control is missing, or a click does not take after two
tries, mux looks again for a few seconds (the page may still be drawing) and then **stops**: it
never clicks blindly. The panel then marks that step and lists what is left to do by hand, from that
step on, with the guide's wording:

1. **Deselect all**;
2. select only **Google Photos**, with **All photo albums included**;
3. **Next step**;
4. destination: **Send download link via email**;
5. frequency: **Export every month for 1 year**, or **Export every 2 months for 1 year** when that
   is the only repeating choice;
6. after the first export: **Only new and updated items** (the section "After the first export,
   what should be exported");
7. file type **.zip**, size **50 GB**;
8. **Create export**.

**Do it myself** shows the same list from the start. Takeout's page structure and wording, the
monthly choice, and the labels the script looks for are **[unverified]** until the user runs Setup
on the live page. A link that preselects only Google Photos (a `products` parameter) is
**[unverified]** and not used.

Google Photos is the first [guided export provider](data-exports.md#provider-templates).
The existing schedule, stored session, progress and resumable part IDs carry over.

## The stored Google session

Every Takeout sign-in in the browser, at Setup or when downloading, stores the browser's Google
session: its cookies, the account's index (`authuser`), its user agent and the account's address as
the page shows it. It is kept in the encrypted secret store under `gphotos/takeout/session`, never
in the database, the preferences or the log. Keeping it is not optional: it is what lets each new
export download with no tap.

- **How long.** Until the export schedule ends: a year from Setup, when the scheduled exports stop.
  A sign-in without Setup starts the same year; a later sign-in replaces the session but keeps the
  end date. Reading the end date from Takeout's page or its confirmation email is **[unverified]**
  and not done.
- **When the schedule ends** the session is deleted by itself (checked at start and every hour), and
  Settings → Google Photos shows "Your Google Photos export schedule has ended. Set up again to keep
  importing." with **Set up** and **Dismiss**.
- **Settings** shows "Signed in for exports until 24 Nov 2027", the account's address, and **Sign
  out**. Sign out deletes the session at once; new exports then wait until the next sign-in.
  **Forget Google Photos data** deletes it too. **Stop** stops the parts but keeps the session.
- **A new export starts by itself.** When mail matching the export notice wording arrives (and at start
  and every hour), each export email that is not expired, not started and not older than the schedule is looked at once,
  and logged ("Google Photos export email detected": its ID, the parts it lists, whether a stored
  sign-in exists; never a URL or an address). With no stored sign-in (signed out, or a sign-in made
  before it was kept), the export waits and the account shows "Sign in to download the new Google
  Photos export" with **Sign in again**. Otherwise it is started with the stored session: its part links come from the email when it lists them, else from its
  Manage page, fetched with the session's cookies, user agent and account. That the Manage page's
  HTML carries the part links, rather than drawing them with script, is **[unverified]**; when it
  lists none, the export waits for **Download in mux**. Opening an export manually is its own
  step and carries no sign-in warning. The parts are queued like a
  hand-over from the browser, under the Wi-Fi only rule, with the progress notification. Waiting
  for the phone to charge or to be idle is not done.
- **When Google wants a sign-in.** Google expires sessions and often asks for the password again
  before a download (a re-authentication, "rapt"). A sign-in page, a redirect to
  `accounts.google.com`, `401` or `403`, on the Manage page or on a part, pauses that export. mux
  never tries to get around it. The Google Photos account then shows the usual "needs sign-in"
  state on the Accounts page and the channel rail (see
  [login-and-health.md](login-and-health.md#accounts-page)), with **Sign in again**. Settings and
  the export email show the warning for that export. An export with all of its listed parts read
  has no warning, even if a stale sign-in state is still stored. The progress notification ends quietly
  instead of staying up, and there is no separate notification or reminder.
- **Sign in again** opens the Takeout browser on the export, at Google's sign-in for the stored
  account with its address prefilled (Google's `Email` parameter on the account chooser,
  **[unverified]**). When the page loads in that same account, it is confirmed without a second
  tap, the parts are handed over, the new sign-in replaces the stored session, and the export
  downloads.
- **Expiry.** When the export's links expire (a week after the email) while it still waits for a
  sign-in, the account is no longer in trouble for it; its parts say "The export's links expired
  before it could be downloaded; the next export will try again".

## Large parts

Parts of 50 GB are read the same way as small ones, with memory bounded by the reader's buffers and
one sidecar at a time; progress shows in MB and GB. A `.zip` part is read by fetching only its
sidecars when the server serves ranges (see [Only the sidecars](#only-the-sidecars)), else as a
stream. A broken download resumes by HTTP `Range` from the last byte read when the server offers
it; when it does not, the part starts again from the beginning, which for 50 GB costs the whole
download again, so the part's line says "This server can't resume; a break starts the part again".
Across an app restart or a reboot, the import carries on by itself (see
[Surviving a restart](#surviving-a-restart)).

### Many parts

An export may have dozens of parts, or more than a hundred with small part sizes. Nothing about
them needs a tap each: after one **Confirm account** the browser opens every part in turn. The
Manage page's part links are read each time it loads, again a few seconds later (the page draws its
list with script), and merged with those read before, so links listed further down or on a later
page of the list are added as they appear; once every known part is handed over the browser goes
back to the Manage page and reads its links again. That the Manage page pages a long part list is
**[unverified]**. The core reads the parts one at a time from its queue; the overall line counts
them ("Part 37 of 120") and the notification and the bar keep one line, not one per part.
A 50 GB part in the watched folder is read in place; **Delete after reading** stays off unless the
user turns it on.

## Getting the archives

### In the app: download and read in one stream

The main path. Nothing is saved on the phone: each part is downloaded by the core and read as it
arrives.

1. **The email.** Takeout's "Your Google data is ready to download" email (from
   `noreply@google.com`, one per export) reaches `mux` through the Gmail account it already syncs.
   On the user's export it links only the export's **Manage** page,
   `https://takeout.google.com/manage/archive/<archive ID>`, wrapped in Google's account chooser
   (`accounts.google.com/AccountChooser?continue=<that page>`), says "You can download your files
   until <date>", and names the products ("Google Photos"). It lists no part links and no part
   count. The core recognises it by its sender, its subject and that link, and reads the date. An
   email that does list part download links (`takeout.google.com/…download?j=<job>&i=<part>`),
   as older exports did, is read the same way, with one link per part. The "scheduled" and "has
   started" emails are not exports ready to download. Only English is read for now. A message that
   failed DMARC is ignored, and only links on `takeout.google.com` are ever opened.
2. **The card.** Settings → Import → **Google Photos** then shows a card: "Google Photos
   export ready · links expire 2 Dec" (with "· 6 parts" when the email lists them, and "· 2 parts
   read" once some are read), with **Download in mux**. An export whose links have expired says so
   ("Links expired on 2 Dec; ask Takeout for a new export") and offers nothing. Exports whose listed
   parts are all read show as done.
   **Tapping the email's own links** (Manage, or a part's Download link) opens the same Takeout
   browser as **Download in mux**, not the ordinary link browser.
3. **No dialog first.** Tapping **Download in mux** (on the card, the email's bar, or the email's
   own links) opens the browser at once; there is no confirmation before it. The browser's first
   step, **Sign in to Google**, carries one line about the sign-in: "mux keeps this Google sign-in
   encrypted on the phone so new exports download by themselves. Sign out anytime in Settings →
   Google Photos." With a [stored session](#the-stored-google-session), a new export usually
   starts by itself and this step is not needed at all.
4. **The in-app browser.** The [Takeout browser](#the-takeout-browser) is a
   full-screen WebView on Google's account chooser, continuing to the export's Manage page (or its
   first part link), with Mux guidance below it. The export belongs to one Google account, and the
   user may be signed in to several, so the user picks it. The user signs in there; Takeout asks
   for the password again before a download, which happens in the same WebView. Google may refuse
   to sign in inside an embedded browser ("This browser or app may not be secure", or a
   `disallowed_useragent` page) **[unverified]**; the panel then says so and points to the
   [fallback](#fallback-a-watched-folder-and-a-file-picker).
5. **Confirming the account, once for the whole export.** Captured cookies are never used on their
   own. When the export's page has loaded in the chosen account, the browser reads every part's
   download link from the page (links to `takeout.google.com/…download?j=<job>&i=<part>…`;
   **[unverified]** against the current page). The panel's second step names the Google account the
   page is signed in with (on screen only, never logged) and says "mux will download all N parts
   with this account", with **Confirm account** and **Pick another** inline. The account's index
   (`/u/N/` or `authuser=N`) rides on every part link. A download that answers with a sign-in page,
   401 or 403 says "Google asked to sign in again, or this export belongs to a different Google
   account; open the export in mux and pick another account".
6. **Downloading every part with no more taps.** After **Confirm account**, the browser opens each
   part's link itself, one after another. The first usually brings Google's password prompt; the
   user completes it once in the browser, and the browser carries on. Each part's download is
   captured by the WebView's download listener (the WebView itself downloads nothing): its final
   URL, file name and size, the browser's cookies and its user agent go to the core
   (`gphotos.download`), together with the part's own Takeout link, which the core tries when the
   final URL no longer works. The core reads the parts one at a time. When the page lists no links
   (or reading them fails), the user taps **Download** on each part instead, as before. Once every
   part is handed over, the panel says it is safe to close; the downloads go on in the core.
   - If Google asks for the password again for a later part, the panel's highlighted step says
     that Google verification is still open and identifies the part. The browser waits for Google
     and lets the user reopen the same part with **Continue to Takeout** when needed.
   - A part whose download is refused later (its cookies or link no longer work) puts the account in
     the "needs sign-in" state, and the bar and Settings offer **Sign in again**, which opens the
     browser again and hands over only the parts not yet read.
   - When the links have expired (a week after the email), the bar says so.
7. **Streaming in the core.** The core fetches the URL with Go's HTTP client, the cookies and the
   user agent, and pipes the body straight into the archive reader (see [Streaming](#streaming)).
   No part of the archive touches the disk; memory stays bounded by the reader's buffers. Cookies
   and download URLs are never written to the database, the log, a crash report or an error
   message; how they are kept until the import ends is in
   [Surviving a restart](#surviving-a-restart).

### The Takeout browser

The Takeout browser uses the same header, WebView area and bottom guidance as the other Android
provider imports. Turning the phone keeps the page, guidance and hand-over. The guidance steps out
of the way while the keyboard is open. Sign-in and verification stay on Google's own page. A stale
load result cannot offer account confirmation. Both setup and download check the currently visible
Takeout account on browser return and briefly while the page loads. If Google's verification is
still open on return, **Continue to Takeout** opens the exact original Manage or part destination
for that step. Google decides whether its verification is complete. If Takeout has returned and
Mux cannot confirm the account, the guidance says so. A direct download that reaches a file before
Mux can verify the account offers **Continue to Takeout** to check the account on Takeout itself.
After confirmation, Mux reopens the original part with that account. A later part that returns to
a different account requires confirmation before any more handovers.

The **More** menu offers **Import a file** for a Takeout ZIP or TGZ and **Open in external browser**
at the public Takeout page. These remain available if initial verification or a later file's
verification stalls. The external browser uses its own sign-in, and already handed-over parts keep
downloading. **Copy diagnostics** copies a short local report of steps, focus and page categories,
progress counts and known error reasons. It includes no account or page contents, addresses,
codes, URLs or session data. Mux records that Google's page remains open or that Takeout returned,
and can only verify the account after reading the delegated Takeout page.

**The steps.** The footer shows the current step and its actions:

1. **Sign in to Google**: active until Mux can confirm which account Takeout is showing. Its details
   say to pick the account that made the export, and carry the one line on how the sign-in is kept.
2. **Confirm the account**: active once it has. It names the account, says "mux will download all
   N parts with this account" (or "this export's parts" when the page lists none), and holds
   **Confirm account** and **Pick another**. Until the user confirms, nothing is handed over.
3. **Handing parts to mux…**: a progress bar of parts handed over, "2 of 6 handed over", when the
   page's links give the total, or "2 parts so far" when they don't. A part the core has already
   read counts as handed over. When Google asks for the password again, this step is highlighted in
   the error colour: "Google wants your password again (part 3 of 6)".
4. **Safe to close**: reached once every part is handed over: "Downloads continue in the
   background" with a prominent **Continue in background**, which closes the browser and returns to
   where the user came from (the email's bar or Settings), where the progress goes on.

When Google refuses to sign in inside the browser, the panel shows that in place of the steps, with
the fallback.

**Overall progress.** Under the steps, a compact bar with one line, as the core reports it: "Part 2
of 6 · 1.4 of 50 GB · 1,240 photos". The part is the one being read; the sizes are summed over the
parts; "of 50 GB" appears only when every part's size is known, else the line says how much is read
("1.4 GB"). The bar follows the bytes when every size is known, else the parts read, and moves
without an end when neither is known. **Details** expands one line per part ("Part 1 · read ·
3,120 photos", "Part 2 · reading 34% · 1,240 photos", "Part 3 · Waiting for Wi-Fi").

**Cancel.** The top bar's action is **Cancel**. While parts are still to be handed over, it asks
"Stop importing?" with "Parts already handed over keep downloading.", and three choices:

- **Stop all** stops every part, deletes the stored cookies and closes the browser.
- **Keep downloading** closes the browser; the parts already handed over carry on.
- **Back** returns to the browser.

Once every part is handed over, the main action is **Continue in background**, and **Cancel** moves
into the overflow menu. There it asks the same question, and **Stop all** still stops everything.
Pressing Back on the phone goes back a page in the browser, and on its first page acts as
**Cancel**.

**Typing.** While the keyboard is up (the password), the panel collapses to a slim bar with the
current step's title, so the page keeps its room. Tapping the slim bar opens the panel again.

### The import notification

While a part is downloaded or read (from the browser, the watched folder or a picked file), an
ongoing notification shows the progress, on its own channel "Google Photos import": low importance,
no sound, no vibration, alerting once.

- **Title** "Importing Google Photos"; **text** the overall progress line ("Part 2 of 6 · 1.4 of
  50 GB · 1,240 photos"). Its progress bar is determinate when the bytes or the parts give a total,
  indeterminate otherwise.
- **States**: "Waiting for Wi-Fi · …" while paused by the Wi-Fi only setting; "Waiting for
  battery · …" while paused for Battery Saver or a low battery; "Google wants your
  password again" while the browser waits for it, which brings the browser back; and an error
  ("Part 3 couldn't be read: …"), which opens the import's place. When a download pauses because
  Google wants a new sign-in, the notification ends quietly: the account's "needs sign-in" state
  says so instead (see [The stored Google session](#the-stored-google-session)).
- **Tap** opens the export email's conversation, with its import bar, or Settings → Import →
  Google Photos when the part has no export email. **Stop** stops every part, as **Stop
  all** does.
- **On finish**, it becomes an ordinary dismissible notification: "Imported · 8,412 photos · 96
  people · 41 places", from the whole photo index.
- The waiting and error states are dismissible and posted once each; only the running
  progress is ongoing. After the app restarts, a resumed import shows it again.
- It is a standard progress notification on every Android version, not a promoted Live Update: an
  import runs for hours and nothing about it is urgent at a glance, which Android's Live Update
  rules ask for. Its accent is the app's own colour.
- The core runs inside `mux`'s foreground service (see
  [apps.md](apps.md#background-connection-android)), so a long download is not stopped when the app
  is in the background; the notification is separate from the service's own.

### In the email's conversation

The export email's own conversation is where the import is started, without going to Settings. It
is a shortcut to the same state as the Settings card, not a second import:

- **The hub row.** The email's thread carries a small chip: "Export ready" while it can be
  downloaded, "Importing" while a part is read, "Imported" once done, "Expired" after its links
  stop working, and "Needs attention" when a part failed or needs a new sign-in.
- **The import bar.** Opening the conversation shows the email with the standard
  [chat status bar](views.md#chat-status-bar) above it, taking its own room so the email stays
  readable:
  - collapsed (after the first time), one line: "Importing · 3 of 13 · 21%" with its bar;
  - expanded, one row for every part the export has, handed over or not: "Part 4", its state (not
    started, queued, precision, streaming, waiting, stopped, needs sign-in, failed, done), its own
    bar (in precision mode its sidecars read of all it holds; streamed, its bytes of its size) and
    what was fetched ("2 MB fetched"); then **Stop** and **Google Photos settings**;
  - before downloading: "Google Photos export · 6 parts · expires 2 Dec" (the part count only when
    the email lists the parts), with **Download in mux**, which opens the Takeout browser;
  - on errors: "a part needs attention" with **Retry**, **Resume (fast)** when the unfinished parts
    were only stopped, or **Sign in again** when Google wants a sign-in;
  - after: "Imported · 8,412 photos · 96 people · 41 places" (from the whole photo index) as one line
    with **Dismiss**; after the links expire, "Links expired — request a new export", also
    dismissible.
  The overall share is the parts' average: a part read in full counts 1, one in precision mode its
  sidecars read of all it holds, a streamed one its bytes of its size. Settings → Google Photos
  shows the same part rows under **Parts**.
- Every later export email gets its own bar the same way; with a stored session its download has
  usually started by itself. While it waits for a new sign-in the bar says "Sign in to Google to
  download this export" with **Sign in again**.

**Parts at once.** A setting, 3 by default (1 to 3): how many parts download side by side. Google
often limits the speed of each connection, so parts in parallel finish sooner, and the export
spends less time in which its sign-in or a download address can expire. Each part keeps its own
resume offset, idle watchdog and retries. Their sidecars go into the index one batch at a time,
which is idempotent, so a photo in two parts is one row. When Google refuses the sign-in for one
part (a sign-in page, `401` or `403`), every other part of that export stops too, running or
queued, and waits for a new sign-in ("Sign in again"); a part handed over again with the same
refused cookies waits as well, and one handed over after a new sign-in lets the export run again.
The progress line and the notification sum the parts: "3 parts at once · 1 of 5 done · 66 of
250 GB · 1,160 photos".

**Wi-Fi only.** A setting, on by default: downloads run only on an unmetered network. On a metered
network a running download pauses ("Waiting for Wi-Fi") and resumes when the phone is back on
Wi-Fi. The app tells the core whenever the network changes, with which network is the default
one: when that changes (lost, regained, or another network), the core drops the part's open
connection at once and resumes it on the new network by `Range`, rather than waiting on a
connection the old network left half-open.

**Battery.** Downloads also wait while Battery Saver is on, or while the battery is at 15 % or less
and the phone is not charging, whatever the Wi-Fi only setting: a running download pauses
("Waiting for battery") and resumes by `Range` when the phone charges or the battery is fine again.
The phone reports its battery with `device.state`; `gphotos.status` answers `battery_low`. The bytes
the downloads fetch are counted in Diagnostics (see [diagnostics.md](diagnostics.md)).

**Resuming.** The core keeps each part's progress (bytes read, sidecars read, its state). A
connection that breaks is retried with backoff (5 s, 15 s, 45 s, 2 min, 5 min); after that the part
fails, and **Download in mux** on the export's card hands it over again. A part that can resume and
received at least 256 MB since its last break starts the retries again from 5 s, so a few breaks
spread over a 50 GB part do not fail it. A connection on which no
byte arrives for 60 seconds counts as broken: an idle watchdog cancels the request, so a read on a
connection left half-open (a phone waking on another network) never waits forever; time spent
handing bytes to the reader does not count. Connecting, the TLS handshake and the answer's headers
each have their own limit (30 s, 30 s, 1 min), and an idle HTTP/2 connection is pinged; there is no
limit on the whole request, which would cut a 50 GB part. A request that failed before any byte
arrived is asked again with the same `Range`. When the captured download address stops working
part-way (it can expire during a long part or across a restart), the retry goes through the part's
own Takeout link, with the same cookies and the `Range` so far. The log has one line when a stall is
detected, when a retry starts, when the network changed and when the part's own link is used:
the part's ID, the offset and the attempt, never a URL or a cookie. Every 30 seconds a running part
writes its byte count, so the progress moves even through a long video that brings no sidecar,
and logs a heartbeat with the offset and the bytes received since the last one. A media entry of
1 GB or more is logged as it starts, with its size. A resumed request logs the offset it asked for,
the answer's status, `Content-Range` and length, and the bytes received in its first 10 seconds.
When the archive reader, not the network, stops taking bytes for 60 seconds, that is logged as
the reader being blocked (and waited for), so the log tells which side stopped. A `.tgz` part that
the app restarted starts again from byte 0, since gzip cannot resume mid-stream. When the server answered the first request with
`Accept-Ranges: bytes`, a retry asks for the rest with an HTTP `Range` request and the stream
continues where it stopped; otherwise the part starts again from the beginning, which is safe
because reading is idempotent (see [Incremental exports](#incremental-exports)). Whether Takeout's
download URLs honour `Range` is **[unverified]**. After the app stops, the import resumes on its
own (see [Surviving a restart](#surviving-a-restart)).

**Stop, and the app stopping.** **Stop** (in the bar, Settings and the notification) and **Stop
all** (in the browser) stop every part: the part being read and those waiting. They wait as
"Stopped" until they are handed over again, and the stored sign-in is deleted. A part waiting for
a new sign-in is stopped too. A stopped part stays "Stopped" after the app restarts, asks for no
sign-in and does not make the account [need attention](login-and-health.md#needs-attention). The
parts already read stay read, and each stopped part keeps its resume offset (which holds no secret):
the export's bar then offers **Resume (fast)**, which opens the browser for one sign-in and hands
over only the parts not yet read; a part stopped half-way carries on from its stored offset, in
precision mode for a `.zip` (see [Only the sidecars](#only-the-sidecars)). When the app stops
mid-part, the next start resumes the downloaded parts (see
[Surviving a restart](#surviving-a-restart)). If the part's download links or per-export sign-in
were lost, the export shows **Resume** and opens the Takeout browser again. This does not mark the
saved Google account as needing sign-in. A folder part is read again at the next look. Reading a part again from the start writes no duplicate rows. A part handed over without a size takes the server's length, and is the same part when
handed over again.

**The log.** Each part read writes one line: its origin, index, state, bytes read and size,
attempts, how a download was read (`ranges` or `stream`) and the bytes it fetched, and the counts (sidecars, new, updated, unchanged, skipped, people, with a place), never a
name, a URL or a cookie.

**Expiry.** The email says until when the files can be downloaded (a week on the user's export);
the card shows that date. A new export email starts the same flow for that export.

### Surviving a restart

A 50 GB import takes hours, and the app may be stopped or the phone restarted in between. The import
picks up by itself, with no new sign-in:

- **The queue is stored.** For each export handed over, the database keeps the export's ID, the
  chosen account's index, the browser's user agent, the links' expiry and, per part, its index,
  size, bytes read, the offset it can resume from and its state. The part's own Takeout link and its
  final download URL carry tokens, so they are kept in the secret store with the cookies.
- **The cookies are kept encrypted.** The browser's Google cookies for the export are kept only in
  the encrypted secret store (`secrets.enc`, with a Keystore-wrapped key on Android), the same store
  that holds Google Chat's cookies, under `gphotos/takeout/<export ID>`. They are never written to
  the database, the preferences, the log, a crash report or an error message.
- **They are deleted** as soon as the first of these happens: the export's last queued part ends
  (read, failed, or refused), **Stop** or **Stop all**, **Forget Google Photos data**, or the links
  expire (the email's date, else 7 days after the hand-over). Expired ones are swept at start and
  every hour. This is the export's own copy; the
  [stored Google session](#the-stored-google-session) is kept for the schedule.
- **Restoring the account row.** At start, Core checks for any indexed photo to determine
  whether the Google Photos account row needs to be available. It computes full Photos counts
  once if an account status needs refreshing. This check does not start or change the import
  queue.
- **Resuming.** At start (including after a reboot, through the boot receiver that starts the
  service) the core loads the stored queue and its cookies and continues the unfinished parts, one at
  a time, under the Wi-Fi only rule. A `.zip` part resumes with an HTTP `Range` request from the
  start of the first entry whose photos were not yet written, so a restart costs at most the entries
  read since the last batch was written. A `.tgz` part starts again from the beginning, because a
  gzip stream cannot be picked up in the middle once the reader's state is gone: a restart late in a
  50 GB `.tgz` part costs the whole part again. This is why `.zip` is recommended. The first time
  a `.tgz` part has to start again (after it was read part-way), the Google Photos page shows one
  line, "Tip: choose .zip for future exports so downloads can resume", with **Close**; once
  closed it does not come back. A server that
  ignores `Range` also starts the part again; that Takeout honours `Range` is **[unverified]**.
  Either way no row is written twice.
- **Refused.** When Google refuses the stored sign-in (a sign-in page, 401 or 403), the part waits
  for a new sign-in, the account shows "needs sign-in" with **Sign in again**, and the export's
  stored cookies are deleted.
- **The notification comes back** with the resumed import (see
  [The import notification](#the-import-notification)).
- **The trade-off.** A full Google session sits on the phone, encrypted, for the export schedule
  (see [The stored Google session](#the-stored-google-session)). It is the same trade-off `mux`
  makes for Google Chat's cookies (see [safety.md](safety.md)): it lets each export download
  unattended, and it lasts at most a year, until Sign out or Forget.

### Fallback: a watched folder and a file picker

For when the in-app sign-in is refused, or the user prefers to download in a browser:

- **Watched folder.** **Watch a folder for exports** opens Android's folder picker (the Storage
  Access Framework, as for [Quick Share arrivals](nearby-share.md#the-files-a-folder-grant)), opened
  at `Download/`. Android 11 and later refuse the root of `Download/` itself, so the user picks a
  folder inside it, for example a `Download/Takeout` folder they save exports to. `mux` keeps a
  persisted read grant (and a write grant, used only to delete a part when the user turned that on).
  Archives that appear there (`takeout-*.zip` and `takeout-*.tgz`, including multi-part names such as
  `takeout-20261124T010203Z-001.zip`) are read automatically: at start, on resume, when MediaStore
  reports a change, and every 15 minutes while the service runs. A file is read once its size is
  the same at two looks (a new file is looked at again a minute later); a `.crdownload`, `.part`
  or `.tmp` name is never read.
- **File picker.** **Import an export file…** picks one archive part with the system file picker.
  It is read in place, through the file's descriptor, not copied.
- **Reading a document.** The app opens the document with the Storage Access Framework and hands
  the core the open descriptor; the core takes its own duplicate before answering, and the app
  closes its one. The core never reopens the file by a path: on Android, `/proc/self/fd/<n>` leads
  back to the file's path in shared storage, which MediaProvider refuses to an app that holds only
  a document grant. A descriptor that cannot seek is read as a stream (a zip by its local headers).
- **Errors say what failed**: "This file isn't a Takeout zip or tgz", "Android didn't give mux
  access to this folder — pick it again", or "The file couldn't be read: <reason>".
- Either way, a part read before (the same name and size) is not read again unless it stopped
  half-way. A part that failed, to open or to read, is not tried again on every look: it is tried
  again once its size or change time differs, or when the user taps **Import now**. Its error shows
  once in the status.
- **Delete after reading** (off by default): once a part is read in full, `mux` deletes the file
  from the watched folder. A part from the file picker is never deleted.

## Streaming

The reader reads only the JSON sidecars and skips every photo and video without keeping it.

- **`.tgz`**: a gzip stream of a tar archive, read front to back. Media entries are skipped as they
  pass (the bytes are read through and dropped, never buffered whole); a `.json` entry of at most
  1 MB is read and parsed.
- **`.zip` from a file** (the file picker, the watched folder): read through its central directory,
  which lists every entry and where it starts; only the `.json` entries are opened, so media bytes
  are not even read.
- **`.zip` from a download**: there is no seeking in a stream, so it is read entry by entry by its
  local file headers. An entry whose header gives its sizes is skipped by its size. An entry written
  with a data descriptor (sizes after the data) is read through: a deflated one by inflating it to
  its end, a stored one by scanning for the descriptor and checking its CRC and length. ZIP64 sizes
  are read. When an entry cannot be read this way, the part fails with "This zip can't be read as a
  stream; download it in a browser and use the watched folder, or switch the export to .tgz" rather
  than spilling to a temporary file. Takeout's own zips are expected to stream; this error is the
  remedy for one that does not, and `.zip` stays the recommendation.
- **`.zip` from a download that serves ranges**: only the sidecars are fetched (see
  [Only the sidecars](#only-the-sidecars)).
- Memory is bounded: one sidecar at a time, plus the names and sizes of the part's media entries
  (to pair them with sidecars) and the part's pending changes, written every 500 sidecars.
- A sidecar that is not valid JSON, or not a photo sidecar, is skipped and counted. A part that ends
  early (a truncated download) keeps everything read so far and is retried.

## Only the sidecars

The index needs only the JSON sidecars, a few KB each, but a part is mostly photos and videos. A
`.zip` part from a download whose server serves byte ranges is therefore read in **precision
mode**, without downloading the media:

1. A small `Range` request for the part's first bytes tells whether ranges are served (a `206`
   answer with its `Content-Range`), the part's size, and that it is a zip. A part named `.tgz` is
   streamed at once.
2. A `Range` request for the tail finds the end of central directory record, and the ZIP64 end
   record through its locator when the part needs one (parts over 4 GB or with more than 65,535
   entries do). Another reads the central directory itself (at most 128 MB).
3. The directory lists every entry with its local header offset, its sizes and its CRC. Media
   entries give their path and size from there, without a byte of their data, so pairing a
   sidecar with its media works as before; the photo's identity still comes from the sidecar
   (title and taken time).
4. Only the sidecars' byte ranges are fetched. Sidecars less than 64 KB apart share one request,
   up to 4 MB; three requests run at once, with the same cookies, user agent and account as the
   download, under the Wi-Fi only rule, each with the same idle watchdog and network-change
   handling as a stream. Each sidecar is inflated, its CRC checked, and handed to the same parser,
   in the part's order.
5. Precision mode falls back to reading the whole part as a stream, from where it stopped, only
   when it cannot work: the server answers a `Range` request with `200` (closed unread) or without
   a matching `Content-Range`, the part is not a zip, or its layout is not understood (no end
   record, a multi-disk zip, an encrypted sidecar or one with another compression method, a bad
   local header or checksum). The log line says why: `fallback_reason` is `tgz`, `no_ranges`,
   `not_zip`, `layout`, `encrypted_or_method` or `mid_part`. A network failure that outlasts the
   retries does not fall back: the part stops with its offset stored and runs in precision mode
   again. When the captured download address is refused (`401`, `403`, a sign-in page, `404`,
   `410`), which it is once it expires during a long part or across a restart, precision mode
   moves to the part's own Takeout link with the same cookies and carries on; only when that is
   refused too does the part wait for a new sign-in.

Precision mode never parses local headers in sequence, so it does not depend on an entry's sizes
being in its local header: a stored video written with a data descriptor, which the streaming
reader has to scan byte by byte for its end, costs nothing here. Its resume point works the same
way as a stream's: after each batch the next entry's offset is stored, so a restart reads the
directory again and fetches only the sidecars after it. A part left unfinished by an earlier
version, streamed part-way, carries on in precision mode from its stored offset; what it already
wrote stays, and reading a sidecar twice changes nothing.

The bytes skipped are not progress: a part in precision mode advances by its sidecars read of all
its central directory lists, and the line says what was fetched of the export's size ("Part 8 of
13 · 11,300 photos · 42 MB fetched of 538.7 GB"). Once a download of an export reads sidecars, its
session works, so any "needs sign-in" left for that export (a part marked so at a restart, or an
automatic start that waited) is cleared: its leftover parts wait as stopped, and the account is no
longer in trouble for it. The log has a line when
precision mode starts (the offset, the part's size, its entries, the sidecars and requests left)
and, per part, "precision": the sidecars read, the bytes fetched and the part's size, so the saving
can be checked on a real export. Whether Takeout's download URLs serve ranges is **[unverified]**;
when they do not, every part is streamed in full as before.

## The photo index

Everything `mux` keeps is in `most.db` (see [data-model.md](data-model.md#google-photos)), one row
per photo:

- **Key**: the title (folded to lower case) and the taken time in seconds. The same photo appears in
  several album folders and in "Photos from <year>", and again in a later "new and updated" export;
  all are one row. The size is not part of the key, because a sidecar and its media can be in
  different parts.
- **Taken time**, the title, the media entry's path the sidecar names, and the media file's **size**
  once that entry has been seen in any part.
- **Place**: the city from the on-device [gazetteer](graph.md#the-gazetteer): the most populous
  place within 12 km of the photo's location (so a photo in a city's centre takes the city, not one
  of its districts), else the nearest place within 50 km, with its region and country, and the location rounded to a
  tenth of a degree (about 10 km), for grouping trips. The precise location is never stored.
- **People**: the names tagged in it, as name keys.
- **On this phone**: when the photo is matched to a file on the phone (see
  [Photos on this phone](#photos-on-this-phone)), its MediaStore ID and content URI.
- **Content key**: Takeout gives no hash of the file, and reading the media bytes to hash them is
  exactly what the reader avoids, so the photo's content key is its size plus its taken time. A
  SHA-256 of the file is not computed.

No caption, no description, no photo URL, no media bytes and no thumbnail are kept.

## People

- Each distinct name in `people[]` becomes one identity on the network **`gphotos`** ("Google
  Photos"), with the native ID the name's key (lower case, accents kept, spaces folded) and the
  display name the spelling seen most often. Its provenance is account `gphotos:takeout`, origin
  `directory`, relation `photo` ("Named in your Google Photos").
- A Google Photos identity carries **no keys**, and it is not a contact card. It joins a person only
  through a merge suggestion the user accepts, or a manual merge (see
  [people.md](people.md#merge-rules)). A name match alone never merges it: rule 3's unique-full-name
  link does not apply to it.
- It is a person the user knows: they named that face themselves. So it takes part in suggestions
  under the existing rules, as a `directory` person: suggested against people the user chats with or
  has a contact card for, by name (the words of one name all appear in the other), against contact
  card names and chat display names, in the same suggestion cards ("Named in your Google Photos" as
  the candidate's line). Two Google Photos names are never suggested together.
- Per identity, the core derives (from the photo index, when asked): how many photos, the first and
  the last photo's dates, and the cities with how many photos each. They show on the profile while
  Graph is on (see [graph.md](graph.md#from-google-photos)).

### People without a name

- Takeout does not seem to export unnamed face groups at all: no cluster ID, no face box, no
  `people` entry without a name, no People album folders **[unverified until the user's own export
  confirms it]**. The first real export is checked for each of these, reporting counts only.
- **Counting, every part.** The reader counts `people` entries with an empty or missing name, and
  the key names it does not know (top-level keys, and `people.<key>` inside an entry), and logs both
  with the part's line: counts and key names only, never values.
- **If an unnamed entry carries anything else** (any other key with a value, which could be a
  stable group ID), it becomes an identity on `gphotos` named "Unnamed person #N" (native ID
  `unnamed/<hash of that key and value>`, so the same group is one identity across photos and
  exports), with its photos, places and co-tags. It is never suggested; it joins a contact only by
  a manual merge (**Link to contact**) and can be renamed. An unnamed entry with nothing else is
  counted only. The profile's **Name this person** and **Link to contact** buttons are not built
  yet; the Edit screen's merge and the rename do the same.
- **If it does not**, unnamed people come in by naming them in Google Photos itself (Google Photos →
  Collections → People, tap a face, **Add a name**): the next "new and updated" export
  carries the name in every photo of that group, and the person arrives as above.
- **Name people** (on the Google Photos page) says how many people are named so far, explains
  that faces not named in Google Photos cannot come in, and offers **Open Google Photos → People**
  (the app through its App Link, else the site), where the user names faces; the next export brings
  them in. The first real export part carried no unnamed entries, no face boxes and no group IDs.
- On-device face recognition (face embeddings and clustering) is **deferred by the user**; nothing
  computes or keeps face data. Face detection only crops an avatar from a photo already tied to a
  named person (see [Avatars](#avatars)); it identifies no one and stores nothing.

## Co-occurrence and places

While Graph is on and its **Google Photos** source is on:

- People tagged together in a photo become a Graph link of kind **`photo`** (see
  [graph.md](graph.md#edge-kinds)), weighted by the number of photos, with evidence in words: "12
  photos together, last in Aug 2026".
- **Places together**: per person, the cities of the photos the person is in, with counts and the
  last date: "Vienna · 14 photos · Aug 2026", and the **first place together**.
- **Known since**: the first photo of the person: "Known since Mar 2015 (photos)".
- **Last seen together**: the newest photo of the person.

## Photos on this phone

Many of the exported photos are also on the phone (the camera roll). Matching them lets `mux` show
them and crop avatars from them.

- **Opt-in.** **Match photos on this phone** asks for image and video access (Android 13+;
  shared storage on older Android). Android 14+ can grant access to selected media. mux
  distinguishes full image and video access from selected access and only scans visible items.
  Settings shows photo and video access separately, including selected access, and offers
  the relevant permission action. Expanding access requires a user tap.
- **Scan coverage.** Images and videos are scanned independently. A successful full collection
  scan refreshes its saved matches and removes missing items from the phone index. A selected
  scan can add visible items and new matches while preserving existing ones. An unavailable or
  unsuccessful collection scan preserves its previous state. A saved match may require access
  to be restored before it can open.
- **Matching.** The app reads MediaStore's images **and videos** (ID, display name, size, date
  taken) and the core matches each to an index row: the same file name (case ignored, a `(1)`
  counter ignored) plus a taken time within 2 seconds, an exact positive byte size, or both.
  If any candidates meet both checks, only those candidates are considered. The remaining
  candidate must be unique, and no other Takeout row may also select it. These are metadata
  checks. The match keeps the MediaStore ID and content URI on the index row.
- **When.** Matching runs on its own, in the background: right after every part is read, when the
  app starts (at most once a day), and when MediaStore reports new photos while the phone is
  charging (debounced by 10 minutes). It logs counts only.

## Every Google Photos name is a person

- Each Google Photos identity is a person in `mux` from the start, merged or not: it has a
  profile (with its photos, places and Graph sections), and it is a node on the Graph page, linked
  to the people it is photographed with. A person that is only a Google Photos name is in the
  `directory` tier like other directory people, but Graph treats it as known: it takes part in
  links and has Graph sections. Its badge is the Google Photos network's. Merging later works as
  usual.
- Their indexed display names are available in [hub search](views.md#hub-search) even before
  there is a conversation. Searching does not link identities or ask Google for people.
- **Its picture.** A person with a Google Photos name and no picture of their own gets one from
  the photos of them on this phone, so a person with any such photo never stays a letter. "No
  picture of their own" means no picture at all, or only an automatic sender logo (a BIMI logo or
  website icon on their email domain, see [people.md](people.md#person-name-and-picture)): the face
  then replaces the logo. A contact card photo, a chat photo and a choice the user pinned always
  win over it. On-device face detection
  (no recognition, no embedding) looks at the photos, and the first rule that applies picks one:
  1. **A solo photo**, one where they are the only person tagged, framed on its largest face. Up to
     four solo photos are looked at, the newest.
  2. Otherwise **the group photo with the fewest people tagged in which detection finds exactly one
     face** (the others out of the frame), framed on that face. With several faces found nothing
     is guessed, since detection alone cannot tell which face is whose. A face in a group photo
     gives at most one person a picture.
  3. Otherwise **the photo with the fewest people tagged, as a whole**: the largest square of it,
     centred on the middle of the faces found (or on the photo with none), as a photo of them.

  Ties go to the photo with the largest face found, then the newest. Group photos are looked at
  only when no solo photo has a face, up to six of them, the fewest people first. The crop is a
  square stored as the Google Photos identity's picture. Contact photos, network pictures and the
  user's own choice always win over it. The face pass runs on its own, not only after matching:
  once at each app start, after every part read and every match, and then in batches of 20 people,
  a few seconds apart, while the app is open or the phone charging, until a batch is short or sets
  no picture.
  - The [Choose photo](views.md#choose-photo) **Automatic** tile shows this picture while it is
    the person's automatic one.
  - **The choice is stable.** The same photos give the same picture on every pass; it changes only
    when the photos change or the user shuffles. The photo each picture came from is remembered
    with the Google Photos identity.
  - **Shuffle** in Choose photo (Android, where the face pass runs) drops the current Google
    Photos picture and remembers its photo as skipped for that identity. The face pass then picks
    again by the same rule from the remaining photos, within seconds. When every candidate has been
    skipped, the skips are forgotten and the cycle starts again from the best photo.
  - **Only the phone's own file.** A picture is cut only from the matched photo on this phone,
    read under the current media grant. Takeout's media is never kept (see
    [The photo index](#the-photo-index)), so there is no Takeout copy to fall back to. A photo that
    is no longer readable (deleted, or outside a selected-media grant) is skipped and the next
    candidate is tried; a person with no readable photo keeps the next picture in the order, or
    initials.
  - The crop is a 256 px square in the local blob store, never uploaded. It can always be made
    again from the phone photo.
  - Each run logs counts only: people with only a Google Photos name and no picture, how many have a
    solo photo on the phone, only group photos, or none on the phone; and how many pictures came
    from a solo photo, from one face in a group photo, or from a whole group photo.
- **Cover faces.** Google Photos shows a cover face per person; Takeout is not known to export it
  (no per-person image, no face box in the sidecars, no People folder) **[unverified until the
  next export's unknown-key counts]**.

## Photos with a person

- **On the profile**, in its Photos section, while the person has a Google Photos identity:
  **Photos with <name>**, a grid of the photos they are tagged in, newest first (at most 60, with
  **Show all** for the rest).
  Every tile opens in [the media viewer](views.md#media-viewer), including a card with no
  thumbnail. Linked MediaStore videos use a video frame for photo tiles. If the phone's thumbnail
  provider cannot supply one, mux tries the video frame extractor. A failed preview can be retried
  when the tile loads again. A matched local photo or video opens its media when readable. A Takeout entry
  without a local match opens its details and says that no matching file was found on the phone.
  An unreadable match says the local file could not be opened. Swiping moves through the strip's
  entries, including those that only have details.
  Only the selected video plays. Swiping to another item or closing the viewer stops the
  previous video. Overlay visibility is kept while swiping.
- In the rail, **Photos** appears after Graph while there are people with imported photos.
  It fills the hub beside the rail. It lists the people, including "Unnamed person #N", by photo
  count, most recent photo or name. Each row shows their picture, name, count, first and last
  dates, and top place. Tapping the name opens their [contact profile](views.md#contact-profile).
  Below each person is a preview of up to five recent photos. Tapping it opens the separate
  **Photos with <name>** timeline. Back returns to the Photos list at the same position and sort.
- **Photo timelines** group photos newest day first, with the day and place above each group and
  the other people tagged that day as small pictures. The timeline opens from the **Photos** preview,
  **See all** on the contact profile or **Photos** in the merged person's chat. It has a Back button.
  **Show more photos** loads the next batch when there are more.
  A photo on the phone loads as a MediaStore thumbnail. Each photo opens in the media viewer.
  Details show the source, capture date, place and tagged people where known. Takeout provides
  metadata, and the viewer reads the media only from the phone. Nothing is copied.
- **On a Graph link** ("How they're connected"): a `photo` link says "12 photos together" and
  shows the photos both are tagged in, the same way.

## Avatars

- For each person with a Google Photos identity, the candidates are **every photo on this phone**
  they are tagged in, group photos included: first the photos in which they are the **only**
  tagged person, then the group photos by fewest people tagged, then newest first, with how many
  people are tagged in each.
- The contact profile's [Choose photo](views.md#choose-photo) shows them, one thumbnail each, in
  its **From Google Photos** section (the first 12, then **Show all**). Picking one copies it into
  the app's cache for cropping, like a gallery pick, and runs **on-device face detection** (ML Kit
  face detection, bundled model) on it:
  - a solo photo's crop starts framed on the largest face, with a margin, as a square;
  - a group photo shows every face found as a tappable ring, since detection alone cannot tell
    which face is whose: the user taps the person's face, and the crop frames that face the same
    way, or drags the crop by hand. With exactly one face found, the crop starts framed on it.

  This is detection only: no face embedding is computed or kept and nothing is compared between
  photos. **Use photo** stores the crop as the person's own photo, which wins over every other
  picture (see [people.md](people.md#person-name-and-picture)).
- People with no photo on the phone get no candidates.
- While the person's automatic picture is a Google Photos face, the picker also offers **Shuffle**
  (see [Every Google Photos name is a person](#every-google-photos-name-is-a-person)).
- These are the user's own choices. The automatic picture (see
  [Every Google Photos name is a person](#every-google-photos-name-is-a-person)) is chosen by its
  own rule.

## Photos on the Map

- The [Map](graph.md#map) has a **Photos** icon toggle. It draws photos with an indexed place as
  small thumbnails anchored to their stored coarse location. Photos close together show up to
  three available previews and a count. A photo stack keeps its own marker at places shared
  with people (see [graph.md](graph.md#layers)). The Map includes photos from all time when its
  current profile includes Google Photos and the Graph source is on. The All view also reads
  eligible photos indexed on the phone independently of Takeout.
- The core counts photos per map cell. It sends only cells in and around the view and supplies up
  to three available previews per cell.
- Tapping a single photo or a photo stack opens its thumbnails in the Map's nonmodal bottom card.
  Tapping an available thumbnail opens that photo in the fullscreen viewer. A photo that is
  unavailable on the phone shows its date, place and people.
- **From a profile**, a "Places together" row shows 2 to 4 of its photos (opening the viewer), and
  its **On the map** opens the Map centred on that city with the Photos layer on and filtered to
  the person: a **Photos with Alice ✕** chip says so, and clearing it shows everyone's photos.
- The viewer's **Show on map** opens the Map's Photos layer centred on that photo's place.

## The phone's own photos

`mux` also indexes the photos and videos on the phone itself, whether or not Takeout is set up, so
the Map and the suggestions below cover photos Google never tagged.

- **Permissions.** The same photo access as matching (`READ_MEDIA_IMAGES`, `READ_MEDIA_VIDEO`, or
  partial access), plus `ACCESS_MEDIA_LOCATION`, without which Android strips the location from a
  photo's EXIF. They are asked together by **Match photos on this phone**.
- **What is kept**, in `most.db`, per photo: its MediaStore ID and content URI, when it was taken,
  its type, its folder (album), and its place: the gazetteer city and the location rounded to a
  hundredth of a degree (about 1 km). The precise point is read from EXIF and dropped: a kilometre
  is enough to place a photo on the map and to say two people were in the same place, and a precise
  point would say where the user lives. Nothing is copied, nothing leaves the phone, and no
  location is ever logged.
- **When.** Incrementally, on its own, whether or not Google Photos is set up: once each time the
  app starts, as soon as photo access is granted, and 30 seconds after MediaStore reports new items
  while the app runs. The app lists MediaStore, the core says which items are new, and the app reads
  the EXIF of at most 300 new photos per batch; while more remain and the app is open or the phone
  charging, the next batch follows a few seconds later, so the first full pass finishes without
  running on battery in the background (a pass that stopped carries on at the next start or
  return to the app). Photos gone from the phone leave the index. Videos are indexed with their time
  and folder only.
- **Where they were taken.** Without `ACCESS_MEDIA_LOCATION`, Android hides the location in a
  photo's EXIF. When phone photos are indexed but none has a place and that access is off, the
  Google Photos page and the Map's Photos layer say "Allow mux to read where your photos were
  taken", which asks for it (or opens the app's settings when Android no longer asks). Once it is
  granted, the pictures indexed without it are read again for their place, in batches under the
  same rules, once each: each row records whether its location was read with the access.
- **One sync per pass.** The full list of MediaStore IDs goes to the core once at the start of a
  pass; later batches read the new items from that list. A change MediaStore reports, or a new start,
  begins a new pass.
- **On the Map**, the Photos layer shows these photos too (once each: a phone photo that is also a
  Google Photos photo shows as the latter, with its people). The person filter keeps the photos the
  person is tagged in or was linked to.

### "May be in this photo"

When a phone photo was taken where and when a person is known to have been, `mux` suggests that
they may be in it. Suggestions only; nothing is linked until the user accepts.

- **Sources**, each with its own reason line:
  - the person's Google Photos photos within 3 hours and 25 km of it (another photo of the same
    moment, from Takeout): "Alice may be in this photo · you were both in Vienna on 3 Aug";
  - phone calendar events with them as an attendee whose place is in the same city and whose time
    covers the photo (an hour either side): "… · you were both at an event in Vienna on 3 Aug";
  - a location they shared in a chat, within 25 km and 2 hours either side of when it was sent:
    "… · they shared their location in Vienna on 3 Aug";
  - a live location they shared (see [location-sharing.md](location-sharing.md)), at its start and
    at its newest point, each within 25 km and an hour either side: "… · they were sharing their
    live location in Vienna on 3 Aug";
  - a Tracking flight, train, bus, hotel, car, restaurant or event they share with the user (named
    among its passengers, or one of its emails or messages came from or went to them), in one of
    its cities (the hotel's or event's address, the flight's ends) from 3 hours before it starts to
    3 hours after it ends: "… · you were on the same flight, in Lisbon on 10 Aug" (or "at the same
    hotel", "at the same event").
- **Accept** links the photo to the person: it then shows in their Photos, their timeline and the
  Map's person filter. **Not right** dismisses that pair for good. Both are kept by the person's
  identity, so they follow merges.
- They show on the person's profile as **Photos taken near Alice** (a strip to review, each with
  Accept and Not right), and in the viewer under an untagged phone photo.

## Where they probably live

For a person with no address of their own (no `lives_at` from a contact card or another source),
the photo index may say where they probably live:

- Their tagged photos are grouped into **days** (one day in one city counts once, so a single
  day's burst of photos is one day). A city qualifies when it holds at least 40% of the person's
  photo days, those days fall in at least 3 different months (or at least 2 seasons), and there are
  at least 3 of them, so one trip does not count.
- The profile shows it under About as **Probably lives in Vienna**, marked inferred, with its
  evidence: "in 18 photos on 9 days across 5 months, from your Google Photos".
- **Accept** makes it the person's city (a fact stated by the user, which shows as their city on
  the profile and on the Map); **Not right** dismisses it for that city. Both are the user's
  decisions, kept in `graph.db` by the person's identity. An inferred city never replaces an address
  from a contact card or anything else.
- It is one of the candidates for where the person lives (see
  [graph.md](graph.md#where-people-live)), likely on its own; on the [Map](graph.md#map) a likely
  place has a dashed ring around the face. Accepting it makes it certain. The Map uses the photos’
  region and country when matching the city. Conflicting location metadata for the same city
  name leaves that photo place off the Map.
- When no city qualifies, the city with the most of their photo days is a weaker candidate, **Most
  seen in**, a guess unless other sources agree.

## Later steps


Designed in, not built yet:

- **A Google Photos picture when a contact has none**: a setting (on by default) that gives a
  person with no picture at all (no identity picture, no chosen photo, only initials) their newest
  solo photo, face-cropped, as an automatic picture, never over any other picture, and never over
  the user's own choice.
- **Faces for people with no photo on the phone**: a person whose tagged photos are none of them on
  the phone could still get a picture from the export itself. The zip reader already fetches only
  the sidecars; it could also fetch, by HTTP `Range` on the central directory's offsets, just the
  media entries of that person's single-tagged photos (a few per person), crop the face on the
  device as above and drop the bytes. It needs the download's cookies, so it would run during an
  import, and it only works for `.zip` parts that answer `Range` **[unverified]**.
- **On this day**: a Graph moment "3 years ago you were in Lisbon with Alice", on the anniversary of
  a photo day with someone, shown in the person's thread and on their profile; with its own switch
  in Settings → Graph.
- **Trips**: photo clusters (consecutive days in one city away from the user's own city) confirm a
  Tracking trip on those dates or add one, marked "From your photos" (see
  [tracking.md](tracking.md)).
- **Last seen together** for Keep in touch: a photo together counts as contact in a person's
  rhythm.
- **Group events**: many co-tagged people on one day (five or more in a day's photos) as one
  event, "Ana's wedding · 42 photos with 18 people".
- **Search**: hub search has no search of phone photos; "photos with Alice in Vienna" waits for it.

## Settings

Settings → Import → **Google Photos** is a simple status page.

**Before Setup** (no stored sign-in, no index, no export email and no part yet) it shows the
"What this does" explanation, **Set up** for the guided flow, and **Import an export file…**
for an existing Takeout archive.

**After Setup** it shows only:

- **Status**: "8,412 photos · 96 people · 41 places", the last import, and when the next export is
  expected (a month after the newest export email, else a month after Setup; not shown when signed
  out); while an import runs, its progress bar and line ("Part 2 of 6 · 1.4 of 50 GB · 1,240
  photos", "Waiting for Wi-Fi · …") with **Stop**. An export that could not start by itself (its
  page listed no part links) has a row with **Download**. An export interrupted by an app restart
  that cannot resume by itself has a **Resume** row.
- **Google account**: "Sign-in saved until 24 Nov 2027", the account's address and **Sign out**,
  or "Signed out" with **Set up**. An unfinished export waiting for sign-in has its own row in
  **Status**, with the export date and **Sign in again** (see
  [The stored Google session](#the-stored-google-session)). When the schedule has ended, a card
  above says so with **Set up** and **Dismiss**.
- **Name people** (see [People without a name](#people-without-a-name)).
- **Forget Google Photos data**, which asks first and deletes the photo index, the part progress,
  the stored sign-in and every Google Photos identity's provenance, so identities nobody merged
  disappear; and the privacy note: "mux reads only the photos' details (when, the city, the names
  you gave). It never copies or uploads a photo, and downloads are read as they arrive, never
  saved."
- **Advanced**, collapsed, at the bottom: **Wi-Fi only** (on); **Parts at once** (3; tapping cycles
  1, 2, 3); the watched folder with **Watch a
  folder for exports** or **Change**, **Import now**, **Stop watching**, **Import an export
  file…**, and **Delete after reading** (off); the phone's indexed photos and the photo-location
  prompt; **Match photos now**, with how many exported photos are on the phone; and the latest
  parts' lines with their errors.

## Incremental exports

- A later "only new and updated items" export is read like the first. Each photo is keyed as
  above, so a photo seen again replaces its row: its people and place become the new ones, which is
  how a name added in Google Photos arrives.
- Reading the same part again changes nothing: the rows and tags written are the same.
- A photo deleted in Google Photos is not in a later export and stays in the index until
  **Forget**, because "new and updated" exports do not list deletions. Nothing treats a photo
  missing from a later export as deleted: a part only adds and updates rows.

## Tests

Go tests build small `.tgz` and `.zip` archives in memory with fictional sidecars (Alice, Bob,
places such as Vienna and Lisbon) and dummy media entries, and check:

- that media bytes are skipped (a reader that fails when a media entry is read);
- people, co-occurrence and place extraction;
- that importing the same archive twice, and an overlapping "new and updated" archive, changes
  nothing beyond the update;
- truncated sidecar names and the `.supplemental-metadata` variants;
- multi-part exports, with a sidecar and its media in different parts;
- streamed zips with data descriptors;
- precision mode, against a fake server that serves a generated zip with incompressible media: the
  bytes fetched are under 5% of the part and the index is the same as streaming it; a part with
  more than 65,535 entries and a ZIP64 end record; a server without `Range` falls back to the
  stream; a part stopped half-way resumes from its stored offset and fetches less, with no
  duplicate rows; a session that lapses part-way ends it waiting for a new sign-in; ZIP64 sizes and
  offsets in a central record; and how nearby sidecars share requests;
- the download path against local fake HTTP servers that require a cookie: a cut resumed by
  `Range`, a body that goes quiet mid-way without closing (dropped by the idle watchdog and resumed
  by `Range`), a change of network mid-body (resumed at once by `Range`), a captured address that
  expires mid-part (resumed through the part's own link with its `Range`), three parts downloaded
  side by side, each cut and resumed by `Range` on its own, Parts at once set to 1 reading one part
  after another, and one part's refused sign-in pausing the export's other parts, a server that ignores `Range` (the part starts again), expired links (404 and 410), a
  part that keeps failing while the next part still works, Stop and start again, Wi-Fi lost
  mid-part with Wi-Fi only on, and an app restart mid-part, each with no duplicate rows; and that
  the download writes no file;
- the current email's structure (a Manage page behind the account chooser, the "until" date, no
  part links), with fictional IDs;
- that Google Photos identities only ever appear in suggestions and never auto-merge by name;
- surviving a restart, with a fake server and a fake secret store: a core stopped mid-part and a new
  core on the same store and secret store resume a `.zip` part with `Range` from the stored offset,
  with no duplicate rows; the cookies never appear in the database; they are deleted when the queue
  finishes, on Stop, on Forget and once the links expire.

Go tests of [the stored Google session](#the-stored-google-session), against a fake Google that
serves a Manage page, part downloads and a re-authentication redirect, with the encrypted secret
store: the session ends a year after Setup (a later sign-in keeps the date) and leaves the "schedule
ended" notice; Sign out and Forget delete it; a new export email with a working session downloads
every part with no tap, once; a refused session puts the account in "needs sign-in" without
queueing anything, and a new sign-in replaces the session, clears the state and downloads the
export; an export whose links expire while it waits clears the state.

Kotlin unit tests check the Setup wizard's steps (what this does, then the permissions in order,
each with what skipping it limits, then the browser), the page before and after Setup, the next
export's expected date, the account's sign-in state, Setup's automation against a fake Takeout-like page (every step filled in
and the export created; every 2 months when monthly is missing; a missing step stops it before
Create export, with the steps left listed; a click that does not take stops it; an empty page is
never clicked), Setup's panel in each phase, and the [Takeout browser](#the-takeout-browser)'s panel as a pure function of
its state (the steps of each state, the hand-over label, the safe-to-close condition, the Cancel
wording, an export of 120 parts), merging part links read in pages, the setup steps' wording, the
overall progress line, and the [import notification](#the-import-notification)'s
text, progress and state for each part state.
