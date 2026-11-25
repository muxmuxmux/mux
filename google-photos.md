# Google Photos

`most` reads the user's Google Photos library **metadata** from Google Takeout exports: when each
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

The user has a **scheduled export**: Google Photos only, every month for a year, the first one
complete and the rest "only new and updated items". Takeout emails a download link for each export.
Archives can be `.zip` or `.tgz`, split into parts of a chosen size (1, 2, 4, 10 or 50 GB). The user
picked `.zip` in 2 GB parts; `.tgz` is recommended (see [Streaming](#streaming)), and both are read.

## What an export holds

Each photo or video in the archive (`Takeout/Google Photos/<album or "Photos from 2019">/…`) has a
JSON **sidecar** beside it. The fields `most` reads:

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

## Getting the archives

### In the app: download and read in one stream

The main path. Nothing is saved on the phone: each part is downloaded by the core and read as it
arrives.

1. **The email.** Takeout's "Your Google data is ready to download" email (from
   `noreply@google.com`, one per export) reaches `most` through the Gmail account it already syncs.
   On the user's export it links only the export's **Manage** page,
   `https://takeout.google.com/manage/archive/<archive ID>`, wrapped in Google's account chooser
   (`accounts.google.com/AccountChooser?continue=<that page>`), says "You can download your files
   until <date>", and names the products ("Google Photos"). It lists no part links and no part
   count. The core recognises it by its sender, its subject and that link, and reads the date. An
   email that does list part download links (`takeout.google.com/…download?j=<job>&i=<part>`),
   as older exports did, is read the same way, with one link per part. The "scheduled" and "has
   started" emails are not exports ready to download. Only English is read for now. A message that
   failed DMARC is ignored, and only links on `takeout.google.com` are ever opened.
2. **The card.** Settings → People & contacts → **Google Photos** then shows a card: "Google Photos
   export ready · links expire 2 Dec" (with "· 6 parts" when the email lists them, and "· 2 parts
   read" once some are read), with **Download in most**. An export whose links have expired says so
   ("Links expired on 2 Dec; ask Takeout for a new export") and offers nothing. Exports whose listed
   parts are all read show as done.
   **Tapping the email's own links** (Manage, or a part's Download link) opens the same Takeout
   browser as **Download in most**, not the ordinary link browser.
3. **Sign-in, in plain words.** Tapping **Download in most** first explains, before anything opens:
   "Takeout's links need you to be signed in to Google. most opens Google's own page in an in-app
   browser; you sign in there. While the download runs, most holds that browser's Google cookies in
   memory to fetch the files. They are a full sign-in to your Google account, so most never saves
   them, never logs them, and forgets them when the download ends or the app stops. You may need to
   sign in again for each monthly export." with **Continue** and **Cancel**.
