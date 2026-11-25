package io.most.shared

import androidx.compose.ui.graphics.vector.ImageVector
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

// The channel rail's groups, order and edit mode (views.md "Channel rail"). Pure logic; ChannelRail.kt
// draws it.

/** The rail's groups of channels, in their default order. */
enum class RailGroup(val key: String, val label: String) {
    Phone("phone", "Phone"),
    Chats("chats", "Chats"),
    Social("social", "Social"),
    Email("email", "Email"),
    GitHub("github", "GitHub"),
    Nearby("nearby", "Nearby"),
    Deliveries("deliveries", "Deliveries"),
    Travel("travel", "Travel"),
    Shopping("shopping", "Shopping");

    /** The group's own entry's key, as the selection and the layout remember it. */
    val entryKey: String get() = "group:$key"
}

/** Chat networks known in this order; any other follows alphabetically. Google Messages is a chat. */
private val chatOrder = listOf("whatsapp", "messenger", "telegram", "signal", "gmessages")

/** The social networks, Instagram first, then alphabetically. */
private val socialOrder = listOf("instagram", "linkedin", "reddit", "x")

/** The local exchanges that need no server, in their order. */
private val nearbyOrder = listOf(ArrivalsNetwork, "bitchat", "localsend", "kdeconnect", "bonjour")

/** Tracking's travel types, in their order, with their names. */
val TravelTypes = listOf("flights" to "Flights", "stays" to "Stays", "cars" to "Car rentals", "rides" to "Rides",
    "bookings" to "Bookings", "trips" to "Trips")

/** Tracking's delivery type. */
const val DeliveriesType = "deliveries"

/** The Deliveries entry: Tracking's parcels. */
val DeliveriesChannel = RailChannel("trk:$DeliveriesType", "Deliveries", TrackingNetwork, trackingTypes = listOf(DeliveriesType))

/** A Travel member: one tracking type, such as Flights. */
fun travelChannel(type: String, label: String): RailChannel =
    RailChannel("trk:$type", label, TrackingNetwork, tag = label.take(8).trimEnd(), trackingTypes = listOf(type))

/** Tracking's shopping types, in their order, with their names (shopping.md "Sidebar and search"). */
val ShoppingTypes = listOf("orders" to "Orders", "returns" to "Returns", "pricewatch" to "Price watch")

/** The marketplace type: Facebook Marketplace chats and Kijiji's and Craigslist's replies. */
const val MarketplaceType = "marketplace"

/** A Shopping member: one tracking type, such as Orders. */
fun shoppingChannel(type: String, label: String): RailChannel =
    RailChannel("trk:$type", label, TrackingNetwork, tag = label.take(8).trimEnd(), trackingTypes = listOf(type))

/** The Shopping group's Marketplace entry (views.md "Marketplace threads", shopping.md). */
val MarketplaceChannel = RailChannel("kind:marketplace", "Marketplace", "marketplace", kind = "marketplace",
    trackingTypes = listOf(MarketplaceType))

private val shoppingTypeKeys = ShoppingTypes.map { it.first } + MarketplaceType

/** The group a channel belongs to. */
fun railGroupOf(c: RailChannel): RailGroup = when {
    c.group != null -> c.group
    DeliveriesType in c.trackingTypes -> RailGroup.Deliveries
    c.trackingTypes.any { it in shoppingTypeKeys } || c.kind == "marketplace" -> RailGroup.Shopping
    c.network == TrackingNetwork -> RailGroup.Travel
    c.network == PhoneNetwork -> RailGroup.Phone
    c.network in EmailNetworks -> RailGroup.Email
    c.network == "github" -> RailGroup.GitHub
    c.network in nearbyOrder -> RailGroup.Nearby
    c.network in socialOrder -> RailGroup.Social
    else -> RailGroup.Chats
}

/** One entry per network, or one per account where a network has several, told apart by a short tag. */
private fun networkEntries(n: String, accts: List<Account>): List<RailChannel> =
    if (accts.size < 2) listOf(RailChannel("net:$n", networkLabel(n), n))
    else accts.sortedBy { it.id }.map {
        RailChannel("acct:${it.id}", "${networkLabel(n)} · ${shortAccountName(it)}", n, it.id, tag = railTag(it))
    }

private fun ordered(networks: Collection<String>, known: List<String>): List<String> =
    networks.sortedWith(compareBy({ known.indexOf(it).let { i -> if (i < 0) known.size else i } }, { it }))

