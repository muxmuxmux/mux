# WebView handoff contrasts

`webview_handoff_contrasts.py` serves only fictional one-file Instagram pages on
loopback port 22443. It has no upstream client and rejects mutation methods. The
four modes are direct attachment, synchronous `window.open`, native
`target="_blank"` anchor navigation, and deliberately disallowed `about:blank`.

`WebViewHandoffContrastInstrumentation` exercises the unchanged installed app
using native Android pointer events. It does not inject a download callback or a
Core import. Prompt metadata includes activation booleans and a duration bucket;
handler metadata includes trusted/active booleans and the popup return class.
The server rejects metadata containing other fields. It retains no prompt text,
URL, headers, credential material, or provider content.

This is an opt-in disposable-emulator test, not a live provider test. Its local
TLS inputs are the existing synthetic fixture certificate/key directory
`/private/tmp/mux-provider-unified-tls`; no certificate or key is checked in.
Use only the guarded no-egress `MuxProviderGesture684` disposable AVD with the
fixture host mappings and ephemeral normal-roots-plus-fixture-CA mount. Never
apply these mappings or trust changes to a physical device or host browser.

Build the test APK with `:android:assembleDebugAndroidTest` and
`-PmuxTestInstrumentationRunner=io.most.app.WebViewHandoffContrastInstrumentation`.
Install the test APK alongside the independently hash-verified production APK.
The synthetic seed requires fictional Instagram IGID 75310002 and EIMU 96320002,
and no connector session cookies. Reset both fixture counters and the fictional
app database between cases; do not copy any real account database.

The instrumentation requires `fixture=synthetic-handoff-contrast`,
`egress=verified-denied`, and one of `mode=direct|window-open|anchor-blank|about-blank`.
The host guard must independently verify IPv4 and IPv6 non-loopback rejection
before invoking it. The blocked case observes the existing bounded timeout;
other cases report whether bounded native reads committed a one-file receipt.
The direct case is the required positive control. No export is requested.

A passing synthetic contrast does not identify a real provider's transport or
establish runtime parity with a physical handset.
