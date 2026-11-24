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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import kotlin.math.sinh
import kotlin.math.sqrt
import kotlin.math.tan

// Graph's Map and Nearby (graph.md "Map", "Nearby"). The map draws OpenStreetMap tiles like the
// location messages' map; the tile request carries only the tile's coordinates.

@Serializable
data class GraphCity(val name: String = "", val region: String = "", val country: String = "", val lat: Double = 0.0, val lon: Double = 0.0)

@Serializable
data class GraphNearbyPerson(val person: GraphPerson = GraphPerson(), val address: String = "", val city: String = "", val km: Int = 0,
    val why: List<GraphEvidence> = emptyList())

@Serializable
data class GraphNearby(
    val state: String = "off",
    val city: GraphCity? = null,
    val here: List<GraphNearbyPerson> = emptyList(),
    val near: List<GraphNearbyPerson> = emptyList(),
    val inTown: List<GraphCard> = emptyList(),
    val trips: List<GraphCard> = emptyList(),
)

suspend fun Api.graphNearby(): GraphNearby = client.request("graph.nearby")
suspend fun Api.graphSetCity(name: String): GraphNearby = client.request("graph.nearby.set", buildJsonObject { put("name", name) })
suspend fun Api.graphSetCityAt(lat: Double, lon: Double): GraphNearby =
    client.request("graph.nearby.set", buildJsonObject { put("lat", lat); put("lon", lon) })
suspend fun Api.graphClearCity(): GraphNearby = client.request("graph.nearby.set", buildJsonObject { })

private fun wx(lng: Double) = (lng + 180.0) / 360.0
private fun wy(lat: Double): Double {
    val r = lat.coerceIn(-85.05, 85.05) * PI / 180.0
    return (1.0 - ln(tan(r) + 1.0 / cos(r)) / PI) / 2.0
}
private fun lngAt(x: Double) = x * 360.0 - 180.0
private fun latAt(y: Double) = atan(sinh(PI * (1 - 2 * y))) * 180.0 / PI

/** One bubble on the people map. */
data class MapBubble(val key: String, val lat: Double, val lon: Double, val count: Int, val label: String)

/** The camera that shows every bubble. */
fun fitCamera(bubbles: List<MapBubble>): MapCamera {
    if (bubbles.isEmpty()) return MapCamera(30.0, 0.0, MinZoom)
    val xs = bubbles.map { wx(it.lon) }
    val ys = bubbles.map { wy(it.lat) }
    val span = max(xs.max() - xs.min(), ys.max() - ys.min()).coerceAtLeast(1e-6)
    // A 256-px tile world at zoom z spans 256·2^z px; leave room so the bubbles fit a ~600 px view.
    var z = MinZoom
    while (z < 11 && span * 256 * (1 shl (z + 1)) < 500) z++
    return MapCamera(latAt((ys.min() + ys.max()) / 2), lngAt((xs.min() + xs.max()) / 2), z)
}

