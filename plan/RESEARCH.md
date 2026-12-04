# most: research findings (2026-11-22)

What we know about building an on-device, Beeper-style unified inbox (chat networks plus several
Gmail accounts) for Android and macOS. Items marked **[unverified]** come from secondary sources
or memory and were not checked directly.

## 1. Beeper already does what we want, but the glue is closed source

- **Beeper went on-device in its July 2025 relaunch.** The app connects straight to each network.
  Beeper Cloud is being phased out, and multiple accounts per network only work on-device.
  - On-device networks: WhatsApp, Instagram, Messenger, LinkedIn, Signal, Telegram, X, Google Voice, Tumblr, WeChat.
  - Every device logs in on its own. Only chat state (archive, pins, reminders) syncs through Beeper, zero-access encrypted.
  - The app needs unrestricted battery access.
  - Sources: https://blog.beeper.com/2025/07/16/the-new-beeper/ · https://help.beeper.com/using-on-device-chat-network-connections-in-beeper
- **The bridges are embedded in the client; there is no local homeserver.** mautrix-go bridgev2 has
  "two Matrix connectors: one inside the Beeper app for local bridges, and another… as an
  appservice". The in-app one is not public. https://mau.fi/blog/2024-h1-mautrix-updates/ ·
  https://blog.beeper.com/2024/04/09/how-beeper-android-works/
- **The Beeper Desktop, Android and iOS clients are closed source.** The open bridges live under
  github.com/mautrix (plus a few under github.com/beeper).
- **The license exception is Beeper's alone.** Each bridge ships `LICENSE.exceptions` granting
  *Beeper only* the right to embed the bridge in its clients without AGPL applying to the whole app.
  Verified in `mautrix-whatsapp/LICENSE.exceptions`.

## 2. bridgev2 makes the Matrix side swappable (verified in source)

`maunium.net/go/mautrix/bridgev2` has two plug-in seams:

- **`NetworkConnector` / `NetworkAPI`** (`bridgev2/networkinterface.go`): the per-network code
  (WhatsApp, Signal, …). It covers login flows, connect, chat info, sending and receiving, backfill.
  It also has hooks written for a wrapper app: `PushableNetworkAPI`,
  `BackgroundSyncingNetworkAPI.ConnectBackground`, `PushParsingNetwork`.
- **`MatrixConnector`** (`bridgev2/matrixinterface.go`): about 20 methods (GhostIntent→MatrixAPI,
  BatchSend, GenerateContentURI, GenerateDeterministicRoomID/EventID, SendMessageStatus, ServerName…).
  The only in-tree implementation is `bridgev2/matrix` (the appservice). **We write our own that
  writes into a local store instead of a homeserver.** That is exactly what Beeper's closed in-app
  connector does.

Public prior art that implements a custom MatrixConnector:

- **whyyor/tuimessenger** (AGPL, ~105★): a TUI that runs the WhatsApp, Telegram, Meta and Slack
  connectors through a `matrixconn.Connector`, "our stand-in for a Matrix homeserver". This is the
  best reference to read first. https://github.com/whyyor/tuimessenger
- **itsrhotaudevvy/chirper** (1★, v0.1.0): Tauri + Go core with a `localmx` connector. It claims
  Android, iOS and macOS builds. **[unverified]**
- **d99kris/nchat** (2k★): vendors whatsmeow and signalmeow directly without bridgev2.

## 3. Runnability on Android (verified here)

Cross-compiled on this Mac: Go 1.27.4, NDK 27.1, `GOOS=android GOARCH=arm64 CGO_ENABLED=1 -tags goolm`.
Each bridge was run on the `Medium_Phone_API_35` arm64 emulator (`--version`, then generating an
example config). Script: `spikes/build-android.sh`.

| Bridge | Builds | Runs on emulator | Notes |
|---|---|---|---|
| mautrix-whatsapp | ✅ 50 MB | ✅ | Pure Go, plus cgo sqlite |
| mautrix-gmessages | ✅ 38 MB | ✅ | Same |
| mautrix-meta (Messenger) | ✅ 61 MB | ✅ | Needs the `beeper/req` replace directive when imported as a library |
| mautrix-telegram (Go, bridgev2 since v26.04) | ✅ 87 MB | ✅ | Same |
| mautrix-signal | ✅ 108 MB | ✅ with `libc++_shared.so` | Rust `libsignal-ffi` cross-compiled for `aarch64-linux-android` |

