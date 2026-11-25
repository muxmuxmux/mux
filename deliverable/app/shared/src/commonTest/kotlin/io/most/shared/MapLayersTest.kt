package io.most.shared

import kotlin.math.sqrt
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// The Map's layers (graph.md "Layers"): z-order, combined clusters, fan-out and exact pins.
class MapLayersTest {
    @Test
    fun peopleAlwaysAbovePhotos() {
        assertTrue(MapLayerOrder.indexOf(MapLayer.People) > MapLayerOrder.indexOf(MapLayer.Photos))
        assertTrue(MapLayerOrder.indexOf(MapLayer.Photos) > MapLayerOrder.indexOf(MapLayer.Tiles))
        assertEquals(MapLayer.Live, MapLayerOrder.last())
        assertEquals(MapLayer.entries.toSet(), MapLayerOrder.toSet())
    }

    @Test
    fun photosOnABlobJoinIt() {
        // A blob of radius 40 at (100, 100); thumbnails of 20. Photos 0 and 1 fall on it (1 within
        // the half-thumbnail margin), photo 2 is far away, photo 3 next to photo 2.
        val blobs = listOf(ScreenBlob(100f, 100f, 40f), ScreenBlob(400f, 100f, 15f))
        val px = floatArrayOf(110f, 148f, 300f, 305f)
        val py = floatArrayOf(100f, 100f, 300f, 302f)
        val m = mergePhotos(blobs, px, py, thumb = 20f, cell = 26f, spread = false)
        assertEquals(listOf(0, 1), m.attached[0])
        assertEquals(emptyList(), m.attached[1])
        assertEquals(listOf(0), m.combined())
        // The rest form one group on its own, newest first.
        assertEquals(1, m.groups.size)
        assertEquals(listOf(2, 3), m.groups[0].members)
        assertEquals(302.5f, m.groups[0].x)
    }

    @Test
    fun aPhotoJoinsTheNearestBlob() {
        val blobs = listOf(ScreenBlob(0f, 0f, 30f), ScreenBlob(50f, 0f, 30f))
        val m = mergePhotos(blobs, floatArrayOf(35f), floatArrayOf(0f), thumb = 20f, cell = 26f, spread = false)
        assertEquals(emptyList(), m.attached[0])
        assertEquals(listOf(0), m.attached[1])
        assertTrue(m.groups.isEmpty())
    }

    @Test
    fun noPeopleMeansPhotosOnTheirOwn() {
        val m = mergePhotos(emptyList(), floatArrayOf(10f, 12f), floatArrayOf(10f, 11f), thumb = 20f, cell = 26f, spread = false)
        assertEquals(listOf(PhotoGroup(11f, 10.5f, listOf(0, 1))), m.groups)
    }

    @Test
    fun smallGroupsSpreadAtHighZoom() {
        // Four photos at one spot open into four single thumbnails that do not overlap.
        val px = FloatArray(4) { 200f }
        val py = FloatArray(4) { 200f }
        val m = mergePhotos(emptyList(), px, py, thumb = 30f, cell = 39f, spread = true)
        assertEquals(4, m.groups.size)
        assertTrue(m.groups.all { it.members.size == 1 })
        assertNoOverlap(m.groups.map { it.x }, m.groups.map { it.y }, 30f)
        // A big group stays one stack.
        val big = mergePhotos(emptyList(), FloatArray(PhotoSpreadMax + 1) { 200f }, FloatArray(PhotoSpreadMax + 1) { 200f },
            thumb = 30f, cell = 39f, spread = true)
        assertEquals(1, big.groups.size)
    }

    @Test
    fun overlappingPinsFanOut() {
        // Three pins on one spot and one far away.
        val xs = floatArrayOf(100f, 101f, 100f, 500f)
        val ys = floatArrayOf(100f, 100f, 102f, 500f)
        val rs = floatArrayOf(15f, 15f, 15f, 15f)
        val (fx, fy) = fanOut(xs, ys, rs, gap = 4f)
        assertNoOverlap(fx.take(3), fy.take(3), 30f + 4f)
        // The lone one stays put, the group stays around its spot.
        assertEquals(500f, fx[3]); assertEquals(500f, fy[3])
        val cx = fx.take(3).average().toFloat()
        val cy = fy.take(3).average().toFloat()
        assertTrue(kotlin.math.abs(cx - 100.33f) < 1f && kotlin.math.abs(cy - 100.67f) < 1f, "centre $cx,$cy")
    }

