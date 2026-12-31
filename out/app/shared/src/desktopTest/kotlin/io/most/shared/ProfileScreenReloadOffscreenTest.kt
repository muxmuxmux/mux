package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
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
import kotlinx.serialization.json.JsonPrimitive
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
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.test.fail

/** The contact profile follows the core's events without reading once per event of a burst. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ProfileScreenReloadOffscreenTest {
    @Test
    fun profilePhotoPermissionClearsEvenWhenTheReplacementReadFails() {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        var readFails = false
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("person.details", method)
                check(!readFails) { "Fixture detail read unavailable" }
                return buildJsonObject { put("has_photos", true) }
            }
        })
        MuxOffscreenPanel.test(content = {
            ContactDetailsPresentation(api, 1, "fixture-work", onProfileChanged = {}) { details ->
                if (details.hasPhotos) Text("Profile can show photos")
            }
        }) { panel ->
            assertTrue(panel.shows("Profile can show photos"))
            readFails = true
            assertTrue(events.tryEmit(buildJsonObject { put("type", "profiles.changed") }))
            panel.frame()
            assertFalse(panel.shows("Profile can show photos"))
            readFails = false
            assertTrue(events.tryEmit(buildJsonObject { put("type", "profiles.changed") }))
            panel.frame()
            assertTrue(panel.shows("Profile can show photos"))
        }
    }

    @Test
    fun restrictedContactKeepsTheMapCardAndUsesOnlyVisibleLocationReads() {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val work = "fixture-work"
        val account = "fixture-apple-account"
        var aggregateReads = 0
        var deviceVisible = false
        val openedMaps = mutableListOf<ProfileMapOpening>()
        val openedDevices = mutableListOf<Long>()
        val reportTime = nowMillis() - 60_000
        val device = FinderDeviceSummary(account, "applefindmy", "fixture-tablet", "Family tablet",
            lastSeenAt = reportTime, recordedAt = reportTime,
            location = FinderLocation(40.0, -70.0, receivedAt = reportTime, observedAt = reportTime),
            conversationId = 7, personId = 1,
            source = "provider", relationship = "family_shared", mapContact = FinderMapContact(1, "Alice", ""))
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(listOf(Profile(work))))
                "prefs.get" -> buildJsonObject { put(ActiveProfilePref, work) }
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(1, displayName = "Alice"))
                "person.details" -> buildJsonObject { put("combined_sources_visible", false) }
                "finder.devices.list" -> {
                    assertEquals(JsonPrimitive(work), params["profile_id"])
                    assertEquals(JsonPrimitive(1), params["person_id"])
                    assertEquals(JsonPrimitive(true), params["with_map_contact"])
                    MostJson.encodeToJsonElement(if (deviceVisible) listOf(device) else emptyList())
                }
                "live.map" -> {
                    assertEquals(JsonPrimitive(work), params["profile"])
                    buildJsonArray {}
                }
                "graph.map.person" -> {
                    aggregateReads++
                    MostJson.encodeToJsonElement(PersonMapFocus(1, places = listOf(
                        PersonMapPlace("fixture-private", "Hidden address", 10.0, 20.0))))
                }
                else -> buildJsonArray {}
            }
        })
        val graph = GraphUiState(api, work).apply { state = "on" }
        var profiles by mutableStateOf<ProfileState?>(null)
        // Load the actual custom profile so both current-profile requests use its exact scope.
        MuxOffscreenPanel.test(content = {
            val scoped = profiles
            if (scoped != null && scoped.loaded) {
                CompositionLocalProvider(LocalGraph provides graph, LocalProfiles provides scoped,
                    LocalAccounts provides listOf(Account(account, network = "applefindmy"))) {
                    ProfileScreen(api, 1, onBack = {}, onMessage = {}, onMessageSteam = { _, _ -> }, onAllActivity = {},
                        onEdit = {}, onOpenConversation = { _, _ -> }, onOpenMap = { fail("Opened the unfocused map") },
                        onOpenFinderMap = { openedDevices += it }, onOpenPersonMap = { openedMaps += it })
                }
            }
        }) { panel ->
            profiles = ProfileState(api, this).also { it.load() }
            panel.frame()
            assertTrue(panel.shows("Connections"))
            assertTrue(panel.shows("Map"))
            assertTrue(panel.shows("No locations available"))
            assertEquals(0, aggregateReads)

            deviceVisible = true
            assertTrue(events.tryEmit(buildJsonObject { put("type", "finder.devices.changed") }))
            panel.frame()
            assertTrue(panel.shows("Map"))
            assertTrue(panel.shows("Family tablet"))
            assertTrue(panel.shows("Open Map"))
            assertFalse(panel.shows("No locations available"))
            panel.click("Open Map")
            assertEquals(listOf(ProfileMapOpening(MapPersonCard(1, "Alice", "", "", MapsTarget()), false, null)), openedMaps)
            panel.click("Show on map")
            assertEquals(listOf(7L), openedDevices)
            assertEquals(0, aggregateReads)

            deviceVisible = false
            assertTrue(events.tryEmit(buildJsonObject { put("type", "profiles.changed") }))
            panel.frame()
            assertTrue(panel.shows("Map"))
            assertFalse(panel.shows("Family tablet"))
            assertTrue(panel.shows("No locations available"))
            assertEquals(0, aggregateReads)
        }
    }

    @Test
    fun myProfileShowsTheSamePrivatePhoneFixBesideItsVisibleDevice() = runTest {
        val account = "fixture-device-account"
        val reportTime = nowMillis() - 60_000
        val device = FinderDeviceSummary(account, "applefindmy", "fixture-watch", "My watch",
            location = FinderLocation(45.41, -75.71, receivedAt = reportTime, observedAt = reportTime),
            conversationId = 27, personId = 7, source = "provider", inMyProfile = true,
            mapContact = FinderMapContact(7, "My profile"))
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "people.me" -> buildJsonObject { put("person_id", 7L) }
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(7L, "My profile", isSelf = true))
                "person.details" -> buildJsonObject { put("combined_sources_visible", false) }
                "finder.devices.list" -> MostJson.encodeToJsonElement(listOf(device))
                "graph.map.person" -> fail("Restricted profile asked for combined locations")
                else -> buildJsonArray {}
            }
        })
        val self = ForegroundSelfPresence()
        self.update(api, EverythingProfileId, RecentMapFix(MapPoint(45.4, -75.7), reportTime)) { true }
        val presence = ScopedPersonPresence(EverythingProfileId, emptyList(), LiveMapRead(), FinderDevicesState(),
            reportTime, emptyMap(), retryFinder = {}, foregroundSelf = self)
        val graph = GraphUiState(api).apply { state = "on" }
        MuxOffscreenPanel.test(content = {
            CompositionLocalProvider(LocalGraph provides graph, LocalPersonPresence provides presence,
                LocalAccounts provides listOf(Account(account, network = "applefindmy"))) {
                ProfileScreen(api, 7, onBack = {}, onMessage = {}, onMessageSteam = { _, _ -> }, onAllActivity = {},
                    onEdit = {}, onOpenConversation = { _, _ -> })
            }
        }) { panel ->
            panel.frame()
            assertTrue(panel.shows("Map"))
            assertTrue(panel.shows("My live location"))
            assertTrue(panel.shows("My watch"))
            self.clear()
            panel.frame()
            assertFalse(panel.shows("My live location"))
            assertTrue(panel.shows("My watch"))
        }
    }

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
