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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** One entry of the channel rail (views.md "Channel rail"): a chat network, or one Gmail account. */
data class RailChannel(val key: String, val label: String, val network: String, val accountId: String? = null, val kind: String? = null,
    val labelId: Long? = null, val color: String? = null, val tag: String? = null,
    /** A GitHub repository's filter key, repo:<account>/<owner>/<name> (github.md "Repositories"). */
    val repo: String? = null,
    /** The Drafts entry: the threads with a draft (views.md "Drafts"). */
    val drafts: Boolean = false,
    /** A Discord guild's filter key, space:<account>/<guild> (views.md "Channel rail"). */
    val space: String? = null,
    /** The Muted entry: the muted threads, as the Muted filter chip (views.md "Channel rail"). */
    val muted: Boolean = false,
    /** The Requests entry: pending requests in place of the threads (requests.md "Requests view"). */
    val requests: Boolean = false) {
    /** The hub filter this channel applies on top of the user's other filters. */
    fun apply(f: HubFilter): HubFilter =
        if (requests) f
        else if (drafts) f.copy(hasDraft = true)
        else if (muted) f.copy(mutedOnly = true)
        else if (repo != null) f.copy(repos = listOf(repo), networks = emptyList(), accountIds = emptyList())
        else if (space != null) f.copy(spaces = listOf(space), networks = emptyList(), accountIds = emptyList())
        else if (labelId != null) f.copy(labelIds = listOf(labelId))
        else if (kind != null) f.copy(kinds = listOf(kind), networks = emptyList(), accountIds = emptyList())
        else if (accountId != null) f.copy(accountIds = listOf(accountId), networks = emptyList())
        else f.copy(networks = listOf(network), accountIds = emptyList())

    fun matches(t: Thread): Boolean = when {
        requests -> false // pending requests are not hub threads
        drafts -> t.draft.isNotBlank()
        muted -> t.muted
        repo != null -> repoMatches(repo, t)
        space != null -> t.spaces.any { spaceKey(it.accountId, it.id) == space }
        labelId != null -> labelId in t.labels
        kind != null -> t.kind == kind
        accountId != null -> accountId in t.accountIds
        else -> network in t.networks
    }
}

/** The rail's Drafts entry (views.md "Drafts"). */
val DraftsChannel = RailChannel("drafts", "Drafts", network = "", drafts = true)

/** The rail's Requests entry: a filter whose rows are the pending requests (requests.md). */
val RequestsChannel = RailChannel("requests", "Requests", network = "", requests = true)

/** The rail's Muted entry: a filter, like Drafts (views.md "Channel rail"). */
val MutedChannel = RailChannel("muted", "Muted", network = "", muted = true)

/** The phone's call history as a network (phone.md "In the hub"). */
const val PhoneNetwork = "androidcalllog"

/** The rail's Phone entry: the threads with phone calls (phone.md "In the hub"). */
val PhoneChannel = RailChannel("net:$PhoneNetwork", "Phone", PhoneNetwork)

/** Whether a thread has phone calls: what the Phone filter keeps (phone.md "In the hub"). */
fun hasPhoneCalls(t: Thread): Boolean = PhoneNetwork in t.networks

/**
 * The entries of the rail's top section, in their order (views.md "Channel rail"). Drafts and Muted
 * are filters; Map, Send later, Snoozed and Archived open their screens.
 */
enum class RailView(val label: String) {
    Inbox("Inbox"), Drafts("Drafts"), Map("Map"), SendLater("Send later"), Snoozed("Snoozed"),
    Archived("Archived"), Muted("Muted"),
    /** Requests (requests.md): shown while there is something in it. */
    Requests("Requests"),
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
)

/** The rail's top entries that show now, in order (views.md "Channel rail"). */
fun railViews(s: RailViewState): List<RailView> = RailView.entries.filter {
    when (it) {
        RailView.Inbox, RailView.Archived, RailView.Muted -> true
        RailView.Drafts -> s.drafts > 0
        RailView.Map -> s.graphOn
        RailView.SendLater -> s.scheduled > 0
        RailView.Snoozed -> s.snoozed > 0
        RailView.Requests -> s.requests
    }
}

