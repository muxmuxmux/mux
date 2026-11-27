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

The Play edition is selected explicitly with `-PmuxPlay=true`. It preserves
`io.most.app`, targets Android API 36, and produces a release App Bundle with
`:android:bundleRelease`. The sideload and F-Droid configurations keep their
existing target and permissions.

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
