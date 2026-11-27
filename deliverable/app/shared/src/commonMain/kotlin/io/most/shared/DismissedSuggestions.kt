package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
private data class DismissedCandidate(
    val id: Long = 0,
    val name: String = "",
    val network: String = "",
    val accountId: String = "",
)

@Serializable
private data class DismissedSuggestion(
    val id: String,
    val at: Long,
    val group: Boolean,
    val candidates: List<DismissedCandidate>,
)

@Serializable
private data class DismissedSuggestionsPage(val rows: List<DismissedSuggestion>, val nextOffset: Int = 0)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DismissedSuggestionsScreen(api: Api, onBack: () -> Unit, onOpenPerson: (Long) -> Unit, onOpenGroup: (Long) -> Unit) {
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val accounts = LocalAccounts.current
    var offset by remember(profileId) { mutableIntStateOf(0) }
    var nextOffset by remember(profileId) { mutableIntStateOf(0) }
    var retry by remember(profileId) { mutableIntStateOf(0) }
    var rows by remember(profileId) { mutableStateOf<List<DismissedSuggestion>>(emptyList()) }
    var loading by remember(profileId) { mutableStateOf(true) }
    var failed by remember(profileId) { mutableStateOf(false) }

    PlatformBackHandler(enabled = LocalScreenActive.current, onBack = onBack)
    LaunchedEffect(api, profileId, offset, retry) {
        loading = true
        failed = false
        try {
            val page = api.client.request<DismissedSuggestionsPage>("people.dismissed_suggestions", buildJsonObject {
                put("profile_id", profileId)
                put("offset", offset)
            })
            rows = if (offset == 0) page.rows else (rows + page.rows).distinctBy { it.id }
            nextOffset = page.nextOffset
        } catch (e: Exception) {
            e.rethrowCancellation()
            failed = true
        } finally {
            loading = false
        }
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text("Dismissed suggestions") }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(rows, key = { it.id }) { row ->
                Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
                    Column(Modifier.padding(vertical = 8.dp)) {
                        Text(
                            "Dismissed · " + calendarDate(row.at, MinuteClock.now),
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 12.dp),
                        )
                        for (candidate in row.candidates) {
                            val open = if (row.group) onOpenGroup else onOpenPerson
                            val click = if (candidate.id == 0L) Modifier else Modifier.clickable { open(candidate.id) }
                            Column(Modifier.fillMaxWidth().then(click).padding(horizontal = 12.dp, vertical = 6.dp)) {
                                Text(candidate.name.ifBlank {
                                    when {
                                        candidate.id == 0L && row.group -> "Group unavailable"
                                        candidate.id == 0L -> "Contact unavailable"
                                        row.group -> "Unnamed group"
                                        else -> "Unknown contact"
                                    }
                                }, style = MaterialTheme.typography.bodyLarge)
                                val details = listOfNotNull(
                                    candidate.network.takeIf { it.isNotBlank() }?.let(::networkLabel),
                                    candidate.accountId.takeIf { it.isNotBlank() }?.let { accountLabel(accounts, it) },
                                ).distinct()
                                if (details.isNotEmpty()) Text(details.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
            }
            item(key = "dismissed-status") {
                when {
                    loading -> Text("Loading…", modifier = Modifier.padding(16.dp))
                    failed -> TextButton(onClick = { retry++ }) { Text("Couldn’t load dismissed suggestions. Retry") }
                    nextOffset > 0 -> TextButton(onClick = { offset = nextOffset }) { Text("Load more") }
                    rows.isEmpty() -> Text("No dismissed suggestions.", modifier = Modifier.padding(16.dp))
                }
            }
        }
    }
}
