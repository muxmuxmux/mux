package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.IOException

class ArrivalHintsTest {
    @Test fun aFailedScanKeepsItsHintsForTheNextOne() {
        val hints = ArrivalHints<String>()
        hints.add("Alice's tablet")
        assertThrows(IOException::class.java) {
            hints.handOver<Unit> {
                hints.add("Bob's phone") // posted while the scan runs
                throw IOException("the core did not answer")
            }
        }
        assertEquals(listOf("Alice's tablet", "Bob's phone"), hints.handOver { it })
        assertEquals(emptyList<String>(), hints.handOver { it })
    }

    @Test fun onlyTheNewestHintsWait() {
        val hints = ArrivalHints<Int>()
        for (i in 1..250) hints.add(i)
        assertEquals((51..250).toList(), hints.handOver { it })
    }
}
