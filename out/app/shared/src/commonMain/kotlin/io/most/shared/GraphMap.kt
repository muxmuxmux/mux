package io.most.shared

import androidx.compose.runtime.collectAsState

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.absoluteOffset
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.math.PI
import kotlin.math.atan
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.ln
import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.math.sinh
import kotlin.math.sqrt
import kotlin.math.tan

// The world map of where people live (graph.md "Map"): OpenStreetMap tiles like the location
// messages' map, and people grouped by country, region, city or person depending on the zoom. The
// core supplies each person's located place. Projected offsets stay in the map renderer.

@Serializable
data class GraphCity(val name: String = "", val region: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0)

@Serializable
data class GraphMapPerson(val id: Long = 0, val name: String = "", val avatar: String = "", val lat: Double = 0.0, val lon: Double = 0.0,
    val city: String = "", val country: String = "",
    val address: String = "", val why: List<GraphEvidence> = emptyList(),
    /** A likely place: the face gets a dashed ring (graph.md "Where people live"). */
    val inferred: Boolean = false,
    /** The address was geocoded (graph.md "Exact addresses"): closer zooms show a pin at this point. */
    val exact: Boolean = false, val exactLat: Double = 0.0, val exactLon: Double = 0.0,
    /** How certain the place is: certain, likely or guess; and how fine: exact, city, region or country. */
    val tier: String = "certain", val precision: String = "city", val certainty: Double = 1.0, val chosen: Boolean = false, val archived: Boolean = false,
    val markerId: String = "", val placeId: String = "",
    @kotlinx.serialization.Transient val observationId: Long = 0,
    @kotlinx.serialization.Transient val observationLive: Boolean = false,
    @kotlinx.serialization.Transient val observationCount: Int = 0,
    @kotlinx.serialization.Transient val liveShare: Boolean = false,
    @kotlinx.serialization.Transient val selfFix: Boolean = false,
    @kotlinx.serialization.Transient val avatarFallback: ImageVector? = null,
) {
    internal val stableKey: String get() = markerId.ifBlank { id.toString() }
    internal val hasLiveLocation: Boolean get() = observationLive || liveShare || selfFix
    internal val protectedPosition: Boolean get() = observationId > 0 || liveShare || selfFix
}

internal fun GraphMapPerson.mapPresenceLabel(online: Boolean = false, presence: PersonPresence? = null): String? = when {
    selfFix -> PersonPresence.SelfLive.label
    hasLiveLocation -> PersonPresence.Live.label
    observationId > 0 -> null
    presence != null -> presence.label
    online -> PersonPresence.Online.label
    else -> null
}

@Serializable
data class GraphMapData(
    val state: String = "off",
    val people: Map<String, GraphMapPerson> = emptyMap(),
    val unplaced: List<GraphMapPerson> = emptyList(),
    val myCity: GraphCity? = null,
    /** Exact addresses: the switch, whether the Map's question was answered, and progress. */
    val geocode: GeocodeStatus = GeocodeStatus(),
    /** The Photos toggle's remembered state: off until turned on (graph.md "Layers"). */
    val photosOn: Boolean = false,
    /** The Guesses toggle's remembered state: on until turned off (graph.md "Map"). */
    val guessesOn: Boolean = true,
)

@Serializable
data class GraphMapPlace(val name: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0, val zoom: Int = 9)

suspend fun Api.graphMap(profileId: String = GlobalProfileId): GraphMapData =
    client.request("graph.map", buildJsonObject { put("profile_id", profileId) })
suspend fun Api.graphSetMapPhotos(on: Boolean) { client.call("graph.map.photos", buildJsonObject { put("on", on) }) }
suspend fun Api.graphSetMapGuesses(on: Boolean) { client.call("graph.map.guesses", buildJsonObject { put("on", on) }) }
suspend fun Api.graphMapSearch(query: String): GraphMapPlace = client.request("graph.map.search", buildJsonObject { put("query", query) })
suspend fun Api.graphSetCity(name: String) { client.call("graph.nearby.set", buildJsonObject { put("name", name) }) }
suspend fun Api.graphSetCityAt(lat: Double, lon: Double) { client.call("graph.nearby.set", buildJsonObject { put("lat", lat); put("lon", lon) }) }
suspend fun Api.graphClearCity() { client.call("graph.nearby.set", buildJsonObject { }) }

const val WorldMinZoom = 1

/** Retries a missing tile or data response with bounded backoff while its view still needs it. */
internal suspend fun <T : Any> retryMapRequest(fetch: suspend () -> T?): T? {
    var backoff = 1_000L
    repeat(4) { attempt ->
        if (attempt > 0) {
            delay(backoff)
            backoff *= 2
        }
        val loaded = try { fetch() } catch (e: Exception) { e.rethrowCancellation(); null }
        currentCoroutineContext().ensureActive()
        if (loaded != null) return loaded
    }
    return null
}

/** Where the map opens: the user's city, a given place, or the world. */
fun initialCamera(data: GraphMapData?, focus: GraphMapPlace?): GeoCamera = when {
    focus != null -> GeoCamera(focus.lat, focus.lon, focus.zoom)
    data?.myCity != null -> GeoCamera(data.myCity.lat, data.myCity.lon, 4)
    else -> GeoCamera(35.0, 10.0, 2)
}

internal fun mapPictureCamera(visible: GeoCamera, protectedViewport: Boolean): GeoCamera =
    if (protectedViewport) initialCamera(null, null) else visible

internal fun separateMapCapture(markers: Collection<GraphMapPerson>, hasStatus: Boolean): Boolean =
    hasStatus || markers.any { it.protectedPosition }

/** Saves the map's camera with the Map screen's state (views.md "Opening screens"). */
val GeoCameraSaver: Saver<GeoCamera?, List<Double>> = Saver(
    save = { c -> c?.let { listOf(it.lat, it.lng, it.zoom) } },
    restore = { l -> if (l.size == 3) GeoCamera(l[0], l[1], l[2]) else null },
)

private class PackedMapPeople(
    val source: Map<String, GraphMapPerson>, val zoom: Double, val layout: MapPeopleLayout,
)

/** An address pin at the same point can also open its person's card. Keep all distinct addresses. */
internal fun distinctWorldMapPeople(people: Map<String, GraphMapPerson>, exact: Boolean): Map<String, GraphMapPerson> {
    fun point(person: GraphMapPerson) = if (exact && person.exact) person.exactLat to person.exactLon else person.lat to person.lon
    val addresses = people.values.asSequence().filter { it.placeId.isNotEmpty() }
        .map { Triple(it.id, point(it), exact && it.exact) }.toSet()
    val livePoints = people.values.asSequence().filter { it.hasLiveLocation }.map { it.id to point(it) }.toSet()
    val selfPoints = people.values.asSequence().filter { it.selfFix }.map { it.id to point(it) }.toSet()
    return people.filterValues { person ->
        val point = point(person)
        when {
            person.selfFix || person.observationId > 0 -> true
            person.id to point in selfPoints -> false
            person.protectedPosition || person.placeId.isNotEmpty() -> true
            person.id to point in livePoints -> false
            else -> Triple(person.id, point, exact && person.exact) !in addresses
        }
    }
}

internal fun mapPersonObservationPoints(
    id: Long, finder: List<FinderDeviceSummary>, live: List<LivePosition>, self: GraphMapPerson?,
): List<MapPoint> = if (id <= 0) emptyList() else buildList {
    addAll(finder.filter { it.personId == id }.mapNotNull(FinderDeviceSummary::savedMapPoint))
    addAll(live.filter { it.personId == id && it.lat in -90.0..90.0 && it.lng in -180.0..180.0 }
        .map { MapPoint(it.lat, it.lng) })
    if (self?.id == id) add(MapPoint(self.lat, self.lon))
}

internal fun unrepresentedMapPlaces(
    focus: PersonMapFocus?, people: Collection<GraphMapPerson>, exact: Boolean,
): List<PersonMapPlace> {
    if (focus == null) return emptyList()
    val markers = people.filter { it.id == focus.personId && !it.protectedPosition }
    return focus.markerPlaces.filterNot { place ->
        markers.any { marker ->
            marker.placeId == place.id || marker.placeId.isEmpty() && place.primary && place.addressSources.isEmpty() &&
                (if (exact && marker.exact) marker.exactLat == place.lat && marker.exactLon == place.lon
                else marker.lat == place.lat && marker.lon == place.lon)
        }
    }
}

