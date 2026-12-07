package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.ui.Alignment
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.withContext
import java.io.File
import java.nio.file.Files
import kotlin.math.roundToInt

@Composable
internal actual fun ViewerVideoPlayer(
    path: String, mime: String, modifier: Modifier, ownership: PhotoVideoPlayback, loopSilently: Boolean,
    onPlayback: (Boolean) -> Unit,
) {
    val owner = LocalMacEmailWindow.current
    val density = LocalDensity.current.density
    val report by rememberUpdatedState(onPlayback)
    var bounds by remember { mutableStateOf(Rect.Zero) }
    // Keep the native picture below Compose's top actions and above the gallery details.
    var activeHandle by remember { mutableStateOf(0L) }
    var activeLease by remember { mutableStateOf<PhotoVideoPlayback.Lease?>(null) }
    var playing by remember(path) { mutableStateOf(true) }
    Box(modifier) {
        Box(Modifier.fillMaxSize().padding(top = 64.dp, bottom = 96.dp)
            .onGloballyPositioned { bounds = it.boundsInWindow() })
        if (!loopSilently && activeHandle != 0L) {
            TextButton(modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 48.dp), onClick = {
                if (activeLease?.active == true) {
                    playing = !playing
                    MacMediaActions.playVideo(activeHandle, playing)
                }
            }) { Text(if (playing) "Pause video" else "Play video", color = Color.White) }
        }
    }
    val positioned = bounds.width > 0 && bounds.height > 0
    LaunchedEffect(path, mime, owner, ownership, loopSilently, positioned, density) {
        if (!positioned) return@LaunchedEffect
        if (owner == null || !MacEmailNative.available) {
            report(false)
            return@LaunchedEffect
        }
        var alias: File? = null
        // Stop the old player synchronously before the new player can start.
        var handle = 0L
        val lease = ownership.acquire {
            if (handle != 0L) MacMediaActions.closeVideo(handle)
        }
        try {
            withContext(Dispatchers.IO) { alias = videoFileAlias(path, mime) }
            if (!lease.active) return@LaunchedEffect
            handle = MacMediaActions.openVideo(owner, MacEmailNative.jawt, alias?.path ?: path, loopSilently)
            if (handle == 0L) {
                report(false)
                return@LaunchedEffect
            }
            activeLease = lease
            activeHandle = handle
            playing = true
            var reported = false
            snapshotFlow { bounds }.collectLatest { frame ->
                if (!lease.active) return@collectLatest
                fun points(value: Float) = (value / density).roundToInt()
                MacMediaActions.placeVideo(handle, points(frame.left), points(frame.top),
                    points(frame.width), points(frame.height))
                while (lease.active && !reported) {
                    val state = MacMediaActions.videoState(handle)
                    if (state != 0) {
                        reported = true
                        report(state > 0)
                    } else {
                        delay(50)
                    }
                }
            }
        } catch (_: UnsatisfiedLinkError) {
            report(false)
        } finally {
            activeHandle = 0L
            activeLease = null
            lease.close()
            alias?.let { file -> file.delete(); file.parentFile?.delete() }
        }
    }
}


// AVFoundation can use a format suffix when Core's local blob has a digest for its filename.
internal fun videoFileAlias(path: String, mime: String, directory: File? = null): File? {
    val source = File(path)
    return runCatching {
        val format = localMediaFormat(source.name, mime, source::inputStream) ?: return null
        if (galleryExtension(source.name) == format.extension) return null
        val folder = if (directory == null) Files.createTempDirectory("mux-viewer-video-")
            else Files.createTempDirectory(directory.toPath(), "mux-viewer-video-")
        try {
            Files.createLink(folder.resolve("video.${format.extension}"), source.toPath()).toFile()
        } finally {
            if (Files.list(folder).use { it.findAny().isEmpty }) Files.deleteIfExists(folder)
        }
    }.getOrNull()
}
