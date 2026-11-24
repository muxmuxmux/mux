package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

// People search across networks (directory.md "People search"): local Chats, People and Messages at
// once, then "More on <network>" as each network answers.

/** How an account knows an identity (directory.md "Provenance"). */
@Serializable
data class IdentitySource(
    val accountId: String = "",
    val origin: String = "",
    val relation: String = "",
    val firstSeen: Long = 0,
    val lastSeen: Long = 0,
    val uses: Int = 0,
)

/** A person in search results and the People directory. */
@Serializable
data class PeopleRow(
    val id: Long,
    val displayName: String = "",
    val avatar: String = "",
    val isSelf: Boolean = false,
    val networks: List<String> = emptyList(),
    val identities: List<IdentityInfo> = emptyList(),
    val lastActivityTs: Long = 0,
    val tier: String = "",
    /** The strongest way the person is known, in plain words. */
    val known: String = "",
    /** Chat networks the person can be messaged on. */
    val reach: List<String> = emptyList(),
    /** Open merge suggestions (People directory only). */
    val suggestions: Int = 0,
) {
    fun summary() = PersonSummary(id, displayName, avatar, isSelf, networks, identities, lastActivityTs, tier)
}

@Serializable
data class LiveSearching(val network: String, val accountId: String = "", val name: String = "")

/** One entry of hub search's ranked list (views.md "Hub search"): a person, a chat or a message. */
@Serializable
data class RankedResult(
    val kind: String = "",
    val score: Double = 0.0,
    /** A message's content type: message, media, file, audio, location, link, event or call. */
    val type: String = "",
    /** Why a person matched ("Lives in Bratislava", "Works at Initech"). */
    val reason: String = "",
    val person: PeopleRow? = null,
    val chat: Thread? = null,
    val message: SearchHit? = null,
    val conversationTitle: String = "",
)

@Serializable
data class SearchResponse(
    val searchId: String = "",
    val chats: List<Thread> = emptyList(),
    val people: List<PeopleRow> = emptyList(),
    val messages: List<SearchHit> = emptyList(),
    val live: List<LiveSearching> = emptyList(),
    /** Hub search's one ranked list. */
    val results: List<RankedResult> = emptyList(),
)

/** The hub's type chips (views.md "Search and filters"): core type to label. */
val SearchContentTypes = listOf(
    "media" to "Photos & videos", "file" to "Files", "audio" to "Audio", "location" to "Locations",
    "link" to "Links", "event" to "Events", "call" to "Calls",
)

/** One person a network returned, already stored as an identity. */
@Serializable
data class LiveHit(
    val identityId: Long,
    val personId: Long = 0,
    val userId: String = "",
    val name: String = "",
    val handle: String = "",
    val network: String = "",
    val accountId: String = "",
)

/** One account's answer to a live search: done, limited, backoff or error. */
@Serializable
data class LiveResult(
    val searchId: String = "",
    val network: String = "",
    val accountId: String = "",
    val query: String = "",
    val state: String = "",
    val error: String = "",
    val results: List<LiveHit> = emptyList(),
)

suspend fun Api.searchQuery(query: String, scope: String, live: Boolean = true, limit: Int = 30, profileId: String? = null,
    types: List<String> = emptyList()): SearchResponse =
    client.request("search.query", buildJsonObject {
        put("query", query); put("scope", scope); put("live", live); put("limit", limit)
        profileId?.let { put("profile_id", it) }
        if (types.isNotEmpty()) put("types", JsonArray(types.map { JsonPrimitive(it) }))
    })

suspend fun Api.searchCancel(searchId: String) {
    client.call("search.cancel", buildJsonObject { put("search_id", searchId) })
}

/** The explicit "Search <network> for …" tap. */
suspend fun Api.searchNetwork(searchId: String, accountId: String, query: String): LiveResult =
    client.request("search.network", buildJsonObject { put("search_id", searchId); put("account_id", accountId); put("query", query) })

/** Marks a live result the user picked as used and returns its identity and person. */
suspend fun Api.useSearchResult(accountId: String, userId: String): JsonObject =
    client.request("search.add_identity", buildJsonObject { put("account_id", accountId); put("user_id", userId) })

