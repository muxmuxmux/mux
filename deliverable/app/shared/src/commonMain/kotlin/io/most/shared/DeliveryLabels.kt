package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

internal enum class DeliveryTone {
    Quiet, Active, Error;

    val weight: FontWeight get() = if (this == Quiet) FontWeight.Normal else FontWeight.Medium

    @Composable
    fun color(): Color = when (this) {
        Quiet -> MaterialTheme.colorScheme.onSurfaceVariant
        Active -> MaterialTheme.colorScheme.onSurface
        Error -> MaterialTheme.colorScheme.error
    }
}

internal enum class DeliveryLabel(val text: String, val tone: DeliveryTone) {
    Sending("Sending", DeliveryTone.Active),
    Retrying("Retrying", DeliveryTone.Active),
    Sent("Sent", DeliveryTone.Quiet),
    Delivered("Delivered", DeliveryTone.Quiet),
    Seen("Seen", DeliveryTone.Quiet),
    Failed("Failed", DeliveryTone.Error),
    Unconfirmed("Unconfirmed", DeliveryTone.Active),
    Waiting("Waiting", DeliveryTone.Active),
    CheckSource("Check the source chat", DeliveryTone.Active),
    Stopped("Stopped", DeliveryTone.Quiet),
}

internal fun messageDeliveryLabel(item: Item): DeliveryLabel? {
    if (!item.fromMe) return null
    return when (item.sendStatus) {
        "pending", "sending" -> DeliveryLabel.Sending
        "retrying" -> DeliveryLabel.Retrying
        "", "sent" -> DeliveryLabel.Sent
        "delivered" -> if (item.kind == "email") DeliveryLabel.Sent else DeliveryLabel.Delivered
        "read" -> if (item.kind == "email") DeliveryLabel.Sent else DeliveryLabel.Seen
        "failed" -> DeliveryLabel.Failed
        "uncertain" -> DeliveryLabel.Unconfirmed
        else -> null
    }
}

internal data class MessageStatus(val source: String, val edited: Boolean, val delivery: DeliveryLabel?, val error: String)

internal fun messageStatus(item: Item, source: String): MessageStatus? {
    val edited = item.edited && !item.redacted
    val delivery = if (item.kind == "message" || item.kind == "email" || item.sendStatus.isNotBlank()) messageDeliveryLabel(item) else null
    if (!edited && delivery == null && source.isBlank()) return null
    return MessageStatus(source, edited, delivery, if (delivery == DeliveryLabel.Failed) item.sendError else "")
}

/** Draw next to the bubble in its row's aligned column, outside the bubble's surface. */
@Composable
internal fun MessageStatusBelow(item: Item, source: String = "", account: String? = null, onOpenSource: (() -> Unit)? = null) {
    val status = messageStatus(item, source) ?: return
    val style = MaterialTheme.typography.labelSmall
    Column(
        Modifier.sizeIn(maxWidth = 300.dp).padding(start = 8.dp, end = 8.dp, top = 2.dp),
        horizontalAlignment = if (item.fromMe) Alignment.End else Alignment.Start,
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
            MessageSourceIcon(status.source, account, onOpenSource)
            if (status.edited) Text("Edited", style = style, color = MaterialTheme.colorScheme.onSurfaceVariant)
            status.delivery?.let { Text(it.text, style = style, color = it.tone.color(), fontWeight = it.tone.weight) }
        }
        if (status.error.isNotBlank()) {
            Text(status.error, style = style, color = MaterialTheme.colorScheme.error,
                textAlign = if (item.fromMe) TextAlign.End else TextAlign.Start)
        }
    }
}
