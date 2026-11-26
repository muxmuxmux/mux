package io.most.shared

import androidx.compose.runtime.collectAsState

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.focusRequester
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalIconToggleButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.rememberTooltipState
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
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
// core builds the four groupings; moving the map only picks one and draws it.

@Serializable
data class GraphCity(val name: String = "", val region: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0)

@Serializable
data class GraphMapCluster(val key: String, val label: String = "", val lat: Double = 0.0, val lon: Double = 0.0, val count: Int = 0,
    val people: List<Long> = emptyList())

@Serializable
data class GraphMapPerson(val id: Long = 0, val name: String = "", val avatar: String = "", val lat: Double = 0.0, val lon: Double = 0.0,
    val city: String = "", val country: String = "",
    val address: String = "", val why: List<GraphEvidence> = emptyList(),
    /** A likely place: the face gets a dashed ring (graph.md "Where people live"). */
    val inferred: Boolean = false,
    /** The address was geocoded (graph.md "Exact addresses"): closer zooms show a pin at this point. */
    val exact: Boolean = false, val exactLat: Double = 0.0, val exactLon: Double = 0.0,
    /** How certain the place is: certain, likely or guess; and how fine: exact, city, region or country. */
    val tier: String = "certain", val precision: String = "city", val certainty: Double = 1.0, val chosen: Boolean = false)

@Serializable
data class GraphMapData(
    val state: String = "off",
    val bands: Map<String, List<GraphMapCluster>> = emptyMap(),
    val people: Map<String, GraphMapPerson> = emptyMap(),
    val unplaced: List<GraphMapPerson> = emptyList(),
    val myCity: GraphCity? = null,
    /** Exact addresses: the switch, whether the Map's question was answered, and progress. */
    val geocode: GeocodeStatus = GeocodeStatus(),
    /** The Photos toggle's remembered state: off until turned on (graph.md "Layers"). */
    val photosOn: Boolean = false,
    /** The Guesses toggle's remembered state: off until turned on (graph.md "Map"). */
    val guessesOn: Boolean = false,
)

@Serializable
data class GraphMapPlace(val name: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0, val zoom: Int = 9)

suspend fun Api.graphMap(): GraphMapData = client.request("graph.map")
suspend fun Api.graphSetMapPhotos(on: Boolean) { client.call("graph.map.photos", buildJsonObject { put("on", on) }) }
suspend fun Api.graphSetMapGuesses(on: Boolean) { client.call("graph.map.guesses", buildJsonObject { put("on", on) }) }
suspend fun Api.graphMapSearch(query: String): GraphMapPlace = client.request("graph.map.search", buildJsonObject { put("query", query) })
suspend fun Api.graphSetCity(name: String) { client.call("graph.nearby.set", buildJsonObject { put("name", name) }) }
suspend fun Api.graphSetCityAt(lat: Double, lon: Double) { client.call("graph.nearby.set", buildJsonObject { put("lat", lat); put("lon", lon) }) }
suspend fun Api.graphClearCity() { client.call("graph.nearby.set", buildJsonObject { }) }

/** The grouping for a zoom (graph.md "Clusters by zoom"). */
fun mapBand(zoom: Int): String = when {
    zoom <= 3 -> "country"
    zoom <= 6 -> "region"
    zoom <= 10 -> "city"
    else -> "person"
}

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

/** Saves the map's camera with the Map screen's state (views.md "Opening screens"). */
val GeoCameraSaver: Saver<GeoCamera?, List<Double>> = Saver(
    save = { c -> c?.let { listOf(it.lat, it.lng, it.zoom) } },
    restore = { l -> if (l.size == 3) GeoCamera(l[0], l[1], l[2]) else null },
)

/**
 * The world map with geographic anchors and moving markers (graph.md "Layers").
 * [onCluster] gets a tapped group; from person zoom a tapped face goes to [onPerson]. Groups
 * with both people and photos go to [onCombined], and photo-only groups go to [onPhotos].
 * [hideLabels] leaves out the place names; [exactHomes] shows people at their exact address as
 * pins from person zoom (never in a shared picture). People are always shown.
 */