/** The shared Map renders people, independently placed addresses, and optional layers. */
@Composable
internal fun WorldPeopleMap(api: Api, data: GraphMapData, camera: GeoCamera, onCamera: (GeoCamera) -> Unit, modifier: Modifier = Modifier,
    onGlide: (GeoCamera) -> Unit = onCamera, onPerson: (GraphMapPerson) -> Unit = {},
    photos: List<GPhotosMapCell> = emptyList(), exactHomes: Boolean = true,
    onPhotos: (List<GPhotosMapCell>) -> Unit = {},
    interactive: Boolean = true, cachedTilesOnly: Boolean = false,
    matchingPeople: Set<Long>? = null, quietPhotos: Boolean = false, selectedPerson: Long = 0,
    showProgress: Boolean = false, layersLoading: Boolean = false,
    onBlank: () -> Unit = {}, focusedPhotos: Boolean = false, selectedPhotoKeys: Set<String> = emptySet(),
    placePins: List<PersonMapPlace> = emptyList(), onPlace: ((PersonMapPlace) -> Unit)? = null, allowExactAddresses: Boolean = true,
    peopleReadPending: Boolean = false, onContactPass: ((Boolean, Boolean) -> Unit)? = null,
    onHoverPerson: ((GraphMapPerson, Boolean) -> Unit)? = null,
    onHoverPlace: ((PersonMapPlace) -> Unit)? = null,
    activities: List<MapActivity> = emptyList(), onActivity: (List<String>) -> Unit = {},
    presence: Map<Long, PersonPresence> = emptyMap(), stories: Map<Long, Boolean> = emptyMap(),
    captureLayer: GraphicsLayer? = null, onCaptureFrame: (() -> Unit)? = null,
    observationLabels: Map<String, String> = emptyMap(),
) {
    val services = rememberDeviceServices()
    val faces = remember(api) { mutableStateMapOf<String, ImageBitmap?>() }
    val thumbs = remember { mutableStateMapOf<String, ImageBitmap>() }
    val thumbAsked = remember { HashSet<String>() }
    val measurer = rememberTextMeasurer(cacheSize = 128)
    val initials = remember { HashMap<String, TextLayoutResult>() }
    val tiles = remember { mutableStateMapOf<String, ImageBitmap>() }
    var loadingTiles by remember { mutableStateOf(0) }
    val tilePx = with(LocalDensity.current) { 256.dp.toPx() }
    val density = LocalDensity.current
    val accent = MaterialTheme.colorScheme.primary
    val surface = MaterialTheme.colorScheme.surface
    val onSurface = MaterialTheme.colorScheme.onSurface
    val placeholder = MaterialTheme.colorScheme.secondaryContainer
    val avatarInk = MaterialTheme.colorScheme.onSecondaryContainer
    val mapBackground = MaterialTheme.colorScheme.surfaceVariant
    val reducedMotion = rememberReducedMotion()
    // Clipped to its own bounds, so neither tiles nor people ever draw over the search bar.
    BoxWithConstraints(modifier.clipToBounds().background(mapBackground)) {
        val w = with(density) { maxWidth.toPx() }
        val h = with(density) { maxHeight.toPx() }
        // One projection for tiles, people and gestures (MapProjection), so they always line up.
        val proj = MapProjection(camera, tilePx.toDouble(), w.toDouble(), h.toDouble())
        val needed = proj.visibleTiles().map { (pos, t) -> t to pos }
        val visible = needed.map { it.first }.distinct()
        val tileRequests = if (!cachedTilesOnly) visible else visible.flatMap { (level, x, y) ->
            (0..minOf(4, level - WorldMinZoom)).map { wider -> Triple(level - wider, x shr wider, y shr wider) }
        }.distinct()
        for ((level, column, row) in tileRequests) {
            // A still-visible tile keeps its request when the viewport changes around it.
            key(level, column, row) {
                LaunchedEffect(services, cachedTilesOnly) {
                    val cacheKey = "$level/$column/$row"
                    if (cacheKey !in tiles) {
                        loadingTiles++
                        try {
                            val image = if (cachedTilesOnly) services.cachedMapTile(level, column, row)
                            else retryMapRequest { services.mapTile(level, column, row) }
                            image?.let { tiles[cacheKey] = it }
                        } finally {
                            loadingTiles--
                        }
                    }
                }
            }
        }
        if (showProgress && !cachedTilesOnly) {
            // Use disk-cached wider tiles while visible tiles fill in. This makes the profile's
            // cached preview tiles useful here without prefetching any tiles over the network.
            val parents = visible.flatMap { (level, x, y) ->
                (1..minOf(4, level - WorldMinZoom)).map { dz -> Triple(level - dz, x shr dz, y shr dz) }
            }.distinct()
            for ((level, column, row) in parents) key(level, column, row) {
                LaunchedEffect(services) {
                    val cacheKey = "$level/$column/$row"
                    if (cacheKey !in tiles) services.cachedMapTile(level, column, row)?.let { tiles[cacheKey] = it }
                }
            }
        }
        LaunchedEffect(visible) {
            // Keep visible tiles and favour nearby levels for the fallback while panning and zooming.
            if (tiles.size > 300) {
                val keep = visible.map { (level, column, row) -> "$level/$column/$row" }.toSet()
                val excess = tiles.size - 300
                tiles.keys.filter { it !in keep }
                    .sortedByDescending { kotlin.math.abs(it.substringBefore('/').toInt() - proj.tileZoom) }
                    .take(excess).forEach { tiles.remove(it) }
            }
        }
        val zoom = mapPackingZoom(camera.zoom)
        val exact = allowExactAddresses && exactHomes && zoom >= ExactAddressZoom
        val requested = rememberUpdatedState(Triple(data.people, zoom, exact))
        var coarsePacking by remember(api, tilePx, density.density) { mutableStateOf<PackedMapPeople?>(null) }
        var exactPacking by remember(api, tilePx, density.density) { mutableStateOf<PackedMapPeople?>(null) }
        LaunchedEffect(api, tilePx, density.density) {
            snapshotFlow { requested.value }.collect { (source, level, useExact) ->
                if (source.isEmpty()) return@collect
                val previous = if (useExact) exactPacking else coarsePacking
                if (previous?.source === source && previous.zoom == level) return@collect
                suspend fun pack(exactPoints: Boolean): PackedMapPeople = withContext(Dispatchers.Default) {
                    PackedMapPeople(source, level,
                        MapPeopleLayout(source.values, exactPoints, level, tilePx.toDouble(), density.density))
                }
                // Keep a coarse layout available when leaving street zoom or framing a share.
                if (useExact && coarsePacking == null) coarsePacking = pack(false)
                val packed = pack(useExact)
                if (useExact) exactPacking = packed else coarsePacking = packed
                delay(50)
            }
        }
        val packing = if (exact) exactPacking ?: coarsePacking else coarsePacking
        val packingPeople = remember(packing, data.people) { data.people.isNotEmpty() && packing?.source != data.people }
        val face = with(density) { mapPersonDp(camera.zoom).dp.toPx() }
        val margin = MapMarkerMarginDp * density.density
        val positionedPlaces = remember(placePins, camera, w, h, density, interactive) {
            positionedPlacePins(placePins, proj, density.density, compact = !interactive)
        }
        val people = remember(packing, camera, w, h, face, data.people) {
            val visible = packing?.layout?.visible(proj, face, margin).orEmpty()
            if (packing?.source === data.people) visible else visible.filter { data.people[it.person.stableKey] == it.person }
        }
        val thumb = with(density) { (photoThumbDp(camera.zoom) * if (focusedPhotos) 1.2f else 1f).dp.toPx() }
        val orderedPhotos = remember(photos) { photos.sortedBy { it.key } }
        val photoMarkers = remember(orderedPhotos, people, camera, w, h, density, focusedPhotos, positionedPlaces, interactive) {
            if (orderedPhotos.isEmpty()) return@remember emptyList()
            val items = orderedPhotos.map { p ->
                val (x, y) = proj.point(p.lat, p.lon)
                MapPhotoItem(Offset(x.toFloat(), y.toFloat()), p)
            }
            val groups = groupMapPhotos(items, w, h, density.density, proj.left, proj.top)
            val slots = photoSlots(groups, people, face, thumb, positionedPlaces.map { it.second }, PlacePinTargetDp * density.density / 2,
                frame = if (interactive) null else Size(w, h))
            groups.mapIndexed { i, group -> MapPhotoVisual(group, thumb, density.density, slots[i]) }
        }
        val motion = remember(exactHomes, density.density) { MapMarkerMotion(density.density) }
        val bodies = remember(people, photoMarkers, exactHomes, face, density.density, interactive) {
            if (!interactive || people.size + photoMarkers.size > MaxAnimatedMarkers || !exactHomes) emptyList() else {
                val tails = 7f * density.density
                people.map { p ->
                    val anchor = if (p.exact) p.anchor - Offset(0f, face / 2f + tails) else p.anchor
                    MapMarkerBody("person:${p.person.stableKey}", p.slot, face / 2f, weight = 1.5f, anchor = anchor)
                } + photoMarkers.map { it.body }
            }
        }
        val currentBodies = rememberUpdatedState(bodies)
        var markerFrame by remember { mutableStateOf(0) }
        LaunchedEffect(motion, reducedMotion) {
            var applied: List<MapMarkerBody>? = null
            while (true) {
                val targets = snapshotFlow { currentBodies.value }.first { it !== applied }
                motion.retarget(targets)
                applied = targets
                if (reducedMotion) {
                    motion.finish()
                    markerFrame++
                } else while (motion.running) {
                    withFrameNanos { time ->
                        val next = currentBodies.value
                        motion.retarget(next)
                        applied = next
                        motion.advance(time)
                        markerFrame++
                    }
                }
            }
        }
        fun personAt(i: Int): Offset = if (bodies.isEmpty()) people[i].slot else motion.position(bodies[i])
        fun photoAt(i: Int): Offset = if (bodies.isEmpty()) photoMarkers[i].body.rest else motion.position(bodies[people.size + i])
        val activityPins = remember(activities, camera, w, h, density.density) {
            mapActivityMarkers(activities, proj, 40f * density.density)
        }
        val activityRoutes = remember(activities, camera, w, h, tilePx) {
            activities.flatMap { activity ->
                mapActivitySegments(activity, proj).map { PositionedMapActivityRoute(it, activity.status == "upcoming") }
            }
        }

        // The cache limits apply to decoded pictures. Every face still draws and can be tapped.
        val wanted = remember(people) {
            people.asSequence().map { it.person.avatar }.filter { it.isNotBlank() }.distinct().take(MaxFaces).toSet()
        }
        val fallbackIcons = remember(people) { people.mapNotNull { it.person.avatarFallback }.distinct() }
        val fallbackPainters = fallbackIcons.associateWith { icon -> key(icon) { rememberVectorPainter(icon) } }
        LaunchedEffect(api, wanted) {
            for (uri in wanted) {
                if (uri !in faces) faces[uri] = avatarBitmap(api, uri, 96)?.let { roundFace(it, FacePx) }
            }
            if (faces.size > MaxFaces) faces.keys.filter { it !in wanted }.take(faces.size - MaxFaces).forEach { faces.remove(it) }
        }
        val covers = remember(photoMarkers) { photoMarkers.flatMap { it.photoUris }.distinct().take(MaxThumbs).toSet() }
        LaunchedEffect(covers) {
            for (uri in covers) {
                if (uri in thumbs || uri in thumbAsked) continue
                avatarBitmap(api, "mxc://most.local/$uri", 144)?.let { roundedThumb(it, ThumbPx) }?.let { thumbs[uri] = it }
                thumbAsked.add(uri)
            }
            if (thumbs.size > MaxThumbs) thumbs.keys.filter { it !in covers }.take(thumbs.size - MaxThumbs).forEach { thumbs.remove(it); thumbAsked.remove(it) }
            if (thumbAsked.size > MaxThumbs * 2) thumbAsked.retainAll(covers)
        }
        fun prominent(person: GraphMapPerson) =
            (selectedPerson > 0 && person.id == selectedPerson) || matchingPeople?.contains(person.id) == true
        fun scaleOf(person: GraphMapPerson) = if (prominent(person)) 1.36f else 1f
        val paintOrder = remember(people, matchingPeople, selectedPerson) { mapPersonPaintOrder(people, matchingPeople, selectedPerson) }
        val latest = rememberUpdatedState(proj)
        val latestGlide = rememberUpdatedState(onGlide)
        val latestCamera = rememberUpdatedState(onCamera)
        val latestTap = rememberUpdatedState<(Offset) -> Unit>(tap@{ tap ->
            if (onPlace != null) {
                hitMapPlace(positionedPlaces, tap, mapPlaceSymbolDp(camera.zoom) * density.density / 2)?.let { onPlace(it); return@tap }
            }
            hitMapPerson(people, tap, face / 2f, ::scaleOf, paintOrder, ::personAt)?.let { onPerson(it); return@tap }
            for (i in photoMarkers.indices.reversed()) {
                val marker = photoMarkers[i]
                if (marker.hit(photoAt(i), tap)) { onPhotos(marker.group.photos); return@tap }
            }
            val person = hitMapPerson(people, tap, mapAvatarTouchRadius(face, density.density), ::scaleOf, centre = ::personAt)
            if (person != null) onPerson(person)
            else if (onPlace != null) {
                val place = hitMapPlace(positionedPlaces, tap, PlacePinTargetDp * density.density / 2)
                if (place != null) onPlace(place) else onBlank()
            } else onBlank()
        })
        val hover = if (onHoverPerson == null && onHoverPlace == null) Modifier else Modifier.mapMouseHover(PointerEventType.Move) { point ->
            val place = hitMapPlace(positionedPlaces, point, mapPlaceSymbolDp(camera.zoom) * density.density / 2)
            if (place != null && onHoverPlace != null) onHoverPlace(place)
            else hitMapPerson(people, point, face / 2, ::scaleOf, paintOrder, ::personAt)?.let { onHoverPerson?.invoke(it, exact) }
        }
        Canvas(Modifier.fillMaxSize().then(hover)
            .pointerInput(Unit) {
                detectTapGestures(
                    onDoubleTap = if (!interactive) null else { at ->
                        val p = latest.value
                        if (p.zoom < MaxZoom) latestGlide.value(p.zoomedInAt(at.x.toDouble(), at.y.toDouble()))
                    },
                    onTap = { latestTap.value(it) },
                )
            }
            .then(if (!interactive) Modifier else Modifier.pointerInput(Unit) {
                // Pinch zooms smoothly around the fingers, by any fraction of a level.
                detectTransformGestures { centroid, pan, zoomBy, _ ->
                    val p = latest.value
                    val panned = MapProjection(p.moved(pan.x.toDouble(), pan.y.toDouble()), p.tilePx, p.width, p.height)
                    val dz = if (zoomBy > 0f && zoomBy != 1f) ln(zoomBy.toDouble()) / ln(2.0) else 0.0
                    latestCamera.value(if (dz == 0.0) panned.moved(0.0, 0.0) else panned.zoomedAround(centroid.x.toDouble(), centroid.y.toDouble(), dz))
                }
            })) {
            @Suppress("UNUSED_EXPRESSION") markerFrame
            val photoOpacity = if (focusedPhotos) 1f else photoAlpha(camera.zoom) * if (quietPhotos) 0.32f else 1f
            fun DrawScope.paintMap(capturing: Boolean) {
                for (layer in MapLayerOrder) when (layer) {
                    MapLayer.Tiles -> {
                        if (cachedTilesOnly && tiles.isEmpty()) {
                            val grid = onSurface.copy(alpha = .08f)
                            val step = 44.dp.toPx()
                            val left = (-proj.left).mod(step.toDouble()).toFloat()
                            val top = (-proj.top).mod(step.toDouble()).toFloat()
                            for (i in 0..(size.width / step).toInt()) {
                                val x = left + i * step
                                drawLine(grid, Offset(x, 0f), Offset(x, size.height))
                            }
                            for (i in 0..(size.height / step).toInt()) {
                                val y = top + i * step
                                drawLine(grid, Offset(0f, y), Offset(size.width, y))
                            }
                        }
                        drawTiles(needed, proj, tiles)
                        drawMapActivityRoutes(activityRoutes, accent, surface)
                    }
                    MapLayer.Photos -> for ((i, marker) in photoMarkers.withIndex()) {
                        val selected = marker.group.photos.any { it.key in selectedPhotoKeys }
                        drawMapPhotos(marker, if (capturing) marker.group.anchor else photoAt(i), thumbs, surface, onSurface, placeholder, measurer, photoOpacity,
                            outline = if (focusedPhotos || selected) accent else surface,
                            outlineWidth = (if (selected) 2.5f else if (focusedPhotos) 1.5f else 1f) * density.density)
                    }
                    MapLayer.People -> {
                        var visibleContact = false
                        fun drawPerson(i: Int, opacity: Float) {
                            val marker = people[i]
                            if (capturing && marker.person.protectedPosition) return
                            val position = if (capturing) marker.anchor else personAt(i)
                            val diameter = face * scaleOf(marker.person)
                            drawMapPerson(marker, position, diameter, faces[marker.person.avatar], initials,
                                density, measurer, accent, onSurface, surface, placeholder, avatarInk, opacity,
                                presence = !capturing && marker.person.mapPresenceLabel(presence = presence[marker.person.id]) != null,
                                storyUnseen = if (capturing) null else stories[marker.person.id],
                                fallback = marker.person.avatarFallback?.let(fallbackPainters::get))
                            val radius = diameter / 2
                            if (onContactPass != null && !visibleContact && position.x in -radius..(size.width + radius) &&
                                position.y in -radius..(size.height + radius)) visibleContact = true
                        }
                        for (i in paintOrder) {
                            val person = people[i].person
                            val subdued = (matchingPeople != null || selectedPerson > 0) && !prominent(person) && !person.selfFix
                            drawPerson(i, if (subdued) .23f else 1f)
                        }
                        if (!capturing && onContactPass != null) {
                            val exactPackingPending = exact && data.people.isNotEmpty() && exactPacking?.source != data.people
                            onContactPass(visibleContact, peopleReadPending || packingPeople || exactPackingPending)
                        }
                    }
                }
            }
            if (captureLayer != null) {
                captureLayer.record(this, layoutDirection, IntSize(size.width.roundToInt(), size.height.roundToInt())) {
                    drawRect(mapBackground)
                    paintMap(capturing = true)
                }
                onCaptureFrame?.invoke()
            }
            paintMap(capturing = false)
        }
        // Canvas handles pointer selection. These targets expose each address or current location to the keyboard and screen reader.
        for ((index, marker) in people.withIndex()) {
            val person = marker.person
            val markerPresence = person.mapPresenceLabel(presence = presence[person.id])
            if (!person.protectedPosition &&
                (!interactive || person.placeId.isEmpty() && markerPresence == null && person.id !in stories)) continue
            key(person.stableKey) {
                val location = when {
                    person.hasLiveLocation -> null
                    person.observationId > 0 -> "Reported location"
                    person.placeId.isNotEmpty() -> "Contact address"
                    else -> null
                }
                val description = listOfNotNull(person.name, person.city, location, markerPresence,
                    observationLabels[person.stableKey], "Story available".takeIf { person.id in stories })
                    .filter { it.isNotBlank() }.joinToString(" · ")
                Box(Modifier.absoluteOffset {
                    @Suppress("UNUSED_EXPRESSION") markerFrame
                    val position = personAt(index)
                    val radius = face * scaleOf(person) / 2
                    IntOffset((position.x - radius).roundToInt(), (position.y - radius).roundToInt())
                }.size(with(density) { (face * scaleOf(person)).toDp() }).semantics {
                    contentDescription = description
                    onClick(if (person.placeId.isNotEmpty()) "Show address" else "Show contact location") { onPerson(person); true }
                }.onKeyEvent { event ->
                    if (event.type != KeyEventType.KeyUp || (event.key != Key.Enter && event.key != Key.Spacebar)) false
                    else { onPerson(marker.person); true }
                }.focusable())
            }
        }
        if (interactive) MapActivityPins(activityPins, onActivity)
        if (showProgress && (layersLoading || loadingTiles > 0 || packingPeople)) {
            LinearProgressIndicator(Modifier.align(Alignment.TopCenter).fillMaxWidth().height(2.dp))
        }
        if (!cachedTilesOnly || tiles.isNotEmpty()) Text("© OpenStreetMap contributors", fontSize = 9.sp, color = Color.Black,
            modifier = Modifier.align(Alignment.BottomEnd).background(Color.White.copy(alpha = 0.7f)).padding(horizontal = 3.dp))
    }
}

