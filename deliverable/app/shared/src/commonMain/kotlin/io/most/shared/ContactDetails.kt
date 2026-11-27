package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private val detailKinds = linkedMapOf(
    "phone" to "Phone", "email" to "Email", "postal" to "Address", "company" to "Company",
    "title" to "Job title", "birthday" to "Birthday", "nickname" to "Nickname", "website" to "Website",
    "note" to "Note", "custom" to "Custom field",
)

@Serializable
private data class DetailSource(
    val network: String, val identityId: Long, val value: String, val label: String = "", val detailId: String = "",
)

@Serializable
private data class ContactField(val kind: String, val value: String, val sources: List<DetailSource>) {
    val title: String get() = if (kind == "custom") sources.firstOrNull()?.label.orEmpty() else detailKinds[kind].orEmpty()
}

@Serializable
private data class DetailsPhoneCard(val key: String, val name: String, val identityId: Long)

@Serializable
private data class ContactDetailsData(
    val rows: List<ContactField> = emptyList(), val phoneCards: List<DetailsPhoneCard> = emptyList(),
    val canAddLocal: Boolean = false,
)

private data class ContactFieldDraft(
    val kind: String = "phone", val value: String = "", val label: String = "", val local: DetailSource? = null,
    val phoneOriginal: DetailSource? = null,
)

private suspend fun Api.contactFields(personId: Long, profileId: String): ContactDetailsData =
    client.request("person.details", buildJsonObject { put("person_id", personId); put("profile_id", profileId) })

private suspend fun Api.changeContactField(
    personId: Long, profileId: String, draft: ContactFieldDraft, remove: Boolean = false,
): ContactDetailsData = client.request(if (remove) "person.detail_remove" else "person.detail_save", buildJsonObject {
    put("person_id", personId)
    put("profile_id", profileId)
    draft.local?.let { put("detail_id", it.detailId); put("identity_id", it.identityId) }
    if (!remove) {
        put("kind", draft.kind)
        put("label", draft.label)
        put("value", draft.value)
    }
})

private fun detailNetworkName(network: String): String = when (network) {
    "most" -> "Most"
    "androidcontacts" -> "Phone contacts"
    else -> networkLabel(network)
}

