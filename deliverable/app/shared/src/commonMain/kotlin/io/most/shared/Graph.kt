package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Graph (graph.md): the optional layer of facts about people, and the Today feed. Everything here
// shows only while the core says Graph is on; with Graph off the app is exactly as without it.

@Serializable
data class GraphPerson(val id: Long = 0, val name: String = "", val avatar: String = "")

@Serializable
data class GraphEvidence(val source: String = "", val label: String = "", val ts: Long = 0, val note: String = "")

@Serializable
data class GraphCard(
    val key: String,
    val kind: String = "",
    val day: String = "",
    val ts: Long = 0,
    val person: GraphPerson? = null,
    val people: List<GraphPerson> = emptyList(),
    val title: String = "",
    val line: String = "",
    val detail: String = "",
    val source: String = "",
    val why: List<GraphEvidence> = emptyList(),
    val actions: List<String> = emptyList(),
    val new: Boolean = false,
    val conversationId: Long = 0,
    val threadKind: String = "",
    val threadPersonId: Long = 0,
    val lastTs: Long = 0,
    /** Opens the network's own app, for a pointer (graph.md "Network emails, statuses and events"). */
    val pointerUrl: String = "",
)

@Serializable
data class GraphSection(val id: String, val title: String = "", val day: String = "", val cards: List<GraphCard> = emptyList())

@Serializable
data class GraphFeed(val state: String = "off", val sections: List<GraphSection> = emptyList(), val unseen: Int = 0)

@Serializable
data class GraphSource(
    val id: String,
    val name: String = "",
    val group: String = "",
    val reads: String = "",
    val gives: String = "",
    @SerialName("class") val sourceClass: String = "",
    val handling: String = "",
    val hosts: List<String> = emptyList(),
    val needs: String = "",
    val defaultOn: Boolean = false,
    val stored: Boolean = false,
    val enabled: Boolean = false,
)

@Serializable
data class GraphHidden(val personId: Long = 0, val name: String = "", val avatar: String = "", val identities: List<String> = emptyList())

@Serializable
data class GraphStatus(
    val state: String = "off",
    val hasData: Boolean = false,
    val notifyBirthdays: Boolean = false,
    val sources: List<GraphSource> = emptyList(),
    val hidden: List<GraphHidden> = emptyList(),
)

@Serializable
data class GraphFactValue(val text: String = "", val sources: List<GraphEvidence> = emptyList())

@Serializable
data class GraphFact(
    val predicate: String = "",
    val label: String = "",
    val text: String = "",
    val sources: List<GraphEvidence> = emptyList(),
    val others: List<GraphFactValue> = emptyList(),
)

suspend fun Api.graphStatus(): GraphStatus = client.request("graph.status")
suspend fun Api.graphSetState(state: String): GraphStatus =
    client.request("graph.set_state", buildJsonObject { put("state", state) })
suspend fun Api.graphSetSource(id: String, on: Boolean): GraphStatus =
    client.request("graph.source.set", buildJsonObject { put("id", id); put("on", on) })
suspend fun Api.graphForget(source: String): GraphStatus =
    client.request("graph.forget", buildJsonObject { put("source", source) })
suspend fun Api.graphToday(): GraphFeed = client.request("graph.today")
suspend fun Api.graphSeen(keys: List<String>) {
    client.call("graph.seen", buildJsonObject { put("keys", JsonArray(keys.map { JsonPrimitive(it) })) })
}
suspend fun Api.graphAct(key: String, action: String, lastTs: Long = 0) {
    client.call("graph.act", buildJsonObject { put("key", key); put("action", action); put("last_ts", lastTs) })
}
suspend fun Api.graphHidePerson(personId: Long) {
    client.call("graph.hide_person", buildJsonObject { put("person_id", personId) })
}
suspend fun Api.graphShowPerson(identities: List<String>): GraphStatus =
    client.request("graph.show_person", buildJsonObject { put("identities", JsonArray(identities.map { JsonPrimitive(it) })) })
@Serializable
data class GraphPlacePerson(val person: GraphPerson = GraphPerson(), val address: String = "", val why: List<GraphEvidence> = emptyList())

