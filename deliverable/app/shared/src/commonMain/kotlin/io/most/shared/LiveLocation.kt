package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Live locations (location-sharing.md): the live card in chats, and sharing the user's own live
// location where the network keeps one moving.

/** A live location's newest point, as the core folds it onto its start message. */
@Serializable
data class LiveLocation(
    val lat: Double = 0.0,
    val lng: Double = 0.0,
    val updatedTs: Long = 0,
    /** When it ends; 0 when the network does not say. */
    val untilTs: Long = 0,
    val stopped: Boolean = false,
    /** Whether most receives its updates; false where only the start is bridged. */
    val follows: Boolean = false,
)

/** One of the user's running shares. */
@Serializable
data class LiveShareInfo(val shareId: String = "", val conversationId: Long = 0, val untilTs: Long = 0)

/** The longest live location the networks offer: 8 hours. */
const val LiveLongestMs = 8 * 3_600_000L

/** The durations Share live location offers (location-sharing.md "Sending"). */
val LiveDurations: List<Pair<String, Long>> = listOf("15 minutes" to 15 * 60L, "1 hour" to 3600L, "8 hours" to 8 * 3600L)

/** What a live card shows. */
sealed interface LiveCard {
    /** Moving: updated at [updatedTs], ending at [untilTs] (0 unknown). */
    data class Moving(val updatedTs: Long, val untilTs: Long) : LiveCard

    /** Over, with the last known point's time. */
    data class Ended(val lastSeenTs: Long) : LiveCard

    /** Only its start reached most; it moves in [app]. */
    data class InApp(val app: String) : LiveCard

    /** Only its start reached most, and it is surely over by now. */
    data class Shared(val startTs: Long) : LiveCard
}

/** The card state of a live location whose start message is from [itemTs] on [network], at [now]. */
fun liveCardOf(live: LiveLocation, itemTs: Long, network: String, now: Long): LiveCard {
    if (!live.follows) {
        return if (now - itemTs < LiveLongestMs) LiveCard.InApp(networkLabel(network)) else LiveCard.Shared(itemTs)
    }
    val updated = maxOf(live.updatedTs, itemTs)
    val over = live.stopped || (live.untilTs > 0 && now >= live.untilTs) || (live.untilTs <= 0 && now - updated >= LiveLongestMs)
    return if (over) LiveCard.Ended(updated) else LiveCard.Moving(updated, live.untilTs)
}

/** The card's status line: "Live · updated 2 min ago · until 14:30", "Live location ended · last seen 14:32". */
fun liveCardLine(card: LiveCard, now: Long): String = when (card) {
    is LiveCard.Moving -> {
        val ago = friendlyTime(card.updatedTs, now).let { if (it == "now") "just now" else it }
        "Live · updated $ago" + if (card.untilTs > 0) " · until " + timeOfDay(card.untilTs, now) else ""
    }
    is LiveCard.Ended -> "Live location ended · last seen " + timeOfDay(card.lastSeenTs, now)
    is LiveCard.InApp -> "Live · follow it in ${card.app}"
    is LiveCard.Shared -> "Live location · shared " + timeOfDay(card.startTs, now)
}

suspend fun Api.liveStart(conversationId: Long, lat: Double, lng: Double, durationS: Long): LiveShareInfo =
    client.request("live.start", buildJsonObject {
        put("conversation_id", conversationId); put("lat", lat); put("lng", lng); put("duration_s", durationS)
    })

suspend fun Api.liveStop(shareId: String): Unit = client.call("live.stop", buildJsonObject { put("share_id", shareId) }).let { }

suspend fun Api.liveShares(): List<LiveShareInfo> = client.request("live.list")

/** The user's running shares, for the chat's Stop sharing; refreshed when a share starts or stops. */
object LiveShares {
    var running by mutableStateOf<List<LiveShareInfo>>(emptyList())
        private set

    suspend fun refresh(api: Api) {
        running = try { api.liveShares() } catch (e: Exception) { e.rethrowCancellation(); running }
    }

    fun inConversation(conversationId: Long, now: Long): LiveShareInfo? =
        running.firstOrNull { it.conversationId == conversationId && it.untilTs > now }
}

/** Starts and stops the platform's share: its foreground service and notification. */
interface LiveShareRunner {
    fun start(info: LiveShareInfo)
    fun stop(shareId: String)
}

@Composable
expect fun rememberLiveShareRunner(): LiveShareRunner

/**
 * A live location's bubble content: the map at its newest point and the status line, updated in
 * place. [onStop] is set on the user's own running share.
 */
@Composable
fun LiveLocationCard(item: Item, live: LiveLocation, network: String, onStop: (() -> Unit)?) {
    val services = rememberDeviceServices()
    val open = rememberUrlOpener {}
    val now = MinuteClock.now
    val card = liveCardOf(live, item.ts, network, now)
    val moving = card is LiveCard.Moving
    Column(Modifier.clickable { open(geoLink(live.lat, live.lng, "")) }) {
        MapView(MapCamera(live.lat, live.lng, 15), services, Modifier.fillMaxWidth().height(150.dp))
        Text(liveCardLine(card, now), style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis,
            color = if (moving) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            fontWeight = if (moving) FontWeight.SemiBold else FontWeight.Normal,
            modifier = Modifier.padding(start = 10.dp, end = 10.dp, top = 6.dp))
        if (onStop != null && moving) {
            TextButton(onClick = onStop, modifier = Modifier.padding(start = 2.dp)) { Text("Stop sharing") }
        }
    }
}

/** The card for a bubble: the user's own running share in this chat gets Stop sharing. */
@Composable
fun LiveLocationBubble(api: Api, item: Item, live: LiveLocation) {
    val runner = rememberLiveShareRunner()
    val scope = rememberCoroutineScope()
    if (item.fromMe) androidx.compose.runtime.LaunchedEffect(item.id) { LiveShares.refresh(api) }
    val share = if (item.fromMe) LiveShares.inConversation(item.conversationId, MinuteClock.now) else null
    LiveLocationCard(item, live, item.accountId.substringBefore(':'), onStop = share?.let { s ->
        {
            scope.launch {
                runner.stop(s.shareId)
                runCatching { api.liveStop(s.shareId) }
                LiveShares.refresh(api)
            }
        }
    })
}

/** Share live location: the durations, then Share (location-sharing.md "Sending"). */
@Composable
fun LiveShareDialog(sending: Boolean, onShare: (durationS: Long) -> Unit, onDismiss: () -> Unit) {
    var picked by remember { mutableIntStateOf(1) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Share live location") },
        text = {
            Column {
                for ((i, d) in LiveDurations.withIndex()) {
                    Row(Modifier.fillMaxWidth().selectable(selected = picked == i, onClick = { picked = i }).padding(vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        RadioButton(selected = picked == i, onClick = { picked = i })
                        Spacer(Modifier.width(8.dp))
                        Text(d.first)
                    }
                }
                Text("Your location updates in this chat until then, or until you tap Stop.",
                    style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 8.dp))
            }
        },
        confirmButton = { TextButton(enabled = !sending, onClick = { onShare(LiveDurations[picked].second) }) { Text("Share") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

/** Send current location: the point read once, on the map, with Send. */
@Composable
fun CurrentLocationDialog(lat: Double, lng: Double, sending: Boolean, onSend: () -> Unit, onDismiss: () -> Unit) {
    val services = rememberDeviceServices()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Send current location") },
        text = { MapView(MapCamera(lat, lng, 16), services, Modifier.fillMaxWidth().height(200.dp)) },
        confirmButton = { TextButton(enabled = !sending, onClick = onSend) { Text("Send") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