@Composable
internal fun ContactDetailsContent(api: Api, personId: Long, profileId: String, onProfileChanged: () -> Unit) {
    var details by remember(personId, profileId) { mutableStateOf(ContactDetailsData()) }
    var editor by remember(personId, profileId) { mutableStateOf<ContactFieldDraft?>(null) }
    var storage by remember(personId, profileId) { mutableStateOf<ContactField?>(null) }
    var removing by remember(personId, profileId) { mutableStateOf<ContactFieldDraft?>(null) }
    var error by remember(personId, profileId) { mutableStateOf<String?>(null) }
    var busy by remember(personId, profileId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    suspend fun refresh() {
        try {
            details = api.contactFields(personId, profileId)
            error = null
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message ?: "Couldn’t load details."
        }
    }
    LaunchedEffect(api, personId, profileId) {
        refresh()
        api.client.events.collect { event ->
            if (event.type() == "people.changed" || (event.type() == "contact.details_changed" && event.long("person_id") == personId)) refresh()
        }
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp)) {
        for ((index, row) in details.rows.withIndex()) {
            if (index > 0) HorizontalDivider()
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(row.title, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(row.value, style = MaterialTheme.typography.bodyLarge)
                }
                for (network in row.sources.map { it.network }.distinct().take(4)) {
                    IconButton(onClick = { storage = row }, modifier = Modifier.semantics {
                        contentDescription = "${detailNetworkName(network)} storage for ${row.title}"
                    }) {
                        if (network == "most") Icon(Glyphs.Contact, null, Modifier.size(19.dp)) else NetworkIcon(network, 19)
                    }
                }
                if (row.sources.map { it.network }.distinct().size > 4) {
                    IconButton(onClick = { storage = row }) { Icon(Glyphs.More, "More sources") }
                }
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        if (details.canAddLocal) TextButton(onClick = { editor = ContactFieldDraft() }, enabled = !busy) { Text("Add detail") }
    }
    storage?.let { field ->
        AlertDialog(
            onDismissRequest = { storage = null }, title = { Text(field.title) },
            text = {
                Column(Modifier.heightIn(max = 380.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(field.value, style = MaterialTheme.typography.bodyLarge)
                    for (source in field.sources) {
                        Text(listOf(detailNetworkName(source.network), source.label).filter { it.isNotBlank() }.joinToString(" · "))
                        if (source.value != field.value) Text(source.value, style = MaterialTheme.typography.bodySmall)
                        if (source.detailId.isNotBlank()) Row {
                            val current = ContactFieldDraft(field.kind, source.value, source.label, source)
                            TextButton(onClick = { storage = null; editor = current }) { Text("Edit in Most") }
                            TextButton(onClick = { storage = null; removing = current }) { Text("Remove") }
                        }
                        if (source.network == "androidcontacts" && PhoneContactsHook.editDetail != null) {
                            TextButton(onClick = {
                                storage = null
                                editor = ContactFieldDraft(field.kind, source.value, source.label, phoneOriginal = source)
                            }) { Text("Edit in Phone contacts") }
                        }
                    }
                    TextButton(onClick = {
                        storage = null
                        editor = ContactFieldDraft(field.kind, field.value, field.sources.firstOrNull()?.label.orEmpty())
                    }) { Text("Copy to…") }
                    if (field.kind == "website") TextButton(enabled = !busy, onClick = {
                        storage = null
                        busy = true
                        scope.launch {
                            try {
                                api.client.call("person.detail_website_icon", buildJsonObject {
                                    put("person_id", personId); put("profile_id", profileId); put("value", field.value)
                                })
                                error = null
                                onProfileChanged()
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                error = e.message ?: "Couldn’t load the website icon."
                            } finally { busy = false }
                        }
                    }) { Text("Use website icon as photo") }
                }
            },
            confirmButton = { TextButton(onClick = { storage = null }) { Text("Close") } },
        )
    }
    editor?.let { draft ->
        val cards = draft.phoneOriginal?.let { source -> details.phoneCards.filter { it.identityId == source.identityId } }
            ?: details.phoneCards
        EditContactFieldDialog(draft, cards, busy = busy, failure = error,
            onDismiss = { editor = null; error = null }) { changed, target ->
            busy = true
            scope.launch {
                try {
                    val original = changed.phoneOriginal
                    when {
                        target == null -> details = api.changeContactField(personId, profileId, changed)
                        original != null -> requireNotNull(PhoneContactsHook.editDetail)(
                            target, changed.kind, original.value, original.label, changed.value, changed.label)
                        else -> requireNotNull(PhoneContactsHook.addDetail)(target, changed.kind, changed.value, changed.label)
                    }
                    editor = null
                    error = null
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = e.message ?: "Couldn’t save the detail."
                } finally { busy = false }
            }
        }
    }
    removing?.let { draft ->
        AlertDialog(
            onDismissRequest = { if (!busy) removing = null }, title = { Text("Remove detail from Most?") },
            text = { Text(draft.value) },
            confirmButton = { TextButton(enabled = !busy, onClick = {
                busy = true
                scope.launch {
                    try {
                        details = api.changeContactField(personId, profileId, draft, remove = true)
                        error = null
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        error = e.message ?: "Couldn’t remove the detail."
                    } finally { removing = null; busy = false }
                }
            }) { Text("Remove") } },
            dismissButton = { TextButton(enabled = !busy, onClick = { removing = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun EditContactFieldDialog(
    initial: ContactFieldDraft, phoneCards: List<DetailsPhoneCard>, busy: Boolean, failure: String?, onDismiss: () -> Unit,
    onSave: (ContactFieldDraft, PhoneContactTarget?) -> Unit,
) {
    var draft by remember(initial) { mutableStateOf(initial) }
    var typeMenu by remember { mutableStateOf(false) }
    var targetMenu by remember { mutableStateOf(false) }
    var selectedStorage by remember { mutableStateOf<String?>(null) }
    var targets by remember { mutableStateOf<List<PhoneContactTarget>>(emptyList()) }
    val writeAccess by PhoneContactsHook.writeAccess.collectAsState()
    val phoneSupported = PhoneContactsHook.addDetail != null && phoneCards.isNotEmpty() && initial.local == null && draft.kind != "custom"
    val phoneOnly = initial.phoneOriginal != null
    var checkingTargets by remember(phoneCards, writeAccess, phoneSupported) {
        mutableStateOf(writeAccess && phoneSupported)
    }
    LaunchedEffect(phoneCards, writeAccess, phoneSupported) {
        targets = if (writeAccess && phoneSupported) {
            val list = PhoneContactsHook.writableTargets
            phoneCards.flatMap { card ->
                try { list?.invoke(card.key).orEmpty() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
            }.distinctBy { it.id }
        } else emptyList()
        checkingTargets = false
    }
    val target = if (phoneSupported) {
        selectedStorage?.let { id -> targets.firstOrNull { it.id == id } } ?: targets.singleOrNull().takeIf { selectedStorage == null }
    } else null
    val needsDestination = phoneOnly || (phoneSupported && when (selectedStorage) {
        null -> targets.size > 1
        "most" -> false
        else -> true
    })
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(if (initial.local == null && !phoneOnly) "Save detail" else "Edit detail") },
        text = {
            Column(Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = { typeMenu = true }, enabled = !busy && !phoneOnly) { Text(detailKinds[draft.kind].orEmpty()) }
                    DropdownMenu(expanded = typeMenu, onDismissRequest = { typeMenu = false }) {
                        for ((kind, label) in detailKinds) DropdownMenuItem(text = { Text(label) }, onClick = {
                            draft = draft.copy(kind = kind)
                            if (kind == "custom") selectedStorage = null
                            typeMenu = false
                        })
                    }
                }
                OutlinedTextField(draft.label, { draft = draft.copy(label = it) }, modifier = Modifier.fillMaxWidth(),
                    label = { Text(if (draft.kind == "custom") "Field name" else "Label") }, singleLine = true, enabled = !busy)
                OutlinedTextField(draft.value, { draft = draft.copy(value = it) }, modifier = Modifier.fillMaxWidth(),
                    label = { Text(if (draft.kind == "birthday") "Date · YYYY-MM-DD" else "Value") },
                    singleLine = draft.kind !in setOf("postal", "note"), enabled = !busy)
                TextButton(onClick = { targetMenu = true }, enabled = !busy) {
                    Text(target?.let { "Phone contacts · ${it.label}" } ?: when {
                        checkingTargets -> "Checking phone contacts…"
                        phoneOnly -> "Choose phone card"
                        needsDestination -> "Choose storage"
                        else -> "Save in Most"
                    })
                }
                DropdownMenu(expanded = targetMenu, onDismissRequest = { targetMenu = false }) {
                    if (!phoneOnly) DropdownMenuItem(text = { Text("Most") }, onClick = {
                        selectedStorage = "most"; targetMenu = false
                    })
                    if (phoneSupported) {
                        if (!writeAccess) DropdownMenuItem(text = { Text("Allow editing phone contacts") }, onClick = {
                            targetMenu = false
                            PhoneContactsHook.requestWrite?.invoke()
                        })
                        for (destination in targets) DropdownMenuItem(text = { Text("Phone contacts · ${destination.label}") }, onClick = {
                            selectedStorage = destination.id; targetMenu = false
                        })
                    }
                }
                failure?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = { TextButton(enabled = !busy && !checkingTargets && draft.value.isNotBlank() &&
            (draft.kind != "custom" || draft.label.isNotBlank()) && (!needsDestination || target != null),
            onClick = { onSave(draft, target) }) { Text("Save") } },
        dismissButton = { TextButton(enabled = !busy, onClick = onDismiss) { Text("Cancel") } },
    )
}
