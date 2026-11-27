# mux F-Droid release readiness

Audited base: signed commit `00d259923b71889dcb68c3ed096b65bdede0e95a`. GitHub reported it as
`main` of the private `smotanacom/most` repository on November 27, 2026. The rebrand's public
name is **mux** and its website is `https://getmux.app`. The audited Android application ID is
`io.most.app`, with version code 1 and version name 0.1.0. Confirm all three values against the actual
candidate APK before preparing metadata.

## Source and license gates

- Provide a reviewed public source revision with the complete corresponding sources, build
  instructions, and notices. The source tree and deliverable both carry GNU AGPL v3, and
  [NOTICE](../deliverable/NOTICE) records the linked AGPL mautrix bridges and libsignal, the
  GPL libsignal Go library, and other licenses. The private origin cannot serve as the public
  `Repo` or `SourceCode` URL.
- Remove the five direct ML Kit dependencies from the F-Droid variant's resolved runtime classpath:
  translation, language identification, Gemini Nano prompt, barcode scanning, and face detection.
  Exclude their transitive proprietary Google dependencies. Review the feature entry points and
  any fallback before writing listing claims. The existing ZXing dependency provides a candidate
  QR scanner, and the existing Whisper and OPUS-MT paths have independently documented licenses.
- Exclude LINE from the F-Droid Go build unless the exact upstream Letter Sealing module has a
  verified free license and corresponding source, or is replaced with independently licensed
  free code. NOTICE identifies translated LINE WebAssembly and an embedded memory image in
  `github.com/beeper/line/pkg/ltsm`. The connector's MIT license covers Beeper's own code. Check
  the resulting Go package graph and native library, including indirect references.
- Use an original Bonjour glyph in the F-Droid build. NOTICE records that the bundled Apple
  bitmap has no license to the project. Audit the other color marks, fonts, data, and model
  licenses for the exact variant. Verify the actual `beeper/poly1305` fork and its carried
  upstream BSD terms as part of the Go license audit.
- Generate license notices from the selected variant and audit its resolved Maven, Go and Rust
  inputs and final APK. Pay particular attention to packaged native libraries in Maven artifacts
  such as ONNX Runtime, generated assets, and corresponding source. The presence of an artifact
  in Google Maven or Maven Central alone does not establish a free license.

[F-Droid inclusion policy](https://f-droid.org/en/docs/Inclusion_Policy/)

## Source build and signing

1. Start on clean Linux x86-64 with JDK 17, Android SDK 36, NDK 27.1.12297006, CMake 3.22.1,
   Gradle 8.14.5, Go 1.27.3, Rust 1.98.1 and its `aarch64-linux-android` target. Confirm tool
   availability and all host build dependencies in the F-Droid environment. Use its managed
   Gradle tooling and verify the Gradle distribution if using the upstream wrapper.
2. Adapt the upstream Android-only flow. [build-core-android.sh](../deliverable/scripts/build-core-android.sh)
   compiles `libmost.so` with Go CGO and the NDK, using `goolm,sqlite_fts5`. It builds
   `libsignal-ffi` from the SHA-256-pinned v0.106.1 archive with Cargo `--locked`. Go modules
   resolve through `go.mod` and `go.sum`; connector revisions are listed in
   [deps.lock](../deliverable/deps.lock). Gradle then builds JNI and CMake builds Whisper from
   the verified v1.9.5 source archive. The existing debug build script also builds host artifacts
   and is separate from an unsigned F-Droid release recipe. Fetch pinned inputs in the permitted
   dependency phase and prove the build on a clean worker without host binaries or credentials.
3. Verify the release APK's actual package ID, version name, version code, ABI, manifest, and
   contents. The audited build targets only arm64-v8a with Android 10 as its minimum. Use an
   increasing release version code for updates. Run F-Droid lint, source and APK scanning, and a
   clean `fdroid build` on the exact public revision.
4. Choose signing before the first release. F-Droid-managed signing with `io.most.app` will
   conflict with existing installs signed by a different key. Preserving the upstream signing
   identity requires a public upstream-signed APK that F-Droid can reproduce from the exact
   revision, plus the verified signer fingerprint in `AllowedAPKSigningKeys` and the reference
   binary URL in `Binaries` or `Builds.binary`. An independently installable channel with a
   distinct application ID requires a separate product decision and compatibility checks for
   app links and provider callbacks.

[F-Droid build metadata](https://f-droid.org/en/docs/Build_Metadata_Reference/) ·
[F-Droid submission guide](https://f-droid.org/en/docs/Submitting_to_F-Droid_Quick_Start_Guide/) ·
[F-Droid reproducible builds](https://f-droid.org/en/docs/Reproducible_Builds/)

## Draft listing

**Name** — mux

**Summary** — A unified inbox for chats, email, contacts, and calendars

**Description** — mux brings conversations and email into one Android inbox, grouped by person.
Connect the accounts you use and find conversations alongside contact and calendar information.
mux stores its inbox on the device and connects directly to the configured services.

Confirm each claim in the F-Droid variant before submission. Propose `NonFreeNet` for optional
proprietary services that remain available, and describe which features use them. Review
`NonFreeDep` against the finished APK's reliance on proprietary apps and `Tracking` against
its runtime behavior. Review `UpstreamNonFree` if the separately distributed upstream edition
retains the proprietary SDKs. Check runtime downloads and any APK updater against F-Droid's
consent rules. Anti-feature labels describe the distributed app after the source gates are met.

[F-Droid anti-features](https://f-droid.org/docs/Anti-Features/)