/** Asks for a bounded directory step (directory.md "Triggers"); the core decides whether it runs. */
suspend fun Api.triggerDirectory(kind: String, accountId: String = "") {
    client.call("directory.trigger", buildJsonObject { put("kind", kind); put("account_id", accountId) })
}

/** The live part of one search, per account, in arrival order. */
@Stable
class LiveSearchState {
    var searchId by mutableStateOf("")
    var query by mutableStateOf("")
    val pending = mutableStateMapOf<String, LiveSearching>()
    val results = mutableStateMapOf<String, LiveResult>()
    fun reset(id: String, q: String, live: List<LiveSearching>) {
        searchId = id; query = q
        pending.clear(); results.clear()
        for (l in live) pending[l.accountId] = l
    }
}

/**
 * Runs a people search for [query] (debounced) and keeps its sections and live results current.
 * Returns the local response (null while the first one loads) and the live state.
 */
@Composable
fun rememberPeopleSearch(api: Api, query: String, scope: String, profileId: String? = null,
    types: List<String> = emptyList()): Pair<SearchResponse?, LiveSearchState> {
    var response by remember { mutableStateOf<SearchResponse?>(null) }
    val live = remember { LiveSearchState() }
    LaunchedEffect(api) {
        api.client.events.collect { evt ->
            if (evt.type() != "search.results") return@collect
            val r = (evt["result"] as? JsonObject)?.let { MostJson.decodeFromJsonElement<LiveResult>(it) } ?: return@collect
            if (r.searchId == live.searchId) {
                live.results[r.accountId] = r
                live.pending.remove(r.accountId)
            }
        }
    }
    LaunchedEffect(query, profileId, types) {
        val q = query.trim()
        if (live.searchId.isNotBlank()) try { api.searchCancel(live.searchId) } catch (e: Exception) { e.rethrowCancellation() }
        if (q.isEmpty() && types.isEmpty()) { response = null; live.reset("", "", emptyList()); return@LaunchedEffect }
        delay(200)
        // Type chips find messages only, so no network is asked.
        val res = try { api.searchQuery(q, scope, live = types.isEmpty(), profileId = profileId, types = types) }
            catch (e: Exception) { e.rethrowCancellation(); null } ?: return@LaunchedEffect
        live.reset(res.searchId, q, res.live)
        response = res
    }
    return response to live
}

/**
 * Hub search results (views.md "Hub search"): one ranked list of people (each with why they
 * matched), chats and messages, then More on <network> as each network answers. With type chips
 * ([types]), only messages of those types.
 */
