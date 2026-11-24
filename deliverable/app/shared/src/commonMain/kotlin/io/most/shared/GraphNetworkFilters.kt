package io.most.shared

// The Graph page's filters and sliders (graph.md "Graph page"), as plain functions over the
// network the core sends, so they are cheap to test and never touch the simulation's code.

/** What the Graph page shows. Empty sets mean "all". */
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
    /** Only people within this many links of the selected person; 0 for off. */
    val hops: Int = 0,
) {
    /** Whether anything narrows the picture (spacing only spreads it). */
    val narrowing: Boolean get() = this.copy(spacing = 1f) != NetworkFilters()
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

/** People within [hops] links of [from], [from] included. */
fun hopsFrom(links: List<GraphNetworkLink>, from: Long, hops: Int): Set<Long> {
    val adj = HashMap<Long, MutableList<Long>>()
    for (l in links) { adj.getOrPut(l.a) { mutableListOf() }.add(l.b); adj.getOrPut(l.b) { mutableListOf() }.add(l.a) }
    val seen = hashSetOf(from)
    var frontier = listOf(from)
    repeat(hops) {
        val next = ArrayList<Long>()
        for (p in frontier) for (q in adj[p].orEmpty()) if (seen.add(q)) next.add(q)
        frontier = next
    }
    return seen
}

/**
 * The network as filtered: people who pass every filter, the links among them that are strong
 * enough, then (for a minimum strength) without people left with no link, then the most connected
 * [NetworkFilters.maxPeople], then (with a selection and hops) only those within reach of it.
 */
fun applyNetworkFilters(net: GraphNetwork, f: NetworkFilters, selectedId: Long? = null): GraphNetwork {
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
    if (f.hops > 0 && selectedId != null && nodes.any { it.person.id == selectedId }) {
        val reach = hopsFrom(links, selectedId, f.hops)
        nodes = nodes.filter { it.person.id in reach }
    }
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
