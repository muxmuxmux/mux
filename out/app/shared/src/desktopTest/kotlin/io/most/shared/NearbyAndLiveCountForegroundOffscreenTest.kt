package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

/** The hub's live count and nearby tiles read the core only while the app is on screen ([AppForeground]). */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class NearbyAndLiveCountForegroundOffscreenTest {
    /** Composes [content] and counts its core reads, all of which are [expected]; events reach it through `emit`. */
    private fun TestScope.counting(
        expected: String, content: @Composable (Api) -> Unit,
        steps: (reads: () -> Int, emit: (String) -> Unit, seconds: (Int) -> Unit) -> Unit,
    ) {
        var reads = 0
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals(expected, method)
                reads++
                return JsonArray(emptyList())
            }
        })
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        val scene = ImageComposeScene(100, 100, Density(1f), coroutineContext = coroutineContext) { content(api) }
        fun seconds(count: Int) = repeat(count) {
            scene.render(testScheduler.currentTime * 1_000_000).close()
            advanceTimeBy(1_000)
        }
        try {
            steps({ reads }, { type -> pushed.tryEmit(buildJsonObject { put("type", type) }) }, ::seconds)
        } finally {
            scene.close()
            AppForeground.set(foreground)
        }
    }

    @Test
    fun theLiveCountIsNotReadInTheBackground() = runTest {
        counting("live.map", { api -> rememberLiveSharingCount(api, enabled = true) }) { reads, emit, seconds ->
            seconds(5)
            assertEquals(1, reads())
            emit("item.changed")
            seconds(5)
            assertEquals(2, reads())
            AppForeground.set(false)
            repeat(10) { emit("item.changed"); seconds(5) }
            assertEquals(2, reads())
            AppForeground.set(true)
            seconds(1)
            assertEquals(3, reads(), "The changes made in the background are read on return")
        }
    }

    @Test
    fun nearbyTilesAreReadOnceOnReturn() = runTest {
        counting("nearby.endpoints", { api -> rememberNearbyEndpoints(api, null, visible = true, pollLocal = true) }) { reads, _, seconds ->
            seconds(5)
            assertEquals(1, reads())
            seconds(15)
            assertEquals(2, reads())
            AppForeground.set(false)
            seconds(120)
            assertEquals(2, reads())
            AppForeground.set(true)
            seconds(5)
            assertEquals(3, reads())
        }
    }
}
