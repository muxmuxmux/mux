package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class ComparedPerson(
    val id: Long,
    val name: String = "",
    val photo: String = "",
    val networks: List<String> = emptyList(),
    val details: List<ComparedDetail> = emptyList(),
) {
    val label get() = name.ifBlank { "Unknown person" }
}

@Serializable
internal data class ComparedDetail(
    val kind: String,
    val value: String,
    val sources: List<ComparedSource> = emptyList(),
)

@Serializable
internal data class ComparedSource(val source: String = "", val network: String = "", val label: String = "")

@Serializable
internal data class ComparedLink(
    val a: Long,
    val b: Long,
    val weight: Double = 0.0,
    val kinds: List<ComparedLinkKind> = emptyList(),
)

@Serializable
internal data class ComparedLinkKind(val kind: String, val count: Int = 0, val evidence: List<String> = emptyList())

@Serializable
internal data class ComparedMutualPerson(
    val person: ComparedPerson,
    @SerialName("selected_ids") val selectedIds: List<Long> = emptyList(),
    val links: List<ComparedLink> = emptyList(),
)

@Serializable
internal data class ComparedGroup(
    @SerialName("conversation_id") val conversationId: Long,
    val title: String = "",
    val network: String = "",
    @SerialName("selected_ids") val selectedIds: List<Long> = emptyList(),
    @SerialName("current_ids") val currentIds: List<Long> = emptyList(),
    @SerialName("observed_ids") val observedIds: List<Long> = emptyList(),
)

@Serializable
internal data class ComparedSharedDetail(
    val kind: String,
    val value: String,
    @SerialName("selected_ids") val selectedIds: List<Long> = emptyList(),
    val matches: List<ComparedDetailMatch> = emptyList(),
)

@Serializable
internal data class ComparedDetailMatch(
    @SerialName("person_id") val personId: Long,
    val sources: List<ComparedSource> = emptyList(),
)

@Serializable
internal data class ComparedPlaces(
    @SerialName("person_id") val personId: Long,
    val places: List<PersonMapPlace> = emptyList(),
)

@Serializable
internal data class ComparedPeople(
    val people: List<ComparedPerson> = emptyList(),
    @SerialName("direct_links") val directLinks: List<ComparedLink> = emptyList(),
    @SerialName("mutual_people") val mutualPeople: List<ComparedMutualPerson> = emptyList(),
    @SerialName("shared_groups") val sharedGroups: List<ComparedGroup> = emptyList(),
    @SerialName("shared_details") val sharedDetails: List<ComparedSharedDetail> = emptyList(),
    val places: List<ComparedPlaces> = emptyList(),
    @SerialName("graph_projection_limited") val graphProjectionLimited: Boolean = false,
) {
    val allPeople get() = (people + mutualPeople.map { it.person }).distinctBy { it.id }
}

internal fun comparisonPeople(ids: List<Long>): List<Long> = ids.filter { it > 0 }.distinct()

private suspend fun Api.comparePeople(personIds: List<Long>, profileId: String): ComparedPeople =
    client.request("people.compare", buildJsonObject {
        put("profile_id", profileId)
        put("person_ids", longs(personIds))
    })

private suspend fun Api.compareCandidates(query: String, profileId: String, includeIds: List<Long> = emptyList()): List<ComparedPerson> =
    client.request("people.compare_candidates", buildJsonObject {
        put("profile_id", profileId)
        put("query", query)
        if (includeIds.isNotEmpty()) put("include_ids", longs(includeIds))
    })