@Serializable
data class GraphPlace(val key: String, val city: String = "", val region: String = "", val country: String = "",
    val people: List<GraphPlacePerson> = emptyList(), val lat: Double = 0.0, val lon: Double = 0.0, val matched: Boolean = false)

@Serializable
data class GraphPlaces(val state: String = "off", val places: List<GraphPlace> = emptyList())

suspend fun Api.graphPlaces(query: String): GraphPlaces =
    client.request("graph.places", buildJsonObject { put("query", query) })
@Serializable
data class GraphIcsFeed(val url: String = "", val host: String = "", val lastFetch: Long = 0, val error: String = "", val events: Int = 0)

suspend fun Api.graphFeeds(): List<GraphIcsFeed> = client.request("graph.ics.list")
suspend fun Api.graphAddFeed(url: String): List<GraphIcsFeed> = client.request("graph.ics.add", buildJsonObject { put("url", url) })
suspend fun Api.graphRemoveFeed(url: String): List<GraphIcsFeed> = client.request("graph.ics.remove", buildJsonObject { put("url", url) })

suspend fun Api.graphFacts(personId: Long): List<GraphFact> =
    client.request("graph.facts", buildJsonObject { put("person_id", personId) })

/** Today on the rail: a sun. */
val TodayGlyph: ImageVector = ImageVector.Builder("today", 24.dp, 24.dp, 24f, 24f).apply {
    path(stroke = SolidColor(Color.Black), strokeLineWidth = 2f, strokeLineCap = StrokeCap.Round) {
        moveTo(16f, 12f)
        arcTo(4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 8f, 12f)
        arcTo(4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16f, 12f)
        close()
        moveTo(12f, 2.5f); lineTo(12f, 4.5f)
        moveTo(12f, 19.5f); lineTo(12f, 21.5f)
        moveTo(2.5f, 12f); lineTo(4.5f, 12f)
        moveTo(19.5f, 12f); lineTo(21.5f, 12f)
        moveTo(5.3f, 5.3f); lineTo(6.7f, 6.7f)
        moveTo(17.3f, 17.3f); lineTo(18.7f, 18.7f)
        moveTo(5.3f, 18.7f); lineTo(6.7f, 17.3f)
        moveTo(17.3f, 6.7f); lineTo(18.7f, 5.3f)
    }
}.build()

/** The app's view of Graph: its state and whether Today has unseen cards, for the rail entry. */
class GraphUiState(val api: Api) {
    var state by mutableStateOf("off")
    var unseen by mutableStateOf(0)
    /** Today's moments per person, for the hub's lifts and moment lines (graph.md "Moments"). */
    var decorations by mutableStateOf<Map<Long, GraphDecoration>>(emptyMap())

    suspend fun refresh() {
        val st = runCatching { api.graphStatus() }.getOrNull() ?: return
        state = st.state
        unseen = if (st.state == "on") runCatching { api.graphToday().unseen }.getOrDefault(0) else 0
        decorations = if (st.state == "on") runCatching { api.graphDecorate().associateBy { it.personId } }.getOrDefault(decorations)
            else emptyMap()
    }
}

/**
 * Graph's state for the whole app, refreshed on graph.changed. It also asks the platform to read
 * the phone's contacts again when the core says so (graph.md "On and off").
 */
@Composable
fun rememberGraphState(api: Api): GraphUiState {
    val g = remember(api) { GraphUiState(api) }
    LaunchedEffect(api) {
        g.refresh()
        api.client.events.collect { evt ->
            when (evt.type()) {
                "graph.changed" -> g.refresh()
                "graph.reread_contacts" -> PhoneContactsHook.resync?.invoke()
            }
        }
    }
    // A new day brings new cards; checking hourly is enough for a dot.
    LaunchedEffect(MinuteClock.now / 3_600_000) { g.refresh() }
    return g
}

