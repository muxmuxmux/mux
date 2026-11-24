package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

// The network chips and in-contact search of the person view, All activity and merged groups
// (views.md "Network filter and search"). The core does the filtering; these only pick its inputs.

/** The chip label of a network: "Email" for mail, "SMS/RCS" for Google Messages. */
fun chipLabel(network: String): String = when (network) {
    "gmail", "outlook", "imap", "email" -> "Email"
    "gmessages" -> "SMS/RCS"
    else -> networkLabel(network)
}

/** All, then one chip per network. Shown only when there is more than one network to pick from. */
@Composable
fun NetworkChips(networks: List<String>, selected: String?, allSelected: Boolean = selected == null, active: List<String> = listOfNotNull(selected), onSelect: (String?) -> Unit) {
    if (networks.size < 2 && allSelected) return
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        FilterChip(selected = allSelected, onClick = { onSelect(null) }, label = { Text("All") })
        for (n in networks) {
            FilterChip(selected = n in active, onClick = { onSelect(if (selected == n) null else n) },
                leadingIcon = { NetworkIcon(n, 14) }, label = { Text(chipLabel(n)) })
        }
    }
}

/**
 * After a send, keeps the newest message in view (views.md "Composer"): call the returned function on
 * send; it scrolls to the newest row now and again whenever the newest message changes during the next
 * few seconds, so the sent message, which arrives a moment later, is shown too.
 */
@Composable
fun rememberScrollToNewest(listState: androidx.compose.foundation.lazy.LazyListState, newestId: Long?): () -> Unit {
    var armedUntil by androidx.compose.runtime.remember { androidx.compose.runtime.mutableLongStateOf(0L) }
    androidx.compose.runtime.LaunchedEffect(newestId, armedUntil) {
        if (nowMillis() < armedUntil) listState.scrollToItem(0)
    }
    return { armedUntil = nowMillis() + 8_000 }
}

/**
 * Prepends an older page to a filtered timeline. Returns null when the network filter changed while
 * the page loaded: that page belongs to the old filter and must not mix into the new list.
 */
fun prependOlder(entries: List<TimelineEntry>, older: List<TimelineEntry>, requested: List<String>, current: List<String>): List<TimelineEntry>? {
    if (requested != current) return null
    return older.filter { o -> entries.none { it.item?.id == o.item?.id } } + entries
}

/**
 * The search field shown while searching within a contact or group. With [onClose] it opens focused
 * and ends in an ✕ that closes search (views.md "Network filter and search").
 */
@Composable
fun TimelineSearchField(query: String, onQuery: (String) -> Unit, hint: String, onClose: (() -> Unit)? = null) {
    val focus = remember { FocusRequester() }
    OutlinedTextField(value = query, onValueChange = onQuery, singleLine = true, placeholder = { Text(hint) },
        trailingIcon = onClose?.let { close -> {
            IconButton(onClick = close) { Icon(Glyphs.Close, contentDescription = "Close search", modifier = Modifier.size(20.dp)) }
        } },
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp).focusRequester(focus))
    if (onClose != null) LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
}

/** Search results as snippets, newest first; tapping one jumps to it in the timeline. */
@Composable
fun TimelineSearchResults(results: List<TimelineEntry>, searching: Boolean, modifier: Modifier, onPick: (Item) -> Unit) {
    LazyColumn(modifier) {
        if (results.isEmpty()) {
            item { Text(if (searching) "Searching…" else "No messages found.", modifier = Modifier.padding(16.dp)) }
        }
        items(results.asReversed(), key = { "s${it.item?.id}" }) { e ->
            val item = e.item ?: return@items
            Column(Modifier.fillMaxWidth().clickable { onPick(item) }.padding(horizontal = 12.dp, vertical = 8.dp)) {
                Row {
                    NetworkIcon(e.network, 12)
                    Text(" " + (if (item.fromMe) "You" else item.senderName.ifBlank { chipLabel(e.network) }) +
                        (e.group?.let { " · in ${it.title}" } ?: "") + " · " + friendlyTime(item.ts, MinuteClock.now),
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                Text(item.summary, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            HorizontalDivider(thickness = 0.5.dp)
        }
    }
}

/**
 * The page a search result jumps to: a few items before it, then everything from it to now, so the
 * view's usual "refresh the newest page" keeps working after the jump.
 */
suspend fun jumpPage(item: Item, fetch: suspend (TimelineQuery) -> List<TimelineEntry>, networks: List<String>): List<TimelineEntry> {
    val older = fetch(TimelineQuery(networks = networks, beforeTs = item.ts, limit = 20))
    val newer = fetch(TimelineQuery(networks = networks, afterTs = item.ts, limit = 1000))
    return older + newer.filter { n -> older.none { it.item?.id == n.item?.id } }
}
