package io.most.shared

import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Current live positions and the rail indicator (location-sharing.md "On the Map").

/** A person's active live location, from live.map. */
@Serializable
data class LivePosition(
    val personId: Long = 0,
    val name: String = "",
    val avatar: String = "",
    val lat: Double = 0.0,
    val lng: Double = 0.0,
    val updatedTs: Long = 0,
    val untilTs: Long = 0,
    val conversationId: Long = 0,
    val nativeId: String = "",
)

suspend fun Api.liveMap(profile: String?): List<LivePosition> =
    client.request("live.map", buildJsonObject { if (profile != null) put("profile", profile) })

/** How often the Map re-reads live positions while it is on screen; nothing runs off screen. */
const val LiveMapRefreshMs = 30_000L

internal data class LiveMapRead(val positions: List<LivePosition> = emptyList(), val loading: Boolean = false)

/** Profile memberships can change without changing the active profile ID. */
@Composable
internal fun rememberMapLocationAccess(api: Api, enabled: Boolean, protectSources: Boolean = false): State<Int> {
    val access = remember(api, enabled, protectSources) { mutableIntStateOf(0) }
    LaunchedEffect(api, enabled, protectSources) {
        if (enabled) api.client.events.collect {
            when (it.type()) {
                "profiles.changed" -> access.intValue++
                "discovery.changed", "account.changed", "account.removed", "people.changed", "conversation.removed", "conversation.deleted" ->
                    if (protectSources) access.intValue++
            }
        }
    }
    return access
}

