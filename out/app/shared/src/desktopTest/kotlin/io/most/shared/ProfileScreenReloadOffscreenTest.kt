package io.most.shared

import androidx.compose.material3.MaterialTheme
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
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.fail

/** The contact profile follows the core's events without reading once per event of a burst. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ProfileScreenReloadOffscreenTest {
    @Test
    fun aBurstOfEventsReadsThePersonAndTheFactsOnceMoreAfterTheReadInFlight() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val people = AtomicInteger()
        val facts = AtomicInteger()
        var personGate: CompletableDeferred<Unit>? = null
        var factsGate: CompletableDeferred<Unit>? = null
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "person.get" -> {
                    people.incrementAndGet()
                    personGate?.await()
                    MostJson.encodeToJsonElement(PersonDetail(1, displayName = "Alice"))
                }
                "graph.facts" -> {
                    facts.incrementAndGet()
                    factsGate?.await()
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
                    scene.setContent {
                        MaterialTheme {
                            ProfileScreen(api, 1, onBack = {}, onMessage = {}, onMessageSteam = { _, _ -> }, onAllActivity = {},
                                onEdit = {}, onOpenConversation = { _, _ -> })
                        }
                    }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    // Reads that hop to another thread come back a little later.
                    fun settle(what: String, done: () -> Boolean) {
                        repeat(300) {
                            render()
                            if (done()) return
                            java.lang.Thread.sleep(10)
                        }
                        fail("Timed out waiting for $what")
                    }
                    fun quiet() {
                        var seen = -1
                        settle("the profile to stop reading") {
                            val now = people.get() + facts.get()
                            (now == seen).also { seen = now }
                        }
                    }
                    settle("the first read") { people.get() > 0 && facts.get() > 0 }
                    quiet()

                    val openedPeople = people.get()
                    val gate = CompletableDeferred<Unit>().also { personGate = it }
                    repeat(5) { emit("hub.changed") }
                    render()
                    assertEquals(openedPeople + 1, people.get())
                    personGate = null
                    gate.complete(Unit)
                    quiet()
                    assertEquals(openedPeople + 2, people.get())
                    emit("hub.changed")
                    quiet()
                    assertEquals(openedPeople + 3, people.get())

                    val openedFacts = facts.get()
                    val factGate = CompletableDeferred<Unit>().also { factsGate = it }
                    repeat(5) { emit("graph.changed") }
                    render()
                    assertEquals(openedFacts + 1, facts.get())
                    factsGate = null
                    factGate.complete(Unit)
                    quiet()
                    assertEquals(openedFacts + 2, facts.get())
                    assertEquals(openedPeople + 3, people.get())

                    // In the background nothing is read; back on screen the changes are.
                    AppForeground.set(false)
                    repeat(5) { emit("hub.changed"); emit("graph.changed") }
                    quiet()
                    assertEquals(openedPeople + 3, people.get())
                    assertEquals(openedFacts + 2, facts.get())
                    AppForeground.set(true)
                    quiet()
                    assertTrue(people.get() in openedPeople + 4..openedPeople + 5, "${people.get() - openedPeople} reads")
                    assertTrue(facts.get() in openedFacts + 3..openedFacts + 4, "${facts.get() - openedFacts} reads")
                }
            } finally { scene.close() }
        } finally {
            AppForeground.set(true)
            Dispatchers.resetMain()
        }
    }
}