4. **The in-app browser.** **Continue** opens a full-screen WebView (edge to edge, padded for the
   system bars and the keyboard, so the password field stays visible; turning the phone keeps the
   page and the downloads) on Google's account chooser, continuing to the export's Manage page (or
   its first part link): the export belongs to one Google account, and the user may be signed in
   to several, so the user picks it. The user signs in there, and taps **Download** on each part; Takeout asks for the
   password again before a download, which happens in the same WebView. Google may refuse to sign
   in inside an embedded browser ("This browser or app may not be secure", or a
   `disallowed_useragent` page) **[unverified]**; the browser then says so and points to the
   [fallback](#fallback-a-watched-folder-and-a-file-picker). The browser shows each part of the
   export as the core reads it: its state, megabytes read and photos read.
5. **Confirming the account.** Captured cookies are never used on their own: before the first
   part is handed over, a dialog names the Google account the page is signed in with (its name and
   address as Google's page shows them, on screen only, never logged), with **Confirm**,
   **Cancel** and **Pick another** (back to the account chooser). The account's index (`/u/N/` or
   `authuser=N`) rides on the download URLs and on going back to the export's page. A download that
   answers with a sign-in page, 401 or 403 says "Google asked to sign in again, or this export
   belongs to a different Google account; open the export in most and pick another account".
6. **Capturing the download.** When Google starts a part's download, the WebView's download
   listener hands `most` the part's final URL, its file name and size (when known), and the
   browser's user agent; the app reads the WebView's cookies for that URL and for Google's hosts,
   and passes all of it to the core (`gphotos.download`). The WebView itself downloads nothing. The
   part's index is the link's `i` parameter, else the name's `-001` counter. With a Manage page, the
   browser then goes back to it for the next **Download**; with part links, it loads the next link,
   so one sign-in captures every part. A part already handed over is not handed over twice. When
   the browser closes, its Google cookies are expired, so the sign-in is not kept in the WebView's
   own cookie store either. Whether the core's own request for a captured URL is accepted, or
   Google wants it made by the browser that asked, is **[unverified]** until the user's first
   download.
7. **Streaming in the core.** The core fetches the URL with Go's HTTP client, the cookies and the
   user agent, and pipes the body straight into the archive reader (see [Streaming](#streaming)).
   Nothing touches the disk; memory stays bounded by the reader's buffers. The cookies live only in
   that download job's memory and are dropped when the job ends, fails or is cancelled; they are
   never written to the store, the log, a crash report or an error message. Download URLs are not
   logged either, because they carry tokens.

### In the email's conversation

The export email's own conversation is where the import is started, without going to Settings. It
is a shortcut to the same state as the Settings card, not a second import:

- **The hub row.** The email's thread carries a small chip: "Export ready" while it can be
  downloaded, "Importing" while a part is read, "Imported" once done, "Expired" after its links
  stop working, and "Needs attention" when a part failed or needs a new sign-in.
- **The import bar.** Opening the conversation shows the email as usual, with a bar pinned at its
  top in the style of Tracking's floating status card:
  - before downloading: "Google Photos export · 6 parts · expires 2 Dec" (the part count only when
    the email lists the parts), with **Download in most**, which opens the same sign-in step and
    Takeout browser as the Settings card;
  - while downloading: one line per part ("Part 1 · reading 34% · 1,240 photos", "Part 2 · Waiting
    for Wi-Fi"), and **Stop**;
  - after: "Imported · 8,412 photos · 96 people · 41 places" (from the whole photo index), with
    **Google Photos settings**, which opens Settings → People & contacts → Google Photos;
  - on errors: the part's error with **Retry**, which opens the Takeout browser again; after the
    links expire, "Links expired — request a new export" and nothing to tap.
- Every later monthly export email gets its own bar the same way. A notification when an export
  is ready ("Google Photos export ready — tap to import") is not built yet.

**Wi-Fi only.** A setting, on by default: downloads run only on an unmetered network. On a metered
network a running download pauses ("Waiting for Wi-Fi") and resumes when the phone is back on
Wi-Fi. The app tells the core whenever the network changes.

**Resuming.** The core keeps each part's progress (bytes read, sidecars read, its state). A
connection that breaks is retried with backoff (5 s, 15 s, 45 s, 2 min, 5 min); after that the part
fails, and **Download in most** on the export's card hands it over again. When the server answered the first request with
`Accept-Ranges: bytes`, a retry asks for the rest with an HTTP `Range` request and the stream
continues where it stopped; otherwise the part starts again from the beginning, which is safe
because reading is idempotent (see [Incremental exports](#incremental-exports)). Whether Takeout's
download URLs honour `Range` is **[unverified]**. Cookies are needed for a resume too: after the app
stops, an unfinished part waits for the user to sign in again.

**Stop, and the app stopping.** **Stop** ends the part being read; it waits as "Stopped" until it
is handed over again. When the app stops mid-part, the next start marks a downloaded part "Stopped
when the app closed; open the export in most again to continue" (its cookies are gone), and a
folder part is read again at the next look. Reading a part again from the start writes no duplicate
rows. A part handed over without a size takes the server's length, and is the same part when
handed over again.

**The log.** Each part read writes one line: its origin, index, state, bytes read and size,
attempts, and the counts (sidecars, new, updated, unchanged, skipped, people, with a place), never a
name, a URL or a cookie.

**Expiry.** The email says until when the files can be downloaded (a week on the user's export);
the card shows that date. A new monthly email starts the same flow for that export.

### Fallback: a watched folder and a file picker

For when the in-app sign-in is refused, or the user prefers to download in a browser:

- **Watched folder.** **Watch a folder for exports** opens Android's folder picker (the Storage
  Access Framework, as for [Quick Share arrivals](nearby-share.md#the-files-a-folder-grant)), opened
  at `Download/`. Android 11 and later refuse the root of `Download/` itself, so the user picks a
  folder inside it, for example a `Download/Takeout` folder they save exports to. `most` keeps a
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
- **Errors say what failed**: "This file isn't a Takeout zip or tgz", "Android didn't give most
  access to this folder — pick it again", or "The file couldn't be read: <reason>".
- Either way, a part read before (the same name and size) is not read again unless it stopped
  half-way. A part that failed, to open or to read, is not tried again on every look: it is tried
  again once its size or change time differs, or when the user taps **Import now**. Its error shows
  once in the status.
- **Delete after reading** (off by default): once a part is read in full, `most` deletes the file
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
  than spilling to a temporary file. This is the other reason `.tgz` is recommended.
- Memory is bounded: one sidecar at a time, plus the names and sizes of the part's media entries
  (to pair them with sidecars) and the part's pending changes, written every 500 sidecars.
- A sidecar that is not valid JSON, or not a photo sidecar, is skipped and counted. A part that ends
  early (a truncated download) keeps everything read so far and is retried.

## The photo index

Everything `most` keeps is in `most.db` (see [data-model.md](data-model.md#google-photos)), one row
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
  Collections → People, tap a face, **Add a name**): the next monthly "new and updated" export
  carries the name in every photo of that group, and the person arrives as above.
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

Many of the exported photos are also on the phone (the camera roll). Matching them lets `most` show
them and crop avatars from them.

- **Opt-in.** **Match photos on this phone** asks for `READ_MEDIA_IMAGES` (Android 13+;
  `READ_EXTERNAL_STORAGE` before). Without it nothing is matched and everything that needs a local
  file is skipped.
- **Matching.** The app reads MediaStore's images (ID, display name, size, date taken) and the core
  matches each to an index row: the same file name (case ignored, a `(1)` counter ignored) and a
  taken time within 2 seconds, or the same name and the same size. A name with several candidates
  matches none. The match keeps the MediaStore ID and content URI on the index row; it is redone
  after each import and when the app starts, at most once a day.

## Avatars

- For each person with a Google Photos identity, the candidates are the photos **on this phone** in
  which that person is the **only** tagged person, newest first (at most 12).
- The contact profile's [Choose photo](views.md#choose-photo) shows them under **From Google
  Photos**. Picking one crops it to the face found by **on-device face detection** (ML Kit face
  detection, bundled model): the largest face, with a margin, as a square. This is detection only:
  no face embedding is computed or kept and nothing is compared between photos. The crop screen
  opens with that square so the user can adjust it; **Use photo** stores it as the person's own photo.
  The photo is copied into the app's cache for cropping, like a gallery pick.
- People with no solo photo on the phone get no candidates.

## Later steps

Designed in, not built yet:

- **A Google Photos picture when a contact has none**: a setting (on by default) that gives a
  person with no picture at all (no identity picture, no chosen photo, only initials) their newest
  solo photo, face-cropped, as an automatic picture, never over any other picture, and never over
  the user's own choice.
- **Photos with <name>**: a strip of the person's local photos on the profile, opening each in the
  phone's gallery.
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

Settings → People & contacts → **Google Photos**:

- the export card, when an export email is waiting (see [above](#in-the-app-download-and-read-in-one-stream));
- the status: last import, photos read, people found, and each part's progress or error, with
  **Stop** while one is read;
- **Wi-Fi only** (on);
- the watched folder with **Watch a folder for exports** or **Change**, **Import now** (looks at
  the folder now), **Stop watching**, **Import an export file…**, and **Delete after reading** (off);
- **Match photos on this phone**, with how many exported photos are on the phone;
- **Forget Google Photos data**, which asks first and deletes the photo index, the part progress
  and every Google Photos identity's provenance, so identities nobody merged disappear;
- the privacy note: "most reads only the photos' details (when, the city, the names you gave). It
  never copies or uploads a photo, and downloads are read as they arrive, never saved."

## Incremental exports

- A monthly "only new and updated items" export is read like the first. Each photo is keyed as
  above, so a photo seen again replaces its row: its people and place become the new ones, which is
  how a name added in Google Photos arrives.
- Reading the same part again changes nothing: the rows and tags written are the same.
- A photo deleted in Google Photos is not in a later export and stays in the index until
  **Forget**, because "new and updated" exports do not list deletions.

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
- the download path against local fake HTTP servers that require a cookie: a cut resumed by
  `Range`, a server that ignores `Range` (the part starts again), expired links (404 and 410), a
  part that keeps failing while the next part still works, Stop and start again, Wi-Fi lost
  mid-part with Wi-Fi only on, and an app restart mid-part, each with no duplicate rows; and that
  the download writes no file;
- the current email's structure (a Manage page behind the account chooser, the "until" date, no
  part links), with fictional IDs;
- that Google Photos identities only ever appear in suggestions and never auto-merge by name.
