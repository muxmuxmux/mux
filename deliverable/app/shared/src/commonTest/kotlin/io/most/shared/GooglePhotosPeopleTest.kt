package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class GooglePhotosPeopleTest {
    @Test
    fun titles() {
        assertEquals("Photos with Alice · 34", photosTitle("Alice", 34, together = false))
        assertEquals("12 photos together", photosTitle("Alice", 12, together = true))
        assertEquals("1 photo together", photosTitle("Alice", 1, together = true))
    }

    @Test
    fun viewerListAndActions() {
        val alice = GPhotosPhotoPerson(1, "Alice Ford")
        val bob = GPhotosPhotoPerson(2, "Bob Roe")
        val photos = listOf(
            GPhotosPersonPhoto(uri = "content://media/external/images/media/7", taken = 1, city = "Vienna", people = listOf(alice, bob)),
            GPhotosPersonPhoto(uri = "", taken = 2, city = "Lisbon"),
            GPhotosPersonPhoto(uri = "content://media/external/video/media/9", taken = 3),
        )
        val list = viewerPhotos(photos)
        // Only photos on the phone open; a video plays as one.
        assertEquals(2, list.size)
        assertTrue(!list[0].isVideo && list[1].isVideo)
        assertEquals(listOf("share", "open_in", "show_on_map", "set_photo:1", "set_photo:2"), photoActions(photos[0], canShowOnMap = true))
        // No place, or no map: no Show on map; nobody tagged: no Set as photo. Never Delete.
        assertEquals(listOf("share", "open_in"), photoActions(photos[2], canShowOnMap = true))
        assertEquals(listOf("share", "open_in", "set_photo:1", "set_photo:2"), photoActions(photos[0], canShowOnMap = false))
    }

    @Test
    fun placeholderCaption() {
        // Noon UTC on 4 Jul 2019 is 4 Jul in any zone from UTC−11 to UTC+11.
        val c = photoCaption(GPhotosPersonPhoto(taken = 1562241600000, city = "Vienna"))
        assertEquals("4 Jul 2019 · Vienna", c)
        assertTrue(!photoCaption(GPhotosPersonPhoto(taken = 1562241600000)).contains("·"))
    }
}
