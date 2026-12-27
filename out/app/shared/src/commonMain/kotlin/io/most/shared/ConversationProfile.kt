package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

internal data class ConversationProfileAction(val label: String, val icon: ImageVector, val onClick: () -> Unit)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ConversationProfilePage(
    onBack: () -> Unit,
    status: String?,
    actions: List<ConversationProfileAction> = emptyList(),
    floatingActionButton: @Composable () -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    Scaffold(floatingActionButton = floatingActionButton, topBar = {
        TopAppBar(
            title = { Text("Conversation profile") },
            navigationIcon = { BackIconButton(onBack) },
            actions = { ConversationProfileOverflow(actions) },
        )
    }) { padding ->
        if (status == null) LazyColumn(Modifier.padding(padding).fillMaxSize(), content = content)
        else Text(status, modifier = Modifier.padding(padding).padding(16.dp))
    }
}

@Composable
internal fun ConversationProfileOverflow(actions: List<ConversationProfileAction>) {
    if (actions.isEmpty()) return
    var expanded by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { expanded = true }) {
            Icon(Glyphs.More, contentDescription = "Conversation profile actions", modifier = Modifier.size(22.dp))
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            for (action in actions) MenuItem(action.label, action.icon, onClick = {
                expanded = false
                action.onClick()
            })
        }
    }
}

@Composable
internal fun ConversationProfileHeading(title: String, networks: List<String>, picture: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxWidth().padding(16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        picture()
        Text(title, style = MaterialTheme.typography.headlineSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
        NetworkBadges(networks)
    }
}

/** Group editing is local. Its availability follows the loaded group, independent of provider. */
internal fun groupProfileActions(
    group: GroupDetail?,
    onEditName: () -> Unit,
    onChoosePhoto: () -> Unit,
    onMerge: () -> Unit,
    onPin: () -> Unit,
): List<ConversationProfileAction> {
    if (group == null || group.conversations.any { it.archiveReadOnly } ||
        group.conversations.none { it.id == group.id && it.kind == "group" }) return emptyList()
    return buildList {
        add(ConversationProfileAction("Edit group name", MenuGlyphs.Edit, onEditName))
        add(ConversationProfileAction("Choose photo", Glyphs.Gallery, onChoosePhoto))
        add(ConversationProfileAction("Merge…", MenuGlyphs.Merge, onMerge))
        if (group.threadId.isNotBlank()) {
            add(ConversationProfileAction(if (group.pinned) "Unpin" else "Pin", Glyphs.Pin, onPin))
        }
    }
}
