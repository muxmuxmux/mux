package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class EmailDisplay(val avatar: String = "", val bcc: List<EmailAddress> = emptyList())

internal fun EmailAddress.displayAddress(): String = when {
    name.isBlank() -> addr
    addr.isBlank() || name.trim().equals(addr.trim(), ignoreCase = true) -> name
    else -> "${name.trim()} <${addr.trim()}>"
}

internal fun emailHeaderFields(item: Item, email: EmailPayload, bcc: List<EmailAddress>): List<Pair<String, String>> = buildList {
    val sender = email.from.displayAddress().ifBlank { item.senderName }.ifBlank { "Unknown sender" }
    add("From" to sender)
    add("Subject" to email.subject.trim().ifBlank { "No subject" })
    val cc = email.cc.map { it.displayAddress() }.filter { it.isNotBlank() }
    if (cc.isNotEmpty()) add("CC" to cc.joinToString(", "))
    if (item.fromMe) {
        val addresses = bcc.map { it.displayAddress() }.filter { it.isNotBlank() }
        if (addresses.isNotEmpty()) add("BCC" to addresses.joinToString(", "))
    }
}

@Composable
internal fun rememberEmailDisplay(api: Api, item: Item): EmailDisplay =
    key(api, item.id, item.fromMe, item.senderIdentityId, item.blobRef) {
        val display by produceState(EmailDisplay()) {
            value = if (item.fromMe || item.senderIdentityId != null) {
                try {
                    api.client.request("email.display", buildJsonObject { put("item_id", item.id) })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    EmailDisplay()
                }
            } else EmailDisplay()
        }
        display
    }

@Composable
internal fun EmailMetadataHeader(
    api: Api,
    item: Item,
    email: EmailPayload,
    display: EmailDisplay,
    onReport: () -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(start = 8.dp, end = 6.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        for ((label, value) in emailHeaderFields(item, email, display.bcc)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = if (label == "From") Alignment.CenterVertically else Alignment.Top) {
                Text(
                    "$label:",
                    modifier = Modifier.width(54.dp).padding(end = 6.dp),
                    textAlign = TextAlign.End,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (label == "From" && !item.fromMe && item.senderIdentityId != null) {
                    Avatar(email.from.label.ifBlank { value }, "", display.avatar, api, size = 22)
                    Spacer(Modifier.width(5.dp))
                }
                Text(value, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                if (label == "From") EmailReportIconButton(onReport)
                if (label == "Subject" && email.starred) {
                    Text("★", color = Color(0xFFE0A100), style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(horizontal = 5.dp))
                }
            }
        }
    }
}
