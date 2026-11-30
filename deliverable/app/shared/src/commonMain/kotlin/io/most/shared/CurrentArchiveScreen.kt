package io.most.shared

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

@Serializable
private data class ImportedPage<T>(val rows: List<T>, @SerialName("next_cursor") val next: Long = 0)

@Serializable
private data class ImportedContact(val id: Long, val name: String, val identities: List<ImportedIdentity>,
    @SerialName("imported_at") val importedAt: Long = 0)

@Serializable
private data class ImportedIdentity(val network: String, val name: String, val fields: List<ImportedField>? = null)

@Serializable
private data class ImportedField(val kind: String, val value: String)

@Serializable
private data class ImportedConversation(val id: Long, val title: String, val network: String, val messages: Long,
    @SerialName("imported_at") val importedAt: Long = 0)

@Serializable
private data class ImportedItem(
    val id: Long, val kind: String, val timestamp: Long, val summary: String, val outgoing: Boolean, val retained: Boolean,
    @SerialName("sender_name") val senderName: String = "",
    val attachment: String = "",
    @SerialName("attachment_unavailable") val attachmentUnavailable: Boolean = false,
)

@Serializable
private data class ImportedGraphEntity(val id: Long, val name: String, val kind: String,
    @SerialName("imported_at") val importedAt: Long)

@Serializable
private data class ImportedGraphFact(val id: Long, val predicate: String, val related: String,
    val method: String, val status: String)

private enum class ImportedTab(val label: String, val rpc: String) {
    Conversations("Conversations", "archive.current.conversations"),
    Contacts("Contacts", "archive.current.contacts"),
    Graph("Graph", "archive.current.graph"),
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CurrentArchiveScreen(api: Api, id: Long?, title: String?, onBack: () -> Unit, onOpen: (Long, String) -> Unit) {
    val profile = LocalProfiles.current?.active ?: GlobalProfileId
    var tab by remember { mutableStateOf(ImportedTab.Conversations) }
    var query by remember { mutableStateOf("") }
    var graphEntity by remember(profile) { mutableStateOf<ImportedGraphEntity?>(null) }
    Scaffold(topBar = { TopAppBar(
        title = { Text(title ?: graphEntity?.name?.ifBlank { "Recorded Graph" } ?: "Imported archive data", maxLines = 1) },
        navigationIcon = { BackIconButton { if (graphEntity != null) graphEntity = null else onBack() } },
    ) }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            val archivedEntity = graphEntity
            if (archivedEntity != null) {
                Text("Archived Graph · Read only", modifier = Modifier.padding(16.dp))
                ImportedRows<ImportedGraphFact>(api, profile, "archive.current.graph.facts", graphEntity = archivedEntity.id,
                    empty = "No recorded facts", keyOf = ImportedGraphFact::id) { fact ->
                    SettingsRow(archiveLabel(fact.predicate),
                        listOf(fact.related, archiveLabel(fact.method), archiveLabel(fact.status))
                            .filter(String::isNotBlank).joinToString(" · "))
                }
            } else if (id == null) {
                SecondaryTabRow(selectedTabIndex = tab.ordinal) {
                    ImportedTab.entries.forEach { option ->
                        Tab(selected = tab == option, onClick = { tab = option }, text = { Text(option.label) })
                    }
                }
                SharedSearchField(query, { query = it.take(256) }, "Search ${tab.label.lowercase()}",
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp).fillMaxWidth())
                when (tab) {
                    ImportedTab.Conversations -> ImportedRows<ImportedConversation>(api, profile, tab.rpc, query,
                        empty = "No imported conversations", keyOf = ImportedConversation::id) { row ->
                        val name = row.title.ifBlank { "Conversation" }
                        SettingsRow(name, listOfNotNull(networkLabel(row.network), "${row.messages} messages",
                            row.importedAt.takeIf { it > 0 }?.let { "Imported ${calendarDate(it)}" }).joinToString(" · "),
                            onClick = { onOpen(row.id, name) })
                    }
                    ImportedTab.Contacts -> ImportedRows<ImportedContact>(api, profile, tab.rpc, query,
                        empty = "No imported contacts", keyOf = ImportedContact::id) { row -> ImportedContactRow(row) }
                    ImportedTab.Graph -> {
                        Text("Recorded relationships and facts. Visual Graph unavailable.", modifier = Modifier.padding(horizontal = 16.dp))
                        ImportedRows<ImportedGraphEntity>(api, profile, tab.rpc, query,
                            empty = "No imported Graph records", keyOf = ImportedGraphEntity::id) { row ->
                            SettingsRow(row.name.ifBlank { archiveLabel(row.kind) },
                                "Imported ${calendarDate(row.importedAt)}", onClick = { graphEntity = row })
                        }
                    }
                }
            } else {
                Text("Imported history · Read only", style = MaterialTheme.typography.labelLarge,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp))
                ImportedRows<ImportedItem>(api, profile, "archive.current.items", conversation = id,
                    empty = "No archived messages", keyOf = ImportedItem::id) { row -> ImportedMessage(api, row) }
            }
        }
    }
}

