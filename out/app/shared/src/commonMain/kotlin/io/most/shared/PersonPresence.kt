package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

internal enum class PersonPresence(val label: String) {
    Online("Online"),
    Live("Live location"),
    SelfLive("My live location"),
}

internal fun resolvePersonPresence(
    online: List<OnlineContact>,
    live: List<LivePosition>,
    finder: List<FinderDeviceSummary>,
    now: Long,
): Map<Long, PersonPresence> = buildMap {
    for (contact in online) if (contact.personId > 0) put(contact.personId, PersonPresence.Online)
    for (share in live) {
        if (share.personId > 0 && share.updatedTs > 0 && liveEndsAt(share) > now && share.lat in -90.0..90.0 && share.lng in -180.0..180.0)
            put(share.personId, PersonPresence.Live)
    }
    for (device in finder) {
        device.liveContact(now)?.let { put(it.id, PersonPresence.Live) }
    }
}

private fun FinderDeviceSummary.liveContact(now: Long): FinderMapContact? = mapContact?.takeIf {
    it.id == personId && it.id > 0 && conversationId > 0 && savedMapPoint() != null && hasLiveLocation(now)
}

internal class ScopedPersonPresence(
    val profile: String,
    val online: List<OnlineContact>,
    val live: LiveMapRead,
    val finder: FinderDevicesState,
    val finderTime: Long,
    val people: Map<Long, PersonPresence>,
    val retryFinder: () -> Unit,
    val foregroundSelf: ForegroundSelfPresence,
)

/** The Inbox uses existing scoped reads to offer a shortcut for a current contact observation. */
internal fun ScopedPersonPresence.shortcutPeople(): List<OnlineContact> {
    val contacts = online.filter { it.personId > 0 && !it.nearbyOnly }.associateByTo(linkedMapOf()) { it.personId }
    fun addLive(id: Long, name: String, avatar: String) {
        if (id > 0 && id !in contacts) contacts[id] = OnlineContact(id, name, avatar, locationOnly = true)
    }
    for (share in live.positions) {
        if (share.lat in -90.0..90.0 && share.lng in -180.0..180.0) addLive(share.personId, share.name, share.avatar)
    }
    for (device in finder.devices) {
        val contact = device.liveContact(finderTime) ?: continue
        addLive(contact.id, contact.name, contact.avatar)
    }
    return contacts.values.toList()
}

internal val LocalPersonPresence = compositionLocalOf<ScopedPersonPresence?> { null }

/** The World Map and My profile share one ephemeral, scope-bound phone fix. */
internal class ForegroundSelfPresence {
    var location by mutableStateOf<SelfMapLocation?>(null)
        private set
    var locationExpiry by mutableStateOf(0)
        private set

    private val request = Mutex()
    private var accessRevision = 0L

    fun clear(observation: SelfMapLocation? = null) {
        if (observation == null) {
            accessRevision++
            location = null
        } else if (location === observation) {
            location = null
            locationExpiry++
        }
    }

    suspend fun readRecent(
        api: Api, profile: String, expectedPersonId: Long?, read: suspend () -> RecentMapFix?, allowed: () -> Boolean,
    ) = request.withLock {
        val revision = accessRevision
        if (allowed() && location == null) {
            read()?.let { accept(api, profile, expectedPersonId, it) { revision == accessRevision && allowed() } }
        }
    }

    suspend fun update(api: Api, profile: String, fix: RecentMapFix, allowed: () -> Boolean) = request.withLock {
        val revision = accessRevision
        accept(api, profile, null, fix) { revision == accessRevision && allowed() }
    }

    private suspend fun accept(
        api: Api, profile: String, expectedPersonId: Long?, fix: RecentMapFix, allowed: () -> Boolean,
    ) {
        val now = nowMillis()
        if (!allowed() || fix.observedAt <= 0L || fix.observedAt > now ||
            now - fix.observedAt >= SelfMapLocationLifetimeMs ||
            fix.observedAt <= (location?.observedAt ?: 0L)) return
        val next = try { api.selfMapLocation(profile, fix.point, fix.observedAt) }
            catch (e: Exception) { e.rethrowCancellation(); null }
        currentCoroutineContext().ensureActive()
        if (next != null && allowed() && next.expiresAt > nowMillis() &&
            (expectedPersonId == null || next.marker.id == expectedPersonId)) location = next
    }
}

@Composable
internal fun KeepForegroundSelfLocationFresh(self: ForegroundSelfPresence) {
    val observation = self.location
    LaunchedEffect(self, observation) {
        if (observation != null) {
            delay((observation.expiresAt - nowMillis()).coerceAtLeast(0))
            self.clear(observation)
        }
    }
}

@Composable
internal fun ObserveRecentSelfLocation(
    api: Api, self: ForegroundSelfPresence?, profile: String, enabled: Boolean, expectedPersonId: Long? = null,
    readRecentFix: (suspend () -> RecentMapFix?)? = null,
): Boolean {
    val platformFix = rememberRecentMapFix()
    val readFix = readRecentFix ?: platformFix
    val allowed by rememberUpdatedState(enabled && self != null)
    var checked by remember(api, self, profile, enabled, expectedPersonId, readFix) { mutableStateOf(false) }
    LaunchedEffect(api, self, profile, enabled, expectedPersonId, readFix, self?.locationExpiry) {
        if (!enabled || self == null) return@LaunchedEffect
        self.readRecent(api, profile, expectedPersonId, readFix) {
            allowed && AppForeground.visible.value && !IncognitoState.on
        }
        checked = true
    }
    return !enabled || self == null || self.location != null || checked
}