@Composable
fun UnifiedSearchResults(
    api: Api,
    query: String,
    /** The active profile, or null to search everywhere (views.md "Search and filters"). */
    profileId: String? = null,
    types: List<String> = emptyList(),
    onOpenThread: (Thread) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenConversation: (Conversation) -> Unit,
    onOpenChannel: (Long, String) -> Unit,
    onAddTo: (Long) -> Unit,
) {
    val (res, live) = rememberPeopleSearch(api, query, "hub", profileId, types)
    val scope = rememberCoroutineScope()
    LazyColumn(Modifier.fillMaxSize()) {
        if (res == null) {
            item { Text("Searching…", modifier = Modifier.padding(16.dp)) }
            return@LazyColumn
        }
        items(res.results, key = { r -> rankedKey(r) }) { r ->
            val person = r.person
            val chat = r.chat
            when {
                person != null -> PeopleResultRow(api, person.copy(known = r.reason.ifBlank { person.known }), onOpenPerson, onOpenChannel)
                chat != null -> Row(Modifier.fillMaxWidth().clickable { onOpenThread(chat) }.padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Avatar(chat.title, chat.networks.firstOrNull() ?: "", chat.avatar, api, size = 40)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(chat.title.ifBlank { "Unnamed" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        NetworkBadges(chat.networks)
                    }
                }
                r.message != null -> MessageResultRow(r, onOpen = { item ->
                    scope.launch { api.conversation(item.conversationId)?.let(onOpenConversation) }
                })
            }
        }
        if (types.isEmpty()) liveSections(api, live, res.results.mapNotNull { it.person }, onOpenChannel, onOpenPerson, onAddTo)
        if (res.results.isEmpty() && live.pending.isEmpty() && live.results.values.all { it.results.isEmpty() }) {
            item { Text("Nothing found.", modifier = Modifier.padding(16.dp)) }
        }
    }
}

private fun rankedKey(r: RankedResult): String = when {
    r.person != null -> "person-${r.person.id}"
    r.chat != null -> "chat-${r.chat.id}"
    else -> "msg-${r.message?.ref}"
}

/** The label of a message result's content type, or null for plain text. */
private fun typeLabel(type: String): String? = when (type) {
    "media" -> "Photo or video"
    "file" -> "File"
    "audio" -> "Audio"
    "location" -> "Location"
    "link" -> "Link"
    "event" -> "Event"
    "call" -> "Call"
    else -> null
}

/** A message, file, media, location, link, event or call result: sender, conversation and snippet. */
@Composable
private fun MessageResultRow(r: RankedResult, onOpen: (Item) -> Unit) {
    val hit = r.message ?: return
    val item = hit.item
    Column(Modifier.fillMaxWidth().clickable(enabled = item != null) { item?.let(onOpen) }.padding(12.dp)) {
        val sender = item?.senderName?.ifBlank { null } ?: if (item?.fromMe == true) "You" else ""
        val head = listOf(sender, r.conversationTitle).filter { it.isNotBlank() }.distinct().joinToString(" · ")
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(head, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false))
            typeLabel(r.type)?.let {
                Spacer(Modifier.width(6.dp))
                Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
            }
        }
        Text(hit.snippet.ifBlank { hit.text }, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** The People section: each person with how they are known and where they can be reached. */
fun LazyListScope.peopleSection(api: Api, people: List<PeopleRow>, onOpenPerson: (Long) -> Unit, onOpenChannel: (Long, String) -> Unit) {
    if (people.isEmpty()) return
    item { SectionLabel("People") }
    items(people, key = { "person-${it.id}" }) { p ->
        PeopleResultRow(api, p, onOpenPerson, onOpenChannel)
        HorizontalDivider(thickness = 0.5.dp)
    }
}

/** A person row that opens its reachable channels: Open an existing chat, or Message on a network. */
@Composable
fun PeopleResultRow(api: Api, p: PeopleRow, onOpenPerson: (Long) -> Unit, onOpenChannel: (Long, String) -> Unit) {
    var open by remember(p.id) { mutableStateOf(false) }
    var detail by remember(p.id) { mutableStateOf<PersonDetail?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(open) {
        if (open && detail == null) detail = try { api.person(p.id) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; null }
    }
    Column {
        Row(Modifier.fillMaxWidth().clickable { open = !open }.padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically) {
            Avatar(p.displayName, p.reach.firstOrNull() ?: "", p.avatar, api, size = 40)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    NetworkBadges(p.reach)
                    if (p.known.isNotBlank()) {
                        if (p.reach.isNotEmpty()) Spacer(Modifier.width(6.dp))
                        Text(p.known, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            if (p.suggestions > 0) Text("${p.suggestions} suggested", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
        }
        if (open) {
            val d = detail
            Column(Modifier.fillMaxWidth().padding(start = 64.dp, end = 12.dp, bottom = 8.dp)) {
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
                if (d == null) Text("Loading…", style = MaterialTheme.typography.bodySmall)
                else {
                    for (c in d.channels) {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                            NetworkIcon(c.network, 16)
                            Text("  ${networkLabel(c.network)}", modifier = Modifier.weight(1f))
                            OutlinedButton(onClick = { onOpenChannel(c.id, c.title) }) { Text("Open") }
                        }
                    }
                    for (o in d.newChats) {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                            NetworkIcon(o.network, 16)
                            Column(Modifier.weight(1f).padding(start = 8.dp)) {
                                Text("${networkLabel(o.network)} · no conversation yet")
                                Text(if (o.available) o.known.ifBlank { o.handle } else o.reason, style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            // Nothing is started before this tap (views.md "New conversation").
                            if (o.available) Button(enabled = !busy, onClick = {
                                busy = true
                                scope.launch {
                                    try { onOpenChannel(api.startChat(o.identityId, o.accountId).id, d.displayName) }
                                    catch (e: Exception) { e.rethrowCancellation(); error = e.message } finally { busy = false }
                                }
                            }) { Text(if (busy) "Starting…" else "Message") }
                        }
                    }
                    TextButton(onClick = { onOpenPerson(p.id) }) { Text("View contact") }
                }
            }
        }
    }
}

/** "More on <network>": each account's live results, a spinner while it searches, its limits. */
fun LazyListScope.liveSections(
    api: Api,
    live: LiveSearchState,
    local: List<PeopleRow>,
    onOpenChannel: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onAddTo: (Long) -> Unit,
) {
    val shown = local.flatMap { p -> p.identities.map { it.id } }.toSet()
    val accounts = (live.pending.keys + live.results.keys).distinct().sorted()
    for (acc in accounts) {
        val r = live.results[acc]
        val network = r?.network ?: live.pending[acc]?.network ?: ""
        val hits = r?.results.orEmpty().filter { it.identityId !in shown }
        val quiet = r != null && r.state == "done" && hits.isEmpty()
        if (quiet) continue
        item(key = "live-head-$acc") {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(end = 12.dp)) {
                SectionLabel("More on ${networkLabel(network)}")
                if (r == null) CircularProgressIndicator(Modifier.size(14.dp).padding(top = 8.dp), strokeWidth = 2.dp)
            }
        }
        if (r != null && r.state != "done") item(key = "live-state-$acc") {
            LiveLimitRow(api, live, r, onDone = { res -> live.results[acc] = res })
        }
        items(hits, key = { "live-$acc-${it.identityId}" }) { h ->
            LiveHitRow(api, h, onOpenChannel, onOpenPerson, onAddTo)
            HorizontalDivider(thickness = 0.5.dp)
        }
    }
}

@Composable
private fun LiveLimitRow(api: Api, live: LiveSearchState, r: LiveResult, onDone: (LiveResult) -> Unit) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
        when (r.state) {
            "backoff" -> Text("${networkLabel(r.network)} asked us to slow down; try again later.", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            "error" -> Text("Couldn't search ${networkLabel(r.network)}: ${r.error}", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error, maxLines = 2, overflow = TextOverflow.Ellipsis)
            else -> TextButton(enabled = !busy, onClick = {
                busy = true
                scope.launch {
                    try { onDone(api.searchNetwork(live.searchId, r.accountId, live.query)) }
                    catch (e: Exception) { e.rethrowCancellation() } finally { busy = false }
                }
            }) { Text("Search ${networkLabel(r.network)} for \"${live.query}\"") }
        }
    }
}

/** One live result: Message starts a chat after the tap; Add to… links it into another person. */
@Composable
private fun LiveHitRow(api: Api, h: LiveHit, onOpenChannel: (Long, String) -> Unit, onOpenPerson: (Long) -> Unit, onAddTo: (Long) -> Unit) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Avatar(h.name, h.network, "", api, size = 36)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f).clickable(enabled = h.personId != 0L) {
                scope.launch {
                    try { api.useSearchResult(h.accountId, h.userId) } catch (e: Exception) { e.rethrowCancellation() }
                    onOpenPerson(h.personId)
                }
            }) {
                Text(h.name.ifBlank { h.handle.ifBlank { "Unknown" } }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(listOf(networkLabel(h.network), h.handle).filter { it.isNotBlank() }.joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            TextButton(enabled = !busy && h.personId != 0L, onClick = {
                scope.launch {
                    try { api.useSearchResult(h.accountId, h.userId) } catch (e: Exception) { e.rethrowCancellation() }
                    onAddTo(h.personId)
                }
            }) { Text("Add to…") }
            Button(enabled = !busy, onClick = {
                busy = true
                scope.launch {
                    try {
                        api.useSearchResult(h.accountId, h.userId)
                        onOpenChannel(api.startChat(h.identityId, h.accountId).id, h.name)
                    } catch (e: Exception) { e.rethrowCancellation(); error = e.message } finally { busy = false }
                }
            }) { Text(if (busy) "Starting…" else "Message") }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
    }
}

/**
 * Live network results for the Merge and Edit screens (people.md "Merge contacts"): tapping one
 * stores it as a used identity and hands its person to [onPick], which checks it.
 */
fun LazyListScope.livePickSections(api: Api, live: LiveSearchState, shownPersons: Set<Long>, onPick: (PersonSummary) -> Unit) {
    val accounts = (live.pending.keys + live.results.keys).distinct().sorted()
    for (acc in accounts) {
        val r = live.results[acc]
        val hits = r?.results.orEmpty().filter { it.personId != 0L && it.personId !in shownPersons }
        if (r != null && hits.isEmpty()) continue
        val network = r?.network ?: live.pending[acc]?.network ?: ""
        item(key = "pick-head-$acc") { SectionLabel("More on ${networkLabel(network)}") }
        items(hits, key = { "pick-$acc-${it.identityId}" }) { h ->
            val scope = rememberCoroutineScope()
            Row(Modifier.fillMaxWidth().clickable {
                scope.launch {
                    try {
                        api.useSearchResult(h.accountId, h.userId)
                        onPick(api.person(h.personId).let { d -> PersonSummary(d.id, d.displayName, d.avatar, d.isSelf, d.networks, d.identities) })
                    } catch (e: Exception) { e.rethrowCancellation() }
                }
            }.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Avatar(h.name, h.network, "", api, size = 36)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(h.name.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text("${networkLabel(h.network)} · found by search", style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Text("Add", color = MaterialTheme.colorScheme.primary)
            }
            HorizontalDivider(thickness = 0.5.dp)
        }
    }
}

private val originOrder = listOf("chat", "card", "directory", "email", "lookup", "search")

/** How an identity is known, in plain words (directory.md "Provenance"); mirrors the core's SourceText. */
fun provenanceText(sources: List<IdentitySource>, network: String): String? {
    val s = sources.minByOrNull { originOrder.indexOf(it.origin).let { i -> if (i < 0) 99 else i } } ?: return null
    val name = networkLabel(network)
    return when (s.origin) {
        "chat" -> "Chatted on $name"
        "card" -> "In your contacts"
        "email" -> if (s.uses > 1) "You emailed them ${s.uses} times" else "You emailed them"
        "lookup" -> "Looked up by you"
        "search" -> "Found by search"
        "directory" -> when (s.relation) {
            "connection" -> "In your $name connections"
            "friend" -> "$name friend"
            "member" -> "Member of your $name workspace"
            else -> "In your $name contacts"
        }
        else -> null
    }
}

suspend fun Api.refreshPerson(personId: Long) {
    client.call("directory.refresh_person", buildJsonObject { put("person_id", personId) })
}

/**
 * The contact profile's directory part (views.md "Contact profile"): networks with no conversation
 * yet, each with how the person is known there and Message, after the tap only.
 */
@Composable
fun ProfileReachableChannels(api: Api, p: PersonDetail, onOpenChannel: (Long, String) -> Unit) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(p.id) { try { api.refreshPerson(p.id) } catch (e: Exception) { e.rethrowCancellation() } }
    val open = p.newChats.filter { it.available }
    if (open.isEmpty()) return
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp)) {
        SectionLabel("No conversation yet")
        for (o in open) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                NetworkIcon(o.network, 18)
                Column(Modifier.weight(1f).padding(start = 10.dp)) {
                    Text("${networkLabel(o.network)} · no conversation yet")
                    Text(o.known.ifBlank { o.handle }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Button(enabled = !busy, onClick = {
                    busy = true
                    scope.launch {
                        try { onOpenChannel(api.startChat(o.identityId, o.accountId).id, p.displayName) }
                        catch (e: Exception) { e.rethrowCancellation(); error = e.message } finally { busy = false }
                    }
                }) { Text(if (busy) "Starting…" else "Message") }
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
    }
}