Sizes are unstripped. Things that tripped the Signal build:

- libsignal pins its Rust toolchain. Homebrew's `cargo` ignores that pin, so use rustup's.
- `boring-sys` needs `ANDROID_NDK_HOME` set.
- The binary links `libc++_shared.so`, which an APK ships in `jniLibs`.

**One binary holding four connectors** (WhatsApp, Telegram, Meta, Google Messages) also builds:
107 MB on darwin, 79 MB stripped on Android, and it runs on the emulator. Four separate binaries
total 235 MB. See `spikes/combo/`. The constraint is that all connectors must share one mautrix-go
version. Upstream ships every bridge on the 16th of each month, so pin to one monthly release set.

Not yet tested: a real login and message round trip from inside an APK under a foreground service.
That is Phase 0 of the plan.

Not runnable on-device as-is:

- **mautrix-gvoice** shells out to an `electron` binary to compute request signatures
  (`pkg/connector/electron.go`). On Android it would need a WebView or a JS-engine port.
- **mautrix-discord** `main` is still pre-bridgev2 (v0.7.7). The bridgev2 port is on the
  `megadiscord` branch.

Android background execution:

- A persistent foreground service holds all sockets, IMAP IDLE included, plus a battery-optimization
  exemption. This is what Beeper (which says "unrestricted battery"), Thunderbird for Android/K-9
  and FairEmail all do.
- Android 14+ requires a foreground-service type. Avoid `dataSync`, which is capped at 6 h/day on
  Android 15. Use `specialUse` or `remoteMessaging`; for a sideloaded personal app, Play policy
  doesn't matter.
- The bridges also expose FCM push hooks (Signal's uses Signal-Android's FCM sender ID). Using them
  would need our own push relay, so it is out of scope for v1.

## 4. Per-network reliability scorecard

"Phone online?" means whether the primary phone must stay online. On-device means Android.

