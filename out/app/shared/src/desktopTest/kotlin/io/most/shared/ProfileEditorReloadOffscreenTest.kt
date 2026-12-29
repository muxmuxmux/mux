package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** A profile's editor follows the core's events without reading its matches once per event of a burst. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ProfileEditorReloadOffscreenTest {
    @Test
    fun aBurstOfEventsReadsTheMatchesOnceMoreAfterTheReadInFlight() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        var reads = 0
        var gate: CompletableDeferred<Unit>? = null
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(listOf(Profile(GlobalProfileId, "Global", "global"))))
                "profiles.matches" -> {
                    reads++
                    gate?.await()
                    buildJsonArray {}
                }
                "prefs.get" -> buildJsonObject {}
                else -> buildJsonArray {}
            }
        })
        fun emit(type: String) = assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720), coroutineContext = coroutineContext)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    val profiles = ProfileState(api, this)
                    scene.setContent {
                        MaterialTheme {
                            CompositionLocalProvider(LocalProfiles provides profiles) {
                                ProfileEditScreen(api, GlobalProfileId, onBack = {})
                            }
                        }
                    }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    render()
                    assertEquals(1, reads)

                    val held = CompletableDeferred<Unit>().also { gate = it }
                    repeat(3) { emit("people.changed") }
                    repeat(2) { emit("profiles.changed") }
                    render()
                    advanceTimeBy(301)
                    render()
                    assertEquals(2, reads)
                    gate = null
                    held.complete(Unit)
                    render()
                    advanceTimeBy(5_000)
                    render()
                    assertEquals(3, reads)

                    emit("people.changed")
                    render()
                    advanceTimeBy(301)
                    render()
                    assertEquals(4, reads)
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }

    @Test
    fun aMemberThatCannotBeReadLeavesTheOthersShown() {
        val work = Profile("work", "Work", "work",
            members = listOf(ProfileMember(mode = "include", personId = 1), ProfileMember(mode = "include", personId = 2)))
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(listOf(Profile(GlobalProfileId, "Global", "global"), work)))
                "person.get" -> if (params.long("person_id") == 1L) throw CoreError("That person could not be read")
                    else MostJson.encodeToJsonElement(PersonDetail(2, displayName = "Bob"))
                "prefs.get" -> buildJsonObject {}
                else -> buildJsonArray {}
            }
        })
        MuxOffscreenPanel.test({
            val scope = rememberCoroutineScope()
            val profiles = remember { ProfileState(api, scope) }
            CompositionLocalProvider(LocalProfiles provides profiles) { ProfileEditScreen(api, "work", onBack = {}) }
        }) { panel ->
            assertTrue(panel.shows("That person could not be read"))
            assertTrue(panel.shows("Bob"))
        }
    }
}
