package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp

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
        val marker = device.contactMapMarker(now)
        if (marker?.observationLive == true) put(marker.id, PersonPresence.Live)
    }
}

internal class ScopedPersonPresence(
    val online: List<OnlineContact>,
    val live: LiveMapRead,
    val finder: FinderDevicesState,
    val finderTime: Long,
    val people: Map<Long, PersonPresence>,
    val retryFinder: () -> Unit,
    val foregroundSelf: ForegroundSelfPresence,
)

internal val LocalPersonPresence = compositionLocalOf<ScopedPersonPresence?> { null }

/** Only the exact identity is shared with avatars. The Map retains the coordinates. */
internal class ForegroundSelfPresence {
    private var entries by mutableStateOf<Map<Any, Long>>(emptyMap())
    val personIds: Collection<Long> get() = entries.values

    fun show(owner: Any, personId: Long) { entries = entries + (owner to personId) }
    fun clear(owner: Any) { entries = entries - owner }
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
    val selfIds = self.personIds
    val people = remember(online, live.positions, finder.devices, finderTime, selfIds) {
        resolvePersonPresence(online, live.positions, finder.devices, nowMillis()) +
            selfIds.associateWith { PersonPresence.SelfLive }
    }
    return remember(online, live, finder, finderTime, people, retryFinder, self) {
        ScopedPersonPresence(online, live, finder, finderTime, people, retryFinder, self)
    }
}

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
internal class SelfMapLocation(val marker: GraphMapPerson, val expiresAt: Long)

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
