package io.most.shared

import androidx.compose.foundation.background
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The Graph page (graph.md "Graph page"): everyone linked, as one live picture.

@Serializable
data class GraphNetworkNode(val person: GraphPerson = GraphPerson(), val circle: Long = 0, val strength: Double = 0.0)

@Serializable
data class GraphNetworkLink(val a: Long = 0, val b: Long = 0, val weight: Double = 0.0)

@Serializable
data class GraphNetwork(val state: String = "off", val nodes: List<GraphNetworkNode> = emptyList(),
    val links: List<GraphNetworkLink> = emptyList(), val total: Int = 0)

suspend fun Api.graphNetwork(limit: Int = 0): GraphNetwork = client.request("graph.network", buildJsonObject { put("limit", limit) })

/** The force graph's people and links for the network, sizes by how connected each person is. */
fun forceDataOf(net: GraphNetwork): Pair<List<ForceNode>, List<ForceLink>> {
    val maxS = net.nodes.maxOfOrNull { it.strength }?.coerceAtLeast(0.1) ?: 1.0
    val nodes = net.nodes.map { ForceNode(it.person.id, it.person.name, it.person.avatar, it.circle, (it.strength / maxS).toFloat()) }
    val links = net.links.map { ForceLink(it.a, it.b, it.weight.toFloat()) }
    return nodes to links
}

/** The rail's Graph: three linked dots. */
val NetworkGlyph: ImageVector = ImageVector.Builder("graph_network", 24.dp, 24.dp, 24f, 24f).apply {
    path(stroke = SolidColor(Color.Black), strokeLineWidth = 1.8f, strokeLineCap = StrokeCap.Round) {
        moveTo(7.6f, 8.2f); lineTo(10.6f, 15.4f)
        moveTo(8.6f, 6.6f); lineTo(15.6f, 7.4f)
        moveTo(17.6f, 9.4f); lineTo(13.6f, 15.6f)
    }
    path(fill = SolidColor(Color.Black)) {
        moveTo(9f, 6.5f); arcTo(2.5f, 2.5f, 0f, true, true, 4f, 6.5f); arcTo(2.5f, 2.5f, 0f, true, true, 9f, 6.5f); close()
        moveTo(20.5f, 7.5f); arcTo(2.5f, 2.5f, 0f, true, true, 15.5f, 7.5f); arcTo(2.5f, 2.5f, 0f, true, true, 20.5f, 7.5f); close()
        moveTo(14.5f, 17.5f); arcTo(2.5f, 2.5f, 0f, true, true, 9.5f, 17.5f); arcTo(2.5f, 2.5f, 0f, true, true, 14.5f, 17.5f); close()
    }
}.build()

/** The Graph page: everyone linked, live; tap a person for a card with Open profile. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GraphNetworkScreen(api: Api, onBack: () -> Unit, onOpenProfile: (Long) -> Unit) {
    var net by remember { mutableStateOf<GraphNetwork?>(null) }
    var picked by remember { mutableStateOf<ForceNode?>(null) }
    var failed by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { net = runCatching { api.graphNetwork() }.onFailure { failed = true }.getOrNull() }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Graph") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } })
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            val n = net
            when {
                n == null -> Text(if (failed) "Couldn't load the graph." else "Loading…", modifier = Modifier.padding(16.dp))
                n.state != "on" -> Text("Graph is off.", modifier = Modifier.padding(16.dp))
                n.nodes.isEmpty() -> Text("No connections yet: people appear here once they share groups, emails or meetings.",
                    modifier = Modifier.padding(16.dp))
                else -> {
                    val (nodes, links) = remember(n) { forceDataOf(n) }
                    ForceGraphView(api, nodes, links, Modifier.fillMaxSize(), highlightId = picked?.id) { picked = it }
                    Text(
                        (if (n.total > n.nodes.size) "The ${n.nodes.size} most connected of ${n.total} people" else "${n.nodes.size} people") +
                            " · drag people around, pinch to zoom",
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.align(Alignment.TopCenter).padding(8.dp)
                            .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.85f), RoundedCornerShape(8.dp)).padding(horizontal = 8.dp, vertical = 4.dp))
                    picked?.let { p ->
                        val linked = remember(p, n) { n.links.count { it.a == p.id || it.b == p.id } }
                        Row(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(12.dp)
                            .background(MaterialTheme.colorScheme.surface, RoundedCornerShape(16.dp)).padding(12.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Avatar(p.name, "", p.avatar, api, size = 40)
                            Spacer(Modifier.width(10.dp))
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(p.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(if (linked == 1) "1 connection here" else "$linked connections here",
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            TextButton(onClick = { onOpenProfile(p.id) }) { Text("Open profile") }
                            IconButton(onClick = { picked = null }) { Icon(Glyphs.Close, contentDescription = "Close", modifier = Modifier.size(20.dp)) }
                        }
                    }
                }
            }
        }
    }
}