/**
 * The rail's channels, every group's members in the groups' default order (views.md "Channel rail").
 * Most come from the accounts; Deliveries, Travel and Shopping from the [threads] there are.
 */
fun railChannels(accounts: List<Account>, threads: List<Thread> = emptyList()): List<RailChannel> {
    val byNetwork = accounts.groupBy { it.network }
    val phone = if (PhoneNetwork in byNetwork) listOf(PhoneChannel) else emptyList()
    val chatNets = accounts.filter { it.kind == "chat" && it.network !in socialOrder && it.network !in nearbyOrder }.map { it.network }.toSet()
    val chats = ordered(chatNets, chatOrder).flatMap { networkEntries(it, byNetwork[it].orEmpty()) }
    val social = ordered(byNetwork.keys.filter { it in socialOrder }, socialOrder).flatMap { networkEntries(it, byNetwork[it].orEmpty()) }
    // One entry per Gmail or Outlook account, Gmail first.
    val email = accounts.filter { it.network in EmailNetworks }
        .sortedWith(compareBy({ it.network != "gmail" }, { it.remoteName.ifBlank { it.id } }))
    val mail = email.map {
        RailChannel("acct:${it.id}", it.remoteName.ifBlank { networkLabel(it.network) }, it.network, it.id,
            tag = if (email.size > 1) railTag(it) else null)
    }
    val nearby = nearbyOrder.filter { it in byNetwork }.flatMap { n ->
        // Quick Share arrivals, like Phone, once their account exists (nearby-share.md).
        if (n == ArrivalsNetwork) listOf(ArrivalsChannel) else networkEntries(n, byNetwork[n].orEmpty())
    }
    val types = threads.map { it.trackingType }.toSet()
    val deliveries = if (DeliveriesType in types) listOf(DeliveriesChannel) else emptyList()
    val travel = TravelTypes.filter { it.first in types }.map { (t, label) -> travelChannel(t, label) }
    val shopping = ShoppingTypes.filter { it.first in types }.map { (t, label) -> shoppingChannel(t, label) } +
        if (MarketplaceType in types || threads.any { it.kind == "marketplace" }) listOf(MarketplaceChannel) else emptyList()
    return phone + chats + social + mail + githubRailChannels(accounts) + nearby + deliveries + travel + shopping
}

/**
 * A group's own entry: it filters to everything in the group. Its networks are its [members']
 * networks; Deliveries and Travel filter by every type of theirs, so past trips of any type count.
 */
fun railGroupEntry(g: RailGroup, members: List<RailChannel>): RailChannel = when (g) {
    RailGroup.Deliveries -> RailChannel(g.entryKey, g.label, TrackingNetwork, group = g, trackingTypes = listOf(DeliveriesType))
    RailGroup.Travel -> RailChannel(g.entryKey, g.label, TrackingNetwork, group = g, trackingTypes = TravelTypes.map { it.first })
    RailGroup.Shopping -> RailChannel(g.entryKey, g.label, "marketplace", group = g, trackingTypes = shoppingTypeKeys)
    else -> RailChannel(g.entryKey, g.label, "", group = g,
        networks = members.filter { it.repo == null && it.space == null }.map { it.network }.distinct())
}

/** Every group's entry for [channels], so a remembered group can be restored before the rail is drawn. */
fun railGroupEntries(channels: List<RailChannel>): List<RailChannel> =
    channels.groupBy(::railGroupOf).map { (g, members) -> railGroupEntry(g, members) }

/**
 * Every rail channel a remembered selection can name, from the accounts alone (the chats are not
 * loaded yet): the members, every group's entry, and the tracking and Marketplace entries.
 */
fun railRestorable(accounts: List<Account>): List<RailChannel> {
    val members = railChannels(accounts) + DeliveriesChannel + TravelTypes.map { (t, l) -> travelChannel(t, l) } +
        ShoppingTypes.map { (t, l) -> shoppingChannel(t, l) } + MarketplaceChannel
    return members + railGroupEntries(members)
}

/** A group on the rail: its own entry and its members (GitHub organizations and Discord guilds follow their parent). */
data class RailGroupEntry(val group: RailGroup, val entry: RailChannel, val members: List<RailChannel>) {
    /** The members that count: organizations, repositories and guilds belong to their account. */
    val primary: List<RailChannel> get() = members.filter { it.repo == null && it.space == null }

    /** A group with one member shows that member, with no group around it. */
    val single: Boolean get() = primary.size == 1
}