/** The rail's Today entry (views.md "Channel rail"): only while Graph is on, with a dot for unseen cards. */
@Composable
fun ColumnScope.TodayRailEntry(graph: GraphUiState, onOpen: () -> Unit) {
    if (graph.state != "on") return
    Column(
        Modifier.fillMaxWidth().clickable(onClick = onOpen).padding(vertical = 3.dp)
            .semantics(mergeDescendants = true) { contentDescription = if (graph.unseen > 0) "Today, new" else "Today" },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box {
            Box(Modifier.size(40.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center) {
                Icon(TodayGlyph, contentDescription = null, modifier = Modifier.size(22.dp))
            }
            if (graph.unseen > 0) {
                Box(Modifier.align(Alignment.TopEnd).offset(x = 2.dp, y = 0.dp).size(9.dp).clip(CircleShape)
                    .background(MaterialTheme.colorScheme.primary))
            }
        }
    }
}

/** Today (graph.md "Today"): the coming week's birthdays, anniversaries and events, then Reconnect. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TodayScreen(api: Api, onBack: () -> Unit, onOpenPerson: (Long) -> Unit, onOpenConversation: (Long, String) -> Unit,
    onSettings: () -> Unit, onPlaces: () -> Unit = {}, onReconnect: () -> Unit = {}, onNearby: () -> Unit = {},
    onCircles: () -> Unit = {}) {
    var feed by remember { mutableStateOf<GraphFeed?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var why by remember { mutableStateOf<GraphCard?>(null) }
    val scope = rememberCoroutineScope()
    val uri = androidx.compose.ui.platform.LocalUriHandler.current
    suspend fun load() {
        try {
            val f = api.graphToday()
            feed = f
            error = null
            // Opening Today marks what it shows as seen; the rail's dot is only about unseen cards.
            val unseen = f.sections.flatMap { s -> s.cards.filter { it.new }.map { it.key } }
            if (unseen.isNotEmpty()) api.graphSeen(unseen)
        } catch (e: Exception) {
            error = e.message
        }
    }
    LaunchedEffect(Unit) {
        load()
        api.client.events.collect { if (it.type() == "graph.changed") feed = runCatching { api.graphToday() }.getOrDefault(feed) }
    }
    fun act(card: GraphCard, action: String) {
        scope.launch {
            try {
                when (action) {
                    "hide_person" -> card.person?.let { api.graphHidePerson(it.id) }
                    else -> api.graphAct(card.key, action, card.lastTs)
                }
                feed = api.graphToday()
            } catch (e: Exception) {
                error = e.message
            }
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Today") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = { TextButton(onClick = onSettings) { Text("Settings") } })
    }) { padding ->
        val f = feed
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            // Graph's other views (graph.md): Reconnect, Nearby and Places.
            item(key = "views") {
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    androidx.compose.material3.AssistChip(onClick = onReconnect, label = { Text("Reconnect") })
                    androidx.compose.material3.AssistChip(onClick = onNearby, label = { Text("Nearby") })
                    androidx.compose.material3.AssistChip(onClick = onPlaces, label = { Text("Places") })
                    androidx.compose.material3.AssistChip(onClick = onCircles, label = { Text("Circles") })
                }
            }
            error?.let { e -> item { Text(e, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp)) } }
            if (f == null) {
                item { Text("Loading…", modifier = Modifier.padding(16.dp)) }
            } else if (f.state != "on") {
                item { Text("Graph is off. Turn it on in Settings → Graph.", modifier = Modifier.padding(16.dp)) }
            } else if (f.sections.isEmpty()) {
                item {
                    Text("Nothing coming up this week. Graph learns birthdays and anniversaries from your phone contacts, " +
                        "events from your phone calendar, and who you are drifting apart from from when you last talked.",
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(16.dp))
                }
            } else {
                for (s in f.sections) {
                    item(key = s.id) {
                        Text(s.title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 4.dp))
                    }
                    items(s.cards, key = { s.id + "/" + it.key }) { c ->
                        TodayCard(api, c, onWhy = { why = c }, onAction = { a ->
                            when (a) {
                                "message" -> c.person?.let { onOpenPerson(it.id) }
                                "pointer" -> runCatching { uri.openUri(c.pointerUrl) }
                                "open" -> if (c.threadKind == "person" && c.threadPersonId != 0L) onOpenPerson(c.threadPersonId)
                                    else if (c.conversationId != 0L) onOpenConversation(c.conversationId, c.title)
                                else -> act(c, a)
                            }
                        })
                    }
                }
            }
        }
    }
    why?.let { c -> WhyDialog(c.title, c.why, onDismiss = { why = null }) }
}

private fun actionLabel(a: String): String = when (a) {
    "message" -> "Message"
    "open" -> "Open"
    "dismiss" -> "Dismiss"
    "snooze" -> "Snooze a month"
    "fine" -> "Fine as it is"
    "hide_person" -> "Hide from Graph"
    "pointer" -> "Open in app"
    "confirm" -> "Confirm"
    "reject" -> "Not right"
    else -> a
}

@Composable
private fun TodayCard(api: Api, c: GraphCard, onWhy: () -> Unit, onAction: (String) -> Unit) {
    var menu by remember { mutableStateOf(false) }
    Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
        Column(Modifier.padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                val p = c.person
                Avatar(p?.name ?: c.title, "", p?.avatar ?: "", api, size = 40)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(c.title, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(c.line, style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (c.detail.isNotBlank()) {
                        Text(c.detail, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Text(c.source, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Box {
                    TextButton(onClick = { menu = true }) { Text("⋯") }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text("Why do I see this?") }, onClick = { menu = false; onWhy() })
                        for (a in c.actions.filter { it == "hide_person" || it == "dismiss" || it == "reject" }) {
                            DropdownMenuItem(text = { Text(actionLabel(a)) }, onClick = { menu = false; onAction(a) })
                        }
                    }
                }
            }
            val main = c.actions.filter { it != "hide_person" && it != "dismiss" && it != "reject" }
            if (main.isNotEmpty()) {
                Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (a in main) OutlinedButton(onClick = { onAction(a) }) { Text(actionLabel(a)) }
                }
            }
        }
    }
}

/** Why do I see this? (graph.md "Today"): every source of a card or fact in plain words. */
@Composable
fun WhyDialog(title: String, why: List<GraphEvidence>, onDismiss: () -> Unit) {
    AlertDialog(onDismissRequest = onDismiss, confirmButton = { TextButton(onClick = onDismiss) { Text("OK") } },
        title = { Text("Why do I see this?") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(title, style = MaterialTheme.typography.titleSmall)
                if (why.isEmpty()) Text("No source recorded.")
                for (e in why) {
                    Column {
                        Text(e.label + if (e.ts > 0) " · read " + friendlyDay(e.ts) else "", style = MaterialTheme.typography.bodyMedium)
                        if (e.note.isNotBlank()) Text(e.note, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Text("Everything Graph knows stays on this device.", style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        })
}

/** Settings → Graph (views.md "Today and Graph settings"), generated from the core's source registry. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GraphSettingsScreen(api: Api, onBack: () -> Unit) {
    var st by remember { mutableStateOf<GraphStatus?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var askOff by remember { mutableStateOf(false) }
    var askDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    fun run(block: suspend () -> GraphStatus?) {
        scope.launch {
            try {
                block()?.let { st = it }
                error = null
            } catch (e: Exception) {
                error = e.message
            }
        }
    }
    LaunchedEffect(Unit) { run { api.graphStatus() } }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Graph") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        val s = st
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("Graph collects facts about your people (birthdays, anniversaries, addresses, employers) from what is already " +
                "on this device, and shows what is coming up in Today. Every fact has its source. Nothing leaves the device, " +
                "and chats work the same with Graph off.", style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (s == null) {
                Text("Loading…")
                return@Column
            }
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Graph", style = MaterialTheme.typography.titleMedium)
                    Text(when (s.state) {
                        "on" -> "On"
                        "paused" -> "Paused: nothing runs or shows; your Graph data is kept"
                        else -> "Off"
                    }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = s.state == "on", onCheckedChange = { on ->
                    if (on) run { api.graphSetState("on") } else askOff = true
                })
            }
            if (s.state == "off") return@Column
            HorizontalDivider()
            Text("Sources", style = MaterialTheme.typography.titleMedium)
            for ((group, sources) in s.sources.groupBy { it.group }) {
                Text(group, style = MaterialTheme.typography.labelLarge)
                for (src in sources) {
                    Column(Modifier.fillMaxWidth()) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(src.name, Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge)
                            Switch(checked = src.enabled, enabled = s.state == "on",
                                onCheckedChange = { on -> run { api.graphSetSource(src.id, on) } })
                        }
                        Text(src.reads, style = MaterialTheme.typography.bodySmall)
                        Text(src.gives, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text((if (src.hosts.isEmpty()) "Contacts nothing" else "Contacts " + src.hosts.joinToString(", ")) +
                            " · Needs: " + src.needs, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                        if (src.stored) TextButton(onClick = { run { api.graphForget(src.id) } }) { Text("Forget what was learned from it") }
                    }
                }
            }
            HorizontalDivider()
            GraphFeedsSection(api, enabled = s.state == "on")
            HorizontalDivider()
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Notify me of birthdays", style = MaterialTheme.typography.bodyLarge)
                    Text("At 9:00, one notification per birthday of the day. Off by default.",
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = s.notifyBirthdays, enabled = s.state == "on", onCheckedChange = { on -> run { api.graphNotify(on) } })
            }
            if (s.hidden.isNotEmpty()) {
                HorizontalDivider()
                Text("Hidden from Graph", style = MaterialTheme.typography.titleMedium)
                for (h in s.hidden) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(h.name, "", h.avatar, api, size = 32)
                        Spacer(Modifier.width(10.dp))
                        Text(h.name, Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        TextButton(onClick = { run { api.graphShowPerson(h.identities) } }) { Text("Show again") }
                    }
                }
            }
            HorizontalDivider()
            OutlinedButton(onClick = { askDelete = true }) { Text("Delete Graph's data") }
            Spacer(Modifier.height(24.dp))
        }
    }
    if (askOff) {
        AlertDialog(onDismissRequest = { askOff = false },
            title = { Text("Turn Graph off?") },
            text = { Text("Keep Graph's data to turn it back on later where it stopped, or delete everything Graph learned.") },
            confirmButton = { TextButton(onClick = { askOff = false; run { api.graphSetState("paused") } }) { Text("Keep Graph's data") } },
            dismissButton = { TextButton(onClick = { askOff = false; run { api.graphSetState("off") } }) { Text("Delete Graph's data") } })
    }
    if (askDelete) {
        AlertDialog(onDismissRequest = { askDelete = false },
            title = { Text("Delete Graph's data?") },
            text = { Text("Everything Graph learned is deleted and Graph turns off. Your chats, contacts and merges are not touched.") },
            confirmButton = { TextButton(onClick = { askDelete = false; run { api.graphSetState("off") } }) { Text("Delete") } },
            dismissButton = { TextButton(onClick = { askDelete = false }) { Text("Cancel") } })
    }
}

/** The contact profile's About (graph.md "Profile"): the person's facts with their sources, while Graph is on. */
@Composable
fun GraphAbout(api: Api, personId: Long) {
    var facts by remember(personId) { mutableStateOf<List<GraphFact>>(emptyList()) }
    var why by remember { mutableStateOf<GraphFact?>(null) }
    LaunchedEffect(personId) {
        facts = runCatching { api.graphFacts(personId) }.getOrDefault(emptyList())
        api.client.events.collect {
            if (it.type() == "graph.changed") facts = runCatching { api.graphFacts(personId) }.getOrDefault(facts)
        }
    }
    if (facts.isEmpty()) return
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text("About", style = MaterialTheme.typography.titleSmall)
        for (f in facts) {
            Row(Modifier.fillMaxWidth().clickable { why = f }.padding(vertical = 4.dp)) {
                Text(f.label, Modifier.width(96.dp), style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                Column(Modifier.weight(1f)) {
                    Text(f.text, style = MaterialTheme.typography.bodyMedium)
                    Text(f.sources.firstOrNull()?.label ?: "", style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (f.others.isNotEmpty()) Text("Also " + f.others.joinToString(", ") { it.text },
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
    why?.let { f ->
        val all = f.sources + f.others.flatMap { o -> o.sources.map { it.copy(note = "Says " + o.text) } }
        WhyDialog(f.label + ": " + f.text, all, onDismiss = { why = null })
    }
}

/** Places (graph.md "Places"): the cities people live in, from their contact cards, with a search field. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PlacesScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit) {
    var query by remember { mutableStateOf("") }
    var result by remember { mutableStateOf<GraphPlaces?>(null) }
    var open by remember { mutableStateOf<String?>(null) }
    var why by remember { mutableStateOf<GraphPlacePerson?>(null) }
    var map by remember { mutableStateOf(false) }
    LaunchedEffect(query) {
        if (query.isNotEmpty()) kotlinx.coroutines.delay(250)
        result = runCatching { api.graphPlaces(query.trim()) }.getOrDefault(result)
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Places") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = { TextButton(onClick = { map = !map }) { Text(if (map) "List" else "Map") } })
    }) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                androidx.compose.material3.OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true,
                    placeholder = { Text("City, region or country") }, modifier = Modifier.fillMaxWidth().padding(12.dp))
            }
            val r = result
            when {
                r == null -> item { Text("Loading…", modifier = Modifier.padding(16.dp)) }
                map && r.state == "on" -> item(key = "map") { PlacesMap(api, r.places, onOpenProfile) }
                r.state != "on" -> item { Text("Graph is off.", modifier = Modifier.padding(16.dp)) }
                r.places.isEmpty() -> item {
                    Text(if (query.isBlank()) "No addresses yet. Places come from the addresses on your phone contacts." else "No place matches.",
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(16.dp))
                }
                else -> for (pl in r.places) {
                    item(key = pl.key) {
                        Row(Modifier.fillMaxWidth().clickable { open = if (open == pl.key) null else pl.key }
                            .padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text(pl.city, style = MaterialTheme.typography.titleMedium)
                                val sub = listOf(pl.region, pl.country).filter { it.isNotBlank() && !it.equals(pl.city, ignoreCase = true) }
                                if (sub.isNotEmpty()) Text(sub.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                for (pp in pl.people.take(3)) Avatar(pp.person.name, "", pp.person.avatar, api, size = 28)
                            }
                            Spacer(Modifier.width(8.dp))
                            Text("${pl.people.size}", style = MaterialTheme.typography.titleSmall)
                        }
                    }
                    if (open == pl.key) items(pl.people, key = { pl.key + "/" + it.person.id }) { pp ->
                        Row(Modifier.fillMaxWidth().clickable { onOpenProfile(pp.person.id) }
                            .padding(start = 32.dp, end = 16.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                            Avatar(pp.person.name, "", pp.person.avatar, api, size = 32)
                            Spacer(Modifier.width(10.dp))
                            Column(Modifier.weight(1f)) {
                                Text(pp.person.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(pp.address, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            TextButton(onClick = { why = pp }) { Text("Why?") }
                        }
                    }
                }
            }
        }
    }
    why?.let { pp -> WhyDialog(pp.person.name + ": " + pp.address, pp.why, onDismiss = { why = null }) }
}

/** Settings → Graph → Calendar feeds (graph.md "Events from email and calendar feeds"). */
@Composable
fun GraphFeedsSection(api: Api, enabled: Boolean) {
    var feeds by remember { mutableStateOf<List<GraphIcsFeed>>(emptyList()) }
    var link by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(enabled) { if (enabled) feeds = runCatching { api.graphFeeds() }.getOrDefault(emptyList()) }
    Text("Calendar feeds", style = MaterialTheme.typography.titleMedium)
    Text("Paste an ICS link (a Luma calendar, a Meetup group). most fetches it hourly from that site only, and shows " +
        "its events with the people you know who attend.", style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant)
    for (f in feeds) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(f.host, style = MaterialTheme.typography.bodyLarge)
                Text(when {
                    f.error.isNotBlank() -> "Error: " + f.error
                    f.lastFetch == 0L -> "Not fetched yet"
                    else -> "${f.events} events · fetched " + friendlyTime(f.lastFetch)
                }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            TextButton(onClick = { scope.launch { feeds = runCatching { api.graphRemoveFeed(f.url) }.getOrDefault(feeds) } }) { Text("Remove") }
        }
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        androidx.compose.material3.OutlinedTextField(value = link, onValueChange = { link = it }, singleLine = true, enabled = enabled,
            placeholder = { Text("https://… or webcal://…") }, modifier = Modifier.weight(1f))
        TextButton(enabled = enabled && link.isNotBlank(), onClick = {
            scope.launch {
                try { feeds = api.graphAddFeed(link.trim()); link = ""; error = null } catch (e: Exception) { error = e.message }
            }
        }) { Text("Add") }
    }
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
}
