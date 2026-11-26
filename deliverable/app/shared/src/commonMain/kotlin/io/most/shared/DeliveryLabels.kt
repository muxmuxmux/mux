package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight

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
