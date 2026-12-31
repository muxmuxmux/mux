package io.most.shared

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.unit.Density
import java.awt.image.BufferedImage
import java.io.ByteArrayInputStream
import javax.imageio.ImageIO
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class WorldMapPresenceOffscreenTest {
    @Test
    fun lateScopedStoryActuallyPaintsTheSharedRingBesideLiveAvatarDots() = runTest {
        val now = nowMillis()
        val stories = CompletableDeferred<GraphStoryPeople>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("graph.story_rings", method)
                return MostJson.encodeToJsonElement(stories.await())
            }
        })
        val graph = GraphUiState(api).apply { state = "on" }
        val share = LivePosition(1, "Alice", lat = 45.4, lng = -75.7, updatedTs = now, untilTs = now + 60_000)
        val device = FinderDeviceSummary(accountId = "fixture", provider = "applefindmy", deviceId = "watch", name = "Watch",
            personId = 1, conversationId = 55, mapContact = FinderMapContact(1, "Alice"), source = "provider",
            lastSeenAt = now, location = FinderLocation(45.4, -75.68, current = true))
        val markers = liveContactMarkers(listOf(share)) + finderMapLocations(listOf(device), now).markers
        val data = GraphMapData(people = distinctWorldMapPeople(markers, exact = false))
        val camera = GeoCamera(45.4, -75.69, 12)
        val projection = MapProjection(camera, 256.0, 280.0, 200.0)
        val scene = ImageComposeScene(280, 200, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                CompositionLocalProvider(LocalGraph provides graph) {
                    LaunchedEffect(graph) { graph.refreshStories() }
                    WorldPeopleMap(api, data, camera, onCamera = {}, modifier = Modifier.fillMaxSize(),
                        interactive = false, cachedTilesOnly = true, exactHomes = false,
                        stories = rememberMapStoryRings(true))
                }
            }
        }
        fun render(): BufferedImage = scene.render().use { image ->
            assertNotNull(image.encodeToData()).use { encoded ->
                assertNotNull(ImageIO.read(ByteArrayInputStream(encoded.bytes)))
            }
        }
        fun dot(image: BufferedImage, longitude: Double): Boolean {
            val (x, y) = projection.point(45.4, longitude)
            return (-18..18).any { dx -> (-18..18).any { dy ->
                image.getRGB(x.toInt() + dx, y.toInt() + dy) == OnlineGreen.toArgb()
            } }
        }
        suspend fun settled(): BufferedImage {
            repeat(150) {
                val image = render()
                if (dot(image, share.lng) && dot(image, device.location!!.lng)) return image
                withContext(Dispatchers.Default) { delay(10) }
            }
            return render().also {
                assertTrue(dot(it, share.lng), "The incoming share should paint an ordinary avatar with a green dot")
                assertTrue(dot(it, device.location!!.lng), "The linked Finder point should paint its own green dot")
            }
        }
        try {
            val before = settled()
            stories.complete(GraphStoryPeople(listOf(GraphStoryPerson(GraphPerson(1, "Alice"), unseenTs = now,
                preview = GraphStoryPreview(key = "fixture-story", kind = "image", expires = now + 60_000)))))
            var after = render()
            repeat(6) { after = render() }
            assertTrue(dot(after, share.lng))
            assertTrue(dot(after, device.location!!.lng))
            // The avatar and dot are unchanged. A real gradient adds chromatic pixels around the same face.
            val (x, y) = projection.point(45.4, share.lng)
            val ringPixels = (-14..14).sumOf { dx ->
                (-14..14).count { dy ->
                    val px = x.toInt() + dx
                    val py = y.toInt() + dy
                    val color = after.getRGB(px, py)
                    val red = (color shr 16) and 255
                    val blue = color and 255
                    color != before.getRGB(px, py) && blue > 90 && (red > 145 || blue > 155)
                }
            }
            assertTrue(ringPixels > 8, "The late story must paint the shared gradient on the mapped avatar")
            graph.invalidateStories()
            val cleared = render()
            assertEquals(before.getRGB(x.toInt(), y.toInt() - 12), cleared.getRGB(x.toInt(), y.toInt() - 12))
        } finally {
            stories.complete(GraphStoryPeople())
            scene.close()
        }
    }

    @Test
    fun sameProfileAccessChangeDiscardsOldOnlineAndLocationRepliesBeforeAWarmRefresh() = runTest {
        val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        val oldGrant = CompletableDeferred<Unit>()
        val newGrant = CompletableDeferred<Unit>()
        val calls = mutableMapOf<String, Int>()
        val now = nowMillis()
        val api = Api(object : CoreClient {
            override val events = changes
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                val count = (calls[method] ?: 0) + 1
                calls[method] = count
                if (count == 2) withContext(NonCancellable) { oldGrant.await() }
                if (count > 2) newGrant.await()
                return when (method) {
                    "presence.online" -> MostJson.encodeToJsonElement(if (count <= 2) listOf(OnlineContact(1)) else emptyList())
                    "live.map" -> MostJson.encodeToJsonElement(if (count <= 2) listOf(
                        LivePosition(2, "Alice", lat = 45.0, lng = -75.0, updatedTs = now, untilTs = now + 60_000))
                        else emptyList())
                    else -> error("Unexpected request: $method")
                }
            }
        })
        fun change(type: String) = assertTrue(changes.tryEmit(buildJsonObject { put("type", type) }))
        try {
            buttonScene({
                val access = rememberMapLocationAccess(api, true, protectSources = true)
                val presence = rememberScopedPersonPresence(api, "profile-fixture", enabled = true,
                    locations = true, finderAccounts = false, pollLive = false, access = access, finderRetry = 0, retryFinder = {})
                if (presence.people[1L] == PersonPresence.Online) Text("Online avatar")
                if (presence.people[2L] == PersonPresence.Live) Text("Live avatar")
            }) {
                assertTrue(shows("Online avatar"))
                assertTrue(shows("Live avatar"))
                assertEquals(mapOf("presence.online" to 1, "live.map" to 1), calls)
                change("discovery.changed")
                frame()
                assertFalse(shows("Online avatar"))
                assertFalse(shows("Live avatar"))
                change("profiles.changed")
                frame()
                oldGrant.complete(Unit)
                frame()
                assertFalse(shows("Online avatar"))
                assertFalse(shows("Live avatar"))
                newGrant.complete(Unit)
                frame()
                assertFalse(shows("Online avatar"))
                assertFalse(shows("Live avatar"))
            }
        } finally {
            oldGrant.complete(Unit)
            newGrant.complete(Unit)
        }
    }

    @Test
    fun worldMapPaintsTheVerifiedSelfAvatarFromAnExistingForegroundFix() = runTest {
        val wasForeground = AppForeground.visible.value
        AppForeground.set(true)
        val now = nowMillis()
        var fixes = 0
        var scopedSelfReads = 0
        val fix: suspend () -> RecentMapFix? = {
            fixes++
            RecentMapFix(MapPoint(45.4, -75.7), now - 20_000)
        }
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "graph.map.settings" -> MostJson.encodeToJsonElement(GraphMapData(state = "on",
                    myCity = GraphCity("Fixture city", lat = 45.4, lon = -75.7), geocode = GeocodeStatus(asked = true)))
                "graph.map.search" -> MostJson.encodeToJsonElement(GraphMapPlace("Fixture city", lat = 45.4, lon = -75.7))
                "graph.map.markers" -> MostJson.encodeToJsonElement(WorldMarkerPage(state = "on", revision = 1))
                "graph.map.activities" -> MostJson.encodeToJsonElement(MapActivityPage())
                "people.me" -> buildJsonObject { put("person_id", 7L) }
                "person.get" -> {
                    scopedSelfReads++
                    assertEquals(buildJsonObject { put("person_id", 7L); put("profile_id", EverythingProfileId) }, params)
                    MostJson.encodeToJsonElement(PersonDetail(7L, "My profile", isSelf = true))
                }
                "live.map" -> MostJson.encodeToJsonElement(emptyList<LivePosition>())
                "accounts.list" -> MostJson.encodeToJsonElement(emptyList<Account>())
                else -> JsonObject(emptyMap())
            }
        })
        val scene = ImageComposeScene(300, 240, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                WorldMapScreen(api, onBack = {}, onOpenProfile = {}, query = "Fixture city",
                    readRecentFix = fix, cachedTilesOnly = true)
            }
        }
        var frameTime = 0L
        fun hasGreenAvatarDot(): Boolean = scene.render(frameTime.also { frameTime += 16_000_000 }).use { image ->
            assertNotNull(image.encodeToData()).use { encoded ->
                val bitmap = assertNotNull(ImageIO.read(ByteArrayInputStream(encoded.bytes)))
                for (x in 100..200) for (y in 95..210) {
                    if (bitmap.getRGB(x, y) == OnlineGreen.toArgb()) return true
                }
                false
            }
        }
        try {
            var drawn = false
            for (attempt in 1..120) {
                if (hasGreenAvatarDot()) { drawn = true; break }
                runCurrent()
                // Wait for real map packing without letting runTest advance to the fix's expiry.
                java.lang.Thread.sleep(5L)
            }
            assertEquals(1, fixes, "The foreground Map should look for one existing fix")
            assertEquals(1, scopedSelfReads, "The Map should authorize the fix against My profile")
            assertTrue(drawn, "Expected the production Map to draw the My profile location dot")
            AppForeground.set(false)
            repeat(6) {
                scene.render(frameTime).close()
                frameTime += 16_000_000
                runCurrent()
            }
            assertFalse(hasGreenAvatarDot())
            assertEquals(1, fixes)
        } finally {
            scene.close()
            AppForeground.set(wasForeground)
        }
    }

    @Test
    fun profileMapWaitsForThePrivatePhoneFixAndFramesItWithItsVisibleDevice() = runTest {
        val foreground = AppForeground.visible.value
        val now = nowMillis()
        val pendingFix = CompletableDeferred<RecentMapFix?>()
        var checkingFix = false
        var readFinder = false
        var checkedScope = false
        var scopedSelfReads = 0
        val fix: suspend () -> RecentMapFix? = { checkingFix = true; pendingFix.await() }
        val observation = FinderDeviceSummary("fixture-provider", "applefindmy", "fixture-tablet", "Tablet",
            personId = 7, conversationId = 10, source = "provider", mapContact = FinderMapContact(7, "Me"),
            location = FinderLocation(45.0, -119.0, current = true, observedAt = now - 30_000, receivedAt = now - 10_000))
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "graph.map.settings" -> MostJson.encodeToJsonElement(GraphMapData(state = "on", geocode = GeocodeStatus(asked = true)))
                "graph.map.markers" -> MostJson.encodeToJsonElement(WorldMarkerPage(state = "on", revision = 1))
                "graph.map.activities" -> MostJson.encodeToJsonElement(MapActivityPage())
                "graph.map.person" -> error("The restricted profile must not read combined places")
                "person.details" -> {
                    assertEquals(7L, params.long("person_id"))
                    assertEquals(GlobalProfileId, params["profile_id"]?.jsonPrimitive?.content)
                    checkedScope = true
                    buildJsonObject { put("combined_sources_visible", false) }
                }
                "finder.devices.list" -> {
                    assertEquals(7L, params.long("person_id"))
                    readFinder = true
                    MostJson.encodeToJsonElement(listOf(observation))
                }
                "people.me" -> buildJsonObject { put("person_id", 7L) }
                "person.get" -> {
                    assertEquals(7L, params.long("person_id"))
                    assertEquals(EverythingProfileId, params["profile_id"]?.jsonPrimitive?.content)
                    scopedSelfReads++
                    MostJson.encodeToJsonElement(PersonDetail(7L, "Me", isSelf = true))
                }
                "live.map" -> MostJson.encodeToJsonElement(emptyList<LivePosition>())
                else -> JsonObject(emptyMap())
            }
        })
        AppForeground.set(true)
        val scene = ImageComposeScene(320, 540, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                WorldMapScreen(api, onBack = {}, onOpenProfile = {}, focusPerson = 7, fromProfileMap = true,
                    profilePlacesAllowed = true, profileContact = MapPersonCard(7, "Me", "", "", MapsTarget()),
                    readRecentFix = fix, cachedTilesOnly = true)
            }
        }
        var frameTime = 0L
        var greenColumns = emptyList<Int>()
        fun dots(): Pair<Boolean, Boolean> = scene.render(frameTime.also { frameTime += 16_000_000 }).use { image ->
            assertNotNull(image.encodeToData()).use { encoded ->
                val bitmap = assertNotNull(ImageIO.read(ByteArrayInputStream(encoded.bytes)))
                greenColumns = (0 until bitmap.width).filter { x ->
                    (75..390).any { y -> bitmap.getRGB(x, y) == OnlineGreen.toArgb() }
                }
                greenColumns.any { it in 62..145 } to greenColumns.any { it in 175..253 }
            }
        }
        fun frame() {
            // Advance through packing's debounce without advancing to the phone fix's expiry.
            advanceTimeBy(16)
            runCurrent()
        }
        try {
            var painted = false to false
            repeat(45) { painted = dots(); frame() }
            assertTrue(readFinder && checkingFix && checkedScope)
            assertEquals(false to false, painted, "Initial fit must wait for the existing phone location read")
            pendingFix.complete(RecentMapFix(MapPoint(45.0, -109.0), now - 20_000))
            for (attempt in 1..150) {
                painted = dots()
                if (painted.first && painted.second) break
                frame()
                // Real packing uses Dispatchers.Default.
                java.lang.Thread.sleep(8L)
            }
            assertEquals(1, scopedSelfReads)
            assertEquals(true to true, painted, "Both dots should be clear of the card and controls. Green columns: $greenColumns")
        } finally {
            pendingFix.complete(null)
            scene.close()
            AppForeground.set(foreground)
        }
    }

    @Test
    fun expiredVisiblePhoneFixChecksCachedLocationOnceWithoutRenewingOldData() {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "people.me" -> buildJsonObject { put("person_id", 7L) }
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(7L, "My profile", isSelf = true))
                else -> error("Unexpected request: $method")
            }
        })
        val self = ForegroundSelfPresence()
        val now = nowMillis()
        val point = MapPoint(45.4, -75.7)
        var reads = 0
        val readFix: suspend () -> RecentMapFix? = {
            when (++reads) {
                1 -> RecentMapFix(point, now - 30_000L)
                2 -> RecentMapFix(point, now - 15_000L)
                else -> RecentMapFix(point, now - SelfMapLocationLifetimeMs)
            }
        }
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        try {
            MuxOffscreenPanel.test(content = {
                ObserveRecentSelfLocation(api, self, EverythingProfileId, enabled = true,
                    expectedPersonId = 7L, readRecentFix = readFix)
            }) { panel ->
                val first = assertNotNull(self.location)
                assertEquals(1, reads)

                self.clear(first)
                panel.frame()
                val second = assertNotNull(self.location)
                assertEquals(now - 15_000L, second.observedAt)
                assertEquals(2, reads)

                self.clear(second)
                repeat(2) { panel.frame() }
                assertNull(self.location)
                assertEquals(3, reads)
            }
        } finally {
            AppForeground.set(foreground)
        }
    }

    @Test
    fun foregroundFixUsesOnlyTheExactlyVerifiedMyProfilePerson() = runTest {
        var identity = PersonDetail(7, "My profile", avatar = "fixture-image", isSelf = true)
        val calls = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                return when (method) {
                    "people.me" -> buildJsonObject { put("person_id", 7L) }
                    "person.get" -> {
                        assertEquals(buildJsonObject { put("person_id", 7L); put("profile_id", "profile-fixture") }, params)
                        MostJson.encodeToJsonElement(identity)
                    }
                    else -> error("Unexpected request: $method")
                }
            }
        })
        val fix = MapPoint(45.4, -75.7)
        val location = assertNotNull(api.selfMapLocation("profile-fixture", fix, 5_000L))
        assertEquals(listOf("people.me", "person.get"), calls)
        assertEquals("fixture-image", location.marker.avatar)
        assertEquals(fix, MapPoint(location.marker.lat, location.marker.lon))
        assertEquals(7L, location.marker.id)
        assertEquals("My live location", location.marker.mapPresenceLabel())
        assertTrue(location.marker.protectedPosition)
        assertEquals(5_000L + SelfMapLocationLifetimeMs, location.expiresAt)
        identity = identity.copy(isSelf = false)
        assertNull(api.selfMapLocation("profile-fixture", fix, 5_000L))
        identity = identity.copy(id = 8, isSelf = true)
        assertNull(api.selfMapLocation("profile-fixture", fix, 5_000L))
    }
}
