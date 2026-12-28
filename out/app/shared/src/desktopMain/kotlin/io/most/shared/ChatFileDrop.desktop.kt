package io.most.shared

import androidx.compose.foundation.border
import androidx.compose.foundation.draganddrop.dragAndDropTarget
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.draganddrop.DragAndDropEvent
import androidx.compose.ui.draganddrop.DragAndDropTarget
import androidx.compose.ui.draganddrop.awtTransferable
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.awt.datatransfer.DataFlavor
import java.awt.datatransfer.Transferable
import java.awt.dnd.DnDConstants.ACTION_COPY
import java.awt.dnd.DropTargetDragEvent
import java.awt.dnd.DropTargetDropEvent
import java.io.File
import java.net.URI
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.Path

private fun uriListFlavor(transfer: Transferable): DataFlavor? =
    DataFlavor.selectBestTextFlavor(transfer.transferDataFlavors.filter { it.isMimeTypeEqual("text/uri-list") }.toTypedArray())

private fun Transferable.offersFiles(): Boolean =
    isDataFlavorSupported(DataFlavor.javaFileListFlavor) || uriListFlavor(this) != null

internal fun droppedLocalPaths(transfer: Transferable): List<Path> {
    val paths = if (transfer.isDataFlavorSupported(DataFlavor.javaFileListFlavor)) {
        val files = transfer.getTransferData(DataFlavor.javaFileListFlavor) as? List<*>
            ?: error("The drop did not contain a file list")
        files.map { (it as? File ?: error("The drop included something other than a file")).toPath() }
    } else {
        val flavor = uriListFlavor(transfer) ?: error("Drop local files from Finder")
        flavor.getReaderForText(transfer).buffered().useLines { lines ->
            lines.map(String::trim).filterNot { it.isEmpty() || it.startsWith('#') }.map { line ->
                val uri = URI(line)
                require(uri.scheme.equals("file", ignoreCase = true) && uri.rawAuthority == null)
                Path.of(uri)
            }.toList()
        }
    }
    require(paths.isNotEmpty() && paths.all(Path::isAbsolute))
    return paths
}

internal fun readDroppedFiles(paths: List<Path>): List<PickedFile> = paths.map { path ->
    require(Files.isRegularFile(path, NOFOLLOW_LINKS) && Files.isReadable(path))
    desktopPickedFile(path.toFile())
}

@OptIn(ExperimentalComposeUiApi::class)
@Composable
internal actual fun chatFileDropModifier(host: ChatFileDropHost): Modifier {
    val scope = rememberCoroutineScope()
    var hovered by remember(host) { mutableStateOf<ChatFileDropReceiver?>(null) }
    val target = remember(host, scope) {
        object : DragAndDropTarget {
            private var owner: ChatFileDropReceiver? = null
            private val pending = Mutex()

            override fun onStarted(event: DragAndDropEvent) {
                owner = host.receiver
            }

            override fun onEntered(event: DragAndDropEvent) {
                hovered = owner?.takeIf(host::isCurrent)
            }

            override fun onExited(event: DragAndDropEvent) {
                hovered = null
            }

            override fun onEnded(event: DragAndDropEvent) {
                owner = null
                hovered = null
            }

            override fun onDrop(event: DragAndDropEvent): Boolean {
                val receiver = owner?.takeIf(host::isCurrent) ?: return false
                val drop = event.nativeEvent as? DropTargetDropEvent ?: return false
                if (drop.sourceActions and ACTION_COPY == 0) return false
                // Compose accepts the source's selected action. A chat drop only takes a copy.
                if (drop.dropAction != ACTION_COPY && runCatching { drop.acceptDrop(ACTION_COPY) }.isFailure) return false
                val paths = runCatching { droppedLocalPaths(event.awtTransferable) }.getOrElse {
                    receiver.error("Drop local files from Finder.")
                    return false
                }
                scope.launch {
                    pending.withLock {
                        if (!host.isCurrent(receiver)) return@withLock
                        val files = withContext(Dispatchers.IO) { runCatching { readDroppedFiles(paths) } }
                        if (!host.isCurrent(receiver)) return@withLock
                        files.onSuccess { host.deliver(receiver, it) }
                            .onFailure { receiver.error("One or more files couldn’t be opened. Choose readable files from Finder.") }
                    }
                }
                return true
            }
        }
    }
    val drop = Modifier.dragAndDropTarget(
        shouldStartDragAndDrop = { event ->
            val drag = event.nativeEvent as? DropTargetDragEvent
            drag != null && drag.sourceActions and ACTION_COPY != 0 &&
                host.receiver?.ready?.invoke() == true &&
                runCatching { event.awtTransferable.offersFiles() }.getOrDefault(false)
        },
        target = target,
    )
    return if (hovered?.let(host::isCurrent) == true) drop.border(2.dp, MaterialTheme.colorScheme.primary) else drop
}
