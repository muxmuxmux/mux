package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The preview card follows the message it is under (chat-networks.md "Link previews"). */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class LinkPreviewOffscreenTest {
    private val video = Item(id = 7, summary = "Watch https://youtu.be/dQw4w9WgXcQ")

    /** Composes the card under a message that [change] then replaces; gives the card's height before and after. */
    private fun TestScope.cardHeights(core: CoreClient = FakeCore(), change: (Item) -> Item): Pair<Int, Int> {
        val api = Api(core)
        var item by mutableStateOf(video)
        var height = -1
        val scene = ImageComposeScene(320, 320, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                Box(Modifier.onSizeChanged { height = it.height }) { LinkPreviewCard(api, item, ChatFeatures()) }
            }
        }
        var frameTime = 0L
        fun advanceFrames() {
            repeat(3) {
                Snapshot.sendApplyNotifications()
                runCurrent()
                scene.render(frameTime).close()
                frameTime += 16_000_000L
                runCurrent()
            }
        }
        try {
            advanceFrames()
            val before = height
            item = change(item)
            advanceFrames()
            return before to height
        } finally {
            scene.close()
        }
    }

    @Test
    fun anEditThatRemovesTheLinkRemovesItsCard() = runTest {
        val (before, after) = cardHeights { it.copy(summary = "Never mind", edited = true) }
        assertTrue(before > 0, "The video link has a card")
        assertEquals(0, after)
    }

    @Test
    fun theNetworksPreviewReplacesTheCardShownBeforeItArrived() = runTest {
        val (before, after) = cardHeights {
            it.copy(payload = buildJsonObject {
                put("com.beeper.linkpreviews", JsonArray(listOf(buildJsonObject {
                    put("matched_url", "https://youtu.be/dQw4w9WgXcQ")
                    put("og:title", "A walk in the park")
                    put("og:description", "Alice films the ducks")
                    put("og:site_name", "YouTube")
                })))
            })
        }
        assertTrue(before > 0, "The video link has a card")
        // The network's card has a description line the plain video card lacks.
        assertTrue(after > before, "The card grew from $before to $after")
    }

    @Test
    fun aPreviewWithAPictureLoadsItUnderACardOfTheSameLink() = runTest {
        val pictures = mutableListOf<String>()
        val fake = FakeCore()
        val core = object : CoreClient by fake {
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                if (method == "media.path") pictures += params["uri"].toString()
                return fake.call(method, params)
            }
        }
        cardHeights(core) {
            assertEquals(emptyList(), pictures)
            it.copy(payload = buildJsonObject {
                put("com.beeper.linkpreviews", JsonArray(listOf(buildJsonObject {
                    put("matched_url", "https://youtu.be/dQw4w9WgXcQ")
                    put("og:title", "A walk in the park")
                    put("og:image", "mxc://most.local/ducks")
                })))
            })
        }
        assertEquals(listOf("\"mxc://most.local/ducks\""), pictures)
    }
}
