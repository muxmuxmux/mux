package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// The Map's layers (graph.md "Layers"): lighting, order, preferences and exact pins.
class MapLayersTest {
    @Test
    fun peopleAlwaysAbovePhotos() {
        assertTrue(MapLayerOrder.indexOf(MapLayer.People) > MapLayerOrder.indexOf(MapLayer.Photos))
        assertTrue(MapLayerOrder.indexOf(MapLayer.Photos) > MapLayerOrder.indexOf(MapLayer.Tiles))
        assertEquals(MapLayer.Live, MapLayerOrder.last())
        assertEquals(MapLayer.entries.toSet(), MapLayerOrder.toSet())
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
        assertEquals(0.72f, photoAlpha(3.0))
        assertEquals(0.9f, photoAlpha(12.0))
        assertTrue(photoAlpha(10.0) in 0.72f..0.9f)
        assertEquals(20f, photoThumbDp(5.0))
        assertEquals(26f, photoThumbDp(15.0))
        assertTrue(photoThumbDp(19.0) < blobFaceDp(1))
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
    fun combinedSheetTitleIncludesBothCounts() {
        assertEquals("Vienna · 3 people · 34 photos", combinedSheetTitle("Vienna", 3, 34))
        assertEquals("1 person · 1 photo", combinedSheetTitle("", 1, 1))
    }
}
