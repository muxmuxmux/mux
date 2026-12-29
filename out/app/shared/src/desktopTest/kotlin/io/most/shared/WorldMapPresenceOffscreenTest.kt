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
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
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
        val markers = liveContactMarkers(listOf(share)) + finderContactMarkers(listOf(device), now)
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
