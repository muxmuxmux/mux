package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

/**
 * The sections of Settings (views.md "Settings"). A section with a [screen] is that existing screen;
 * the others are a page of rows built here.
 */
enum class SettingsSection(val title: String, val summary: String, val screen: Screen? = null) {
    Accounts("Accounts", "Networks and their accounts, and anything that needs fixing", Screen.Accounts),
    Profiles("Profiles", "Work, Personal and other slices of the hub", Screen.Profiles),
    People("People", "Everyone you know, merge suggestions and merging", Screen.People),
    Contacts("Contacts", "Phone contacts, each account's contact list and live search"),
    Labels("Labels", "Create, rename and recolour labels", Screen.Labels),
    Notifications("Notifications", "Networks, profiles, quiet hours and event reminders"),
    Messaging("Messaging", "Scheduled messages, blasts and drafts"),
    Language("Language", "Voice transcription and translation", Screen.VoiceSettings),
    Appearance("Appearance", "Colour network icons"),
    Privacy("Privacy", "Incognito and remote images"),
    Graph("Graph", "Today, Places and what Graph may read", Screen.GraphSettings),
    Storage("Storage and diagnostics", "Logs and the debug level"),
    About("About", "Version, licences and source code"),
}

/** Where a Settings page's rows lead; the app wires each to its screen. */
class SettingsNav(
    val open: (Screen) -> Unit,
    /** Opens the hub on the rail's Drafts entry (views.md "Drafts"). */
    val openDrafts: () -> Unit,
)

/**
 * Settings (views.md "Settings"): a list of sections on a phone, side tabs with the section beside
 * them on a wide window. [embed] draws an existing screen inside the wide layout.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    api: Api,
    nav: SettingsNav,
    onBack: () -> Unit,
    embed: @Composable (Screen) -> Unit,
) {
    var suggestions by remember { mutableStateOf(0) }
    LaunchedEffect(api) {
        suggestions = try { api.suggestions().size + api.groupSuggestions().size } catch (e: Exception) { e.rethrowCancellation(); 0 }
    }
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val wide = maxWidth >= 600.dp
        var selected by remember { mutableStateOf(SettingsSection.Accounts) }
        if (!wide) {
            Scaffold(topBar = {
                TopAppBar(title = { Text("Settings") }, navigationIcon = { BackButton(onBack) })
            }) { padding ->
                Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState())) {
                    for (s in SettingsSection.entries) {
                        SectionRow(s, s == SettingsSection.People && suggestions > 0, suggestions, false) {
                            nav.open(s.screen ?: Screen.SettingsPage(s))
                        }
                    }
                }
            }
        } else {
            Row(Modifier.fillMaxSize()) {
                Column(Modifier.width(260.dp).fillMaxHeight().background(MaterialTheme.colorScheme.surfaceContainer)) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(4.dp)) {
                        BackButton(onBack)
                        Text("Settings", style = MaterialTheme.typography.titleLarge)
                    }
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        for (s in SettingsSection.entries) {
                            SectionRow(s, s == SettingsSection.People && suggestions > 0, suggestions, s == selected) { selected = s }
                        }
                    }
                }
                VerticalDivider()
                Box(Modifier.weight(1f).fillMaxHeight()) {
                    val screen = selected.screen
                    androidx.compose.runtime.key(selected) {
                        if (screen != null) embed(screen) else SettingsPage(api, selected, nav, onBack = onBack, showBack = false)
                    }
                }
            }
        }
    }
}

@Composable
private fun BackButton(onBack: () -> Unit) {
    IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) }
}

@Composable
private fun SectionRow(s: SettingsSection, badge: Boolean, count: Int, selected: Boolean, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth()
            .background(if (selected) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface.copy(alpha = 0f))
            .clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp),
    ) {
        Text(if (badge) "${s.title} · $count suggestions" else s.title, fontWeight = FontWeight.Medium)
        Text(s.summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** One row of a Settings page: a title, a line under it, and where it leads. */
