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
    fun placeholderCaption() {
        // Noon UTC on 4 Jul 2019 is 4 Jul in any zone from UTC−11 to UTC+11.
        val c = photoCaption(GPhotosPersonPhoto(taken = 1562241600000, city = "Vienna"))
        assertEquals("4 Jul 2019 · Vienna", c)
        assertTrue(!photoCaption(GPhotosPersonPhoto(taken = 1562241600000)).contains("·"))
    }
}
