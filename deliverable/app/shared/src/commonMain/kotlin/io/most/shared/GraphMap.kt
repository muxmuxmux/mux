package io.most.shared

import androidx.compose.runtime.collectAsState

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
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
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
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
    /** A city inferred from photos, not yet accepted: the face gets a dashed ring (google-photos.md). */
    val inferred: Boolean = false)

@Serializable
data class GraphMapData(
    val state: String = "off",
    val bands: Map<String, List<GraphMapCluster>> = emptyMap(),
    val people: Map<String, GraphMapPerson> = emptyMap(),
    val unplaced: List<GraphMapPerson> = emptyList(),
    val myCity: GraphCity? = null,
)

@Serializable
data class GraphMapPlace(val name: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0, val zoom: Int = 9)

suspend fun Api.graphMap(): GraphMapData = client.request("graph.map")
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
 * The world map with people's blobs of faces. [onCluster] gets a tapped blob; from person zoom a
 * tapped face goes to [onPerson]. [hideLabels] leaves out the place names.
 */
@Composable
fun WorldPeopleMap(api: Api, data: GraphMapData, camera: GeoCamera, onCamera: (GeoCamera) -> Unit, modifier: Modifier = Modifier,
    onGlide: (GeoCamera) -> Unit = onCamera, hideLabels: Boolean = false, onPerson: (Long) -> Unit = {},
    onCluster: (GraphMapCluster) -> Unit) {
    val services = rememberDeviceServices()
    val faces = remember { mutableStateMapOf<Long, ImageBitmap>() }
    val faceAsked = remember { HashSet<Long>() }
    val measurer = rememberTextMeasurer()
    val initials = remember { HashMap<String, TextLayoutResult>() }
    val tiles = remember { mutableStateMapOf<String, ImageBitmap?>() }
    val tilePx = with(LocalDensity.current) { 256.dp.toPx() }
    val density = LocalDensity.current
    val accent = MaterialTheme.colorScheme.primary
    // Clipped to its own bounds, so neither tiles nor people ever draw over the search bar.
    BoxWithConstraints(modifier.clipToBounds().background(MaterialTheme.colorScheme.surfaceVariant)) {
        val w = with(density) { maxWidth.toPx() }
        val h = with(density) { maxHeight.toPx() }
        // One projection for tiles, people and gestures (MapProjection), so they always line up.
        val proj = MapProjection(camera, tilePx.toDouble(), w.toDouble(), h.toDouble())
        val z = camera.capped().level
        val needed = proj.visibleTiles().map { (pos, t) -> t to pos }
        LaunchedEffect(needed.map { it.first }) {
            for ((t, _) in needed) {
                val key = "${t.first}/${t.second}/${t.third}"
                if (tiles.containsKey(key)) continue
                tiles[key] = null
                // A tile that fails is retried twice, then forgotten so the next move asks again
                // (graph.md "Tiles fill in while loading").
                launch {
                    var img: ImageBitmap? = null
                    for (attempt in 0 until 3) {
                        img = runCatching { services.mapTile(t.first, t.second, t.third) }.getOrNull()
                        if (img != null) break
                        kotlinx.coroutines.delay(800L * (attempt + 1))
                    }
                    if (img != null) tiles[key] = img else tiles.remove(key)
                }
            }
            // Keep memory bounded: drop far-off levels once many tiles are held.
            if (tiles.size > 300) {
                val keep = needed.map { "${it.first.first}/${it.first.second}/${it.first.third}" }.toSet()
                tiles.keys.filter { k -> k !in keep && kotlin.math.abs((k.substringBefore('/').toIntOrNull() ?: 0) - proj.tileZoom) > 2 }
                    .forEach { tiles.remove(it) }
            }
        }
        val band = mapBand(z)
        // Every cluster is a blob of all its people's faces (graph.md "Clusters are blobs of faces");
        // at person zoom, the people of one city form one blob whose faces are each that person.
        val blobs = remember(data, band) {
            val cs = data.bands[band].orEmpty()
            (if (band == "person") personBlobs(cs) else cs).sortedBy { it.people.size }
        }
        val layouts = remember(blobs, density) {
            blobs.associate { b -> val f = blobFaceDp(b.people.size) * density.density; b.key to (f to blobLayout(b.people.size, f)) }
        }
        fun screenOf(lat: Double, lon: Double): Offset = proj.point(lat, lon).let { (x, y) -> Offset(x.toFloat(), y.toFloat()) }
        // Only blobs on screen are placed and drawn; neighbours that would overlap are scaled down.
        val placed = remember(blobs, layouts, camera, w, h) {
            val list = ArrayList<GraphMapCluster>()
            val xs = ArrayList<Float>(); val ys = ArrayList<Float>(); val rs = ArrayList<Float>()
            for (b in blobs) {
                val r = layouts[b.key]?.second?.radius ?: continue
                val p = screenOf(b.lat, b.lon)
                if (p.x < -r || p.y < -r || p.x > w + r || p.y > h + r) continue
                list.add(b); xs.add(p.x); ys.add(p.y); rs.add(r)
            }
            val scales = fitBlobScales(xs.toFloatArray(), ys.toFloatArray(), rs.toFloatArray(), gap = with(density) { 6.dp.toPx() })
            PlacedBlobs(list, xs.toFloatArray(), ys.toFloatArray(), scales)
        }
        val latestPlaced = rememberUpdatedState(placed)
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
        val latest = rememberUpdatedState(proj)
        Canvas(Modifier.fillMaxSize()
            .pointerInput(blobs, band) {
                detectTapGestures(
                    onDoubleTap = { at ->
                        val p = latest.value
                        if (p.zoom < MaxZoom) onGlide(p.zoomedInAt(at.x.toDouble(), at.y.toDouble()))
                    },
                    onTap = onTap@{ tap ->
                        val pl = latestPlaced.value
                        var hit = -1
                        var best = Float.MAX_VALUE
                        for (i in pl.blobs.indices) {
                            val r = (layouts[pl.blobs[i].key]?.second?.radius ?: 0f) * pl.scales[i]
                            val d = Offset(tap.x - pl.x[i], tap.y - pl.y[i]).getDistance() - r
                            if (d < best) { best = d; hit = i }
                        }
                        if (hit < 0 || best > 14f) return@onTap
                        val b = pl.blobs[hit]
                        val (f, layout) = layouts[b.key] ?: return@onTap
                        val s = pl.scales[hit]
                        val face = if (band == "person") blobFaceAt(layout, f, (tap.x - pl.x[hit]) / s, (tap.y - pl.y[hit]) / s) else -1
                        if (face >= 0) onPerson(b.people[face]) else onCluster(b)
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
            // The blobs, smaller first so bigger ones sit on top.
            for (i in placed.blobs.indices) {
                val b = placed.blobs[i]
                val (f, layout) = layouts[b.key] ?: continue
                val s = placed.scales[i]
                val c = Offset(placed.x[i], placed.y[i])
                val face = f * s
                drawCircle(Color.Black.copy(alpha = 0.16f), layout.radius * s + 3f, c + Offset(0f, 1.5f))
                for (k in 0 until layout.size) {
                    val p = Offset(c.x + layout.x[k] * s, c.y + layout.y[k] * s)
                    if (p.x < -face || p.y < -face || p.x > this.size.width + face || p.y > this.size.height + face) continue
                    val id = b.people[k]
                    drawCircle(Color.White, face / 2 + 1.5f, p)
                    // An inferred home: a dashed ring around the face.
                    if (data.people[id.toString()]?.inferred == true) {
                        drawCircle(accent, face / 2 + 3.5f, p, style = Stroke(width = 2f,
                            pathEffect = androidx.compose.ui.graphics.PathEffect.dashPathEffect(floatArrayOf(5f, 4f))))
                    }
                    val img = faces[id]
                    if (img != null) {
                        drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                            dstOffset = IntOffset((p.x - face / 2).roundToInt(), (p.y - face / 2).roundToInt()),
                            dstSize = IntSize(face.roundToInt(), face.roundToInt()))
                    } else {
                        drawCircle(forceGroupColour(id), face / 2, p)
                        if (face >= 10f) {
                            val letter = data.people[id.toString()]?.name?.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?"
                            val t = initials.getOrPut("$letter/${face.roundToInt()}") {
                                measurer.measure(letter, TextStyle(color = Color.White, fontSize = (face * 0.45f / density.density / density.fontScale).sp,
                                    fontWeight = FontWeight.Bold))
                            }
                            drawText(t, topLeft = Offset(p.x - t.size.width / 2f, p.y - t.size.height / 2f))
                        }
                    }
                }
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

/** The Map screen (graph.md "Map"), from the rail or a profile's city. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorldMapScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit, query: String? = null,
    photosOn: Boolean = false, photoPerson: Long = 0, photoPersonName: String = "") {
    // Coming back from a profile opened here restores what the map showed: the back stack keeps this
    // screen's saved state, and forgets it when Back closes the map (views.md "Opening screens").
    var data by remember { mutableStateOf<GraphMapData?>(null) }
    var camera by rememberSaveable(stateSaver = GeoCameraSaver) { mutableStateOf<GeoCamera?>(null) }
    var sheet by remember { mutableStateOf<GraphMapCluster?>(null) }
    // The people sheet a profile was opened from, shown again on the way back.
    var pendingSheet by rememberSaveable { mutableStateOf<String?>(null) }
    var searchOpen by rememberSaveable { mutableStateOf(false) }
    var searchText by rememberSaveable { mutableStateOf("") }
    var askCity by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var mapSize by remember { mutableStateOf(IntSize.Zero) }
    // The Photos layer (google-photos.md "Photos on the Map"): on, its person filter and time range.
    var photosLayer by rememberSaveable { mutableStateOf(photosOn) }
    var photoFilter by rememberSaveable { mutableStateOf(photoPerson) }
    var photoRange by rememberSaveable { mutableStateOf(0) }
    var photoSheet by remember { mutableStateOf<List<GPhotosPersonPhoto>?>(null) }
    val mapPhotos by androidx.compose.runtime.produceState(emptyList<GPhotosPersonPhoto>(), photosLayer, photoFilter, photoRange) {
        value = if (!photosLayer) emptyList() else runCatching {
            val back = PhotoRanges[photoRange].second
            api.gphotosMapPhotos(photoFilter, if (back == 0L) 0L else nowMillis() - back).photos
        }.getOrDefault(emptyList())
    }
    val scope = rememberCoroutineScope()
    val reducedMotion = rememberReducedMotion()
    val tilePx = with(LocalDensity.current) { 256.dp.toPx().toDouble() }
    var moving by remember { mutableStateOf<kotlinx.coroutines.Job?>(null) }
    // Glides the map to [target] over about a third of a second, or jumps with reduced motion.
    fun moveTo(target: GeoCamera) {
        val from = camera ?: return
        moving?.cancel()
        val to = target.capped()
        if (reducedMotion) { camera = to; return }
        moving = scope.launch {
            val ms = (250 + 60 * kotlin.math.abs(to.zoom - from.zoom)).coerceAtMost(700.0)
            var start = -1L
            while (true) {
                val now = androidx.compose.runtime.withFrameNanos { it }
                if (start < 0) start = now
                val t = ((now - start) / 1e6 / ms).coerceAtMost(1.0)
                camera = cameraBetween(from, to, t)
                if (t >= 1.0) break
            }
        }
    }
    val close = { onBack() }
    suspend fun reload() { data = runCatching { api.graphMap() }.getOrNull() ?: data }
    LaunchedEffect(Unit) {
        reload()
        // A profile's On the map centres on that city at city zoom.
        val focus = query?.let { q -> runCatching { api.graphMapSearch(q) }.getOrNull() }?.let { it.copy(zoom = maxOf(it.zoom, 9)) }
        if (camera == null) camera = initialCamera(data, focus).capped()
        // A people sheet that was open when a profile was opened from it comes back too.
        pendingSheet?.let { k -> sheet = data?.bands?.values?.flatten()?.firstOrNull { it.key == k }; pendingSheet = null }
    }
    PlatformBackHandler(enabled = searchOpen) { searchOpen = false }
    PlatformBackHandler(enabled = !searchOpen) { close() }
    // Share (graph.md "Sharing a picture"): the map as it is now, with the most branding.
    val shareState = remember { ShareState() }
    val live = rememberLivePositions(api)
    val shareLayer = androidx.compose.ui.graphics.rememberGraphicsLayer()
    Scaffold(topBar = {
        TopAppBar(title = { Text("Map") },
            navigationIcon = { IconButton(onClick = close) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            val d = data
            val cam = camera
            when {
                d == null || cam == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                d.state != "on" -> Text("Graph is off.", modifier = Modifier.padding(16.dp))
                else -> {
                    ShareFrame(shareState, shareLayer, Modifier.fillMaxSize()) {
                    WorldPeopleMap(api, d, cam, onCamera = { moving?.cancel(); camera = it.capped() },
                        modifier = Modifier.fillMaxSize().onSizeChanged { mapSize = it }, onGlide = { moveTo(it) },
                        hideLabels = shareState.namesHidden, onPerson = { onOpenProfile(it) }) { c ->
                        val points = c.people.mapNotNull { d.people[it.toString()] }.filter { it.lat != 0.0 || it.lon != 0.0 }.map { it.lat to it.lon }
                        when (val t = clusterTap(c.people, points, cam, tilePx, mapSize.width.toDouble(), mapSize.height.toDouble())) {
                            is ClusterTap.Person -> onOpenProfile(t.personId)
                            ClusterTap.Sheet -> sheet = c
                            is ClusterTap.Zoom -> moveTo(t.camera)
                        }
                    }
                    }
                    // The Photos layer, above the people (who stay), under the controls.
                    if (photosLayer && !shareState.framing) PhotosMapLayer(api, mapPhotos, cam) { photoSheet = it }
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
                    if (!shareState.framing && !searchOpen) Row(Modifier.align(Alignment.TopStart).padding(8.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        androidx.compose.material3.FilterChip(selected = photosLayer, onClick = { photosLayer = !photosLayer },
                            label = { Text("Photos") })
                        if (photosLayer && photoFilter != 0L) {
                            androidx.compose.material3.FilterChip(selected = true, onClick = { photoFilter = 0L },
                                label = { Text("Photos with ${photoPersonName.substringBefore(' ').ifBlank { "them" }} ✕") })
                        }
                        if (photosLayer) androidx.compose.material3.FilterChip(selected = photoRange != 0,
                            onClick = { photoRange = (photoRange + 1) % PhotoRanges.size }, label = { Text(PhotoRanges[photoRange].first) })
                    }
                    // Live positions, never inside a shared picture (location-sharing.md "On the Map").
                    if (!shareState.framing) LiveRingsOverlay(api, live, cam, onPerson = { onOpenProfile(it) })
                    if (d.bands["country"].isNullOrEmpty()) {
                        Text("Nobody on the map yet: people appear here from the addresses on your phone contacts.",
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
                        onMyLocation = {
                            val c = d.myCity
                            if (c != null) moveTo(GeoCamera(c.lat, c.lon, 10)) else askCity = true
                        },
                        onZoom = { dz -> moveTo(cam.copy(zoom = cam.zoom + dz)) },
                        onShare = { searchOpen = false; shareState.start() })
                    ShareFraming(shareState, shareLayer, "most map", attribution = ShareBrand.MapAttribution, onError = { error = it })
                }
            }
        }
    }
    if (askCity) {
        androidx.compose.material3.AlertDialog(onDismissRequest = { askCity = false },
            confirmButton = { TextButton(onClick = { askCity = false }) { Text("Close") } },
            title = { Text("Set your city") },
            text = {
                Column {
                    GraphCitySection(api, null, onChanged = {
                        scope.launch {
                            reload()
                            data?.myCity?.let { c -> askCity = false; moveTo(GeoCamera(c.lat, c.lon, 10)) }
                        }
                    })
                }
            })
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
                    }
                }
                item { Spacer(Modifier.padding(16.dp)) }
            }
        }
    }
}

/** The map's floating controls, bottom right: search, my location, zoom in, zoom out, share. */
@Composable
fun MapControls(zoom: Double, modifier: Modifier, onSearch: () -> Unit, onMyLocation: () -> Unit, onZoom: (Int) -> Unit,
    onShare: (() -> Unit)? = null) {
    val state = zoomControls(zoom)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.End) {
        MapControlButton("Search places", enabled = true, onClick = onSearch) { Icon(Glyphs.Search, null, Modifier.size(22.dp)) }
        MapControlButton("My location", enabled = true, onClick = onMyLocation) { Icon(Glyphs.Place, null, Modifier.size(22.dp)) }
        MapControlButton("Zoom in", enabled = state.canZoomIn, onClick = { onZoom(1) }) { Text("+", fontSize = 22.sp) }
        MapControlButton("Zoom out", enabled = state.canZoomOut, onClick = { onZoom(-1) }) { Text("−", fontSize = 22.sp) }
        if (onShare != null) MapControlButton("Share", enabled = true, onClick = onShare) { Icon(MenuGlyphs.Share, null, Modifier.size(22.dp)) }
    }
}

@Composable
internal fun MapControlButton(label: String, enabled: Boolean, onClick: () -> Unit, content: @Composable () -> Unit) {
    androidx.compose.material3.Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surface.copy(alpha = 0.88f),
        contentColor = MaterialTheme.colorScheme.onSurface.copy(alpha = if (enabled) 1f else 0.38f), shadowElevation = 3.dp,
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
class PlacedBlobs(val blobs: List<GraphMapCluster>, val x: FloatArray, val y: FloatArray, val scales: FloatArray)

/** A face's cut-round picture size, in pixels. */
private const val FacePx = 80

/** At most this many cut faces are kept; those off screen go first. */
private const val MaxFaces = 900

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