| Network | Implementation | Login | Phone online? | Ban / ToS risk | Breakage | On-device |
|---|---|---|---|---|---|---|
| WhatsApp | mautrix-whatsapp (whatsmeow, MPL lib) | QR / pair code, linked device (max 4) | No | **Med-High**: "unauthorized tools" warnings and some bans (whatsmeow #810) | Frequent, patched fast | ✅ verified |
| Signal | mautrix-signal (signalmeow + libsignal Rust) | Linked-device QR | No | Low | libsignal bumps monthly, exact version pin | ✅ verified (needs Rust) |
| Telegram | mautrix-telegram (Go) or **TDLib (official)** | Phone + code / QR | No | Low, third-party clients allowed | Stable | ✅ verified. TDLib is an official Android/macOS alternative |
| Messenger | mautrix-meta | Cookies / login flows | No | **Med**: checkpoints and blocks ("suspicious activity") | High, frequent hotfixes | ✅ verified |
| Instagram | mautrix-instagram (split out of meta in v26.07) | Cookies / login | No | **Med-High** | High | Pure Go, should work; not built here |
| Google Messages (RCS/SMS) | mautrix-gmessages (libgm) | Google account + emoji confirm on phone (**QR login removed**) | **Yes**, everything relays through the phone | Low | Medium | ✅ verified. Pointless on the phone itself, use on Mac |
| SMS on Android | Telephony provider + SmsManager | Default-SMS role | n/a | None | None | Native |
| Discord | mautrix-discord (legacy, `megadiscord` WIP) | Token / QR | No | **Med**: self-bots violate ToS | Low-Med | Pure Go; bridgev2 port unfinished |
| Slack | mautrix-slack | Token/cookie | No | Low-Med (admins can see it) | Low | Pure Go |
| LinkedIn | mautrix-linkedin (Go) | Cookies / password | No | Med **[unverified]** | Medium | Pure Go |
| X DMs | mautrix-twitter (XChat E2EE supported) | Cookies / password | No | Med | Medium | Pure Go |
| iMessage | macOS: **beeper/platform-imessage** (Swift, **MIT**, chat.db + Accessibility) or BlueBubbles | Your Mac | n/a | Low on your own Mac | Medium | **Mac only.** No-Mac routes (rustpush/OpenBubbles, SSPL) are fragile and risky |
| Google Voice | mautrix-gvoice | Cookies | No | Low-Med | Medium | ❌ needs Electron |
| Google Chat | Deniel9204/mautrix-googlechat (community Go bridgev2 port, pre-alpha, AGPL); mautrix's own is stale Python | Cookies (full Google session) | No | **High**: the session is the whole Google account | High | ✅ built at the user's request; cookies only in the secret store (chat-networks.md) |
| Teams | beeper/teams (personal accounts only) | Device code | No | Low | Unknown | Pure Go |
| LINE | beeper/line (MIT) | Email/QR, **single session** | No | Med **[unverified]** | New | Go |

Overall:

- Telegram and Signal are the safest.
- Meta (WhatsApp, Messenger, Instagram) is the main ban risk. Lower it by keeping volume human and
  never automating sends.
- Google Messages depends on the phone staying online, and Google can remove its login at will;
  it already killed QR login.

Universal fallback on Android: a `NotificationListenerService` reads incoming notifications from any
app and replies through `RemoteInput`. There is zero ban risk, but you get no history and no media.
It suits long-tail apps.

Sources for this section:
- Release notes: https://github.com/mautrix/whatsapp/releases · https://github.com/mautrix/meta/releases · https://github.com/mautrix/gmessages/releases · https://github.com/mautrix/signal/releases · https://github.com/mautrix/telegram/releases
- Ban and ToS: https://github.com/tulir/whatsmeow/issues/810 · https://docs.mau.fi/bridges/go/meta/authentication.html · https://docs.mau.fi/bridges/go/gmessages/authentication.html · https://support.discord.com/hc/articles/115002192352
- iMessage: https://github.com/beeper/platform-imessage

## 5. Non-mautrix alternatives (rejected as the base)

- **matterbridge**: stalled since ~2023 and built for relaying group channels, not personal DMs.
- **libpurple plugins**: mostly stale C code.
- **Ferdium/Rambox**: webview wrappers, desktop only, so no Android story.
- **slidge** (XMPP gateways, Python): server-side.
- **signal-cli** (Java): usable, but it is a second stack to maintain.
- **Texts.com platform-sdk**: archived and deprecated.
- **Beeper Desktop API** (local REST + MCP): a good way to *prototype the UI* against real data
  today, but it requires running Beeper, which defeats the goal.

## 6. Email (Gmail, multiple accounts)

- **Beeper has no email support**, so this part is new ground.
  https://beeper.helpjuice.com/en_US/troubleshooting/does-beeper-support-gmail-or-email-accounts
- **Protocol: IMAP + SMTP with XOAUTH2, using Gmail's IMAP extensions.**
  - `X-GM-THRID` is Gmail's threadId, `X-GM-MSGID` is a stable message id, and `X-GM-LABELS` gives labels.
  - The Gmail API has no policy advantage: every useful scope is "restricted" either way, and its
    push needs Cloud Pub/Sub.
  - https://developers.google.com/workspace/gmail/imap/imap-extensions
- **OAuth: create your own GCP project.** Publishing status should be **"In production" but unverified**.
  - Under 100 users, the cost is a one-time "unverified app" warning.
  - Testing mode is worse: refresh tokens expire after 7 days.
  - CASA assessment only applies when data passes through a third-party server, which isn't our case.
  - Fallback: app passwords (need 2FA; Google might remove them).
  - https://support.google.com/cloud/answer/13464323
- **Push: IMAP IDLE**, one connection per account on INBOX, or All Mail to see everything.
  - Android: keep it in the same foreground service as the bridges.
  - macOS: trivial.
- **Chat model:** pick per account between *chat per Gmail thread* (closest to how Gmail works) and
  *chat per correspondent* (BlackBerry Hub / Spike style).
  - Strip quoted text and signatures: Gmail's `div.gmail_quote` heuristic plus an
    email_reply_parser port (Go: `Teamwork/mailstrip`).
  - Full HTML opens in a sandboxed WebView/WKWebView, with JS off and remote images blocked by default.
- **Libraries for a Go core:**
  - `emersion/go-imap` v2 (still beta, widely used), `go-message`, `go-sasl`.
  - X-GM-* fields need raw fetch items.
  - Alternative engine: Delta Chat's chatmail core (Rust, MPL) already does email-as-chat, but its
    model is per-contact and messaging-first, a poor fit for Gmail labels and threads.
- **Prior art to borrow from:** BlackBerry Hub's UX (one list, filter by account), Spike (emails
  grouped as conversations), Shortwave (collapses quotes).

