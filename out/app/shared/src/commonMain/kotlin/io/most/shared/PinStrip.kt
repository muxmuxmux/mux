package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlin.math.roundToInt

// The pin strip (views.md "Pinning"): the pinned chats as one row of avatars at the top of the hub.

private data class PinTileSize(val avatar: Int, val width: Dp, val activityWidth: Dp) {
    val leadingPadding get() = 12.dp - (width - avatar.dp) / 2
    fun avatarSize(storyRing: Boolean): Int = avatar - if (storyRing) StoryRingInset.value.toInt() * 2 else 0
}

private val StandardPinTile = PinTileSize(52, 72.dp, 128.dp)
private val CompactPinTile = PinTileSize(44, 64.dp, 104.dp)
private val PinUnreadOffset = 2.dp
private val PinUnreadMinWidth = 19.dp

/** Align the first standard pin's avatar with the Inbox avatars. */
val PinStripPadding = StandardPinTile.leadingPadding

/** The name under a pin: a person's first name, otherwise the chat's title. */
fun pinName(t: Thread): String {
    val title = t.title.trim().ifBlank { if (t.kind == "person") "Unknown" else "Unnamed chat" }
    return if (t.kind == "person") title.substringBefore(' ') else title
}

internal data class VisiblePin(val key: String, val offset: Int, val width: Int)

internal data class PinUnreadEdges(val start: Boolean = false, val end: Boolean = false)

private fun storyPinKey(id: Long): String = "story:$id"

internal fun pinStripPositions(pins: List<String>, stories: List<Long>, endpoints: List<String> = emptyList()): Map<String, Int> = buildMap {
    pins.forEachIndexed { index, id -> put(id, index) }
    stories.forEachIndexed { index, id -> put(storyPinKey(id), pins.size + index) }
    endpoints.forEachIndexed { index, key -> put(key, pins.size + stories.size + index) }
}