/** The people map: tiles with a bubble per city, sized by its count (graph.md "Map"). */
@Composable
fun PeopleMap(bubbles: List<MapBubble>, services: DeviceServices, selected: String?, modifier: Modifier = Modifier,
    onSelect: (String) -> Unit) {
    var camera by remember(bubbles.map { it.key }) { mutableStateOf(fitCamera(bubbles)) }
    val tiles = remember { mutableStateMapOf<String, ImageBitmap?>() }
    val tilePx = with(LocalDensity.current) { 256.dp.toPx() }
    val accent = MaterialTheme.colorScheme.primary
    val chosen = MaterialTheme.colorScheme.tertiary
    BoxWithConstraints(modifier.background(MaterialTheme.colorScheme.surfaceVariant)) {
        val w = with(LocalDensity.current) { maxWidth.toPx() }
        val h = with(LocalDensity.current) { maxHeight.toPx() }
        val z = camera.zoom.coerceIn(MinZoom, MaxZoom)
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
        fun screenOf(b: MapBubble) = Offset((wx(b.lon) * n * tilePx - left).toFloat(), (wy(b.lat) * n * tilePx - top).toFloat())
        val maxCount = bubbles.maxOfOrNull { it.count } ?: 1
        val density = LocalDensity.current
        fun radius(b: MapBubble) = with(density) { (10 + 14 * sqrt(b.count.toDouble() / maxCount)).dp.toPx() }
        val latest = rememberUpdatedState(camera)
        Canvas(Modifier.fillMaxSize()
            .pointerInput(bubbles) {
                detectTapGestures { tap ->
                    val hit = bubbles.minByOrNull { (screenOf(it) - tap).getDistance() }
                    if (hit != null && (screenOf(hit) - tap).getDistance() <= radius(hit) + 12) onSelect(hit.key)
                }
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
                    if (scale < 0.6f && zoom > MinZoom) { zoom--; scale = 1f }
                    camera = MapCamera(latAt((y / world).coerceIn(0.0, 1.0)), lngAt(((x / world) % 1.0 + 1.0) % 1.0), zoom)
                }
            }) {
            for ((t, pos) in needed) {
                val img = tiles["${t.first}/${t.second}/${t.third}"] ?: continue
                drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                    dstOffset = IntOffset((pos.first * tilePx - left).roundToInt(), (pos.second * tilePx - top).roundToInt()),
                    dstSize = IntSize(tilePx.roundToInt() + 1, tilePx.roundToInt() + 1))
            }
            for (b in bubbles) {
                val c = screenOf(b)
                val r = radius(b)
                drawCircle((if (b.key == selected) chosen else accent).copy(alpha = 0.8f), r, c)
                drawCircle(Color.White, r, c, style = androidx.compose.ui.graphics.drawscope.Stroke(width = 2.dp.toPx()))
            }
        }
        // Counts on the bubbles.
        for (b in bubbles) {
            val c = screenOf(b)
            if (c.x < -40 || c.y < -40 || c.x > w + 40 || c.y > h + 40) continue
            val dx = with(density) { 10.dp.toPx() }
            val dy = with(density) { 8.dp.toPx() }
            Text("${b.count}", color = Color.White, fontSize = 11.sp,
                modifier = Modifier.offset { IntOffset((c.x - dx).roundToInt(), (c.y - dy).roundToInt()) })
        }
        Text("© OpenStreetMap contributors", fontSize = 9.sp, color = Color.Black,
            modifier = Modifier.align(Alignment.BottomEnd).background(Color.White.copy(alpha = 0.7f)).padding(horizontal = 3.dp))
    }
}

