package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class MapViewTilesTest {
    private val a = Triple(5, 1, 2)
    private val b = Triple(5, 2, 2)

    /** A tile server whose answers the test gives. */
    private class Server {
        val asked = mutableListOf<Triple<Int, Int, Int>>()
        private val answers = HashMap<Triple<Int, Int, Int>, CompletableDeferred<String?>>()
        fun answer(tile: Triple<Int, Int, Int>) = answers.getOrPut(tile) { CompletableDeferred() }
        val load: suspend (Int, Int, Int) -> String? = { z, x, y ->
            val tile = Triple(z, x, y)
            asked += tile
            answer(tile).await()
        }
    }

    @Test
    fun aTileStillOnScreenKeepsLoadingWhenTheMapMoves() = runTest {
        val server = Server()
        val loads = MapViewTileLoads<String>(backgroundScope)
        loads.show(listOf(a), server.load)
        runCurrent()
        loads.show(listOf(a, b), server.load)
        runCurrent()
        assertEquals(listOf(a, b), server.asked, "the tile under way is not asked for twice")
        server.answer(a).complete("A")
        runCurrent()
        assertEquals("A", loads.tiles["5/1/2"])
        assertFalse(loads.tiles.containsKey("5/2/2"), "a tile without an answer has no entry")
    }

    @Test
    fun aTileThatLeftTheScreenWhileLoadingLoadsWhenItReturns() = runTest {
        val server = Server()
        val loads = MapViewTileLoads<String>(backgroundScope)
        loads.show(listOf(a), server.load)
        runCurrent()
        loads.show(listOf(b), server.load)
        runCurrent()
        loads.show(listOf(a), server.load)
        runCurrent()
        assertEquals(listOf(a, b, a), server.asked)
        server.answer(a).complete("A")
        server.answer(b).complete("B")
        runCurrent()
        assertEquals("A", loads.tiles["5/1/2"])
        assertFalse(loads.tiles.containsKey("5/2/2"), "a load stops once its tile is off screen")
    }

    @Test
    fun aTileBackOnScreenBeforeItsStoppedLoadEndsHasOneNewLoad() = runTest {
        val server = Server()
        val loads = MapViewTileLoads<String>(backgroundScope)
        loads.show(listOf(a), server.load)
        runCurrent()
        loads.show(listOf(b), server.load)
        loads.show(listOf(a), server.load)
        runCurrent()
        loads.show(listOf(a), server.load)
        runCurrent()
        assertEquals(listOf(a, a), server.asked)
        server.answer(a).complete("A")
        runCurrent()
        assertEquals("A", loads.tiles["5/1/2"])
    }

    @Test
    fun anAnsweredTileIsNotAskedForAgain() = runTest {
        val server = Server()
        val loads = MapViewTileLoads<String>(backgroundScope)
        server.answer(a).complete("A")
        server.answer(b).complete(null)
        loads.show(listOf(a, b, a), server.load)
        runCurrent()
        loads.show(listOf(b), server.load)
        loads.show(listOf(a, b), server.load)
        runCurrent()
        assertEquals(listOf(a, b), server.asked)
        assertEquals("A", loads.tiles["5/1/2"])
        assertTrue(loads.tiles.containsKey("5/2/2"))
        assertNull(loads.tiles["5/2/2"], "a tile that could not be loaded stays empty")
    }

    @Test
    fun aLongPanLetsGoOfTheTilesSeenLongestAgo() = runTest {
        val server = Server()
        val loads = MapViewTileLoads<String>(backgroundScope, offScreen = 2)
        val row = (0..5).map { Triple(5, it, 2) }
        for (tile in row) server.answer(tile).complete("${tile.second}")
        for (x in 0..3) {
            loads.show(row.subList(x, x + 2), server.load)
            runCurrent()
        }
        assertEquals(setOf("5/1/2", "5/2/2", "5/3/2", "5/4/2"), loads.tiles.keys.toSet())

        // Back to the start: what is on screen is never let go of, however little is kept.
        loads.show(row, server.load)
        runCurrent()
        assertEquals(row.map { "${it.second}" }, row.map { loads.tiles["5/${it.second}/2"] })
        assertEquals(2, server.asked.count { it == row[0] }, "a tile let go of loads again")
        assertEquals(1, server.asked.count { it == row[1] })
    }
}