/** The tiles on screen; a missing one is stood in for by a loaded wider or closer level. */
private fun androidx.compose.ui.graphics.drawscope.DrawScope.drawTiles(needed: List<Pair<Triple<Int, Int, Int>, Pair<Int, Int>>>,
    proj: MapProjection, tiles: Map<String, ImageBitmap?>) {
    val size = proj.tileSize
    val cell = IntSize(size.roundToInt() + 1, size.roundToInt() + 1)
    for ((t, pos) in needed) {
        val (ox, oy) = proj.tileOrigin(pos.first, pos.second)
        val dst = IntOffset(ox.roundToInt(), oy.roundToInt())
        val img = tiles["${t.first}/${t.second}/${t.third}"]
        if (img != null) {
            drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height), dstOffset = dst, dstSize = cell)
            continue
        }
        // While this level loads, a wider level's tile stands in, scaled up; otherwise the
        // closer level's four tiles, scaled down (graph.md "Tiles fill in while loading").
        val parent = parentTileFor(t.first, t.second, t.third, 6) { tiles[it] != null }
        if (parent != null) {
            val pimg = tiles[parent.first]!!
            val (fx, fy, fs) = parent.second
            val sx = (fx * pimg.width).roundToInt()
            val sy = (fy * pimg.height).roundToInt()
            val ss = maxOf(1, (fs * pimg.width).roundToInt())
            drawImage(pimg, srcOffset = IntOffset(sx, sy), srcSize = IntSize(ss, ss), dstOffset = dst, dstSize = cell)
            continue
        }
        val half = size / 2
        for (ch in childTilesOf(t.first, t.second, t.third)) {
            val cimg = tiles["${ch.first}/${ch.second}/${ch.third}"] ?: continue
            val cx = ox + (ch.second - t.second * 2) * half
            val cy = oy + (ch.third - t.third * 2) * half
            drawImage(cimg, srcOffset = IntOffset.Zero, srcSize = IntSize(cimg.width, cimg.height),
                dstOffset = IntOffset(cx.roundToInt(), cy.roundToInt()), dstSize = IntSize(half.roundToInt() + 1, half.roundToInt() + 1))
        }
    }
}

