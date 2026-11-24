package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * The Merge contacts screen (people.md): search persons and identities across all networks, select
 * several and merge them. Opened from a person, that person is preselected.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MergeScreen(
    api: Api,
    preselect: List<Long>,
    onBack: () -> Unit,
    onDone: (Long) -> Unit,
) {
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    val selected = remember { mutableStateListOf<PersonSummary>() }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(preselect) {
        for (id in preselect) {
            try {
                val p = api.person(id)
                if (selected.none { it.id == p.id }) {
                    selected.add(PersonSummary(p.id, p.displayName, p.avatar, p.isSelf, p.networks, p.identities))
                }
            } catch (e: Exception) { e.rethrowCancellation();
                error = e.message
            }
        }
    }
    LaunchedEffect(query) {
        delay(if (query.isBlank()) 0 else 250)
        results = try { api.searchPeople(query, limit = 80) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; emptyList() }
    }
    // Live network results, so a person with no chat can be merged in (directory.md "People search").
    val (_, live) = rememberPeopleSearch(api, query, "merge")

    fun toggle(p: PersonSummary) {
        val i = selected.indexOfFirst { it.id == p.id }
        if (i >= 0) selected.removeAt(i) else selected.add(p)
    }

    Scaffold(topBar = {
        TopAppBar(
            title = { Text("Merge contacts") },
            navigationIcon = { TextButton(onClick = onBack) { Text("Back") } },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (selected.isNotEmpty()) {
                SectionLabel("Selected (${selected.size})")
                for (p in selected.toList()) {
                    PersonRow(p, api, onClick = { toggle(p) }, trailing = {
                        TextButton(onClick = { toggle(p) }) { Text("Remove") }
                    })
                }
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), horizontalArrangement = Arrangement.End) {
                    Button(enabled = !busy && selected.size >= 2, onClick = {
                        busy = true
                        scope.launch {
                            try {
                                onDone(api.merge(selected.map { it.id }).personId)
                            } catch (e: Exception) { e.rethrowCancellation();
                                error = e.message
                            }
                            busy = false
                        }
                    }) { Text("Merge ${selected.size}") }
                }
                HorizontalDivider()
            }
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text("Search by name, phone, email or handle") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            )
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            LazyColumn(Modifier.fillMaxSize()) {
                items(results, key = { it.id }) { p ->
                    val isSel = selected.any { it.id == p.id }
                    PersonRow(p, api, onClick = { toggle(p) }, trailing = {
                        Checkbox(checked = isSel, onCheckedChange = { toggle(p) })
                    })
                    HorizontalDivider(thickness = 0.5.dp)
                }
                livePickSections(api, live, (results + selected).map { it.id }.toSet()) { p -> if (selected.none { it.id == p.id }) selected.add(p) }
            }
        }
    }
}

