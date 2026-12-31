# Talk mode

Talk mode turns any chat into a hands-free conversation: the user holds one large button to speak,
the release sends, and replies that arrive while Talk mode is on are read aloud. It builds on the
composer's voice panel (see [views.md](views.md#composer), "Voice"), and shares its recorder and
on-device transcript (see [apps.md](apps.md#on-device-language-tools)).

## Entering and leaving

- Every composer that has the microphone also has a **Talk** button beside it: a head with sound
  waves. Tapping it turns Talk mode on for that chat; tapping it again, or Back, turns it off.
  Leaving the chat, or the app going to the background, turns it off too.
- **Settings → Mux AI → Floating Mux AI** enables the in-app bubble. Tapping the closed
  bubble opens the chat in text mode. Tap the **Talk mode** icon in the Mux AI
  composer to start listening on devices with a recorder. An already active
  capture keeps the chat in text mode. The usual microphone permission and cancellation
  rules apply.
- Talk mode can also turn itself off after a chosen number of idle minutes: no press, no speech
  and nothing read aloud.

## Android assistant shortcut

In **Settings → Talk mode → Android assistant shortcut**, select **mux** as the digital assistant
in Android settings. While the phone is unlocked, the system assistant gesture or button opens
Floating Mux AI over the app on screen. Back, tapping outside the panel, or closing it returns to
that app. An explicit link to Mux settings or another Mux screen opens the app.

The panel uses the selected Mux AI provider and the active Mux profile, even if the in-app floating
button is hidden. If the provider is ready, the shortcut starts Talk after the usual microphone
permission. The Android permission dialog belongs to the assistant surface and returns to it.
Tap the Talk area to send, or cancel to discard the recording. Dismissing or leaving the panel
cancels recording. Incognito pauses Mux AI, and changing profiles closes the open assistant panel.
In native sessions, Mux asks Android to withhold the other app’s text, screenshots and assist
context. The compatibility panel ignores any assist context Android passes to it.

The gesture and buttons depend on the phone. On Android 12 and newer, newly selected Mux
assistant sessions use Android’s assistant layer. Android can also dispatch the shortcut directly
to Mux’s translucent assistant panel. Neither route starts the main Mux screen for the gesture.
Use Android's defaults to change assistants. The shortcut never listens for a wake phrase.

## The talk area

While Talk mode is on, the whole composer is one large button, with the chat's timeline above it
as usual. It shows the state ("Hold to talk", "Listening…", "Sending…", "Speaking…"), the live
level bars and the elapsed time while it listens, and the live transcript under them. The header
shows **Exit Talk** and an overflow menu with **Talk settings**. **Stop speaking** appears while
something is read aloud.

- **Hold to talk** (the default): pressing starts recording and the live transcript; releasing
  stops, finishes the transcript and sends. A press shorter than half a second sends nothing and
  says "Hold to talk".
- **Tap to talk** (a setting): one tap starts, the next tap stops and sends.
- Sliding the finger off the button before releasing cancels: nothing is sent and the recording
  and its transcript are discarded.
- Pressing while something is being read aloud stops the reading first.
- **Restart listening** discards the current recording and live transcript, then starts a new
  recording. Tap the Talk area to send that new take. A recording started from the Mux AI
  **Talk** button also sends only when you tap the Talk area.
- **Cancel recording**, leaving Talk and closing the panel discard a take started by a tap or
  restart. Afterward, the usual Hold or Tap to talk preference applies. Talk mode sends only
  after your release or send tap.

### What a press sends

Talk settings choose what a release sends:

- **Text** (the default): the transcript, as the composer's own Send would send it: as a reply
  when one is set, in the composer's send mode, and to the channel the composer has selected.
  An empty transcript sends nothing and says "Nothing heard".
- **Voice note**: the recording as a voice note, where the chat takes voice notes (see
  [chat-networks.md](chat-networks.md#sending-media)). Elsewhere the transcript is sent as text,
  and the talk area says so once.
- **Both**: the voice note, then the transcript as text. Where the chat takes no voice notes, only
  the text.

Talk shows an early transcript while the user is speaking. It finishes every recorded speech
chunk with the full recognizer before sending anything that requires a transcript. It shows the
amount of audio fully transcribed and offers **Cancel** during preparation and recognition.
Cancel stops the send and keeps the recording for **Retry** or **Discard** while Talk stays open.
Recognition errors also keep the audio and offer those controls. A new press discards the old take.

Talk has no recording duration limit for text. It uses private temporary storage for speech audio
and processes bounded chunks. A recording or storage failure is shown and prevents automatic sending
of the captured prefix. Voice-note delivery still depends on the chat's supported format and
duration. If Both exceeds a known voice duration limit, Talk sends the complete text and says why
the voice note was skipped. Text is submitted as one complete message. A destination can reject it
due to its own limits. The mux assistant keeps the full message in chat, and reports a context error
if its model cannot accept the prompt. The voice panel's shorter final wait is separate from Talk.

Sending the voice note may take up to 60 seconds and sending the text up to 30. A send failure
shows its reason and keeps the recording for **Retry** or **Discard**. **Use as draft** returns
the complete transcript to the composer for editing or a required translation preview.
If delivery times out, Talk keeps the recording and asks the user to check the chat before
sending again.

### Loading speech

The speech model takes a few seconds to load into memory the first time (longer for the small
model), so mux loads it ahead of the first press. On Android, Talk uses the multilingual model from
Voice and translation settings by default. The user can download and select **Fast English (FUTO)**
for short English dictation. Talk uses the selected model for previews and final recognition.


- Talk starts warming the installed speech model and reading its saved settings when the user
  requests Talk. For the Android assistant, warmup runs while the assistant prepares the provider,
  microphone permission and recording. The selected installed mux voice can warm separately while
  speech loads. Loading also starts when the mux chat opens or the user presses the microphone.
  Other composers do no warmup just by showing the microphone.
- When the active installed model changes while Talk mode is open, the selected model loads.
  With multiple installed models, preloading uses the saved selection. Warmup itself downloads
  no models and starts no recording.
- While it loads, the talk area says "Loading speech… hold to talk" (or "tap to talk"). Pressing
  works at once: the recording starts and shows "Listening… · Loading speech model" while the
  model loads, then displays the transcript as it becomes available. A released recording shows
  "Preparing speech model…" while the engine is occupied or the selected model is loading,
  then "Finishing transcript…" during recognition.
- Talk waits for the engine and model until they are ready, preparation fails, or the user cancels.
  Recognition has no elapsed-time cutoff in Talk. A model download is separate from processing a recording.
- The model stays loaded while Talk mode or the voice panel is open and for 3 minutes after, so a
  press never waits for it again. Memory pressure frees it after that; critical memory pressure
  frees it at any time, and the next press loads it again.

Without a speech model, Text sends nothing; the talk area offers **Get a speech model**, as the
voice panel does. Voice note still works.

## Reading replies aloud

- While Talk mode is on, every message that arrives in that chat from someone else, or from the mux
  assistant, is read aloud with the system's text-to-speech voices, one after another. Messages
  that arrived before Talk mode turned on are never read.
- Text messages read their text. A photo, video, file, voice note, sticker or location reads a
  short description ("a photo", "a voice message"). Reactions, receipts, typing and system events
  are not read.
- In a group, a setting (on by default) starts each one with the sender's name: "Alice says: …".
- **Read incoming messages aloud** can be turned off; Talk mode then only sends.
- **mux assistant replies.** A setting chooses **as it streams** (each sentence is read as soon as
  it is complete) or **when it is complete** (the stored reply is read once). Approval cards and
  tool cards are not read; the talk area shows "mux is asking for approval" and the user approves
  in the timeline as usual.
- Reading aloud never marks anything read beyond what the open chat already does: Talk mode
  sends no extra read receipts or presence, and Incognito applies as in any open chat (see
  [safety.md](safety.md)).

## Speak one message

Open a message's action menu and choose **Speak aloud** to read its original displayed text.
The action is available for readable chat messages and mux assistant replies on Android and
Mac. Formatting is removed for speech. Empty messages and attachments without readable text
have no speech action. The selected speaker uses Talk's local voice routing. Starting speech
replaces the current playback, and **Stop speaking** ends it. The action only plays the text
locally.

## Friends' voices

Talk mode can read a person's messages in a synthetic copy of their own voice, built on the
device from voice notes they sent or from a sample recorded in mux. It is opt-in per person, and
the safeguards in [safety.md](safety.md#synthetic-voices) apply throughout.

### The Voice clone page

The contact profile's ⋮ menu has **Voice clone** (see [views.md](views.md#profile-menu)) on Android.
It opens the person's Voice clone page. On the user's own profile it builds the user's own voice
(see [Your own voice for mux](#your-own-voice-for-mux)):

- **Clips from their chats**: what the person sent that has their voice, across all their networks
  and chats, 1:1 and group:
  - **Voice note**: voice messages and audio files;
  - **Video**: videos and round video notes, whose sound track is used;
  - **Story**: their stories and statuses (WhatsApp status, Instagram, Facebook, Telegram and Signal
    stories) with a video or audio, while their media is on the device.

  A clip qualifies only when its sender identity belongs to this person and it is not the user's own
  (`from_me`). Media that is not on the device is left out: mux cannot fetch old media from the
  networks again, so the page says how many of the person's clips have no media on this device. If
  the clips can't be loaded it says so with **Retry**.
- **Your samples**: **Record a sample** records in mux, for example while the friend reads the
  shown prompt aloud. **Audio file** and **Video** pick a recording from the device with the system
  pickers. On return with a file, mux shows **Importing sample…** while it copies the file into
  private storage. When the copy finishes, the sample appears checked. mux reports a read failure
  or that no file was selected. Samples are listed as **Recorded** or
  **From device**, with **Play**, a checkbox and **Delete**.
- Newest first, each clip shows its type, length, date and where it is from (network and chat, or
  the sample's kind), **Play**, a checkbox, and a quality hint once checked: the seconds of speech
  found, the noise level (Clean, Some noise, Noisy), **One speaker** or **More than one voice**, and
  **May be someone else** when its voice differs from the person's other clips. A clip with no sound
  says **No sound**. Clip checks examine the first two minutes of audio. Build examines the first
  three minutes of each selected clip. To use later speech, pick a trimmed clip. A video from a chat shows a thumbnail decoded from its local file when
  available. The clip's usual checkbox and **Play** remain available if the thumbnail cannot be read.
- The first time the page opens with no selection, the best three to five clips are checked: clean,
  one speaker, their usual voice, at least five seconds of speech each. The user can change the selection freely.
- **Build voice** needs the voice clone model (see below) and the consent confirmation. It
  processes the selected clips on the device: finds the speech, drops silence, reduces noise,
  and checks for one dominant speaker against a real speech segment. If no speaker dominates, the page
  asks for clips with one voice. From the matching segments it builds
  a reference of up to ten seconds including pauses, matching the Pocket TTS conditioning window.
  mux selects the best usable speech within that window before restoring source order. Very quiet
  fragments are dropped and peaks are levelled without clipping. With less than five seconds of
  usable speech, the page asks for clearer or longer clips. Use clips with one speaker and little
  background sound. Rebuild an existing voice to apply the new reference selection.
- **Preview** reads a test sentence in the new voice. **Use this voice** accepts it for Talk and
  **Speak aloud**. **Discard** deletes it. The contact page shows whether the voice is enabled, the
  model is installed, and **Read people in their own voices** is on. The page can enable that
  setting after the contact voice is accepted.
- Once a voice exists the page shows when it was built and from how many clips, with **Preview**,
  **Rebuild** (with the current selection), **Turn off** or **Turn on**, and **Delete voice**.
  Deleting removes the voice, the processed audio and the samples; the chats' messages and the
  device's own files are never touched.

### Consent

Before the first build for a person the page asks the user to confirm: "I have <name>'s permission
to create a synthetic copy of their voice." Building is impossible without it. The confirmation and
its date are stored with the voice and shown on the page. Deleting the voice deletes the
confirmation too.

### The voice clone model

**Settings → Talk mode → Friends' voices** offers the voice clone model, downloaded on a tap and
checked against pinned sizes and SHA-256 hashes, like the speech models (see
[apps.md](apps.md#on-device-language-tools)). It is about 230 MB and has these parts:

- Kyutai's Pocket TTS, the int8 sherpa-onnx export (CC-BY-4.0), which speaks in a voice taken
  from a reference clip;
- Silero VAD (MIT), which finds the speech;
- GTCRN (MIT), which reduces noise;
- 3D-Speaker CAM++ (Apache-2.0), which tells speakers apart.

They run on the sherpa-onnx runtime (Apache-2.0). The settings screen credits Kyutai and lists the
licences. **Delete model** removes it. Voices stay until they are deleted, but they cannot speak
without the model.

The same settings section has **Read people in their own voices** (on by default; off makes every
message use the normal voice) and **Delete all synthetic voices**.

### Languages

The model speaks English only. Other languages wait for a later model. The page shows "Not available
for <language> yet" when most of the person's transcribed voice notes and recent messages are in
another language. In Talk mode a message is read in the cloned voice only when it is identified
as English. Anything else, or a message whose language cannot be told, is read in the normal
voice.

### Reading in a cloned voice

- Talk and **Speak aloud** use the accepted voice only for messages tied to that person's sender
  identity. If several voices claim that identity, playback uses the normal voice. Their exact
  text is read; descriptions ("a photo"), translations and anything generated are read in the
  normal voice.
- In a group, "Alice says:" is read in the normal voice, then her message in hers.
- A friend's cloned voice never reads the mux assistant, the user's own messages or anything sent.
  The mux assistant can speak only in the user's own voice (see [Your own voice for mux](#your-own-voice-for-mux)).
- While a cloned voice speaks, the talk area shows "Synthetic voice · <name>" beside
  "Speaking…".
- Speed applies to cloned voices; pitch does not.
- When the model is missing, the voice is off, or synthesis fails, the message is read in the
  normal voice without any notice.

### Your own voice for mux

The user decided that the mux assistant may speak in a synthetic copy of the user's own voice. Only
the user's own voice can do this, never a friend's.

- The user's own profile also has **Voice clone** in its ⋮ menu. Its page builds **My voice** from the
  voice notes, videos and stories the user sent, and from samples recorded or picked on the
  device, with the same steps, checks and controls as a friend's page. Instead of the permission
  question it asks the user to confirm that the clips are their own voice.
- **Settings → Talk mode → mux's voice** chooses the voice of the mux assistant's replies:
  **Same as Talk voice** (the default), **System voice**, a system voice, the mux voices, or **My
  voice** while the user's own voice is built and turned on. On supported Android builds,
  **Set up my voice** in the same section opens the owner's Voice clone page, as does **Voice clone**
  in the mux assistant profile menu. From that profile menu, **Build and use for mux** builds and
  selects the owner's voice automatically after success. A Talk voice choice changed during the build
  takes precedence. The other entry points build a draft for preview and **Use this voice**.
  If a voice was already accepted, **Use for mux** selects it without rebuilding. A later choice
  in Talk settings takes precedence. This selection applies to mux assistant replies across profiles.
  After the voice is built, **Manage my voice** returns to the page.
- **My voice** reads the mux assistant's replies in Talk mode, as they stream or when complete, in
  English only. Anything else, and every failure, falls back to the Talk voice. While it speaks the
  talk area shows "Synthetic voice · You". Queued replies use the selection when playback starts.
- The choice can never point at a friend's voice. The app only resolves **My voice** to a voice built
  on the user's own profile, and a friend's voice never reads the mux assistant.
- The user's voice has the same protections as a friend's: it stays on the device, is never
  exported, and is never used for anything sent or for calls.

## Audio, screen and battery

- Reading aloud asks for transient audio focus that lets other audio duck, and stops when another
  app takes focus for a call or for playback. Recording asks for exclusive transient focus, so
  media pauses while the user speaks. During a phone call Talk mode neither records nor reads.
- **Keep the screen on** (on by default) keeps the screen awake while Talk mode is on in the
  foreground. It never runs in the background: going to the background turns Talk mode off.
- Nothing listens between presses: the microphone runs only while the button is held (or between
  the two taps), so Talk mode costs no battery while idle.
- **Headset button** (off by default, Android): while Talk mode is on, the play/pause button of a
  wired or Bluetooth headset acts as Tap to talk: one press starts, the next stops and sends.
  Whether every headset delivers its button to mux while another app last played media is
  **[unverified]**.

## Talk settings

Settings → **Talk mode**, also opened from the talk area:

- **Voice**: the **mux voices** first (see below): **Kristin** (female) and **John** (male),
  or, until they are downloaded, one row that offers the download with its size. Then **System
  voice** (the voice selected in the phone's text-to-speech settings), then every voice already
  installed on the device, grouped by language with the device's language first. Each voice has
  **Preview**. Voices that would need a download or a network connection are not listed, and a
  locale's alias of its default voice is not listed twice. Until the user picks a voice, replies
  are read with Kristin once the mux voices are downloaded, and with the system voice before.
  **Speed** and **Pitch** sliders (0.5× to 2×, 1× by default); the mux voices take Speed and
  have no Pitch.
- **Press to talk**: **Hold to talk** or **Tap to talk**.
- **A press sends**: **Text**, **Voice note** or **Both**.
- **Read incoming messages aloud**: on or off; **Say who is speaking in groups**: on or off.
- **mux assistant replies**: **As it streams** or **When it is complete**.
- **Keep the screen on**: on or off.
- **Leave Talk mode after**: Never, 2, 5, 10 or 30 minutes idle (5 by default).
- **Headset button as talk button** (Android): on or off.
- **Floating mux button**: Off, Chat button or Talk button.
- **mux's voice**: **Same as Talk voice**, **System voice**, a system voice, the mux voices, or **My
  voice** (see [Your own voice for mux](#your-own-voice-for-mux)).
- **Friends' voices** (Android): the voice clone model, **Read people in their own voices**, and
  **Delete all synthetic voices** (see [Friends' voices](#friends-voices)).

The settings are stored in the Core's global preferences on the device.

## mux voices

mux has two voices of its own, so reading aloud sounds the same on every device and does not
depend on the phone's text-to-speech engine. They run on the same on-device speech engine as
friends' voices (sherpa-onnx, already in the app); only their voice data is downloaded, on the
user's tap, English only. They are Android only, and the F-Droid edition has none.

- **What is downloaded.** Two English Piper voices, **Kristin** (female) and **John** (male),
  and an English pronunciation dictionary: about 48 MB to download and 43 MB once installed.
  No program code is downloaded. Pinned sources and checksums are in
  [apps.md](apps.md#text-to-speech-sherpa-onnx).
- **Words outside the dictionary.** The dictionary has about 168,000 English words. A word it
  doesn't have (a rare name, slang, a typo) can't be pronounced by the mux voices, so a sentence
  with such a word is read with the system voice instead and nothing is left out. mux logs only how
  many sentences went to the system voice, never the words.
- **When it is offered.** The first time Talk mode opens, the talk area offers **Get mux voices
  (48 MB)** with **Not now**; Talk settings offer the same row until it is done. Nothing downloads
  before the user's tap, and until it is done replies use the system voice.
- **Network.** On Wi-Fi the download starts at once. On mobile data mux asks first: **Use mobile
  data** downloads now, **Wait for Wi-Fi** starts it when Wi-Fi is next available while mux runs.
  A download that loses its network continues where it stopped once it is back, from the bytes
  already saved; so does one stopped by closing mux.
- **Checks.** Each file is checked against its pinned SHA-256 before anything is installed. A
  failure shows its reason with **Retry**; a partial download stays until Retry or Delete.
- **Storage.** The voices count in Storage as on-device models, and Talk settings show their size
  with **Delete**. Deleting them returns reading aloud to the system voice.
- **Speed and memory.** Speech is made one sentence at a time and played as each one is ready, so
  reading starts after the first sentence. The mux voices and friends' voices share one speech
  thread, so they never synthesize at the same time, and a voice is unloaded when Talk mode
  closes. The phone's real-time factor is measured after install; the app logs it per utterance
  without the text.

## Platforms

- **Android** has all of Talk mode.
- **Desktop** has no microphone recorder yet, so it has no talk button and no voice panel. Its
  system voices still read aloud. The floating Mux AI text composer works, and recording in Talk
  waits for a desktop recorder. Talk settings show the voice,
  speed and pitch controls where a system voice is available (`say` on macOS).
- **Friends' voices** and the **mux voices** are Android only for now. The F-Droid edition has neither, because
  sherpa-onnx is a prebuilt native library.