/** The Map screen (graph.md "Map"), from the rail or a profile's city. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun WorldMapScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit, query: String? = null,
    photosOn: Boolean = false, photoPerson: Long = 0, photoPersonName: String = "", pickFor: Long = 0,
    focusPerson: Long = 0, focusPlace: String = "", preview: PersonMapFocus? = null, onOpenPhotos: (Long, String) -> Unit = { _, _ -> },
    onOpenActivitySource: (MapActivitySource) -> Unit = {},
    finderConversation: Long = 0, onOpenDevice: (Long, String) -> Unit = { _, _ -> },
    fromProfileMap: Boolean = false, profilePlacesAllowed: Boolean = true, profileContact: MapPersonCard? = null,
    readRecentFix: (suspend () -> RecentMapFix?)? = null,
    cachedTilesOnly: Boolean = false,
) {
    // Coming back from a profile opened here restores what the map showed: the back stack keeps this
    // screen's saved state, and forgets it when Back closes the map (views.md "Opening screens").
    val profiles = LocalProfiles.current
    val mapProfile = profiles?.active ?: GlobalProfileId
    val photoProfile = profiles?.scopeId ?: EverythingProfileId
    var mineOnly by rememberSaveable(mapProfile) { mutableStateOf(false) }
    var pastActivities by rememberSaveable(mapProfile) { mutableStateOf(false) }
    var data by remember(mapProfile) { mutableStateOf<GraphMapData?>(null) }
    var opening by remember { mutableStateOf(true) }
    var refreshing by remember { mutableStateOf(false) }
    var viewportStarted by remember { mutableStateOf(false) }
    var worldRevision by remember { mutableStateOf(0) }
    var queryResolved by remember { mutableStateOf(query == null) }
    var settingsReady by remember { mutableStateOf(false) }
    var settingsFailed by remember { mutableStateOf(false) }
    var peopleError by remember { mutableStateOf(false) }
    var savedCamera by rememberSaveable(stateSaver = GeoCameraSaver) { mutableStateOf<GeoCamera?>(null) }
    // Device locations only centre the current visit.
    var locationCamera by remember(mapProfile) { mutableStateOf<GeoCamera?>(null) }
    var protectedViewport by remember(mapProfile) { mutableStateOf(finderConversation > 0) }
    val camera by remember { derivedStateOf { locationCamera ?: savedCamera } }
    fun setCamera(next: GeoCamera) {
        if (locationCamera == null && !protectedViewport) savedCamera = next else locationCamera = next
    }
    var searchOpen by rememberSaveable { mutableStateOf(false) }
    var searchText by rememberSaveable { mutableStateOf("") }
    var locating by remember { mutableStateOf(false) }
    val snackbar = remember { SnackbarHostState() }
    var error by remember { mutableStateOf<String?>(null) }
    var mapSize by remember { mutableStateOf(IntSize.Zero) }
    var mapSideInsets by remember { mutableStateOf<Pair<Int, Int>?>(null) }
    // The Photos layer (google-photos.md "Photos on the Map"): this screen's own choice (a tap on
    // the Photos toggle, or opened with Photos on from a profile), else the remembered one; its
    // person filter. People and live locations are always shown (graph.md "Layers").
    var photosChoice by rememberSaveable { mutableStateOf<Boolean?>(if (photosOn) true else null) }
    var photoFilter by rememberSaveable { mutableStateOf(photoPerson) }
    var selectedPerson by rememberSaveable(mapProfile) { mutableStateOf(focusPerson) }
    var pendingFit by rememberSaveable { mutableStateOf(focusPerson.takeIf { it > 0 }) }
    var profileAccessRevision by remember(mapProfile) { mutableStateOf(0) }
    val accessRevision = IncognitoState.revision to profileAccessRevision
    val profileOriginSelection = fromProfileMap && selectedPerson == focusPerson
    val checkProfilePlaces = profileOriginSelection && profilePlacesAllowed && !IncognitoState.on
    var profilePlacesGranted by remember(api, mapProfile, focusPerson, checkProfilePlaces, accessRevision) { mutableStateOf<Boolean?>(null) }
    LaunchedEffect(api, mapProfile, focusPerson, checkProfilePlaces, accessRevision) {
        if (!checkProfilePlaces) return@LaunchedEffect
        val granted = try { api.profileMapAllowsCombinedSources(focusPerson, mapProfile) }
        catch (e: Exception) { e.rethrowCancellation(); false }
        currentCoroutineContext().ensureActive()
        if (accessRevision == (IncognitoState.revision to profileAccessRevision)) profilePlacesGranted = granted
    }
    val readCombinedFocus = !profileOriginSelection || checkProfilePlaces && profilePlacesGranted == true
    var focusData by remember(mapProfile) { mutableStateOf(preview) }
    var focusLoading by remember { mutableStateOf(focusPerson > 0 && preview == null) }
    var focusRevision by remember { mutableStateOf(0) }
    var focusSettled by remember(selectedPerson, focusRevision) { mutableStateOf(false) }
    var readFocusRevision by remember(mapProfile) { mutableStateOf(-1) }
    var photoRevision by remember { mutableStateOf(0) }
    var photoAccessRevision by remember(photoProfile) { mutableStateOf(0) }
    val focus = focusData?.takeIf { it.personId == selectedPerson && readCombinedFocus }
    val exactAllowed = !settingsReady || data?.geocode?.enabled == true
    val focused = remember(focus, exactAllowed) {
        if (exactAllowed || focus == null) focus else focus.copy(places = focus.places.mapNotNull { place ->
            if (place.approximate) place
            else if (place.coarseLat != null && place.coarseLon != null) {
                place.copy(lat = place.coarseLat, lon = place.coarseLon, approximate = true, precision = "location")
            } else null
        })
    }
    var selection by remember(mapProfile) { mutableStateOf<MapCardSelection?>(null) }
    var addressPlace by rememberSaveable(mapProfile) { mutableStateOf("") }
    val addressSelection = addressPlace.takeIf { it.isNotEmpty() }?.let { MapCardSelection.Place(it, requireAddressSource = true) }
    val visibleSelection = addressSelection ?: selection
    var hoveredPerson by remember(mapProfile, camera) { mutableStateOf<GraphMapPerson?>(null) }
    var hoveredExact by remember(mapProfile, camera) { mutableStateOf(false) }
    var hoveredPlace by remember(mapProfile, selectedPerson, camera) { mutableStateOf<String?>(null) }
    val placeSelection = visibleSelection as? MapCardSelection.Place
    val photoSelection = selection as? MapCardSelection.Photos
    var focusedPhotoChoice by rememberSaveable(selectedPerson) { mutableStateOf<Boolean?>(null) }
    val storedPhotos = mapPhotosOn(photosChoice, data?.photosOn ?: false)
    val photosLayer = if (selectedPerson > 0) focusedPhotoChoice ?: ((focused?.photoTotal ?: 0) > 0) else storedPhotos
    val effectivePhotoPerson = selectedPerson.takeIf { it > 0 } ?: photoFilter
    val initialPhotos = remember { InitialMapPhotos() }
    var contactFramePassed by remember { mutableStateOf(false) }
    LaunchedEffect(initialPhotos) {
        initialPhotos.awaitContactFrame { withFrameNanos { } }
        contactFramePassed = true
    }
    val photosRequestedDirectly = photosOn ||
        if (selectedPerson > 0) focusedPhotoChoice == true else photosChoice == true
    val startPhotos = photosLayer && (photosRequestedDirectly || contactFramePassed)
    var searchMatches by remember { mutableStateOf<List<MapPersonMatch>>(emptyList()) }
    var searchPlace by remember { mutableStateOf<GraphMapPlace?>(null) }
    var loadedQuery by remember { mutableStateOf("") }
    var matchAvatarRevision by remember { androidx.compose.runtime.mutableIntStateOf(0) }
    var fitQuery by rememberSaveable { mutableStateOf("") }
    var searchHeight by remember { mutableStateOf(0) }
    var cardHeight by remember { mutableStateOf(0) }
    val searchQuery = searchText.trim()
    val matches = if (!mineOnly && searchOpen && loadedQuery == searchQuery) searchMatches else emptyList()
    val matchedIds = remember(matches) { matches.mapTo(HashSet()) { it.personId } }
    // The Guesses toggle (graph.md "Map"): this screen's tap, else the remembered choice.
    var guessesChoice by rememberSaveable { mutableStateOf<Boolean?>(null) }
    val guessesOn = guessesChoice ?: (data?.guessesOn ?: true)
    var openingPhotos by remember { mutableStateOf<kotlinx.coroutines.Job?>(null) }
    // A tapped person's card, with Directions (graph.md "Directions"), and what the maps app said.
    var personCard by remember { mutableStateOf(profileContact?.takeIf { it.personId == selectedPerson }) }
    var mapsNote by remember { mutableStateOf<String?>(null) }
    val maps = rememberMapsOpener()
    // The exact addresses question was answered (or dismissed) while the map is open.
    var askedExact by remember { mutableStateOf(false) }
    // The empty note's syncing line and Add more sources (graph.md "Map").
    val accounts = rememberAccountsList(api)
    var sourcesOpen by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val active = LocalScreenActive.current
    val isActive by rememberUpdatedState(active)
    val graphAvailable = data?.state?.let { it == "on" } ?: true
    val activityFilter = MapActivityFilter(mapProfile, mineOnly, pastActivities)
    val activityAllowed = pickFor == 0L && settingsReady && graphAvailable && !IncognitoState.on
    var activityRevision by remember(mapProfile) { mutableStateOf(0) }
    // Kept while a change reads them again, so the map does not lose them for that time.
    var activities by remember(api, activityFilter, accessRevision) { mutableStateOf(emptyList<MapActivity>()) }
    var activityCursor by remember(api, activityFilter, activityRevision, accessRevision) { mutableStateOf<String?>("") }
    var requestedPage by remember(api, activityFilter, activityRevision, accessRevision) { mutableStateOf(0) }
    var settledPage by remember(api, activityFilter, activityRevision, accessRevision) { mutableStateOf(-1) }
    var activityFailed by remember(api, activityFilter, activityRevision, accessRevision) { mutableStateOf(false) }
    var activityIds by rememberSaveable(mapProfile) { mutableStateOf(arrayListOf<String>()) }
    var activityId by rememberSaveable(mapProfile) { mutableStateOf("") }
    var sourceBusy by remember(activityId, activityFilter, activityRevision, accessRevision) { mutableStateOf(false) }
    var sourceUnavailable by remember(activityId, activityFilter, activityRevision, accessRevision) { mutableStateOf(false) }
    val activityContext by rememberUpdatedState(Triple(activityFilter, activityRevision, accessRevision))
    val selectedActivities = if (!activityAllowed) emptyList() else activities.filter { it.id in activityIds }
    val selectedActivity = selectedActivities.firstOrNull { it.id == activityId }
    LaunchedEffect(api, active, activityAllowed, activityFilter, activityRevision, accessRevision, requestedPage) {
        if (!active || !activityAllowed || settledPage == requestedPage) return@LaunchedEffect
        val cursor = activityCursor ?: return@LaunchedEffect
        val requestAccess = profileAccessRevision
        activityFailed = false
        val success = readMapActivityPages(activityFilter, cursor,
            read = { pageCursor -> retryMapRequest {
                AppForeground.await()
                if (requestAccess == profileAccessRevision) api.mapActivities(activityFilter, pageCursor) else null
            } }, onPage = { pageCursor, added, next ->
                if (requestAccess == profileAccessRevision) {
                    if (pageCursor.isEmpty()) activities = added.distinctBy { it.id }
                    else if (added.isNotEmpty()) activities = (activities + added).distinctBy { it.id }
                    activityCursor = next
                }
            })
        if (requestAccess == profileAccessRevision) {
            activityFailed = !success
            settledPage = requestedPage
        }
    }
    val previewPhotos = remember(focused?.photos) { focused?.photos.orEmpty().mapIndexed { i, photo ->
        GPhotosMapCell("preview/$i", photo.lat, photo.lon, 1, photo.uri, photo.taken, photo.city)
    } }
    // The Photos layer's cells for what is on screen (google-photos.md "Photos on the Map"): counted
    // in the core for the viewport and a margin, read again as the map moves to new cells. A fresh
    // load (turned on or another person) shows its progress until the first cells arrive.
    var mapPhotos by remember(photoProfile) { mutableStateOf<List<GPhotosMapCell>>(emptyList()) }
    var photosLoading by remember(photoProfile) { mutableStateOf(false) }
    var photosError by remember(photoProfile) { mutableStateOf<String?>(null) }
    var loadedPerson by remember(photoProfile) { mutableStateOf<Long?>(null) }
    val photoQuery = camera?.takeIf {
        profiles?.loaded != false && viewportStarted && graphAvailable && startPhotos && mapSize.width > 0
    }?.let { c ->
        photoCellQuery(c, with(LocalDensity.current) { 256.dp.toPx().toDouble() }, mapSize.width.toDouble(), mapSize.height.toDouble(),
            effectivePhotoPerson)
    }
    LaunchedEffect(photoQuery, photoProfile, photoRevision, photoAccessRevision, accessRevision) {
        val q = photoQuery
        if (q == null) {
            mapPhotos = emptyList(); photosLoading = false; photosError = null; loadedPerson = null
            return@LaunchedEffect
        }
        val fresh = loadedPerson != q.personId
        if (fresh) { photosLoading = true; photosError = null; mapPhotos = emptyList() }
        val requestAccess = photoAccessRevision
        delay(120)
        val refreshed = retryMapRequest { api.gphotosMapCells(q, photoProfile) }
        currentCoroutineContext().ensureActive()
        if (requestAccess != photoAccessRevision) return@LaunchedEffect
        if (refreshed != null) {
            mapPhotos = refreshed
            loadedPerson = q.personId
            photosError = null
        } else {
            photosError = "Couldn't load photos"
        }
        photosLoading = false
    }
    LaunchedEffect(photosError) { if (photosError != null) { kotlinx.coroutines.delay(4000); photosError = null } }
    fun dismissActivity() {
        activityIds = arrayListOf()
        activityId = ""
    }
    fun selectDetail(next: MapCardSelection?) {
        openingPhotos?.cancel()
        val address = (next as? MapCardSelection.Place)?.takeIf { it.requireAddressSource }
        if (address != null && address.id != addressPlace) readFocusRevision = -1
        addressPlace = address?.id.orEmpty()
        selection = next.takeUnless { address != null }
        dismissActivity()
    }
    fun dismissDetail() = selectDetail(null)
    fun selectPlace(place: PersonMapPlace) = selectDetail(MapCardSelection.Place(place.id, place.addressSources.isNotEmpty()))
    fun clearMapPhotoAccess() {
        photoAccessRevision++
        mapPhotos = emptyList()
        loadedPerson = null
        photosError = null
        focusData = focusData?.copy(photos = emptyList())
        val selected = selection as? MapCardSelection.Photos
        if (selected != null) {
            val viewer = viewerPhotos(selected.photos.orEmpty())
            if (viewer.isNotEmpty() && MediaViewerState.list == viewer) MediaViewerState.close()
            dismissDetail()
        }
    }
    fun openPhotos(cells: List<GPhotosMapCell>) {
        if (profiles?.loaded == false) return
        val keys = cells.mapTo(mutableSetOf()) { it.key }
        val cached = cells.mapNotNull { cell ->
            cell.key.removePrefix("preview/").toIntOrNull()?.let { focused?.photos?.getOrNull(it) }
        }
        if (cached.isNotEmpty()) {
            selectDetail(MapCardSelection.Photos(keys, cached))
            return
        }
        val person = effectivePhotoPerson
        val pending = MapCardSelection.Photos(keys)
        val requestAccess = photoAccessRevision
        selectDetail(pending)
        openingPhotos = scope.launch {
            try {
                val found = api.gphotosCellPhotos(person, cells, photoProfile)
                currentCoroutineContext().ensureActive()
                if (selection === pending && requestAccess == photoAccessRevision) selection = pending.copy(photos = found)
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (selection === pending) {
                    selection = null
                    photosError = "Couldn't load photos"
                }
            }
        }
    }
    val fallbackCamera = initialCamera(data, null).capped()
    val contactCamera = focused?.markerPlaces?.firstOrNull()?.let { GeoCamera(it.lat, it.lon, if (it.approximate) 11 else 15) }
        ?: focused?.photos?.firstOrNull()?.let { GeoCamera(it.lat, it.lon, 11) }
    val visibleCamera = camera ?: contactCamera ?: fallbackCamera
    val reducedMotion = rememberReducedMotion()
    var moving by remember { mutableStateOf<kotlinx.coroutines.Job?>(null) }
    // Where a running glide is heading, so a zoom tap during it steps on from there.
    var heading by remember { mutableStateOf<GeoCamera?>(null) }
    // Glides the map to [target] over about a third of a second, or jumps with reduced motion.
    fun moveTo(target: GeoCamera, fromProtectedLocation: Boolean? = null) {
        val to = target.capped()
        if (fromProtectedLocation == false && protectedViewport) {
            // Do not capture the intermediate frames of a glide away from a private centre.
            moving?.cancel()
            heading = null
            protectedViewport = false
            locationCamera = null
            setCamera(to)
            return
        }
        if (fromProtectedLocation == true) protectedViewport = true
        val from = (camera ?: visibleCamera).also { if (camera == null) setCamera(it) }
        moving?.cancel()
        if (reducedMotion) { heading = null; setCamera(to); return }
        heading = to
        moving = scope.launch {
            val ms = (250 + 60 * kotlin.math.abs(to.zoom - from.zoom)).coerceAtMost(700.0)
            var start = -1L
            try {
                while (true) {
                    val now = androidx.compose.runtime.withFrameNanos { it }
                    if (start < 0) start = now
                    val t = ((now - start) / 1e6 / ms).coerceAtMost(1.0)
                    setCamera(cameraBetween(from, to, t))
                    if (t >= 1.0) break
                }
            } finally {
                if (heading === to) heading = null
            }
        }
    }
    fun takeCameraControl() {
        pendingFit = null
        if (searchOpen) fitQuery = searchQuery
    }
    fun zoomBy(dir: Int) {
        takeCameraControl()
        val c = camera ?: visibleCamera
        moveTo(zoomTarget(c, heading, dir))
    }
    LaunchedEffect(active) {
        if (!active && viewportStarted) {
            moving?.cancel()
            heading = null
            takeCameraControl()
            if (camera == null) setCamera(visibleCamera)
        }
    }
    fun closeSearch() {
        searchOpen = false
        searchHeight = 0
        fitQuery = ""
    }
    fun clearPerson() {
        dismissDetail()
        selectedPerson = 0
        focusData = null
        pendingFit = null
        personCard = null
        cardHeight = 0
    }
    fun selectPerson(id: Long, initial: MapPersonCard? = null, ownObservation: Boolean = false) {
        if (pickFor != 0L || id == 0L || (mineOnly && !ownObservation)) return
        takeCameraControl()
        moving?.cancel()
        heading = null
        if (camera == null) setCamera(visibleCamera)
        dismissDetail()
        selectedPerson = id
        personCard = initial
        if (searchOpen) closeSearch()
    }
    val close = {
        when {
            searchOpen -> closeSearch()
            visibleSelection != null || activityIds.isNotEmpty() -> dismissDetail()
            selectedPerson != 0L -> clearPerson()
            else -> onBack()
        }
    }
    val density = LocalDensity.current
    val tilePx = with(density) { 256.dp.toPx().toDouble() }
    val fitPadding = with(density) { 30.dp.toPx().toDouble() }
    LaunchedEffect(api, mapProfile, selectedPerson, addressPlace, focusRevision, graphAvailable, viewportStarted, readCombinedFocus) {
        if (selectedPerson == 0L || !graphAvailable || !readCombinedFocus) {
            focusLoading = false
            return@LaunchedEffect
        }
        if (!viewportStarted || (focusRevision == 0 && focused != null && addressPlace.isEmpty())) return@LaunchedEffect
        val id = selectedPerson
        val requestAccess = accessRevision
        val requestPhotoAccess = photoAccessRevision
        focusLoading = focused == null
        try {
            val value = retryMapRequest { api.personMapFocus(id, mapProfile) }
            currentCoroutineContext().ensureActive()
            if (selectedPerson == id && requestAccess == (IncognitoState.revision to profileAccessRevision) &&
                requestPhotoAccess == photoAccessRevision && value != null) {
                val selected = if (id == focusPerson && focusPlace.isNotEmpty()) value.onlyPlace(focusPlace) else value
                focusData = selected
                readFocusRevision = focusRevision
                val current = addressPlace.takeIf { it.isNotEmpty() }?.let { MapCardSelection.Place(it, requireAddressSource = true) }
                    ?: selection as? MapCardSelection.Place
                if (current != null && selected.markerPlaces.none {
                        it.id == current.id && (!current.requireAddressSource || it.addressSources.isNotEmpty())
                    }) dismissDetail()
            }
        } finally {
            focusLoading = false
            focusSettled = true
        }
    }
    LaunchedEffect(api, mapProfile, searchOpen, searchQuery, pickFor, mineOnly, matchAvatarRevision) {
        if (!searchOpen || searchQuery.isBlank()) {
            searchMatches = emptyList()
            searchPlace = null
            loadedQuery = ""
            if (searchQuery.isBlank()) fitQuery = ""
            return@LaunchedEffect
        }
        delay(280)
        coroutineScope {
            val people = async {
                if (pickFor != 0L || mineOnly) emptyList() else try {
                    api.mapPersonMatches(searchQuery, mapProfile)
                } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
            }
            val place = async {
                try { api.graphMapSearch(searchQuery) } catch (e: Exception) { e.rethrowCancellation(); null }
            }
            searchMatches = people.await()
            searchPlace = place.await()
            loadedQuery = searchQuery
        }
    }
    val sharedPresence = LocalPersonPresence.current?.takeIf { it.profile == photoProfile }
    val finderTarget = finderConversation.takeIf { it > 0 }
    val finderPerson = focusPerson.takeIf { fromProfileMap && it > 0 && selectedPerson == it }
    val canShowFinder = pickFor == 0L && settingsReady && graphAvailable && !IncognitoState.on &&
        (finderTarget != null || finderPerson != null || accounts.any { it.network.isFinderNetwork() })
    var finderRetry by remember(mapProfile, finderTarget) { mutableStateOf(0) }
    val finder = when {
        !canShowFinder || !active -> FinderDevicesState()
        sharedPresence != null -> sharedPresence.finder.copy(devices = sharedPresence.finder.devices.filter {
            (finderPerson == null || it.personId == finderPerson) && (finderTarget == null || it.conversationId == finderTarget)
        })
        else -> rememberFinderDevices(api, mapProfile, enabled = true, personId = finderPerson,
            retry = finderRetry, conversationId = finderTarget, withMapContact = true)
    }
    val reportTime = sharedPresence?.finderTime ?: finderMapTime(finder.devices, active)
    val finderPoints = remember(finder, mineOnly) { finder.visibleOnMap(mineOnly) }
    val observations = remember(finderPoints) { finderPoints.associateBy { it.conversationId } }
    val finderLocations = remember(finderPoints, reportTime) { finderMapLocations(finderPoints, reportTime) }
    val contactMarkers = finderLocations.markers
    val selectedFinderCluster = (selection as? MapCardSelection.Observation)?.let {
        finderLocations.selectionFor(selectedPerson, it, reportTime)
    }
    LaunchedEffect(selectedFinderCluster, selection) {
        if (selection is MapCardSelection.Observation && selectedFinderCluster == null) clearPerson()
    }
    LaunchedEffect(matches, mapSize, searchHeight, data?.people, contactMarkers) {
        if (matches.isEmpty() || searchQuery == fitQuery || searchHeight <= 0) return@LaunchedEffect
        val protectedPoints = contactMarkers.values.filter { it.id in matchedIds }.map { MapPoint(it.lat, it.lon) }
        val points = matches.mapNotNull { hit ->
            hit.searchMarker(data?.people?.get(hit.personId.toString()))?.let { MapPoint(it.lat, it.lon) }
        } + protectedPoints
        val target = fitPersonMap(points, mapSize.width.toDouble(), mapSize.height.toDouble(), tilePx, fitPadding,
            topInset = searchHeight.toDouble(), singleZoom = 10.0)
        if (target != null) {
            fitQuery = searchQuery
            moveTo(target, fromProtectedLocation = protectedPoints.isNotEmpty())
        }
    }
    val exactFitAllowed = data?.geocode?.enabled == true
    val fitFallback = personCard?.takeIf { it.live }?.target
        ?: data?.people?.get(selectedPerson.toString())?.takeIf { readCombinedFocus }?.let { homeMarkerCard(it, exactFitAllowed).target }
        ?: personCard?.target?.takeIf { it.approximate || exactFitAllowed }
    val shareState = remember { ShareState() }
    var pictureCamera by remember(shareState.framing, protectedViewport) { mutableStateOf<GeoCamera?>(null) }
    val showMarkerStatus = active && graphAvailable && !mineOnly && !IncognitoState.on && pickFor == 0L
    val liveRead = when {
        !showMarkerStatus -> LiveMapRead()
        sharedPresence != null -> sharedPresence.live
        else -> rememberLivePositions(api, enabled = viewportStarted)
    }
    val live = liveRead.positions
    val liveMarkers = remember(live) { liveContactMarkers(live) }
    val liveByPerson = remember(live) { live.associateBy { it.personId } }
    val presence = sharedPresence?.people.orEmpty().takeIf { showMarkerStatus }.orEmpty()
    val stories = LocalContactStoryRings.current?.people.orEmpty().takeIf { showMarkerStatus }.orEmpty()
    LaunchedEffect(api, query, viewportStarted) {
        if (!viewportStarted || query == null) return@LaunchedEffect
        if (camera == null) {
            val place = try { api.graphMapSearch(query) } catch (e: Exception) { e.rethrowCancellation(); null }
            if (camera == null && place != null) setCamera(initialCamera(null, place.copy(zoom = maxOf(place.zoom, 9))).capped())
        }
        queryResolved = true
    }
    LaunchedEffect(data?.myCity, settingsReady, opening, queryResolved, pendingFit) {
        if ((settingsReady || !opening) && queryResolved && pendingFit == null && camera == null) setCamera(fallbackCamera)
    }
    LaunchedEffect(api) {
        // Let the viewport and its tile effects start before requesting layers.
        withFrameNanos { }
        viewportStarted = true
    }
    LaunchedEffect(api, viewportStarted, worldRevision) {
        if (!viewportStarted) return@LaunchedEffect
        settingsFailed = false
        val settings = retryMapRequest { api.worldMapSettings() }
        if (settings == null) {
            settingsFailed = true
            return@LaunchedEffect
        }
        data = settings.copy(people = if (settings.state == "on") data?.people.orEmpty() else emptyMap())
        settingsReady = true
        if (settings.state != "on") {
            clearPerson()
        } else if (settings.geocode.enabled) {
            if (worldRevision == 0) ExactAddressesHook.kick?.invoke()
        }
    }
    // The eligibility scan is needed only for the one-time offer. Let initial markers load first.
    LaunchedEffect(api, opening, settingsReady, worldRevision, askedExact) {
        val current = data
        if (opening || !settingsReady || askedExact || current?.state != "on" ||
            current.geocode.enabled || current.geocode.asked) return@LaunchedEffect
        retryMapRequest { api.client.request<GeocodeStatus>("graph.geocode.status") }?.let { status ->
            data = data?.copy(geocode = status)
        }
    }
    LaunchedEffect(api, mapProfile, viewportStarted, worldRevision) {
        if (!viewportStarted) return@LaunchedEffect
        refreshing = true
        peopleError = false
        try {
            // Settings and any profile preview can place the first viewport independently.
            withFrameNanos { }
            val size = mapSize
            val viewport = if (size.width > 0 && size.height > 0) {
                photoCellQuery(camera ?: visibleCamera, tilePx, size.width.toDouble(), size.height.toDouble(), 0)
            } else null
            val before = data?.people.orEmpty()
            val requestAccess = profileAccessRevision
            val loaded = readWorldMarkers(viewport, previous = before, fetch = { revision, offset, limit, bounds ->
                retryMapRequest {
                    api.worldMarkerPage(revision, offset, limit, bounds, guessesChoice ?: (data?.guessesOn != false),
                        mapProfile, includeContactAddresses = pickFor == 0L)
                }
            }) { state, markers, _ ->
                if (requestAccess != profileAccessRevision) return@readWorldMarkers
                val current = data ?: GraphMapData(state = state)
                if (state != "on") {
                    data = current.copy(state = state, people = emptyMap())
                    clearPerson()
                } else {
                    data = current.copy(state = state, people = markers)
                }
            }
            peopleError = !loaded
        } finally {
            opening = false
            refreshing = false
        }
    }
    // Keep the cached view while refreshing independently of the covering screen.
    LaunchedEffect(api, mapProfile, photoProfile) {
        api.client.events.collect { event ->
            val ids = event.changedAvatarPeople()
            if (event.type() in setOf(TrackingChangedEvent, "archive.current.changed", "account.changed", "profiles.changed", "core.ready")) {
                activityRevision++
            }
            when (event.type()) {
                "profiles.changed" -> {
                    // The profile ID can stay the same as its sources or memberships change.
                    // Clear what was visible before re-reading, even if the next read fails.
                    profileAccessRevision++
                    sharedPresence?.foregroundSelf?.clear()
                    clearMapPhotoAccess()
                    activities = emptyList()
                    if (protectedViewport || focusData != null || selectedPerson > 0) {
                        moving?.cancel()
                        heading = null
                        shareState.stop()
                        protectedViewport = false
                        locationCamera = null
                        savedCamera = initialCamera(null, null)
                    }
                    focusData = null
                    personCard = null
                    dismissDetail()
                    hoveredPerson = null
                    hoveredPlace = null
                    searchMatches = emptyList()
                    loadedQuery = ""
                    data = data?.copy(people = emptyMap(), unplaced = emptyList())
                    focusRevision++
                    matchAvatarRevision++
                    photoRevision++
                    worldRevision++
                }
                "graph.changed", "archive.current.changed" -> {
                    if (event.type() == "graph.changed") clearMapPhotoAccess()
                    focusRevision++
                    matchAvatarRevision++
                    photoRevision++
                    worldRevision++
                }
                "discovery.changed" -> {
                    worldRevision++
                    matchAvatarRevision++
                }
                "gphotos.changed" -> {
                    if (selection is MapCardSelection.Photos) dismissDetail()
                    photoRevision++
                    focusRevision++
                }
                else -> if (ids.isNotEmpty()) {
                    if (selectedPerson in ids) focusRevision++
                    if (searchMatches.any { it.personId in ids }) matchAvatarRevision++
                    val current = data
                    if (current != null && (current.people.values.any { it.id in ids } || current.unplaced.any { it.id in ids })) {
                        worldRevision++
                    }
                }
            }
        }
    }
    PlatformBackHandler(enabled = active && MediaViewerState.start == null &&
        (searchOpen || visibleSelection != null || activityIds.isNotEmpty() || selectedPerson != 0L)) {
        close()
    }
    var focusedFinder by remember(mapProfile, finderTarget) { mutableStateOf(false) }
    LaunchedEffect(finderPoints, finderTarget, active) {
        if (finderTarget != null && !focusedFinder && active) {
            observations[finderTarget]?.savedMapPoint()?.let { point ->
                focusedFinder = true
                takeCameraControl()
                moving?.cancel()
                heading = null
                protectedViewport = true
                locationCamera = GeoCamera(point.lat, point.lon, 13).capped()
            }
        }
    }
    val finderNotice = when {
        finderTarget != null && IncognitoState.on -> "Leave Incognito to show device locations"
        finderTarget != null && !settingsReady && settingsFailed -> "Couldn’t load map settings"
        finderTarget != null && !settingsReady -> "Waiting for map settings…"
        finderTarget != null && canShowFinder -> finder.focusNotice(mineOnly)
        finder.failed -> "Couldn’t load device locations"
        else -> null
    }
    val foreground by AppForeground.visible.collectAsState()
    val canRecenter = active && foreground && graphAvailable
    val allowSelfLocation = canRecenter && settingsReady && profiles?.loaded != false &&
        pickFor == 0L && !IncognitoState.on && !shareState.framing
    val currentLocationAccess by rememberUpdatedState(Triple(mapProfile, accessRevision, canRecenter))
    val canShowSelf by rememberUpdatedState(allowSelfLocation)
    var requestedLocation by remember(mapProfile) { mutableStateOf<Pair<String, Pair<Int, Int>>?>(null) }
    val self = sharedPresence?.foregroundSelf ?: remember(api, mapProfile, accessRevision, allowSelfLocation) {
        ForegroundSelfPresence()
    }
    if (sharedPresence == null) KeepForegroundSelfLocationFresh(self)
    val selfLocation = self.location.takeIf { allowSelfLocation }
    val selfMarker = selfLocation?.marker
    val labelTime = MinuteClock.now
    val observationLabels = remember(finderLocations, live, selfLocation, labelTime) {
        mapObservationLabels(emptyList(), live, selfLocation, labelTime) + finderLocations.observationLabels(labelTime)
    }
    val selfLocationChecked = ObserveRecentSelfLocation(api, self, photoProfile, allowSelfLocation, readRecentFix = readRecentFix)
    val profileObservationPoints = remember(selectedPerson, finderPoints, live, selfMarker) {
        mapPersonObservationPoints(selectedPerson, finderPoints, live, selfMarker)
    }
    val combinedSettled = (!checkProfilePlaces || profilePlacesGranted != null) &&
        (!readCombinedFocus || focused != null || focusSettled)
    val initialLocationsSettled = finderPerson == null ||
        ((settingsReady || settingsFailed) && !opening && combinedSettled && !finder.loading && !liveRead.loading && selfLocationChecked)
    LaunchedEffect(focused, fitFallback, mapSize, cardHeight, mapSideInsets, pendingFit, searchOpen, profileObservationPoints, initialLocationsSettled) {
        if (pendingFit != selectedPerson || !initialLocationsSettled || searchOpen) return@LaunchedEffect
        val points = focused?.points.orEmpty().ifEmpty { listOfNotNull(fitFallback?.mapPoint()) } + profileObservationPoints
        if (points.isEmpty()) {
            if (combinedSettled && !opening) pendingFit = null
            return@LaunchedEffect
        }
        if (cardHeight <= 0) return@LaunchedEffect
        val (left, right) = mapSideInsets ?: return@LaunchedEffect
        val exact = focused?.places?.any { !it.approximate } == true || profileObservationPoints.isNotEmpty() ||
            fitFallback?.approximate == false
        val target = fitPersonMap(points, mapSize.width.toDouble(), mapSize.height.toDouble(), tilePx, fitPadding,
            bottomInset = cardHeight.toDouble(), singleZoom = if (exact) 15.0 else 11.0,
            photoBounds = focused?.photoBounds, leftInset = left.toDouble(), rightInset = right.toDouble()) ?: return@LaunchedEffect
        pendingFit = null
        moveTo(target, fromProtectedLocation = profileObservationPoints.isNotEmpty() || personCard?.live == true && focused?.points.isNullOrEmpty())
    }
    val locate = rememberLocationRequest(
        onLocation = { lat, lng ->
            scope.launch {
                val requested = requestedLocation
                locating = false
                if (requested == null || currentLocationAccess != Triple(requested.first, requested.second, true) ||
                    !AppForeground.visible.value || shareState.framing ||
                    lat !in -90.0..90.0 || lng !in -180.0..180.0) return@launch
                val zoom = heading?.zoom ?: visibleCamera.zoom
                locationCamera = visibleCamera
                moveTo(currentLocationCamera(lat, lng, zoom), fromProtectedLocation = true)
                self.update(api, photoProfile, RecentMapFix(MapPoint(lat, lng), nowMillis())) {
                    canShowSelf && AppForeground.visible.value && !IncognitoState.on &&
                        requestedLocation === requested && requested.second == (IncognitoState.revision to profileAccessRevision)
                }
            }
        },
        onError = { message ->
            scope.launch {
                locating = false
                if (isActive) snackbar.showSnackbar(message)
            }
        },
        permissionError = "Location permission is needed to center the map on you.",
    )
    val shareLayer = androidx.compose.ui.graphics.rememberGraphicsLayer()
    val aiLayer = androidx.compose.ui.graphics.rememberGraphicsLayer()
    val separateCapture = separateMapCapture(contactMarkers.values,
        selfMarker != null || liveMarkers.isNotEmpty() || presence.isNotEmpty() || stories.isNotEmpty())
    val muxAIMapCapture = rememberMuxAIMapCapture(if (separateCapture) aiLayer else shareLayer,
        active && graphAvailable && !shareState.framing && pickFor == 0L && !protectedViewport)
    Scaffold(snackbarHost = { SnackbarHost(snackbar) }, topBar = {
        TopAppBar(title = { Text("Map") },
            navigationIcon = { IconButton(onClick = close) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            val loaded = data
            val privatePicture = shareState.framing && protectedViewport
            val cam = if (privatePicture) pictureCamera ?: mapPictureCamera(visibleCamera, true) else visibleCamera
            when {
                loaded != null && loaded.state != "on" -> {
                    Text(if (finderTarget == null) "Graph is off."
                        else "Turn on Graph in Settings to see this device’s saved location.",
                        modifier = Modifier.padding(16.dp))
                }
                else -> {
                    val showExact = loaded?.geocode?.enabled == true
                    val exactShown = showExact && cam.zoom >= ExactAddressZoom
                    val d = remember(loaded, guessesOn, matches, mineOnly, exactShown, contactMarkers, liveMarkers, selfMarker) {
                        val mapData = loaded ?: GraphMapData()
                        val visible = if (guessesOn) mapData else withoutGuesses(mapData)
                        val selfMarkers = if (selfMarker == null) emptyMap() else mapOf(selfMarker.stableKey to selfMarker)
                        if (mineOnly) return@remember visible.copy(people = distinctWorldMapPeople(contactMarkers + selfMarkers, exactShown))
                        val people = visible.people.toMutableMap()
                        for (hit in matches) {
                            val id = hit.personId.toString()
                            hit.searchMarker(mapData.people[id])?.let { people[id] = it }
                        }
                        visible.copy(people = distinctWorldMapPeople(people + contactMarkers + liveMarkers + selfMarkers, exactShown))
                    }
                    val otherPlaces = remember(focused, d.people, exactShown) { unrepresentedMapPlaces(focused, d.people.values, exactShown) }
                    val viewport = mapAIViewport(cam, selfMarker != null, protectedViewport)
                    ShareFrame(shareState, shareLayer, Modifier.fillMaxSize().muxAIMapFrame(muxAIMapCapture.takeUnless { separateCapture }, viewport)) {
                        // Sharing strips focus, photos, exact addresses and live positions.
                        val shared = remember(loaded, guessesOn, mineOnly) {
                            val world = loaded ?: GraphMapData()
                            val guesses = if (guessesOn) world else withoutGuesses(world)
                            guesses.copy(people = if (mineOnly) emptyMap() else guesses.people.filterValues { it.placeId.isEmpty() })
                        }
                        val prominence = matchedIds.takeIf { matches.isNotEmpty() && !shareState.framing }
                        WorldPeopleMap(api, if (shareState.framing) shared else d, cam,
                            onCamera = {
                                if (privatePicture) pictureCamera = it.capped()
                                else { takeCameraControl(); moving?.cancel(); heading = null; setCamera(it.capped()) }
                            },
                            modifier = Modifier.fillMaxSize().onSizeChanged { mapSize = it },
                            onGlide = { if (privatePicture) pictureCamera = it.capped() else { takeCameraControl(); moveTo(it) } },
                            onPerson = { p ->
                                val observation = observations[p.observationId]
                                val share = if (p.liveShare) liveByPerson[p.id] else null
                                selectPerson(p.id, if (share != null) livePersonCard(share, nowMillis())
                                    else if (p.stableKey in loaded?.people.orEmpty()) homeMarkerCard(p, exactShown)
                                    else MapPersonCard(p.id, p.name, observation?.mapContact?.avatar ?: p.avatar, "", MapsTarget()),
                                    ownObservation = p.selfFix || observation?.inMyProfile == true)
                                if (observation != null && pickFor == 0L) {
                                    selectDetail(MapCardSelection.Observation(observation.conversationId, colocated = p.observationCount > 1))
                                } else if (p.placeId.isNotEmpty()) {
                                    selectDetail(MapCardSelection.Place(p.placeId, requireAddressSource = true))
                                }
                            },
                            photos = if (!startPhotos || shareState.framing) emptyList()
                                else if (loadedPerson == effectivePhotoPerson) mapPhotos else previewPhotos,
                            cachedTilesOnly = cachedTilesOnly || camera == null && contactCamera != null,
                            showProgress = !shareState.framing,
                            layersLoading = (!mineOnly && (opening || refreshing || focusLoading)) || photosLoading,
                            exactHomes = !shareState.framing, onPhotos = ::openPhotos, matchingPeople = prominence,
                            selectedPerson = if (shareState.framing) 0L else selectedPerson,
                            quietPhotos = matches.isNotEmpty() && selectedPerson == 0L,
                            onBlank = {
                                hoveredPerson = null
                                hoveredPlace = null
                                dismissDetail()
                            },
                            onHoverPerson = if (pickFor != 0L || shareState.framing) null else { person, exact ->
                                hoveredPerson = person
                                hoveredExact = exact
                                hoveredPlace = null
                            },
                            onHoverPlace = if (pickFor != 0L || shareState.framing) null else { place -> hoveredPlace = place.id },
                            focusedPhotos = !shareState.framing && selectedPerson > 0,
                            selectedPhotoKeys = photoSelection?.keys.orEmpty(),
                            placePins = if (shareState.framing) emptyList() else otherPlaces,
                            onPlace = if (shareState.framing || mineOnly) null else ::selectPlace,
                            allowExactAddresses = showExact,
                            peopleReadPending = opening && !mineOnly,
                            onContactPass = if (contactFramePassed || shareState.framing) null else initialPhotos::reportContactPass,
                            activities = if (shareState.framing || !activityAllowed) emptyList() else activities,
                            presence = if (shareState.framing) emptyMap() else presence,
                            stories = if (shareState.framing) emptyMap() else stories,
                            observationLabels = if (shareState.framing) emptyMap() else observationLabels,
                            captureLayer = aiLayer.takeIf { separateCapture && muxAIMapCapture != null },
                            onCaptureFrame = { muxAIMapCapture?.drawn = viewport },
                            onActivity = { ids ->
                                clearPerson()
                                closeSearch()
                                activityIds = ArrayList(ids)
                                activityId = ids.singleOrNull().orEmpty()
                            })
                    }
                    if (!shareState.framing && !mineOnly && otherPlaces.isNotEmpty()) {
                        PersonMapPins(otherPlaces, cam, placeSelection?.id,
                            onSelect = ::selectPlace,
                            canvasHandlesTap = true,
                            modifier = Modifier.matchParentSize(),
                            onVisiblePinDrawn = if (contactFramePassed) null else {
                                { initialPhotos.reportContactPass(visibleContact = true, peoplePending = false) }
                            })
                    }
                    val loading = opening || refreshing || focusLoading
                    if (!mineOnly && peopleError && !loading) Text("Couldn't load all people", color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.align(Alignment.TopCenter).padding(12.dp)
                            .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(8.dp)).padding(8.dp))
                    // No place on the phone's photos yet: ask for where they were taken.
                    val gpStatus by GPhotosState.status.collectAsState()
                    val locAccess by GPhotosHook.locationAccess.collectAsState()
                    if (startPhotos && !shareState.framing && GPhotosHook.requestLocation != null &&
                        needsPhotoLocation(gpStatus?.device ?: GPhotosDeviceStats(), locAccess)) {
                        Row(Modifier.align(Alignment.TopCenter).padding(top = 56.dp, start = 12.dp, end = 12.dp)
                            .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.92f), RoundedCornerShape(8.dp)).padding(horizontal = 8.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Text(PhotoLocationPrompt, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f, fill = false))
                            TextButton(onClick = { GPhotosHook.requestLocation?.invoke() }) { Text("Allow") }
                        }
                    }
                    if (photosLayer && selectedPerson == 0L && photoFilter != 0L && !shareState.framing && !searchOpen) {
                        androidx.compose.material3.FilterChip(selected = true, onClick = { photoFilter = 0L },
                            label = { Text("Photos with ${photoPersonName.substringBefore(' ').ifBlank { "them" }} ✕") },
                            modifier = Modifier.align(Alignment.TopStart).padding(8.dp))
                    }
                    // Picking a person's place (graph.md "Where people live"): a crosshair and Use this place.
                    if (pickFor != 0L) {
                        Text("+", fontSize = 34.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.align(Alignment.Center))
                        androidx.compose.material3.Button(modifier = Modifier.align(Alignment.BottomCenter).padding(16.dp),
                            enabled = loaded?.state == "on" && camera != null, onClick = {
                            scope.launch {
                                try { api.graphSetLocation(pickFor, lat = cam.lat, lon = cam.lng); onBack() }
                                catch (e: Exception) { e.rethrowCancellation(); error = e.message ?: "No place here" }
                            }
                        }) { Text("Use this place") }
                        error?.let { msg ->
                            Text(msg, color = MaterialTheme.colorScheme.error, modifier = Modifier.align(Alignment.TopCenter).padding(12.dp)
                                .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(8.dp)).padding(8.dp))
                        }
                    }
                    val emptyNote = if (mineOnly || peopleError || shareState.framing || activities.isNotEmpty() || finderNotice != null) null
                    else mapEmptyNote(loaded, d.people.size, guessesOn,
                        busy = loading, searching = searchOpen, focused = focused != null, picking = pickFor != 0L, accounts = accounts)
                    if (emptyNote != null) Column(Modifier.align(Alignment.TopCenter).padding(12.dp)
                        .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.85f), RoundedCornerShape(8.dp)).padding(8.dp)) {
                        val bodySmall = MaterialTheme.typography.bodySmall
                        val onSurface = MaterialTheme.colorScheme.onSurface
                        when (emptyNote) {
                            is MapEmptyNote.HiddenGuesses -> {
                                Text(hiddenGuessesText(emptyNote.count), style = bodySmall, color = onSurface)
                                TextButton(onClick = {
                                    guessesChoice = true
                                    scope.launch { runCatching { api.graphSetMapGuesses(true) } }
                                }) { Text("Show guesses") }
                            }
                            is MapEmptyNote.Nobody -> {
                                Text("Nobody on the map yet: people appear here from their addresses, profiles, phone numbers and photos.",
                                    style = bodySmall, color = onSurface)
                                emptyNote.syncing?.let { Text(it, style = bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                                TextButton(onClick = { sourcesOpen = true }) { Text("Add more sources") }
                            }
                        }
                    }
                    if (searchOpen && !shareState.framing) {
                        MapSearchPanel(api, searchText, { searchText = it }, matches, peopleEnabled = pickFor == 0L && !mineOnly,
                            place = searchPlace.takeIf { loadedQuery == searchQuery }, onClose = ::closeSearch,
                            onPerson = { hit ->
                                val home = loaded?.people?.get(hit.personId.toString())
                                selectPerson(hit.personId, home?.let { homeMarkerCard(it, exactShown = false) }
                                    ?: MapPersonCard(hit.personId, hit.name, hit.avatar, "", MapsTarget()))
                            },
                            onPlace = { place ->
                                clearPerson()
                                moveTo(GeoCamera(place.lat, place.lon, place.zoom), fromProtectedLocation = false)
                                if (pickFor == 0L) selectDetail(MapCardSelection.Location(MapLocationDetail(place.name, "Approximate",
                                    MapsTarget(place.lat, place.lon, label = place.name, approximate = true))))
                                closeSearch()
                            },
                            noResults = searchQuery.isNotBlank() && loadedQuery == searchQuery && matches.isEmpty() && searchPlace == null,
                            modifier = Modifier.align(Alignment.TopCenter).onSizeChanged { searchHeight = it.height })
                    }
                    val known = loaded?.people?.get(selectedPerson.toString()).takeIf { readCombinedFocus }
                    val observationContact = if (selectedPerson > 0) d.people.values.firstOrNull {
                        it.id == selectedPerson && it.protectedPosition
                    } else null
                    val current = personCard?.takeIf { it.personId == selectedPerson }
                    val chosenLiveShare = current?.takeIf { it.live }?.let { liveByPerson[it.personId] }
                    val primaryFinder = finderLocations.strongestFor(selectedPerson)?.takeIf { it.hasLiveLocation(reportTime) }
                    val fallback = chosenLiveShare?.let { livePersonCard(it, nowMillis()) }
                        ?: primaryFinder?.finderPersonCard(accounts, reportTime)
                        ?: known?.let { homeMarkerCard(it, exactShown) }
                        ?: current?.takeUnless { it.live }?.copy(target = MapsTarget())
                        ?: observationContact?.let { MapPersonCard(it.id, it.name, it.avatar, "", MapsTarget()) }
                    val profile = focused?.takeIf { it.name.isNotBlank() }?.let {
                        MapPersonCard(it.personId, it.name, it.avatar, "", MapsTarget())
                    } ?: fallback
                    val activityCardVisible = !shareState.framing && !searchOpen && selectedActivities.isNotEmpty()
                    val cardVisible = !shareState.framing && !searchOpen && (profile != null || visibleSelection != null)
                    val detailFocus = focused.takeUnless { placeSelection?.requireAddressSource == true && readFocusRevision != focusRevision }
                    if (!shareState.framing) {
                        val personAllowed = known?.archived != true && focused?.archived != true
                        val selectedPlace = detailFocus?.markerPlaces?.firstOrNull {
                            personAllowed && it.id == (placeSelection?.id ?: hoveredPlace) &&
                                (placeSelection?.requireAddressSource != true || it.addressSources.isNotEmpty())
                        }
                        val hovered = hoveredPerson?.takeIf { d.people[it.stableKey] == it && !it.archived }
                        val visiblePerson = profile?.takeIf { personAllowed }
                            ?: hovered
                                ?.let { marker ->
                                    observations[marker.observationId]?.finderPersonCard(accounts, reportTime)
                                        ?: homeMarkerCard(marker, exactShown && hoveredExact)
                                }
                        val selectedLocation = (selection as? MapCardSelection.Location)?.detail
                            ?: selectedFinderCluster?.primary?.observationDetail(accounts)
                            ?: selectedPlace?.detail()
                            ?: photoSelection?.photos?.singleOrNull()?.mapLocationDetail()
                        val location = selectedLocation?.target ?: fallback?.target?.takeIf { personAllowed && it.mapPoint() != null }
                            ?: visiblePerson?.target?.takeIf { it.mapPoint() != null }
                        val protectedSelection = protectedViewport || selection is MapCardSelection.Observation || selectedLocation == null &&
                            (fallback?.live == true || profile?.takeIf { personAllowed } == null && hovered?.protectedPosition == true)
                        val assistantPage = if (pickFor != 0L || searchOpen || activityCardVisible) null else muxAIMapPage(
                            visiblePerson?.personId, visiblePerson?.name.orEmpty(), selectedPlace?.id, location,
                            selectedLocation?.title.orEmpty(), protectedLocation = protectedSelection,
                        )
                        ReportMuxPageSelection(assistantPage)
                        MapBottomChrome(Modifier.fillMaxSize(), pickingLocation = pickFor != 0L,
                            onSideInsets = { left, right -> mapSideInsets = left to right },
                            card = {
                                if (activityCardVisible) {
                                    MapActivityCard(selectedActivities, selectedActivity, sourceBusy, sourceUnavailable,
                                        onSelect = { activityId = it }, onClose = ::dismissActivity,
                                        onOpenSource = { item ->
                                            val request = activityContext
                                                val requestAccess = profileAccessRevision
                                            sourceBusy = true
                                            sourceUnavailable = false
                                            scope.launch {
                                                try {
                                                    val source = api.mapActivitySource(request.first, item.id)
                                                    if (activityContext == request && requestAccess == profileAccessRevision &&
                                                        activityId == item.id && isActive && !IncognitoState.on) {
                                                        if (source == null) sourceUnavailable = true else onOpenActivitySource(source)
                                                    }
                                                } catch (e: Exception) {
                                                    e.rethrowCancellation()
                                                    if (activityContext == request && activityId == item.id) sourceUnavailable = true
                                                } finally {
                                                    if (activityContext == request && activityId == item.id) sourceBusy = false
                                                }
                                            }
                                        }, modifier = Modifier.widthIn(max = 520.dp).fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp))
                                } else if (cardVisible) {
                                    PersonMapCard(api, profile, detailFocus, fallback, visibleSelection, evidenceRevision = focusRevision,
                                        bodyHeight = with(density) { (mapSize.height * .27f).toDp().coerceIn(72.dp, 168.dp) },
                                        onProfile = profile?.takeIf { it.personId > 0 && focused?.archived != true && known?.archived != true }
                                            ?.let { person -> { onOpenProfile(person.personId) } },
                                        onPhotos = { if (profile != null) onOpenPhotos(profile.personId, profile.name) },
                                        onSelectPlace = { selectDetail(MapCardSelection.Place(it.id, it.addressSources.isNotEmpty())) },
                                        observations = finderPoints.filter { it.personId == selectedPerson },
                                        reportTime = reportTime,
                                        selectedFinderCluster = selectedFinderCluster,
                                        onSelectObservation = { selectDetail(MapCardSelection.Observation(it.conversationId)) },
                                        onOpenObservation = { onOpenDevice(it.conversationId, it.name) },
                                        onFit = if (focused?.points?.isNotEmpty() == true || fitFallback?.mapPoint() != null ||
                                            profileObservationPoints.isNotEmpty()) {
                                            { pendingFit = selectedPerson }
                                        } else null,
                                        onClose = if (selectedPerson != 0L) ::clearPerson else ::dismissDetail,
                                        onExternal = { mapsNote = maps.show(it) },
                                        modifier = Modifier.widthIn(max = 520.dp).fillMaxWidth()
                                            .padding(horizontal = 12.dp, vertical = 8.dp).onSizeChanged { cardHeight = it.height })
                                }
                            },
                            right = {
                                MapControls(cam.zoom, Modifier.verticalScroll(rememberScrollState()),
                                    onSearch = { searchOpen = true; error = null },
                                    locating = locating,
                                    onMyLocation = {
                                        if (!locating && canRecenter) {
                                            takeCameraControl()
                                            requestedLocation = mapProfile to accessRevision
                                            locating = true
                                            locate()
                                        }
                                    },
                                    onZoom = { dir -> zoomBy(dir) },
                                    onShare = { closeSearch(); shareState.start() })
                            },
                            left = {
                                if (loaded != null || focused != null) {
                                    val showActivityFilters = activityAllowed && !searchOpen
                                    val activityLoading = showActivityFilters && settledPage != requestedPage
                                    MapFiltersMenu(photosLoading || activityLoading, active && !shareState.framing) { closeFilters ->
                                        MapFilterMenuItem("Photos", photosLayer) {
                                            closeFilters()
                                            val on = !photosLayer
                                            if (selectedPerson > 0) focusedPhotoChoice = on else {
                                                photosChoice = on
                                                scope.launch { runCatching { api.graphSetMapPhotos(on) } }
                                            }
                                            if (on) { photosLoading = true; photosError = null }
                                        }
                                        if (!mineOnly) MapFilterMenuItem("Guesses", guessesOn) {
                                            closeFilters()
                                            val on = !guessesOn
                                            guessesChoice = on
                                            scope.launch { runCatching { api.graphSetMapGuesses(on) } }
                                        }
                                        if (pickFor == 0L && !searchOpen) MapFilterMenuItem("Mine only", mineOnly) {
                                            closeFilters()
                                            clearPerson()
                                            dismissActivity()
                                            mineOnly = !mineOnly
                                        }
                                        if (showActivityFilters) {
                                            MapFilterMenuItem("Upcoming and recent", !pastActivities) {
                                                closeFilters()
                                                if (pastActivities) { dismissActivity(); pastActivities = false }
                                            }
                                            MapFilterMenuItem("Past", pastActivities) {
                                                closeFilters()
                                                if (!pastActivities) { dismissActivity(); pastActivities = true }
                                            }
                                            if (!pastActivities && !activityFailed && activityCursor != null && !activityLoading) {
                                                DropdownMenuItem(text = { Text("Load more activities") }, onClick = {
                                                    closeFilters()
                                                    requestedPage++
                                                })
                                            }
                                        }
                                    }
                                }
                            },
                            notice = {
                                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                    if (activityAllowed && !searchOpen && activityFailed) {
                                        TextButton(onClick = { requestedPage++ },
                                            modifier = Modifier.background(MaterialTheme.colorScheme.surface, RoundedCornerShape(12.dp))) {
                                            Text("Retry activities")
                                        }
                                    } else if (activityAllowed && !searchOpen && mineOnly && activities.isEmpty() && activityCursor == null) {
                                        Text("No activities in this period", style = MaterialTheme.typography.bodySmall,
                                            modifier = Modifier.background(MaterialTheme.colorScheme.surface, RoundedCornerShape(8.dp))
                                                .padding(horizontal = 8.dp, vertical = 4.dp))
                                    }
                                    finderNotice?.let { message ->
                                        Row(Modifier.background(MaterialTheme.colorScheme.surface, RoundedCornerShape(12.dp)).padding(horizontal = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically) {
                                            Text(message, style = MaterialTheme.typography.bodySmall)
                                            if (!settingsReady && settingsFailed) {
                                                TextButton(onClick = { worldRevision++ }) { Text("Retry") }
                                            } else if (finder.failed) {
                                                TextButton(onClick = {
                                                    if (sharedPresence != null) sharedPresence.retryFinder() else finderRetry++
                                                }) { Text("Retry") }
                                            }
                                        }
                                    }
                                    photosError?.let { msg ->
                                        Text(msg, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onErrorContainer,
                                            modifier = Modifier.padding(horizontal = 12.dp)
                                                .background(MaterialTheme.colorScheme.errorContainer, RoundedCornerShape(8.dp)).padding(horizontal = 12.dp, vertical = 8.dp))
                                    }
                                }
                            })
                    }
                    ShareFraming(shareState, shareLayer, "mux map", attribution = ShareBrand.MapAttribution, onError = { error = it })
                }
            }
        }
    }
    if (sourcesOpen) AddSourcesSheet(accounts, onDismiss = { sourcesOpen = false })
    if (active) mapsNote?.let { note ->
        androidx.compose.material3.AlertDialog(onDismissRequest = { mapsNote = null },
            confirmButton = { TextButton(onClick = { mapsNote = null }) { Text("OK") } }, text = { Text(note) })
    }
    // Exact addresses are asked about once (graph.md "Asked once").
    val dd = data
    if (active && !mineOnly && !askedExact && dd != null && dd.state == "on" && shouldAskExactAddresses(dd.geocode)) {
        fun answer(on: Boolean) {
            askedExact = true
            scope.launch {
                runCatching { api.graphGeocodeAnswer(on) }
                if (on) ExactAddressesHook.kick?.invoke()
                worldRevision++
            }
        }
        androidx.compose.material3.AlertDialog(onDismissRequest = { askedExact = true },
            title = { Text(ExactAddressesTitle) },
            text = { Text(ExactAddressesText) },
            confirmButton = { TextButton(onClick = { answer(true) }) { Text(ExactAddressesYes) } },
            dismissButton = { TextButton(onClick = { answer(false) }) { Text(ExactAddressesNo) } })
    }
}

@Composable
private fun MapSearchPanel(
    api: Api, searchText: String, onText: (String) -> Unit, matches: List<MapPersonMatch>,
    peopleEnabled: Boolean, place: GraphMapPlace?, onClose: () -> Unit, onPerson: (MapPersonMatch) -> Unit,
    onPlace: (GraphMapPlace) -> Unit, noResults: Boolean, modifier: Modifier = Modifier,
) {
    Column(modifier.fillMaxWidth().padding(8.dp)
        .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(12.dp)).padding(4.dp)) {
        SharedSearchField(searchText, onText,
            if (peopleEnabled) "Person, city, region or country" else "City, region or country",
            focus = rememberFocusOnShow(), onExit = onClose)
        if (matches.isNotEmpty() || place != null) {
            Column(Modifier.heightIn(max = 176.dp).verticalScroll(rememberScrollState())) {
                if (place != null) Row(Modifier.fillMaxWidth().clickable { onPlace(place) }.padding(8.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Icon(Glyphs.Place, null, Modifier.size(24.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(place.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                for (hit in matches) {
                    Row(Modifier.fillMaxWidth().clickable { onPerson(hit) }.padding(8.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Avatar(hit.name, "", hit.avatar, api, size = 28)
                        Spacer(Modifier.width(8.dp))
                        Column {
                            Text(hit.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            val label = if (hit.photo) "Photo location · approximate" else hit.place
                            if (label.isNotBlank()) Text(label, style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
            }
        } else if (noResults) {
            Text(if (peopleEnabled) "No matching people or places" else "No matching places",
                style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(8.dp))
        }
    }
}

@Composable
internal fun MapFiltersMenu(loading: Boolean, active: Boolean, content: @Composable ColumnScope.(() -> Unit) -> Unit) {
    var expanded by remember(active) { mutableStateOf(false) }
    Box {
        MapControlButton("Map filters", enabled = active, onClick = { expanded = !expanded }) {
            Icon(Glyphs.Layers, null, Modifier.size(22.dp))
            if (loading) CircularProgressIndicator(Modifier.size(46.dp), strokeWidth = 2.dp)
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            content { expanded = false }
        }
    }
}

@Composable
internal fun MapFilterMenuItem(label: String, checked: Boolean, onClick: () -> Unit) = DropdownMenuItem(
    text = { Text(label) }, onClick = onClick, modifier = Modifier.semantics { selected = checked },
    trailingIcon = { if (checked) Icon(Glyphs.Check, null, Modifier.size(18.dp)) },
)

/** The map's floating controls, top to bottom: search, share, location, plus, minus. */
@Composable
fun MapControls(zoom: Double, modifier: Modifier, onSearch: () -> Unit, onMyLocation: () -> Unit, onZoom: (Int) -> Unit,
    onShare: (() -> Unit)? = null, locating: Boolean = false, extra: @Composable () -> Unit = {}) {
    val state = zoomControls(zoom)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.End) {
        MapControlButton("Find a person or place", enabled = true, onClick = onSearch) { Icon(Glyphs.Search, null, Modifier.size(22.dp)) }
        if (onShare != null) MapControlButton("Share", enabled = true, onClick = onShare) { Icon(MenuGlyphs.Share, null, Modifier.size(22.dp)) }
        val locationLabel = if (locating) "Finding current location" else "My location"
        MapControlButton(locationLabel, enabled = !locating, onClick = onMyLocation) {
            if (locating) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            else Icon(Glyphs.Place, null, Modifier.size(22.dp))
        }
        MapControlButton("Zoom in", enabled = state.canZoomIn, onClick = { onZoom(1) }) { Text("+", fontSize = 22.sp) }
        MapControlButton("Zoom out", enabled = state.canZoomOut, onClick = { onZoom(-1) }) { Text("−", fontSize = 22.sp) }
        extra()
    }
}