internal fun comparisonGraph(data: ComparedPeople): Pair<List<ForceNode>, List<ForceLink>> {
    val people = data.allPeople
    val ids = people.mapTo(mutableSetOf()) { it.id }
    val links = (data.directLinks + data.mutualPeople.flatMap { it.links }).asSequence()
        .filter { it.a in ids && it.b in ids && it.a != it.b }
        .groupBy { minOf(it.a, it.b) to maxOf(it.a, it.b) }
        .map { (ends, rows) ->
            val weight = rows.map { it.weight }.filter { it.isFinite() && it > 0 }.maxOrNull() ?: 1.0
            ForceLink(ends.first, ends.second, weight.toFloat().coerceAtMost(Float.MAX_VALUE))
        }
    return people.map { ForceNode(it.id, it.label, it.photo) } to links
}

internal fun comparisonMap(data: ComparedPeople): GraphMapData {
    val people = data.allPeople.associateBy { it.id }
    val markers = data.places.mapNotNull { row ->
        val person = people[row.personId] ?: return@mapNotNull null
        val places = row.places.filter { it.lat.isFinite() && it.lon.isFinite() && !it.redundantMarker }
        val place = places.firstOrNull { it.primary } ?: places.firstOrNull() ?: return@mapNotNull null
        GraphMapPerson(person.id, person.label, person.photo, place.coarseLat ?: place.lat, place.coarseLon ?: place.lon,
            city = place.city.ifBlank { place.label }, country = place.country, address = place.address,
            inferred = place.approximate, exact = !place.approximate && place.precision == "exact",
            exactLat = place.lat, exactLon = place.lon, tier = place.tier, precision = place.precision)
    }.associateBy { it.id.toString() }
    return GraphMapData(state = "on", people = markers)
}

