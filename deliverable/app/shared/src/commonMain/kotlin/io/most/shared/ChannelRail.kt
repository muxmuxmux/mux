package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** One entry of the channel rail (views.md "Channel rail"): a chat network, or one Gmail account. */
data class RailChannel(val key: String, val label: String, val network: String, val accountId: String? = null, val kind: String? = null,
    val labelId: Long? = null, val color: String? = null) {
    /** The hub filter this channel applies on top of the user's other filters. */
    fun apply(f: HubFilter): HubFilter =
        if (labelId != null) f.copy(labelIds = listOf(labelId))
        else if (kind != null) f.copy(kinds = listOf(kind), networks = emptyList(), accountIds = emptyList())
        else if (accountId != null) f.copy(accountIds = listOf(accountId), networks = emptyList())
        else f.copy(networks = listOf(network), accountIds = emptyList())

    fun matches(t: Thread): Boolean = when {
        labelId != null -> labelId in t.labels
        kind != null -> t.kind == kind
        accountId != null -> accountId in t.accountIds
        else -> network in t.networks
    }
}

private val railOrder = listOf("whatsapp", "messenger", "telegram", "gmessages", "signal")

/** The rail's channels: one per chat network with an account, then one per Gmail account. */
fun railChannels(accounts: List<Account>): List<RailChannel> {
    // A network with several accounts gets one entry per account, named by it (views.md).
    val chats = accounts.filter { it.kind == "chat" }.groupBy { it.network }.entries
        .sortedBy { (n, _) -> railOrder.indexOf(n).let { if (it < 0) railOrder.size else it } }
        .flatMap { (n, accts) ->
            if (accts.size < 2) listOf(RailChannel("net:$n", networkLabel(n), n))
            else accts.sortedBy { it.id }.map { RailChannel("acct:${it.id}", "${networkLabel(n)} · ${shortAccountName(it)}", n, it.id) }
        }
    val mail = accounts.filter { it.network == "gmail" }.sortedBy { it.remoteName.ifBlank { it.id } }
        .map { RailChannel("acct:${it.id}", it.remoteName.ifBlank { "Gmail" }, "gmail", it.id) }
    return chats + mail
}

/** Opens the rail on a rightward swipe anywhere on the hub. */
fun Modifier.swipeRightToOpen(threshold: Float, onOpen: () -> Unit): Modifier = pointerInput(threshold) {
    var dragged = 0f
    detectHorizontalDragGestures(
        onDragStart = { dragged = 0f },
        onHorizontalDrag = { _, dx ->
            dragged += dx
            if (dragged > threshold) {
                dragged = Float.NEGATIVE_INFINITY // once per gesture
                onOpen()
            }
        },
    )
}

/**
 * The channel rail: a narrow left panel with Inbox and one icon per channel, each with an unread
 * badge. Tapping outside or swiping left closes it.
 */
@Composable
fun ChannelRail(
    channels: List<RailChannel>,
    selected: RailChannel?,
    unread: (RailChannel?) -> Int,
    onPick: (RailChannel?) -> Unit,
    onClose: () -> Unit,
    labels: List<RailChannel> = emptyList(),
) {
    Box(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.32f)).clickable(onClick = onClose))
        Column(
            Modifier.fillMaxHeight().width(92.dp).background(MaterialTheme.colorScheme.surfaceContainer)
                .pointerInput(Unit) {
                    var dragged = 0f
                    detectHorizontalDragGestures(onDragStart = { dragged = 0f }, onHorizontalDrag = { _, dx ->
                        dragged += dx
                        if (dragged < -60f) { dragged = Float.POSITIVE_INFINITY; onClose() }
                    })
                }
                .statusBarsPadding().verticalScroll(rememberScrollState()).padding(vertical = 12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            RailEntry("Inbox", null, selected == null, unread(null)) { onPick(null) }
            for (c in channels) RailEntry(c.label, c.network, selected?.key == c.key, unread(c)) { onPick(c) }
            if (labels.isNotEmpty()) {
                // The user's labels (views.md "Labels").
                Box(Modifier.width(48.dp).height(1.dp).background(MaterialTheme.colorScheme.outlineVariant))
                for (c in labels) RailEntry(c.label, null, selected?.key == c.key, unread(c), color = c.color) { onPick(c) }
            }
        }
    }
}

@Composable
private fun RailEntry(label: String, network: String?, selected: Boolean, unread: Int, color: String? = null, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box {
            Box(
                Modifier.size(48.dp).clip(RoundedCornerShape(16.dp))
                    .background(if (selected) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                if (color != null) LabelDot(color, 18)
                else if (network == null) Icon(Glyphs.Inbox, contentDescription = label, modifier = Modifier.size(24.dp))
                else NetworkGlyph(network, 24, MaterialTheme.colorScheme.onSurface)
            }
            if (unread > 0) {
                Box(Modifier.align(Alignment.TopEnd).clip(CircleShape).background(MaterialTheme.colorScheme.primary)
                    .padding(horizontal = 5.dp, vertical = 1.dp)) {
                    Text(if (unread > 99) "99+" else "$unread", color = MaterialTheme.colorScheme.onPrimary, fontSize = 10.sp)
                }
            }
        }
        Text(label, style = MaterialTheme.typography.labelSmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.Center, modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp))
    }
}

/** The top bar's title while a channel is selected: its glyph and name. */
@Composable
fun RailTitle(channel: RailChannel) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (channel.color != null) LabelDot(channel.color, 14)
        else NetworkGlyph(channel.network, 22, MaterialTheme.colorScheme.onSurface)
        Text("  " + channel.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