/** The filter a top entry applies, for the entries that are filters; null for Inbox and destinations. */
fun RailView.channel(): RailChannel? = when (this) {
    RailView.Drafts -> DraftsChannel
    RailView.Muted -> MutedChannel
    RailView.Requests -> RequestsChannel
    else -> null
}

/** A snooze that has not come due yet (views.md "Reminders and snooze"). */
fun snoozePending(t: Thread): Boolean = t.reminder?.let { it.dueTs > 0 && it.firedTs == 0L } == true

/** The Snoozed list: the threads with a pending snooze, the soonest first. */
fun snoozedThreads(threads: List<Thread>): List<Thread> =
    threads.filter(::snoozePending).sortedBy { it.reminder?.dueTs ?: 0 }

private val railOrder =listOf("whatsapp", "messenger", "instagram", "telegram", "gmessages", "signal")

/**
 * The rail's channels: one per chat network with an account, then Phone while the call history has
 * its account, Quick Share while arrivals have theirs, then one per Gmail or Outlook account.
 */
fun railChannels(accounts: List<Account>): List<RailChannel> {
    // A network with several accounts gets one entry per account, told apart by a short tag (views.md).
    val chats = accounts.filter { it.kind == "chat" }.groupBy { it.network }.entries
        // Known networks in their order, then any other chat network (Reddit, Discord, …) alphabetically.
        .sortedWith(compareBy({ (n, _) -> railOrder.indexOf(n).let { if (it < 0) railOrder.size else it } }, { (n, _) -> n }))
        .flatMap { (n, accts) ->
            if (accts.size < 2) listOf(RailChannel("net:$n", networkLabel(n), n))
            else accts.sortedBy { it.id }.map {
                RailChannel("acct:${it.id}", "${networkLabel(n)} · ${shortAccountName(it)}", n, it.id, tag = railTag(it))
            }
        }
    val phone = if (accounts.any { it.network == PhoneNetwork }) listOf(PhoneChannel) else emptyList()
    // Quick Share arrivals, like Phone, once their account exists (nearby-share.md).
    val arrivals = if (accounts.any { it.network == ArrivalsNetwork }) listOf(ArrivalsChannel) else emptyList()
    // One entry per Gmail or Outlook account, Gmail first (views.md "Channel rail").
    val email = accounts.filter { it.network in EmailNetworks }
        .sortedWith(compareBy({ it.network != "gmail" }, { it.remoteName.ifBlank { it.id } }))
    val mail = email.map {
        RailChannel("acct:${it.id}", it.remoteName.ifBlank { networkLabel(it.network) }, it.network, it.id,
            tag = if (email.size > 1) railTag(it) else null)
    }
    return chats + phone + arrivals + mail + githubRailChannels(accounts)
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

/** The channel rail's width (views.md "Channel rail"). */
val RailWidth = 64.dp

/** The compact rail's column: tightly packed tiles on the surface container colour. */
@Composable
fun RailColumn(content: @Composable ColumnScope.() -> Unit) {
    Column(
        Modifier.fillMaxHeight().width(RailWidth).background(MaterialTheme.colorScheme.surfaceContainer)
            .statusBarsPadding().navigationBarsPadding().verticalScroll(rememberScrollState()).padding(vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp),
        content = content,
    )
}

@Composable
private fun RailDivider() {
    Box(Modifier.padding(vertical = 4.dp).width(32.dp).height(1.dp).background(MaterialTheme.colorScheme.outlineVariant))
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
    /** Opens a top entry that is a destination (Map, Send later, Snoozed, Archived, Requests). */
    onOpenView: (RailView) -> Unit = {},
) {
    Column(
        Modifier.fillMaxHeight().width(RailWidth).background(MaterialTheme.colorScheme.surfaceContainer)
            .statusBarsPadding().navigationBarsPadding().padding(vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        // The channels and "+" scroll; the profile switcher stays in place.
        Column(
            Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(2.dp),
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
                    else -> 0 // muted threads never badge the rail
                }
                RailEntry(v.label, null, isSelected, badge, icon = railViewIcon(v)) {
                    when {
                        v == RailView.Inbox -> onPick(null)
                        c != null -> onPick(c)
                        else -> onOpenView(v)
                    }
                }
            }
            if (channels.isNotEmpty()) RailDivider()
            for (c in channels) RailEntry(c.label, c.network, selected?.key == c.key, unread(c), tag = c.tag,
                icon = c.repo?.let { if (it.endsWith("/*")) Glyphs.Org else Glyphs.Repo }) { onPick(c) }
            if (labels.isNotEmpty()) {
                // The user's labels (views.md "Labels"): a dot alone does not say which, so the name's start is the tag.
                RailDivider()
                for (c in labels) RailEntry(c.label, null, selected?.key == c.key, unread(c), color = c.color,
                    tag = c.label.take(RailTagLength).trimEnd()) { onPick(c) }
            }
            // A plain icon on the rail's background, without a tile, right after the last entry.
            Box(Modifier.fillMaxWidth().clickable(onClick = onAddAccount).padding(vertical = 8.dp), contentAlignment = Alignment.Center) {
                Icon(Glyphs.Add, contentDescription = "Add account", tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(24.dp))
            }
        }
        RailDivider()
        bottomContent()
    }
}