## 7. Licensing

- The bridges are **AGPL-3.0**. **mautrix-go and whatsmeow are MPL-2.0.**
  - For personal use without distribution, AGPL obligations don't really trigger.
  - If the app is ever distributed, the whole app must be AGPL-compatible and published.
    Recommendation: make `most` AGPL from day one.
- Permissive exceptions: beeper/platform-imessage (MIT), beeper/line (MIT).

## 8. On-device transcription and translation (2026-11-23)

Decision: whisper.cpp for voice notes, ML Kit for translation (see apps.md). Evidence:

- **ML Kit Translation** (`com.google.mlkit:translate:17.0.3`) supports 59 languages, Slovak (`sk`)
  included, Mongolian not. Models are about 30 MB per language.
  https://developers.google.com/ml-kit/language/translation/translation-language-support
- **ML Kit Language ID** (`com.google.mlkit:language-id:17.0.6`) supports Mongolian (`mn`, Cyrillic),
  Slovak and English. https://developers.google.com/ml-kit/language/identification/langid-support
- **ML Kit terms**: "processing of the input data (e.g. images, video, text) fully happens
  on-device" and "ML Kit does not send that data and the resultant outputs to Google servers". The
  APIs do send usage metrics and may fetch model updates. https://developers.google.com/ml-kit/terms
- **ML Kit data disclosure**: the metrics are device and app info, API configuration (for
  Translation, the source and target languages; for Language ID, the identified languages), input
  and output *size*, and error codes, sent over HTTPS through `com.google.android.datatransport`.
  https://developers.google.com/ml-kit/android-data-disclosure
- **Android `SpeechRecognizer`**: `createOnDeviceSpeechRecognizer` exists since API 31;
  `RecognizerIntent.EXTRA_AUDIO_SOURCE` (a `ParcelFileDescriptor` of raw audio, with encoding, rate
  and channel extras) since API 33. Language coverage depends on the phone's recognition service;
  no documentation lists Slovak or Mongolian on-device packs **[unverified]**.
- **ML Kit GenAI speech recognition** (`genai-speech-recognition:1.0.0-alpha2`, API 31+) takes
  files (`AudioSource.fromFile`), but its basic mode covers about 15 locales and its advanced mode
  about 20; neither has Slovak or Mongolian.
  https://developers.google.com/ml-kit/genai/speech-recognition/android
- **whisper.cpp** v1.9.5 (commit `d2a764c6`), MIT. Multilingual models from
  `huggingface.co/ggerganov/whisper.cpp`: `ggml-base-q5_1.bin` 59,707,625 bytes (SHA-256
  `422f1ae4…a8898`), `ggml-small-q5_1.bin` 190,085,487 bytes (SHA-256 `ae85e4a9…0411bb`). Whisper's
  language list includes English, Slovak and Mongolian; Mongolian accuracy is low in the published
  per-language error rates.

### Pocket TTS reference audio (2026-12-04)

