package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** One entry of the channel rail (views.md "Channel rail"): a chat network, or one Gmail account. */
data class RailChannel(val key: String, val label: String, val network: String, val accountId: String? = null, val kind: String? = null,
    val labelId: Long? = null, val color: String? = null, val tag: String? = null,
    /** A GitHub repository's filter key, repo:<account>/<owner>/<name> (github.md "Repositories"). */
    val repo: String? = null,
    /** A Discord guild's filter key, space:<account>/<guild> (views.md "Channel rail"). */
    val space: String? = null,
    /** A filter of the rail's top section, such as Drafts or Archived (views.md "Channel rail"). */
    val filter: RailFilter? = null) {
    /** The Drafts entry: the threads with a draft (views.md "Drafts"). */
    val drafts: Boolean get() = filter == RailFilter.Drafts

    /** The Requests entry: pending requests in place of the threads (requests.md "Requests view"). */
    val requests: Boolean get() = filter == RailFilter.Requests

    /** The hub filter this channel applies on top of the user's other filters. */
    fun apply(f: HubFilter): HubFilter =
        if (filter != null) filter.apply(f)
        else if (repo != null) f.copy(repos = listOf(repo), networks = emptyList(), accountIds = emptyList())
        else if (space != null) f.copy(spaces = listOf(space), networks = emptyList(), accountIds = emptyList())
        else if (labelId != null) f.copy(labelIds = listOf(labelId))
        else if (kind != null) f.copy(kinds = listOf(kind), networks = emptyList(), accountIds = emptyList())
        else if (accountId != null) f.copy(accountIds = listOf(accountId), networks = emptyList())
        else f.copy(networks = listOf(network), accountIds = emptyList())

    fun matches(t: Thread): Boolean = when {
        filter != null -> filter.matches(t)
        repo != null -> repoMatches(repo, t)
        space != null -> t.spaces.any { spaceKey(it.accountId, it.id) == space }
        labelId != null -> labelId in t.labels
        kind != null -> t.kind == kind
        accountId != null -> accountId in t.accountIds
        else -> network in t.networks
    }
}

/**
 * A filter of the rail's top section (views.md "Channel rail"). Selecting one narrows the hub list in
 * place, like a network: the rail stays open, the top bar shows [label], and the list shows [emptyText]
 * when nothing matches. [key] is what the selected channel is remembered by (data-model.md
 * "Preferences"), so it never changes. Search under a filter is the full search, scoped to it
 * (views.md "Search and filters"). A new filter (such as Requests) adds an entry here and its [RailView].
 */
enum class RailFilter(val key: String, val label: String, val emptyText: String) {
    Drafts("drafts", "Drafts", "No drafts"),
    Snoozed("snoozed", "Snoozed", "Nothing snoozed"),
    Archived("archived", "Archived", "Nothing archived"),
    Muted("muted", "Muted", "No muted chats"),
    /** Pending requests, shown in place of the threads (requests.md "Requests view"). */
    Requests("requests", "Requests", "No requests");

    /** The hub filter it applies on top of the user's other filters. */
    fun apply(f: HubFilter): HubFilter = when (this) {
        Drafts -> f.copy(hasDraft = true)
        Snoozed -> f.copy(snoozedOnly = true)
        Archived -> f.copy(archivedOnly = true)
        Muted -> f.copy(mutedOnly = true)
        Requests -> f // its rows are the requests, not threads
    }

    /** Whether a thread the core listed belongs to it. */
    fun matches(t: Thread): Boolean = when (this) {
        Drafts -> t.draft.isNotBlank()
        Snoozed -> snoozePending(t)
        Archived -> t.archived
        Muted -> t.muted
        Requests -> false
    }

    /** Its rail channel. */
    val channel: RailChannel get() = RailChannel(key, label, network = "", filter = this)
}

/** The rail's Drafts entry (views.md "Drafts"). */
val DraftsChannel = RailFilter.Drafts.channel

/** The rail's Requests entry: a filter whose rows are the pending requests (requests.md). */
val RequestsChannel = RailFilter.Requests.channel

/** The rail's Muted entry: a filter, like Drafts (views.md "Channel rail"). */
val MutedChannel = RailFilter.Muted.channel