private enum class ComparisonTab(val title: String) { Overview("Overview"), Graph("Graph"), Map("Map") }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ComparePeopleScreen(
    api: Api,
    seed: List<Long>,
    openPicker: Boolean,
    profileId: String,
    onBack: () -> Unit,
    onOpenProfile: (Long) -> Unit,
    onOpenGroup: (Long, String) -> Unit,
) {
    var ids by rememberSaveable(seed, profileId, stateSaver = jsonSaver(ListSerializer(Long.serializer()))) {
        mutableStateOf(comparisonPeople(seed))
    }
    var picking by rememberSaveable(seed, profileId) { mutableStateOf(openPicker || ids.size < 2) }
    var tab by rememberSaveable(profileId) { mutableStateOf(ComparisonTab.Overview) }
    var expanded by rememberSaveable(profileId) { mutableStateOf(false) }
    var retry by remember(profileId) { mutableIntStateOf(0) }
    val active = LocalScreenActive.current
    var result by remember(profileId, ids, retry) { mutableStateOf<Result<ComparedPeople>?>(null) }
    LaunchedEffect(api, profileId, ids, retry) {
        if (ids.size < 2) return@LaunchedEffect
        result = try { Result.success(api.comparePeople(ids, profileId)) }
        catch (e: Exception) { e.rethrowCancellation(); Result.failure(e) }
    }
    val comparison = result?.getOrNull()
    val people = remember(comparison, ids) {
        val byId = comparison?.people.orEmpty().associateBy { it.id }
        ids.mapNotNull(byId::get)
    }
    val close: () -> Unit = { if (expanded) expanded = false else onBack() }
    PlatformBackHandler(enabled = active && expanded && !picking) { expanded = false }

    Scaffold(topBar = {
        TopAppBar(title = { Text(if (expanded) tab.title else "Compare people") },
            navigationIcon = { IconButton(onClick = close) { Icon(Glyphs.Back, "Back") } },
            actions = {
                if (!expanded) TextButton(onClick = { picking = true }) { Text("Edit selection") }
            })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (ids.size < 2) {
                Text("Choose at least two people.", modifier = Modifier.padding(16.dp))
            } else if (result == null) {
                LinearProgressIndicator(Modifier.fillMaxWidth())
            } else if (comparison == null) {
                Text(result?.exceptionOrNull()?.message ?: "Couldn’t compare these people.", Modifier.padding(16.dp))
                TextButton(onClick = { retry++ }, modifier = Modifier.padding(horizontal = 8.dp)) { Text("Retry") }
            } else if (people.size < 2) {
                Text("Fewer than two selected people are available in this profile.", Modifier.padding(16.dp))
            } else {
                if (!expanded) {
                    PrimaryTabRow(selectedTabIndex = tab.ordinal) {
                        for (option in ComparisonTab.entries) {
                            Tab(selected = tab == option, onClick = { tab = option }, text = { Text(option.title) })
                        }
                    }
                    if (people.size < ids.size) Text(
                        "${ids.size - people.size} selected people are unavailable in this profile.",
                        Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                when (tab) {
                    ComparisonTab.Overview -> ComparisonOverview(api, comparison, people, onOpenProfile, onOpenGroup)
                    ComparisonTab.Graph -> ComparisonGraph(api, comparison, expanded, { expanded = true }, onOpenProfile)
                    ComparisonTab.Map -> ComparisonMap(api, comparison, expanded, { expanded = true }, onOpenProfile)
                }
            }
        }
    }
    if (picking && active) ComparePeoplePicker(api, profileId, ids, people, onDismiss = {
        picking = false
        if (ids.size < 2) onBack()
    }, onChoose = {
        ids = it
        picking = false
    })
}

@Composable
private fun ComparePeoplePicker(api: Api, profileId: String, initial: List<Long>, known: List<ComparedPerson>,
    onDismiss: () -> Unit, onChoose: (List<Long>) -> Unit) {
    var selected by rememberSaveable(initial, profileId, stateSaver = jsonSaver(ListSerializer(Long.serializer()))) {
        mutableStateOf(initial)
    }
    var query by rememberSaveable(profileId) { mutableStateOf("") }
    var labels by remember(profileId, initial) { mutableStateOf(known.associate { it.id to it.label }) }
    val results by produceState<Result<List<ComparedPerson>>?>(null, api, profileId, query.trim()) {
        value = null
        if (query.isNotBlank()) delay(180)
        value = try { Result.success(api.compareCandidates(query.trim(), profileId)) }
        catch (e: Exception) { e.rethrowCancellation(); Result.failure(e) }
    }
    LaunchedEffect(api, profileId, initial) {
        val missing = initial.filterNot { it in labels }
        if (missing.isNotEmpty()) try {
            labels = labels + api.compareCandidates("", profileId, missing).associate { it.id to it.label }
        } catch (e: Exception) { e.rethrowCancellation() }
    }
    fun toggle(person: ComparedPerson) {
        labels = labels + (person.id to person.label)
        selected = if (person.id in selected) selected - person.id else selected + person.id
    }

    AlertDialog(onDismissRequest = onDismiss, title = { Text("Choose people") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(query, { query = it }, Modifier.fillMaxWidth().focusRequester(rememberFocusOnShow()),
                label = { Text("Find a person") }, singleLine = true)
            if (selected.isNotEmpty()) LazyRow(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                items(selected, key = { it }) { id ->
                    val name = labels[id] ?: results?.getOrNull()?.firstOrNull { it.id == id }?.label
                    TextButton(onClick = { selected = selected - id }) {
                        Text(name?.let { "Remove $it" } ?: "Remove selected person", maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            val found = results?.getOrNull()
            when {
                results == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                found == null -> Text("Couldn’t load people.")
                found.isEmpty() -> Text("No people found.")
                else -> LazyColumn(Modifier.heightIn(max = 320.dp)) {
                    items(found, key = { it.id }) { person ->
                        ChatPickRow(api, person.label, person.photo, person.networks, person.id in selected, { toggle(person) })
                    }
                }
            }
        }
    }, confirmButton = {
        TextButton(enabled = selected.size >= 2, onClick = { onChoose(comparisonPeople(selected)) }) {
            Text("Compare (${selected.size})")
        }
    }, dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } })
}

@Composable
private fun ComparisonOverview(api: Api, data: ComparedPeople, people: List<ComparedPerson>,
    onOpenProfile: (Long) -> Unit, onOpenGroup: (Long, String) -> Unit) {
    val labels = remember(people) { people.associate { it.id to it.label } }
    var showDetails by rememberSaveable(people.map { it.id }) { mutableStateOf(false) }
    fun names(ids: List<Long>) = ids.distinct().mapNotNull(labels::get).joinToString(", ")
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item("people") {
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                val cardWidth = ((maxWidth - 8.dp) / 2).coerceIn(130.dp, 245.dp)
                LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(people, key = { it.id }) { person ->
                        ComparisonPersonCard(api, person, Modifier.width(cardWidth), onOpenProfile)
                    }
                }
            }
        }
        item("direct-heading") { ComparisonHeading("Direct connections") }
        if (data.directLinks.isEmpty()) item("direct-empty") { ComparisonNote("No direct connections recorded.") }
        items(data.directLinks) { link ->
            val title = names(listOf(link.a, link.b))
            if (title.isNotBlank()) ComparisonCard {
                Text(title, style = MaterialTheme.typography.titleMedium)
                ComparisonLinkEvidence(link)
            }
        }
        item("groups-heading") { ComparisonHeading("Shared groups") }
        if (data.sharedGroups.isEmpty()) item("groups-empty") { ComparisonNote("No shared groups recorded.") }
        items(data.sharedGroups, key = { "group-${it.conversationId}" }) { group ->
            val title = group.title.ifBlank { "Group chat" }
            ComparisonCard(onClick = { onOpenGroup(group.conversationId, title) }) {
                Text(title, style = MaterialTheme.typography.titleMedium)
                if (group.network.isNotBlank()) ComparisonNote(networkLabel(group.network))
                val current = names(group.currentIds)
                val observed = names(group.observedIds - group.currentIds.toSet())
                if (current.isNotBlank()) ComparisonNote("Current members · $current")
                if (observed.isNotBlank()) ComparisonNote("Seen in chat · $observed")
                if (current.isBlank() && observed.isBlank()) ComparisonNote(names(group.selectedIds))
            }
        }
        item("mutual-heading") { ComparisonHeading("Mutual people") }
        if (data.mutualPeople.isEmpty()) item("mutual-empty") { ComparisonNote("No mutual connections recorded.") }
        items(data.mutualPeople, key = { "mutual-${it.person.id}" }) { mutual ->
            val person = mutual.person
            ComparisonCard(onClick = { onOpenProfile(person.id) }) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Avatar(person.label, "", person.photo, api, size = 36)
                    Column {
                        Text(person.label, style = MaterialTheme.typography.titleMedium)
                        val connected = names(mutual.selectedIds)
                        if (connected.isNotBlank()) ComparisonNote("Connected to $connected")
                    }
                }
                for (link in mutual.links) {
                    val chosen = labels[if (link.a == person.id) link.b else link.a] ?: continue
                    ComparisonLinkEvidence(link, chosen)
                }
            }
        }
        item("details-heading") { ComparisonHeading("Shared details") }
        if (data.sharedDetails.isEmpty()) item("details-empty") { ComparisonNote("No matching details recorded.") }
        items(data.sharedDetails) { detail ->
            ComparisonCard {
                ComparisonNote(comparisonDetailLabel(detail.kind))
                Text(detail.value, style = MaterialTheme.typography.titleMedium)
                if (detail.matches.isEmpty()) ComparisonNote(names(detail.selectedIds))
                for (match in detail.matches) {
                    val who = labels[match.personId] ?: continue
                    ComparisonNote(listOf(who, comparisonSourceLabels(match.sources)).filter(String::isNotBlank).joinToString(" · "))
                }
            }
        }
        if (people.any { it.details.isNotEmpty() }) {
            item("person-details-toggle") {
                TextButton(onClick = { showDetails = !showDetails }) {
                    Text(if (showDetails) "Hide individual details" else "Show individual details")
                }
            }
            if (showDetails) items(people, key = { "person-details-${it.id}" }) { person ->
                if (person.details.isNotEmpty()) ComparisonCard {
                    Text(person.label, style = MaterialTheme.typography.titleMedium)
                    for (detail in person.details) {
                        ComparisonNote(comparisonDetailLabel(detail.kind))
                        Text(detail.value, style = MaterialTheme.typography.bodyMedium)
                        comparisonSourceLabels(detail.sources).takeIf(String::isNotBlank)?.let { ComparisonNote(it) }
                    }
                }
            }
        }
    }
}