@Composable
private fun PageRow(title: String, summary: String = "", onClick: (() -> Unit)? = null, trailing: @Composable (() -> Unit)? = null) {
    Row(
        Modifier.fillMaxWidth().let { if (onClick != null) it.clickable(onClick = onClick) else it }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(title)
            if (summary.isNotBlank()) {
                Text(summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        trailing?.invoke()
    }
}

/** A Settings section that is not a single existing screen (views.md "Sections"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsPage(api: Api, section: SettingsSection, nav: SettingsNav, onBack: () -> Unit, showBack: Boolean = true) {
    Scaffold(topBar = {
        TopAppBar(title = { Text(section.title) }, navigationIcon = { if (showBack) BackButton(onBack) })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState())) {
            when (section) {
                SettingsSection.Notifications -> {
                    PageRow("Networks and accounts", "Each network's and account's notifications, on the Accounts page",
                        onClick = { nav.open(Screen.Accounts) })
                    PageRow("Profiles and quiet hours", "Each profile's notifications, schedule and quiet hours",
                        onClick = { nav.open(Screen.Profiles) })
                    PageRow("Event reminders", "In the calendar account's settings, on the Accounts page",
                        onClick = { nav.open(Screen.Accounts) })
                    // One-time codes (views.md "One-time codes").
                    IncognitoSync(api)
                    val scope = rememberCoroutineScope()
                    val p = IncognitoState.privacy
                    fun setCodes(codes: Boolean? = null, autoCopy: Boolean? = null) {
                        scope.launch {
                            try { IncognitoState.privacy = api.setPrivacy(otpCodes = codes, otpAutoCopy = autoCopy) } catch (e: Exception) { e.rethrowCancellation() }
                        }
                    }
                    PageRow("One-time codes", "Verification codes from texts, emails and chats, with a Copy button", trailing = {
                        Switch(checked = p.otpCodes, onCheckedChange = { setCodes(codes = it) })
                    })
                    PageRow("Copy codes automatically", if (p.otpCodes) "Only while the phone is unlocked; the copy is marked sensitive"
                        else "Turn on One-time codes first", trailing = {
                        Switch(checked = p.otpAutoCopy && p.otpCodes, enabled = p.otpCodes, onCheckedChange = { setCodes(autoCopy = it) })
                    })
                }
                SettingsSection.Contacts -> {
                    // views.md "Contact settings": phone contacts, live search and each account's directory.
                    Column(Modifier.padding(vertical = 6.dp)) {
                        PhoneContactsCard()
                        Box(Modifier.padding(horizontal = 12.dp)) { ContactDirectoriesCard(api) }
                    }
                }
                SettingsSection.Messaging -> {
                    var drafts by remember { mutableStateOf<Int?>(null) }
                    LaunchedEffect(api) {
                        drafts = try { api.threads(HubFilter(hasDraft = true)).size } catch (e: Exception) { e.rethrowCancellation(); null }
                    }
                    PageRow("Scheduled", "Messages waiting to be sent later", onClick = { nav.open(Screen.Scheduled) })
                    PageRow("Blasts", "One message to many people, each sent separately", onClick = { nav.open(Screen.Blasts) })
                    PageRow("Drafts", when (drafts) {
                        null -> "Unsent text is kept as a draft until it is sent"
                        0 -> "No drafts. Unsent text is kept as a draft until it is sent"
                        1 -> "1 thread has a draft"
                        else -> "$drafts threads have a draft"
                    }, onClick = if ((drafts ?: 0) > 0) nav.openDrafts else null)
                }
                SettingsSection.Appearance -> {
                    val scope = rememberCoroutineScope()
                    // One switch between the colour and one-colour network icons (views.md "Network branding").
                    PageRow("Colour network icons", if (NetworkLogos.colour) "Each network's mark in white on its brand colour"
                        else "Each network's mark in the text colour", trailing = {
                        Switch(checked = NetworkLogos.colour, onCheckedChange = { want -> scope.launch { NetworkLogos.set(api, want) } })
                    })
                }
                SettingsSection.Privacy -> {
                    IncognitoSync(api)
                    val scope = rememberCoroutineScope()
                    // The Incognito page (views.md "Incognito"): receipt mode, typing, per network.
                    IncognitoSettingsDialog(api)
                    PageRow("Incognito", if (IncognitoState.privacy.chosenMode == "manual") "Manual read: chats stay unread until Mark as read"
                        else "No read receipts or typing. WhatsApp still marks read when you send.", onClick = { IncognitoState.pageOpen = true }, trailing = {
                        Switch(checked = IncognitoState.on, onCheckedChange = { want ->
                            scope.launch { try { IncognitoState.privacy = api.setPrivacy(incognito = want) } catch (e: Exception) { e.rethrowCancellation() } }
                        })
                    })
                    PageRow("Remote images", "Blocked in emails until you allow them for a sender, from the email itself")
                    PageRow("Bitchat", "Its nickname and identity are in the Bitchat account's settings, on Accounts", onClick = { nav.open(Screen.Accounts) })
                    PageRow("LocalSend", "Its name and visibility to nearby devices are in the LocalSend account's settings, on Accounts", onClick = { nav.open(Screen.Accounts) })
                }
                SettingsSection.Storage -> {
                    PageRow("Logs", "What the app and each network did, with the debug level", onClick = { nav.open(Screen.Logs) })
                }
                SettingsSection.About -> AboutRows(
                    onLicence = { nav.open(Screen.LicenceText(-1)) },
                    onOpenSource = { nav.open(Screen.Licences) },
                ) { title, summary, onClick -> PageRow(title, summary, onClick = onClick) }
                else -> {
                    // Sections with their own screen never open this page.
                    section.screen?.let { PageRow(section.title, section.summary, onClick = { nav.open(it) }) }
                }
            }
        }
    }
}

/**
 * The People directory's top line while merge suggestions are open (views.md "People directory"):
 * how many, opening the Suggestions list.
 */
@Composable
fun SuggestionsLine(api: Api, onOpen: () -> Unit) {
    var count by remember { mutableStateOf(0) }
    LaunchedEffect(api) {
        suspend fun load() { count = try { api.suggestions().size + api.groupSuggestions().size } catch (e: Exception) { e.rethrowCancellation(); count } }
        load()
        api.client.events.collect { if (it.isPeopleEvent()) load() }
    }
    if (count == 0) return
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onOpen).background(MaterialTheme.colorScheme.secondaryContainer)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(if (count == 1) "1 suggested merge" else "$count suggested merges", fontWeight = FontWeight.Medium,
            color = MaterialTheme.colorScheme.onSecondaryContainer, modifier = Modifier.weight(1f))
        Text("Review", color = MaterialTheme.colorScheme.primary)
    }
}
