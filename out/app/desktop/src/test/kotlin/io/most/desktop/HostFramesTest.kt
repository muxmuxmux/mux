package io.most.desktop

import kotlinx.serialization.json.jsonPrimitive
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class HostFramesTest {
    /** Hands out at most [step] bytes a read, as a socket may. */
    private class Trickle(bytes: ByteArray, private val step: Int) : InputStream() {
        private val source = ByteArrayInputStream(bytes)
        override fun read() = source.read()
        override fun read(b: ByteArray, off: Int, len: Int) = source.read(b, off, minOf(len, step))
    }

    private fun HostFrames.text() = next().getValue("text").jsonPrimitive.content

    @Test
    fun framesKeepTheirOrderAndTextHoweverTheBytesArrive() {
        val long = "é".repeat(40_000)
        val bytes = "{\"text\":\"Alice\"}\n{\"text\":\"$long\"}\n{\"text\":\"Bob\"}\n".encodeToByteArray()
        for (step in listOf(1, 7, 16 * 1024, bytes.size)) {
            val frames = HostFrames(Trickle(bytes, step))
            assertEquals("Alice", frames.text())
            assertEquals(long, frames.text())
            assertEquals("Bob", frames.text())
            assertEquals("The Mac sync service disconnected.", assertFailsWith<IOException> { frames.next() }.message)
        }
    }

    @Test
    fun aFrameAtTheLimitIsRefusedAndAnUnfinishedOneIsADisconnect() {
        val frame = "{\"text\":\"Alice\"}"
        assertEquals("Alice", HostFrames(ByteArrayInputStream("$frame\n".encodeToByteArray()), frame.length + 1).text())
        assertEquals("The Mac sync service response exceeded the size limit.", assertFailsWith<IOException> {
            HostFrames(ByteArrayInputStream("$frame\n".encodeToByteArray()), frame.length).next()
        }.message)
        assertEquals("The Mac sync service disconnected.", assertFailsWith<IOException> {
            HostFrames(ByteArrayInputStream(frame.encodeToByteArray())).next()
        }.message)
    }
}