/** Unread pins outside the list, or unread pills clipped on a partially visible tile. */
internal fun pinUnreadEdges(
    tilePositions: Map<String, Int>,
    unread: Set<String>,
    visible: List<VisiblePin>,
    viewportStart: Int,
    viewportEnd: Int,
    avatarWidth: Int,
    badgeOffset: Int,
    badgeWidths: Map<String, Int>,
    minBadgeWidth: Int,
    canScrollBack: Boolean,
    canScrollForward: Boolean,
): PinUnreadEdges {
    val onScreen = visible.mapNotNull { item -> tilePositions[item.key]?.let { it to item } }
    if (unread.isEmpty() || onScreen.isEmpty() || (!canScrollBack && !canScrollForward)) return PinUnreadEdges()
    val first = onScreen.minOf { it.first }
    val last = onScreen.maxOf { it.first }
    var start = unread.any { (tilePositions[it] ?: first) < first }
    var end = unread.any { (tilePositions[it] ?: last) > last }
    for ((_, tile) in onScreen) {
        if (tile.key !in unread) continue
        val badgeWidth = badgeWidths[tile.key] ?: minBadgeWidth
        val avatarBoxWidth = maxOf(avatarWidth, badgeWidth)
        val badgeEnd = tile.offset + ((tile.width - avatarBoxWidth) / 2f).roundToInt() + avatarBoxWidth + badgeOffset
        start = start || badgeEnd - badgeWidth < viewportStart
        end = end || badgeEnd > viewportEnd
    }
    return PinUnreadEdges(canScrollBack && start, canScrollForward && end)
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
    onOpenStory: (GraphStoryPerson, String?) -> Unit = { _, _ -> },
    endpoints: List<NearbyEndpoint> = emptyList(),
    onOpenEndpoint: (NearbyEndpoint) -> Unit = {},
    steamPlaying: List<SteamPlayingContact> = emptyList(),
    onOpenSteamContact: (Long) -> Unit = {},
    online: List<OnlineContact> = emptyList(),
    onOpenPerson: (Long) -> Unit = onOpenSteamContact,
    menu: @Composable (thread: Thread, dismiss: () -> Unit) -> Unit,
    scrollRevision: Int = 0,
    matterCount: (Thread) -> Int = { 0 },
    preferences: PinPreferences = PinPreferences(),
    suppressedPins: List<Thread> = pins,
) {
    val state = rememberScopedListState(scrollRevision)
    val more by remember { derivedStateOf { state.canScrollForward } }
    val density = LocalDensity.current
    val tileSize = if (preferences.avatarSize == PinAvatarSize.Compact) CompactPinTile else StandardPinTile
    val storyByScope = remember(stories) { stories.associateBy { it.stripId } }
    val tiles = remember(suppressedPins, stories, steamPlaying, online, endpoints, preferences) {
        stripTiles(suppressedPins, stories, steamPlaying, online, endpoints, preferences)
    }
    if (pins.isEmpty() && tiles.isEmpty()) return
    val scopedPresence = LocalPersonPresence.current
    val profile = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val people = scopedPresence?.takeIf { it.profile == profile }?.people.orEmpty()
    val showDetailLine = tiles.any {
        when (it) {
            is StripTile.Story -> it.entry.preview.hasPreview
            is StripTile.Status -> it.entry.preview.hasPreview
            is StripTile.Nearby -> it.endpoint.online || it.endpoint.personId in people
            else -> true
        }
    } || pins.any { it.pinStoryScope()?.let(storyByScope::get)?.preview?.hasPreview == true }
    val positions = remember(pins, tiles) { pinStripPositions(pins.map { it.id }, emptyList(), tiles.map { it.key }) }
    val unread = remember(pins) { pins.filter { it.unreadCount > 0 }.map { it.id }.toSet() }
    val badgeWidths = remember(tileSize) { mutableStateMapOf<String, Int>() }
    val edges by remember(positions, unread, density, tileSize) {
        derivedStateOf {
            if (unread.isEmpty()) return@derivedStateOf PinUnreadEdges()
            val info = state.layoutInfo
            val visible = info.visibleItemsInfo.mapNotNull { item ->
                (item.key as? String)?.let { VisiblePin(it, item.offset, item.size) }
            }
            with(density) {
                pinUnreadEdges(positions, unread, visible, info.viewportStartOffset, info.viewportEndOffset,
                    tileSize.avatar.dp.roundToPx(), PinUnreadOffset.roundToPx(), badgeWidths, PinUnreadMinWidth.roundToPx(),
                    state.canScrollBackward, state.canScrollForward)
            }
        }
    }
    Box(Modifier.fillMaxWidth()) {
        LazyRow(Modifier.fillMaxWidth(), state = state,
            contentPadding = PaddingValues(start = tileSize.leadingPadding, top = 6.dp, bottom = 2.dp)) {
            items(pins, key = { it.id }) { t ->
                val story = t.pinStoryScope()?.let(storyByScope::get)
                PinItem(t, api, tileSize, onOpen, selecting, isSelected(t), onToggle, story, showDetailLine,
                    { badgeWidths[t.id] = it }, matterCount(t), menu)
            }
            items(tiles, key = { it.key }) { tile ->
                when (tile) {
                    is StripTile.Story -> StoryPin(api, tile.entry, tileSize, showDetailLine) { onOpenStory(tile.entry, null) }
                    is StripTile.Status -> StoryPin(api, tile.entry, tileSize, showDetailLine) { onOpenStory(tile.entry, null) }
                    is StripTile.Playing -> SteamPlayingPin(api, tile.friend, tileSize) { onOpenSteamContact(tile.friend.personId) }
                    is StripTile.Online -> OnlinePin(api, tile.contact, tileSize) { onOpenPerson(tile.contact.personId) }
                    is StripTile.Nearby -> NearbyEndpointPin(tile.endpoint, api, tileSize, showDetailLine) { onOpenEndpoint(tile.endpoint) }
                }
            }
        }
        if (more) Box(Modifier.align(Alignment.CenterEnd).width(24.dp).fillMaxHeight()
            .background(Brush.horizontalGradient(listOf(Color.Transparent, MaterialTheme.colorScheme.surface))))
        if (edges.start) PinUnreadHint(towardStart = true, Modifier.align(Alignment.CenterStart))
        if (edges.end) PinUnreadHint(towardStart = false, Modifier.align(Alignment.CenterEnd))
    }
}

