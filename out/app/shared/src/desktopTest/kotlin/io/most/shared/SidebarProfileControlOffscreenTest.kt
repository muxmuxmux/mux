package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class SidebarProfileControlOffscreenTest {
    @Test
    fun tapCyclesAndHoldOpensTheMenuInBothRailWidths() = runTest {
        for (width in listOf(72, 220)) {
            val fake = ProfileCore(includeCustom = true)
            val state = ProfileState(Api(fake), backgroundScope)
            state.load()
            val edits = mutableListOf<String?>()
            state.onEditProfiles = { edits += it }
            val scene = ImageComposeScene(width = 360, height = 420, density = Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    CompositionLocalProvider(LocalRailLabels provides if (width == 72) 0f else 1f) {
                        Box(Modifier.width(width.dp)) { ProfileSwitcher(state, state::select) }
                    }
                }
            }
            try {
                var nanos = 0L
                fun image(): ByteArray = scene.render(nanos).use { it.encodeToData()!!.bytes }
                fun render() { nanos += 100_000_000; scene.render(nanos).close() }
                fun press(time: Long, at: Offset = Offset(30f, 22f)) {
                    scene.sendPointerEvent(PointerEventType.Press, at, timeMillis = time,
                        type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
                }
                fun release(time: Long, at: Offset = Offset(30f, 22f)) {
                    scene.sendPointerEvent(PointerEventType.Release, at, timeMillis = time,
                        type = PointerType.Mouse, buttons = PointerButtons())
                }
                render()
                for ((i, pair) in listOf(GlobalProfileId to "", "work" to "work", "personal" to "personal", GlobalProfileId to "").withIndex()) {
                    press(i * 50L + 20)
                    release(i * 50L + 40)
                    runCurrent()
                    render()
                    assertEquals(pair.first, state.active)
                    assertEquals(pair.second, fake.writes.last())
                }
                repeat(4) { render() }
                val closed = image()
                val writes = fake.writes.toList()
                press(400)
                advanceTimeBy(750)
                runCurrent()
                release(1170)
                runCurrent()
                repeat(5) { render() }
                assertFalse(closed.contentEquals(image()), "hold changes the rendered menu at width $width")
                assertEquals(GlobalProfileId, state.active)
                assertEquals(writes, fake.writes)
                assertEquals(emptyList(), edits, "hold must open the menu without jumping into the editor")
                // The second item in the real menu is Work, beneath the Global entry.
                val work = Offset(60f, 145f)
                press(1200, work)
                release(1220, work)
                runCurrent()
                assertEquals("work", state.active, "the existing menu must still select an exact profile")
                assertEquals(writes + "work", fake.writes)
                repeat(5) { render() }
                scene.sendKeyEvent(KeyEvent(Key.Tab, KeyEventType.KeyDown))
                scene.sendKeyEvent(KeyEvent(Key.Tab, KeyEventType.KeyUp))
                assertEquals(true, scene.sendKeyEvent(KeyEvent(Key.F10, KeyEventType.KeyDown, isShiftPressed = true)))
                runCurrent()
                repeat(5) { render() }
                val global = Offset(60f, 94f)
                press(1300, global)
                release(1320, global)
                runCurrent()
                assertEquals(GlobalProfileId, state.active, "keyboard-opened menu must select the exact profile")
                assertEquals(writes + listOf("work", ""), fake.writes)
            } finally {
                scene.close()
            }
        }
    }

    @Test
    fun allReturnsToGlobalEvenWithNoCustomProfiles() = runTest {
        val fake = ProfileCore(includeCustom = false)
        val state = ProfileState(Api(fake), backgroundScope)
        state.load()
        assertEquals(GlobalProfileId, state.nextSidebarProfileId())
        state.select(GlobalProfileId)
        runCurrent()
        assertEquals(null, state.nextSidebarProfileId())
        assertEquals(listOf(""), fake.writes)
    }

    private class ProfileCore(includeCustom: Boolean) : CoreClient {
        override val events: SharedFlow<JsonObject> = MutableSharedFlow()
        val writes = mutableListOf<String>()
        private val profiles = listOf(Profile(GlobalProfileId, "Global")) +
            if (includeCustom) listOf(Profile("work", "Work"), Profile("personal", "Personal")) else emptyList()

        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(profiles))
            "prefs.get" -> JsonObject(mapOf(ActiveProfilePref to JsonPrimitive(EverythingProfileId)))
            "prefs.set" -> {
                assertEquals(ActiveProfilePref, (params["key"] as JsonPrimitive).content)
                writes += (params["value"] as JsonPrimitive).content
                JsonNull
            }
            else -> error("Unexpected call: $method")
        }
    }
}
