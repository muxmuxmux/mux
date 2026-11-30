package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class EmailHeaderContact(val personId: Long, val name: String, val avatar: String = "")

@Serializable
internal data class EmailDisplay(
    val bcc: List<EmailAddress> = emptyList(),
    val contacts: Map<String, EmailHeaderContact> = emptyMap(),
    @SerialName("recipient_icons") val recipientIcons: Map<String, String> = emptyMap(),
    @SerialName("export_import") val exportImport: EmailExportImport? = null,
)

internal suspend fun Api.emailDisplay(itemId: Long, profileId: String): EmailDisplay =
    client.request("email.display", buildJsonObject {
        put("item_id", itemId)
        put("profile_id", profileId)
    })

internal fun EmailAddress.displayAddress(): String = when {
    name.isBlank() -> addr
    addr.isBlank() || name.trim().equals(addr.trim(), ignoreCase = true) -> name
    else -> "${name.trim()} <${addr.trim()}>"
}

internal fun emailHeaderAddresses(item: Item, email: EmailPayload, bcc: List<EmailAddress>) = buildList {
    val sender = email.from.takeIf { it.displayAddress().isNotBlank() }
        ?: EmailAddress(name = item.senderName.ifBlank { "Unknown sender" })
    add("From" to listOf(sender))
    for ((label, addresses) in listOf("To" to email.to, "Cc" to email.cc, "Bcc" to bcc)) {
        if (label == "Bcc" && !item.fromMe) continue
        val present = addresses.filter { it.displayAddress().isNotBlank() }
        if (present.isNotEmpty()) add(label to present)
    }
}

@Composable
internal fun rememberEmailDisplay(api: Api, item: Item): EmailDisplay {
    val profiles = LocalProfiles.current
    val profileId = if (profiles == null || profiles.loaded) profiles?.scopeId ?: EverythingProfileId else null
    return key(api, profileId, item.id, item.fromMe, item.payload, item.blobRef, item.redacted) {
        val display by produceState(EmailDisplay()) {
            if (profileId != null && !item.redacted) {
                suspend fun load() {
                    value = try {
                        api.emailDisplay(item.id, profileId)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        EmailDisplay()
                    }
                }
                load()
                api.client.events.collect { event ->
                    when (event.type()) {
                        "profiles.changed", "graph.changed" -> {
                            value = EmailDisplay()
                            load()
                        }
                        "person.avatars_changed" -> {
                            val changed = event.changedAvatarPeople()
                            if (value.contacts.values.any { it.personId in changed }) load()
                        }
                        "email.recipient_icons_changed" -> load()
                    }
                }
            }
        }
        display
    }
}

private data class EmailParticipant(
    val contact: EmailHeaderContact?,
    val addresses: List<Pair<String, EmailAddress>>,
    val websiteIcon: String,
) {
    val name: String get() = contact?.name.orEmpty().ifBlank { addresses.first().second.label }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun EmailMetadataHeader(
    api: Api,
    item: Item,
    email: EmailPayload,
    display: EmailDisplay,
    subject: String,
    onReport: () -> Unit,
    onOpenContact: (Long) -> Unit = { AppNavigation.request(NavRequest.Profile(it)) },
    onOpenExportImport: (Long) -> Unit = { AppNavigation.request(NavRequest.EmailExportImport(it)) },
) {
    val participants = remember(item, email, display) {
        emailHeaderAddresses(item, email, display.bcc).drop(1)
            .flatMap { (role, addresses) -> addresses.map { role to it } }
            .groupBy { (_, address) ->
                val key = address.addr.trim().lowercase()
                display.contacts[key]?.let { "contact/${it.personId}" } ?: "address/${key.ifBlank { address.name }}"
            }.values.map { addresses ->
                val key = addresses.first().second.addr.trim().lowercase()
                EmailParticipant(display.contacts[key], addresses.distinct(), display.recipientIcons[key].orEmpty())
            }
    }
    var selected by remember(item.id) { mutableStateOf<EmailParticipant?>(null) }
    Column(Modifier.fillMaxWidth().padding(start = 10.dp, end = 6.dp, bottom = 6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(subject.ifBlank { "No subject" }, modifier = Modifier.weight(1f),
                style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
            if (email.starred) Text("★", color = Color(0xFFE0A100), modifier = Modifier.padding(horizontal = 4.dp))
            EmailReportIconButton(onReport)
        }
        if (!item.fromMe && !item.redacted && display.exportImport != null) {
            TextButton(onClick = { onOpenExportImport(item.id) }) { Text("Open import") }
        }
        if (participants.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                for (participant in participants) {
                    Row(Modifier.clickable(onClickLabel = "Show email addresses") { selected = participant }.padding(vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Avatar(participant.name, "", participant.contact?.avatar.orEmpty().ifBlank { participant.websiteIcon }, api, size = 20)
                        Text(participant.name, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary)
                    }
                }
            }
        }
    }
    selected?.let { participant ->
        EmailParticipantDetails(participant, onDismiss = { selected = null }, onOpenContact = onOpenContact)
    }
}

@Composable
private fun EmailParticipantDetails(participant: EmailParticipant, onDismiss: () -> Unit, onOpenContact: (Long) -> Unit) {
    val clipboard = LocalClipboardManager.current
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(participant.name) },
        text = {
            Column(Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState())) {
                for ((role, address) in participant.addresses) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(role, style = MaterialTheme.typography.labelSmall)
                            Text(address.addr.ifBlank { address.name })
                        }
                        if (address.addr.isNotBlank()) {
                            TextButton(onClick = { clipboard.setText(AnnotatedString(address.addr)) }) { Text("Copy") }
                        }
                    }
                }
            }
        },
        confirmButton = {
            val contact = participant.contact
            if (contact == null) TextButton(onClick = onDismiss) { Text("Close") }
            else TextButton(onClick = { onDismiss(); onOpenContact(contact.personId) }) { Text("Open profile") }
        },
        dismissButton = if (participant.contact == null) null else { { TextButton(onClick = onDismiss) { Text("Close") } } },
    )
}

@Composable
internal fun EmailSenderRow(api: Api, item: Item, email: EmailPayload, display: EmailDisplay,
    onOpenContact: (Long) -> Unit, content: @Composable () -> Unit,
) {
    if (item.fromMe || item.redacted) {
        content()
        return
    }
    val contact = display.contacts[email.from.addr.trim().lowercase()]
    val name = contact?.name.orEmpty().ifBlank { email.from.label.ifBlank { item.senderName.ifBlank { "Unknown sender" } } }
    SenderAvatarRow(api, name, contact?.avatar.orEmpty(),
        onOpen = contact?.let { { onOpenContact(it.personId) } }, content = content)
}
