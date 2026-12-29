package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable

@Serializable
internal data class SearchIndexStatus(val state: String, val scanned: Long, val remaining: Boolean) {
    val ready get() = state == "ready" && !remaining
    val summary get() = when {
        remaining -> "Checking index · $scanned entries checked"
        ready -> "Ready"
        else -> "Status unavailable"
    }
}

internal suspend fun Api.searchIndexStatus(): SearchIndexStatus = client.request("search.index.status")

internal suspend fun Api.repairSearchIndex(): SearchIndexStatus = client.request("search.index.repair")

@Composable
internal fun SearchIndexSettings(api: Api) {
    val active = LocalScreenActive.current
    val wake = remember(api, active) { Channel<Unit>(Channel.CONFLATED) }
    var status by remember(api, active) { mutableStateOf<SearchIndexStatus?>(null) }
    var error by remember(api, active) { mutableStateOf<String?>(null) }
    var repairRequested by remember(api, active) { mutableStateOf(false) }
    LaunchedEffect(api, active) {
        if (!active) return@LaunchedEffect
        launch {
            api.client.events.collect { event ->
                if (event.type() == "search.index.changed" || event.type() == "core.ready") wake.trySend(Unit)
            }
        }
        while (true) {
            AppForeground.await()
            val repair = repairRequested
            try {
                status = if (repair) api.repairSearchIndex() else api.searchIndexStatus()
                error = null
            } catch (e: Exception) {
                e.rethrowCancellation()
                status = null
                error = if (repair) "Couldn’t request index repair. Check its status before trying again."
                else "Search index status is unavailable."
            } finally {
                if (repair) repairRequested = false
            }
            if (status?.remaining == true) withTimeoutOrNull(5_000L) { wake.receive() }
            else wake.receive()
        }
    }
    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text("Search index", style = MaterialTheme.typography.titleMedium)
        val problem = error
        if (problem != null) {
            Text(problem, color = MaterialTheme.colorScheme.error)
            TextButton(onClick = { error = null; wake.trySend(Unit) }) { Text("Retry status check") }
        } else {
            Text(if (repairRequested) "Starting repair…" else status?.summary ?: "Loading index status…")
            Text("Repair checks the local index and removes stale entries. Saved messages stay available.",
                style = MaterialTheme.typography.bodySmall)
            TextButton(enabled = active && status?.ready == true && !repairRequested, onClick = {
                repairRequested = true
                wake.trySend(Unit)
            }) { Text("Repair search index") }
        }
    }
}