- The pinned [Sherpa-ONNX v2.0.3 runtime](https://github.com/k2-fsa/sherpa-onnx/blob/v2.0.3/sherpa-onnx/csrc/offline-tts-pocket-impl.h#L431-L510)
  resamples the mono reference to 24 kHz and defaults to a ten-second prefix before passing audio
  to Mimi. The cache also keys on that prefix. The [Pocket export documentation](https://k2-fsa.github.io/sherpa/onnx/tts/pocket.html)
  describes short audio-only conditioning. Kyutai's separate export CLI cap does not govern this runtime.
  A rank-then-reorder pipeline must fit the entire selected reference, including joins, before encoding.

- Reproduction used offline Samantha speech from a neutral generated script, decoded to 16 kHz PCM
  with FFmpeg. A copy with seeded pink noise (`anoisesrc` seed 93, amplitude 0.33) was ordered before
  the clean source but ranked below it. Three contiguous three-second clean intervals and three
  contiguous four-second noisy intervals were passed to the baseline and revised packers. The
  baseline's ten-second encoder prefix matched the noisy input (Pearson 1.0000 vs 0.9336 against
  clean). The revised nine-second reference matched the clean input (1.0000 vs 0.9363 against noisy).
  This measures reference selection, not the perceived similarity of synthesized speech.
- The prior speaker check used distance to an averaged embedding. Two equally represented,
  orthogonal synthetic speaker embeddings both pass the existing 0.45 cosine threshold against
  that average. The revised check anchors to a measured interval and requires a majority. The
  fixture rejects the equal mixture and retains a clear majority.

### 8.1 Mongolian translation on device (2026-11-23)

ML Kit has no Mongolian. These on-device options were checked:

| Option | Mongolian | Licence | Download | Quality (Tatoeba BLEU / chrF) | Runtime |
|---|---|---|---|---|---|
| Firefox Translations (Bergamot) | **None**: 742 model records, no `mn` | MPL-2.0 | — | — | — |
| OPUS-MT `opus-mt-mul-en` / `opus-mt-en-mul` | Yes, as one of ~300 languages | Apache-2.0 | 310 MB each direction | mn→en 13.5 / 0.33, en→mn 8.5 / 0.32 | CTranslate2 or ONNX + SentencePiece |
| OPUS-MT Tatoeba `eng-mon`, `mon-eng` (not on Hugging Face) | Yes | CC-BY 4.0 | ~300 MB | en→mn 10.2 / 0.34 (opus+bt), mn→en 4.2 / 0.22 | same |
| M2M-100 418M | Yes | MIT | ~0.5 GB int8 | weak for Mongolian **[unverified]** | CTranslate2 |
| NLLB-200 distilled 600M | Yes (`khk_Cyrl`), both directions | **CC-BY-NC 4.0** | 623 MB (CTranslate2 int8) | clearly the best of the small models **[unverified]** | CTranslate2 + SentencePiece |
| MADLAD-400 3B | Yes | Apache-2.0 | ~1.6 GB (int4) to 3 GB (int8) | good, but slow on a phone **[unverified]** | CTranslate2 |
| Gemini Nano (AICore) | Prompt API only | Google terms | system | — | **Not on the Galaxy S23**: ML Kit GenAI lists Samsung from the S25 |

Sources: Hugging Face model cards and API (licences, file sizes, Tatoeba scores),
`firefox.settings.services.mozilla.com/v1/buckets/main/collections/translations-models/records`,
`github.com/Helsinki-NLP/Tatoeba-Challenge/models/{eng-mon,mon-eng}`,
https://developers.google.com/ml-kit/genai.

Conclusion: the licence-clean small models (OPUS-MT, M2M-100) translate Mongolian poorly (BLEU around
4–13), which in practice means misleading output. The only small model with usable Mongolian is
NLLB-200, whose licence is non-commercial: acceptable for Matus's personal use, not for
redistribution. Choosing between them is a user decision; any of them needs a CTranslate2 +
SentencePiece JNI build like whisper.cpp's.

**Decision (Matus, 2026-11-23):** OPUS-MT for Mongolian, plus Gemini Nano wherever the phone offers it,
routed Gemini Nano → ML Kit → OPUS-MT. Per direction by Tatoeba BLEU among runnable public models:
`opus-mt-mul-en` (13.5) for mn→en; for en→mn the dedicated `eng-mon` (10.2) beats `opus-mt-en-mul`
(8.5) but is published only as a Marian model, so `opus-mt-en-mul` is used. Runtime: ONNX Runtime with
the `Xenova/opus-mt-*` int8 ONNX exports, because the only CTranslate2 conversion of `en-mul`
(`gaudi/opus-mt-en-mul-ctranslate2`) has no `model.bin`. A greedy-decoding check on the Mac with those
exact files gave "Би чамайг хайрладаг." for "I love you." and "Та хаана байна уу?" for "Where are you?",
but "Will you be a part of this future?" for "Сайн байна уу? Маргааш уулзъя." (translated as one
input); sentence by sentence it gave "Is it okay?" and "See you in the next article." Hence the
low-quality label.

## 9. Geocoding contacts' street addresses (2026-11-25)

The Map placed contacts at their city's centroid (the GeoNames gazetteer). Free options to place
them at their street address:

| Option | Cost and key | Terms checked | Personal data | Fit |
|---|---|---|---|---|
| Android `android.location.Geocoder` (`getFromLocationName`, async listener from API 33) | Free, no key | Android reference: "Geocoding services may provide no guarantees on availability or accuracy"; `isPresent()` says whether a backend exists; "This API may hit the network". The backend is the platform's, Google's through Google Play services on Play phones. No published quota **[unverified]**; Google's handling of the query text falls under Google's own privacy terms **[unverified]** | Google receives the address text | **Chosen** |
| OSM Nominatim (`nominatim.openstreetmap.org`) | Free, no key | OSMF usage policy: "an absolute maximum of 1 request per second", a User-Agent "identifying the application", results "must be cached", bulk geocoding "not encouraged", periodic scripts "restricted to 4 requests per minute", and under Privacy: "Please do not submit personal data or other confidential material to any of our services." | Asked not to receive it | Rejected for contacts' addresses (still used for the user's own typed place search, chat-networks.md "Maps") |
| Photon (`photon.komoot.io`) | Free, no key | README: use is fine "in a reasonable limit", heavy use may be throttled or blocked, no availability guarantee. No privacy statement found for the public instance **[unverified]**; data is OpenStreetMap (ODbL) **[unverified]** | Unclear | Not used |
| Offline (a full address database on the phone) | Free | — | Stays on the phone | Too large for a phone (street-level OSM extracts are gigabytes) **[unverified]** |

