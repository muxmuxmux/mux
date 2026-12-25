package io.most.app.steam

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class SteamRetryTest {
    @Test
    fun reconnectingWaitsOnceOnlineAndForANetworkOtherwise() = runBlocking {
        val pauses = ArrayList<Long>()
        waitToReconnect(online = { true }) { pauses += it }
        assertEquals(listOf(30_000L), pauses)

        pauses.clear()
        waitToReconnect(online = { pauses.size >= 4 }) { pauses += it }
        assertEquals(List(4) { 30_000L }, pauses)
    }

    @Test
    fun aStoreErrorAtTheStartIsRetriedWithLongerWaits() = runBlocking {
        val pauses = ArrayList<Long>()
        var failures = 0
        var reads = 0
        val accounts = readUntilAnswered({ pauses += it }, { failures++ }) {
            if (++reads <= 7) throw IOException("the store is busy")
            listOf("steam/1")
        }
        assertEquals(listOf("steam/1"), accounts)
        assertEquals(7, failures)
        assertEquals(listOf(30L, 60L, 120L, 240L, 480L, 960L, 960L).map { it * 1_000 }, pauses)
    }

    @Test
    fun cancellationEndsTheRetries() = runBlocking {
        val failure = runCatching {
            readUntilAnswered<Unit>({ error("no wait") }, { error("not a failure") }) { throw CancellationException("stopped") }
        }.exceptionOrNull()
        assertTrue(failure is CancellationException)
    }
}
