# mux Android release staging

Distribute the production-signed arm64 APK and its AGPL Corresponding Source
through the public muxmuxmux/mux release. Keep the application ID
`io.most.app`. Choose a version code above the previously distributed codes
and verify the version name against the release. Check the app signing
certificate against an independent trusted record, such as Play Console's app
integrity page or the public certificate for the approved production signer.

Routine app upgrades use the existing rollback APK and skip pre-install data
copies. Arrange a protected snapshot separately when an approved data migration
or a requested recovery rehearsal calls for one.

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
full project checks before assembling an unsigned release APK. Use the
approved external signing process to produce a separate signed APK. When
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
Public downloads and their update feed carry only the non-debuggable release variant. The
maintainer's own phone runs the debuggable variant with the same key and lineage for release
tooling, and it must ignore the public update feed while it is debuggable.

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
release commit. A debuggable build, such as the one the maintainer's phone runs, therefore carries
the last public release's code, so a public release is never a downgrade from it; reinstalling the
same code is fine.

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

## Coordinated release dispatch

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
- In `android-release-signing`, supply the two PKCS#12 stores and passwords as
  `MUX_DIRECT_KEYSTORE`, `MUX_DIRECT_KEYSTORE_PASSWORD`,
  `MUX_PLAY_UPLOAD_KEYSTORE`, and `MUX_PLAY_UPLOAD_PASSWORD`. Set
  `MUX_DIRECT_KEY_ALIAS`, `MUX_PLAY_UPLOAD_ALIAS`, `MUX_DIRECT_CERT_SHA256`,
  and `MUX_PLAY_UPLOAD_CERT_SHA256` to the verified signing identities.
- The protected `release-publish` job uses its same-repository GitHub Actions token
  with Contents write. Supply the existing Play service account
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