/** The rail's Archived entry (views.md "Archive"). */
val ArchivedChannel = RailFilter.Archived.channel

/** The rail's Snoozed entry (views.md "Reminders and snooze"). */
val SnoozedChannel = RailFilter.Snoozed.channel

/** The rail's filters as channels, for restoring the remembered one. */
val railFilterChannels: List<RailChannel> get() = RailFilter.entries.map { it.channel }

/** The phone's call history as a network (phone.md "In the hub"). */
const val PhoneNetwork = "androidcalllog"

/** The rail's Phone entry: the threads with phone calls (phone.md "In the hub"). */
val PhoneChannel = RailChannel("net:$PhoneNetwork", "Phone", PhoneNetwork)

/** Whether a thread has phone calls: what the Phone filter keeps (phone.md "In the hub"). */
fun hasPhoneCalls(t: Thread): Boolean = PhoneNetwork in t.networks

/**
 * The entries of the rail's top section, in their order (views.md "Channel rail"). Those with a
 * [filter] narrow the hub in place; Map, Send later and Requests open their screens.
 */
enum class RailView(val label: String, val filter: RailFilter? = null) {
    Inbox("Inbox"), Drafts("Drafts", RailFilter.Drafts), Map("Map"), Network("Graph"), SendLater("Send later"),
    Snoozed("Snoozed", RailFilter.Snoozed), Archived("Archived", RailFilter.Archived), Muted("Muted", RailFilter.Muted),
    /** Requests (requests.md): shown while there is something in it. */
    Requests("Requests", RailFilter.Requests),
}

/** What decides which of the rail's top entries show. */
data class RailViewState(
    val drafts: Int = 0,
    val graphOn: Boolean = false,
    /** Messages scheduled to send later and still pending. */
    val scheduled: Int = 0,
    /** Snoozes still pending. */
    val snoozed: Int = 0,
    /** Whether Requests has anything to show (requests.md "In the hub and the rail"). */
    val requests: Boolean = false,
    /** Pending requests, the Requests entry's badge. */
    val requestCount: Int = 0,
    /** Active tracking chats: the Tracking entry's badge in place of unread (tracking.md "What the user sees"). */
    val trackingActive: Int = 0,
)

/** The rail's top entries that show now, in order (views.md "Channel rail"). */
fun railViews(s: RailViewState): List<RailView> = RailView.entries.filter {
    when (it) {
        RailView.Inbox, RailView.Archived, RailView.Muted -> true
        RailView.Drafts -> s.drafts > 0
        RailView.Map, RailView.Network -> s.graphOn
        RailView.SendLater -> s.scheduled > 0
        RailView.Snoozed -> s.snoozed > 0
        RailView.Requests -> s.requests
    }
}

/** The filter a top entry applies, for the entries that are filters; null for Inbox and destinations. */
fun RailView.channel(): RailChannel? = filter?.channel

/** A snooze that has not come due yet (views.md "Reminders and snooze"). */
fun snoozePending(t: Thread): Boolean = t.reminder?.let { it.dueTs > 0 && it.firedTs == 0L } == true

/**
 * What the hub says when its list is empty (views.md "Hub list"): each filter its own words, "No
 * results" for a search, and the first-sync wait only while the whole hub is empty and an account is
 * still on its first sync. Null when there are no accounts, where the hub offers to add one instead.
 */
fun hubEmptyText(channel: RailChannel?, filter: HubFilter, query: String, hubEmpty: Boolean, accounts: List<Account>): String? = when {
    query.isNotBlank() -> "No results"
    channel?.filter != null -> channel.filter.emptyText
    channel != null -> "No chats on ${channel.label}"
    filter != HubFilter() -> "Nothing matches these filters."
    accounts.isEmpty() -> null
    hubEmpty && accounts.any(::firstSyncing) -> "Waiting for chats to sync…"
    else -> "No chats yet"
}

/** What system Back does on the hub (views.md "Channel rail"). It never opens or closes the rail. */
enum class HubBack { ExitSearch, ToInbox, Exit }

/**
 * The hub's Back order (views.md "Search and filters"): one Back dismisses search entirely, focused
 * or not (the query, the type, the keyboard and the area); then a rail selection other than Inbox
 * goes back to Inbox, and on Inbox Back leaves the app.
 */
