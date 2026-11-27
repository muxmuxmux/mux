package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class EmailHeaderContact(val personId: Long, val name: String, val avatar: String = "")

@Serializable
internal data class EmailDisplay(
    val bcc: List<EmailAddress> = emptyList(),
    val contacts: Map<String, EmailHeaderContact> = emptyMap(),
)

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
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    return key(api, profileId, item.id, item.fromMe, item.payload, item.blobRef, item.redacted) {
        val display by produceState(EmailDisplay()) {
            if (!item.redacted) {
                suspend fun load() {
                    value = try {
                        api.client.request("email.display", buildJsonObject {
                            put("item_id", item.id)
                            put("profile_id", profileId)
                        })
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
                    }
                }
            }
        }
        display
    }
}

@Composable
internal fun EmailMetadataHeader(
    api: Api,
    item: Item,
    email: EmailPayload,
    display: EmailDisplay,
    subject: String,
    onReport: () -> Unit,
    onOpenContact: (Long) -> Unit = { AppNavigation.request(NavRequest.Person(it)) },
) {
    val fontScale = LocalDensity.current.fontScale
    BoxWithConstraints(Modifier.fillMaxWidth().padding(start = 8.dp, end = 6.dp, bottom = 8.dp)) {
        val labelWidth = minOf(54.dp * fontScale, maxWidth / 3)
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            for ((label, addresses) in emailHeaderAddresses(item, email, display.bcc)) {
                EmailHeaderRow(label, labelWidth) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        for (address in addresses) {
                            val contact = display.contacts[address.addr.trim().lowercase()]
                            EmailHeaderAddress(api, address, contact, onOpenContact)
                        }
                    }
                    if (label == "From") EmailReportIconButton(onReport)
                }
                if (label == "From") EmailHeaderRow("Subject", labelWidth) {
                    Text(subject.ifBlank { "No subject" }, modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.bodySmall)
                    if (email.starred) {
                        Text("★", color = Color(0xFFE0A100), style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier.padding(horizontal = 5.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun EmailHeaderRow(label: String, labelWidth: Dp, content: @Composable RowScope.() -> Unit) {
    Row(Modifier.fillMaxWidth()) {
        Text("$label:", modifier = Modifier.width(labelWidth).padding(end = 6.dp), textAlign = TextAlign.End,
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        content()
    }
}

@Composable
private fun EmailHeaderAddress(
    api: Api,
    address: EmailAddress,
    contact: EmailHeaderContact?,
    onOpenContact: (Long) -> Unit,
) {
    val clipboard = LocalClipboardManager.current
    val email = address.addr.trim()
    val copyAddress = { clipboard.setText(AnnotatedString(email)) }
    val copy = if (email.isNotEmpty()) Modifier.clickable(onClickLabel = "Copy email address", onClick = copyAddress) else Modifier
    if (contact == null) {
        Text(address.displayAddress(), modifier = copy, style = MaterialTheme.typography.bodySmall)
        return
    }
    Column {
        Row(
            Modifier.combinedClickable(
                onClickLabel = "Open contact", onClick = { onOpenContact(contact.personId) },
                onLongClickLabel = "Copy email address", onLongClick = copyAddress,
            ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Avatar(contact.name, "", contact.avatar, api, size = 22)
            Text(contact.name, color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.bodySmall)
        }
        if (!contact.name.equals(email, ignoreCase = true)) {
            Text(email, modifier = copy,
                color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall)
        }
    }
}
