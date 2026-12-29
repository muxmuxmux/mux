package io.most.shared

import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.Proxy
import java.net.URI
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.runInterruptible
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.put

/** Foreground HTTPS transport for the opt-in, read-only application server. */
class HttpsCoreClient internal constructor(
    origin: URI,
    private val deviceCredential: String,
    private val open: (URL) -> HttpsURLConnection,
) : CoreClient {
    constructor(origin: URI, deviceCredential: String) : this(origin, deviceCredential, { url ->
        url.openConnection(Proxy.NO_PROXY) as HttpsURLConnection
    })

    private val endpoint: URL = run {
        require(origin.scheme == "https" && origin.host in setOf("127.0.0.1", "[::1]", "::1") &&
            origin.port in 1..65535 && origin.userInfo == null && origin.rawQuery == null &&
            origin.rawFragment == null && origin.rawPath in setOf("", "/")) {
            "Use the HTTPS origin of the private loopback Mux server."
        }
        require(deviceCredential.matches(Regex("[A-Za-z0-9_-]{43}"))) { "Invalid Mux device credential." }
        origin.resolve("/api/v$AppServerProtocolVersion").toURL()
    }

    // This transport serves snapshots. It never opens a subscription or polls on its own.
    override val events: SharedFlow<JsonObject> = MutableSharedFlow()

    override suspend fun call(method: String, params: JsonObject): JsonElement {
        when (method) {
            AppServerInfoMethod -> if (params.isNotEmpty()) invalidParams()
            AppServerInboxMethod -> {
                val limit = params["limit"]
                if (params.keys.any { it != "limit" } || limit != null &&
                    (limit !is JsonPrimitive || limit.isString || (limit.intOrNull ?: 0) !in 1..AppServerMaxInbox)) invalidParams()
            }
            else -> throw CoreError("This server does not offer that operation.", "operation_denied")
        }
        val body = buildJsonObject { put("method", method); put("params", params) }.toString().encodeToByteArray()
        return runInterruptible(Dispatchers.IO) {
            val connection = open(endpoint)
            try {
                connection.requestMethod = "POST"
                connection.instanceFollowRedirects = false
                connection.useCaches = false
                connection.connectTimeout = 3_000
                connection.readTimeout = 10_000
                connection.doOutput = true
                connection.setFixedLengthStreamingMode(body.size)
                connection.setRequestProperty("Content-Type", "application/json")
                connection.setRequestProperty("Accept", "application/json")
                connection.setRequestProperty("Connection", "close")
                connection.setRequestProperty("Authorization", "Bearer $deviceCredential")
                connection.outputStream.use { it.write(body) }
                val status = connection.responseCode
                if (status == 401) {
                    throw CoreError("Device authorization is required.", "device_unauthorized")
                }
                if (status in 300..399 || status == 404) {
                    throw CoreError("This origin did not serve the Mux application protocol.", "protocol_unavailable")
                }
                val stream = if (status in 200..299) connection.inputStream else connection.errorStream
                val result = stream?.use { readFrame(it) }
                if (status !in 200..299 || (result?.get("ok") as? JsonPrimitive)?.booleanOrNull != true) {
                    throw CoreError(
                        (result?.get("error") as? JsonPrimitive)?.contentOrNull ?: "The Mux server is unavailable.",
                        (result?.get("error_code") as? JsonPrimitive)?.contentOrNull ?: "server_unavailable",
                    )
                }
                result?.get("result") ?: JsonNull
            } finally {
                connection.disconnect()
            }
        }
    }

    private fun invalidParams(): Nothing = throw CoreError("Invalid application request parameters.", "invalid_params")

    private fun readFrame(stream: InputStream): JsonObject {
        val result = ByteArrayOutputStream()
        val buffer = ByteArray(4096)
        while (true) {
            val count = stream.read(buffer)
            if (count < 0) break
            if (result.size() + count > 256 * 1024) {
                throw CoreError("The Mux response exceeded the allowed size.", "response_too_large")
            }
            result.write(buffer, 0, count)
        }
        return runCatching { MostJson.parseToJsonElement(result.toByteArray().decodeToString()) as? JsonObject }
            .getOrNull() ?: throw CoreError("The Mux server returned an invalid response.", "invalid_response")
    }
}
