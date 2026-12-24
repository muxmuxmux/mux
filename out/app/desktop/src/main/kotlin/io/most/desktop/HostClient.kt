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
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.channels.Channels
import java.nio.channels.SocketChannel
import java.nio.file.Path

internal fun messengerHistoryTimeoutMillis(method: String): Long? = when (method) {
    "messenger_history.status" -> 75_000L
    "messenger_history.restore" -> 135_000L
    else -> null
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

internal class HostClient(private val path: Path, private val synthetic: Boolean) : CoreClient {
    private val address = UnixDomainSocketAddress.of(path)
    private val coreEvents = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
    override val events = coreEvents.asSharedFlow()
    private val networkPath = MutableStateFlow(DeviceConnectivity.Unknown)
    val connectivity = networkPath.asStateFlow()

    override suspend fun call(method: String, params: JsonObject): JsonElement {
        suspend fun request() = runInterruptible(Dispatchers.IO) {
            connect(method, params) { input -> result(readFrame(input)) }.also {
                if (synthetic) println("Shared Core call: $method")
            }
        }
        messengerHistoryTimeoutMillis(method)?.let { timeout ->
            return withTimeoutOrNull(timeout) { request() }
                ?: throw IOException("Messenger did not confirm the outcome. Check backup status before trying another PIN.")
        }
        return when (method) {
            "archive.current.preview", "archive.current.apply", "archive.current.export",
            "archive.current.verify_export" -> request()
            else -> withinHostDeadline(when (method) {
                "login.wait" -> 30 * 60_000L
                "desktop.archive.preview", "desktop.archive.apply" -> 16 * 60_000L
                // Speech blocks until it ends; the request's own deadline bounds it.
                "desktop.phone.run" -> 3 * 60_000L
                else -> 45_000L
            }) { request() }
        }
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
                    readHostEvents(Channels.newInputStream(channel).buffered(), eventQueue::send)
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

    private suspend fun readHostEvents(input: BufferedInputStream, send: suspend (JsonObject) -> Unit) {
        result(runInterruptible { readFrame(input) })
        send(buildJsonObject { put("type", "desktop.connected") })
        while (true) {
            val frame = runInterruptible { readFrame(input) }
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
     */
    private fun <T> connect(method: String, params: JsonObject, consume: (BufferedInputStream) -> T): T {
        return SocketChannel.open(StandardProtocolFamily.UNIX).use { channel ->
            sendRequest(channel, method, params)
            consume(Channels.newInputStream(channel).buffered())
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
