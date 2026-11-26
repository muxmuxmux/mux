package io.most.shared

import androidx.compose.ui.geometry.Offset
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MapMarkersTest {
    @Test
    fun peopleAndPhotosGroupByAnchorWithDistinctPointsLeftSeparate() {
        val person = MapMarkerItem("person", Offset(100f, 100f), GraphMapCluster("person", people = listOf(1)))
        val here = MapMarkerItem("photo:here", Offset(104f, 100f), photo = GPhotosMapCell(count = 34))
        val nearby = MapMarkerItem("photo:nearby", Offset(117f, 100f), photo = GPhotosMapCell(count = 5))
        val far = MapMarkerItem("photo:far", Offset(270f, 270f), photo = GPhotosMapCell(count = 1))
        val groups = groupMapMarkers(listOf(person, here, nearby, far), width = 300f, height = 300f, density = 1f)
        assertEquals(3, groups.size)
        val combined = groups.single { it.people != null }
        assertEquals(person.anchor, combined.anchor)
        assertEquals(listOf(1L), combined.people?.people)
        assertEquals(34, combined.photoCount)
        assertEquals(setOf(5, 1), groups.filter { it.people == null }.map { it.photoCount }.toSet())
    }

    @Test
    fun denseScreenConsolidatesMarkersWithoutDroppingMembers() {
        val items = (0 until 400).map { i ->
            MapMarkerItem("photo:$i", Offset(50f + i % 20 * 12f, 50f + i / 20 * 12f), photo = GPhotosMapCell(count = i + 1))
        }
        val offScreen = MapMarkerItem("photo:out", Offset(2000f, 2000f), photo = GPhotosMapCell(count = 1000))
        val groups = groupMapMarkers(items + offScreen, width = 400f, height = 400f, density = 1f)
        assertTrue(groups.size < items.size)
        assertTrue(groups.size <= 144)
        assertEquals(items.size, groups.sumOf { it.members.size })
        assertEquals(items.sumOf { it.photo!!.count }, groups.sumOf { it.photoCount })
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
        val moved = MapMarkerMotion(bodies.map { it.copy(rest = it.rest + shift) }, offsets, density = 1f)
        for (i in bodies.indices) assertTrue((moved[i] - (motion[i] + shift)).getDistance() < 0.001f)
        val one = MapMarkerMotion(listOf(bodies.first()), offsets, density = 1f)
        one.finish()
        assertTrue((one[0] - bodies[0].rest).getDistance() < (motion[0] - bodies[0].rest).getDistance())
    }

    @Test
    fun combinedMarkerKeepsTheFaceAndPhotoBadgeTappable() {
        val person = MapMarkerItem("person", Offset.Zero, GraphMapCluster("person", people = listOf(1)))
        val photo = MapMarkerItem("photo", Offset.Zero, photo = GPhotosMapCell(count = 10,
            previews = listOf("content://media/a", "content://media/b", "content://media/c")))
        val marker = MapMarkerVisual(MapMarkerGroup(listOf(person, photo)), close = true, thumb = 26f, density = 1f)
        assertEquals(0, marker.faceAt(Offset.Zero))
        assertFalse(marker.photoHit(Offset.Zero))
        assertTrue(marker.photoHit(marker.photoOffset))
    }

    @Test
    fun localPreviewsAreDistinctAndBoundedWhileTheGroupKeepsItsCount() {
        val first = GPhotosMapCell(uri = "content://media/a", count = 5, previews = listOf("content://media/a", "content://media/b"))
        val more = GPhotosMapCell(count = 4, previews = listOf("content://media/b", "", "content://media/c", "content://media/d"))
        assertEquals(listOf("content://media/a", "content://media/b", "content://media/c"), mapPhotoPreviews(listOf(first, more)))
        assertEquals(listOf("content://media/a"), mapPhotoPreviews(listOf(first.copy(previews = emptyList()))))
        val group = MapMarkerGroup(listOf(MapMarkerItem("a", Offset.Zero, photo = first), MapMarkerItem("b", Offset.Zero, photo = more)))
        val marker = MapMarkerVisual(group, close = true, thumb = 26f, density = 1f)
        assertEquals(3, marker.photoUris.size)
        assertEquals(9, marker.group.photoCount)
        assertTrue(marker.photoHit(Offset.Zero))
    }
}
