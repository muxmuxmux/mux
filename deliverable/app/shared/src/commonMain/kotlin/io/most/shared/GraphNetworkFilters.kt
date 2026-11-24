package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue

// The Graph page's filters and sliders (graph.md "Graph page"), as plain functions over the
// network the core sends, so they are cheap to test and never touch the simulation's code.

/** What the Graph page shows. Empty sets mean "all". */
@kotlinx.serialization.Serializable
data class NetworkFilters(
    val networks: Set<String> = emptySet(),
    val circles: Set<Long> = emptySet(),
    /** A profile's ID, or null for every profile. */
    val profile: String? = null,
    /** Only people the user chats with (not those known only from the address book). */
    val chatOnly: Boolean = false,
    /** Only starred people, or people with a hand-set Keep in touch. */
    val keepInTouchOnly: Boolean = false,
    /** "city:<name>" or "country:<code>", or null for everywhere. */
    val place: String? = null,
    /** At most this many people, the most connected first; 0 for everyone. */
    val maxPeople: Int = 0,
    /** Links weaker than this are hidden, and people left with none. */
    val minStrength: Double = 0.0,
    /** Link length and push, 1 by default. */
    val spacing: Float = 1f,
) {
    /** The filters that decide who is drawn: everything but spacing, which only spreads the picture. */
    val people: NetworkFilters get() = copy(spacing = 1f)

    /** Whether anything narrows the picture (spacing only spreads it). */
    val narrowing: Boolean get() = people != NetworkFilters()
}

/** Where the filter panel goes (graph.md "The filter panel"): docked at the bottom, or at the side. */
sealed interface FilterPanelPlace {
    /** At the bottom, at most [maxHeightDp] tall. */
    data class Bottom(val maxHeightDp: Float) : FilterPanelPlace
    /** On the right, [widthDp] wide. */
    data class Side(val widthDp: Float) : FilterPanelPlace
}

/** The bottom panel's share of the page's height at most, and the side panel's width. */
const val FilterPanelMaxShare = 0.4f
const val FilterPanelSideDp = 340f
/** From this width on, the panel is at the side. */
const val FilterPanelWideDp = 600f

fun filterPanelPlace(widthDp: Float, heightDp: Float): FilterPanelPlace =
    if (widthDp >= FilterPanelWideDp) FilterPanelPlace.Side(FilterPanelSideDp) else FilterPanelPlace.Bottom(heightDp * FilterPanelMaxShare)

/**
 * The filter panel's state: open or closed; the Filters button toggles it, its close and the system
 * Back close it. [insetBottomPx] and [insetEndPx] are the space it takes, which Fit all and the
 * floating controls keep clear of.
 */
class FilterPanelState {
    var open: Boolean by androidx.compose.runtime.mutableStateOf(false)
        private set
    var insetBottomPx: Float by androidx.compose.runtime.mutableFloatStateOf(0f)
        private set
    var insetEndPx: Float by androidx.compose.runtime.mutableFloatStateOf(0f)
        private set

    fun toggle() { open = !open; if (!open) clearInsets() }
    fun close() { open = false; clearInsets() }

    /** The panel's measured size, in pixels, for where it is placed. */
    fun measured(place: FilterPanelPlace, widthPx: Float, heightPx: Float) {
        if (!open) return clearInsets()
        when (place) {
            is FilterPanelPlace.Bottom -> { insetBottomPx = heightPx; insetEndPx = 0f }
            is FilterPanelPlace.Side -> { insetEndPx = widthPx; insetBottomPx = 0f }
        }
    }

    private fun clearInsets() { insetBottomPx = 0f; insetEndPx = 0f }
}

/** The choices the filter sheet offers, from the people on the page. */
data class FilterChoices(val networks: List<String>, val places: List<Pair<String, String>>, val maxStrength: Double)

