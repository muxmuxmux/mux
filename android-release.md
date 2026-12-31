# mux Android release staging

Distribute the production-signed arm64 APK and its AGPL Corresponding Source
through the public muxmuxmux/mux release. Keep the application ID
`io.most.app`. Choose a version code above the previously distributed codes
and verify the version name against the release. Check the app signing
certificate against an independent trusted record, such as Play Console's app
integrity page or the public certificate for the approved production signer.

## Routine handset upgrades

Use an in-place update for a verified compatible release. From the two exact signed
revisions, confirm that the Store and Graph migration definitions and SQLite
dependencies match. Verify that both builds have the same offline schema fingerprints
at the Store and Graph versions currently installed. Verify the installed APK and
existing rollback APK, and confirm the candidate APK's digest, application ID,
approved signer, release version and advancing version code.

The release owner uses the existing authenticated handset route and exclusive
release slot. Check for calls, active archive or backup work, and outbound writes
that cannot safely survive a restart. Confirm Package Manager has no competing
session. Give and record actual notice for the exact version and APK before
the install can restart Mux. Recheck the target and live cutover conditions
immediately before streaming the APK into Package Manager.

```sh
adb -s "$MUX_HANDSET_SERIAL" install -r --streaming "$MUX_VERIFIED_APK"
```

