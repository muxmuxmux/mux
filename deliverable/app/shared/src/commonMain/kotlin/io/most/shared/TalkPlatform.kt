package io.most.shared

import androidx.compose.runtime.Composable

// The platform side of Talk mode (talk-mode.md "Audio, screen and battery").

/** The system's text-to-speech voices, released when the caller leaves. */
@Composable
expect fun rememberSpeechOutput(): SpeechOutput

/** Keeps the screen awake while [enabled] and this is shown. */
@Composable
expect fun KeepScreenOn(enabled: Boolean)

/** While [enabled], a headset's play/pause button runs [onPress] (talk-mode.md, Headset button). */
@Composable
expect fun HeadsetTalkButton(enabled: Boolean, onPress: () -> Unit)

/** Talk mode's speech: the mux voices when chosen and installed, else the system voices. */
@Composable
fun rememberTalkOutput(): SpeechOutput {
    val system = rememberSpeechOutput()
    return androidx.compose.runtime.remember(system) {
        TalkSpeechRouter(system, mux = { MuxVoices.platform?.output }, muxInstalled = { MuxVoices.installed })
    }
}
