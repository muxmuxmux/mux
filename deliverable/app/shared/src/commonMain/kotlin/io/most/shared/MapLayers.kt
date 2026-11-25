package io.most.shared

import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.pow
import kotlin.math.sqrt

// How the Map's layers merge (graph.md "Layers"): photos under people, photos on a people blob
// joining it as a badge, and pins or thumbnails at one spot fanning out. Plain geometry in screen
// pixels, so it is cheap to test.

/** The Map's layers, bottom to top. People are the subject, so they are always above photos. */
enum class MapLayer { Tiles, Photos, People, Live }

/**
 * Whether the Photos layer shows: the Map screen's own choice when it has one (a tap on the Photos
 * checkbox, or opened with Photos on from a profile's places), else the remembered one. People and
 * live locations have no switch: they always show.
 */
fun mapPhotosOn(screenChoice: Boolean?, remembered: Boolean): Boolean = screenChoice ?: remembered

/** The chips over the map's top left; they exist only while Photos is on. */
enum class PhotoChip { Person, Range }

/** The chips that show: the person filter ("Photos with Alice ✕") while set, and the time range. */
fun mapPhotoChips(photosOn: Boolean, personFilter: Long): List<PhotoChip> =
    if (!photosOn) emptyList() else listOfNotNull(PhotoChip.Person.takeIf { personFilter != 0L }, PhotoChip.Range)

/** The core's grid cell in degrees at a zoom: a quarter tile, never finer than 0.01° (gphotos.MapCellDeg). */
fun mapCellDeg(zoom: Int): Double = maxOf(360.0 / 2.0.pow(zoom.coerceAtLeast(0)) / 4, 0.01)

/** One request for the Photos layer's cells: whose, from when, the zoom and the viewport. */
data class PhotoCellQuery(val personId: Long, val since: Long, val zoom: Int, val south: Double, val west: Double,
    val north: Double, val east: Double) {
    /** What a fresh load is: the layer's filter and range, not where the map is. */
    val base: Pair<Long, Long> get() = personId to since
}

/**
 * The cells to ask for at [camera]: the screen ([width] by [height] pixels, [tilePx] a tile) plus
 * half a screen on every side, snapped outward to the zoom's cell grid so small pans reuse the
 * same request. [back] is how far back the time range reaches (0: all time); the start is rounded
 * down to the hour, as the core does, so the request stays the same while the map is open.
 */
fun photoCellQuery(camera: GeoCamera, tilePx: Double, width: Double, height: Double, personId: Long, back: Long, now: Long): PhotoCellQuery {
    val proj = MapProjection(camera, tilePx, width, height)
    val zoom = camera.capped().level
    val size = mapCellDeg(zoom)
    val x0 = (proj.left - width / 2) / proj.world
    val x1 = (proj.left + width * 1.5) / proj.world
    val y0 = ((proj.top - height / 2) / proj.world).coerceIn(0.0, 1.0)
    val y1 = ((proj.top + height * 1.5) / proj.world).coerceIn(0.0, 1.0)
    var west = x0 * 360 - 180
    var east = x1 * 360 - 180
    if (east - west >= 360) { west = -180.0; east = 180.0 }
    else {
        west = floor((west + 180) / size) * size - 180
        east = ceil((east + 180) / size) * size - 180
    }
    val north = minOf(85.06, ceil((MapProjection.latOf(y0) + 90) / size) * size - 90)
    val south = maxOf(-85.06, floor((MapProjection.latOf(y1) + 90) / size) * size - 90)
    val since = if (back <= 0) 0L else (now - back).let { it - it % 3_600_000 }
    return PhotoCellQuery(personId, since, zoom, south, west, north, east)
}

/** The order the Map draws its layers in. */
val MapLayerOrder: List<MapLayer> = listOf(MapLayer.Tiles, MapLayer.Photos, MapLayer.People, MapLayer.Live)

/** A people blob on screen: its centre and radius. */
data class ScreenBlob(val x: Float, val y: Float, val r: Float)

/** Photos drawn on their own: a thumbnail at (x, y) for [members] (indices, newest first). */
data class PhotoGroup(val x: Float, val y: Float, val members: List<Int>, val count: Int = members.size)

/** The photos after merging: those joined to each blob (by blob index), and the groups on their own. */
class MergedPhotos(val attached: List<List<Int>>, val groups: List<PhotoGroup>) {
    /** The blobs that carry photos: combined clusters. */
    fun combined(): List<Int> = attached.indices.filter { attached[it].isNotEmpty() }
}

/** From this zoom a small photo group opens into its individual thumbnails. */
const val PhotoSpreadZoom = 15

/** The most photos a group may hold and still open into individual thumbnails. */
const val PhotoSpreadMax = 9

/** A photo thumbnail's side in dp at [zoom]: 22 zoomed out, growing to 32 by the spread zoom. */
fun photoThumbDp(zoom: Double): Float {
    val t = ((zoom - 8.0) / (PhotoSpreadZoom - 8.0)).coerceIn(0.0, 1.0)
    return (22.0 + 10.0 * t).toFloat()
}

/** A photo thumbnail's opacity at [zoom]: 0.8 up to zoom 8, fully opaque from 12, smooth between. */
fun photoAlpha(zoom: Double): Float {
    val t = ((zoom - 8.0) / 4.0).coerceIn(0.0, 1.0)
    return (0.8 + 0.2 * t).toFloat()
}

/**
 * Merges the photos at ([px], [py]) with the people [blobs]: a photo within a blob's radius plus
 * half a thumbnail ([thumb]) joins the nearest such blob; the rest are grouped by a square grid of
 * [cell] pixels. Each point stands for [counts] photos (one each when null): the core's cells.
 * With [spread], a group of at most [PhotoSpreadMax] single photos opens into single thumbnails
 * fanned around its spot so none covers another.
 */
