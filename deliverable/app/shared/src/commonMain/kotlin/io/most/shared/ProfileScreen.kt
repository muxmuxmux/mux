package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

/**
 * One row of the contact profile: the identities of one network that are the same account. A
 * WhatsApp phone JID and the LID paired with it share a phone key, so they are one row (views.md).
 */
data class IdentityRow(val network: String, val identities: List<IdentityInfo>) {
    val name: String get() = identities.firstNotNullOfOrNull { it.displayName.ifBlank { null } } ?: handles.firstOrNull() ?: ""
    val handles: List<String> get() = identities.flatMap { it.phones + it.emails }.distinct()
        .ifEmpty { identities.map { it.nativeId.removePrefix("lid-") }.take(1) }
}

/** Groups a person's identities per network, joining identities on one network that share a phone. */
fun identityRows(all: List<IdentityInfo>): List<IdentityRow> {
    // The address books first, then every network in NetworkSpecs' order.
    val order = listOf("androidcontacts", "maccontacts") + NetworkSpecs.map { it.id }
    val out = mutableListOf<IdentityRow>()
    for ((network, idents) in all.groupBy { it.network }) {
        val rows = mutableListOf<MutableList<IdentityInfo>>()
        for (ii in idents) {
            val joined = rows.filter { row -> row.any { o -> o.phones.any { it in ii.phones } } }
            if (joined.isEmpty()) rows += mutableListOf(ii)
            else {
                val first = joined.first()
                first += ii
                for (other in joined.drop(1)) { first += other; rows.remove(other) }
            }
        }
        rows.forEach { out += IdentityRow(network, it) }
    }
    return out.sortedBy { r -> order.indexOf(r.network).let { if (it < 0) order.size else it } }
}

/** The plain-language link of a row: manual wins over contact cards, which win over automatic. */
private fun rowLinkLabel(all: List<IdentityInfo>, row: IdentityRow): String? {
    if (identityRows(all).size <= 1) return null
    val labels = row.identities.mapNotNull { ident -> linkLabel(all.filter { o -> o.id == ident.id || row.identities.none { it.id == o.id } }, ident) }
    return labels.firstOrNull { it == "Linked by you" } ?: labels.firstOrNull { it.endsWith("in your contacts") || it == "In your contacts" || it == "Linked by a contact card" } ?: labels.firstOrNull()
}

