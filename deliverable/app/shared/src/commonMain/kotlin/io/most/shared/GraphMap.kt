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
data class GraphMapPerson(val id: Long = 0, val name: String = "", val avatar: String = "", val city: String = "", val country: String = "",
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

private fun wx(lng: Double) = (lng + 180.0) / 360.0
private fun wy(lat: Double): Double {
    val r = lat.coerceIn(-85.05, 85.05) * PI / 180.0
    return (1.0 - ln(tan(r) + 1.0 / cos(r)) / PI) / 2.0
}
private fun lngAt(x: Double) = x * 360.0 - 180.0
private fun latAt(y: Double) = atan(sinh(PI * (1 - 2 * y))) * 180.0 / PI

/** The grouping for a zoom (graph.md "Clusters by zoom"). */
fun mapBand(zoom: Int): String = when {
    zoom <= 3 -> "country"
    zoom <= 6 -> "region"
    zoom <= 10 -> "city"
    else -> "person"
}

const val WorldMinZoom = 1

/** Where the map opens: the user's city, a given place, or the world. */
fun initialCamera(data: GraphMapData?, focus: GraphMapPlace?): MapCamera = when {
    focus != null -> MapCamera(focus.lat, focus.lon, focus.zoom)
    data?.myCity != null -> MapCamera(data.myCity.lat, data.myCity.lon, 4)
    else -> MapCamera(35.0, 10.0, 2)
}

/**
 * The world map with people's bubbles. [onCluster] gets a tapped bubble; at person zoom each person
 * is their picture.
 */
@Composable
fun WorldPeopleMap(api: Api, data: GraphMapData, camera: MapCamera, onCamera: (MapCamera) -> Unit, modifier: Modifier = Modifier,
    onCluster: (GraphMapCluster) -> Unit) {
    val services = rememberDeviceServices()
    val tiles = remember { mutableStateMapOf<String, ImageBitmap?>() }
    val tilePx = with(LocalDensity.current) { 256.dp.toPx() }
    val density = LocalDensity.current
    val accent = MaterialTheme.colorScheme.primary
    BoxWithConstraints(modifier.background(MaterialTheme.colorScheme.surfaceVariant)) {
        val w = with(density) { maxWidth.toPx() }
        val h = with(density) { maxHeight.toPx() }
        val z = camera.zoom.coerceIn(WorldMinZoom, MaxZoom)
        val n = 1 shl z
        val left = wx(camera.lng) * n * tilePx - w / 2
        val top = wy(camera.lat) * n * tilePx - h / 2
        val needed = buildList {
            for (tx in floor(left / tilePx).toInt()..floor((left + w) / tilePx).toInt()) {
                for (ty in floor(top / tilePx).toInt()..floor((top + h) / tilePx).toInt()) {
                    if (ty in 0 until n) add(Triple(z, tx.mod(n), ty) to (tx to ty))
                }
            }
        }
        LaunchedEffect(needed.map { it.first }) {
            for ((t, _) in needed) {
                val key = "${t.first}/${t.second}/${t.third}"
                if (tiles.containsKey(key)) continue
                tiles[key] = null
                launch { tiles[key] = services.mapTile(t.first, t.second, t.third) }
            }
        }
        val band = mapBand(z)
        val clusters = data.bands[band].orEmpty()
        // Wrap the world horizontally: a point is drawn in the copy nearest the centre.
        fun screenOf(lat: Double, lon: Double): Offset {
            val world = n * tilePx
            var x = wx(lon) * world - left
            val cx = w / 2
            while (x - cx > world / 2) x -= world
            while (cx - x > world / 2) x += world
            return Offset(x.toFloat(), (wy(lat) * world - top).toFloat())
        }
        // People sharing a city at person zoom are spread on a small circle.
        val positions = remember(clusters, z, camera) {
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
        val latest = rememberUpdatedState(camera)
        val visible = clusters.filter { c -> positions[c.key]?.let { it.x > -60 && it.y > -60 && it.x < w + 60 && it.y < h + 60 } == true }
        Canvas(Modifier.fillMaxSize()
            .pointerInput(clusters, band) {
                detectTapGestures(
                    onDoubleTap = { at ->
                        val cam = latest.value
                        if (cam.zoom < MaxZoom) {
                            val world = (1 shl cam.zoom) * tilePx.toDouble()
                            val x = wx(cam.lng) * world + (at.x - w / 2)
                            val y = wy(cam.lat) * world + (at.y - h / 2)
                            onCamera(MapCamera(latAt((y / world).coerceIn(0.0, 1.0)), lngAt(((x / world) % 1.0 + 1.0) % 1.0), cam.zoom + 1))
                        }
                    },
                    onTap = { tap ->
                        val hit = visible.minByOrNull { (positions[it.key]!! - tap).getDistance() }
                        if (hit != null && (positions[hit.key]!! - tap).getDistance() <= radius(hit) + 14) onCluster(hit)
                    },
                )
            }
            .pointerInput(Unit) {
                var scale = 1f
                detectTransformGestures { _, pan, zoomBy, _ ->
                    val cam = latest.value
                    val world = (1 shl cam.zoom) * tilePx.toDouble()
                    val x = wx(cam.lng) * world - pan.x
                    val y = wy(cam.lat) * world - pan.y
                    scale *= zoomBy
                    var zoom = cam.zoom
                    if (scale > 1.6f && zoom < MaxZoom) { zoom++; scale = 1f }
                    if (scale < 0.6f && zoom > WorldMinZoom) { zoom--; scale = 1f }
                    onCamera(MapCamera(latAt((y / world).coerceIn(0.0, 1.0)), lngAt(((x / world) % 1.0 + 1.0) % 1.0), zoom))
                }
            }) {
            for ((t, pos) in needed) {
                val img = tiles["${t.first}/${t.second}/${t.third}"] ?: continue
                drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                    dstOffset = IntOffset((pos.first * tilePx - left).roundToInt(), (pos.second * tilePx - top).roundToInt()),
                    dstSize = IntSize(tilePx.roundToInt() + 1, tilePx.roundToInt() + 1))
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

/** The Map screen (graph.md "Map"), from the rail's Graph section or a profile's city. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorldMapScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit, query: String? = null) {
    var data by remember { mutableStateOf<GraphMapData?>(null) }
    var camera by remember { mutableStateOf<MapCamera?>(null) }
    var sheet by remember { mutableStateOf<GraphMapCluster?>(null) }
    var query by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        val d = runCatching { api.graphMap() }.getOrNull()
        data = d
        // A profile's On the map centres on that city at city zoom.
        val focus = query?.let { q -> runCatching { api.graphMapSearch(q) }.getOrNull() }?.let { it.copy(zoom = maxOf(it.zoom, 9)) }
        if (camera == null) camera = initialCamera(d, focus)
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Map") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                data?.myCity?.let { c -> TextButton(onClick = { camera = MapCamera(c.lat, c.lon, 9) }) { Text("Near me") } }
            })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true, modifier = Modifier.weight(1f),
                    placeholder = { Text("City, region or country") })
                TextButton(enabled = query.isNotBlank(), onClick = {
                    scope.launch {
                        try { val p = api.graphMapSearch(query.trim()); camera = MapCamera(p.lat, p.lon, p.zoom); error = null }
                        catch (e: Exception) { error = e.message }
                    }
                }) { Text("Go") }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            val d = data
            val cam = camera
            when {
                d == null || cam == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                d.state != "on" -> Text("Graph is off.", modifier = Modifier.padding(16.dp))
                else -> {
                    if (d.bands["country"].isNullOrEmpty()) {
                        Text("Nobody on the map yet: people appear here from the addresses on your phone contacts.",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 12.dp))
                    }
                    WorldPeopleMap(api, d, cam, onCamera = { camera = it }, modifier = Modifier.weight(1f).fillMaxWidth()) { sheet = it }
                    if (d.unplaced.isNotEmpty()) {
                        TextButton(onClick = { sheet = GraphMapCluster("unplaced", "Not on the map", count = d.unplaced.size) },
                            modifier = Modifier.padding(horizontal = 8.dp)) { Text("${d.unplaced.size} with a place the map does not know") }
                    }
                }
            }
        }
    }
    val s = sheet
    val d = data
    if (s != null && d != null) {
        ModalBottomSheet(onDismissRequest = { sheet = null }) {
            val people = if (s.key == "unplaced") d.unplaced else s.people.mapNotNull { d.people[it.toString()] }
            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(if (s.key.startsWith("person:")) people.firstOrNull()?.city ?: s.label else "${s.label} · ${people.size}",
                    style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                val cam = camera
                if (cam != null && !s.key.startsWith("person:") && s.key != "unplaced") {
                    TextButton(onClick = {
                        val next = when { s.key.startsWith("country:") -> 5; s.key.startsWith("region:") -> 8; else -> 12 }
                        camera = MapCamera(s.lat, s.lon, max(cam.zoom + 1, next))
                        sheet = null
                    }) { Text("Zoom in") }
                }
            }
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
                val a = -PI / 2 + 2 * PI * i / slots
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
