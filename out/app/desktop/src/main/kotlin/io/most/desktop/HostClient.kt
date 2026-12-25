package io.most.desktop

import io.most.shared.CoreClient
import io.most.shared.CoreError
import io.most.shared.DeviceConnectivity
import io.most.shared.MacNotificationWindow
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.runInterruptible
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.*
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.channels.Channels
import java.nio.channels.ClosedByInterruptException
import java.nio.channels.SocketChannel
import java.nio.file.Path

internal fun messengerHistoryTimeoutMillis(method: String): Long? = when (method) {
    "messenger_history.status" -> 75_000L
    "messenger_history.restore" -> 135_000L
    else -> null
}

/**
 * How long the window waits for one host answer; null when nothing here bounds the request. A method
 * whose Core work has a limit of its own waits past that limit, so the window learns the outcome.
 */
internal fun hostDeadlineMillis(method: String): Long? = when (method) {
    "archive.current.preview", "archive.current.apply", "archive.current.export",
    "archive.current.verify_export" -> null
    "login.wait" -> 30 * 60_000L
    // The browser sign-in stays open for 10 minutes (mux-ai.md "ChatGPT sign-in").
    "muxai.chatgpt.wait" -> 11 * 60_000L
    "desktop.archive.preview", "desktop.archive.apply",
    "directory.import", "directory.import_ready_archive" -> 16 * 60_000L
    // Core gives a network 90 seconds to open a chat or create a group.
    "chat.start", "chat.start_address", "chat.direct_open", "chat.create_group", "person.connect" -> 2 * 60_000L
    // A scanned code may first need a lookup of up to 45 seconds.
    "connect.message" -> 150_000L
    "requests.accept", "requests.decline" -> 75_000L
    // One network lookup, which Core gives 45 seconds.
    "connect.open", "search.network", "person.linkedin_open" -> 75_000L
    // Speech blocks until it ends; the request's own deadline bounds it.
    "desktop.phone.run" -> 3 * 60_000L
    else -> 45_000L
}

/**
 * The Mac helper is waiting because the Keychain item of the secret store key is missing while the
 * store exists (data-model.md, "Secrets"). Only the user's Retry or confirmed Start fresh continues.
 */
internal class KeychainMissingError(message: String) : IOException(message)

/** The host did not answer within the call's deadline, so the outcome of the request is unknown. */
internal class HostDeadlineError : IOException("The Mac sync service did not respond in time.")

/**
 * Bounds one host request. A missed deadline is a failed call, so a caller that lets cancellation
 * through still handles it. Cancellation of the caller stays a cancellation.
 */
internal suspend fun <T : Any> withinHostDeadline(timeoutMillis: Long, request: suspend () -> T): T =
    withTimeoutOrNull(timeoutMillis) { request() } ?: throw HostDeadlineError()

/** Reads the host's newline-separated JSON frames. Bytes that follow a frame stay buffered for the next one. */
internal class HostFrames(private val input: InputStream, private val limit: Int = 8 * 1024 * 1024) {
    private val buffer = ByteArray(16 * 1024)
    private var start = 0
    private var end = 0

    fun next(): JsonObject {
        val frame = ByteArrayOutputStream()
        while (true) {
            if (start == end) {
                start = 0
                end = input.read(buffer).coerceAtLeast(0)
                if (end == 0) throw IOException("The Mac sync service disconnected.")
            }
            var newline = start
            while (newline < end && buffer[newline] != NEWLINE) newline++
            if (frame.size() + (newline - start) >= limit) {
                throw IOException("The Mac sync service response exceeded the size limit.")
            }
            frame.write(buffer, start, newline - start)
            if (newline < end) {
                start = newline + 1
                return Json.parseToJsonElement(frame.toString(Charsets.UTF_8)).jsonObject
            }
            start = end
        }
    }

    private companion object {
        const val NEWLINE = '\n'.code.toByte()
    }
}

internal class HostClient(private val path: Path, private val synthetic: Boolean) : CoreClient {
    private val address = UnixDomainSocketAddress.of(path)
    private val coreEvents = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
    override val events = coreEvents.asSharedFlow()
    private val networkPath = MutableStateFlow(DeviceConnectivity.Unknown)
    val connectivity = networkPath.asStateFlow()

