package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.serialization.json.put

@Composable
internal fun FollowUpTrackingConnections(
    api: Api, profile: String, followupId: Long, links: List<FollowUpLink>, enabled: Boolean,
    onOpen: (FollowUpLink) -> Unit, onChange: (FollowUpLink, Boolean) -> Unit,
) {
    var choosing by remember(profile, followupId) { mutableStateOf(false) }
    for (source in links) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                if (isMuxLocalLink(source.link)) SettingsRow(source.title, onClick = { onOpen(source) })
                else Text("Tracked item unavailable")
            }
            TextButton(onClick = { onChange(source, true) }, enabled = enabled) { Text("Disconnect") }
        }
    }
    TextButton(onClick = { choosing = true }, enabled = enabled) { Text("Add tracked item") }
    if (choosing && enabled) {
        FollowUpTrackingPicker(api, profile, links.mapTo(mutableSetOf()) { it.conversationId }, onDismiss = { choosing = false }) {
            choosing = false
            onChange(it, false)
        }
    }
}

@Composable
private fun FollowUpTrackingPicker(api: Api, profile: String, attached: Set<Long>, onDismiss: () -> Unit, onPick: (FollowUpLink) -> Unit) {
    var query by remember(profile) { mutableStateOf("") }
    var matches by remember(profile, query) { mutableStateOf<List<FollowUpLink>?>(null) }
    var failed by remember(profile, query) { mutableStateOf(false) }
    LaunchedEffect(api, profile, query) {
        if (query.isNotEmpty()) delay(150)
        try {
            matches = api.client.request("followups.tracking_candidates", followUpParams(profile) { put("query", query) })
        } catch (error: Exception) {
            error.rethrowCancellation()
            failed = true
        }
    }
    val choices = matches?.filterNot { it.conversationId in attached }
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Add tracked item") }, text = {
        Column {
            OutlinedTextField(query, { query = it.take(128) }, singleLine = true,
                label = { Text("Search deliveries and flights") }, modifier = Modifier.fillMaxWidth())
            when {
                failed -> Text("Couldn't load tracked items")
                choices == null -> Text("Checking tracked items…")
                choices.isEmpty() -> Text("No matching tracked items")
                else -> LazyColumn(Modifier.heightIn(max = 280.dp)) {
                    items(choices, key = { it.id }) { source -> SettingsRow(source.title, onClick = { onPick(source) }) }
                }
            }
        }
    }, confirmButton = { TextButton(onClick = onDismiss) { Text("Cancel") } })
}
