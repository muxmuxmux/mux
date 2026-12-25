package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals

/** The live shares screen reads the core only while the app is on screen ([AppForeground]). */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class LiveSharesForegroundOffscreenTest {
    @Test
    fun theSharesAreNotReadWhileTheAppIsInTheBackground() = runTest {
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("live.list", method)
                reads++
                return JsonArray(emptyList())
            }
        })
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        val scene = ImageComposeScene(360, 640, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme { LiveSharesScreen(api, onBack = {}) }
        }
        fun seconds(count: Int) = repeat(count) {
            scene.render(testScheduler.currentTime * 1_000_000).close()
            advanceTimeBy(1_000)
        }
        try {
            seconds(2)
            assertEquals(1, reads)
            AppForeground.set(false)
            seconds(60)
            assertEquals(1, reads)
            AppForeground.set(true)
            seconds(2)
            assertEquals(2, reads)
            seconds(15)
            assertEquals(3, reads)
        } finally {
            scene.close()
            AppForeground.set(foreground)
        }
    }
}