    override suspend fun call(method: String, params: JsonObject): JsonElement {
        suspend fun request() = runInterruptible(Dispatchers.IO) {
            connect(method, params) { frames -> result(frames.next()) }.also {
                if (synthetic) println("Shared Core call: $method")
            }
        }
        messengerHistoryTimeoutMillis(method)?.let { timeout ->
            return withTimeoutOrNull(timeout) { request() }
                ?: throw IOException("Messenger did not confirm the outcome. Check backup status before trying another PIN.")
        }
        val deadline = hostDeadlineMillis(method) ?: return request()
        return withinHostDeadline(deadline) { request() }
    }

    suspend fun collectEvents(onConnected: () -> Unit) = coroutineScope {
        val eventQueue = Channel<JsonObject>(64)
        val reader = launch(Dispatchers.IO) {
            try {
                SocketChannel.open(StandardProtocolFamily.UNIX).use { channel ->
                    val subscription = buildJsonObject {
                        if (!synthetic && MacNotificationWindow.prepare()) put("window_notifications", true)
                    }
                    runInterruptible { sendRequest(channel, "desktop.subscribe", subscription) }
                    readHostEvents(HostFrames(Channels.newInputStream(channel)), eventQueue::send)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                eventQueue.close(error)
            } finally {
                eventQueue.close()
            }
        }
        try {
            for (frame in eventQueue) {
                val type = frame["type"]?.jsonPrimitive?.content
                if (type == "desktop.network_path") {
                    networkPath.value = when (frame["available"]?.jsonPrimitive?.booleanOrNull) {
                        true -> DeviceConnectivity.Connected
                        false -> DeviceConnectivity.NoNetworkPath
                        null -> DeviceConnectivity.Unknown
                    }
                } else {
                    if (type == "desktop.connected") onConnected()
                    coreEvents.emit(frame)
                }
            }
        } finally {
            networkPath.value = DeviceConnectivity.Unknown
            reader.cancel()
            eventQueue.cancel()
        }
    }

    private suspend fun readHostEvents(frames: HostFrames, send: suspend (JsonObject) -> Unit) {
        result(runInterruptible { frames.next() })
        send(buildJsonObject { put("type", "desktop.connected") })
        while (true) {
            val frame = runInterruptible { frames.next() }
            when (frame["type"]?.jsonPrimitive?.content) {
                "desktop.heartbeat" -> Unit
                "desktop.notification.window" -> {
                    if (!synthetic) (frame["request"] as? JsonPrimitive)?.contentOrNull?.let { request ->
                        MacNotificationWindow.deliver(request, path.toString())
                    }
                }
                else -> send(frame)
            }
        }
    }

    /**
     * A failed connection is distinct from a server rejection. Callers must
     * not replay a mutation when the Core result could have been lost.
     *
     * An interrupted channel fails with an IOException. It is reported as the interruption it is, so
     * runInterruptible answers a missed deadline or a cancelled caller with a cancellation.
     */
    private fun <T> connect(method: String, params: JsonObject, consume: (HostFrames) -> T): T {
        try {
            return SocketChannel.open(StandardProtocolFamily.UNIX).use { channel ->
                sendRequest(channel, method, params)
                consume(HostFrames(Channels.newInputStream(channel)))
            }
        } catch (error: ClosedByInterruptException) {
            throw InterruptedException().apply { initCause(error) }
        }
    }

    private fun sendRequest(channel: SocketChannel, method: String, params: JsonObject) {
        val request = buildJsonObject {
            put("method", method)
            put("params", params)
        }
        channel.connect(address)
        Channels.newOutputStream(channel).write((request.toString() + "\n").encodeToByteArray())
    }

    private fun result(frame: JsonObject): JsonElement {
        if (frame["host_state"]?.jsonPrimitive?.contentOrNull == "keychain_missing") {
            throw KeychainMissingError(frame["error"]?.jsonPrimitive?.contentOrNull
                ?: "mux can't read its saved logins (Keychain item missing)")
        }
        if (frame["ok"]?.jsonPrimitive?.booleanOrNull != true) {
            throw CoreError(
                frame["error"]?.jsonPrimitive?.contentOrNull ?: "Core rejected the request.",
                frame["error_code"]?.jsonPrimitive?.contentOrNull,
            )
        }
        return frame["result"] ?: JsonNull
    }
}
