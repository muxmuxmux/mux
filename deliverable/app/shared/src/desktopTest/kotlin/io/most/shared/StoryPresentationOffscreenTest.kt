package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class StoryPresentationOffscreenTest {
    @Test
    fun onlyVisibleAvailableStoryContentSignalsPresentation() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): Nothing = error("Unexpected call: $method")
        })
        val playback = PhotoVideoPlayback()
        val candidate = GraphStory(key = "wa:fixture", network = "whatsapp", text = "A fictional story")
        var active by mutableStateOf(false)
        var story by mutableStateOf(candidate)
        val presented = mutableListOf<String>()
        val scene = ImageComposeScene(240, 280, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme { StoryBody(api, story, active, playback) { presented += story.key } }
        }
        var frameTime = 0L
        fun frame() {
            scene.render(frameTime).close()
            frameTime += 16_000_000L
            runCurrent()
        }
        try {
            frame()
            assertEquals(emptyList(), presented)
            active = true
            story = candidate.copy(stub = true)
            frame()
            assertEquals(emptyList(), presented)
            story = candidate.copy(text = "")
            frame()
            assertEquals(emptyList(), presented)
            story = candidate
            frame()
            frame()
            assertEquals(listOf(candidate.key), presented)
        } finally {
            scene.close()
        }
    }
}
