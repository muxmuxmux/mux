package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

// Where people live on the Map and the profile (graph.md "Where people live"), with fictional people.
class LocationPickerTest {
    @Test
    fun facesAreStyledByTier() {
        assertEquals(FaceStyle(1f, dashed = false, halo = false), faceStyle("certain"))
        assertTrue(faceStyle("likely").dashed)
        val guess = faceStyle("guess")
        assertTrue(guess.halo && guess.alpha < 1f && !guess.dashed)
    }

    @Test
    fun guessesCanBeHidden() {
        val alice = GraphMapPerson(1, "Alice", lat = 48.0, lon = 16.0, city = "Vienna", tier = "certain")
        val bob = GraphMapPerson(2, "Bob", lat = 50.0, lon = 18.0, city = "Vienna", tier = "guess")
        val dave = GraphMapPerson(3, "Dave", lat = 45.0, lon = -76.0, city = "Ontario", tier = "guess", precision = "region")
        val d = GraphMapData(state = "on", people = mapOf("1" to alice, "2" to bob, "3" to dave), bands = mapOf(
            "city" to listOf(GraphMapCluster("a", "Vienna", 49.0, 17.0, 2, listOf(1, 2)), GraphMapCluster("b", "Ontario", 45.0, -76.0, 1, listOf(3)))))
        val out = withoutGuesses(d)
        assertEquals(setOf("1"), out.people.keys)
        val city = out.bands["city"]!!
        assertEquals(1, city.size)
        assertEquals(listOf(1L), city[0].people)
        assertEquals(1, city[0].count)
        assertEquals(48.0, city[0].lat)
    }

    @Test
    fun wordsForPlaces() {
        assertEquals("City · likely", locationLine("city", "likely"))
        assertEquals("Region · guess", locationLine("region", "guess"))
        assertEquals("Ottawa, Ontario", locationName(GraphLocationPlace(label = "Ottawa", city = "Ottawa", region = "Ontario")))
        assertEquals("Ontario", locationName(GraphLocationPlace(label = "Ontario", region = "Ontario")))
        assertEquals("Approximate: region only", approximateNote("region"))
        assertFalse(approximateNote("exact") != null)
    }
}