Sources: https://developer.android.com/reference/android/location/Geocoder,
https://operations.osmfoundation.org/policies/nominatim/, https://github.com/komoot/photon.

Conclusion: Android's Geocoder only, behind an explicit opt-in that names Google as the receiver
(graph.md "Exact addresses"). The brief suggested Nominatim as a fallback, but its usage policy
asks clients not to send personal data, which a contact's home address is, so there is no
fallback; an address the Geocoder does not find stays at its city.

<a id="mux-ai-engine"></a>
## 10. Mux AI engine: oi-kit or a Go loop (2026-12-02)

A Phase 0 spike measured Goose's oi-kit (`oi-kit-agent`, `oi-kit-providers`,
`oi-kit-provider-types` and `oi-kit-context-management` at `0.1.0-alpha.16`) embedded beside
libsignal-ffi, against mux's own Go loop in `core/muxai` (see [mux-ai.md](../mux-ai.md#engine-choice)).
It used rustup 1.99.1, `cargo --locked`, NDK 27.1 `aarch64-linux-android29-clang` with 16 KB
pages, and size-optimized release builds. The data was synthetic: a loopback Go mock server, with no
keys and no real endpoints. The spike ran on the Mac and in Android cross-builds. It built no APK and
used no phone.

| Gate | Result | Evidence |
|---|---|---|
| APK increase of 8 MB or less | Pass | Stripped `libmuxagent.so`, arm64, for three variants: 6.24 MB with oi-kit's OpenAI provider (rustls, aws-lc, platform verifier); 4.61 MB with reqwest built without TLS; 3.75 MB when Go does the HTTP. The app stores `.so` files uncompressed. The signed APK delta is unmeasured. |
| TLS without platform-verifier JNI | Fail for oi-kit's TLS; pass with HTTP in Go | Configuring roots still builds `rustls_platform_verifier::Verifier` (reqwest 0.13.5), which panics on Android without JNI initialization. oi-kit exposes no way to pass in a client or a webpki-only root store. A 75-line provider that uses oi-kit's request and stream formatters with Go doing the HTTP works for both Chat Completions and Responses. That variant keeps the API key out of Rust and drops the TLS stack. |
| Shim of 800 lines or fewer for a full turn | Pass | A 570-line Rust shim plus a 43-line C header covers streaming, a Go-hosted tool through a C callback, approval yield and resume, cancellation mid-stream and mid-tool, and threshold compaction. Missing: Go HTTP cancellation, error-status mapping and a ChatGPT provider. |
| alpha.15 → alpha.16 churn | Pass | `oi-kit-agent` and `oi-kit-context-management` are byte-identical between the two releases. Provider types changed only additively. |

