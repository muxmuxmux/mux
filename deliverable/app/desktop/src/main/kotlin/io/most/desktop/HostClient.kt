package io.most.desktop

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runInterruptible
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.*
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.channels.Channels
import java.nio.channels.SocketChannel
import java.nio.file.Path

internal class RejectedRequest(message: String) : IOException(message)

internal fun JsonElement?.obj() = this as? JsonObject ?: JsonObject(emptyMap())
internal fun JsonElement?.rows() = (this as? JsonArray)?.map { it.obj() }.orEmpty()
internal fun JsonObject.string(key: String) = (this[key] as? JsonPrimitive)?.contentOrNull.orEmpty()
internal fun JsonObject.number(key: String) = (this[key] as? JsonPrimitive)?.longOrNull ?: 0
internal fun JsonObject.flag(key: String) = (this[key] as? JsonPrimitive)?.booleanOrNull == true

internal class HostClient(path: Path) {
    private val address = UnixDomainSocketAddress.of(path)

    suspend fun call(method: String, params: JsonObject = buildJsonObject {}): JsonElement =
        withTimeout(45_000) {
            runInterruptible(Dispatchers.IO) {
                connect(method, params) { input -> result(readFrame(input)) }
            }
        }

    suspend fun events(onConnected: () -> Unit, onEvent: (JsonObject) -> Unit) {
        runInterruptible(Dispatchers.IO) {
            connect("desktop.subscribe", buildJsonObject {}) { input ->
                result(readFrame(input))
                onConnected()
                while (true) onEvent(readFrame(input))
            }
        }
    }

    /**
     * A failed connection is distinct from a server rejection. Callers must
     * not replay a mutation when the Core result could have been lost.
     */
    private fun <T> connect(method: String, params: JsonObject, consume: (BufferedInputStream) -> T): T {
        val request = buildJsonObject {
            put("method", method)
            put("params", params)
        }
        return SocketChannel.open(StandardProtocolFamily.UNIX).use { channel ->
            channel.connect(address)
            Channels.newOutputStream(channel).write((request.toString() + "\n").encodeToByteArray())
            consume(Channels.newInputStream(channel).buffered())
        }
    }

    private fun readFrame(input: BufferedInputStream): JsonObject {
        val bytes = ByteArrayOutputStream()
        repeat(8 * 1024 * 1024) {
            when (val next = input.read()) {
                -1 -> throw IOException("The Mac sync service disconnected.")
                10 -> return Json.parseToJsonElement(bytes.toString(Charsets.UTF_8)).jsonObject
                else -> bytes.write(next)
            }
        }
        throw IOException("The Mac sync service response exceeded the size limit.")
    }

    private fun result(frame: JsonObject): JsonElement {
        if (!frame.flag("ok")) throw RejectedRequest(frame.string("error").ifBlank { "Core rejected the request." })
        return frame["result"] ?: JsonNull
    }
}
