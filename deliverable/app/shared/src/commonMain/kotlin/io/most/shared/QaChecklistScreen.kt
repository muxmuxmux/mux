package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun QaChecklistScreen(
    checklist: QaChecklist,
    onBack: () -> Unit,
    onOpen: (QaDestination) -> Unit,
) {
    Scaffold(topBar = {
        TopAppBar(title = { Text("QA checklist") }, navigationIcon = {
            IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back") }
        })
    }) { padding ->
        val pending = checklist.pending
        LazyColumn(Modifier.fillMaxSize().padding(padding)) {
            if (pending.isEmpty()) {
                item { Text("No checks pending.", Modifier.padding(16.dp)) }
            }
            items(pending, key = { it.id }) { check ->
                Row(Modifier.fillMaxWidth().padding(start = 4.dp, end = 16.dp, top = 8.dp)) {
                    Checkbox(
                        checked = false,
                        onCheckedChange = { if (it) checklist.dismiss(check.id) },
                        modifier = Modifier.semantics { contentDescription = "Complete check. ${check.description}" },
                    )
                    Column(Modifier.weight(1f).padding(top = 12.dp)) {
                        Text(check.description, style = MaterialTheme.typography.bodyLarge)
                        check.instructions?.let {
                            Text(it, Modifier.padding(top = 4.dp), style = MaterialTheme.typography.bodyMedium)
                        }
                        // The checklist destination is already open.
                        if (check.destination != QaDestination.Checklist) {
                            TextButton(onClick = { onOpen(check.destination) }) {
                                Text("Open ${check.destination.label}")
                            }
                        }
                    }
                }
                HorizontalDivider()
            }
        }
    }
}
