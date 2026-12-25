package io.most.shared

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class BubbleVoiceNoteOffscreenTest {
    @Test
    fun aNoteStillPlayingShowsPauseWhenItsRowScrollsBack() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("media.path", method)
                return buildJsonObject { put("path", "/fixture/voice.ogg") }
            }
        })
        val player = object : AudioPlayer {
            var playing: String? = null
            override fun toggle(path: String) { playing = if (playing == path) null else path }
            override fun isPlaying(path: String) = playing == path
            override fun positionMs(path: String) = if (playing == path) 4_000 else 0
        }
        val note = Item(1, kind = "message", blobRef = "fixture", payload = buildJsonObject { put("msgtype", "m.audio") })
        val onScreen = mutableStateOf(true)
        AccountPageScene(this) {
            CompositionLocalProvider(LocalAudioPlayer provides player) { if (onScreen.value) VoiceNotePlayer(api, note) }
        }.use { page ->
            page.tap("▶")
            assertTrue(page.shows("❚❚"))
            onScreen.value = false
            page.frame()
            assertFalse(page.shows("❚❚"))
            onScreen.value = true
            page.frame()
            assertTrue(page.shows("❚❚"), "the row offers Pause for the note that is still playing")
            assertTrue(page.shows("0:04"))
            page.tap("❚❚")
            assertTrue(page.shows("▶"))
        }
    }
}
