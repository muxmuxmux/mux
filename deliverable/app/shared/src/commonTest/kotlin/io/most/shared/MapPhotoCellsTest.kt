package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The Photos layer's viewport request and counted cells (google-photos.md "Photos on the Map"). */
class MapPhotoCellsTest {
    private val tile = 768.0
    private val w = 1080.0
    private val h = 1900.0
    private val now = 1_800_000_000_000L

    @Test
    fun theRequestCoversTheScreenAndAMarginOnTheCellGrid() {
        val cam = GeoCamera(48.2, 16.37, 11)
        val q = photoCellQuery(cam, tile, w, h, personId = 0, back = 0, now = now)
        val p = MapProjection(cam, tile, w, h)
        val size = mapCellDeg(11)
        assertEquals(11, q.zoom)
        // Every corner of the screen is inside, with room to spare.
        for ((sx, sy) in listOf(0.0 to 0.0, w to 0.0, 0.0 to h, w to h)) {
            val lon = MapProjection.lngOf((p.left + sx) / p.world)
            val lat = MapProjection.latOf((p.top + sy) / p.world)
            assertTrue(lat in q.south..q.north && lon in q.west..q.east, "corner $lat,$lon outside $q")
        }
        // The edges sit on the cell grid, so a small pan asks for the same cells.
        for (edge in listOf(q.south + 90, q.north + 90, q.west + 180, q.east + 180)) {
            val k = edge / size
            assertTrue(kotlin.math.abs(k - kotlin.math.round(k)) < 1e-6, "edge $edge not on the grid of $size")
        }
        // Most small pans ask for exactly the same cells; none moves an edge by more than a cell.
        var same = 0
        for (k in 1..20) {
            val panned = photoCellQuery(cam.copy(lng = cam.lng + size * k / 200), tile, w, h, 0, 0, now)
            if (panned == q) same++
            assertTrue(kotlin.math.abs(panned.west - q.west) <= size + 1e-9 && kotlin.math.abs(panned.east - q.east) <= size + 1e-9)
        }
        assertTrue(same >= 10, "only $same of 20 small pans reused the request")
    }

    @Test
    fun zoomedOutAsksForTheWholeWorld() {
        val q = photoCellQuery(GeoCamera(20.0, 0.0, 1), tile, w, h, 0, 0, now)
        assertEquals(-180.0, q.west)
        assertEquals(180.0, q.east)
    }

    @Test
    fun theTimeRangeStaysOneRequestWhileTheMapIsOpen() {
        val year = PhotoRanges[1].second
        val a = photoCellQuery(GeoCamera(48.2, 16.37, 6), tile, w, h, 7, year, now)
        val b = photoCellQuery(GeoCamera(48.2, 16.37, 6), tile, w, h, 7, year, now + 60_000)
        assertEquals(a, b)
        assertEquals(0L, a.since % 3_600_000)
        assertEquals(7L to a.since, a.base)
        assertEquals(0L, photoCellQuery(GeoCamera(48.2, 16.37, 6), tile, w, h, 0, 0, now).since)
    }

    @Test
    fun cellCountsAddUpInGroupsAndBadges() {
        val blob = listOf(ScreenBlob(100f, 100f, 40f))
        // Two cells on the blob (34 and 5 photos) and two near each other away from it.
        val m = mergePhotos(blob, floatArrayOf(100f, 120f, 400f, 405f), floatArrayOf(100f, 100f, 400f, 402f), 20f, 26f,
            spread = false, counts = intArrayOf(34, 5, 3, 2))
        assertEquals(listOf(0, 1), m.attached[0])
        assertEquals(5, m.groups.single().count)
        // At the spread zoom single photos open up; a cell of many stays one stack.
        val single = mergePhotos(emptyList(), floatArrayOf(200f, 200f, 200f), floatArrayOf(200f, 200f, 200f), 30f, 39f,
            spread = true, counts = intArrayOf(1, 1, 1))
        assertEquals(3, single.groups.size)
        val many = mergePhotos(emptyList(), floatArrayOf(200f, 200f), floatArrayOf(200f, 200f), 30f, 39f,
            spread = true, counts = intArrayOf(1, 12))
        assertEquals(listOf(13), many.groups.map { it.count })
    }

    @Test
    fun cellGridMatchesTheCore() {
        assertEquals(90.0, mapCellDeg(0))
        assertEquals(22.5, mapCellDeg(2))
        assertEquals(0.01, mapCellDeg(19))
    }
}