/**
 * The user's order and hidden entries (data-model.md "Preferences", `hub.rail_layout`): [order] has
 * the top entries', groups' and labels' keys, [members] each group's members' keys, [hidden] the
 * hidden keys. Keys not in them take their default place.
 */
@Serializable
data class RailLayout(
    val order: List<String> = emptyList(),
    val members: Map<String, List<String>> = emptyMap(),
    val hidden: List<String> = emptyList(),
) {
    fun isHidden(key: String): Boolean = key in hidden

    /** Hides an entry; Inbox can't be hidden. */
    fun hide(key: String): RailLayout = if (key == InboxKey || key in hidden) this else copy(hidden = hidden + key)

    fun show(key: String): RailLayout = copy(hidden = hidden - key)

    /** [shown] after moving its entry at [from] to [to], as the top-level order. */
    fun moved(shown: List<String>, from: Int, to: Int): RailLayout = copy(order = mergeOrder(order, move(shown, from, to)))

    /** A group's [shown] members after moving the one at [from] to [to]. */
    fun movedMember(group: String, shown: List<String>, from: Int, to: Int): RailLayout =
        copy(members = members + (group to mergeOrder(members[group].orEmpty(), move(shown, from, to))))

    fun encode(): String = RailLayoutJson.encodeToString(serializer(), this)

    companion object {
        /** Inbox's key; it can't be hidden. */
        const val InboxKey = "view:inbox"

        fun decode(s: String?): RailLayout =
            if (s.isNullOrBlank()) RailLayout() else runCatching { RailLayoutJson.decodeFromString(serializer(), s) }.getOrDefault(RailLayout())
    }
}

private val RailLayoutJson = Json { ignoreUnknownKeys = true }

private fun move(keys: List<String>, from: Int, to: Int): List<String> {
    if (from !in keys.indices || to !in keys.indices) return keys
    return keys.toMutableList().apply { add(to, removeAt(from)) }
}

/** The new order of what is shown, then the saved keys not shown now (another profile's), in their order. */
private fun mergeOrder(saved: List<String>, shown: List<String>): List<String> = shown + saved.filter { it !in shown }

/**
 * [defaults] in the user's [saved] order. A key the user never placed (a network or label added
 * later) goes right after the key before it in the default order, or first when none is placed.
 */
fun applyOrder(defaults: List<String>, saved: List<String>): List<String> {
    val present = defaults.toSet()
    val out = saved.filter { it in present }.distinct().toMutableList()
    for ((i, k) in defaults.withIndex()) {
        if (k in out) continue
        val prev = defaults.subList(0, i).lastOrNull { it in out }
        out.add(if (prev == null) 0 else out.indexOf(prev) + 1, k)
    }
    return out
}

/** A top entry's layout key. */
val RailView.layoutKey: String get() = "view:${name.lowercase()}"

/** An entry shown in the Hidden section during edit mode. */
data class RailHidden(val key: String, val label: String, val view: RailView? = null, val channel: RailChannel? = null)

/** What the rail shows: its top entries, its groups and its labels, in order, and what is hidden. */
data class RailSections(
    val views: List<RailView>,
    val groups: List<RailGroupEntry>,
    val labels: List<RailChannel>,
    val hidden: List<RailHidden>,
)

/**
 * The rail's sections from what shows now (views.md "Channel rail"): [views] the top entries,
 * [channels] the groups' members (with any organizations and guilds after their account), [labels]
 * the labels, ordered and filtered by [layout]. A group left with no visible member is dropped.
 */