@Composable
private inline fun <reified T> ImportedRows(
    api: Api, profile: String, method: String, query: String = "", conversation: Long? = null, graphEntity: Long? = null,
    empty: String, noinline keyOf: (T) -> Long, crossinline row: @Composable (T) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var rows by remember(api, profile, method, query, conversation, graphEntity) { mutableStateOf<List<T>>(emptyList()) }
    var next by remember(api, profile, method, query, conversation, graphEntity) { mutableLongStateOf(0) }
    var busy by remember(api, profile, method, query, conversation, graphEntity) { mutableStateOf(true) }
    var error by remember(api, profile, method, query, conversation, graphEntity) { mutableStateOf(false) }
    val load: suspend (Long) -> Unit = { after ->
        busy = true
        error = false
        try {
            val page = api.client.request<ImportedPage<T>>(method, buildJsonObject {
                put("profile_id", profile)
                put("after", after)
                put("limit", 30)
                if (query.isNotBlank()) put("query", query.trim())
                if (conversation != null) put("archive_conversation_id", conversation)
                if (graphEntity != null) put("graph_entity_id", graphEntity)
            })
            rows = if (after == 0L) page.rows else rows + page.rows
            next = page.next
        } catch (failure: Exception) {
            failure.rethrowCancellation()
            error = true
        } finally { busy = false }
    }
    LaunchedEffect(api, profile, method, query, conversation, graphEntity) {
        if (query.isNotBlank()) delay(180)
        load(0)
    }
    LazyColumn(Modifier.fillMaxSize()) {
        items(rows, key = keyOf) { value -> row(value) }
        if (busy) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
        if (error) item {
            TextButton(onClick = { scope.launch { load(if (rows.isEmpty()) 0 else next) } }) { Text("Couldn’t load. Retry") }
        } else if (!busy && next > 0) item {
            TextButton(onClick = { scope.launch { load(next) } }) { Text("Load more") }
        } else if (!busy && rows.isEmpty()) item {
            Text(if (query.isBlank()) empty else "No matching results", Modifier.padding(16.dp))
        }
    }
}

@Composable
private fun ImportedContactRow(row: ImportedContact) {
    var expanded by remember(row.id) { mutableStateOf(false) }
    val networks = row.identities.map { networkLabel(it.network) }.distinct()
    SettingsRow(row.name.ifBlank { "Contact" },
        (networks + listOfNotNull(row.importedAt.takeIf { it > 0 }?.let { "Imported ${calendarDate(it)}" })).joinToString(" · "),
        onClick = { expanded = !expanded })
    if (expanded) SelectionContainer {
        Column(Modifier.padding(start = 24.dp, end = 16.dp, bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            for (identity in row.identities) {
                Text(listOf(networkLabel(identity.network), identity.name).filter(String::isNotBlank).joinToString(" · "),
                    style = MaterialTheme.typography.labelLarge)
                for (field in identity.fields.orEmpty()) Text("${archiveLabel(field.kind)} · ${field.value}")
            }
        }
    }
}

@Composable
private fun ImportedMessage(api: Api, row: ImportedItem) {
    val scope = rememberCoroutineScope()
    var notice by remember(row.id) { mutableStateOf("") }
    val actions = rememberAttachmentActions({ notice = "Couldn’t save the attachment." }, { notice = it })
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        val sender = if (row.outgoing) "You" else row.senderName.ifBlank { if (row.kind == "email") "Email" else "Message" }
        Text(listOfNotNull(sender, row.timestamp.takeIf { it > 0 }?.let(::exactTime),
            "Retained".takeIf { row.retained }).joinToString(" · "), style = MaterialTheme.typography.labelLarge)
        if (row.summary.isNotEmpty()) SelectionContainer { Text(row.summary) }
        if (row.attachment.isNotEmpty()) TextButton(onClick = {
            scope.launch {
                val path = api.mediaPath(row.attachment)
                if (path == null) notice = "The saved attachment is unavailable."
                else actions.saveToDownloads(path, "application/octet-stream", "mux-attachment-${row.id}")
            }
        }) { Text("Save attachment") }
        if (row.attachmentUnavailable) Text("Attachment unavailable in backup", style = MaterialTheme.typography.bodySmall)
        if (notice.isNotBlank()) Text(notice, style = MaterialTheme.typography.bodySmall)
        HorizontalDivider()
    }
}