@Composable
private fun SteamPlayingPin(api: Api, friend: SteamPlayingContact, tileSize: PinTileSize, onOpen: () -> Unit) {
    val name = friend.name.ifBlank { "Unknown" }
    Column(Modifier.width(tileSize.activityWidth).clip(MaterialTheme.shapes.medium)
        .clickable(onClickLabel = "Open $name’s profile", onClick = onOpen)
        .padding(vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        ContactPinAvatar(api, name, friend.avatar, listOf("steam"), tileSize,
            contactPresence(friend.personId)?.label, contactStoryRing(friend.personId))
        PinTitle(name)
        Text(friend.label, style = MaterialTheme.typography.labelSmall, maxLines = 2, textAlign = TextAlign.Center,
            overflow = TextOverflow.Ellipsis, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 4.dp))
    }
}

@Composable
private fun OnlinePin(api: Api, contact: OnlineContact, tileSize: PinTileSize, onOpen: () -> Unit) {
    val name = contact.name.ifBlank { "Unknown" }
    val networks = presenceBadgeNetworks(contact.networks)
    val presence = contactPresence(contact.personId) ?: if (contact.locationOnly) PersonPresence.Live else PersonPresence.Online
    val detail = if (presence == PersonPresence.Online && networks.isNotEmpty()) "Online on ${clusterLabel(networks)}"
        else presence.label
    Column(Modifier.width(tileSize.width).clip(MaterialTheme.shapes.medium)
        .clickable(onClickLabel = "Open $name’s profile, $detail", onClick = onOpen)
        .padding(vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        ContactPinAvatar(api, name, contact.avatar, networks, tileSize, presence.label, contactStoryRing(contact.personId))
        PinTitle(name.substringBefore(' '))
        PinDetailLabel(presence.label)
    }
}

internal fun presenceBadgeNetworks(networks: List<String>): List<String> =
    networks.filter { it.isNotBlank() && networkGlyph(it) !== Glyphs.Generic }.distinct()

@Composable
private fun ContactPinAvatar(
    api: Api, label: String, avatar: String, networks: List<String>, tileSize: PinTileSize,
    presence: String?, story: Boolean?,
) {
    Box(Modifier.contactStoryRing(story)) {
        Avatar(label, networks.firstOrNull().orEmpty(), avatar, api, size = tileSize.avatarSize(story != null),
            networks = networks, presence = presence)
    }
}

@Composable
private fun NearbyEndpointPin(endpoint: NearbyEndpoint, api: Api, tileSize: PinTileSize, showDetailLine: Boolean, onOpen: () -> Unit) {
    val network = networkLabel(endpoint.network)
    val label = endpoint.personName.ifBlank { endpoint.label.ifBlank { network } }
    val action = if (endpoint.online) "Open chat with $label" else "Open $label on $network"
    val personId = endpoint.personId.takeIf { it > 0 }
    val presence = contactPresence(personId)?.label ?: PersonPresence.Online.label.takeIf { endpoint.online }
    Column(Modifier.width(tileSize.width).clip(MaterialTheme.shapes.medium)
        .clickable(onClickLabel = action, onClick = onOpen)
        .padding(vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        ContactPinAvatar(api, label, endpoint.personAvatar, presenceBadgeNetworks(listOf(endpoint.network)),
            tileSize, presence, contactStoryRing(personId))
        PinTitle(label)
        if (showDetailLine) PinDetailLabel(presence.orEmpty())
    }
}

@Composable
private fun PinUnreadHint(towardStart: Boolean, modifier: Modifier) {
    val left = towardStart != (LocalLayoutDirection.current == LayoutDirection.Rtl)
    val description = if (left) "Unread pinned chats to the left" else "Unread pinned chats to the right"
    Row(
        modifier.semantics { contentDescription = description }
            .background(MaterialTheme.colorScheme.surface, CircleShape).padding(horizontal = 3.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (!towardStart) Box(Modifier.size(6.dp).background(MaterialTheme.colorScheme.primary, CircleShape))
        Icon(Glyphs.Back, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(13.dp).rotate(if (left) 0f else 180f))
        if (towardStart) Box(Modifier.size(6.dp).background(MaterialTheme.colorScheme.primary, CircleShape))
    }
}

@Composable
private fun StoryPin(api: Api, entry: GraphStoryPerson, tileSize: PinTileSize, showDetailLine: Boolean, onOpen: () -> Unit) {
    val person = entry.person
    val personId = person.id.takeIf { entry.groupId == 0L }
    val name = person.name.ifBlank { "Unknown" }
    val sources = entry.networks.joinToString(", ") { networkLabel(it) }
    val story = if (personId != null) contactStoryRing(personId)
        else (entry.unseenTs > 0).takeIf { entry.preview.key.isNotBlank() }
    Column(Modifier.width(tileSize.width).clip(MaterialTheme.shapes.medium)
        .clickable(onClickLabel = if (entry.preview.key.isBlank()) "Open contact profile for $name" else "View stories from $name on $sources", onClick = onOpen)
        .padding(vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        ContactPinAvatar(api, name, person.avatar, entry.networks, tileSize, contactPresence(personId)?.label, story)
        PinTitle(if (entry.groupId > 0) name else name.substringBefore(' '))
        if (showDetailLine) PinDetailLabel(entry.preview.takeIf { it.hasPreview }?.label().orEmpty())
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PinItem(
    t: Thread,
    api: Api,
    tileSize: PinTileSize,
    onOpen: (Thread) -> Unit,
    selecting: Boolean,
    selected: Boolean,
    onToggle: (Thread) -> Unit,
    story: GraphStoryPerson?,
    showDetailLine: Boolean,
    onBadgeWidth: (Int) -> Unit,
    matterCount: Int,
    menu: @Composable (thread: Thread, dismiss: () -> Unit) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        Column(
            Modifier.width(tileSize.width).clip(MaterialTheme.shapes.medium)
                .background(if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else Color.Transparent)
                .combinedClickable(onClick = { if (selecting) onToggle(t) else onOpen(t) },
                    onLongClick = { if (selecting) onToggle(t) else open = true })
                .alpha(if (t.muted) 0.58f else 1f)
                .padding(vertical = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box {
                val networks = badgeNetworks(t)
                // The ring shows the story, but the whole pin opens the chat (views.md "Pinning").
                val ring = if (t.kind == "person") contactStoryRing(t.personId)
                    else story?.takeIf { it.preview.key.isNotBlank() }?.let { it.unseenTs > 0 }
                Box(Modifier.contactStoryRing(ring)) {
                    ThreadPicture(t, t.title.ifBlank { pinName(t) }, api, size = tileSize.avatarSize(ring != null),
                        networks = networks)
                }
                LinkedMatterMark(matterCount, Modifier.align(Alignment.TopStart))
                if (t.unreadCount > 0) {
                    Box(Modifier.align(Alignment.TopEnd).offset(x = PinUnreadOffset, y = (-2).dp)
                        .onSizeChanged { onBadgeWidth(it.width) }.clip(CircleShape)
                        .background(MaterialTheme.colorScheme.surface).padding(1.5.dp).clip(CircleShape)
                        .background(if (t.muted) MaterialTheme.colorScheme.outline else MaterialTheme.colorScheme.primary)
                        .defaultMinSize(minWidth = 16.dp).padding(horizontal = 4.dp, vertical = 1.dp),
                        contentAlignment = Alignment.Center) {
                        Text(railCountText(t.unreadCount), color = MaterialTheme.colorScheme.onPrimary, fontSize = 10.sp, lineHeight = 12.sp)
                    }
                }
            }
            PinTitle(pinName(t), bold = t.unreadCount > 0)
            if (showDetailLine) PinDetailLabel(story?.preview?.takeIf { it.hasPreview }?.label().orEmpty())
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) { menu(t) { open = false } }
    }
}

@Composable
private fun PinTitle(title: String, bold: Boolean = false) {
    Text(title, style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
        textAlign = TextAlign.Center, fontWeight = if (bold) FontWeight.Bold else FontWeight.Normal,
        modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp))
}

@Composable
private fun PinDetailLabel(label: String) {
    Text(label, style = MaterialTheme.typography.labelSmall, maxLines = 1,
        overflow = TextOverflow.Ellipsis, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 4.dp))
}