    @Test
    fun fanOutLeavesSeparatePinsAlone() {
        val (fx, fy) = fanOut(floatArrayOf(0f, 100f), floatArrayOf(0f, 0f), floatArrayOf(15f, 15f), gap = 4f)
        assertEquals(listOf(0f, 100f), fx.toList())
        assertEquals(listOf(0f, 0f), fy.toList())
    }

    @Test
    fun exactHomesArePins() {
        val cs = listOf(
            GraphMapCluster("p:1", "Alice", 45.42, -75.69, 1, listOf(1)),
            GraphMapCluster("p:2", "Bob", 45.42, -75.69, 1, listOf(2)),
            GraphMapCluster("p:3", "Carol", 45.42, -75.69, 1, listOf(3)),
        )
        val people = mapOf(
            "1" to GraphMapPerson(1, "Alice", lat = 45.42, lon = -75.69, exact = true, exactLat = 45.4012345, exactLon = -75.7012345),
            "2" to GraphMapPerson(2, "Bob", lat = 45.42, lon = -75.69),
            "3" to GraphMapPerson(3, "Carol", lat = 45.42, lon = -75.69),
        )
        val blobs = personBlobs(cs, people, exact = true)
        val pin = blobs.single { it.isPin() }
        assertEquals(listOf(1L), pin.people)
        assertEquals(45.4012345, pin.lat)
        assertEquals(-75.7012345, pin.lon)
        assertEquals(listOf(2L, 3L), blobs.single { !it.isPin() }.people)
        // Without exact homes (a shared picture, or the setting off) everyone stays at the city.
        val city = personBlobs(cs, people, exact = false)
        assertEquals(1, city.size)
        assertEquals(listOf(1L, 2L, 3L), city[0].people)
        assertEquals(45.4012345 to -75.7012345, people["1"]!!.mapPoint(true))
        assertEquals(45.42 to -75.69, people["1"]!!.mapPoint(false))
    }

    @Test
    fun photoStyleFollowsZoom() {
        assertEquals(0.8f, photoAlpha(3.0))
        assertEquals(1f, photoAlpha(12.0))
        assertTrue(photoAlpha(10.0) in 0.8f..1f)
        assertEquals(22f, photoThumbDp(5.0))
        assertEquals(32f, photoThumbDp(PhotoSpreadZoom.toDouble()))
        // Photos are smaller than faces (30 dp) zoomed out.
        assertTrue(photoThumbDp(5.0) < blobFaceDp(1))
    }

    @Test
    fun photosAreOffByDefaultAndRemembered() {
        // Nothing chosen on this screen: the remembered choice, off for a new install.
        assertEquals(false, mapPhotosOn(null, remembered = false))
        assertEquals(true, mapPhotosOn(null, remembered = true))
        // A tap on the button, or a profile's On the map (opened with Photos on), wins for this visit.
        assertEquals(true, mapPhotosOn(true, remembered = false))
        assertEquals(false, mapPhotosOn(false, remembered = true))
    }

    @Test
    fun photoChipsOnlyWithPhotosOn() {
        assertEquals(emptyList(), mapPhotoChips(photosOn = false, personFilter = 0L))
        assertEquals(emptyList(), mapPhotoChips(photosOn = false, personFilter = 7L))
        assertEquals(listOf(PhotoChip.Range), mapPhotoChips(photosOn = true, personFilter = 0L))
        // From a profile's On the map: "Photos with Alice ✕" and the time range.
        assertEquals(listOf(PhotoChip.Person, PhotoChip.Range), mapPhotoChips(photosOn = true, personFilter = 7L))
    }

    @Test
    fun peopleAndLiveHaveNoSwitch() {
        // Every layer is always drawn; only Photos can be empty (its list is empty while off).
        assertEquals(listOf(MapLayer.Tiles, MapLayer.Photos, MapLayer.People, MapLayer.Live), MapLayerOrder)
    }

    @Test
    fun badgeAndSheetWords() {
        assertEquals("📷 34", photoBadgeText(34))
        assertEquals("Vienna · 3 people · 34 photos", combinedSheetTitle("Vienna", 3, 34))
        assertEquals("1 person · 1 photo", combinedSheetTitle("", 1, 1))
        val (bx, by) = photoBadgeCenter(100f, 100f, 50f)
        assertTrue(bx > 100f && by > 100f)
    }

    private fun assertNoOverlap(xs: List<Float>, ys: List<Float>, minDistance: Float) {
        for (i in xs.indices) for (j in i + 1 until xs.size) {
            val d = sqrt((xs[i] - xs[j]) * (xs[i] - xs[j]) + (ys[i] - ys[j]) * (ys[i] - ys[j]))
            assertTrue(d >= minDistance - 0.01f, "items $i and $j are $d apart, need $minDistance")
        }
    }
}
