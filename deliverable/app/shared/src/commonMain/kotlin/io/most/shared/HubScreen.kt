package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/**
 * The hub list: one row per thread (views.md). Person rows merge all of a person's 1:1 channels;
 * pinned rows come first in the user's order, the rest by last activity.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HubScreen(
    api: Api,
    onOpenThread: (Thread) -> Unit,
    onOpenConversation: (Conversation) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onAccounts: () -> Unit,
    onMerge: () -> Unit,
    onSuggestions: () -> Unit,
) {
    var threads by remember { mutableStateOf<List<Thread>?>(null) }
    var accounts by remember { mutableStateOf<List<Account>>(emptyList()) }
    var suggestionCount by remember { mutableStateOf(0) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by remember { mutableStateOf("") }
    var hits by remember { mutableStateOf<List<SearchHit>>(emptyList()) }
    var peopleHits by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    var filter by remember { mutableStateOf(HubFilter()) }
    val scope = rememberCoroutineScope()
    val refresh = remember { Channel<Unit>(CONFLATED) }

    LaunchedEffect(api, filter) {
        launch {
            api.client.events.collect { evt -> if (evt.type() in HubEvents) refresh.trySend(Unit) }
        }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            try {
                threads = api.threads(filter)
                accounts = api.accounts()
                suggestionCount = api.suggestions().size
                error = null
            } catch (e: Exception) {
                error = e.message
            }
            delay(500) // at most two refreshes a second while history is syncing
        }
    }
    LaunchedEffect(query) {
        if (query.isBlank()) {
            hits = emptyList(); peopleHits = emptyList(); return@LaunchedEffect
        }
        delay(250)
        peopleHits = try { api.searchPeople(query, limit = 8).filter { !it.isSelf } } catch (e: Exception) { emptyList() }
        hits = try { api.search(query) } catch (e: Exception) { emptyList() }
    }

    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); refresh.trySend(Unit) } catch (e: Exception) { error = e.message }
        }
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text("most") }, actions = {
            TextButton(onClick = onMerge) { Text("Merge") }
            if (suggestionCount > 0) TextButton(onClick = onSuggestions) { Text("Suggestions ($suggestionCount)") }
            TextButton(onClick = onAccounts) { Text("Accounts") }
        })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            BackgroundHealthCard()
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text("Search") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            )
            if (query.isBlank()) HubFilters(filter, accounts.map { it.network }.distinct().sorted()) { filter = it }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            val list = threads
            when {
                query.isNotBlank() -> SearchResults(api, peopleHits, hits, onOpenPerson, onOpenConversation)
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() && filter == HubFilter() -> EmptyHub(accounts, onAccounts)
                list.isEmpty() -> Text("Nothing matches these filters.", modifier = Modifier.padding(16.dp))
                else -> {
                    val pinnedIds = list.filter { it.pinned }.map { it.id }
                    LazyColumn(Modifier.fillMaxSize()) {
                        items(list, key = { it.id }) { thread ->
                            ThreadRow(
                                thread, api,
                                onClick = { onOpenThread(thread) },
                                onPin = { act { api.pin(thread.id) } },
                                onUnpin = { act { api.unpin(thread.id) } },
                                onMove = { delta ->
                                    val i = pinnedIds.indexOf(thread.id)
                                    val j = i + delta
                                    if (i >= 0 && j in pinnedIds.indices) {
                                        val order = pinnedIds.toMutableList()
                                        order[i] = order[j].also { order[j] = order[i] }
                                        act { api.reorderPins(order) }
                                    }
                                },
                                canMoveUp = pinnedIds.indexOf(thread.id) > 0,
                                canMoveDown = pinnedIds.indexOf(thread.id).let { it >= 0 && it < pinnedIds.lastIndex },
                            )
                            HorizontalDivider(thickness = 0.5.dp)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun HubFilters(filter: HubFilter, networks: List<String>, onChange: (HubFilter) -> Unit) {
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        val kinds = listOf("person" to "People", "group" to "Groups", "standalone" to "Other")
        FilterChip(selected = filter.kinds.isEmpty(), onClick = { onChange(filter.copy(kinds = emptyList())) }, label = { Text("All") })
        for ((kind, label) in kinds) {
            FilterChip(selected = kind in filter.kinds, label = { Text(label) }, onClick = {
                onChange(filter.copy(kinds = if (kind in filter.kinds) filter.kinds - kind else listOf(kind)))
            })
        }
        FilterChip(selected = filter.unreadOnly, onClick = { onChange(filter.copy(unreadOnly = !filter.unreadOnly)) }, label = { Text("Unread") })
        if (networks.size > 1) {
            for (n in networks) {
                FilterChip(selected = n in filter.networks, label = { Text(networkLabel(n)) }, onClick = {
                    onChange(filter.copy(networks = if (n in filter.networks) filter.networks - n else filter.networks + n))
                })
            }
        }
    }
}

@Composable
private fun EmptyHub(accounts: List<Account>, onAccounts: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        if (accounts.isEmpty()) {
            Text("No accounts yet", style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.height(8.dp))
            Text("Log in to WhatsApp or Telegram to see your chats here.")
            Spacer(Modifier.height(16.dp))
            TextButton(onClick = onAccounts) { Text("Add an account") }
        } else {
            Text("Waiting for chats to sync…")
        }
    }
}

@Composable
private fun SearchResults(
    api: Api,
    people: List<PersonSummary>,
    hits: List<SearchHit>,
    onOpenPerson: (Long) -> Unit,
    onOpenConversation: (Conversation) -> Unit,
) {
    val scope = rememberCoroutineScope()
    LazyColumn(Modifier.fillMaxSize()) {
        if (people.isNotEmpty()) {
            item { SectionLabel("People") }
            items(people, key = { "person-${it.id}" }) { p ->
                PersonRow(p, api, onClick = { onOpenPerson(p.id) })
                HorizontalDivider(thickness = 0.5.dp)
            }
            item { SectionLabel("Messages") }
        }
        items(hits.filter { it.kind == "item" }, key = { "${it.kind}-${it.ref}" }) { hit ->
            val item = hit.item
            Column(Modifier.fillMaxWidth().clickable(enabled = item != null) {
                item?.let { scope.launch { api.conversation(it.conversationId)?.let(onOpenConversation) } }
            }.padding(12.dp)) {
                Text(item?.senderName?.ifBlank { null } ?: if (item?.fromMe == true) "You" else "", fontWeight = FontWeight.SemiBold)
                Text(hit.snippet.ifBlank { hit.text }, maxLines = 2, overflow = TextOverflow.Ellipsis)
                item?.let { Text(formatTime(it.ts, withTime = true), style = MaterialTheme.typography.labelSmall) }
            }
            HorizontalDivider(thickness = 0.5.dp)
        }
    }
}

@Composable
fun SectionLabel(text: String) {
    Text(text, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(start = 12.dp, top = 12.dp, bottom = 4.dp))
}

/** The networks a row spans, as coloured labels. */
@Composable
fun NetworkBadges(networks: List<String>) {
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        for (n in networks) {
            Text(networkLabel(n), style = MaterialTheme.typography.labelSmall, color = networkColor(n))
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ThreadRow(
    thread: Thread,
    api: Api,
    onClick: () -> Unit,
    onPin: () -> Unit,
    onUnpin: () -> Unit,
    onMove: (Int) -> Unit,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
) {
    val title = thread.title.ifBlank { if (thread.kind == "person") "Unknown" else "Unnamed chat" }
    var menu by remember { mutableStateOf(false) }
    Box {
        Row(
            Modifier.fillMaxWidth()
                .combinedClickable(onClick = onClick, onLongClick = { menu = true })
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Avatar(title, thread.previewNetwork.ifBlank { thread.networks.firstOrNull() ?: "" }, thread.avatar, api)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(title, fontWeight = if (thread.unreadCount > 0) FontWeight.Bold else FontWeight.Medium,
                        maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    if (thread.pinned) {
                        Text("Pinned ", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
                    }
                    Text(formatTime(thread.lastActivityTs), style = MaterialTheme.typography.labelSmall)
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    val prefix = when {
                        thread.previewFromMe -> "You: "
                        thread.kind != "person" && thread.previewSender.isNotBlank() -> "${thread.previewSender.substringBefore(' ')}: "
                        else -> ""
                    }
                    Text(prefix + thread.preview.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f))
                    if (thread.muted) Text(" muted", style = MaterialTheme.typography.labelSmall)
                    if (thread.unreadCount > 0) {
                        Spacer(Modifier.width(6.dp))
                        Box(Modifier.clip(CircleShape).background(MaterialTheme.colorScheme.primary).padding(horizontal = 7.dp, vertical = 2.dp)) {
                            Text("${thread.unreadCount}", color = Color.White, fontSize = 12.sp)
                        }
                    }
                }
                NetworkBadges(thread.networks)
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (thread.pinned) {
                DropdownMenuItem(text = { Text("Unpin") }, onClick = { menu = false; onUnpin() })
                if (canMoveUp) DropdownMenuItem(text = { Text("Move up") }, onClick = { menu = false; onMove(-1) })
                if (canMoveDown) DropdownMenuItem(text = { Text("Move down") }, onClick = { menu = false; onMove(1) })
            } else {
                DropdownMenuItem(text = { Text("Pin to top") }, onClick = { menu = false; onPin() })
            }
        }
    }
}

/** A person with their identities, for search results and the merge screens. */
@Composable
fun PersonRow(person: PersonSummary, api: Api, onClick: () -> Unit, trailing: @Composable (() -> Unit)? = null) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Avatar(person.displayName, person.networks.firstOrNull { !it.endsWith("contacts") } ?: person.networks.firstOrNull() ?: "", person.avatar, api, size = 40)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(person.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                person.identities.joinToString(" · ") { "${networkLabel(it.network)} ${it.displayName.ifBlank { it.handle }}" },
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2, overflow = TextOverflow.Ellipsis,
            )
        }
        trailing?.invoke()
    }
}