/** The live positions of the current profile, re-read while the Map is on screen. */
@Composable
internal fun rememberLivePositions(
    api: Api, enabled: Boolean = true, profile: String = LocalProfiles.current?.active ?: GlobalProfileId,
    sharedAccess: State<Int>? = null, poll: Boolean = true,
): LiveMapRead {
    val access = sharedAccess ?: rememberMapLocationAccess(api, enabled)
    val revision = access.value
    val periodic by androidx.compose.runtime.rememberUpdatedState(poll)
    var list by remember(api, profile, enabled, revision) { mutableStateOf<List<LivePosition>>(emptyList()) }
    var now by remember(api, profile, enabled, revision) { mutableStateOf(nowMillis()) }
    var loaded by remember(api, profile, enabled, revision) { mutableStateOf(false) }
    LaunchedEffect(api, profile, enabled, revision) {
        if (!enabled) return@LaunchedEffect
        val refresh = Channel<Unit>(Channel.CONFLATED)
        launch {
            api.client.events.collect { event ->
                if (event.type() == "profiles.changed") return@collect
                val ids = event.changedAvatarPeople()
                if (event.type() in setOf("discovery.changed", "core.ready") || liveEventMatters(event.type(), event["item"] as? JsonObject) ||
                    (ids.isNotEmpty() && list.any { it.personId in ids })) {
                    refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        launch {
            androidx.compose.runtime.snapshotFlow { periodic }.collectLatest { enabled ->
                if (!enabled) return@collectLatest
                while (true) {
                    delay(LiveMapRefreshMs)
                    AppForeground.await()
                    refresh.trySend(Unit)
                }
            }
        }
        for (u in refresh) {
            AppForeground.await()
            if (access.value != revision) break
            refresh.tryReceive()
            val next = try { api.liveMap(profile) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
            currentCoroutineContext().ensureActive()
            if (access.value != revision) break
            list = next
            now = nowMillis()
            loaded = true
            delay(2_000)
        }
    }
    val nextEnd = liveNextEnd(list, now)
    LaunchedEffect(enabled, revision, nextEnd) {
        if (!enabled || nextEnd <= 0) return@LaunchedEffect
        while (nowMillis() < nextEnd) delay((nextEnd - nowMillis()).coerceAtLeast(1L))
        now = nowMillis()
    }
    return if (enabled) LiveMapRead(activeMapLivePositions(list, now), loading = !loaded) else LiveMapRead()
}

internal fun activeMapLivePositions(shares: List<LivePosition>, now: Long): List<LivePosition> =
    shares.filter { it.updatedTs > 0 && liveEndsAt(it) > now }

/** Live positions use the same avatar layout and tap targets as other contact locations. */
internal fun liveContactMarkers(live: List<LivePosition>): Map<String, GraphMapPerson> =
    live.asSequence().filter { it.personId > 0 && it.lat in -90.0..90.0 && it.lng in -180.0..180.0 }
        .map { GraphMapPerson(id = it.personId, name = it.name, avatar = it.avatar, lat = it.lat, lon = it.lng,
            markerId = "live/${it.personId}", liveShare = true, precision = "reported") }
        .associateBy { it.stableKey }

// The rail's live indicator (views.md "Channel rail", graph.md "Map"): while anyone shares a live
// location with the user, the Map entry carries a small green live dot.

/** A live share ends this long after its last update when it has no end time (the core's rule). */
const val LiveMaxDurationMs = 8L * 3600_000

/** When a live position stops counting: its end time, else its last update plus the longest share. */
fun liveEndsAt(p: LivePosition): Long = if (p.untilTs > 0) p.untilTs else p.updatedTs + LiveMaxDurationMs

/** How many people share a live location with the user at [now]. */
fun liveSharingCount(live: List<LivePosition>, now: Long): Int = live.count { liveEndsAt(it) > now }

/** When the count next drops by time alone (the soonest end still ahead), or 0 when nothing is live. */
fun liveNextEnd(live: List<LivePosition>, now: Long): Long = live.map { liveEndsAt(it) }.filter { it > now }.minOrNull() ?: 0L

/** The Map entry's name in the rail's labels stage: "Map · 2 live" while anyone shares, else "Map". */
fun railMapLabel(liveCount: Int): String = if (liveCount > 0) "Map · $liveCount live" else "Map"

/** Whether a core event may start or end a live share: a live card added, or any message changed. */
fun liveEventMatters(type: String, item: JsonObject?): Boolean = when (type) {
    "item.changed", "conversation.removed", "conversation.deleted", "profiles.changed" -> true
    "item.added" -> item?.get("live") != null
    else -> false
}

/**
 * How many people share a live location with the user in the current profile, kept current: read
 * again when a message may have started, updated or stopped a share (at most every two seconds),
 * and when the soonest share ends. Nothing is read while [enabled] is false or the app is in the
 * background; what changed meanwhile is read on return.
 */
@Composable
fun rememberLiveSharingCount(api: Api, enabled: Boolean): Int {
    val profile = LocalProfiles.current?.scopeId
    var live by remember { mutableStateOf<List<LivePosition>>(emptyList()) }
    var now by remember { mutableStateOf(nowMillis()) }
    LaunchedEffect(api, profile, enabled) {
        if (!enabled) { live = emptyList(); return@LaunchedEffect }
        val refresh = Channel<Unit>(Channel.CONFLATED)
        launch { api.client.events.collect { e ->
            if (e.type() == "discovery.changed" || liveEventMatters(e.type(), e["item"] as? JsonObject)) refresh.trySend(Unit)
        } }
        refresh.trySend(Unit)
        for (u in refresh) {
            AppForeground.await()
            live = try { api.liveMap(profile) } catch (e: Exception) { e.rethrowCancellation(); live }
            now = nowMillis()
            delay(2000)
        }
    }
    // A share that ends by time takes the dot away without any event.
    val next = liveNextEnd(live, now)
    LaunchedEffect(next) {
        if (next > 0) { delay((next - nowMillis()).coerceAtLeast(0) + 500); now = nowMillis() }
    }
    return liveSharingCount(live, now)
}

/** The rail's green live dot; a gently pulsing ring around it unless motion is reduced. */
@Composable
fun RailLiveDot(modifier: Modifier = Modifier) {
    val reduced = rememberReducedMotion()
    // The pulse is read only while drawing, so each of its frames redraws the dot without composing it again.
    val pulse = if (reduced) null else rememberInfiniteTransition(label = "live").animateFloat(0f, 1f,
        infiniteRepeatable(tween(1800), RepeatMode.Restart), label = "live")
    val edge = MaterialTheme.colorScheme.surfaceContainer
    Canvas(modifier.size(16.dp)) {
        val r = 4.dp.toPx()
        pulse?.value?.let { t -> drawCircle(LiveGreen.copy(alpha = 0.5f * (1f - t)), r + 3.5.dp.toPx() * t, style = Stroke(1.5.dp.toPx())) }
        drawCircle(edge, r + 1.5.dp.toPx())
        drawCircle(LiveGreen, r)
    }
}

/** The live indicator's green, the same in light and dark themes. */
val LiveGreen = Color(0xFF2EA043)
