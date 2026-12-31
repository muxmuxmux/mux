package io.most.shared

import kotlin.math.PI
import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.sin
import kotlin.math.sqrt

// Match Core's Live location movement threshold. Screen zoom and map displacement do not
// change which observations share a device marker.
private const val FinderColocationMetres = 25.0

internal data class FinderMapCluster(
    val marker: GraphMapPerson,
    val primary: FinderDeviceSummary,
    val devices: List<FinderDeviceSummary>,
)

internal class FinderMapLocations(
    val clusters: List<FinderMapCluster>,
    private val strongest: Map<Long, FinderDeviceSummary>,
) {
    val markers: Map<String, GraphMapPerson> = clusters.associate { it.marker.stableKey to it.marker }
    private val byObservation = buildMap {
        for (cluster in clusters) for (device in cluster.devices) put(device.conversationId, cluster)
    }

    fun clusterFor(conversationId: Long): FinderMapCluster? = byObservation[conversationId]

    fun strongestFor(personId: Long): FinderDeviceSummary? = strongest[personId]

    fun selectionFor(personId: Long, selection: MapCardSelection.Observation, now: Long): FinderMapCluster? {
        val cluster = clusterFor(selection.id)?.takeIf { it.marker.id == personId } ?: return null
        if (selection.colocated) return cluster
        val exact = cluster.devices.firstOrNull { it.conversationId == selection.id } ?: return null
        val marker = exact.contactMapMarker(now) ?: return null
        return FinderMapCluster(marker, exact, listOf(exact))
    }

    fun observationLabels(now: Long): Map<String, String> = clusters.associate { cluster ->
        val primary = cluster.primary
        cluster.marker.stableKey to listOfNotNull(
            primary.name.takeIf { it.isNotBlank() }, primary.mapTypeLabel(),
            primary.locationReportTime().takeIf { it in 1..now }?.let { "Reported ${friendlyTime(it, now)}" },
            "${cluster.devices.size} devices".takeIf { cluster.devices.size > 1 },
        ).joinToString(" · ")
    }
}

private data class LocatedFinderDevice(val device: FinderDeviceSummary, val marker: GraphMapPerson)

/** Group only visible Apple observations of the same canonical person. Every pair must be near. */
internal fun finderMapLocations(devices: List<FinderDeviceSummary>, now: Long): FinderMapLocations {
    val ranked = compareByDescending<LocatedFinderDevice> {
        it.marker.observationLive &&
            it.device.provider == FinderProvider.Apple.network && it.device.mapDeviceKind() == FinderMapDeviceKind.IPhone
    }.thenByDescending { it.marker.observationLive }
        .thenByDescending { it.device.locationReportTime().takeIf { time -> time in 1..now } ?: 0L }
        .thenBy { it.device.conversationId }
    val people = devices.asSequence().mapNotNull { device ->
        device.contactMapMarker(now)?.let { LocatedFinderDevice(device, it) }
    }.distinctBy { it.device.conversationId }.sortedBy { it.device.conversationId }.groupBy { it.marker.id }
    val clusters = mutableListOf<FinderMapCluster>()
    val strongest = mutableMapOf<Long, FinderDeviceSummary>()
    for ((person, locations) in people) {
        strongest[person] = locations.minWith(ranked).device
        val groups = mutableListOf<MutableList<LocatedFinderDevice>>()
        for (location in locations) {
            val nearby = groups.firstOrNull { group ->
                location.device.provider == FinderProvider.Apple.network &&
                    group.all { it.device.provider == FinderProvider.Apple.network && finderDistance(it.marker, location.marker) <= FinderColocationMetres }
            }
            if (nearby == null) groups += mutableListOf(location) else nearby += location
        }
        for (group in groups) {
            val sorted = group.sortedWith(ranked)
            val primary = sorted.first()
            // Keep marker identity stable when another member becomes the primary report.
            val marker = primary.marker.copy(markerId = group.first().marker.stableKey, observationCount = group.size)
            clusters += FinderMapCluster(marker, primary.device, sorted.map { it.device })
        }
    }
    return FinderMapLocations(clusters, strongest)
}

private fun finderDistance(a: GraphMapPerson, b: GraphMapPerson): Double {
    val radians = PI / 180.0
    val dLat = sin((a.lat - b.lat) * radians / 2.0)
    val dLon = sin((a.lon - b.lon) * radians / 2.0)
    val h = dLat * dLat + cos(a.lat * radians) * cos(b.lat * radians) * dLon * dLon
    return 2.0 * 6_371_000.0 * asin(sqrt(h.coerceIn(0.0, 1.0)))
}

internal fun FinderDeviceSummary.finderPersonCard(accounts: List<Account>, now: Long): MapPersonCard? {
    val contact = mapContact?.takeIf { it.id == personId } ?: return null
    val detail = observationDetail(accounts) ?: return null
    val live = hasLiveLocation(now)
    val line = listOfNotNull(
        name.takeIf { it.isNotBlank() }, mapTypeLabel(),
        "Live".takeIf { live },
        locationReportTime().takeIf { it in 1..now }?.let { "Reported ${friendlyTime(it, now)}" },
    ).joinToString(" · ")
    return MapPersonCard(contact.id, contact.name.ifBlank { name }, contact.avatar, line, detail.target, live)
}
