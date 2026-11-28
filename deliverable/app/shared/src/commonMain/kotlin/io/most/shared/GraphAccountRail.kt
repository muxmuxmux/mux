package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalIconToggleButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Text
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

internal data class GraphAccountChoice(
    val id: String, val network: String, val name: String, val count: Int, val badge: String = "",
)

internal fun graphAccountChoices(graph: GraphNetwork): List<GraphAccountChoice> {
    val peopleByAccount = mutableMapOf<String, MutableSet<Long>>()
    for (node in graph.nodes) {
        for (id in node.accountIds) peopleByAccount.getOrPut(id) { mutableSetOf() }.add(node.person.id)
    }
    val byNetwork = graph.accounts.mapNotNull { account ->
        val count = peopleByAccount[account.id]?.size ?: return@mapNotNull null
        val network = fileImportNetwork(account.network) ?: account.network
        GraphAccountChoice(account.id, network, account.name.ifBlank { accountNetworkLabel(network) }, count)
    }.groupBy { it.network }

    return byNetwork.values.flatMap { choices ->
        if (choices.size == 1) choices else {
            choices.groupBy { it.name.firstOrNull()?.uppercase().orEmpty() }.flatMap { (initial, group) ->
                group.sortedWith(compareBy({ it.name.lowercase() }, { it.id })).mapIndexed { index, choice ->
                    val badge = if (group.size == 1) initial else "${initial}${index + 1}"
                    choice.copy(badge = badge)
                }
            }
        }
    }.sortedWith(compareByDescending<GraphAccountChoice> { it.count }
        .thenBy { it.name.lowercase() }.thenBy { it.id })
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun GraphAccountRail(
    choices: List<GraphAccountChoice>, selected: String?, modifier: Modifier, onSelect: (String) -> Unit,
) {
    LazyColumn(modifier, reverseLayout = true, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        items(choices, key = { it.id }) { account ->
            val network = accountNetworkLabel(account.network)
            val name = if (account.name == network) "$network account" else "${account.name}, $network"
            val mark = if (account.badge.length > 1) " (${account.badge})" else ""
            val people = if (account.count == 1) "1 person" else "${account.count} people"
            val label = "$name$mark, $people"
            val checked = account.id == selected
            TooltipBox(
                positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Right),
                tooltip = { PlainTooltip { Text(label) } },
                state = rememberTooltipState(),
            ) {
                FilledTonalIconToggleButton(
                    checked = checked,
                    onCheckedChange = { onSelect(account.id) },
                    modifier = Modifier.size(48.dp).semantics { contentDescription = label },
                ) {
                    Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) {
                        NetworkTile(account.network, 48.dp, selected = checked, contentDescription = null)
                        if (account.badge.isNotEmpty()) {
                            Box(Modifier.align(Alignment.BottomEnd).defaultMinSize(minWidth = 17.dp, minHeight = 17.dp)
                                .background(MaterialTheme.colorScheme.surface, CircleShape).padding(horizontal = 2.dp),
                                contentAlignment = Alignment.Center) {
                                Text(account.badge, fontSize = 9.sp, lineHeight = 11.sp, maxLines = 1,
                                    color = MaterialTheme.colorScheme.onSurface,
                                    modifier = Modifier.clearAndSetSemantics {})
                            }
                        }
                    }
                }
            }
        }
    }
}
