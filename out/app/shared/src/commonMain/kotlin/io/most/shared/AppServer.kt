package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal const val AppServerProtocolVersion = 1
internal const val AppServerInfoMethod = "server.info"
internal const val AppServerInboxMethod = "server.inbox"
internal const val AppServerMaxInbox = 50

@Serializable
data class AppServerInfo(
    val protocolVersion: Int,
    val coreVersion: String,
    val capabilities: List<String>,
    val deviceId: String? = null,
)

@Serializable
data class AppServerConversation(
    val id: Long,
    val kind: String,
    val title: String,
    val lastActivityTs: Long,
    val unreadCount: Int,
)

/** Read the shared protocol before enabling features advertised by this Core host. */
suspend fun Api.appServerInfo(): AppServerInfo {
    val info: AppServerInfo = client.request(AppServerInfoMethod)
    if (info.protocolVersion != AppServerProtocolVersion) {
        throw CoreError("This Mux server uses an unsupported application protocol.", "protocol_unavailable")
    }
    return info
}

/** The bounded chat snapshot advertised by the headless server's inbox.read capability. */
suspend fun Api.appServerInbox(limit: Int = 20): List<AppServerConversation> {
    require(limit in 1..AppServerMaxInbox) { "The inbox limit must be between 1 and 50." }
    return client.request(AppServerInboxMethod, buildJsonObject { put("limit", limit) })
}