fun hubBack(searching: Boolean, searchClosable: Boolean, channel: RailChannel?): HubBack = when {
    searching || searchClosable -> HubBack.ExitSearch
    channel != null -> HubBack.ToInbox
    else -> HubBack.Exit
}

/** An account still connecting or syncing its history, so its chats may not have arrived yet. */
fun firstSyncing(a: Account): Boolean =
    a.kind in setOf("chat", "email") && a.state in setOf("", "STARTING", "CONNECTING", "BACKFILLING")

/** The chat networks' order in the rail: the known ones, then any other alphabetically (views.md "Channel rail"). */
private val railOrder = listOf("whatsapp", "messenger", "instagram", "telegram", "signal")

/**
 * The rail's device group, in order (views.md "Channel rail"): what lives on the phone (SMS/RCS,
 * calls, Quick Share, Tracking), then the on-device local exchanges that need no account on a server.
 */
private val deviceOrder = listOf("gmessages", PhoneNetwork, ArrivalsNetwork, TrackingNetwork, "bitchat", "localsend", "kdeconnect", "bonjour")

/** The groups of the rail's channels, in their order; a thin divider sits between two groups. */
enum class RailGroup { Device, Email, GitHub, Chat }

/** The group a channel belongs to, by its network. */
fun railGroupOf(c: RailChannel): RailGroup = when (c.network) {
    in deviceOrder -> RailGroup.Device
    in EmailNetworks -> RailGroup.Email
    "github" -> RailGroup.GitHub
    else -> RailGroup.Chat
}

/** One entry per network, or one per account where a network has several, told apart by a short tag (views.md). */
private fun networkEntries(n: String, accts: List<Account>): List<RailChannel> =
    if (accts.size < 2) listOf(RailChannel("net:$n", networkLabel(n), n))
    else accts.sortedBy { it.id }.map {
        RailChannel("acct:${it.id}", "${networkLabel(n)} · ${shortAccountName(it)}", n, it.id, tag = railTag(it))
    }

/**
 * The rail's channels, in groups (views.md "Channel rail"): the device's own sources (Google Messages,
 * Phone, Quick Share, Tracking, Bitchat, LocalSend, KDE Connect, Bonjour), then one entry per Gmail or Outlook
 * account, then GitHub, then the chat networks.
 */
fun railChannels(accounts: List<Account>): List<RailChannel> {
    val byNetwork = accounts.groupBy { it.network }
    val device = deviceOrder.flatMap { n ->
        val accts = byNetwork[n].orEmpty()
        when {
            accts.isEmpty() -> emptyList()
            n == PhoneNetwork -> listOf(PhoneChannel)
            // Quick Share arrivals, like Phone, once their account exists (nearby-share.md).
            n == ArrivalsNetwork -> listOf(ArrivalsChannel)
            // Tracking, once its account exists (tracking.md "What the user sees").
            n == TrackingNetwork -> listOf(TrackingChannel)
            else -> networkEntries(n, accts)
        }
    }
    // One entry per Gmail or Outlook account, Gmail first.
    val email = accounts.filter { it.network in EmailNetworks }
        .sortedWith(compareBy({ it.network != "gmail" }, { it.remoteName.ifBlank { it.id } }))
    val mail = email.map {
        RailChannel("acct:${it.id}", it.remoteName.ifBlank { networkLabel(it.network) }, it.network, it.id,
            tag = if (email.size > 1) railTag(it) else null)
    }
    val chats = accounts.filter { it.kind == "chat" && it.network !in deviceOrder }.groupBy { it.network }.entries
        // Known networks in their order, then any other chat network (Reddit, Discord, …) alphabetically.
        .sortedWith(compareBy({ (n, _) -> railOrder.indexOf(n).let { if (it < 0) railOrder.size else it } }, { (n, _) -> n }))
        .flatMap { (n, accts) -> networkEntries(n, accts) }
    return device + mail + githubRailChannels(accounts) + chats
}

/** The longest tag under a rail tile. */
private const val RailTagLength = 8

/**
 * The short tag that tells apart several accounts on one network (views.md "Channel rail"): an
 * email's local part, a phone number's last four digits, or the start of the account's name.
 */
