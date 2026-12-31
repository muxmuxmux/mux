package io.most.shared

import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

class CurrentLocationRequestTest {
    @Test
    fun emptyAndTimedOutSourcesFallThroughToTheFirstFix() = runTest {
        val calls = mutableListOf<String>()
        val fix = firstCurrentLocation(listOf("fused", "gps", "network", "unused"), 80L) { source ->
            calls.add(source)
            when (source) {
                "fused" -> null
                "gps" -> awaitCancellation()
                else -> "fixture fix"
            }
        }

        assertEquals("fixture fix", fix)
        assertEquals(listOf("fused", "gps", "network"), calls)
        assertEquals(80L, testScheduler.currentTime)
    }

    @Test
    fun closingThePickerCancelsTheLookupWithoutTryingAnotherSource() = runTest {
        val calls = mutableListOf<String>()
        val lookup = launch {
            firstCurrentLocation<String, String>(listOf("gps", "network"), 80L) { source ->
                calls.add(source)
                awaitCancellation()
            }
        }

        testScheduler.runCurrent()
        lookup.cancelAndJoin()
        assertEquals(listOf("gps"), calls)
    }
}
