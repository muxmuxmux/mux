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

1. **The email.** Takeout's "Your Google data is ready" email (from `noreply@google.com`, one per
   export, with one download link per part and the date the links stop working) reaches `most`
   through the Gmail account it already syncs. The core recognises it by its sender and subject and
   reads the part links and the expiry date from its text (**[unverified]**: the exact wording; only
   English is read for now).
2. **The card.** Settings → People & contacts → **Google Photos** then shows a card: "Google Photos
   export ready · 6 parts · links expire 1 Dec", with **Download in most**. An export whose links
   have expired says so ("Links expired on 1 Dec; ask Takeout for a new export") and offers nothing.
   Exports whose parts are all read show as done.
3. **Sign-in, in plain words.** Tapping **Download in most** first explains, before anything opens:
   "Takeout's links need you to be signed in to Google. most opens Google's own page in an in-app
   browser; you sign in there. While the download runs, most holds that browser's Google cookies in
   memory to fetch the files. They are a full sign-in to your Google account, so most never saves
   them, never logs them, and forgets them when the download ends or the app stops. You may need to
   sign in again for each monthly export." with **Continue** and **Cancel**.
4. **The in-app browser.** **Continue** opens a WebView on the export's first link (Takeout's
   download page). The user signs in there. Google may refuse to sign in inside an embedded browser
   ("This browser or app may not be secure") **[unverified]**; the browser then says so and points
   to the [fallback](#fallback-a-watched-folder-and-a-file-picker).
5. **Capturing the download.** When Google starts a part's download, the WebView's download
   listener hands `most` the part's final URL, its file name and size, and the browser's user agent;
   the app reads the WebView's cookies for that URL and for `google.com`, and passes all of it to the
   core (`gphotos.download`). The WebView itself downloads nothing. The app then loads the export's
   next part link in the same WebView, so one sign-in captures every part; the user can also tap
   each part on Takeout's page.
6. **Streaming in the core.** The core fetches the URL with Go's HTTP client, the cookies and the
   user agent, and pipes the body straight into the archive reader (see [Streaming](#streaming)).
   Nothing touches the disk; memory stays bounded by the reader's buffers. The cookies live only in
   that download job's memory and are dropped when the job ends, fails or is cancelled; they are
   never written to the store, the log, a crash report or an error message. Download URLs are not
   logged either, because they carry tokens.

**Wi-Fi only.** A setting, on by default: downloads run only on an unmetered network. On a metered
network a running download pauses ("Waiting for Wi-Fi") and resumes when the phone is back on
Wi-Fi. The app tells the core whenever the network changes.

**Resuming.** The core keeps each part's progress (bytes read, sidecars read, its state). A
connection that breaks is retried with backoff (5 s, 15 s, 45 s, 2 min, 5 min, then the part fails
until the user taps **Retry**). When the server answered the first request with
`Accept-Ranges: bytes`, a retry asks for the rest with an HTTP `Range` request and the stream
continues where it stopped; otherwise the part starts again from the beginning, which is safe
because reading is idempotent (see [Incremental exports](#incremental-exports)). Whether Takeout's
download URLs honour `Range` is **[unverified]**. Cookies are needed for a resume too: after the app
stops, an unfinished part waits for the user to sign in again.

**Expiry.** Takeout's links work for about a week **[unverified]**; the card shows the date the
email gives. A new monthly email starts the same flow for that export.

### Fallback: a watched folder and a file picker

For when the in-app sign-in is refused, or the user prefers to download in a browser:

- **Watched folder.** **Watch a folder for exports** opens Android's folder picker (the Storage
  Access Framework, as for [Quick Share arrivals](nearby-share.md#the-files-a-folder-grant)), opened
  at `Download/`. Android 11 and later refuse the root of `Download/` itself, so the user picks a
  folder inside it, for example a `Download/Takeout` folder they save exports to. `most` keeps a
  persisted read grant (and a write grant, used only to delete a part when the user turned that on).
  Archives that appear there (`takeout-*.zip` and `takeout-*.tgz`, including multi-part names such as
  `takeout-20261124T010203Z-001.zip`) are read automatically: at start, on resume, when MediaStore
  reports a change, and every 15 minutes while the service runs. A file still being written (its
  size changed since the last look, or a `.crdownload`, `.part` or `.tmp` name) waits for the next
  look.
- **File picker.** **Import an export file…** picks one archive part with the system file picker.
  It is read in place, through the file's descriptor, not copied.
- Either way, a part read before (the same name and size) is not read again unless its earlier read
  failed or stopped half-way.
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
- **Taken time**, the title, and the media file's **size** once its entry has been seen.
- **Place**: the city from the on-device [gazetteer](graph.md#the-gazetteer), the nearest place
  within 50 km of the photo's location, with its region and country, and the location rounded to a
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
  Graph is on (see [graph.md](graph.md#from-google-photos)); the suggestion card shows "In 34 of your
  photos".

### People without a name

- Takeout does not seem to export unnamed face groups at all: no cluster ID, no bounding box, no
  trace in `people[]` **[unverified until the user's own export confirms it]**. If the real export
  does carry a stable ID for unnamed groups, they become "Google Photos person #N" identities with
  their photos, places and co-tags, and the contact profile gains **Name this person** and **Link to
  contact** (a manual merge). Until then nothing is built for them.
- **The workaround** needs nothing new: name the face group in Google Photos (Google Photos →
  Collections → People, tap a face, **Add a name**). The next monthly "new and updated" export
  carries the name in every photo of that group, and the person arrives as above.
- **A decision for the user: on-device face recognition.** The only other way to get unnamed people
  is for `most` to recognise faces itself. That is **not built**, and needs the user's explicit
  decision:
  - *Approach*: an on-device face model (for example a MobileFaceNet-class embedding model through
    TensorFlow Lite) runs over the photos on the phone, turns each face into an embedding vector,
    and clusters the vectors; each cluster is a "Photos person #N" the user names or links.
    Embeddings would be stored only in `most`'s own database, never uploaded or synced, and deleted
    with **Forget Google Photos data**.
  - *Cost*: reading and decoding every photo on the phone (tens of thousands, hours of CPU on the
    first run, done only while charging), a model of a few MB in the app, and a few KB of embeddings
    per face.
  - *Accuracy*: open models do well on clear frontal faces and poorly on children (faces change
    year to year), profiles, low light and small faces; clusters would split and merge wrongly and
    need correcting by hand, which Google's own groups already are.
  - *Privacy*: face embeddings are biometric data (GDPR Article 9 and similar laws treat them as a
    special category). They identify people who never agreed to it, and they would sit on a phone
    that also holds the user's chats. Face **detection** (finding where a face is, for cropping an
    avatar; see [Avatars](#avatars)) is not recognition and keeps nothing; recognition does.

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
- **Use a Google Photos picture when a contact has none** (a setting, on by default): a person with
  no picture at all (no identity picture, no chosen photo, only initials) gets the newest solo
  photo, face-cropped, as an automatic picture. It is never used when any other picture exists, and
  a choice the user makes always wins.
- People with no solo photo on the phone get no candidates.

## Later steps

Designed in, not built yet:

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
- the status: last import, photos read, people found, and each part's progress or error with
  **Retry**;
- **Wi-Fi only** (on);
- the watched folder with **Watch a folder for exports** or **Change folder**, **Import now** (looks
  at the folder now), **Import an export file…**, and **Delete after reading** (off);
- **Match photos on this phone** and **Use a Google Photos picture when a contact has none**;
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
- the download path against a local fake HTTP server that requires a cookie and honours `Range`,
  with a connection cut half-way, and that the download writes no file;
- that Google Photos identities only ever appear in suggestions and never auto-merge by name.
