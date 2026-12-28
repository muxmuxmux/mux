package io.most.shared

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import java.awt.datatransfer.DataFlavor
import java.awt.datatransfer.StringSelection
import java.awt.datatransfer.Transferable
import java.awt.datatransfer.UnsupportedFlavorException
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChatFileDropOffscreenTest {
    @Test
    fun onlyExplicitLocalFileFlavorsAreRead() {
        val path = Files.createTempFile("mux drop ", ".png")
        try {
            val uriList = DataFlavor("text/uri-list;class=java.lang.String")
            val uri = path.toUri().toASCIIString()
            assertEquals(listOf(path), droppedLocalPaths(transfer(uriList, "# Files\r\n$uri\r\n")))
            assertFailsWith<IllegalStateException> { droppedLocalPaths(StringSelection(uri)) }
            assertFailsWith<IllegalArgumentException> {
                droppedLocalPaths(transfer(uriList, "$uri\r\nhttps://example.com/image.png\r\n"))
            }
            assertFailsWith<IllegalArgumentException> { readDroppedFiles(listOf(path.parent)) }
            assertFailsWith<IllegalArgumentException> { readDroppedFiles(listOf(path.resolveSibling("missing-${path.fileName}"))) }
        } finally {
            Files.deleteIfExists(path)
        }
    }

    @Test
    fun nativeFileListStagesInTheExactOpenComposerWithoutSending() = runTest {
        val picture = Files.createTempFile("mux photo ", ".png")
        val document = Files.createTempFile("mux document ", ".pdf")
        val input = transfer(DataFlavor.javaFileListFlavor, listOf(picture.toFile(), document.toFile()))
        val requestLog = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                requestLog += method
                return JsonNull
            }
        })
        val selectedChat = mutableStateOf(17L)
        val text = mutableStateOf("Existing text")
        var errorText: String? = null
        var explicitSends = 0
        lateinit var host: ChatFileDropHost
        lateinit var attachments: ComposerAttachments
        val scene = ImageComposeScene(480, 360, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                ChatThreadBody(PaddingValues()) {
                    val currentHost = checkNotNull(LocalChatFileDrop.current)
                    val channel = PersonChannel(selectedChat.value, "fixture-account", "signal", kind = "dm")
                    ReplyComposer(listOf(channel), emptyList(), ReplyTarget.Existing(channel), false, {},
                        text.value, { text.value = it }, api = api, onSend = { explicitSends++ },
                        leading = {
                            val currentDraft = checkNotNull(LocalComposerAttachments.current)
                            SideEffect { host = currentHost; attachments = currentDraft }
                            ComposerMediaButtons(api, channel.id,
                                MediaFeatures(kinds = mapOf("image" to MediaKind(), "file" to MediaKind())),
                                onInsertText = { text.value += it }, onError = { errorText = it })
                        })
                }
            }
        }
        try {
            fun frame() = repeat(8) {
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
                runCurrent()
            }
            frame()
            val initialReceiver = assertNotNull(host.receiver)
            val files = readDroppedFiles(droppedLocalPaths(input))
            assertTrue(host.deliver(initialReceiver, files))
            frame()
            assertEquals(listOf(picture.toString(), document.toString()), attachments.files.map { it.file.path })
            assertEquals(listOf("image", "file"), attachments.files.map { it.kind })
            assertEquals("Existing text", text.value)
            assertEquals(null, errorText)

            selectedChat.value = 18L
            frame()
            assertFalse(host.deliver(initialReceiver, files))
            assertTrue(attachments.files.isEmpty())
            assertEquals(18L, attachments.route?.chat)
            assertEquals(0, explicitSends)
            assertTrue(requestLog.none { it.startsWith("channel.send") })
            assertTrue(Files.exists(picture) && Files.exists(document))
        } finally {
            scene.close()
            Files.deleteIfExists(document)
            Files.deleteIfExists(picture)
        }
    }

    private fun transfer(flavor: DataFlavor, value: Any): Transferable = object : Transferable {
        override fun getTransferDataFlavors(): Array<DataFlavor> = arrayOf(flavor)
        override fun isDataFlavorSupported(candidate: DataFlavor): Boolean = candidate == flavor
        override fun getTransferData(candidate: DataFlavor): Any {
            if (!isDataFlavorSupported(candidate)) throw UnsupportedFlavorException(candidate)
            return value
        }
    }
}