fun railTag(a: Account): String {
    val name = a.remoteName.ifBlank { a.id.substringAfter(':') }.trim()
    val digits = name.filter { it.isDigit() }
    return when {
        '@' in name -> name.substringBefore('@').take(RailTagLength)
        digits.length >= 7 && name.all { it.isDigit() || it in "+-() " } -> "…" + digits.takeLast(4)
        else -> name.take(RailTagLength).trimEnd()
    }
}

/** The one gap of the rail (views.md "Channel rail"): its side margins, its top and bottom, and between tiles. */
val RailGap = 8.dp

/** A rail tile's size. */
private val RailTile = 40.dp

/** The channel rail's width: a tile with [RailGap] on each side (views.md "Channel rail"). */
val RailWidth = RailTile + RailGap * 2

/** The compact rail's column: tightly packed tiles on the surface container colour. */
@Composable
fun RailColumn(content: @Composable ColumnScope.() -> Unit) {
    Column(
        Modifier.fillMaxHeight().width(RailWidth).background(MaterialTheme.colorScheme.surfaceContainer)
            .statusBarsPadding().navigationBarsPadding().verticalScroll(rememberScrollState()).padding(vertical = RailGap),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(RailGap),
        content = content,
    )
}

@Composable
private fun RailDivider() {
    // No padding of its own: the column's gap sits on each side, like between two tiles.
    Box(Modifier.width(32.dp).height(1.dp).background(MaterialTheme.colorScheme.outlineVariant))
}

/**
 * The channel rail: a compact left column of the hub with its top section (Inbox, Drafts, Map, Send
 * later, Snoozed, Archived, Muted), then one icon per channel, each with an unread badge, then the
 * labels and a plain "+" that adds an account; the profile switcher stays fixed at the very bottom
 * (views.md "Channel rail"). [HubRailLayout] slides it in and out.
 */
@Composable
fun ChannelRail(
    channels: List<RailChannel>,
    selected: RailChannel?,
    unread: (RailChannel?) -> Int,
    onPick: (RailChannel?) -> Unit,
    onAddAccount: () -> Unit,
    labels: List<RailChannel> = emptyList(),
    /** The rail's very bottom, below "+" (the profile switcher). */
    bottomContent: @Composable ColumnScope.() -> Unit = {},
    /** What decides the top section's entries and their badges. */
    views: RailViewState = RailViewState(),
    /** Opens a top entry that is a destination (Map, Send later, Requests); the others are filters. */
    onOpenView: (RailView) -> Unit = {},
) {
    Column(
        Modifier.fillMaxHeight().width(RailWidth).background(MaterialTheme.colorScheme.surfaceContainer)
            .statusBarsPadding().navigationBarsPadding().padding(vertical = RailGap),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(RailGap),
    ) {
        // The channels and "+" scroll; the profile switcher stays in place.
        Column(
            Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(RailGap),
        ) {
            for (v in railViews(views)) {
                val c = v.channel()
                val isSelected = if (v == RailView.Inbox) selected == null else c != null && selected?.key == c.key
                val badge = when (v) {
                    RailView.Inbox -> unread(null)
                    RailView.Drafts -> views.drafts
                    RailView.SendLater -> views.scheduled
                    RailView.Snoozed -> views.snoozed
                    RailView.Requests -> views.requestCount
                    else -> 0 // Archived and Muted never badge the rail
                }
                RailEntry(v.label, null, isSelected, badge, icon = railViewIcon(v)) {
                    when {
                        v == RailView.Inbox -> onPick(null)
                        c != null -> onPick(c)
                        else -> onOpenView(v)
                    }
                }
            }
            // A thin divider before the channels and between their groups (device, email, GitHub, chats).
            var group: RailGroup? = null
            for (c in channels) {
                val g = railGroupOf(c)
                if (g != group) RailDivider()
                group = g
                RailEntry(c.label, c.network, selected?.key == c.key, railChannelBadge(c, views, unread), tag = c.tag,
                    icon = c.repo?.let { if (it.endsWith("/*")) Glyphs.Org else Glyphs.Repo }) { onPick(c) }
            }
            if (labels.isNotEmpty()) {
                // The user's labels (views.md "Labels"): a dot alone does not say which, so the name's start is the tag.
                RailDivider()
                for (c in labels) RailEntry(c.label, null, selected?.key == c.key, unread(c), color = c.color,
                    tag = c.label.take(RailTagLength).trimEnd()) { onPick(c) }
            }
            // A plain icon on the rail's background, without a tile, right after the last entry.
            Box(Modifier.fillMaxWidth().height(RailTile).clickable(onClick = onAddAccount), contentAlignment = Alignment.Center) {
                Icon(Glyphs.Add, contentDescription = "Add account", tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(24.dp))
            }
        }
        RailDivider()
        bottomContent()
    }
}