/** One read per shown scope, shared by the Hub and the World Map. */
@Composable
internal fun rememberScopedPersonPresence(
    api: Api, profile: String, enabled: Boolean, locations: Boolean, finderAccounts: Boolean,
    pollLive: Boolean, access: State<Int>, finderRetry: Int, retryFinder: () -> Unit,
): ScopedPersonPresence {
    val foreground by AppForeground.visible.collectAsState()
    val online = rememberOnlinePeople(api, profile, enabled && foreground, access)
    val allowLocations = enabled && locations && foreground && !IncognitoState.on
    val live = rememberLivePositions(api, enabled = allowLocations, profile = profile, sharedAccess = access, poll = pollLive)
    val finder = rememberFinderDevices(api, profile, enabled = allowLocations && finderAccounts,
        retry = finderRetry, withMapContact = true, sharedAccess = access)
    val finderTime = finderMapTime(finder.devices, allowLocations)
    val self = remember(api, profile, access.value, allowLocations) { ForegroundSelfPresence() }
    KeepForegroundSelfLocationFresh(self)
    val selfId = self.location?.marker?.id
    val people = remember(online, live.positions, finder.devices, finderTime, selfId) {
        val contacts = resolvePersonPresence(online, live.positions, finder.devices, nowMillis())
        if (selfId == null) contacts else contacts + (selfId to PersonPresence.SelfLive)
    }
    return remember(profile, online, live, finder, finderTime, people, retryFinder, self) {
        ScopedPersonPresence(profile, online, live, finder, finderTime, people, retryFinder, self)
    }
}

@Composable
internal fun contactPresence(personId: Long?, profileId: String? = LocalProfiles.current?.scopeId): PersonPresence? =
    personId?.let { LocalPersonPresence.current?.takeIf { scoped ->
        scoped.profile == (profileId ?: EverythingProfileId)
    }?.people?.get(it) }

internal val OnlineGreen = Color(0xFF31A24C)

internal fun DrawScope.drawAvatarPresence(at: Offset, diameter: Float, surface: Color, opacity: Float = 1f) {
    val direction = if (layoutDirection == LayoutDirection.Ltr) -1 else 1
    val dot = at + Offset(direction * diameter * .36f, diameter * .36f)
    val outer = (diameter * .14f).coerceIn(3.5.dp.toPx(), 7.dp.toPx())
    drawCircle(surface.copy(alpha = opacity), outer, dot)
    drawCircle(OnlineGreen.copy(alpha = opacity), outer - 1.5.dp.toPx(), dot)
}

@Composable
internal fun AvatarPresence(size: Int, presence: String) {
    val surface = MaterialTheme.colorScheme.surface
    Canvas(Modifier.size(size.dp).semantics { stateDescription = presence }) {
        drawAvatarPresence(center, this.size.minDimension, surface)
    }
}

internal const val SelfMapLocationLifetimeMs = 5 * 60_000L

/** A one-shot OS fix, held by the current Map only after resolving the exact My profile person. */
internal class SelfMapLocation(val marker: GraphMapPerson, val expiresAt: Long) {
    val observedAt: Long get() = expiresAt - SelfMapLocationLifetimeMs
}

internal suspend fun Api.selfMapLocation(profile: String, point: MapPoint, receivedAt: Long): SelfMapLocation? {
    if (point.lat !in -90.0..90.0 || point.lon !in -180.0..180.0) return null
    val id = primarySelfPersonId()?.takeIf { it > 0 } ?: return null
    val person = person(id, profile).takeIf { it.id == id && it.isSelf } ?: return null
    return SelfMapLocation(
        GraphMapPerson(id = id, name = person.displayName.ifBlank { "My profile" }, avatar = person.avatar,
            lat = point.lat, lon = point.lon, markerId = "my-live-location/$id", selfFix = true, precision = "reported"),
        receivedAt + SelfMapLocationLifetimeMs,
    )
}

internal fun mapObservationLabels(
    devices: List<FinderDeviceSummary>, live: List<LivePosition>, self: SelfMapLocation?, now: Long,
): Map<String, String> = buildMap {
    for (device in devices) {
        put("observation/${device.conversationId}", listOfNotNull(
            device.name.takeIf { it.isNotBlank() }, device.modelLabel(),
            device.locationReportTime().takeIf { it in 1..now }?.let { "Reported ${friendlyTime(it, now)}" },
        ).joinToString(" · "))
    }
    for (share in live) if (share.updatedTs in 1..now) {
        put("live/${share.personId}", "Updated ${friendlyTime(share.updatedTs, now)}")
    }
    if (self != null && self.observedAt in 1..now) {
        put(self.marker.stableKey, "Location checked ${friendlyTime(self.observedAt, now)}")
    }
}