@Composable
private fun ComparisonPersonCard(api: Api, person: ComparedPerson, modifier: Modifier, onOpenProfile: (Long) -> Unit) {
    Surface(onClick = { onOpenProfile(person.id) }, modifier = modifier,
        shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerLow) {
        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Avatar(person.label, "", person.photo, api, size = 38)
            Text(person.label, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun ComparisonLinkEvidence(link: ComparedLink, person: String = "") {
    if (link.kinds.isEmpty()) {
        ComparisonNote(person.ifBlank { "Connection recorded." })
        return
    }
    for (kind in link.kinds) {
        val label = comparisonDetailLabel(kind.kind)
        val count = if (kind.count > 1) " (${kind.count})" else ""
        val evidence = kind.evidence.filter(String::isNotBlank).joinToString(", ")
        ComparisonNote(listOf(person, label + count, evidence).filter(String::isNotBlank).joinToString(" · "))
    }
}

internal fun comparisonDetailLabel(kind: String): String =
    detailKinds[kind] ?: kind.replace('_', ' ').replaceFirstChar { it.titlecase() }.ifBlank { "Detail" }

internal fun comparisonSourceLabels(sources: List<ComparedSource>): String = sources.map {
    val network = it.network.takeIf(String::isNotBlank)?.let(::networkLabel)
    val origin = when (it.source) {
        "inferred" -> "Inferred"
        "manual", "user" -> "Added by you"
        else -> null
    }
    listOfNotNull(network, origin, it.label.takeIf(String::isNotBlank)).distinct().joinToString(" · ")
}.filter(String::isNotBlank).distinct().joinToString(", ")

@Composable
private fun ComparisonHeading(title: String) {
    Text(title, Modifier.padding(top = 6.dp, start = 4.dp), style = MaterialTheme.typography.titleMedium)
}

@Composable
private fun ComparisonNote(text: String) {
    if (text.isNotBlank()) Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun ComparisonCard(onClick: (() -> Unit)? = null, content: @Composable () -> Unit) {
    val shape = RoundedCornerShape(16.dp)
    Surface(Modifier.fillMaxWidth().clip(shape).then(if (onClick == null) Modifier else Modifier.clickable(onClick = onClick)),
        color = MaterialTheme.colorScheme.surfaceContainerLow, shape = shape) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) { content() }
    }
}

@Composable
private fun ComparisonGraph(api: Api, data: ComparedPeople, expanded: Boolean, onExpand: () -> Unit, onOpenProfile: (Long) -> Unit) {
    val (nodes, links) = remember(data) { comparisonGraph(data) }
    val selected = remember(data.people) { data.people.mapTo(mutableSetOf()) { it.id } }
    var focus by rememberSaveable(data.people.map { it.id }) { mutableStateOf<Long?>(null) }
    val people = remember(data) { data.allPeople.associateBy { it.id } }
    val focused = people[focus]
    Column(Modifier.fillMaxSize().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        ComparisonPanelHeader("Selected people have an extra ring.", expanded, onExpand)
        val canvas = Modifier.weight(1f)
        Box(Modifier.fillMaxWidth().then(canvas).clip(RoundedCornerShape(14.dp))) {
            ForceGraphView(api, nodes, links, Modifier.fillMaxSize().semantics {
                contentDescription = "Graph with ${nodes.size} people and ${links.size} connections"
            }, highlightId = focused?.id, outlinedPeople = selected, onBackground = { focus = null }) { focus = it.id }
        }
        if (focused != null) {
            ComparisonCard {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Avatar(focused.label, "", focused.photo, api, size = 34)
                    Text(focused.label, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
                    TextButton(onClick = { onOpenProfile(focused.id) }) { Text("Open profile") }
                }
                val evidence = (data.directLinks + data.mutualPeople.flatMap { it.links })
                    .filter { it.a == focused.id || it.b == focused.id }
                if (evidence.isEmpty()) ComparisonNote("No connections recorded for this person.")
                for (link in evidence.take(3)) {
                    val other = people[if (link.a == focused.id) link.b else link.a] ?: continue
                    val kinds = link.kinds.joinToString(", ") { comparisonDetailLabel(it.kind) }
                    ComparisonNote(listOf(other.label, kinds).filter(String::isNotBlank).joinToString(" · "))
                }
                if (evidence.size > 3) ComparisonNote("${evidence.size - 3} more connections in Overview")
            }
        }
        if (data.graphProjectionLimited) {
            ComparisonNote("Overview lists large shared groups. Graph omits the individual links implied by those groups.")
        } else if (links.isEmpty()) {
            ComparisonNote("No links recorded for this selection.")
        }
    }
}

@Composable
private fun ComparisonMap(api: Api, data: ComparedPeople, expanded: Boolean, onExpand: () -> Unit, onOpenProfile: (Long) -> Unit) {
    val map = remember(data) { comparisonMap(data) }
    val selected = remember(data.people) { data.people.mapTo(mutableSetOf()) { it.id } }
    val people = remember(data) { data.allPeople.associateBy { it.id } }
    var camera by rememberSaveable(map, stateSaver = GeoCameraSaver) { mutableStateOf<GeoCamera?>(null) }
    val density = LocalDensity.current
    Column(Modifier.fillMaxSize().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (map.people.isEmpty()) {
            Text("No saved places for these people.")
            return@Column
        }
        ComparisonPanelHeader("Places for selected and mutual people.", expanded, onExpand)
        val canvas = if (expanded) Modifier.weight(1f) else Modifier.height(290.dp)
        BoxWithConstraints(Modifier.fillMaxWidth().then(canvas).clip(RoundedCornerShape(14.dp))) {
            val fitted = remember(map, maxWidth, maxHeight, density) {
                with(density) {
                    fitPersonMap(map.people.values.map { MapPoint(it.lat, it.lon) },
                        maxWidth.toPx().toDouble(), maxHeight.toPx().toDouble(), 256.dp.toPx().toDouble(), 32.dp.toPx().toDouble())
                }
            }
            val target = camera ?: fitted
            if (target != null) WorldPeopleMap(api, map, target, onCamera = { camera = it },
                modifier = Modifier.fillMaxSize(), matchingPeople = selected, onPerson = { onOpenProfile(it.id) })
        }
        if (!expanded) LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            items(data.places, key = { it.personId }) { row ->
                val person = people[row.personId] ?: return@items
                if (row.places.isEmpty()) return@items
                ComparisonCard(onClick = { onOpenProfile(person.id) }) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Avatar(person.label, "", person.photo, api, size = 32)
                        Text(person.label, style = MaterialTheme.typography.titleMedium)
                    }
                    for (place in row.places.filterNot { it.redundantMarker }) {
                        val source = place.source.takeIf(String::isNotBlank)?.let(::networkLabel).orEmpty()
                        val detail = listOf(place.label, source, place.evidence).filter(String::isNotBlank).distinct().joinToString(" · ")
                        ComparisonNote(detail)
                    }
                }
            }
        }
    }
}

@Composable
private fun ComparisonPanelHeader(text: String, expanded: Boolean, onExpand: () -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(text, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (!expanded) TextButton(onClick = onExpand) { Text("Expand") }
    }
}