Linking: a separate `libmuxagent.so` (`DT_NEEDED` from `libmost.so`) links beside the static
libsignal-ffi with no symbol overlap in either direction. Its `rust_eh_personality` and allocator
shims are local. One wrapper staticlib fails with a duplicate `rust_eh_personality`, and the two
archives use different rustc versions (1.98.1 and 1.99.1). On the Mac, signal handlers were the
same before and after agent turns.

Still unmeasured, on the S23: the signed APK delta, cold init, time to first token, peak RSS, the
cost of each cgo callback, and loading `libmuxagent.so` from the APK.

The Go loop, for comparison, is about 1,500 lines of Go including both provider adapters,
compaction and the broker adapter. It adds no native library and runs on Core's existing
`net/http`.

**Decision (2026-12-02):** the user kept mux's own Go loop. It was already built and integrated,
and it avoids a second runtime with no crash isolation, a native library, and an alpha dependency.
oi-kit passed the gates only in the variant where Go does the HTTP, which leaves mux writing the
provider, error mapping and policy code either way. The spike's shim, harness and binaries stay
outside the repository. Reconsider oi-kit if it gains official C or Android bindings.

## 11. Call audio for a non-root default phone app (2026-12-02)

Question: can `mux`, holding `ROLE_DIALER` on a non-rooted Samsung Galaxy S23 (One UI 8/9), read
both sides of a cellular call, for recording or live transcription? Sources were AOSP main and
public documentation; none of this was tested on the phone.

| Route | Verdict |
|---|---|
| Samsung public or partner SDK | No call-audio API found. |
| Knox SDK | Restricted methods need Device Owner or Profile Owner and a licence since Android 15. Its policies block recording; none enables it. |
| Galaxy AI call features | Only in Samsung Phone and apps Samsung chose. No third-party API. |
| One UI 9.5 "Record calls in other apps" (leaked, unconfirmed) | A Samsung Phone setting for VoIP apps. Another dialer cannot use it. |
| `InCallService`, `CallScreeningService`, `CallRedirectionService` | Call control and metadata only. `CallStreamingService` is a `@SystemApi` behind a system-only role. |
| `pm grant ... CAPTURE_AUDIO_OUTPUT` | Fails. The capture permissions are `signature|privileged|role`, so the shell gets "managed by role". |
| `AudioPlaybackCapture` | Captures media, game and unknown usages only. The cellular downlink is not app playback. |
| Microphone sources (`VOICE_RECOGNITION`, `VOICE_COMMUNICATION`, `MIC`) | The user's voice only. The other side is captured only acoustically, on speaker. |
| A helper run as the shell user over wireless debugging | **Open.** The Shell package holds `CAPTURE_AUDIO_OUTPUT` and `CALL_AUDIO_INTERCEPTION`, and scrcpy records `voice-call`, `voice-call-uplink` and `voice-call-downlink` this way. It must be restarted after every reboot and would not be allowed on Play. Whether Samsung's audio HAL returns real downlink audio is **[unverified]**. |

Test plan for the open route (the user places every call by hand, only to a second number they own,
never an emergency number): with the phone on the earpiece, record each of scrcpy's
`--audio-source=voice-call-downlink`, `voice-call-uplink`, `voice-call` and `mic-voice-communication`
while the far phone talks alone for 10 s with the S23's microphone covered, then the S23 talks
alone. A clean, line-level far-side voice with the microphone covered means the route works.
A quiet, echo-like voice means acoustic pickup only.

**Decision (2026-12-02):** the user removed the in-call live transcription that read only the
microphone, because a transcript without the other person misses its purpose. Recording and live
transcription stay out until this test shows a real downlink. See [phone.md](../phone.md).

Sources: AOSP `core/res/AndroidManifest.xml` and `packages/Shell/AndroidManifest.xml`;
PermissionController `roles.xml`; scrcpy `doc/audio.md` and PR #5870; Knox SDK FAQ (API
restrictions); developer.android.com/media/platform/av-capture.