@Composable
internal fun MapControlButton(label: String, enabled: Boolean, onClick: () -> Unit, content: @Composable () -> Unit) {
    val colors = MaterialTheme.colorScheme
    androidx.compose.material3.Surface(shape = CircleShape,
        color = colors.surface.copy(alpha = 0.88f),
        contentColor = colors.onSurface.copy(alpha = if (enabled) 1f else 0.38f), shadowElevation = 3.dp,
        modifier = Modifier.size(48.dp)) {
        Box(Modifier.fillMaxSize().clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = label }, contentAlignment = Alignment.Center) { content() }
    }
}

/** Settings → Graph → Your city (graph.md "In town and trips"): typed, or one location read. */
@Composable
fun GraphCitySection(api: Api, city: GraphCity?, onChanged: () -> Unit) {
    var editing by remember { mutableStateOf(false) }
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    fun run(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; editing = false; onChanged() } catch (e: Exception) { error = e.message } }
    }
    // One location read per tap; the core keeps only the nearest city.
    val locate = rememberLocationRequest(onLocation = { lat, lng -> run { api.graphSetCityAt(lat, lng) } }, onError = { error = it })
    Text("Your city", style = MaterialTheme.typography.titleMedium)
    if (city != null && !editing) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(listOf(city.name, city.region).filter { it.isNotBlank() }.distinct().joinToString(", "), Modifier.weight(1f))
            TextButton(onClick = { editing = true; text = "" }) { Text("Change") }
            TextButton(onClick = { run { api.graphClearCity() } }) { Text("Clear") }
        }
    } else {
        Text("Used for \"in town\" and your trips. Only the city is kept, never where you are exactly.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        val submit: () -> Unit = { if (text.isNotBlank()) run { api.graphSetCity(text.trim()) } }
        SharedSearchField(text, { text = it }, "City, e.g. Bratislava", onSubmit = submit)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(enabled = text.isNotBlank(), onClick = submit) { Text("Set city") }
            OutlinedButton(onClick = { locate() }) { Text("Use my location") }
            if (editing) TextButton(onClick = { editing = false }) { Text("Cancel") }
        }
    }
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
}