fun mergePhotos(blobs: List<ScreenBlob>, px: FloatArray, py: FloatArray, thumb: Float, cell: Float, spread: Boolean,
    counts: IntArray? = null): MergedPhotos {
    fun countOf(i: Int) = counts?.getOrNull(i) ?: 1
    val attached = List(blobs.size) { ArrayList<Int>() }
    val free = ArrayList<Int>()
    for (i in px.indices) {
        var best = -1
        var bestD = Float.MAX_VALUE
        for ((j, b) in blobs.withIndex()) {
            val dx = px[i] - b.x
            val dy = py[i] - b.y
            val d = sqrt(dx * dx + dy * dy)
            if (d <= b.r + thumb / 2 && d < bestD) { best = j; bestD = d }
        }
        if (best >= 0) attached[best].add(i) else free.add(i)
    }
    val cells = clusterScreen(DoubleArray(free.size) { px[free[it]].toDouble() }, DoubleArray(free.size) { py[free[it]].toDouble() }, cell.toDouble())
    val groups = ArrayList<PhotoGroup>()
    for (c in cells) {
        val members = c.map { free[it] }
        val x = members.map { px[it] }.average().toFloat()
        val y = members.map { py[it] }.average().toFloat()
        val count = members.sumOf { countOf(it) }
        if (spread && members.size in 2..PhotoSpreadMax && count == members.size) {
            val layout = blobLayout(members.size, thumb * 1.15f)
            for ((k, m) in members.withIndex()) groups.add(PhotoGroup(x + layout.x[k], y + layout.y[k], listOf(m)))
        } else groups.add(PhotoGroup(x, y, members, count))
    }
    return MergedPhotos(attached, groups)
}

/**
 * Fans out circles that overlap (centres [xs], [ys], radii [radii], at least [gap] apart): each
 * set of overlapping circles is laid out as a compact disc around its mean centre, so none covers
 * another. Circles that overlap nothing stay put. Returns the new centres.
 */
fun fanOut(xs: FloatArray, ys: FloatArray, radii: FloatArray, gap: Float): Pair<FloatArray, FloatArray> {
    val n = xs.size
    val parent = IntArray(n) { it }
    fun find(i: Int): Int { var k = i; while (parent[k] != k) { parent[k] = parent[parent[k]]; k = parent[k] }; return k }
    for (i in 0 until n) for (j in i + 1 until n) {
        val dx = xs[i] - xs[j]
        val dy = ys[i] - ys[j]
        if (sqrt(dx * dx + dy * dy) < radii[i] + radii[j] + gap) parent[find(i)] = find(j)
    }
    val ox = xs.copyOf()
    val oy = ys.copyOf()
    for (group in (0 until n).groupBy { find(it) }.values) {
        if (group.size < 2) continue
        val cx = group.map { xs[it] }.average().toFloat()
        val cy = group.map { ys[it] }.average().toFloat()
        val maxR = group.maxOf { radii[it] }
        // Concentric rings, each slot a circle as wide as the widest member plus the gap.
        val slot = 2 * maxR + gap
        val layout = blobLayout(group.size, slot / (1 + BlobGap))
        for ((k, i) in group.withIndex()) { ox[i] = cx + layout.x[k]; oy[i] = cy + layout.y[k] }
    }
    return ox to oy
}

/** A pin's key prefix: a person placed at their exact address (graph.md "Exact addresses"). */
const val PinKeyPrefix = "pin:"

fun GraphMapCluster.isPin(): Boolean = key.startsWith(PinKeyPrefix)

/**
 * The person-zoom grouping: with [exact], a person whose address was found is a pin of their own at
 * that point; everyone else at one city point forms one blob there (graph.md "Clusters by zoom").
 */
fun personBlobs(clusters: List<GraphMapCluster>, people: Map<String, GraphMapPerson> = emptyMap(), exact: Boolean = false): List<GraphMapCluster> {
    val pins = ArrayList<GraphMapCluster>()
    val rest = ArrayList<GraphMapCluster>()
    for (c in clusters) {
        val p = if (exact && c.people.size == 1) people[c.people[0].toString()] else null
        if (p != null && p.exact) pins.add(GraphMapCluster(PinKeyPrefix + p.id, p.name, p.exactLat, p.exactLon, 1, listOf(p.id)))
        else rest.add(c)
    }
    val grouped = rest.groupBy { "${(it.lat * 1000).toLong()},${(it.lon * 1000).toLong()}" }.values.map { list ->
        if (list.size == 1) list[0]
        else GraphMapCluster("city:" + list.first().key, "", list.first().lat, list.first().lon, list.sumOf { it.count }, list.flatMap { it.people })
    }
    return pins.distinctBy { it.key } + grouped
}

/** A person's point for fitting the map: their exact address when shown, else their city. */
fun GraphMapPerson.mapPoint(exact: Boolean): Pair<Double, Double> = if (exact && this.exact) exactLat to exactLon else lat to lon

/** The photo badge's centre on a blob of radius [r] centred at ([x], [y]): its lower right. */
fun photoBadgeCenter(x: Float, y: Float, r: Float): Pair<Float, Float> = (x + r * 0.72f) to (y + r * 0.72f)

/** The badge's words: "📷 34". */
fun photoBadgeText(count: Int): String = "📷 $count"

/** The combined sheet's title: "Vienna · 3 people · 34 photos". */
fun combinedSheetTitle(place: String, people: Int, photos: Int): String =
    listOf(place, if (people == 1) "1 person" else "$people people", if (photos == 1) "1 photo" else "$photos photos")
        .filter { it.isNotBlank() }.joinToString(" · ")
