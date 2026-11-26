package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The pin strip (views.md "Pinning"): the pinned chats as one row of avatars at the top of the hub.

/** A pin's width: its avatar with room for the name under it. */
private val PinItemWidth = 72.dp

/** A pin's avatar size. */
private const val PinAvatar = 52

/**
 * The strip's padding at its start edge, so the first pin's avatar lines up with the hub rows'
 * avatars, which sit 12 dp in (views.md "Pinning").
 */
val PinStripPadding = 12.dp - (PinItemWidth - PinAvatar.dp) / 2

/** The name under a pin: a person's first name, otherwise the chat's title. */
fun pinName(t: Thread): String {
    val title = t.title.trim().ifBlank { if (t.kind == "person") "Unknown" else "Unnamed chat" }
    return if (t.kind == "person") title.substringBefore(' ') else title
}

/**
 * The pin strip: [pins] as one row of avatars that fills the width beside the rail and scrolls
 * sideways when they do not fit, with a subtle fade at the end while more are hidden there. [menu] is
 * the pin's long-press menu, the same as its row's.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PinStrip(
    pins: List<Thread>,
    api: Api,
    onOpen: (Thread) -> Unit,
    selecting: Boolean,
    isSelected: (Thread) -> Boolean,
    onToggle: (Thread) -> Unit,
    stories: List<GraphStoryPerson> = emptyList(),
    onOpenStory: (GraphStoryPerson) -> Unit = {},
    menu: @Composable (thread: Thread, dismiss: () -> Unit) -> Unit,
) {
    val state = rememberLazyListState()
    val more by remember { derivedStateOf { state.canScrollForward } }
    Box(Modifier.fillMaxWidth()) {
        LazyRow(Modifier.fillMaxWidth(), state = state,
            contentPadding = PaddingValues(start = PinStripPadding, top = 6.dp, bottom = 2.dp)) {
            items(pins, key = { it.id }) { t -> PinItem(t, api, onOpen, selecting, isSelected(t), onToggle, menu) }
            items(stories, key = { "story:" + it.person.id }) { story -> StoryPin(api, story) { onOpenStory(story) } }
        }
        if (more) Box(Modifier.align(Alignment.CenterEnd).width(24.dp).fillMaxHeight()
            .background(Brush.horizontalGradient(listOf(Color.Transparent, MaterialTheme.colorScheme.surface))))
    }
}

@Composable
private fun StoryPin(api: Api, entry: GraphStoryPerson, onOpen: () -> Unit) {
    val person = entry.person
    val name = person.name.ifBlank { "Unknown" }
    val sources = entry.networks.joinToString(", ") { networkLabel(it) }
    Column(Modifier.width(PinItemWidth).clip(MaterialTheme.shapes.medium)
        .clickable(onClickLabel = "View stories from $name on $sources", onClick = onOpen)
        .padding(vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Box {
            Box(Modifier.storyRing(true)) { Avatar(name, "", person.avatar, api, size = PinAvatar - 6) }
            Row(Modifier.align(Alignment.BottomEnd).clip(MaterialTheme.shapes.small)
                .background(MaterialTheme.colorScheme.surface).padding(2.dp), horizontalArrangement = Arrangement.spacedBy(1.dp)) {
                entry.networks.forEach { NetworkIcon(it, 11) }
            }
        }
        Text(name.substringBefore(' '), style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.Center, modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp))
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PinItem(
    t: Thread,
    api: Api,
    onOpen: (Thread) -> Unit,
    selecting: Boolean,
    selected: Boolean,
    onToggle: (Thread) -> Unit,
    menu: @Composable (thread: Thread, dismiss: () -> Unit) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        Column(
            Modifier.width(PinItemWidth).clip(MaterialTheme.shapes.medium)
                .background(if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else Color.Transparent)
                .combinedClickable(onClick = { if (selecting) onToggle(t) else onOpen(t) },
                    onLongClick = { if (selecting) onToggle(t) else open = true })
                .alpha(if (t.muted) 0.58f else 1f)
                .padding(vertical = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box {
                val networks = badgeNetworks(t)
                GroupPicture(t.title.ifBlank { pinName(t) }, t.avatar, t.avatarMembers, api, size = PinAvatar, networks = networks)
                if (t.unreadCount > 0) {
                    Box(Modifier.align(Alignment.TopEnd).offset(x = 2.dp, y = (-2).dp).clip(CircleShape)
                        .background(MaterialTheme.colorScheme.surface).padding(1.5.dp).clip(CircleShape)
                        .background(if (t.muted) MaterialTheme.colorScheme.outline else MaterialTheme.colorScheme.primary)
                        .defaultMinSize(minWidth = 16.dp).padding(horizontal = 4.dp, vertical = 1.dp),
                        contentAlignment = Alignment.Center) {
                        Text(railCountText(t.unreadCount), color = MaterialTheme.colorScheme.onPrimary, fontSize = 10.sp, lineHeight = 12.sp)
                    }
                }
            }
            Text(pinName(t), style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center, fontWeight = if (t.unreadCount > 0) FontWeight.Bold else FontWeight.Normal,
                modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) { menu(t) { open = false } }
    }
}