/** A face's cut-round picture size, in pixels. */
private const val FacePx = 80

/** At most this many cut faces are kept; those off screen go first. */
private const val MaxFaces = 900

/** A photo thumbnail's cut size, in pixels, and how many are kept. */
private const val ThumbPx = 96
private const val MaxThumbs = 400

/** A picture cut to a [px] round face from its middle square; null if it cannot be drawn. */
fun roundFace(src: ImageBitmap, px: Int): ImageBitmap? = runCatching {
    val out = ImageBitmap(px, px)
    val side = minOf(src.width, src.height)
    androidx.compose.ui.graphics.drawscope.CanvasDrawScope().draw(androidx.compose.ui.unit.Density(1f),
        androidx.compose.ui.unit.LayoutDirection.Ltr, androidx.compose.ui.graphics.Canvas(out), androidx.compose.ui.geometry.Size(px.toFloat(), px.toFloat())) {
        clipPath(androidx.compose.ui.graphics.Path().apply { addOval(androidx.compose.ui.geometry.Rect(0f, 0f, px.toFloat(), px.toFloat())) }) {
            drawImage(src, srcOffset = IntOffset((src.width - side) / 2, (src.height - side) / 2), srcSize = IntSize(side, side),
                dstOffset = IntOffset.Zero, dstSize = IntSize(px, px))
        }
    }
    out
}.getOrNull()

/** A picture cut to a [px] square with rounded corners from its middle; null if it cannot be drawn. */
fun roundedThumb(src: ImageBitmap, px: Int): ImageBitmap? = runCatching {
    val out = ImageBitmap(px, px)
    val side = minOf(src.width, src.height)
    val r = px * 0.22f
    androidx.compose.ui.graphics.drawscope.CanvasDrawScope().draw(androidx.compose.ui.unit.Density(1f),
        androidx.compose.ui.unit.LayoutDirection.Ltr, androidx.compose.ui.graphics.Canvas(out), androidx.compose.ui.geometry.Size(px.toFloat(), px.toFloat())) {
        clipPath(androidx.compose.ui.graphics.Path().apply {
            addRoundRect(androidx.compose.ui.geometry.RoundRect(0f, 0f, px.toFloat(), px.toFloat(), androidx.compose.ui.geometry.CornerRadius(r, r)))
        }) {
            drawImage(src, srcOffset = IntOffset((src.width - side) / 2, (src.height - side) / 2), srcSize = IntSize(side, side),
                dstOffset = IntOffset.Zero, dstSize = IntSize(px, px))
        }
    }
    out
}.getOrNull()