@Composable
fun WorldPeopleMap(api: Api, data: GraphMapData, camera: GeoCamera, onCamera: (GeoCamera) -> Unit, modifier: Modifier = Modifier,
    onGlide: (GeoCamera) -> Unit = onCamera, hideLabels: Boolean = false, onPerson: (Long) -> Unit = {},
    photos: List<GPhotosMapCell> = emptyList(), exactHomes: Boolean = true,
    onPhotos: (List<GPhotosMapCell>) -> Unit = {}, onCombined: (GraphMapCluster, List<GPhotosMapCell>) -> Unit = { _, _ -> },
    onCluster: (GraphMapCluster) -> Unit) {
    val services = rememberDeviceServices()
    val faces = remember { mutableStateMapOf<Long, ImageBitmap>() }
    val faceAsked = remember { HashSet<Long>() }
    val thumbs = remember { mutableStateMapOf<String, ImageBitmap>() }
    val thumbAsked = remember { HashSet<String>() }
    val measurer = rememberTextMeasurer(cacheSize = 128)
    val initials = remember { HashMap<String, TextLayoutResult>() }
    val tiles = remember { mutableStateMapOf<String, ImageBitmap>() }
    val tilePx = with(LocalDensity.current) { 256.dp.toPx() }
    val density = LocalDensity.current
    val accent = MaterialTheme.colorScheme.primary
    val surface = MaterialTheme.colorScheme.surface
    val onSurface = MaterialTheme.colorScheme.onSurface
    val placeholder = MaterialTheme.colorScheme.secondaryContainer
    val reducedMotion = rememberReducedMotion()
    // Clipped to its own bounds, so neither tiles nor people ever draw over the search bar.
    BoxWithConstraints(modifier.clipToBounds().background(MaterialTheme.colorScheme.surfaceVariant)) {
        val w = with(density) { maxWidth.toPx() }
        val h = with(density) { maxHeight.toPx() }
        // One projection for tiles, people and gestures (MapProjection), so they always line up.
        val proj = MapProjection(camera, tilePx.toDouble(), w.toDouble(), h.toDouble())
        val z = camera.capped().level
        val needed = proj.visibleTiles().map { (pos, t) -> t to pos }
        val visible = needed.map { it.first }.distinct()
        for ((level, column, row) in visible) {
            // A still-visible tile keeps its request when the viewport changes around it.
            key(level, column, row) {
                LaunchedEffect(services) {
                    val cacheKey = "$level/$column/$row"
                    if (cacheKey !in tiles) {
                        retryMapRequest { services.mapTile(level, column, row) }?.let { tiles[cacheKey] = it }
                    }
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
        val band = mapBand(z)
        // A new grouping fades in (graph.md "Smooth transitions"); none with reduced motion.
        val fade = remember { androidx.compose.animation.core.Animatable(1f) }
        var lastBand by remember { mutableStateOf(band) }
        LaunchedEffect(band) {
            if (band != lastBand) {
                lastBand = band
                if (!reducedMotion) { fade.snapTo(0f); fade.animateTo(1f, androidx.compose.animation.core.tween(200)) }
            }
        }
        val blobs = remember(data, band, exactHomes) {
            val clusters = data.bands[band].orEmpty()
            (if (band == "person") personBlobs(clusters, data.people, exactHomes) else clusters).sortedBy { it.key }
        }
        val thumbPx = with(density) { photoThumbDp(camera.zoom).dp.toPx() }
        val orderedPhotos = remember(photos) { photos.sortedBy { it.key } }
        val markers = remember(blobs, orderedPhotos, camera, w, h, density) {
            val margin = MapMarkerMarginDp * density.density
            fun screenOf(lat: Double, lon: Double): Offset? {
                val (x, y) = proj.point(lat, lon)
                if (x < -margin || x > w + margin || y < -margin || y > h + margin) return null
                return Offset(x.toFloat(), y.toFloat())
            }
            val items = buildList {
                for (b in blobs) screenOf(b.lat, b.lon)?.let { add(MapMarkerItem("people:${b.key}", it, people = b)) }
                for (p in orderedPhotos) screenOf(p.lat, p.lon)?.let { add(MapMarkerItem("photo:${p.key}", it, photo = p)) }
            }
            groupMapMarkers(items, w, h, density.density, proj.left, proj.top)
                .map { MapMarkerVisual(it, z >= PersonZoom, thumbPx, density.density) }
                .sortedWith(compareBy({ it.people?.people?.size ?: 0 }, { it.group.key }))
        }
        // Each camera frame updates the geographic targets while leaving existing offsets in place.
        // Only after the camera rests do the markers spring toward their new positions.
        val offsets = remember(exactHomes) { mutableMapOf<String, Offset>() }
        val motion = remember(markers, exactHomes) {
            MapMarkerMotion(markers.map { it.body }, offsets, density.density).also { if (!exactHomes) it.finish() }
        }
        var markerFrame by remember { mutableStateOf(0) }
        var touching by remember { mutableStateOf(false) }
        LaunchedEffect(motion, reducedMotion, touching) {
            if (touching || markers.isEmpty()) return@LaunchedEffect
            if (reducedMotion || !exactHomes) {
                motion.finish()
                motion.saveOffsets(offsets)
                markerFrame++
            } else {
                delay(85)
                do {
                    androidx.compose.runtime.withFrameNanos { }
                    val moving = motion.step()
                    motion.saveOffsets(offsets)
                    markerFrame++
                } while (moving)
            }
        }

        // Decode only the previews drawn on screen, keeping successful loads across refreshes.
        val wanted = remember(markers) { markers.flatMap { it.visiblePeople }.distinct().take(MaxFaces).toSet() }
        LaunchedEffect(wanted, data.people) {
            for (id in wanted) {
                if (id in faces || id in faceAsked) continue
                val avatar = data.people[id.toString()]?.avatar.orEmpty()
                if (avatar.isBlank()) continue
                avatarBitmap(api, avatar, 96)?.let { roundFace(it, FacePx) }?.let { faces[id] = it }
                faceAsked.add(id)
            }
            if (faces.size > MaxFaces) faces.keys.filter { it !in wanted }.take(faces.size - MaxFaces).forEach { faces.remove(it); faceAsked.remove(it) }
            if (faceAsked.size > MaxFaces * 2) faceAsked.retainAll(wanted)
        }
        val covers = remember(markers) { markers.flatMap { it.photoUris }.distinct().take(MaxThumbs).toSet() }
        LaunchedEffect(covers) {
            for (uri in covers) {
                if (uri in thumbs || uri in thumbAsked) continue
                avatarBitmap(api, "mxc://most.local/$uri", 144)?.let { roundedThumb(it, ThumbPx) }?.let { thumbs[uri] = it }
                thumbAsked.add(uri)
            }
            if (thumbs.size > MaxThumbs) thumbs.keys.filter { it !in covers }.take(thumbs.size - MaxThumbs).forEach { thumbs.remove(it); thumbAsked.remove(it) }
            if (thumbAsked.size > MaxThumbs * 2) thumbAsked.retainAll(covers)
        }
        val latest = rememberUpdatedState(proj)
        val latestGlide = rememberUpdatedState(onGlide)
        val latestCamera = rememberUpdatedState(onCamera)
        val latestTap = rememberUpdatedState<(Offset) -> Unit>(tap@{ tap ->
            for (i in markers.indices.reversed()) {
                val m = markers[i]
                val people = m.people ?: continue
                val local = tap - motion[i]
                val hitCount = m.countHit(local)
                if (m.photoHit(local)) { onCombined(people, m.group.photos); return@tap }
                if (!hitCount && local.getDistance() > m.radius + 8f * density.density) continue
                val face = if (z >= PersonZoom && !hitCount) blobFaceAt(m.faceLayout, m.face, local.x, local.y) else -1
                when {
                    face >= 0 -> onPerson(m.visiblePeople[face])
                    m.group.photoCount > 0 -> onCombined(people, m.group.photos)
                    else -> onCluster(people)
                }
                return@tap
            }
            for (i in markers.indices.reversed()) {
                val m = markers[i]
                if (m.people == null && m.photoHit(tap - motion[i])) { onPhotos(m.group.photos); return@tap }
            }
        })
        Canvas(Modifier.fillMaxSize()
            .pointerInput(Unit) {
                // Observe the gesture without taking it from the tap or transform handlers.
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    touching = true
                    try {
                        do { val event = awaitPointerEvent(PointerEventPass.Final) } while (event.changes.any { it.pressed })
                    } finally {
                        touching = false
                    }
                }
            }
            .pointerInput(Unit) {
                detectTapGestures(
                    onDoubleTap = { at ->
                        val p = latest.value
                        if (p.zoom < MaxZoom) latestGlide.value(p.zoomedInAt(at.x.toDouble(), at.y.toDouble()))
                    },
                    onTap = { latestTap.value(it) },
                )
            }
            .pointerInput(Unit) {
                // Pinch zooms smoothly around the fingers, by any fraction of a level.
                detectTransformGestures { centroid, pan, zoomBy, _ ->
                    val p = latest.value
                    val panned = MapProjection(p.moved(pan.x.toDouble(), pan.y.toDouble()), p.tilePx, p.width, p.height)
                    val dz = if (zoomBy > 0f && zoomBy != 1f) ln(zoomBy.toDouble()) / ln(2.0) else 0.0
                    latestCamera.value(if (dz == 0.0) panned.moved(0.0, 0.0) else panned.zoomedAround(centroid.x.toDouble(), centroid.y.toDouble(), dz))
                }
            }) {
            @Suppress("UNUSED_EXPRESSION") markerFrame
            val a = fade.value
            val photoOpacity = a * photoAlpha(camera.zoom)
            // Live rings are drawn over this canvas by their own overlay.
            for (layer in MapLayerOrder) when (layer) {
                MapLayer.Tiles -> drawTiles(needed, proj, tiles)
                MapLayer.Photos -> {
                    for ((i, marker) in markers.withIndex()) drawMapAnchor(marker, motion[i], onSurface, if (marker.people != null) a else photoOpacity)
                    for ((i, marker) in markers.withIndex()) if (marker.people == null) {
                        drawMapPhotos(marker, motion[i], thumbs, surface, onSurface, placeholder, measurer, photoOpacity)
                    }
                }
                MapLayer.People -> for ((i, marker) in markers.withIndex()) if (marker.people != null) {
                    drawMapPeople(marker, motion[i], data, faces, initials, density, measurer, accent, surface, onSurface, a)
                    drawMapPhotos(marker, motion[i], thumbs, surface, onSurface, placeholder, measurer, photoOpacity)
                }
                MapLayer.Live -> {}
            }
        }
        // Place names follow their markers while few people groups are on screen.
        val labelled = markers.indices.filter { markers[it].people?.label?.isNotBlank() == true }
        if (band != "person" && !hideLabels && labelled.size <= 40) for (i in labelled) {
            val m = markers[i]
            key(m.group.key) {
                Text(m.people!!.label, fontSize = 10.sp, color = Color.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.offset {
                        @Suppress("UNUSED_EXPRESSION") markerFrame
                        val p = motion[i]
                        IntOffset((p.x - m.radius).roundToInt(), (p.y + m.radius + 2f).roundToInt())
                    }.background(Color.White.copy(alpha = 0.75f)).padding(horizontal = 3.dp))
            }
        }
        Text("© OpenStreetMap contributors", fontSize = 9.sp, color = Color.Black,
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

private data class MapGroupPhotos(val cells: List<GPhotosMapCell>, val photos: List<GPhotosPersonPhoto>)

/** The Map screen (graph.md "Map"), from the rail or a profile's city. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorldMapScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit, query: String? = null,
    photosOn: Boolean = false, photoPerson: Long = 0, photoPersonName: String = "", pickFor: Long = 0) {
    // Coming back from a profile opened here restores what the map showed: the back stack keeps this
    // screen's saved state, and forgets it when Back closes the map (views.md "Opening screens").
    var data by remember { mutableStateOf<GraphMapData?>(null) }
    var opening by remember { mutableStateOf(true) }
    var refreshing by remember { mutableStateOf(false) }
    val refreshLock = remember { Mutex() }
    var savedCamera by rememberSaveable(stateSaver = GeoCameraSaver) { mutableStateOf<GeoCamera?>(null) }
    // Keep a device-centred view out of the saved navigation state.
    var locationCamera by remember { mutableStateOf<GeoCamera?>(null) }
    val camera by remember { derivedStateOf { locationCamera ?: savedCamera } }
    fun setCamera(next: GeoCamera) {
        if (locationCamera == null) savedCamera = next else locationCamera = next
    }
    val overview = remember { initialCamera(null, null).capped() }
    var sheet by remember { mutableStateOf<GraphMapCluster?>(null) }
    // The people sheet a profile was opened from, shown again on the way back.
    var pendingSheet by rememberSaveable { mutableStateOf<LongArray?>(null) }
    var searchOpen by rememberSaveable { mutableStateOf(false) }
    var searchText by rememberSaveable { mutableStateOf("") }
    var locating by remember { mutableStateOf(false) }
    val snackbar = remember { SnackbarHostState() }
    var error by remember { mutableStateOf<String?>(null) }
    var mapSize by remember { mutableStateOf(IntSize.Zero) }
    // The Photos layer (google-photos.md "Photos on the Map"): this screen's own choice (a tap on
    // the Photos toggle, or opened with Photos on from a profile), else the remembered one; its
    // person filter and time range. People and live locations are always shown (graph.md "Layers").
    var photosChoice by rememberSaveable { mutableStateOf<Boolean?>(if (photosOn) true else null) }
    val photosLayer = mapPhotosOn(photosChoice, data?.photosOn ?: false)
    var photoFilter by rememberSaveable { mutableStateOf(photoPerson) }
    // The Guesses toggle (graph.md "Map"): this screen's tap, else the remembered choice.
    var guessesChoice by rememberSaveable { mutableStateOf<Boolean?>(null) }
    val guessesOn = guessesChoice ?: (data?.guessesOn ?: false)
    var photoRange by rememberSaveable { mutableStateOf(0) }
    var photoSheet by remember { mutableStateOf<MapGroupPhotos?>(null) }
    // A combined cluster's sheet.
    // A tapped person's card, with Directions (graph.md "Directions"), and what the maps app said.
    var personCard by remember { mutableStateOf<MapPersonCard?>(null) }
    var mapsNote by remember { mutableStateOf<String?>(null) }
    val maps = rememberMapsOpener()
    var combined by remember { mutableStateOf<Pair<GraphMapCluster, MapGroupPhotos>?>(null) }
    // The exact addresses question was answered (or dismissed) while the map is open.
    var askedExact by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    // The Photos layer's cells for what is on screen (google-photos.md "Photos on the Map"): counted
    // in the core for the viewport and a margin, read again as the map moves to new cells. A fresh
    // load (turned on, another person or range) shows its progress until the first cells arrive.
    var mapPhotos by remember { mutableStateOf<List<GPhotosMapCell>>(emptyList()) }
    var photosLoading by remember { mutableStateOf(false) }
    var photosError by remember { mutableStateOf<String?>(null) }
    var loadedBase by remember { mutableStateOf<Pair<Long, Long>?>(null) }
    val photoQuery = camera?.takeIf { photosLayer && mapSize.width > 0 }?.let { c ->
        photoCellQuery(c, with(LocalDensity.current) { 256.dp.toPx().toDouble() }, mapSize.width.toDouble(), mapSize.height.toDouble(),
            photoFilter, PhotoRanges[photoRange].second, nowMillis())
    }
    LaunchedEffect(photoQuery) {
        val q = photoQuery
        if (q == null) {
            mapPhotos = emptyList(); photosLoading = false; photosError = null; loadedBase = null
            return@LaunchedEffect
        }
        val fresh = loadedBase != q.base
        if (fresh) { photosLoading = true; photosError = null; mapPhotos = emptyList() } else delay(120)
        val refreshed = retryMapRequest { api.gphotosMapCells(q) }
        if (refreshed != null) {
            mapPhotos = refreshed
            loadedBase = q.base
            photosError = null
        } else if (fresh) {
            photosError = "Couldn't load photos"
        }
        photosLoading = false
    }
    LaunchedEffect(photosError) { if (photosError != null) { kotlinx.coroutines.delay(4000); photosError = null } }
    // A tapped group of photos: its photos are read from the core, then the sheet opens.
    fun openPhotos(cells: List<GPhotosMapCell>, then: (MapGroupPhotos) -> Unit) {
        val q = photoQuery ?: return
        scope.launch {
            try { then(MapGroupPhotos(cells, api.gphotosCellPhotos(q.personId, q.since, cells))) }
            catch (e: Exception) { e.rethrowCancellation(); photosError = "Couldn't load photos" }
        }
    }
    val reducedMotion = rememberReducedMotion()
    val tilePx = with(LocalDensity.current) { 256.dp.toPx().toDouble() }
    var moving by remember { mutableStateOf<kotlinx.coroutines.Job?>(null) }
    // Where a running glide is heading, so a zoom tap during it steps on from there.
    var heading by remember { mutableStateOf<GeoCamera?>(null) }
    // Glides the map to [target] over about a third of a second, or jumps with reduced motion.
    fun moveTo(target: GeoCamera) {
        val from = camera ?: overview.also(::setCamera)
        moving?.cancel()
        val to = target.capped()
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
    // Zoom in and Zoom out: one whole level from the map's latest camera (read now, never one
    // captured when the buttons were composed), or from a running glide's target.
    fun zoomBy(dir: Int) {
        val c = camera ?: return
        moveTo(zoomTarget(c, heading, dir))
    }
    val close = { onBack() }
    suspend fun reload() = refreshLock.withLock {
        refreshing = true
        try {
            retryMapRequest { api.graphMap() }?.let { data = it }
        } finally {
            refreshing = false
        }
    }
    LaunchedEffect(Unit) {
        try {
            reload()
            // Centre on a requested place or the user's city unless the camera was restored or moved.
            if (camera == null) {
                val focus = query?.let { q ->
                    try { api.graphMapSearch(q) } catch (e: Exception) { e.rethrowCancellation(); null }
                }?.let { it.copy(zoom = maxOf(it.zoom, 9)) }
                if (camera == null) setCamera(initialCamera(data, focus).capped())
            }
            // A people sheet that was open when a profile was opened from it comes back too.
            pendingSheet?.let { ids ->
                data?.let { loaded ->
                    val people = ids.toList().filter { it.toString() in loaded.people }
                    if (people.isNotEmpty()) {
                        sheet = loaded.bands.values.asSequence().flatten().firstOrNull { it.people == people }
                            ?: GraphMapCluster("selected", count = people.size, people = people)
                    }
                    pendingSheet = null
                }
            }
            // Exact addresses carry on looking up while they are on (graph.md "Exact addresses").
            if (data?.geocode?.enabled == true) ExactAddressesHook.kick?.invoke()
        } finally {
            opening = false
        }
    }
    // Pins appear as exact addresses are found: the map reads again when Graph changes.
    LaunchedEffect(Unit) {
        api.client.events.collect { if (it.type() == "graph.changed") reload() }
    }
    PlatformBackHandler(enabled = searchOpen) { searchOpen = false }
    PlatformBackHandler(enabled = !searchOpen) { close() }
    // Share (graph.md "Sharing a picture"): the map as it is now, with the most branding.
    val shareState = remember { ShareState() }
    val isActive by rememberUpdatedState(LocalScreenActive.current)
    val locate = rememberLocationRequest(
        onLocation = { lat, lng ->
            scope.launch {
                locating = false
                if (isActive && !shareState.framing) {
                    val zoom = heading?.zoom ?: camera?.zoom ?: overview.zoom
                    locationCamera = camera ?: overview
                    moveTo(currentLocationCamera(lat, lng, zoom))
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
    val live = rememberLivePositions(api)
    val shareLayer = androidx.compose.ui.graphics.rememberGraphicsLayer()
    Scaffold(snackbarHost = { SnackbarHost(snackbar) }, topBar = {
        TopAppBar(title = { Text("Map") },
            navigationIcon = { IconButton(onClick = close) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            val loaded = data
            val cam = camera ?: overview
            when {
                loaded != null && loaded.state != "on" -> Text("Graph is off.", modifier = Modifier.padding(16.dp))
                else -> {
                    val d = remember(loaded, guessesOn) {
                        val mapData = loaded ?: GraphMapData()
                        if (guessesOn) mapData else withoutGuesses(mapData)
                    }
                    ShareFrame(shareState, shareLayer, Modifier.fillMaxSize()) {
                    // A shared picture shows people only, at their city (graph.md "Layers").
                    val exactHomes = !shareState.framing
                    WorldPeopleMap(api, d, cam, onCamera = { moving?.cancel(); heading = null; setCamera(it.capped()) },
                        modifier = Modifier.fillMaxSize().onSizeChanged { mapSize = it }, onGlide = { moveTo(it) },
                        hideLabels = shareState.namesHidden, onPerson = { id -> d.people[id.toString()]?.let { personCard = mapPersonCard(it) } ?: onOpenProfile(id) },
                        photos = if (photosLayer && !shareState.framing) mapPhotos else emptyList(),
                        exactHomes = exactHomes,
                        onPhotos = { cells -> openPhotos(cells) { photoSheet = it } },
                        onCombined = { c, cells -> openPhotos(cells) { combined = c to it } }) { c ->
                        val points = c.people.mapNotNull { d.people[it.toString()] }.filter { it.lat != 0.0 || it.lon != 0.0 }.map { it.mapPoint(exactHomes) }
                        when (val t = clusterTap(c.people, points, cam, tilePx, mapSize.width.toDouble(), mapSize.height.toDouble())) {
                            is ClusterTap.Person -> d.people[t.personId.toString()]?.let { personCard = mapPersonCard(it) } ?: onOpenProfile(t.personId)
                            ClusterTap.Sheet -> sheet = c
                            is ClusterTap.Zoom -> moveTo(t.camera)
                        }
                    }
                    }
                    val loading = opening || refreshing
                    if (loading && !shareState.framing) {
                        Row(Modifier.align(Alignment.Center).zIndex(1f)
                            .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.92f), RoundedCornerShape(8.dp))
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                            Text("Loading…")
                        }
                    }
                    if (loaded == null) {
                        if (!loading) Text("Couldn't load the map", color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.align(Alignment.TopCenter).padding(12.dp)
                                .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(8.dp)).padding(8.dp))
                        return@Box
                    }
                    // No place on the phone's photos yet: ask for where they were taken.
                    val gpStatus by GPhotosState.status.collectAsState()
                    val locAccess by GPhotosHook.locationAccess.collectAsState()
                    if (photosLayer && !shareState.framing && GPhotosHook.requestLocation != null &&
                        needsPhotoLocation(gpStatus?.device ?: GPhotosDeviceStats(), locAccess)) {
                        Row(Modifier.align(Alignment.TopCenter).padding(top = 56.dp, start = 12.dp, end = 12.dp)
                            .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.92f), RoundedCornerShape(8.dp)).padding(horizontal = 8.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Text(PhotoLocationPrompt, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f, fill = false))
                            TextButton(onClick = { GPhotosHook.requestLocation?.invoke() }) { Text("Allow") }
                        }
                    }
                    // With Photos on: its person filter and time range chips (graph.md "Layers").
                    val chips = mapPhotoChips(photosLayer, photoFilter)
                    if (!shareState.framing && !searchOpen && chips.isNotEmpty()) Row(Modifier.align(Alignment.TopStart).padding(8.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (PhotoChip.Person in chips) {
                            androidx.compose.material3.FilterChip(selected = true, onClick = { photoFilter = 0L },
                                label = { Text("Photos with ${photoPersonName.substringBefore(' ').ifBlank { "them" }} ✕") })
                        }
                        if (PhotoChip.Range in chips) androidx.compose.material3.FilterChip(selected = photoRange != 0,
                            onClick = { photoRange = (photoRange + 1) % PhotoRanges.size }, label = { Text(PhotoRanges[photoRange].first) })
                    }
                    // Live positions, never inside a shared picture (location-sharing.md "On the Map").
                    if (!shareState.framing) LiveRingsOverlay(api, live, cam, onPerson = { id ->
                        live.firstOrNull { it.personId == id }?.let { personCard = livePersonCard(it, nowMillis()) } ?: onOpenProfile(id)
                    })
                    // Picking a person's place (graph.md "Where people live"): a crosshair and Use this place.
                    if (pickFor != 0L) {
                        Text("+", fontSize = 34.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.align(Alignment.Center))
                        androidx.compose.material3.Button(modifier = Modifier.align(Alignment.BottomCenter).padding(16.dp), onClick = {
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
                    if (!loading && d.bands["country"].isNullOrEmpty()) {
                        Text("Nobody on the map yet: people appear here from their addresses, profiles, phone numbers and photos.",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.align(Alignment.TopCenter).padding(12.dp)
                                .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.85f), RoundedCornerShape(8.dp)).padding(8.dp))
                    }
                    // The place search, only while open (graph.md "Floating controls").
                    if (searchOpen && !shareState.framing) {
                        Column(Modifier.align(Alignment.TopCenter).fillMaxWidth().padding(8.dp)
                            .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(12.dp)).padding(4.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                IconButton(onClick = { searchOpen = false }) {
                                    Icon(Glyphs.Back, contentDescription = "Close search", modifier = Modifier.size(22.dp))
                                }
                                OutlinedTextField(value = searchText, onValueChange = { searchText = it }, singleLine = true,
                                    modifier = Modifier.weight(1f).focusRequester(rememberFocusOnShow()), placeholder = { Text("City, region or country") })
                                TextButton(enabled = searchText.isNotBlank(), onClick = {
                                    scope.launch {
                                        try {
                                            val p = api.graphMapSearch(searchText.trim())
                                            moveTo(GeoCamera(p.lat, p.lon, p.zoom)); error = null; searchOpen = false
                                        } catch (e: Exception) { error = e.message }
                                    }
                                }) { Text("Go") }
                            }
                            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
                        }
                    }
                    if (!shareState.framing) MapControls(cam.zoom, Modifier.align(Alignment.BottomEnd).padding(12.dp),
                        onSearch = { searchOpen = true; error = null },
                        locating = locating,
                        onMyLocation = {
                            if (!locating) {
                                locating = true
                                locate()
                            }
                        },
                        onZoom = { dir -> zoomBy(dir) },
                        onShare = { searchOpen = false; shareState.start() })
                    val layerControlsBottom = if (pickFor == 0L) 32.dp else 72.dp
                    if (!shareState.framing) Row(
                        Modifier.align(Alignment.BottomStart).padding(start = 12.dp, bottom = layerControlsBottom),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        MapLayerToggle("Photos", photosLayer, loading = photosLoading, onChange = { on ->
                            photosChoice = on
                            // Show progress as soon as the layer is turned on.
                            if (on) { photosLoading = true; photosError = null }
                            scope.launch { runCatching { api.graphSetMapPhotos(on) } }
                        }) { Icon(Glyphs.Gallery, contentDescription = null, modifier = Modifier.size(22.dp)) }
                        MapLayerToggle("Guesses", guessesOn, onChange = { on ->
                            guessesChoice = on
                            scope.launch { runCatching { api.graphSetMapGuesses(on) } }
                        }) { Text("≈", modifier = Modifier.clearAndSetSemantics {}, fontSize = 22.sp) }
                    }
                    // A fresh photo load: a thin progress line along the top of the map.
                    if (photosLoading && !shareState.framing) androidx.compose.material3.LinearProgressIndicator(
                        Modifier.align(Alignment.TopCenter).fillMaxWidth().height(2.dp))
                    photosError?.let { msg ->
                        Text(msg, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onErrorContainer,
                            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = layerControlsBottom + 60.dp, start = 12.dp, end = 12.dp)
                                .background(MaterialTheme.colorScheme.errorContainer, RoundedCornerShape(8.dp)).padding(horizontal = 12.dp, vertical = 8.dp))
                    }
                    ShareFraming(shareState, shareLayer, "most map", attribution = ShareBrand.MapAttribution, onError = { error = it })
                }
            }
        }
    }
    personCard?.let { pc ->
        ModalBottomSheet(onDismissRequest = { personCard = null }) {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Avatar(pc.name, "", pc.avatar, api, size = 48)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(pc.name, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (pc.line.isNotBlank()) Text(pc.line, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                        if (pc.target.approximate) Text(ApproximateNote, style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { mapsNote = maps.directions(pc.target) }) { Text("Directions") }
                    OutlinedButton(onClick = { mapsNote = maps.show(pc.target) }) { Text("Open in maps") }
                    TextButton(onClick = { personCard = null; onOpenProfile(pc.personId) }) { Text("Profile") }
                }
            }
        }
    }
    mapsNote?.let { note ->
        androidx.compose.material3.AlertDialog(onDismissRequest = { mapsNote = null },
            confirmButton = { TextButton(onClick = { mapsNote = null }) { Text("OK") } }, text = { Text(note) })
    }
    // Exact addresses are asked about once (graph.md "Asked once").
    val dd = data
    if (!askedExact && dd != null && dd.state == "on" && shouldAskExactAddresses(dd.geocode)) {
        fun answer(on: Boolean) {
            askedExact = true
            scope.launch {
                runCatching { api.graphGeocodeAnswer(on) }
                if (on) ExactAddressesHook.kick?.invoke()
                reload()
            }
        }
        androidx.compose.material3.AlertDialog(onDismissRequest = { askedExact = true },
            title = { Text(ExactAddressesTitle) },
            text = { Text(ExactAddressesText) },
            confirmButton = { TextButton(onClick = { answer(true) }) { Text(ExactAddressesYes) } },
            dismissButton = { TextButton(onClick = { answer(false) }) { Text(ExactAddressesNo) } })
    }
    combined?.let { (c, selected) ->
        val ps = selected.photos
        val d2 = data
        ModalBottomSheet(onDismissRequest = { combined = null }) {
            val people = c.people.mapNotNull { d2?.people?.get(it.toString()) }
            val place = c.label.takeIf { it.isNotBlank() && !c.isPin() } ?: people.firstOrNull()?.city.orEmpty()
            Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(combinedSheetTitle(place, people.size, ps.size), style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                    val target = camera?.let { cam ->
                        val points = people.filter { it.lat != 0.0 || it.lon != 0.0 }.map { it.mapPoint(true) } +
                            selected.cells.map { it.lat to it.lon }
                        markerZoom(points, cam, tilePx, mapSize.width.toDouble(), mapSize.height.toDouble())
                    }
                    if (target != null) TextButton(onClick = { combined = null; moveTo(target) }) { Text("Zoom in") }
                }
                Text("People here", style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp))
                for (p in people) {
                    Row(Modifier.fillMaxWidth().clickable { combined = null; onOpenProfile(p.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Avatar(p.name, "", p.avatar, api, size = 36)
                        Spacer(Modifier.width(10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(listOf(p.city, p.address).filter { it.isNotBlank() }.distinct().joinToString(" · "),
                                style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        // Directions to where they live (graph.md "Directions").
                        TextButton(onClick = { mapsNote = maps.directions(mapPersonTarget(p)) }) { Text("Directions") }
                    }
                }
                Text("Photos here", style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp))
                PhotoGrid(api, ps)
                Spacer(Modifier.padding(12.dp))
            }
        }
    }
    photoSheet?.let { selected ->
        val ps = selected.photos
        ModalBottomSheet(onDismissRequest = { photoSheet = null }) {
            val place = ps.firstOrNull { it.city.isNotBlank() }?.city.orEmpty()
            Text(listOf(place, if (ps.size == 1) "1 photo" else "${ps.size} photos").filter { it.isNotBlank() }.joinToString(" · "),
                style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
            PhotoGrid(api, ps)
            Spacer(Modifier.padding(12.dp))
        }
    }
    val s = sheet
    val d = data
    if (s != null && d != null) {
        ModalBottomSheet(onDismissRequest = { sheet = null }) {
            val people = s.people.mapNotNull { d.people[it.toString()] }
            val place = s.label.ifBlank { people.map { it.city }.distinct().singleOrNull().orEmpty() }
            val count = if (people.size == 1) "1 person" else "${people.size} people"
            Text(listOf(place, count).filter { it.isNotBlank() }.joinToString(" · "),
                style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 16.dp))
            LazyColumn(Modifier.fillMaxWidth()) {
                items(people, key = { it.id }) { p ->
                    Row(Modifier.fillMaxWidth().clickable { pendingSheet = s.people.toLongArray(); sheet = null; onOpenProfile(p.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Avatar(p.name, "", p.avatar, api, size = 36)
                        Spacer(Modifier.width(10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(listOf(p.city, p.address).filter { it.isNotBlank() }.distinct().joinToString(" · "),
                                style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        // Directions to where they live (graph.md "Directions").
                        TextButton(onClick = { mapsNote = maps.directions(mapPersonTarget(p)) }) { Text("Directions") }
                    }
                }
                item { Spacer(Modifier.padding(16.dp)) }
            }
        }
    }
}

/** The Map's compact layer toggles, with labels on focus or long press. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MapLayerToggle(label: String, checked: Boolean, loading: Boolean = false, onChange: (Boolean) -> Unit,
    content: @Composable () -> Unit) {
    val selected = MaterialTheme.colorScheme.primary
    TooltipBox(
        positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
        tooltip = { PlainTooltip { Text(label) } },
        state = rememberTooltipState(),
    ) {
        Box(contentAlignment = Alignment.Center) {
            FilledTonalIconToggleButton(
                checked = checked,
                onCheckedChange = onChange,
                modifier = Modifier.size(48.dp)
                    .then(if (checked) Modifier.border(1.5.dp, selected, CircleShape) else Modifier)
                    .semantics { contentDescription = label },
                content = content,
            )
            if (loading) CircularProgressIndicator(Modifier.size(46.dp), strokeWidth = 2.dp)
        }
    }
}

/** The map's floating controls, top to bottom: search, share, location, plus, minus. */
@Composable
fun MapControls(zoom: Double, modifier: Modifier, onSearch: () -> Unit, onMyLocation: () -> Unit, onZoom: (Int) -> Unit,
    onShare: (() -> Unit)? = null, locating: Boolean = false) {
    val state = zoomControls(zoom)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.End) {
        MapControlButton("Search places", enabled = true, onClick = onSearch) { Icon(Glyphs.Search, null, Modifier.size(22.dp)) }
        if (onShare != null) MapControlButton("Share", enabled = true, onClick = onShare) { Icon(MenuGlyphs.Share, null, Modifier.size(22.dp)) }
        val locationLabel = if (locating) "Finding current location" else "My location"
        MapControlButton(locationLabel, enabled = !locating, onClick = onMyLocation) {
            if (locating) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            else Icon(Glyphs.Place, null, Modifier.size(22.dp))
        }
        MapControlButton("Zoom in", enabled = state.canZoomIn, onClick = { onZoom(1) }) { Text("+", fontSize = 22.sp) }
        MapControlButton("Zoom out", enabled = state.canZoomOut, onClick = { onZoom(-1) }) { Text("−", fontSize = 22.sp) }
    }
}

@Composable
internal fun MapControlButton(label: String, enabled: Boolean, onClick: () -> Unit, content: @Composable () -> Unit) {
    val colors = MaterialTheme.colorScheme
    androidx.compose.material3.Surface(shape = CircleShape,
        color = colors.surface.copy(alpha = 0.88f),
        contentColor = colors.onSurface.copy(alpha = if (enabled) 1f else 0.38f), shadowElevation = 3.dp,
        modifier = Modifier.size(48.dp).semantics { contentDescription = label }) {
        Box(Modifier.fillMaxSize().clickable(enabled = enabled, onClick = onClick), contentAlignment = Alignment.Center) { content() }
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
        OutlinedTextField(value = text, onValueChange = { text = it }, singleLine = true, placeholder = { Text("City, e.g. Bratislava") },
            modifier = Modifier.fillMaxWidth())
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(enabled = text.isNotBlank(), onClick = { run { api.graphSetCity(text.trim()) } }) { Text("Set city") }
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
