# mux Android release staging

Distribute the production-signed arm64 APK and its AGPL Corresponding Source
through the public smotanacom/mux release. Keep the application ID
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
python3 deliverable/scripts/mux-apk.py build \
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
python3 deliverable/scripts/mux-apk.py verify \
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

## Play internal testing

The Play edition uses `-PmuxPlay=true` and application ID `app.getmux`. It
targets Android API 36 and produces a release App Bundle with
`:android:bundleRelease`. The sideload and F-Droid editions use `io.most.app`.

The Play edition omits Android call-log access and its setup prompt. It keeps
existing imported history. Calls use an ordinary incoming-call notification.
On Android versions requiring exact-alarm access, users can grant it through
Android settings. Until then, mux uses the existing inexact alarm fallback.

Pass the approved version code as `-PmuxPlayVersionCode=<code>`. Use a code
above the codes already uploaded for this package.
Verify the exact bundle and the generated APKs before upload, including the
merged permissions, target SDK, arm64 libraries, and 16 KiB ZIP and ELF
alignment. Review foreground service and media-access declarations against the
features in the bundle. Use the mux upload certificate for the AAB and the
mux app signing certificate for Play-delivered APKs. Keep the beta on Play's
Internal testing track with the selected family tester list. Developer policy
and export declarations require the account owner's review.


## Coordinated release dispatch

Run **Release Mux** from the private `smotanacom/most` main branch. Choose a full
GitHub-verified signed commit at the dispatched main tip, one release version and Android
version code, and user-facing release notes. The version is shared by the
macOS and three Android outputs. The existing version defaults remain available
for local Android development. The selected SHA is bound before packaging and
each job uses it for the checkout, build and verification.

The default dispatch stages artifacts privately and makes no store or public
repository changes. It prints the SHA-256 of its deterministic Corresponding
Source ZIP. To publish, review that exact ZIP and supply its digest. The
repository's explicit release enable flag and protected GitHub Environments
control access to release keys and publication. The same staging checks run on
a publish dispatch. The workflow does not read private checkout history for
the public release tag, release note, manifest or source archive.

Direct downloads use the approved production Android signer for `io.most.app`
and Developer ID signing, notarization and stapling for the Apple Silicon
package. The public `smotanacom/mux` release at `v<version>` publishes
`mux-android-arm64.apk`, `mux-macos-arm64.zip`, `mux-source.zip`,
`SHA256SUMS`, and `release-manifest.json`. The manifest records the version,
Android version code and artifact digests. An existing public release is
reused only when its complete verified assets and notes match. Public tags
point to the public downloads repository's own history.

The Google Play job uses only `app.getmux` on its preconfigured Internal
testing track. It checks the exact authenticated track and that the version
code advances before shipping an upload-signed AAB. It does not change tester
groups or policy declarations. Track edits and GitHub releases are separate
transactions. Look at both job results if only one publishes. Play's tester
opt-in page confirms the package link, while the authenticated track readback
confirms the resulting version.

The F-Droid job builds and checks the unsigned `io.most.app` edition and
produces private packaging evidence. Official listing still requires a
reviewed public source Git revision and accepted fdroiddata metadata, followed
by F-Droid's own build, signing and index publication. Keep the example
metadata disabled until those prerequisites and upstream signing choice are
verified. The dispatch makes no claim that a new official listing is live.

[Play Developer API edits](https://developers.google.com/android-publisher/edits) ·
[Apple notarization](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution) ·
[F-Droid submission](https://f-droid.org/en/docs/Submitting_to_F-Droid_Quick_Start_Guide/)
