package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The pin strip (views.md "Pinning"): the pinned chats as one row of avatars at the top of the hub.

/** One pin's fixed slot width. */
val PinSlot = 72.dp

/** The strip's padding at its left edge. */
val PinStripPadding = 8.dp

/** A pin's avatar size. */
private const val PinAvatar = 52

/**
 * The strip's width for a hub whose screen is [screenWidth] wide: always the width the hub has with
 * the rail open, so the rail sliding in or out never changes the strip (views.md "Pinning").
 */
fun pinStripWidth(screenWidth: Dp, railWidth: Dp = RailWidth): Dp = (screenWidth - railWidth).coerceAtLeast(0.dp)

/** How many pins the strip shows without scrolling, at least one. */
fun pinStripSlots(stripWidth: Dp): Int = (((stripWidth - PinStripPadding) / PinSlot).toInt()).coerceAtLeast(1)

/** Whether some pins are past the strip's edge, so it scrolls and fades there. */
fun pinStripOverflows(pins: Int, slots: Int): Boolean = pins > slots

/** The name under a pin: a person's first name, otherwise the chat's title. */
fun pinName(t: Thread): String {
    val title = t.title.trim().ifBlank { if (t.kind == "person") "Unknown" else "Unnamed chat" }
    return if (t.kind == "person") title.substringBefore(' ') else title
}

/**
 * The pin strip: [pins] as avatars in fixed slots, left-aligned in a box [stripWidth] wide that
 * scrolls sideways when they do not fit, with a fade at the edge where more are hidden. [menu] is the
 * pin's long-press menu, the same as its row's.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PinStrip(
    pins: List<Thread>,
    api: Api,
    stripWidth: Dp,
    onOpen: (Thread) -> Unit,
    selecting: Boolean,
    isSelected: (Thread) -> Boolean,
    onToggle: (Thread) -> Unit,
    menu: @Composable (thread: Thread, dismiss: () -> Unit) -> Unit,
) {
    val state = rememberLazyListState()
    val fadeEnd by remember(pins.size) {
        derivedStateOf { state.canScrollForward }
    }
    val fadeStart by remember(pins.size) {
        derivedStateOf { state.canScrollBackward }
    }
    Box(Modifier.width(stripWidth)) {
        LazyRow(Modifier.fillMaxWidth(), state = state,
            contentPadding = androidx.compose.foundation.layout.PaddingValues(start = PinStripPadding, top = 6.dp, bottom = 2.dp)) {
            items(pins, key = { it.id }) { t -> PinItem(t, api, onOpen, selecting, isSelected(t), onToggle, menu) }
        }
        val fade = MaterialTheme.colorScheme.surface
        if (fadeEnd) Box(Modifier.align(Alignment.CenterEnd).width(24.dp).fillMaxHeight()
            .background(Brush.horizontalGradient(listOf(Color.Transparent, fade))))
        if (fadeStart) Box(Modifier.align(Alignment.CenterStart).width(16.dp).fillMaxHeight()
            .background(Brush.horizontalGradient(listOf(fade, Color.Transparent))))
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
            Modifier.width(PinSlot).clip(MaterialTheme.shapes.medium)
                .background(if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else Color.Transparent)
                .combinedClickable(onClick = { if (selecting) onToggle(t) else onOpen(t) },
                    onLongClick = { if (selecting) onToggle(t) else open = true })
                .alpha(if (t.muted) 0.58f else 1f)
                .padding(vertical = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box {
                val networks = badgeNetworks(t)
                Avatar(t.title.ifBlank { pinName(t) }, networks.firstOrNull().orEmpty(), t.avatar, api, size = PinAvatar, networks = networks)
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
