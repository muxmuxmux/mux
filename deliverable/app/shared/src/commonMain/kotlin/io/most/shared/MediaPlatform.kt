package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.ImageBitmap

// The platform side of sending and playing media (views.md "Attachments and emoji").

/** A file the user picked or recorded, copied to a temporary path the app owns. */
data class PickedFile(
    val path: String,
    val mime: String,
    val name: String,
    val width: Int = 0,
    val height: Int = 0,
    val durationMs: Int = 0,
    val waveform: List<Int> = emptyList(),
)

/** The system pickers the attachment sheet opens. */
enum class PickSource { Camera, Gallery, File, Contact, Event }

/**
 * Opens the system picker for a source. [onPicked] gets the copied file, or null after cancellation.
 * [onGalleryPicked] opts into a multiple-file Gallery result, empty after cancellation.
 */
@Composable
expect fun rememberPicker(
    onPicked: (PickSource, PickedFile?) -> Unit,
    onError: (String) -> Unit,
    onGalleryPicked: ((List<PickedFile>) -> Unit)? = null,
): (PickSource) -> Unit

/** Records one voice note as Ogg Opus, asking for the microphone permission first. */
interface VoiceRecorder {
    /** Starts recording; [onStarted] runs once the permission is granted and recording runs. */
    fun start(onStarted: () -> Unit, onError: (String) -> Unit)
    /** Stops and returns the note, or null when nothing was recorded. */
    fun stop(): PickedFile?
    fun cancel()
    /** The current input level, 0–100, for the recording indicator. */
    fun level(): Int
}

@Composable
expect fun rememberVoiceRecorder(): VoiceRecorder

/** Gets the current position once, asking for the location permission first. */
@Composable
expect fun rememberLocationRequest(
    onLocation: (lat: Double, lng: Double) -> Unit,
    onError: (String) -> Unit,
    permissionError: String = "mux needs the location permission to send where you are",
): () -> Unit

/** Opens a stored file in the system's viewer (videos, documents, contact cards, events). */
@Composable
expect fun rememberFileOpener(onError: (String) -> Unit): (path: String, mime: String) -> Unit

/** Plays one audio file at a time. */
interface AudioPlayer {
    /** Plays [path], or pauses it when it is already playing. */
    fun toggle(path: String)
    fun isPlaying(path: String): Boolean
    /** Playback position of [path] in milliseconds, or 0 when it is not the current file. */
    fun positionMs(path: String): Int
}

@Composable
expect fun rememberAudioPlayer(): AudioPlayer

/** Opens a web link, in the app that handles it (Messenger for messenger.com threads). */
@Composable
expect fun rememberUrlOpener(onError: (String) -> Unit): (url: String) -> Unit

/** The first frame of a video, scaled down to [maxSize], or null. */
expect fun loadVideoFrame(path: String, maxSize: Int): ImageBitmap?
