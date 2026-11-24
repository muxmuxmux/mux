package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

// The timeline's swipe-left reveal and network dividers (views.md "Message bubbles", "Bubbles"):
// bubbles carry no network badge; dragging the list left slides every bubble over and shows each
// message's clock time and network in a gutter on the right, and a quiet "on WhatsApp" line marks
// where consecutive chat messages change network.

/** The list's reveal offset after a horizontal drag by [dx]: from 0 (closed) to -[maxPx] (open). */
fun revealOffset(current: Float, dx: Float, maxPx: Float): Float = (current + dx).coerceIn(-maxPx, 0f)

/** How far the gutter has faded in, 0 closed to 1 fully open. */
fun revealProgress(offset: Float, maxPx: Float): Float = if (maxPx <= 0f || offset >= 0f) 0f else (-offset / maxPx).coerceIn(0f, 1f)

/** The reveal's time: the clock time, with the date above it when it isn't today. */
data class RevealTime(val date: String?, val time: String)

private val RevealWeekdays = listOf("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")
private val RevealMonths = listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")

/** "14:05" today; "Mon 23 Nov" over "14:05" on another day, with the year when it differs from [now]'s. */
fun revealTime(ts: Long, now: Long, zone: String): RevealTime {
    val t = zoneParts(ts, zone)
    val n = zoneParts(now, zone)
    val time = "${t.hour}:${t.minute.toString().padStart(2, '0')}"
    if (t.epochDay == n.epochDay) return RevealTime(null, time)
    val date = "${RevealWeekdays[t.weekday - 1]} ${t.day} ${RevealMonths[t.month - 1]}" + if (t.year != n.year) " ${t.year}" else ""
    return RevealTime(date, time)
}

/** One chat message of a person or group timeline, oldest first, for the network dividers. */
data class NetworkRun(val itemId: Long, val network: String, val accountId: String, val chat: Boolean = true)

/**
 * The messages that start a new network run, so an "on WhatsApp" divider sits above them
 * (views.md "Bubbles"). Only chat messages count; emails, events and calls neither get a divider
 * nor break a run. None when the rows span a single network and account, none above the oldest
 * chat message, and one per change, never per message.
 */
fun networkChangeIds(rows: List<NetworkRun>): Set<Long> {
    val chats = rows.filter { it.chat }
    if (chats.map { it.network to it.accountId }.distinct().size < 2) return emptySet()
    val out = HashSet<Long>()
    for (i in 1 until chats.size) {
        val a = chats[i - 1]
        val b = chats[i]
        if (a.network != b.network || a.accountId != b.accountId) out += b.itemId
    }
    return out
}

/** The divider's text: "on WhatsApp", or "on WhatsApp · Work" with several WhatsApp accounts. */
fun networkDividerLabel(accounts: List<Account>, network: String, accountId: String): String =
    "on " + networkWithAccount(accounts, network, accountId)

/** The quiet "on WhatsApp" line above the first message of a new network run; tapping it opens that chat. */
@Composable
fun NetworkDivider(label: String, onOpen: () -> Unit) {
    Box(Modifier.fillMaxWidth().padding(vertical = 4.dp), contentAlignment = Alignment.Center) {
        Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.clickable(onClickLabel = "Open this chat", onClick = onOpen).padding(horizontal = 8.dp, vertical = 2.dp))
    }
}

/**
 * A timeline row that slides with the swipe-left reveal: [content] moves left by the reveal's
 * offset, and the gutter on the right shows the message's time and, when given, its [network] and
 * [account] (the account's short name, when the user has several on that network).
 */
@Composable
fun RevealRow(reveal: TimeReveal, ts: Long, network: String?, account: String?, content: @Composable () -> Unit) {
    val shift = reveal.offset.value
    Box(Modifier.fillMaxWidth()) {
        Box(Modifier.fillMaxWidth().offset { IntOffset(shift.roundToInt(), 0) }) { content() }
        if (shift < 0f) {
            val maxPx = with(LocalDensity.current) { TimeRevealWidth.toPx() }
            val zone = remember { localZoneId() }
            val t = revealTime(ts, MinuteClock.now, zone)
            val muted = MaterialTheme.colorScheme.onSurfaceVariant
            Column(Modifier.align(Alignment.CenterEnd).width(TimeRevealWidth).graphicsLayer { alpha = revealProgress(shift, maxPx) }
                .padding(start = 8.dp), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.Center) {
                t.date?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = muted, maxLines = 1) }
                Text(t.time, style = MaterialTheme.typography.labelSmall, color = muted, maxLines = 1)
                if (!network.isNullOrBlank()) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (!account.isNullOrBlank()) {
                            Text(account, style = MaterialTheme.typography.labelSmall, color = muted, maxLines = 1,
                                overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                            Spacer(Modifier.width(3.dp))
                        }
                        NetworkIcon(network, 12)
                    }
                }
            }
        }
    }
}
