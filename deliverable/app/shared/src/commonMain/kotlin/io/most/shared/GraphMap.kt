package io.most.shared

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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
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
    val address: String = "", val why: List<GraphEvidence> = emptyList())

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

/**
 * What the Map screen was showing, kept while the app runs so coming back from a profile opened on
 * the map restores it (graph.md "Map": returning keeps your place). Cleared when the map is closed.
 */
object GraphMapMemory {
    var query: String? = null
    var camera: GeoCamera? = null
    var searchOpen: Boolean = false
    var searchText: String = ""
    var sheetKey: String? = null

    fun clear() { query = null; camera = null; searchOpen = false; searchText = ""; sheetKey = null }
}

/**
 * The world map with people's bubbles. [onCluster] gets a tapped bubble; at person zoom each person
 * is their picture.
 */
@Composable
fun WorldPeopleMap(api: Api, data: GraphMapData, camera: GeoCamera, onCamera: (GeoCamera) -> Unit, modifier: Modifier = Modifier,
    onGlide: (GeoCamera) -> Unit = onCamera, onCluster: (GraphMapCluster) -> Unit) {
    val services = rememberDeviceServices()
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
        val clusters = data.bands[band].orEmpty()
        fun screenOf(lat: Double, lon: Double): Offset = proj.point(lat, lon).let { (x, y) -> Offset(x.toFloat(), y.toFloat()) }
        // People sharing a city at person zoom are spread on a small circle.
        val positions = remember(clusters, z, camera, w, h) {
            val byCity = clusters.groupBy { "${(it.lat * 1000).roundToInt()},${(it.lon * 1000).roundToInt()}" }
            val out = HashMap<String, Offset>()
            for ((_, list) in byCity) {
                list.forEachIndexed { i, c ->
                    val base = screenOf(c.lat, c.lon)
                    out[c.key] = if (band != "person" || list.size == 1) base else {
                        val a = 2 * PI * i / list.size
                        val r = with(density) { (18 + 4 * list.size).coerceAtMost(60).dp.toPx() }
                        Offset(base.x + (r * cos(a)).toFloat(), base.y + (r * sin(a)).toFloat())
                    }
                }
            }
            out
        }
        val maxCount = max(1, clusters.maxOfOrNull { it.count } ?: 1)
        fun radius(c: GraphMapCluster) = with(density) { ringRadius(c.people.size.coerceAtMost(RingMax)).dp.toPx() + RingAvatar.dp.toPx() / 2 }
        val latest = rememberUpdatedState(proj)
        val visible = clusters.filter { c -> positions[c.key]?.let { it.x > -60 && it.y > -60 && it.x < w + 60 && it.y < h + 60 } == true }
        Canvas(Modifier.fillMaxSize()
            .pointerInput(clusters, band) {
                detectTapGestures(
                    onDoubleTap = { at ->
                        val p = latest.value
                        if (p.zoom < MaxZoom) onGlide(p.zoomedInAt(at.x.toDouble(), at.y.toDouble()))
                    },
                    onTap = { tap ->
                        val hit = visible.minByOrNull { (positions[it.key]!! - tap).getDistance() }
                        if (hit != null && (positions[hit.key]!! - tap).getDistance() <= radius(hit) + 14) onCluster(hit)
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
        }
        // Each cluster is its people's pictures in a ring (graph.md "Clusters are pictures"); only
        // on-screen clusters are drawn, at most 160 pictures at once, and AvatarCache keeps the bitmaps.
        var budget = 160
        for (c in visible) {
            if (budget <= 0) break
            val p = positions[c.key] ?: continue
            val shown = if (c.people.size <= RingMax) c.people else c.people.take(RingMax - 1)
            budget -= shown.size + 1
            androidx.compose.runtime.key(c.key) {
                ClusterRing(api, data, c, shown, c.people.size - shown.size, p, labelled = band != "person" && visible.size <= 40) { onCluster(c) }
            }
        }
        Text("© OpenStreetMap contributors", fontSize = 9.sp, color = Color.Black,
            modifier = Modifier.align(Alignment.BottomEnd).background(Color.White.copy(alpha = 0.7f)).padding(horizontal = 3.dp))
    }
}

/** The Map screen (graph.md "Map"), from the rail or a profile's city. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorldMapScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit, query: String? = null) {
    // Coming back from a profile opened here restores what the map showed (GraphMapMemory).
    val remembered = GraphMapMemory.takeIf { it.camera != null && it.query == query }
    var data by remember { mutableStateOf<GraphMapData?>(null) }
    var camera by remember { mutableStateOf(remembered?.camera) }
    var sheet by remember { mutableStateOf<GraphMapCluster?>(null) }
    var pendingSheet by remember { mutableStateOf(remembered?.sheetKey) }
    var searchOpen by remember { mutableStateOf(remembered?.searchOpen ?: false) }
    var searchText by remember { mutableStateOf(remembered?.searchText ?: "") }
    var askCity by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var mapSize by remember { mutableStateOf(IntSize.Zero) }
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
    // Remember what the map shows for the way back from a profile.
    LaunchedEffect(camera, searchOpen, searchText, sheet) {
        GraphMapMemory.query = query
        GraphMapMemory.camera = camera
        GraphMapMemory.searchOpen = searchOpen
        GraphMapMemory.searchText = searchText
        GraphMapMemory.sheetKey = sheet?.key
    }
    val close = { GraphMapMemory.clear(); onBack() }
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
                        modifier = Modifier.fillMaxSize().onSizeChanged { mapSize = it }, onGlide = { moveTo(it) }) { c ->
                        val points = c.people.mapNotNull { d.people[it.toString()] }.filter { it.lat != 0.0 || it.lon != 0.0 }.map { it.lat to it.lon }
                        when (val t = clusterTap(c.people, points, cam, tilePx, mapSize.width.toDouble(), mapSize.height.toDouble())) {
                            is ClusterTap.Person -> onOpenProfile(t.personId)
                            ClusterTap.Sheet -> sheet = c
                            is ClusterTap.Zoom -> moveTo(t.camera)
                        }
                    }
                    }
                    if (d.bands["country"].isNullOrEmpty()) {
                        Text("Nobody on the map yet: people appear here from the addresses on your phone contacts.",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.align(Alignment.TopCenter).padding(12.dp)
                                .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.85f), RoundedCornerShape(8.dp)).padding(8.dp))
                    }
                    // The place search, only while open (graph.md "Floating controls").
                    if (searchOpen) {
                        Column(Modifier.align(Alignment.TopCenter).fillMaxWidth().padding(8.dp)
                            .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(12.dp)).padding(4.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                IconButton(onClick = { searchOpen = false }) {
                                    Icon(Glyphs.Back, contentDescription = "Close search", modifier = Modifier.size(22.dp))
                                }
                                OutlinedTextField(value = searchText, onValueChange = { searchText = it }, singleLine = true,
                                    modifier = Modifier.weight(1f), placeholder = { Text("City, region or country") })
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
                    MapControls(cam.zoom, Modifier.align(Alignment.BottomEnd).padding(12.dp),
                        onSearch = { searchOpen = true; error = null },
                        onMyLocation = {
                            val c = d.myCity
                            if (c != null) moveTo(GeoCamera(c.lat, c.lon, 10)) else askCity = true
                        },
                        onZoom = { dz -> moveTo(cam.copy(zoom = cam.zoom + dz)) },
                        onShare = { shareState.open = true })
                }
            }
        }
    }
    ShareStep(shareState, shareLayer, "most map", onError = { error = it })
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
    val s = sheet
    val d = data
    if (s != null && d != null) {
        ModalBottomSheet(onDismissRequest = { sheet = null }) {
            val people = s.people.mapNotNull { d.people[it.toString()] }
            Text("${s.label} · ${people.size}", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 16.dp))
            LazyColumn(Modifier.fillMaxWidth()) {
                items(people, key = { it.id }) { p ->
                    Row(Modifier.fillMaxWidth().clickable { sheet = null; onOpenProfile(p.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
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

/** At most this many circles in a ring: 7 pictures and "+N" beyond 8 people. */
const val RingMax = 8
private const val RingAvatar = 30

/** The ring's radius in dp for n pictures, so neighbours just touch; 0 for one. */
private fun ringRadius(n: Int): Float = when {
    n <= 1 -> 0f
    n == 2 -> RingAvatar * 0.55f
    else -> (RingAvatar * n / (2 * PI)).toFloat().coerceAtLeast(RingAvatar * 0.62f)
}

/** One cluster: its people's pictures in a ring around [at], with "+N" for the rest. */
@Composable
private fun ClusterRing(api: Api, data: GraphMapData, c: GraphMapCluster, shown: List<Long>, more: Int, at: Offset, labelled: Boolean,
    onTap: () -> Unit) {
    val density = LocalDensity.current
    val slots = shown.size + if (more > 0) 1 else 0
    val r = ringRadius(slots)
    val box = (2 * r + RingAvatar).dp
    val half = with(density) { box.toPx() / 2 }
    Column(Modifier.offset { IntOffset((at.x - half).roundToInt(), (at.y - half).roundToInt()) }.width(maxOf(box, 80.dp)),
        horizontalAlignment = Alignment.Start) {
        Box(Modifier.size(box).clickable(onClick = onTap)) {
            for (i in 0 until slots) {
                // Pictures run clockwise from the top; with "+N" the ring is turned so "+N" sits at
                // the bottom (graph.md "Clusters are pictures").
                val start = if (more > 0) PI / 2 - 2 * PI * (slots - 1) / slots else -PI / 2
                val a = start + 2 * PI * i / slots
                val x = (r + r * cos(a)).dp
                val y = (r + r * sin(a)).dp
                Box(Modifier.offset(x, y).size(RingAvatar.dp).clip(CircleShape).background(Color.White).padding(1.5.dp)) {
                    if (i < shown.size) {
                        val p = data.people[shown[i].toString()]
                        Avatar(p?.name ?: "?", "", p?.avatar ?: "", api, size = RingAvatar - 3)
                    } else {
                        Box(Modifier.fillMaxSize().clip(CircleShape).background(MaterialTheme.colorScheme.primary), contentAlignment = Alignment.Center) {
                            Text("+$more", color = Color.White, fontSize = 10.sp, maxLines = 1)
                        }
                    }
                }
            }
        }
        if (labelled) Text(c.label, fontSize = 10.sp, color = Color.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.background(Color.White.copy(alpha = 0.75f)).padding(horizontal = 3.dp))
    }
}
