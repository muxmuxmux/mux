package io.most.shared

import java.io.ByteArrayInputStream
import java.io.InputStream
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class BoundedDownloadTest {
    /** A body that never ends, counting what was taken from it. */
    private class Endless : InputStream() {
        var taken = 0L
        override fun read(): Int {
            taken++
            return 0x41
        }
        override fun read(b: ByteArray, off: Int, len: Int): Int {
            b.fill(0x41, off, off + len)
            taken += len
            return len
        }
    }

    @Test
    fun bodyUpToTheLimitIsReturnedWhole() {
        val body = ByteArray(200_000) { (it % 251).toByte() }
        assertContentEquals(body, ByteArrayInputStream(body).readAtMost(200_000))
        assertContentEquals(body, ByteArrayInputStream(body).readAtMost(Long.MAX_VALUE))
        assertContentEquals(ByteArray(0), ByteArrayInputStream(ByteArray(0)).readAtMost(0))
    }

    @Test
    fun bodyOverTheLimitIsRefused() {
        val body = ByteArray(200_001)
        assertNull(ByteArrayInputStream(body).readAtMost(200_000))
        assertNull(ByteArrayInputStream(byteArrayOf(1)).readAtMost(0))
    }

    @Test
    fun anAddressThatCannotBeFetchedIsNoBody() {
        for (url in listOf("", "not a url", "nosuchscheme://example.com/a.gif", "mailto:alice@example.com")) {
            assertNull(httpGet(url), url)
        }
    }

    @Test
    fun oversizedBodyIsAbandonedNearTheLimit() {
        val limit = 5 * MiB
        val endless = Endless()
        assertNull(endless.readAtMost(limit))
        assertTrue(endless.taken <= limit + MiB, "took ${endless.taken} bytes")
    }
}