/** A channel's badge: unread chats, except Tracking, which counts its active chats (tracking.md). */
fun railChannelBadge(c: RailChannel, views: RailViewState, unread: (RailChannel?) -> Int): Int =
    if (c.network == TrackingNetwork) views.trackingActive else unread(c)

/** The glyph of a top entry of the rail. */
fun railViewIcon(v: RailView): ImageVector = when (v) {
    RailView.Inbox -> Glyphs.Inbox
    RailView.Drafts -> Glyphs.Compose
    RailView.Map -> MapGlyph
    RailView.Network -> NetworkGlyph
    RailView.SendLater -> Glyphs.Clock
    RailView.Snoozed -> Glyphs.Snooze
    RailView.Archived -> Glyphs.Archive
    RailView.Muted -> Glyphs.BellOff
    RailView.Requests -> Glyphs.PersonAdd
}

/**
 * One rail tile: the glyph in a small rounded square, an unread badge, and an optional short [tag]
 * under it. [label] is only the tile's description for accessibility.
 */
@Composable
fun RailEntry(label: String, network: String?, selected: Boolean, unread: Int, color: String? = null,
    icon: ImageVector? = null, tag: String? = null, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clickable(onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = label },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box {
            if (icon == null && color == null && network != null && NetworkLogos.colour) {
                // The colour icons: the tile itself takes the brand colour, a ring marks the selected one.
                NetworkTile(network, RailTile, RoundedCornerShape(12.dp), markFraction = 0.55f, selected = selected, contentDescription = null)
            } else Box(
                Modifier.size(RailTile).clip(RoundedCornerShape(12.dp))
                    .background(if (selected) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                if (icon != null) Icon(icon, contentDescription = null, modifier = Modifier.size(22.dp))
                else if (color != null) LabelDot(color, 16)
                else if (network == null) Icon(Glyphs.Inbox, contentDescription = null, modifier = Modifier.size(22.dp))
                else NetworkIcon(network, 22)
            }
            if (unread > 0) RailCount(unread, Modifier.align(Alignment.TopEnd).offset(x = 4.dp, y = (-4).dp))
        }
        if (tag != null) {
            Text(tag, fontSize = 9.sp, lineHeight = 10.sp, maxLines = 1, overflow = TextOverflow.Clip,
                color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(horizontal = 2.dp, vertical = 1.dp))
        }
    }
}

/**
 * A rail tile's count (views.md "Channel rail"): small and quiet, the secondary text on a neutral pill
 * with a thin ring in the rail's colour that sets it off the tile, never the accent fill. Over 99 it
 * reads "99+".
 */
@Composable
fun RailCount(count: Int, modifier: Modifier = Modifier) {
    Box(
        modifier.clip(CircleShape).background(MaterialTheme.colorScheme.surfaceContainer).padding(1.dp)
            .clip(CircleShape).background(MaterialTheme.colorScheme.surfaceContainerHighest)
            .defaultMinSize(minWidth = 14.dp).padding(horizontal = 3.dp, vertical = 1.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(railCountText(count), color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 10.sp, lineHeight = 12.sp,
            fontWeight = FontWeight.Medium)
    }
}

/** A rail count as shown: the number, or "99+" above 99. */
fun railCountText(count: Int): String = if (count > 99) "99+" else "$count"

/** The top bar's title while a channel is selected: its glyph and name. */
@Composable
fun RailTitle(channel: RailChannel) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        val view = channel.filter?.let { f -> RailView.entries.firstOrNull { it.filter == f } }
        if (view != null) Icon(railViewIcon(view), contentDescription = null, modifier = Modifier.size(22.dp))
        else if (channel.color != null) LabelDot(channel.color, 14)
        else NetworkIcon(channel.network, 22)
        Text("  " + channel.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
