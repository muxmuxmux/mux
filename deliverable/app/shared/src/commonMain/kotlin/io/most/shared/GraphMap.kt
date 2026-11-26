package io.most.shared

import androidx.compose.runtime.collectAsState

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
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
 * The world map with people's blobs of faces and, under them, the photos (graph.md "Layers").
 * [onCluster] gets a tapped blob; from person zoom a tapped face goes to [onPerson]. A blob that
 * carries photos, or its badge, goes to [onCombined]; a group of photos on its own to [onPhotos].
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
    val measurer = rememberTextMeasurer()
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
        // Every cluster is a blob of all its people's faces (graph.md "Clusters are blobs of faces");
        // at person zoom, the people of one city form one blob, and an exact home is a pin.
        val blobs = remember(data, band, exactHomes) {
            val cs = data.bands[band].orEmpty()
            (if (band == "person") personBlobs(cs, data.people, exactHomes) else cs).sortedBy { it.people.size }
        }
        val layouts = remember(blobs, density) {
            blobs.associate { b -> val f = blobFaceDp(b.people.size) * density.density; b.key to (f to blobLayout(b.people.size, f)) }
        }
        val tail = with(density) { 7.dp.toPx() }
        fun screenOf(lat: Double, lon: Double): Offset = proj.point(lat, lon).let { (x, y) -> Offset(x.toFloat(), y.toFloat()) }
        // Only blobs on screen are placed and drawn. Zoomed out, neighbours that would overlap are
        // scaled down; at person zoom, pins and blobs at one spot fan out instead (graph.md "Layers").
        val placed = remember(blobs, layouts, camera, w, h) {
            val list = ArrayList<GraphMapCluster>()
            val xs = ArrayList<Float>(); val ys = ArrayList<Float>(); val rs = ArrayList<Float>()
            val axs = ArrayList<Float>(); val ays = ArrayList<Float>()
            for (b in blobs) {
                val r = layouts[b.key]?.second?.radius ?: continue
                val a = screenOf(b.lat, b.lon)
                // A pin's face sits above its point, the pointer's tip on the address.
                val p = if (b.isPin()) Offset(a.x, a.y - r - tail) else a
                if (p.x < -r || p.y < -r || p.x > w + r || p.y > h + r + tail) continue
                list.add(b); xs.add(p.x); ys.add(p.y); rs.add(r); axs.add(a.x); ays.add(a.y)
            }
            val gap = with(density) { 6.dp.toPx() }
            if (band == "person") {
                val (fx, fy) = fanOut(xs.toFloatArray(), ys.toFloatArray(), rs.toFloatArray(), gap)
                PlacedBlobs(list, fx, fy, FloatArray(list.size) { 1f }, axs.toFloatArray(), ays.toFloatArray())
            } else {
                val scales = fitBlobScales(xs.toFloatArray(), ys.toFloatArray(), rs.toFloatArray(), gap = gap)
                PlacedBlobs(list, xs.toFloatArray(), ys.toFloatArray(), scales, axs.toFloatArray(), ays.toFloatArray())
            }
        }
        // The photos on screen, merged with the people: those on a blob join it as its badge, the
        // rest group by screen cell, and from the spread zoom small groups open up.
        val thumbPx = with(density) { photoThumbDp(camera.zoom).dp.toPx() }
        val merged = remember(photos, placed, camera, w, h) {
            val idx = ArrayList<Int>(); val px = ArrayList<Float>(); val py = ArrayList<Float>(); val counts = ArrayList<Int>()
            for ((i, ph) in photos.withIndex()) {
                val s = screenOf(ph.lat, ph.lon)
                if (s.x < -thumbPx || s.y < -thumbPx || s.x > w + thumbPx || s.y > h + thumbPx) continue
                idx.add(i); px.add(s.x); py.add(s.y); counts.add(ph.count.coerceAtLeast(1))
            }
            val sb = placed.blobs.indices.map { i -> ScreenBlob(placed.x[i], placed.y[i], (layouts[placed.blobs[i].key]?.second?.radius ?: 0f) * placed.scales[i]) }
            val m = mergePhotos(sb, px.toFloatArray(), py.toFloatArray(), thumbPx, thumbPx * 1.3f, spread = camera.zoom >= PhotoSpreadZoom,
                counts = counts.toIntArray())
            // Back to indices into [photos].
            MergedPhotos(m.attached.map { l -> l.map { idx[it] } }, m.groups.map { g -> g.copy(members = g.members.map { idx[it] }) })
        }
        val latestPlaced = rememberUpdatedState(placed)
        val latestMerged = rememberUpdatedState(merged)
        // Faces are loaded for blobs on screen, cut round once and kept while the map is open.
        val wanted = remember(placed) { placed.blobs.flatMap { it.people }.toSet() }
        LaunchedEffect(wanted) {
            val batch = HashMap<Long, ImageBitmap>()
            for (id in wanted) {
                if (id in faces || !faceAsked.add(id)) continue
                val avatar = data.people[id.toString()]?.avatar.orEmpty()
                if (avatar.isBlank()) continue
                avatarBitmap(api, avatar, 96)?.let { roundFace(it, FacePx) }?.let { batch[id] = it }
                if (batch.size >= 24) { faces.putAll(batch); batch.clear() }
            }
            faces.putAll(batch)
            // Keep memory bounded: forget faces far off screen once many are held.
            if (faces.size > MaxFaces) faces.keys.filter { it !in wanted }.take(faces.size - MaxFaces).forEach { faces.remove(it); faceAsked.remove(it) }
        }
        // A cover per photo group and per badge: the newest photo on the phone, cut to a rounded square once.
        val covers = remember(merged) {
            (merged.groups.map { it.members } + merged.attached.filter { it.isNotEmpty() })
                .mapNotNull { m -> m.firstNotNullOfOrNull { photos.getOrNull(it)?.uri?.takeIf { u -> u.isNotBlank() } } }.toSet()
        }
        LaunchedEffect(covers) {
            for (uri in covers) {
                if (uri in thumbs || !thumbAsked.add(uri)) continue
                avatarBitmap(api, "mxc://most.local/$uri", 144)?.let { roundedThumb(it, ThumbPx) }?.let { thumbs[uri] = it }
            }
            if (thumbs.size > MaxThumbs) thumbs.keys.filter { it !in covers }.take(thumbs.size - MaxThumbs).forEach { thumbs.remove(it); thumbAsked.remove(it) }
        }
        fun coverOf(members: List<Int>): ImageBitmap? = members.firstNotNullOfOrNull { photos.getOrNull(it)?.uri?.takeIf { u -> u.isNotBlank() } }?.let { thumbs[it] }
        val badgeHalf = with(density) { 12.dp.toPx() }
        val latest = rememberUpdatedState(proj)
        Canvas(Modifier.fillMaxSize()
            .pointerInput(blobs, band, photos) {
                detectTapGestures(
                    onDoubleTap = { at ->
                        val p = latest.value
                        if (p.zoom < MaxZoom) onGlide(p.zoomedInAt(at.x.toDouble(), at.y.toDouble()))
                    },
                    onTap = onTap@{ tap ->
                        val pl = latestPlaced.value
                        val mg = latestMerged.value
                        fun photosOf(m: List<Int>) = m.mapNotNull { photos.getOrNull(it) }
                        // People are on top, so they are hit first: a badge, then a blob.
                        for (i in pl.blobs.indices.reversed()) {
                            val att = mg.attached.getOrNull(i).orEmpty()
                            if (att.isEmpty()) continue
                            val r = (layouts[pl.blobs[i].key]?.second?.radius ?: 0f) * pl.scales[i]
                            val (bx, by) = photoBadgeCenter(pl.x[i], pl.y[i], r)
                            if (Offset(tap.x - bx, tap.y - by).getDistance() <= badgeHalf + 6f) { onCombined(pl.blobs[i], photosOf(att)); return@onTap }
                        }
                        var hit = -1
                        var best = Float.MAX_VALUE
                        for (i in pl.blobs.indices) {
                            val r = (layouts[pl.blobs[i].key]?.second?.radius ?: 0f) * pl.scales[i]
                            val d = Offset(tap.x - pl.x[i], tap.y - pl.y[i]).getDistance() - r
                            if (d < best) { best = d; hit = i }
                        }
                        if (hit >= 0 && best <= 14f) {
                            val b = pl.blobs[hit]
                            val (f, layout) = layouts[b.key] ?: return@onTap
                            val s = pl.scales[hit]
                            val face = if (band == "person") blobFaceAt(layout, f, (tap.x - pl.x[hit]) / s, (tap.y - pl.y[hit]) / s) else -1
                            val att = mg.attached.getOrNull(hit).orEmpty()
                            when {
                                face >= 0 -> onPerson(b.people[face])
                                att.isNotEmpty() -> onCombined(b, photosOf(att))
                                else -> onCluster(b)
                            }
                            return@onTap
                        }
                        // Then the photos on their own.
                        val g = mg.groups.minByOrNull { Offset(tap.x - it.x, tap.y - it.y).getDistance() } ?: return@onTap
                        if (Offset(tap.x - g.x, tap.y - g.y).getDistance() <= thumbPx / 2 + 10f) onPhotos(photosOf(g.members))
                    },
                )
            }
            .pointerInput(Unit) {
                // Pinch zooms smoothly around the fingers, by any fraction of a level.
                detectTransformGestures { centroid, pan, zoomBy, _ ->
                    val p = latest.value
                    val panned = MapProjection(p.moved(pan.x.toDouble(), pan.y.toDouble()), p.tilePx, p.width, p.height)
                    val dz = if (zoomBy > 0f && zoomBy != 1f) ln(zoomBy.toDouble()) / ln(2.0) else 0.0
                    onCamera(if (dz == 0.0) panned.moved(0.0, 0.0) else panned.zoomedAround(centroid.x.toDouble(), centroid.y.toDouble(), dz))
                }
            }) {
            // Bottom to top (graph.md "Drawing order"): tiles, photos, people. Live rings are drawn
            // over this canvas by their own overlay.
            for (layer in MapLayerOrder) when (layer) {
                MapLayer.Tiles -> drawTiles(needed, proj, tiles)
                MapLayer.Photos -> {
                    val alpha = photoAlpha(camera.zoom)
                    val corner = thumbPx * 0.22f
                    val sz = androidx.compose.ui.geometry.Size(thumbPx, thumbPx)
                    val cr = androidx.compose.ui.geometry.CornerRadius(corner, corner)
                    for (g in merged.groups) {
                        val tl = Offset(g.x - thumbPx / 2, g.y - thumbPx / 2)
                        // A subtle shadow and a hairline edge in the surface colour, never a hard outline.
                        drawRoundRect(Color.Black.copy(alpha = 0.14f * alpha), tl + Offset(0f, 1.5f), sz, cr)
                        // A group of several shows a second card behind it: a stack.
                        if (g.count > 1) drawRoundRect(surface.copy(alpha = 0.85f * alpha), tl + Offset(3f, -3f), sz, cr)
                        val img = coverOf(g.members)
                        if (img != null) drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                            dstOffset = IntOffset(tl.x.roundToInt(), tl.y.roundToInt()), dstSize = IntSize(thumbPx.roundToInt(), thumbPx.roundToInt()), alpha = alpha)
                        else drawRoundRect(placeholder.copy(alpha = alpha), tl, sz, cr)
                        drawRoundRect(surface.copy(alpha = 0.7f * alpha), tl, sz, cr, style = Stroke(width = 1f))
                        if (g.count > 1) {
                            val t = measurer.measure("${g.count}", TextStyle(color = Color.White, fontSize = 9.sp, fontWeight = FontWeight.Bold))
                            val pad = 3f
                            val bx = tl.x + thumbPx - t.size.width - pad * 2
                            val by = tl.y + thumbPx - t.size.height
                            drawRoundRect(Color.Black.copy(alpha = 0.55f), Offset(bx, by),
                                androidx.compose.ui.geometry.Size(t.size.width + pad * 2, t.size.height.toFloat()), cr)
                            drawText(t, topLeft = Offset(bx + pad, by))
                        }
                    }
                }
                MapLayer.People -> {
                    val a = fade.value
                    // The blobs, smaller first so bigger ones sit on top.
                    for (i in placed.blobs.indices) {
                        val b = placed.blobs[i]
                        val (f, layout) = layouts[b.key] ?: continue
                        val s = placed.scales[i]
                        val c = Offset(placed.x[i], placed.y[i])
                        val anchor = Offset(placed.ax[i], placed.ay[i])
                        val face = f * s
                        val pin = b.isPin()
                        val bottom = Offset(c.x, c.y + layout.radius * s)
                        // Fanned out away from its spot: a thin line back to the true point.
                        val from = if (pin) bottom else c
                        if ((anchor - from).getDistance() > (if (pin) tail + 2f else 4f)) {
                            drawLine(onSurface.copy(alpha = 0.45f * a), from, anchor, strokeWidth = 1.5f)
                            drawCircle(onSurface.copy(alpha = 0.6f * a), 2.5f, anchor)
                        }
                        drawCircle(Color.Black.copy(alpha = 0.16f * a), layout.radius * s + 3f, c + Offset(0f, 1.5f))
                        if (pin) {
                            // A pin: a short white pointer under the face whose tip is the address.
                            val baseY = c.y + layout.radius * s - 2f
                            val tipAt = if ((anchor - bottom).getDistance() <= tail + 2f) anchor else Offset(c.x, baseY + tail)
                            val path = androidx.compose.ui.graphics.Path().apply {
                                moveTo(c.x - face * 0.22f, baseY); lineTo(c.x + face * 0.22f, baseY); lineTo(tipAt.x, tipAt.y); close()
                            }
                            drawPath(path, Color.White.copy(alpha = a))
                        }
                        for (k in 0 until layout.size) {
                            val p = Offset(c.x + layout.x[k] * s, c.y + layout.y[k] * s)
                            if (p.x < -face || p.y < -face || p.x > this.size.width + face || p.y > this.size.height + face) continue
                            val id = b.people[k]
                            // Styled by how certain the place is (graph.md "Where people live"): a
                            // guess is faded inside a wide, soft halo; a likely place has a dashed ring.
                            val style = faceStyle(data.people[id.toString()]?.tier)
                            val fa = a * style.alpha
                            if (style.halo) {
                                drawCircle(androidx.compose.ui.graphics.Brush.radialGradient(
                                    listOf(accent.copy(alpha = 0.35f * a), accent.copy(alpha = 0f)), center = p, radius = face * 1.1f),
                                    face * 1.1f, p)
                            }
                            drawCircle(Color.White.copy(alpha = fa), face / 2 + 1.5f, p)
                            if (style.dashed) {
                                drawCircle(accent.copy(alpha = a), face / 2 + 3.5f, p, style = Stroke(width = 2f,
                                    pathEffect = androidx.compose.ui.graphics.PathEffect.dashPathEffect(floatArrayOf(5f, 4f))))
                            }
                            val img = faces[id]
                            if (img != null) {
                                drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                                    dstOffset = IntOffset((p.x - face / 2).roundToInt(), (p.y - face / 2).roundToInt()),
                                    dstSize = IntSize(face.roundToInt(), face.roundToInt()), alpha = fa)
                            } else {
                                drawCircle(forceGroupColour(id).copy(alpha = fa), face / 2, p)
                                if (face >= 10f) {
                                    val letter = avatarLetter(data.people[id.toString()]?.name.orEmpty())
                                    val t = initials.getOrPut("$letter/${face.roundToInt()}") {
                                        val em = if (letter.length > 1) 0.26f else 0.45f
                                        measurer.measure(letter, TextStyle(color = Color.White, fontSize = (face * em / density.density / density.fontScale).sp,
                                            fontWeight = FontWeight.Bold))
                                    }
                                    drawText(t, topLeft = Offset(p.x - t.size.width / 2f, p.y - t.size.height / 2f), alpha = fa)
                                }
                            }
                        }
                        // A combined cluster: the photo-stack badge at the blob's lower right.
                        val att = merged.attached.getOrNull(i).orEmpty()
                        if (att.isNotEmpty()) drawPhotoBadge(photoBadgeCenter(c.x, c.y, layout.radius * s), badgeHalf, att.sumOf { photos.getOrNull(it)?.count ?: 1 },
                            coverOf(att), surface, onSurface, placeholder, measurer, a)
                    }
                }
                MapLayer.Live -> {}
            }
        }
        // Place names under the blobs while few are on screen (not at person zoom, nor when hidden).
        if (band != "person" && !hideLabels && placed.blobs.size <= 40) {
            for (i in placed.blobs.indices) {
                val b = placed.blobs[i]
                val r = (layouts[b.key]?.second?.radius ?: 0f) * placed.scales[i]
                androidx.compose.runtime.key(b.key) {
                    Text(b.label, fontSize = 10.sp, color = Color.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.offset { IntOffset((placed.x[i] - r).roundToInt(), (placed.y[i] + r + 2f).roundToInt()) }
                            .background(Color.White.copy(alpha = 0.75f)).padding(horizontal = 3.dp))
                }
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

/** A blob's photo-stack badge: a small stack of cards topped by the newest photo, and "📷 34". */
private fun androidx.compose.ui.graphics.drawscope.DrawScope.drawPhotoBadge(at: Pair<Float, Float>, half: Float, count: Int, cover: ImageBitmap?,
    surface: Color, onSurface: Color, placeholder: Color, measurer: androidx.compose.ui.text.TextMeasurer, alpha: Float) {
    val (cx, cy) = at
    val card = half * 1.5f
    val tl = Offset(cx - card / 2, cy - card / 2)
    val sz = androidx.compose.ui.geometry.Size(card, card)
    val cr = androidx.compose.ui.geometry.CornerRadius(card * 0.22f, card * 0.22f)
    drawRoundRect(Color.Black.copy(alpha = 0.16f * alpha), tl + Offset(0f, 1.5f), sz, cr)
    drawRoundRect(surface.copy(alpha = 0.9f * alpha), tl + Offset(3f, -3f), sz, cr)
    if (cover != null) drawImage(cover, srcOffset = IntOffset.Zero, srcSize = IntSize(cover.width, cover.height),
        dstOffset = IntOffset(tl.x.roundToInt(), tl.y.roundToInt()), dstSize = IntSize(card.roundToInt(), card.roundToInt()), alpha = alpha)
    else drawRoundRect(placeholder.copy(alpha = alpha), tl, sz, cr)
    drawRoundRect(surface.copy(alpha = 0.8f * alpha), tl, sz, cr, style = Stroke(width = 1f))
    val t = measurer.measure(photoBadgeText(count), TextStyle(color = onSurface, fontSize = 9.sp, fontWeight = FontWeight.Medium))
    val pad = 4f
    val pw = t.size.width + pad * 2
    val ph = t.size.height.toFloat()
    val pl = Offset(cx - pw / 2 + card * 0.35f, cy + card / 2 - ph * 0.45f)
    drawRoundRect(surface.copy(alpha = 0.95f * alpha), pl, androidx.compose.ui.geometry.Size(pw, ph), androidx.compose.ui.geometry.CornerRadius(ph / 2, ph / 2))
    drawText(t, topLeft = Offset(pl.x + pad, pl.y), alpha = alpha)
}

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
    var pendingSheet by rememberSaveable { mutableStateOf<String?>(null) }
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
    var photoSheet by remember { mutableStateOf<List<GPhotosPersonPhoto>?>(null) }
    // A combined cluster's sheet.
    // A tapped person's card, with Directions (graph.md "Directions"), and what the maps app said.
    var personCard by remember { mutableStateOf<MapPersonCard?>(null) }
    var mapsNote by remember { mutableStateOf<String?>(null) }
    val maps = rememberMapsOpener()
    var combined by remember { mutableStateOf<Pair<GraphMapCluster, List<GPhotosPersonPhoto>>?>(null) }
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
    fun openPhotos(cells: List<GPhotosMapCell>, then: (List<GPhotosPersonPhoto>) -> Unit) {
        val q = photoQuery ?: return
        scope.launch {
            try { then(api.gphotosCellPhotos(q.personId, q.since, cells)) }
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
            pendingSheet?.let { k -> sheet = data?.bands?.values?.flatten()?.firstOrNull { it.key == k }; pendingSheet = null }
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
    combined?.let { (c, ps) ->
        val d2 = data
        ModalBottomSheet(onDismissRequest = { combined = null }) {
            val people = c.people.mapNotNull { d2?.people?.get(it.toString()) }
            val place = c.label.takeIf { it.isNotBlank() && !c.isPin() } ?: people.firstOrNull()?.city.orEmpty()
            Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(combinedSheetTitle(place, people.size, ps.size), style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                    val cam = camera
                    if (cam != null && zoomControls(cam.zoom).canZoomIn) TextButton(onClick = {
                        combined = null
                        val points = people.filter { it.lat != 0.0 || it.lon != 0.0 }.map { it.mapPoint(true) }
                        when (val t = clusterTap(c.people, points, cam, tilePx, mapSize.width.toDouble(), mapSize.height.toDouble())) {
                            is ClusterTap.Zoom -> moveTo(t.camera)
                            is ClusterTap.Person -> moveTo(cam.copy(lat = c.lat, lng = c.lon, zoom = maxOf(cam.zoom + 1, PersonZoom.toDouble())))
                            ClusterTap.Sheet -> {}
                        }
                    }) { Text("Zoom in") }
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
    photoSheet?.let { ps ->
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
            Text("${s.label} · ${people.size}", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 16.dp))
            LazyColumn(Modifier.fillMaxWidth()) {
                items(people, key = { it.id }) { p ->
                    Row(Modifier.fillMaxWidth().clickable { pendingSheet = s.key; sheet = null; onOpenProfile(p.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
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

/** The blobs on screen, their centres and their scales. */
class PlacedBlobs(val blobs: List<GraphMapCluster>, val x: FloatArray, val y: FloatArray, val scales: FloatArray,
    /** Each blob's true point; differs from its centre for a pin or a blob that fanned out. */
    val ax: FloatArray = x, val ay: FloatArray = y)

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