fun railSections(views: List<RailView>, channels: List<RailChannel>, labels: List<RailChannel>, layout: RailLayout): RailSections {
    val hidden = mutableListOf<RailHidden>()
    val viewOrder = applyOrder(views.map { it.layoutKey }, layout.order)
    val shownViews = viewOrder.mapNotNull { k -> views.first { it.layoutKey == k } }.filter { v ->
        (!layout.isHidden(v.layoutKey) || v == RailView.Inbox).also { if (!it) hidden += RailHidden(v.layoutKey, v.label, view = v) }
    }
    val byGroup = channels.groupBy(::railGroupOf)
    val groupOrder = applyOrder(RailGroup.entries.filter { it in byGroup }.map { it.entryKey }, layout.order)
    val groups = groupOrder.mapNotNull { k ->
        val g = RailGroup.entries.first { it.entryKey == k }
        if (layout.isHidden(k)) { hidden += RailHidden(k, g.label, channel = railGroupEntry(g, byGroup[g].orEmpty())); return@mapNotNull null }
        val all = byGroup[g].orEmpty()
        // Organizations, repositories and guilds stay right after the account they belong to.
        val children = mutableMapOf<String, MutableList<RailChannel>>()
        var parent: String? = null
        val primary = mutableListOf<RailChannel>()
        for (c in all) {
            if (c.repo == null && c.space == null) { primary += c; parent = c.key }
            else parent?.let { children.getOrPut(it) { mutableListOf() } += c }
        }
        val memberOrder = applyOrder(primary.map { it.key }, layout.members[k].orEmpty())
        val members = memberOrder.mapNotNull { mk -> primary.firstOrNull { it.key == mk } }.filter { m ->
            !layout.isHidden(m.key).also { if (it) hidden += RailHidden(m.key, m.label, channel = m) }
        }
        if (members.isEmpty()) null
        else RailGroupEntry(g, railGroupEntry(g, members), members.flatMap { listOf(it) + children[it.key].orEmpty() })
    }
    val labelOrder = applyOrder(labels.map { it.key }, layout.order)
    val shownLabels = labelOrder.mapNotNull { k -> labels.firstOrNull { it.key == k } }.filter { l ->
        !layout.isHidden(l.key).also { if (it) hidden += RailHidden(l.key, l.label, channel = l) }
    }
    return RailSections(shownViews, groups, shownLabels, hidden)
}

/** The group shown expanded: the one with the selected entry or member, unless it is a single member. */
fun expandedRailGroup(selected: RailChannel?, groups: List<RailGroupEntry>): RailGroupEntry? = selected?.let { s ->
    groups.firstOrNull { !it.single && (it.entry.key == s.key || it.members.any { m -> m.key == s.key }) }
}

/** The group entry a selected member returns to on Back; null for a group itself or anything else. */
fun railParent(selected: RailChannel?, groups: List<RailGroupEntry>): RailChannel? = selected?.let { s ->
    groups.firstOrNull { !it.single && it.members.any { m -> m.key == s.key } }?.entry
}

/**
 * The rail's edit mode (views.md "Channel rail"). The Edit button toggles it, a long-press on a tile
 * enters it, Done and Back leave it. While editing, a group tap opens or folds it so its members can
 * be dragged, and the rail shows its Hidden section and its +.
 */
data class RailEdit(val editing: Boolean = false, val open: String? = null) {
    fun toggle(): RailEdit = if (editing) RailEdit() else RailEdit(editing = true)
    fun longPress(): RailEdit = if (editing) this else RailEdit(editing = true)

    /** Back leaves edit mode; null when Back is not for the rail. */
    fun back(): RailEdit? = if (editing) RailEdit() else null

    fun tapGroup(key: String): RailEdit = if (!editing) this else copy(open = if (open == key) null else key)

    val showsAdd: Boolean get() = editing
    val showsHidden: Boolean get() = editing
}

/** A group's glyph. */
fun railGroupIcon(g: RailGroup): ImageVector = when (g) {
    RailGroup.Phone -> Glyphs.Phone
    RailGroup.Chats -> Glyphs.Chat
    RailGroup.Social -> Glyphs.Group
    RailGroup.Email -> Glyphs.Mail
    RailGroup.GitHub -> BrandMarks.GitHub
    RailGroup.Nearby -> Glyphs.Nearby
    RailGroup.Deliveries -> Glyphs.Parcel
    RailGroup.Travel -> Glyphs.Plane
    RailGroup.Shopping -> Glyphs.Tag
}

/** A channel's own glyph where it is not a network's mark: groups, tracking types, organizations. */
fun railChannelIcon(c: RailChannel): ImageVector? = when {
    c.group != null -> railGroupIcon(c.group)
    DeliveriesType in c.trackingTypes -> Glyphs.Parcel
    MarketplaceType in c.trackingTypes -> null
    c.trackingTypes.any { it in shoppingTypeKeys } -> Glyphs.Tag
    "stays" in c.trackingTypes -> Glyphs.Place
    "trips" in c.trackingTypes -> MapGlyph
    "bookings" in c.trackingTypes -> Glyphs.Event
    c.trackingTypes.isNotEmpty() -> Glyphs.Plane
    c.repo != null -> if (c.repo.endsWith("/*")) Glyphs.Org else Glyphs.Repo
    else -> null
}
