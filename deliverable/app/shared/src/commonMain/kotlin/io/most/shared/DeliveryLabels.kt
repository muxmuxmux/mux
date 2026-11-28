package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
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

@Composable
internal fun MessageWithStatus(
    item: Item, source: String, account: String?, onSelectSource: (() -> Unit)? = null,
    reactions: @Composable () -> Unit = {}, reactionOverlap: Dp = 0.dp,
    showDelivery: Boolean = true, bubble: @Composable () -> Unit,
) {
    MessageWithStatus(
        fromMe = item.fromMe,
        sourceBadge = { MessageSourceIcon(source, account, onSelectSource, badge = true) },
        statusFooter = { MessageStatusBelow(item, showDelivery) },
        reactions = reactions,
        reactionOverlap = reactionOverlap,
        bubble = bubble,
    )
}

@Composable
internal fun MessageWithStatus(
    fromMe: Boolean,
    sourceBadge: @Composable () -> Unit,
    statusFooter: @Composable () -> Unit,
    reactions: @Composable () -> Unit = {},
    reactionOverlap: Dp = 0.dp,
    bubble: @Composable () -> Unit,
) {
    Layout(
        contents = listOf(
            { Box { bubble() } },
            { Box { sourceBadge() } },
            { Box { reactions() } },
            { Box { statusFooter() } },
        ),
    ) { (body, badge, chips, status), constraints ->
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val surface = body.single().measure(loose)
        val icon = badge.single().measure(if (fromMe) loose else loose.copy(maxWidth = surface.width))
        val footer = status.single().measure(loose)
        val reactionLane = (surface.width - icon.width - 16.dp.roundToPx()).coerceAtLeast(0)
        val besideBadge = icon.width > 0 && reactionLane >= 64.dp.roundToPx()
        val reactionRow = chips.single().measure(if (besideBadge) loose.copy(maxWidth = reactionLane) else loose)

        val badgeY = surface.height - minOf(surface.height, icon.height, 6.dp.roundToPx())
        val badgeBottom = badgeY + icon.height
        val reactionsY = if (icon.height > 0 && !besideBadge) badgeBottom else {
            surface.height - minOf(surface.height, reactionRow.height, reactionOverlap.roundToPx())
        }
        val footerY = maxOf(surface.height, badgeBottom, reactionsY + reactionRow.height)
        val width = maxOf(surface.width, icon.width, reactionRow.width, footer.width)
            .coerceIn(constraints.minWidth, constraints.maxWidth)
        val height = (footerY + footer.height).coerceIn(constraints.minHeight, constraints.maxHeight)

        layout(width, height) {
            val bubbleStart = if (fromMe) width - surface.width else 0
            val reactionsStart = when {
                !fromMe -> 0
                besideBadge -> bubbleStart + reactionLane - reactionRow.width
                else -> width - reactionRow.width
            }
            surface.placeRelative(bubbleStart, 0)
            reactionRow.placeRelative(reactionsStart, reactionsY)
            icon.placeRelative(bubbleStart + surface.width - icon.width, badgeY)
            footer.placeRelative(if (fromMe) width - footer.width else 0, footerY)
        }
    }
}

@Composable
private fun MessageStatusBelow(item: Item, showDelivery: Boolean) {
    val status = messageStatus(item, "") ?: return
    val delivery = status.delivery.takeIf { showDelivery }
    if (!status.edited && delivery == null) return
    val style = MaterialTheme.typography.labelSmall
    MessageStatusFooter(item.fromMe) {
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
            if (status.edited) Text("Edited", style = style, color = MaterialTheme.colorScheme.onSurfaceVariant)
            delivery?.let { MessageDeliveryText(it.text, it.tone) }
        }
        if (showDelivery && status.error.isNotBlank()) {
            Text(status.error, style = style, color = MaterialTheme.colorScheme.error,
                textAlign = if (item.fromMe) TextAlign.End else TextAlign.Start)
        }
    }
}

@Composable
internal fun MessageStatusFooter(fromMe: Boolean, content: @Composable () -> Unit) {
    Column(
        Modifier.sizeIn(maxWidth = 300.dp).padding(start = 8.dp, end = 8.dp, top = 2.dp),
        horizontalAlignment = if (fromMe) Alignment.End else Alignment.Start,
    ) { content() }
}

@Composable
internal fun MessageDeliveryText(text: String, tone: DeliveryTone, modifier: Modifier = Modifier) {
    Text(text, modifier = modifier, style = MaterialTheme.typography.labelSmall,
        color = tone.color(), fontWeight = tone.weight)
}