/** The contact profile (views.md): identities per network, merge, split, rename, pin, shared groups. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProfileScreen(
    api: Api,
    personId: Long,
    onBack: () -> Unit,
    onMessage: (Long) -> Unit,
    onAllActivity: (Long) -> Unit,
    onEdit: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    /** Opens Connect in share mode with this person's codes (views.md "Connect"). */
    onShare: ((Long) -> Unit)? = null,
    /** Opens another person's profile, from Graph's Connections (graph.md "On the profile"). */
    onOpenProfile: (Long) -> Unit = {},
    /** Opens Graph's map at a city, from About's On the map (graph.md "Map"). */
    onOpenMap: (String) -> Unit = {},
) {
    var person by remember { mutableStateOf<PersonDetail?>(null) }
    var groups by remember { mutableStateOf<List<Conversation>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var gone by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf(false) }
    // The person's email addresses, for the default send channel's Change menu.
    var emails by remember { mutableStateOf<List<EmailAddressOption>>(emptyList()) }
    var defaultMenu by remember { mutableStateOf(false) }
    var choosingPhoto by remember { mutableStateOf(false) }
    var overflow by remember { mutableStateOf(false) }
    // A row's ⋮ menu (This address is mine), by the row's index.
    var rowMenu by remember { mutableStateOf<Int?>(null) }
    val scope = rememberCoroutineScope()

    suspend fun load() {
        person = try { api.person(personId) } catch (e: CoreError) { gone = true; return }
        groups = try { api.personGroups(personId) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        emails = try { api.emailAddresses(personId) } catch (e: Exception) { e.rethrowCancellation(); emails }
    }
    LaunchedEffect(personId) {
        load()
        api.client.events.collect { if (it.isPeopleEvent()) load() }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; load() } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    if (gone) {
        LaunchedEffect(Unit) { onBack() }
        return
    }
    val p = person
    Scaffold(topBar = {
        TopAppBar(
            title = { Text("Contact") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                // This is me and This isn't me (people.md "Marking yourself"), from the menu model.
                val shown = person
                if (shown != null) Box {
                    IconButton(onClick = { overflow = true }) { Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp)) }
                    DropdownMenu(expanded = overflow, onDismissRequest = { overflow = false }) {
                        for (item in profileSelfMenuItems(shown)) {
                            val action = item.action
                            DropdownMenuItem(text = { Text(item.label) }, enabled = action != null,
                                onClick = { overflow = false; if (action != null) act { api.runProfileMenuAction(action) } })
                        }
                    }
                }
            },
        )
    }) { padding ->
        if (p == null) {
            Text("Loading…", modifier = Modifier.padding(padding).padding(16.dp))
            return@Scaffold
        }
        val rows = identityRows(p.identities)
        // Graph's stories and statuses (graph.md "Stories and statuses"): a ring on the picture and a strip.
        val stories = rememberPersonStories(api, p.id)
        var storyAt by remember { mutableStateOf<Int?>(null) }
        storyAt?.let { i -> StoryViewer(api, p.displayName, stories, i, onDismiss = { storyAt = null }) }
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    // Tapping the picture opens Choose photo (views.md "Contact profile").
                    Box(Modifier.clip(CircleShape).clickable(onClickLabel = "Choose photo") { choosingPhoto = true }) {
                        Box(Modifier.storyRing(stories.isNotEmpty()).then(
                            if (stories.isNotEmpty()) Modifier.clickable { storyAt = 0 } else Modifier)) {
                            Box(contentAlignment = Alignment.BottomEnd) {
                                Avatar(p.displayName, "", p.avatar, api, size = 84)
                                // A logo from a Verified Mark Certificate (sender-logos.md "BIMI").
                                if (p.logoVerified) VerifiedBadge(24)
                            }
                        }
                    }
                    if (choosingPhoto) {
                        // The person's sender logos (views.md "Choose photo"): read at once, then the
                        // website icon is fetched while the picker is open.
                        var logoOptions by remember(p.id) { mutableStateOf<PersonLogoOptions?>(null) }
                        LaunchedEffect(p.id) {
                            logoOptions = try { api.personLogos(p.id, fetch = false) } catch (e: Exception) { e.rethrowCancellation(); null }
                            if (needsWebsiteIconFetch(logoOptions)) {
                                logoOptions = try { api.personLogos(p.id, fetch = true) } catch (e: Exception) {
                                    e.rethrowCancellation(); logoOptions?.let { it.copy(favicon = it.favicon?.copy(status = "none")) }
                                }
                            }
                        }
                        var googlePhotos by remember(p.id) { mutableStateOf<List<GPhotosLocalPhoto>>(emptyList()) }
                        LaunchedEffect(p.id) {
                            googlePhotos = try { api.gphotosAvatars(p.id) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
                        }
                        ChoosePhotoDialog(api, p.displayName, personPhotoCandidates(p.identities),
                            current = photoKey(p.photo, group = false), ownPhoto = p.photo?.blob.orEmpty(),
                            onPick = { key ->
                                val logo = logoKind(key)
                                if (logo != null) api.setPersonPhoto(p.id, logo = logo) else api.setPersonPhoto(p.id, identity = key)
                                load()
                            },
                            onOwn = { path -> api.setPersonPhoto(p.id, path = path); load() },
                            onDismiss = { choosingPhoto = false },
                            logoTiles = personLogoTiles(logoOptions), riskNote = showsWebsiteIconRisk(logoOptions),
                            googlePhotos = googlePhotos)
                    }
                    Spacer(Modifier.height(10.dp))
                    Text(p.displayName.ifBlank { "Unknown" }, style = MaterialTheme.typography.headlineSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (p.isSelf) {
                        Text("You · Settings › People & contacts › My addresses", style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Spacer(Modifier.height(12.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = { onMessage(p.id) }) { Text("Message") }
                        FilledTonalButton(onClick = { onAllActivity(p.id) }) { Text("All activity") }
                        OutlinedButton(onClick = { act { if (p.pinned) api.unpin(p.threadId) else api.pin(p.threadId) } }) {
                            Text(if (p.pinned) "Unpin" else "Pin")
                        }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) }
                // Graph's sections (graph.md "On the profile"); none of them shows while Graph is off.
                GraphStoriesStrip(api, stories) { storyAt = it }
                GraphAbout(api, p.id, onMap = onOpenMap)
                // Photos with <name> (google-photos.md "Photos with a person").
                GPhotosPersonStrip(api, p.id, p.displayName)
                GraphLifeEvents(api, p.id, onOpenConversation)
                GraphKeepRow(api, p.id)
                GraphConnectionsGraph(api, p.id, p.displayName, p.avatar, onOpenProfile)
                // The default send channel (views.md "Contact profile"): set only here.
                Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    val d = p.defaultChannel
                    val label = when {
                        d == null -> "Default send channel: last used"
                        d.address.isNotBlank() -> "Default send channel: Email · ${d.address}"
                        else -> p.channels.firstOrNull { it.id == d.conversationId }
                            ?.let { "Default send channel: " + networkWithAccount(LocalAccounts.current, it.network, it.accountId) }
                            ?: "Default send channel: last used"
                    }
                    Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                    val accounts = LocalAccounts.current
                    val targets = p.channels.filter { emails.isEmpty() || it.kind != "email_thread" }.map { ReplyTarget.Existing(it) } +
                        emails.map { ReplyTarget.Email(it) }
                    if (targets.isNotEmpty()) Box {
                        TextButton(onClick = { defaultMenu = true }) { Text("Change") }
                        DropdownMenu(expanded = defaultMenu, onDismissRequest = { defaultMenu = false }) {
                            for (t in targets) {
                                val name = when (t) {
                                    is ReplyTarget.Email -> "Email · ${t.option.address}"
                                    is ReplyTarget.Existing -> networkWithAccount(accounts, t.channel.network, t.channel.accountId) +
                                        if (p.channels.count { it.network == t.channel.network && it.accountId == t.channel.accountId } > 1 &&
                                            t.channel.title.isNotBlank()) " · ${t.channel.title}" else ""
                                    else -> ""
                                }
                                DropdownMenuItem(
                                    leadingIcon = { NetworkIcon(t.network, 18) },
                                    text = { Text(name + if (isDefault(d, t)) "  ✓" else "", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                    onClick = { defaultMenu = false; act { api.setDefaultChannel(p.id, t) } },
                                )
                            }
                        }
                    }
                    if (d != null) TextButton(onClick = { act { api.setDefaultChannel(p.id, null) } }) { Text("Clear default") }
                }
                RemoteImagesProfileRow(api, p.id)
                HorizontalDivider(Modifier.padding(top = 8.dp))
                SectionLabel("Identities")
            }
            items(rows.size) { i ->
                val row = rows[i]
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    NetworkIcon(row.network, 20)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(networkLabel(row.network), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(row.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(row.handles.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        rowLinkLabel(p.identities, row)?.let {
                            Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        // How the identity is known (directory.md "Provenance").
                        provenanceText(row.identities.flatMap { it.sources }, row.network)?.let {
                            Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    // This address is mine: only this row's identities become the user's own.
                    if (!p.isSelf) Box {
                        IconButton(onClick = { rowMenu = i }) {
                            Icon(Glyphs.More, contentDescription = "More for ${row.name}", modifier = Modifier.size(20.dp))
                        }
                        DropdownMenu(expanded = rowMenu == i, onDismissRequest = { rowMenu = null }) {
                            DropdownMenuItem(text = { Text("This address is mine") }, onClick = {
                                rowMenu = null; act { api.markSelf(identityIds = row.identities.map { it.id }) }
                            })
                        }
                    }
                }
            }
            item { ProfileReachableChannels(api, p, onOpenConversation) }
            item { TranslationSettingsSection(api, p.channels.map { it.id }) }
            item {
                Row(Modifier.padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    // Linking and unlinking happen on the Edit screen (views.md "Edit screen").
                    TextButton(onClick = { onEdit(p.id) }) { Text("Edit") }
                    TextButton(onClick = { renaming = true }) { Text("Rename") }
                    if (onShare != null) TextButton(onClick = { onShare(p.id) }) { Text("Share") }
                }
                HorizontalDivider()
                SectionLabel(if (groups.isEmpty()) "No shared groups" else "Shared groups")
            }
            items(groups, key = { "g${it.id}" }) { g ->
                Row(
                    Modifier.fillMaxWidth().clickable { onOpenConversation(g.id, g.title) }.padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Avatar(g.title, g.network, g.avatar, api, size = 36)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(g.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(networkLabel(g.network), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    FriendlyTime(g.lastActivityTs, style = MaterialTheme.typography.labelSmall)
                }
            }
        }
    }

    if (renaming && p != null) {
        var name by remember { mutableStateOf(p.displayName) }
        AlertDialog(
            onDismissRequest = { renaming = false },
            title = { Text("Rename") },
            text = { OutlinedTextField(value = name, onValueChange = { name = it }, singleLine = true, placeholder = { Text("Name") }) },
            confirmButton = { TextButton(onClick = { renaming = false; act { api.rename(p.id, name) } }) { Text("Save") } },
            dismissButton = {
                Row {
                    TextButton(onClick = { renaming = false; act { api.rename(p.id, "") } }) { Text("Automatic") }
                    TextButton(onClick = { renaming = false }) { Text("Cancel") }
                }
            },
        )
    }
}
