package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ReleaseHistoryScreen(
    history: ReleaseHistory,
    openedThrough: String?,
    progress: ReleaseHistoryProgress,
    onBack: () -> Unit,
) {
    val list = rememberLazyListState()
    val active = LocalScreenActive.current
    val latest = history.latest?.label
    val dividerAfter = history.dividerAfter(openedThrough)
    LaunchedEffect(history, list, active) {
        if (!active || latest == null) return@LaunchedEffect
        snapshotFlow { list.layoutInfo.visibleItemsInfo.any { it.key == latest } }.first { it }
        progress.recordDisplayed(history)
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text(ChangelogTitle) }, navigationIcon = {
            IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back") }
        })
    }) { insets ->
        LazyColumn(Modifier.fillMaxSize(), state = list,
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = insets.calculateTopPadding() + 12.dp,
                bottom = insets.calculateBottomPadding() + 16.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            if (history.entries.isEmpty()) item("empty") { Text("Release notes are unavailable.") }
            history.entries.forEach { note ->
                item(note.version.label) {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Text(note.version.label, Modifier.weight(1f).semantics { heading() },
                                style = MaterialTheme.typography.titleMedium)
                            releaseDateLabel(note.date)?.let { date ->
                                Text(date, Modifier.weight(1f), textAlign = TextAlign.End,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall)
                            }
                        }
                        if (note.archived) Text("Archived build", color = MaterialTheme.colorScheme.onSurfaceVariant,
                            style = MaterialTheme.typography.labelMedium)
                        if (note.summaries.isEmpty()) Text("Release notes are unavailable.", color = MaterialTheme.colorScheme.onSurfaceVariant)
                        note.summaries.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
                    }
                }
                if (note.version == dividerAfter) item("new") { NewReleaseDivider() }
            }
        }
    }
}

@Composable
private fun NewReleaseDivider() {
    Row(Modifier.fillMaxWidth().clearAndSetSemantics {
        heading()
        contentDescription = "New releases above"
    }, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        HorizontalDivider(Modifier.weight(1f))
        Text("NEW", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
        HorizontalDivider(Modifier.weight(1f))
    }
}
