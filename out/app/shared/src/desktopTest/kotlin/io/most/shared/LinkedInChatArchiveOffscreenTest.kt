package io.most.shared

import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** An open LinkedIn chat follows the imports of its account's archive. */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class LinkedInChatArchiveOffscreenTest {
    @Test
    fun anImportThatFinishesDuringTheFirstReadIsShown() = runTest {
        val imported = LinkedInChatArchive("linkedin:fixture", "fixture-thread", 3)
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val first = CompletableDeferred<JsonElement>()
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("directory.linkedin_chat_archive", method)
                reads++
                return if (reads == 1) first.await() else MostJson.encodeToJsonElement(imported)
            }
        })
        var shown: LinkedInChatArchive? = null
        val scene = ImageComposeScene(100, 100, Density(1f), coroutineContext = coroutineContext) {
            shown = rememberLinkedInChatArchive(api, 7)
        }
        var nanos = 0L
        fun frames() = repeat(3) {
            scene.render(nanos).close()
            nanos += 16_000_000L
            runCurrent()
        }
        try {
            frames()
            assertEquals(1, reads)
            assertTrue(pushed.tryEmit(buildJsonObject { put("type", "directory.import_changed") }))
            frames()
            assertNull(shown)
            first.complete(JsonNull)
            frames()
            assertEquals(2, reads)
            assertEquals(imported, shown)
        } finally {
            scene.close()
        }
    }
}