Package Manager replaces the app in place and keeps its data.
[ADB installation options](https://developer.android.com/tools/adb#pm)

Leave the Store, Graph, settings and attachments in place and
reuse the existing rollback APK. Routine installation needs no fresh backup, cold
copy or separate force-stop. Read back the installed APK digest and version, Core
startup, Store and Graph versions, bridge and mail identities and readiness, and
app roles that were already held. Record the actual install mode, notice, and
verification result. If the install result is ambiguous, check the installed package
before retrying.

If schema or SQLite compatibility cannot be established, keep the verified package
staged and report the specific difference. A transition that needs a protected
cutover requires authorization for its snapshot before that cutover can proceed.

### Managed updates from the public build

A public Direct build can report the checks for a routine managed update only after its
owner enrolls their update computer in Settings → About → Managed updates over ADB. The
app stores one revocable computer public key on that handset. GitHub updates continue
by default. Enrollment is off until the owner explicitly enables it. Another handset
can use GitHub updates without enrollment, managed ADB, or release backups.

To start from an older developer or public build without this proof, qualify a strictly
newer proof-capable public build on a disposable device. The owner can then install it
through the existing GitHub flow and enroll the computer on the new build. The developer
to public switch remains explicit. A managed developer-to-public transition requires its
separately verified developer procedure and postflight support. An equal version code
is never eligible. Once on an enrolled and tested public build, the owner can use either route.

The operator uses the existing authenticated ADB route. It verifies exact installed and
candidate APKs, advancing version codes, approved signer, offline Store and Graph schemas
and bridge and SQLite dependency compatibility, restorable APK custody, calls, active
export activities and jobs, roles, and Package Manager sessions. The app performs its
live schema, unsettled outbound, archive, backup, and identity checks locally. It reports
only bounded aggregate results after authenticating a fresh, single-use request from the
enrolled computer. Device and account data, log text, and identifier hashes stay in the app.

Prepare the candidate in a verified owned Package Manager session and record the usual
restart notice. Obtain a short-lived grant immediately before commit. App and operator
serialize this step with GitHub self-installation. The app keeps a temporary local
baseline for exactly that replacement to check the same configured and previously
connected bridge and mail identities after the new process starts. A missing, stale,
busy, incompatible or unreadable proof holds the managed route. The app does not offer
a snapshot or a migration override. Keep the existing developer and protected procedures
for the builds and operations they cover. Qualify public-build checks against the signed
non-debuggable package and Android target before enabling the route in the release operator.
[Protocol and operator contract](out/scripts/release-handset/managed-cutover-protocol.md).

## Protected handset upgrades

Foreground use does not defer a coordinated install. Preserve existing checks for active
calls, archive or backup activity, and outbound work that cannot safely survive a restart.
Pending first-party Mux direct text can stay queued through the install if the installed and
candidate builds preserve the same peer route, message ID, wire content, and recipient-side
receipt deduplication. A repeated message ID with the same content returns the existing receipt.

At the final pre-stop check, reconcile the whole outbound count with the read-only
[replay probe](out/scripts/release-handset/MuxReplayQueue.java). Only matching fingerprints
for exact pending text rows on a first-party direct route are eligible. A queued attachment
without verified blob custody or a provider attempt still requires the original protection.
Keep the verified rollback APK and an intact cold snapshot. Record the fingerprints privately,
verify the exact rows on the cold Store and both migration passes, and read them back after
launch. A pending row may advance through a normal acknowledgement. The install leaves the
queue and delivery state to Mux.

## Public APK staging

Prepare a flat ZIP of the exact integrated, branded source tree in a private
location. If exporting from Git, export a tree object (`commit^{tree}`) to
avoid embedding the private commit ID. Review the complete distributable
snapshot for private material and confirm it includes the Corresponding
Source, licenses, build scripts and required dependency source or access to
the exact sources. Record the approved ZIP's SHA-256 through the release
review. Publish that reviewed snapshot as a release asset. Keep private Git
objects, tags, refs and history out of the public repository.

Run the staging tool with Python 3 and Android SDK Build Tools available.
Choose a fresh staging directory outside the private checkout.

```sh
python3 out/scripts/mux-apk.py build \
  --source /path/to/mux-source.zip --source-sha256 "$REVIEWED_SOURCE_SHA256" \
  --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" \
  --build-tools "$ANDROID_BUILD_TOOLS" --stage /path/to/new-staging-directory
```

The tool builds from the reviewed ZIP in an isolated directory. It runs the
full project checks before assembling an unsigned release APK. APK staging
rejects bundled GGUF model weights. Builds with the pinned local runtime
can offer Granite through Mux AI's provider list. Choosing Granite and
downloading its model are explicit user actions. An existing verified
download can be reused after selection.

Use the approved external signing process to produce a separate signed APK. When
signing locally, align before signing and keep signing credentials in the
external signer. Use the app signing certificate fingerprint for verification
when Play performs signing. Android updates require a compatible signing
lineage with the installed app, including for existing debug installs.

```sh
python3 out/scripts/mux-apk.py verify \
  --source /path/to/mux-source.zip --source-sha256 "$REVIEWED_SOURCE_SHA256" \
  --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" \
  --build-tools "$ANDROID_BUILD_TOOLS" --stage /path/to/new-staging-directory \
  --apk /path/to/mux.apk --cert-sha256 "$APP_SIGNING_CERT_SHA256"
```

Use the same trusted staging directory for both commands. Verification
checks the staged build record, APK contents, signature, certificate and
version and prints digests for the signed APK and approved source ZIP.
An external signer must preserve the unsigned APK payload. A Play-generated
APK built independently from an App Bundle needs separate provenance
verification. Release staging performs no uploads.

## Baseline Profile

The app ships a Baseline Profile (`android/src/main/baseline-prof.txt`), which
`androidx.profileinstaller` installs, so the code that starts mux and draws the hub and Settings is
compiled ahead of time. ART applies it to non-debuggable builds only.

Generate it on an emulator, never on a phone that holds real accounts. The generator installs a
separate package, `io.most.app.benchmark`: the release build with its own data, signed with the
debug key. It never replaces or reads the installed `io.most.app`. Its journeys need no account and
no data. They set up an empty library, then open the hub, Settings, Developer and Performance &
battery, and send nothing.

1. Build `libmost.so` (`scripts/build-core-android.sh`) and boot an API 33 or later arm64 emulator
   with no accounts.
2. Run `./gradlew -PmuxBaselineProfile :baselineprofile:connectedBenchmarkAndroidTest`.
3. Copy `baselineprofile/build/outputs/connected_android_test_additional_output/benchmark/connected/<device>/BaselineProfileGenerator_generate-startup-prof.txt`
   (the journeys run as a startup profile, so this is the file the run pulls; its rules are
   Baseline Profile rules) to `android/src/main/baseline-prof.txt` and commit it.

Without `-PmuxBaselineProfile` the generator module is not part of the build.

## Play internal testing

The Play edition uses `-PmuxPlay=true` and application ID `app.getmux`. It
targets Android API 36 and produces a release App Bundle with
`:android:bundleRelease`. The sideload and F-Droid editions use `io.most.app`.

The Play edition keeps Android call-log access, for mux as the default phone app with its call
history, and full-screen incoming-call notifications, as a calling app. Both rely on the
approved Play Console permission declarations. On Android versions requiring exact-alarm access,
users can grant it through Android settings. Until then, mux uses the existing inexact alarm
fallback.

Pass the approved version code as `-PmuxPlayVersionCode=<code>`. Use a code
above the codes already uploaded for this package.
Verify the exact bundle and the generated APKs before upload, including the
merged permissions, target SDK, arm64 libraries, and 16 KiB ZIP and ELF
alignment. Review foreground service and media-access declarations against the
features in the bundle. Use the mux upload certificate for the AAB and the
mux app signing certificate for Play-delivered APKs. Keep the beta on Play's
Internal testing track with the selected family tester list. Developer policy
and export declarations require the account owner's review.


## Direct signing key

Direct `io.most.app` APKs are signed with the `mux-direct` key, `MUX_DIRECT_CERT_SHA256`
`2a03a6b9b0db31d7cbbc2d384ae7643d63c03f1be34635d322de0298b2176db3`. A v3 signing-certificate
lineage rotates from the earlier development certificate
(`313ba133c565062a4151a30a03c074a3f78d95b3ea11a4ce1148579db288badc`) for API 28 and later, so
installs signed with it upgrade in place. The lineage grants installed-data access and no rollback.
Public downloads and their update feed carry only the non-debuggable release variant. A
debuggable Direct build signed by the approved current certificate may read that feed. Installing
a newer public GitHub package from the app requires an explicit tap and Android confirmation.
Android retains app data on compatible replacements. Protected snapshots and the developer
preflight read private app state through `run-as`, which Android allows only for debuggable
builds. Public builds require the app-owned routine proof described above for a managed
update. Keep the explicit developer-to-public switch and the debuggable protected route.

## Version codes

`out/app/android/release-version.properties` holds the current public release's
`versionCode` and `versionName`:

```properties
versionCode=2026120200
versionName=1.0.0
```

Every Android build, debug and release, takes its version code and name from this file. The
`muxReleaseVersionCode` and `muxReleaseVersionName` Gradle properties still override it, and the
Play and coordinated version code checks still apply. Version codes are `yyyymmddNN`: the release
date and a two-digit sequence number, strictly increasing. The release owner bumps the file in each
release commit. A locally staged developer build can reach the handset before its public counterpart.
Compare the verified candidate against the actual installed code immediately before an ordinary
update. In-app GitHub updates and ordinary managed ADB upgrades require a strictly newer code.

## Update feed

The direct edition's in-app updater (see [Direct Android updates](apps.md#direct-android-updates))
reads the release's `release-manifest.json`. Its stable fields are `version` (`x.y.z`),
`androidVersionCode` (an integer), `androidPackage` (`io.most.app`), `androidVariant` (`release`),
`androidSigningCertSha256` (the lowercase hex SHA-256 of the signing certificate), and `assets`, an
object from file name to lowercase hex SHA-256. The Android asset is always
`mux-android-arm64.apk`, next to `mux-source.zip`, `SHA256SUMS` and `release-manifest.json`.
Consumers ignore unknown fields. Keep these fields and names stable; a release whose manifest
names another package, variant or certificate, or lacks the APK's digest, offers no update.

Automatic installs need the released APK's target SDK to meet Android's floor for silent
self-updates (see [Direct Android updates](apps.md#direct-android-updates)). A direct APK below
the floor still installs, but Android asks the user to confirm each update. The F-Droid check
rejects both `REQUEST_INSTALL_PACKAGES` and `UPDATE_PACKAGES_WITHOUT_USER_ACTION`.

## Coordinated GitHub releases

Run **Release Mux** from the `muxmuxmux/mux` main branch (repository ID `1468176263`). Choose a full
GitHub-verified signed commit at the dispatched main tip, one release version and Android
version code, and user-facing release notes. The version is shared by the
macOS and three Android outputs. The existing version defaults remain available
for local Android development. The selected SHA is bound before packaging and
each job uses it for the checkout, build and verification.

With **Publish** off, the dispatch stages artifacts for workflow review and prints the
SHA-256 of its deterministic Corresponding Source ZIP. You can also prepare
that ZIP locally from the same clean signed main commit using
`release-coordinator.py prepare`. Review the exact ZIP and supply its digest
when you start the publishing dispatch. Pin the reviewed source ZIP to the
standalone, source-only `source-v<version>` tag before publishing. The
publishing dispatch itself runs once, pauses at the protected GitHub
Environments for signing and publication approvals, and checks the reviewed
digest before building. The publisher verifies the standalone tag covers the same
paths, blob contents and executable modes as the reviewed ZIP.

Direct downloads use the approved production Android signer for `io.most.app`
and Developer ID signing, notarization and stapling for the Apple Silicon
package. The public `muxmuxmux/mux` release at `v<version>` publishes
`mux-android-arm64.apk`, `mux-macos-arm64.zip`, `mux-source.zip`,
`SHA256SUMS`, and `release-manifest.json`. The manifest records the version,
Android version code and artifact digests. An existing public release is
reused only when its complete verified assets and notes match. Public tags
for new releases point to the verified source-only commit. Existing release tags
and assets keep their existing targets and contents.

### Local release scratch retirement

Run local coordinated packaging and protected cutover operators through
`out/scripts/release-coordinator.py local-run`. Supply the primary checkout, the
shared release slot directory, and the existing physical admission target for the
next planned phase. The wrapper looks for eligible completed output before
starting the operator and again after a successful operator returns. The
operator still owns and enforces all of its existing capacity and device gates.

After a verified stage, the wrapper can retire declared Android Gradle or Mac
Compose and native build leaves when the exact signed source and independent
staged copy agree and later phases have no pin on the leaf. A declared duplicate
development APK must also match the verified installation. For a published
Android package, the wrapper checks the retained
signed APK, its source and paired publication readback before retiring exact
working APKs. Keep durable staged packages, rollback and migration evidence,
transfer payloads, backups and live working copies. An unrecognized or still
referenced path stays in place for the release owner. Use the existing
`clean-now` preview for separate cache categories.

The wrapper records actual free bytes around retirement. If the next phase
still lacks its measured runway, keep its existing capacity hold and monitor.

A failed package can keep its original log and test reports where the operator
recorded them. Once the release owner confirms the build has ended and no retry
uses its workspace, use `local-close-failure` with the exact run, non-temporary
exit status, retained first-failure evidence and the exact generated leaves the
owner has cleared. This keeps the original scratch manifest available for audit.
Later `local-run` passes verify the terminal record and evidence again under
the release lease and retire only those generated leaves. An explicitly pinned
retry or missing evidence holds retirement for owner review.

### Focused qualification workspace

Start a coordinated focused test with
`out/scripts/release-coordinator.py focus-run`. It uses the existing release
lease and phase admission, then creates its own detached worktree at the exact
signed revision. Put temporary compiler files in the supplied temporary
directory. Name the unique logs, test results or proof files that need to
survive the checkout. One compressed command log and one verified evidence
archive preserve those bytes and the terminal command result.

The focus wrapper can retire its workspace after the command ends and the
retained evidence reads back. It checks the signed checkout and protects
unknown or changed files. A failed or interrupted test retains its output
and revision. A command that cannot start ran nothing, so it is recorded as a
failed test, with exit status 127 when it is not found and 126 otherwise.
An active retry or diagnosis can pin that workspace using a private hold
record. Later coordinated release steps revisit completed focus records when
the owner clears the hold.

Use the existing release records to bind working binaries to an independent
verified artifact before retiring duplicates. Retain one canonical artifact and
the unique logs, test results, and receipts needed for release, replay or audit.
`local-run` reports allocated bytes for scratch, runs and recovery alongside
actual free space. Allocated bytes can count shared filesystem extents in more
than one file. Capacity decisions use the measured free bytes. Recovery stays
subject to the protected platform procedure.

### Daily GitHub release

On the public default branch, **Release Mux** checks once a day at 08:27 UTC.
The daily check uses the public main tip and the version and Android code in
`out/app/android/release-version.properties`. The release owner assigns one
version and a code above previous Direct and Play allocations. The scheduled
job independently checks the public release records for advancing versions and
codes. It skips an unchanged Corresponding Source ZIP that is already public.

Publish a reviewed, signed public candidate through the existing reviewed
source transfer. Set `MUX_DAILY_RELEASE_APPROVAL` on the public repository to
one JSON object with `revision`, `source_sha256`, and `release_notes` for
that candidate. The digest must match the sanitized ZIP and the signed,
parentless `source-v<version>` tag must contain exactly the ZIP's file paths,
contents and executable modes. Notes are the reviewed 1–500 character public
release notes. Enable the daily lane with `MUX_DAILY_GITHUB_RELEASE_ENABLED=true`
in addition to `MUX_RELEASE_PUBLICATION_ENABLED=true`.

The schedule handles selection, builds, signing, draft verification and GitHub
publication for eligible candidates. The configured signing and publication
Environments still require their reviewers and must allow main. GitHub can
delay scheduled runs and disables schedules after 60 days of repository
inactivity. The daily job builds the direct APK and notarized Mac bundle in GitHub Actions
and downloads only that run’s artifacts. When Mac notarization is unavailable,
an authorized Android-only release can add `"platforms": "android"` to the exact
reviewed approval object. That candidate builds and publishes the signed direct
APK and Corresponding Source without a Mac job. It requires protected
`android-release-signing` and `release-publish` Environments. A paired candidate
also requires `macos-release`. The daily job has no Play build, credentials,
upload or publication. The daily and manual jobs share one release queue.
Review a new candidate when the exact public source advances.

### Manual Play Internal publication

Select both **Publish** and **Publish to Play Internal** on a manual dispatch
to publish to Play as part of the coordinated release. A manual dispatch with
only **Publish** uses the GitHub-only path.


The publish job checks the authenticated Internal testing track for
`app.getmux` and the advancing version code. It creates or resumes a GitHub
draft, verifies every attached digest and proves the release writer can edit
the draft. Then it uploads the upload-signed AAB, commits the exact Play
release and verifies the track readback. The GitHub release leaves draft after
Play readback. Tester groups and policy declarations remain managed in Play
Console. The tester opt-in page confirms the package link, while the
authenticated track readback confirms the resulting version.

GitHub and Play use separate transactions. If publishing stops partway through,
rerun the failed publish job in the same workflow run so it can reuse the
verified artifacts. A matching draft can accept missing assets. An existing
asset or Play version with a different digest stops the job. If a Play commit
returns an uncertain result, the job checks the track before reporting that
outcome. It does not repeat the upload. Review the two channel readbacks before
retrying an ambiguous failure.

Configure the following prerequisites before enabling publication.

- Set `MUX_RELEASE_PUBLICATION_ENABLED` to `true` on `muxmuxmux/mux`. Restrict
  the release environments to main and configure their intended reviewers.
- Set the Developer ID and notarization inputs in `macos-release` as listed in
  [Public Mac downloads](apps.md#public-mac-downloads).
- In `android-release-signing`, set the direct PKCS#12 store and password as
  `MUX_DIRECT_KEYSTORE` and `MUX_DIRECT_KEYSTORE_PASSWORD`. Set
  `MUX_DIRECT_KEY_ALIAS` and `MUX_DIRECT_CERT_SHA256` to the verified identity.
  For manual Play publication, also supply `MUX_PLAY_UPLOAD_KEYSTORE`,
  `MUX_PLAY_UPLOAD_PASSWORD`, `MUX_PLAY_UPLOAD_ALIAS`, and
  `MUX_PLAY_UPLOAD_CERT_SHA256`.
- The protected `release-publish` job uses its same-repository GitHub Actions token
  with Contents write. For manual Play publication, supply the existing Play service account
  with authority to release to the test track as `MUX_PLAY_SERVICE_ACCOUNT`.
  Set `MUX_PLAY_INTERNAL_TRACK` to the authenticated track identifier for the
  existing Internal testing track. Keep the existing tester list.

The F-Droid job builds and checks the unsigned `io.most.app` edition and
produces private packaging evidence. It renders the
[candidate recipe template](out/fdroid/io.most.app.next.yml.in). The
[historical recipe](out/fdroid/io.most.app.yml) records the pinned legacy layout.
F-Droid builds Go, libsignal and whisper.cpp from its own source libraries. The store listing
comes from [Fastlane metadata](out/fastlane/metadata/android/en-US), with one changelog per
version code. New F-Droid recipes use `subdir: out`
so the metadata is discoverable and invoke the Gradle project in `app/`. Recipes pinned to
older source tags keep their original build directories. Corresponding Source archives
include the application and store metadata and exclude website and infrastructure files.
Official listing still requires a reviewed public source Git revision that the recipe's
`Repo` and `commit` name, and accepted fdroiddata metadata, followed by F-Droid's own build,
signing and index publication. The dispatch makes no claim that a new official listing is live.

[Play Developer API edits](https://developers.google.com/android-publisher/edits) ·
[Apple notarization](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution) ·
[F-Droid submission](https://f-droid.org/en/docs/Submitting_to_F-Droid_Quick_Start_Guide/)
