# Talk mode

Talk mode turns any chat into a hands-free conversation: the user holds one large button to speak,
the release sends, and replies that arrive while Talk mode is on are read aloud. It builds on the
composer's voice panel (see [views.md](views.md#composer), "Voice"), and shares its recorder and
on-device transcript (see [apps.md](apps.md#on-device-language-tools)).

## Entering and leaving

- Every composer that has the microphone also has a **Talk** button beside it: a head with sound
  waves. Tapping it turns Talk mode on for that chat; tapping it again, or Back, turns it off.
  Leaving the chat, or the app going to the background, turns it off too.
- The hub's floating buttons can include a mux button beside **+** (Settings → Talk mode →
  **Floating mux button**: **Off**, **Chat button** or **Talk button**; Off by default). **Chat
  button** opens the mux assistant's chat (see [mux-ai.md](mux-ai.md#the-conversation)); **Talk
  button** opens it with Talk mode on. Without a mux assistant account, either one opens Accounts,
  where it is added.
- Talk mode can also turn itself off after a chosen number of idle minutes: no press, no speech
  and nothing read aloud.

## The talk area

While Talk mode is on, the whole composer is one large button, with the chat's timeline above it
as usual. It shows the state ("Hold to talk", "Listening…", "Sending…", "Speaking…"), the live
level bars and the elapsed time while it listens, and the live transcript under them. A small row
holds the Talk button (to leave), a link to **Talk settings**, and **Stop speaking** while
something is read aloud.

- **Hold to talk** (the default): pressing starts recording and the live transcript; releasing
  stops, finishes the transcript and sends. A press shorter than half a second sends nothing and
  says "Hold to talk".
- **Tap to talk** (a setting): one tap starts, the next tap stops and sends.
- Sliding the finger off the button before releasing cancels: nothing is sent and the recording
  and its transcript are discarded.
- Pressing while something is being read aloud stops the reading first.
- A send happens only on the user's release (or second tap). Talk mode never sends on its own.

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

A release never leaves the talk area at "Sending…":

- The final transcript gets about 4 seconds; after that what was transcribed so far is sent, and
  the talk area says "Sent what was transcribed; the rest wasn't ready in time". If nothing was
  transcribed yet, it says "Transcription didn't finish in time" with **Retry** (wait longer) and
  **Discard**.
- Sending the voice note may take up to 60 seconds and sending the text up to 30. A send that fails
  or times out shows its reason with **Retry** (send the same voice note and text again) and
  **Discard**. A new press also discards it.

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

The settings are stored in the Core's global preferences on the device.

## mux voices

mux has two voices of its own, so reading aloud sounds the same on every device and does not
depend on the phone's text-to-speech engine. Nothing of them is in the APK: they are one optional
download, English only. The F-Droid build, which downloads no prebuilt native code, has no mux
voices and reads with the system voices.

- **What is downloaded.** The speech engine (sherpa-onnx with ONNX Runtime) and two English Piper
  voices, **Kristin** (female) and **John** (male), with the English pronunciation data of
  espeak-ng, so words the voices don't know are spelled out by their sound rather than skipped.
  Pinned versions, sources and checksums are in [apps.md](apps.md#text-to-speech-sherpa-onnx).
  On Android the download is about 51 MB and takes about 61 MB once installed; on the Mac about
  51 MB and 70 MB.
- **When it is offered.** The first time Talk mode opens, the talk area offers **Get mux voices
  (51 MB)** with **Not now**; Talk settings offer the same row until it is done. Nothing downloads
  before the user's tap, and until it is done replies use the system voice.
- **Network.** On Wi-Fi the download starts at once. On mobile data mux asks first: **Use mobile
  data** downloads now, **Wait for Wi-Fi** starts it when Wi-Fi is next available while mux runs.
  A download that loses its network continues where it stopped once it is back, from the bytes
  already saved; so does one stopped by closing mux.
- **Checks.** Each file is checked against its pinned SHA-256 before anything is installed. A
  failure shows its reason with **Retry**; a partial download stays until Retry or Delete.
- **Storage.** The voices count in Storage as on-device models, and Talk settings show their size
  with **Delete**. Deleting them returns reading aloud to the system voice.
- **Speed.** Speech is made one sentence at a time and played as each one is ready, so reading
  starts after the first sentence. On a Mac (Apple silicon, two threads) the real-time factor is
  about 0.15 for Kristin and 0.17 for John: a 4 s sentence takes under 0.7 s to make. The phone's
  factor is measured after install; the app logs it per utterance without the text.

## Platforms

- **Android** has all of Talk mode.
- **Desktop** has no microphone recorder yet, so it has no talk button and no voice panel. Its
  system voices still read aloud: the floating mux button's Chat button works, and the Talk
  button and Talk mode's reading aloud wait for the recorder. Talk settings show the voice,
  speed and pitch controls where a system voice is available (`say` on macOS), and the mux
  voices download and play on the Mac (Apple silicon) the same way as on Android.
