package io.most.app

import io.most.shared.networkSpec
import io.most.shared.rethrowCancellation
import io.most.shared.sourceLabel
import io.most.shared.type
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull

@Serializable
internal data class OngoingConnectionSnapshot(
    val state: String = "startup",
    val providers: List<OngoingConnectionProvider> = emptyList(),
)

@Serializable
internal data class OngoingConnectionProvider(val provider: String, val counts: Map<String, Int>)

internal data class OngoingConnectionNotice(
    val title: String,
    val body: String,
    val details: List<String> = emptyList(),
    val mcp: Boolean = false,
)

internal val PublicConnectionNotice = OngoingConnectionNotice(
    title = "Mux background connection",
    body = "Mux is running in the background",
)

private val connectionStates = linkedMapOf(
    "attention" to "needs attention",
    "connecting" to "connecting",
    "offline" to "offline",
    "connected" to "connected",
    "available" to "available",
    "unknown" to "status unknown",
)

private fun connectionCounts(counts: Map<String, Int>): List<String> =
    connectionStates.mapNotNull { (state, label) -> counts[state]?.takeIf { it > 0 }?.let { "$it $label" } }

private fun providerLabel(provider: String): String = when (provider) {
    "androidcalllog" -> "Call history"
    "quickshare" -> "Quick Share"
    "calendarfeed" -> "Calendar subscriptions"
    else -> networkSpec(provider)?.label ?: sourceLabel(provider) ?: "Other sources"
}

internal fun ongoingConnectionNotice(snapshot: OngoingConnectionSnapshot, mcp: Boolean): OngoingConnectionNotice {
    val title = "Mux connection status"
    when (snapshot.state) {
        "private" -> return PublicConnectionNotice.copy(mcp = mcp)
        "startup" -> return OngoingConnectionNotice(title, "Checking connections…", mcp = mcp)
        "ready" -> Unit
        else -> return OngoingConnectionNotice(title, "Connection status unavailable", mcp = mcp)
    }
    val totals = mutableMapOf<String, Int>()
    val groups = mutableMapOf<String, MutableMap<String, Int>>()
    for (provider in snapshot.providers) {
        val counts = groups.getOrPut(providerLabel(provider.provider)) { mutableMapOf() }
        for ((status, count) in provider.counts) {
            if (status !in connectionStates || count <= 0) continue
            totals[status] = totals.getOrDefault(status, 0) + count
            counts[status] = counts.getOrDefault(status, 0) + count
        }
    }
    val summary = connectionCounts(totals)
    val rows = groups.entries.filter { it.value.isNotEmpty() }.sortedWith(
        compareBy<Map.Entry<String, MutableMap<String, Int>>> {
            connectionStates.keys.indexOfFirst { status -> status in it.value }
        }.thenBy { it.key },
    )
    val maxRows = 8
    val details = buildList {
        if (summary.size > 2) add(summary.joinToString(" · "))
        for ((name, counts) in rows.take(maxRows)) add("$name · ${connectionCounts(counts).joinToString(", ")}")
        val extra = rows.size - maxRows
        if (extra > 0) add(if (extra == 1) "1 more provider in Mux" else "$extra more providers in Mux")
        if (mcp) add("MCP server is available")
    }
    return OngoingConnectionNotice(title, summary.take(2).joinToString(" · ").ifEmpty { "No connections set up" }, details, mcp)
}

/** Raw events often repeat the same status while updating provider detail. */
private class OngoingConnectionEvents {
    private val accounts = mutableMapOf<String, List<JsonPrimitive?>>()
    private val networks = mutableMapOf<String, List<JsonPrimitive?>>()
    private var ready = false
    var incognito: Boolean? = null
        private set

    fun changes(event: JsonObject): Boolean = when (event.type()) {
        "core.ready" -> (!ready).also { ready = true }
        "settings.changed" -> {
            val current = (event["settings"] as? JsonObject)?.field("incognito")?.booleanOrNull
            (current != null && current != incognito).also { if (current != null) incognito = current }
        }
        "account.changed" -> {
            val a = event["account"] as? JsonObject
            val id = a?.field("id")?.content
            if (a == null || id.isNullOrBlank()) false
            else {
                val fields = listOf(a.field("network"), a.field("state"), a.field("logged_out_locally"),
                    (a["attention"] as? JsonObject)?.field("reason"))
                accounts.put(id, fields) != fields
            }
        }
        "account.removed" -> {
            val id = event.field("account_id")?.content
            id != null && accounts.put(id, emptyList()) != emptyList<JsonPrimitive?>()
        }
        "network.changed" -> {
            val n = event["network"] as? JsonObject
            val id = n?.field("id")?.content
            if (n == null || id.isNullOrBlank()) false
            else {
                // The status read only uses adapter availability. Configuration strings and errors
                // never become notification content or cause a read on every repeated health report.
                val running = listOf(n.field("running"))
                networks.put(id, running) != running
            }
        }
        else -> false
    }

    private fun JsonObject.field(key: String): JsonPrimitive? = this[key] as? JsonPrimitive
}

/** Both event collection and the final publication run in the caller's service scope. */
internal suspend fun observeOngoingConnections(
    events: SharedFlow<JsonObject>,
    read: suspend () -> OngoingConnectionSnapshot,
    publish: (OngoingConnectionSnapshot) -> Unit,
) = coroutineScope {
    val refresh = Channel<Unit>(Channel.CONFLATED)
    val state = OngoingConnectionEvents()
    var generation = 0L
    launch(start = CoroutineStart.UNDISPATCHED) {
        events.collect { event ->
            if (state.changes(event)) {
                generation++
                if (state.incognito == true) publish(OngoingConnectionSnapshot("private"))
                refresh.trySend(Unit)
            }
        }
    }
    refresh.trySend(Unit)
    refresh.receiveAsFlow().collectLatest {
        val stamp = generation
        val value = if (state.incognito == true) OngoingConnectionSnapshot("private") else try {
            read()
        } catch (e: Exception) {
            e.rethrowCancellation()
            OngoingConnectionSnapshot("unavailable")
        }
        currentCoroutineContext().ensureActive()
        if (stamp == generation) publish(value)
    }
}