/** The Map view of Places: bubbles for matched cities, and the selected city's people below. */
@Composable
fun PlacesMap(api: Api, places: List<GraphPlace>, onOpenProfile: (Long) -> Unit) {
    val services = rememberDeviceServices()
    val matched = places.filter { it.matched }
    var selected by remember { mutableStateOf<String?>(null) }
    if (matched.isEmpty()) {
        Text("No city could be placed on the map yet.", style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(16.dp))
        return
    }
    Column {
        PeopleMap(matched.map { MapBubble(it.key, it.lat, it.lon, it.people.size, it.city) }, services, selected,
            Modifier.fillMaxWidth().height(320.dp)) { selected = it }
        val pl = matched.firstOrNull { it.key == selected }
        if (pl == null) {
            Text("Tap a city to see who lives there.", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(16.dp))
        } else {
            Text("${pl.city} · ${pl.people.size}", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(16.dp, 8.dp))
            for (pp in pl.people) {
                Row(Modifier.fillMaxWidth().clickable { onOpenProfile(pp.person.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Avatar(pp.person.name, "", pp.person.avatar, api, size = 32)
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(pp.person.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(pp.address, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }
}

/** Nearby (graph.md "Nearby"): your city, who lives there or near, who is in town, your trips. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NearbyScreen(api: Api, onBack: () -> Unit, onOpenPerson: (Long) -> Unit, onOpenProfile: (Long) -> Unit) {
    var data by remember { mutableStateOf<GraphNearby?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf(false) }
    var cityText by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    fun run(block: suspend () -> GraphNearby) {
        scope.launch {
            try { data = block(); error = null; editing = false } catch (e: Exception) { error = e.message }
        }
    }
    // One location read per tap; the core keeps only the nearest city (graph.md "Nearby").
    val locate = rememberLocationRequest(onLocation = { lat, lng -> run { api.graphSetCityAt(lat, lng) } },
        onError = { error = it })
    LaunchedEffect(Unit) { data = runCatching { api.graphNearby() }.getOrNull() }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Nearby") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        val d = data
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            error?.let { e -> item { Text(e, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp)) } }
            if (d == null) { item { Text("Loading…", modifier = Modifier.padding(16.dp)) }; return@LazyColumn }
            if (d.state != "on") { item { Text("Graph is off.", modifier = Modifier.padding(16.dp)) }; return@LazyColumn }
            item {
                Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val c = d.city
                    if (c != null && !editing) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text("Your city", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                Text(listOf(c.name, c.region).filter { it.isNotBlank() }.distinct().joinToString(", "),
                                    style = MaterialTheme.typography.titleLarge)
                            }
                            TextButton(onClick = { editing = true; cityText = "" }) { Text("Change") }
                            TextButton(onClick = { run { api.graphClearCity() } }) { Text("Clear") }
                        }
                    } else {
                        Text("Set your city to see who lives here and who is in town. Only the city is kept, and it is never sent anywhere.",
                            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        OutlinedTextField(value = cityText, onValueChange = { cityText = it }, singleLine = true,
                            placeholder = { Text("City, e.g. Bratislava") }, modifier = Modifier.fillMaxWidth())
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(enabled = cityText.isNotBlank(), onClick = { run { api.graphSetCity(cityText.trim()) } }) { Text("Set city") }
                            OutlinedButton(onClick = { locate() }) { Text("Use my location") }
                            if (editing) TextButton(onClick = { editing = false }) { Text("Cancel") }
                        }
                    }
                }
            }
            if (d.city == null) return@LazyColumn
            fun header(title: String) = item(key = "h-$title") {
                Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.padding(start = 16.dp, top = 12.dp, bottom = 4.dp))
            }
            if (d.inTown.isNotEmpty()) {
                header("In town")
                items(d.inTown, key = { "t" + it.key }) { c -> NearbyCardRow(api, c) { c.person?.let { onOpenPerson(it.id) } } }
            }
            header("Lives in ${d.city.name}")
            if (d.here.isEmpty()) item { Text("Nobody whose address is here yet.", style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(horizontal = 16.dp)) }
            items(d.here, key = { "h" + it.person.id }) { p -> NearbyPersonRow(api, p) { onOpenProfile(p.person.id) } }
            if (d.near.isNotEmpty()) {
                header("Near ${d.city.name}")
                items(d.near, key = { "n" + it.person.id }) { p -> NearbyPersonRow(api, p) { onOpenProfile(p.person.id) } }
            }
            if (d.trips.isNotEmpty()) {
                header("Your trips")
                items(d.trips, key = { "r" + it.key }) { c -> NearbyCardRow(api, c) {} }
            }
        }
    }
}

@Composable
private fun NearbyPersonRow(api: Api, p: GraphNearbyPerson, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Avatar(p.person.name, "", p.person.avatar, api, size = 36)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(p.person.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(p.address + if (p.km >= 15) " · ${p.km} km" else "", style = MaterialTheme.typography.bodySmall, maxLines = 1,
                overflow = TextOverflow.Ellipsis, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun NearbyCardRow(api: Api, c: GraphCard, onClick: () -> Unit) {
    var why by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Avatar(c.person?.name ?: c.title, "", c.person?.avatar ?: "", api, size = 36)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(if (c.kind == "trip") c.line else c.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(if (c.kind == "trip") c.detail else c.line + if (c.detail.isNotBlank()) " · ${c.detail}" else "",
                style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        TextButton(onClick = { why = true }) { Text("Why?") }
    }
    if (why) WhyDialog(c.title, c.why, onDismiss = { why = false })
}