/** The glyph of a top entry of the rail. */
fun railViewIcon(v: RailView): ImageVector = when (v) {
    RailView.Inbox -> Glyphs.Inbox
    RailView.Drafts -> Glyphs.Compose
    RailView.Map -> MapGlyph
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
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(vertical = 3.dp)
            .semantics(mergeDescendants = true) { contentDescription = label },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box {
            if (icon == null && color == null && network != null && NetworkLogos.colour) {
                // The colour icons: the tile itself takes the brand colour, a ring marks the selected one.
                NetworkTile(network, 40.dp, RoundedCornerShape(12.dp), markFraction = 0.55f, selected = selected, contentDescription = null)
            } else Box(
                Modifier.size(40.dp).clip(RoundedCornerShape(12.dp))
                    .background(if (selected) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                if (icon != null) Icon(icon, contentDescription = null, modifier = Modifier.size(22.dp))
                else if (color != null) LabelDot(color, 16)
                else if (network == null) Icon(Glyphs.Inbox, contentDescription = null, modifier = Modifier.size(22.dp))
                else NetworkIcon(network, 22)
            }
            if (unread > 0) {
                Box(Modifier.align(Alignment.TopEnd).offset(x = 4.dp, y = (-2).dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary)
                    .padding(horizontal = 4.dp)) {
                    Text(if (unread > 99) "99+" else "$unread", color = MaterialTheme.colorScheme.onPrimary, fontSize = 9.sp)
                }
            }
        }
        if (tag != null) {
            Text(tag, fontSize = 9.sp, lineHeight = 10.sp, maxLines = 1, overflow = TextOverflow.Clip,
                color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(horizontal = 2.dp, vertical = 1.dp))
        }
    }
}

/** The top bar's title while a channel is selected: its glyph and name. */
@Composable
fun RailTitle(channel: RailChannel) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (channel.drafts) Icon(Glyphs.Compose, contentDescription = null, modifier = Modifier.size(22.dp))
        else if (channel.muted) Icon(Glyphs.BellOff, contentDescription = null, modifier = Modifier.size(22.dp))
        else if (channel.requests) Icon(Glyphs.PersonAdd, contentDescription = null, modifier = Modifier.size(22.dp))
        else if (channel.color != null) LabelDot(channel.color, 14)
        else NetworkIcon(channel.network, 22)
        Text("  " + channel.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
