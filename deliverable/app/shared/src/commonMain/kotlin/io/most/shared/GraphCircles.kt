package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Connections, circles and bridges (graph.md "Connections"). Absent while Graph is off.

@Serializable
data class GraphConnection(val person: GraphPerson = GraphPerson(), val weight: Double = 0.0, val line: String = "",
    val why: List<GraphEvidence> = emptyList())

@Serializable
data class GraphCircle(val key: String, val name: String = "", val members: List<GraphPerson> = emptyList())

@Serializable
data class GraphBridge(val person: GraphPerson = GraphPerson(), val circles: List<String> = emptyList())

@Serializable
data class GraphCircles(val state: String = "off", val circles: List<GraphCircle> = emptyList(), val bridges: List<GraphBridge> = emptyList())

@Serializable
data class GraphKnowAt(val person: GraphPerson = GraphPerson(), val reason: String = "")

suspend fun Api.graphConnections(personId: Long): List<GraphConnection> =
    client.request("graph.connections", buildJsonObject { put("person_id", personId) })
suspend fun Api.graphCircles(): GraphCircles = client.request("graph.circles")
suspend fun Api.graphWho(query: String): List<GraphKnowAt> = client.request("graph.who", buildJsonObject { put("query", query) })

/** The profile's Connections (graph.md "On the profile"). */
@Composable
fun GraphConnectionsSection(api: Api, personId: Long, onOpenProfile: (Long) -> Unit) {
    val on = LocalGraph.current?.state == "on"
    var list by remember(personId) { mutableStateOf<List<GraphConnection>>(emptyList()) }
    var why by remember { mutableStateOf<GraphConnection?>(null) }
    LaunchedEffect(personId, on) { list = if (on) runCatching { api.graphConnections(personId) }.getOrDefault(emptyList()) else emptyList() }
    if (list.isEmpty()) return
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text("Connections", style = MaterialTheme.typography.titleSmall)
        for (c in list) {
            Row(Modifier.fillMaxWidth().clickable { onOpenProfile(c.person.id) }.padding(vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Avatar(c.person.name, "", c.person.avatar, api, size = 32)
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(c.person.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(c.line, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                TextButton(onClick = { why = c }) { Text("How?") }
            }
        }
    }
    why?.let { c -> WhyDialog("How they know each other: " + c.person.name, c.why, onDismiss = { why = null }) }
}

/** Circles (graph.md "Circles"): circles, bridges, and Who do I know at…. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CirclesScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit) {
    var data by remember { mutableStateOf<GraphCircles?>(null) }
    var query by remember { mutableStateOf("") }
    var who by remember { mutableStateOf<List<GraphKnowAt>>(emptyList()) }
    var open by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { data = runCatching { api.graphCircles() }.getOrNull() }
    LaunchedEffect(query) {
        if (query.isBlank()) { who = emptyList(); return@LaunchedEffect }
        kotlinx.coroutines.delay(250)
        who = runCatching { api.graphWho(query.trim()) }.getOrDefault(emptyList())
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Connections") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true,
                    placeholder = { Text("Who do I know at… (employer, city, group)") }, modifier = Modifier.fillMaxWidth().padding(12.dp))
            }
            if (query.isNotBlank()) {
                if (who.isEmpty()) item { Text("Nobody found.", modifier = Modifier.padding(16.dp)) }
                items(who, key = { "w" + it.person.id + it.reason }) { w -> PersonLine(api, w.person, w.reason) { onOpenProfile(w.person.id) } }
                return@LazyColumn
            }
            val d = data
            if (d == null) { item { Text("Loading…", modifier = Modifier.padding(16.dp)) }; return@LazyColumn }
            if (d.circles.isEmpty()) item {
                Text("No circles yet. Circles come from shared group chats, emails, meetings and employers.",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(16.dp))
            }
            for (c in d.circles) {
                item(key = c.key) {
                    Row(Modifier.fillMaxWidth().clickable { open = if (open == c.key) null else c.key }.padding(horizontal = 16.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(c.name, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(c.members.take(4).joinToString(", ") { it.name } + if (c.members.size > 4) " and ${c.members.size - 4} more" else "",
                                style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                            for (m in c.members.take(3)) Avatar(m.name, "", m.avatar, api, size = 28)
                        }
                        Spacer(Modifier.width(8.dp))
                        Text("${c.members.size}", style = MaterialTheme.typography.titleSmall)
                    }
                }
                if (open == c.key) items(c.members, key = { c.key + "/" + it.id }) { m -> PersonLine(api, m, "", indent = true) { onOpenProfile(m.id) } }
            }
            if (d.bridges.isNotEmpty()) {
                item(key = "bridges") {
                    Text("Bridges", style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(start = 16.dp, top = 16.dp, bottom = 4.dp))
                }
                items(d.bridges, key = { "b" + it.person.id }) { b ->
                    PersonLine(api, b.person, "Connects " + b.circles.joinToString(" and ")) { onOpenProfile(b.person.id) }
                }
            }
        }
    }
}

@Composable
private fun PersonLine(api: Api, p: GraphPerson, sub: String, indent: Boolean = false, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(start = if (indent) 32.dp else 16.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Avatar(p.name, "", p.avatar, api, size = 32)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (sub.isNotBlank()) Text(sub, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
