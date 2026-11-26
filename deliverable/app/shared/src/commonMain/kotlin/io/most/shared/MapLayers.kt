package io.most.shared

import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.pow

// The Map's layers (graph.md "Layers"): query visible cells and place photos under people.

/** The Map's layers, bottom to top. People are the subject, so they are always above photos. */
enum class MapLayer { Tiles, Photos, People, Live }

/**
 * Whether the Photos layer shows: the Map screen's own choice when it has one (a tap on the Photos
 * toggle, or opened with Photos on from a profile's places), else the remembered one. People and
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

private const val FullThumbnailZoom = 15

/** Photos stay smaller than faces, while thumbnails grow slightly toward street zoom. */
fun photoThumbDp(zoom: Double): Float {
    val t = ((zoom - 8.0) / (FullThumbnailZoom - 8.0)).coerceIn(0.0, 1.0)
    return (20.0 + 6.0 * t).toFloat()
}

fun photoAlpha(zoom: Double): Float {
    val t = ((zoom - 8.0) / 4.0).coerceIn(0.0, 1.0)
    return (0.72 + 0.18 * t).toFloat()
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
    val grouped = rest.groupBy { it.lat to it.lon }.values.map { list ->
        if (list.size == 1) list[0]
        else GraphMapCluster("city:" + list.first().key, "", list.first().lat, list.first().lon, list.sumOf { it.count }, list.flatMap { it.people })
    }
    return pins.distinctBy { it.key } + grouped
}

/** A person's point for fitting the map: their exact address when shown, else their city. */
fun GraphMapPerson.mapPoint(exact: Boolean): Pair<Double, Double> = if (exact && this.exact) exactLat to exactLon else lat to lon

/** The combined sheet's title: "Vienna · 3 people · 34 photos". */
fun combinedSheetTitle(place: String, people: Int, photos: Int): String =
    listOf(place, if (people == 1) "1 person" else "$people people", if (photos == 1) "1 photo" else "$photos photos")
        .filter { it.isNotBlank() }.joinToString(" · ")
