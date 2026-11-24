package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Moments, inbox lifts, the Moments filter, starred people and the Reconnect screen (graph.md
// "Moments", "Starred and cadence", "The Reconnect screen"). All of it is absent while Graph is off.

@Serializable
data class GraphMoment(
    val personId: Long = 0,
    val key: String = "",
    val kind: String = "",
    val ts: Long = 0,
    val line: String = "",
    val source: String = "",
    val why: List<GraphEvidence> = emptyList(),
    val lift: Boolean = false,
    val pointerUrl: String = "",
    val actions: List<String> = emptyList(),
)

@Serializable
data class GraphDecoration(val personId: Long = 0, val line: String = "", val kind: String = "", val lift: Boolean = false)

@Serializable
data class GraphKeep(val starred: Boolean = false, val cadenceDays: Int = 0)

@Serializable
data class GraphReconnect(
    val state: String = "off",
    val fading: List<GraphCard> = emptyList(),
    val waiting: List<GraphCard> = emptyList(),
    val starred: List<GraphCard> = emptyList(),
)

suspend fun Api.graphMoments(personId: Long): List<GraphMoment> =
    client.request("graph.moments", buildJsonObject { put("person_id", personId) })
suspend fun Api.graphDecorate(): List<GraphDecoration> = client.request("graph.decorate")
suspend fun Api.graphReconnect(): GraphReconnect = client.request("graph.reconnect")
suspend fun Api.graphKeep(personId: Long): GraphKeep = client.request("graph.keep", buildJsonObject { put("person_id", personId) })
suspend fun Api.graphStar(personId: Long, on: Boolean): GraphKeep =
    client.request("graph.star", buildJsonObject { put("person_id", personId); put("on", on) })
suspend fun Api.graphCadence(personId: Long, days: Int): GraphKeep =
    client.request("graph.cadence", buildJsonObject { put("person_id", personId); put("days", days) })
suspend fun Api.graphNotify(on: Boolean): GraphStatus = client.request("graph.notify.set", buildJsonObject { put("on", on) })

/** Graph's state for screens that only decorate (the hub, the person view); null outside the app root. */
val LocalGraph = compositionLocalOf<GraphUiState?> { null }

/**
 * The hub's rows with Graph's lifts applied (graph.md "Inbox lifts and the Moments filter"): a
 * lifted person row that is not muted, archived or pinned moves to just below the pinned rows. With
 * [momentsOnly], only rows whose person has a moment today. Unchanged while Graph is off.
 */
fun liftRows(rows: List<Thread>, graph: GraphUiState?, momentsOnly: Boolean): List<Thread> {
    if (graph == null || graph.state != "on") return rows
    val deco = graph.decorations
    val withMoment = { t: Thread -> t.kind == "person" && t.personId != null && deco.containsKey(t.personId) }
    val base = if (momentsOnly) rows.filter(withMoment) else rows
    if (deco.isEmpty()) return base
    val lifts = { t: Thread -> withMoment(t) && deco[t.personId]?.lift == true && !t.muted && !t.archived && !t.pinned }
    val pinned = base.filter { it.pinned }
    val lifted = base.filter(lifts)
    return pinned + lifted + base.filter { !it.pinned && !lifts(it) }
}

/** The moment line on a hub row: a small mark and the moment, never an unread count. */
@Composable
fun HubMomentLine(thread: Thread) {
    val graph = LocalGraph.current ?: return
    if (graph.state != "on" || thread.kind != "person") return
    val d = graph.decorations[thread.personId ?: return] ?: return
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(7.dp).clip(CircleShape).background(MaterialTheme.colorScheme.tertiary))
        Spacer(Modifier.width(5.dp))
        Text(d.line, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.tertiary,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The hub's Moments filter chip, while Graph is on. */
@Composable
fun MomentsChip(selected: Boolean, onToggle: () -> Unit) {
    val graph = LocalGraph.current ?: return
    if (graph.state != "on") return
    FilterChip(selected = selected, onClick = onToggle, label = { Text("Moments") })
}

/** A person's moments, refreshed on graph.changed; empty while Graph is off. */
@Composable
fun rememberPersonMoments(api: Api, personId: Long): List<GraphMoment> {
    var moments by remember(personId) { mutableStateOf<List<GraphMoment>>(emptyList()) }
    val on = LocalGraph.current?.state == "on"
    LaunchedEffect(personId, on) {
        if (!on) { moments = emptyList(); return@LaunchedEffect }
        moments = runCatching { api.graphMoments(personId) }.getOrDefault(emptyList())
        api.client.events.collect {
            if (it.type() == "graph.changed") moments = runCatching { api.graphMoments(personId) }.getOrDefault(moments)
        }
    }
    return moments
}

/** The moments that sit after an item: newer than it and not newer than the next item. */
fun momentsBetween(moments: List<GraphMoment>, afterTs: Long, beforeTs: Long?): List<GraphMoment> =
    moments.filter { it.ts > afterTs && (beforeTs == null || it.ts <= beforeTs) }

/** Moments in a thread (graph.md "Moments in threads"): system lines, not bubbles. */
@Composable
fun MomentLines(api: Api, moments: List<GraphMoment>) {
    if (moments.isEmpty()) return
    val scope = rememberCoroutineScope()
    val uri = androidx.compose.ui.platform.LocalUriHandler.current
    val openUrl = { u: String -> runCatching { uri.openUri(u) }; Unit }
    var why by remember { mutableStateOf<GraphMoment?>(null) }
    Column(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(4.dp),
        horizontalAlignment = Alignment.CenterHorizontally) {
        for (m in moments) {
            var menu by remember(m.key) { mutableStateOf(false) }
            Box {
                Row(Modifier.clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.tertiaryContainer)
                    .clickable { if (m.pointerUrl.isNotBlank()) openUrl(m.pointerUrl) else why = m }
                    .padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(TodayGlyph, contentDescription = null, modifier = Modifier.size(14.dp))
                    Spacer(Modifier.width(6.dp))
                    Column {
                        Text(m.line, style = MaterialTheme.typography.bodySmall)
                        Text(m.source, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    TextButton(onClick = { menu = true }) { Text("⋯") }
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(text = { Text("Why do I see this?") }, onClick = { menu = false; why = m })
                    for (a in m.actions) {
                        val label = when (a) { "dismiss" -> "Dismiss"; "confirm" -> "Confirm"; "reject" -> "Not right"; else -> a }
                        DropdownMenuItem(text = { Text(label) }, onClick = {
                            menu = false
                            scope.launch { runCatching { api.graphAct(m.key, a) } }
                        })
                    }
                }
            }
        }
    }
    why?.let { m -> WhyDialog(m.line, m.why, onDismiss = { why = null }) }
}

private val cadences = listOf(0 to "Automatic", 7 to "Every week", 14 to "Every 2 weeks", 30 to "Every month",
    91 to "Every 3 months", 182 to "Every 6 months", 365 to "Every year", -1 to "Never")

/** Star and Keep in touch on the contact profile (graph.md "Starred and cadence"). */
@Composable
fun GraphKeepRow(api: Api, personId: Long) {
    val on = LocalGraph.current?.state == "on"
    var keep by remember(personId) { mutableStateOf<GraphKeep?>(null) }
    var menu by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(personId, on) { keep = if (on) runCatching { api.graphKeep(personId) }.getOrNull() else null }
    val k = keep ?: return
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(onClick = { scope.launch { keep = runCatching { api.graphStar(personId, !k.starred) }.getOrDefault(k) } }) {
            Text(if (k.starred) "★ Starred" else "☆ Star")
        }
        Box {
            TextButton(onClick = { menu = true }) {
                Text("Keep in touch: " + (cadences.firstOrNull { it.first == k.cadenceDays }?.second ?: "Every ${k.cadenceDays} days"))
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                for ((days, label) in cadences) DropdownMenuItem(text = { Text(label) }, onClick = {
                    menu = false
                    scope.launch { keep = runCatching { api.graphCadence(personId, days) }.getOrDefault(k) }
                })
            }
        }
    }
}

/** The Reconnect screen (graph.md "The Reconnect screen"): Fading, Waiting on you, Starred. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReconnectScreen(api: Api, onBack: () -> Unit, onOpenPerson: (Long) -> Unit) {
    var data by remember { mutableStateOf<GraphReconnect?>(null) }
    var why by remember { mutableStateOf<GraphCard?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() { data = runCatching { api.graphReconnect() }.getOrDefault(data) }
    LaunchedEffect(Unit) { load() }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Reconnect") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        val d = data
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            if (d == null) { item { Text("Loading…", modifier = Modifier.padding(16.dp)) }; return@LazyColumn }
            for ((title, cards) in listOf("Fading" to d.fading, "Waiting on you" to d.waiting, "Starred" to d.starred)) {
                item(key = title) {
                    Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(start = 16.dp, top = 16.dp, bottom = 4.dp))
                }
                if (cards.isEmpty()) item(key = "$title-empty") {
                    Text(if (title == "Starred") "Star people on their profile to keep them here." else "Nobody right now.",
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 16.dp))
                }
                items(cards, key = { title + it.key }) { c ->
                    Row(Modifier.fillMaxWidth().clickable { c.person?.let { onOpenPerson(it.id) } }.padding(horizontal = 16.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Avatar(c.title, "", c.person?.avatar ?: "", api, size = 40)
                        Spacer(Modifier.width(12.dp))
                        Column(Modifier.weight(1f)) {
                            Text(c.title, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(c.line, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            if (c.detail.isNotBlank()) Text(c.detail, style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if ("snooze" in c.actions) {
                            var menu by remember(c.key) { mutableStateOf(false) }
                            Box {
                                TextButton(onClick = { menu = true }) { Text("⋯") }
                                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                    DropdownMenuItem(text = { Text("Why do I see this?") }, onClick = { menu = false; why = c })
                                    DropdownMenuItem(text = { Text("Snooze a month") }, onClick = {
                                        menu = false; scope.launch { runCatching { api.graphAct(c.key, "snooze") }; load() }
                                    })
                                    DropdownMenuItem(text = { Text("Fine as it is") }, onClick = {
                                        menu = false; scope.launch { runCatching { api.graphAct(c.key, "fine", c.lastTs) }; load() }
                                    })
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    why?.let { c -> WhyDialog(c.title, c.why, onDismiss = { why = null }) }
}