fun filterChoices(net: GraphNetwork): FilterChoices {
    val networks = net.nodes.flatMap { it.networks }.distinct().sorted()
    val cities = net.nodes.mapNotNull { it.city.takeIf { c -> c.isNotBlank() } }.groupingBy { it }.eachCount()
        .entries.sortedByDescending { it.value }.map { "city:${it.key}" to "${it.key} (${it.value})" }
    val countries = net.nodes.mapNotNull { it.country.takeIf { c -> c.isNotBlank() } }.groupingBy { it }.eachCount()
        .entries.sortedByDescending { it.value }.map { "country:${it.key}" to "${it.key} (${it.value})" }
    return FilterChoices(networks, countries + cities, net.links.maxOfOrNull { it.weight } ?: 0.0)
}

/**
 * The network as filtered: people who pass every filter, the links among them that are strong
 * enough, then (for a minimum strength) without people left with no link, then the most connected
 * [NetworkFilters.maxPeople].
 */
fun applyNetworkFilters(net: GraphNetwork, f: NetworkFilters): GraphNetwork {
    var nodes = net.nodes.filter { n ->
        (f.networks.isEmpty() || n.networks.any { it in f.networks }) &&
            (f.circles.isEmpty() || n.circle in f.circles) &&
            (f.profile == null || f.profile in n.profiles) &&
            (!f.chatOnly || n.tier == "engaged") &&
            (!f.keepInTouchOnly || n.starred || n.cadenceDays > 0) &&
            (f.place == null || f.place == "city:${n.city}" || f.place == "country:${n.country}")
    }
    var ids = nodes.mapTo(HashSet()) { it.person.id }
    var links = net.links.filter { it.a in ids && it.b in ids && it.weight >= f.minStrength }
    if (f.minStrength > 0.0) {
        val linked = HashSet<Long>()
        for (l in links) { linked.add(l.a); linked.add(l.b) }
        nodes = nodes.filter { it.person.id in linked }
    }
    if (f.maxPeople > 0 && nodes.size > f.maxPeople) nodes = nodes.sortedByDescending { it.strength }.take(f.maxPeople)
    ids = nodes.mapTo(HashSet()) { it.person.id }
    links = links.filter { it.a in ids && it.b in ids }
    return net.copy(nodes = nodes, links = links)
}

private const val Accented = "áàâäãåāăąçćčďđéèêëēěęíìîïīľĺłñńňóòôöõøōőŕřśšşťúùûüūůűýÿžźż"
private const val Plain = "aaaaaaaaacccddeeeeeeeiiiiilllnnnoooooooorrssstuuuuuuuyyzzz"

/** A name or query lowercased with Latin accents removed, so "Zuzana" matches "Žužana". */
fun foldName(s: String): String {
    val lower = s.lowercase()
    val out = StringBuilder(lower.length)
    for (ch in lower) { val k = Accented.indexOf(ch); out.append(if (k >= 0) Plain[k] else ch) }
    return out.toString()
}

/** People on the page whose name contains [query], best matches first (name starts, then contains). */
fun searchNetwork(nodes: List<GraphNetworkNode>, query: String, limit: Int = 8): List<GraphNetworkNode> {
    val q = foldName(query.trim())
    if (q.isEmpty()) return emptyList()
    return nodes.filter { foldName(it.person.name).contains(q) }
        .sortedWith(compareBy({ !foldName(it.person.name).startsWith(q) }, { -it.strength }, { it.person.name }))
        .take(limit)
}

/**
 * The people the picture highlights while the user types (graph.md "Graph page"): everyone whose
 * name contains the text, and nobody else (not their connections); null when there is no text, so
 * the picture shows as usual.
 */
fun searchHighlight(nodes: List<GraphNetworkNode>, query: String): Set<Long>? {
    val q = foldName(query.trim())
    if (q.isEmpty()) return null
    return nodes.filter { foldName(it.person.name).contains(q) }.mapTo(HashSet()) { it.person.id }
}

/**
 * A sideways-scrolling row of filter chips: whether to fade its start and end edges, from how far
 * it is scrolled ([value]) out of how far it can be ([max]). A row that fits fades at neither.
 */
data class ChipRowFade(val start: Boolean, val end: Boolean)

fun chipRowFade(value: Int, max: Int): ChipRowFade = ChipRowFade(start = max > 0 && value > 0, end = max > 0 && value < max)
