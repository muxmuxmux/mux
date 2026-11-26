package io.most.shared

import androidx.compose.ui.geometry.Offset
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MapMarkersTest {
    @Test
    fun photoStackHasItsOwnHitTargetAtASharedPlace() {
        val place = Offset(100f, 100f)
        val person = PlacedMapPerson(GraphMapPerson(1, "Alice"), place, place, exact = false)
        val group = MapPhotoGroup(listOf(MapPhotoItem(place, GPhotosMapCell(key = "photos", count = 34))))
        val centre = photoSlots(listOf(group), listOf(person), face = 30f, thumb = 22f).single()
        val marker = MapPhotoVisual(group, size = 22f, density = 1f, rest = centre)
        assertEquals(place, group.anchor)
        assertTrue((centre - person.slot).getDistance() >= 15f)
        assertTrue(marker.hit(centre, centre))
        assertFalse(marker.hit(centre, place))
        assertEquals(34, group.count)
    }

    @Test
    fun denseScreenConsolidatesMarkersWithoutDroppingMembers() {
        val items = (0 until 400).map { i ->
            MapPhotoItem(Offset(50f + i % 20 * 12f, 50f + i / 20 * 12f), GPhotosMapCell(key = "$i", count = i + 1))
        }
        val offScreen = MapPhotoItem(Offset(2000f, 2000f), GPhotosMapCell(key = "out", count = 1000))
        val groups = groupMapPhotos(items + offScreen, width = 400f, height = 400f, density = 1f)
        assertTrue(groups.size < items.size)
        assertTrue(groups.size <= 144)
        assertEquals(items.size, groups.sumOf { it.members.size })
        assertEquals(items.sumOf { it.photo.count }, groups.sumOf { it.count })
    }

    @Test
    fun markersRepelAndKeepOffsetsDuringCameraMoves() {
        val bodies = listOf(
            MapMarkerBody("person", Offset(100f, 100f), 18f, weight = 1.5f),
            MapMarkerBody("photo", Offset(114f, 100f), 13f),
            MapMarkerBody("far", Offset(280f, 280f), 15f),
        )
        val motion = MapMarkerMotion(bodies, emptyMap(), density = 1f)
        assertTrue(motion.step())
        assertTrue(motion[0].x < bodies[0].rest.x)
        assertTrue(motion[1].x > bodies[1].rest.x)
        motion.finish()
        assertFalse(motion.step())
        assertTrue(motion[1].x - motion[0].x > 20f)
        assertTrue((motion[0] - bodies[0].rest).getDistance() <= 38f)
        assertEquals(bodies[2].rest, motion[2])
        val offsets = mutableMapOf<String, Offset>()
        motion.saveOffsets(offsets)
        val shift = Offset(40f, -15f)
        val moved = MapMarkerMotion(bodies.map { it.copy(rest = it.rest + shift, anchor = it.anchor + shift) }, offsets, density = 1f)
        for (i in bodies.indices) assertTrue((moved[i] - (motion[i] + shift)).getDistance() < 0.001f)
        val one = MapMarkerMotion(listOf(bodies.first()), offsets, density = 1f)
        one.finish()
        assertTrue((one[0] - bodies[0].rest).getDistance() < (motion[0] - bodies[0].rest).getDistance())
    }

    @Test
    fun localPreviewsAreDistinctAndBoundedWhileTheGroupKeepsItsCount() {
        val first = GPhotosMapCell(uri = "content://media/a", count = 5, previews = listOf("content://media/a", "content://media/b"))
        val more = GPhotosMapCell(count = 4, previews = listOf("content://media/b", "", "content://media/c", "content://media/d"))
        assertEquals(listOf("content://media/a", "content://media/b", "content://media/c"), mapPhotoPreviews(listOf(first, more)))
        assertEquals(listOf("content://media/a"), mapPhotoPreviews(listOf(first.copy(previews = emptyList()))))
        val group = MapPhotoGroup(listOf(MapPhotoItem(Offset.Zero, first), MapPhotoItem(Offset.Zero, more)))
        val marker = MapPhotoVisual(group, size = 22f, density = 1f, rest = Offset.Zero)
        assertEquals(3, marker.photoUris.size)
        assertEquals(9, marker.group.count)
        assertTrue(marker.hit(Offset.Zero, Offset.Zero))
    }
}
