package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SmallFloatingActionButton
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
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** The pref that remembers the last picked chip (views.md "Connect"). */
private const val ConnectChipPref = "connect.chip"

/** A QR glyph: three finder squares and a few modules. */
val QrGlyph: ImageVector by lazy {
    ImageVector.Builder(name = "qr", defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f).apply {
        addPath(
            pathData = androidx.compose.ui.graphics.vector.addPathNodes(
                "M3,3h8v8H3zM5,5v4h4V5zM13,3h8v8h-8zM15,5v4h4V5zM3,13h8v8H3zM5,15v4h4v-4zM6,6h2v2H6zM16,6h2v2h-2zM6,16h2v2H6z" +
                    "M13,13h2v2h-2zM15,15h2v2h-2zM17,13h4v2h-4zM13,17h2v4h-2zM17,17h2v2h-2zM19,19h2v2h-2z",
            ),
            fill = androidx.compose.ui.graphics.SolidColor(Color.Black),
            pathFillType = androidx.compose.ui.graphics.PathFillType.EvenOdd,
        )
    }.build()
}

/** The hub's Connect button: floats at the bottom left while the search area is shown (views.md). */
@Composable
fun ConnectFab(onClick: () -> Unit, modifier: Modifier = Modifier) {
    SmallFloatingActionButton(onClick = onClick, modifier = modifier) {
        Icon(QrGlyph, contentDescription = "Connect: show and scan QR codes", modifier = Modifier.size(22.dp))
    }
}

private fun chipGlyph(network: String): ImageVector = when (network) {
    "all" -> Glyphs.Contact
    "phone" -> Glyphs.Contact
    "email" -> Glyphs.Mail
    else -> networkGlyph(network)
}

/** Draws a QR code with its quiet zone, dark on white whatever the theme. */
@Composable
fun QrImage(content: String, modifier: Modifier = Modifier) {
    val matrix = remember(content) { encodeQr(content) }
    Box(modifier.aspectRatio(1f).clip(RoundedCornerShape(12.dp)).background(Color.White), contentAlignment = Alignment.Center) {
        if (matrix == null) {
            Text("This code is too long to show", color = Color.Black, textAlign = TextAlign.Center, modifier = Modifier.padding(16.dp))
            return@Box
        }
        Canvas(Modifier.fillMaxSize()) {
            val quiet = 3
            val cells = matrix.size + 2 * quiet
            val cell = size.minDimension / cells
            for (y in 0 until matrix.size) for (x in 0 until matrix.size) {
                if (matrix[x, y]) drawRect(Color.Black, Offset((x + quiet) * cell, (y + quiet) * cell), Size(cell + 0.5f, cell + 0.5f))
            }
        }
    }
}

/**
 * Connect (views.md "Connect"): the back camera scanning at the top, the picked network's code at the
 * bottom with the network chips below it. With [sharePersonId] it shows that person's codes instead,
 * without scanning.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConnectScreen(
    api: Api,
    sharePersonId: Long? = null,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    val share = sharePersonId != null
    var codes by remember { mutableStateOf<List<QrCode>?>(null) }
    var title by remember { mutableStateOf(if (share) "Share" else "Connect") }
    // Whose codes these are: the person's name and picture, their chosen photo included.
    var ownerName by remember { mutableStateOf("") }
    var ownerAvatar by remember { mutableStateOf("") }
    var picked by remember { mutableStateOf<String?>(null) }
    var cameraNote by remember { mutableStateOf<String?>(null) }
    var scan by remember { mutableStateOf<Scanned?>(null) }
    var match by remember { mutableStateOf<ConnectMatch?>(null) }
    var targets by remember { mutableStateOf<List<MessageTarget>>(emptyList()) }
    var dismissed by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val openUrl = rememberUrlOpener { notice = it }

    LaunchedEffect(sharePersonId) {
        try {
            picked = api.prefs()[ConnectChipPref]?.ifBlank { null }
        } catch (e: Exception) { e.rethrowCancellation() }
        while (true) {
            try {
                if (sharePersonId != null) {
                    val p = api.person(sharePersonId)
                    title = "Share ${p.displayName.ifBlank { "contact" }}"
                    ownerName = p.displayName
                    ownerAvatar = p.avatar
                    codes = personQrCodes(p)
                    break
                }
                val self = api.connectSelf()
                ownerName = self.name
                ownerAvatar = self.avatar
                codes = selfQrCodes(self)
            } catch (e: Exception) {
                e.rethrowCancellation()
                notice = e.message
                if (codes == null) codes = emptyList()
            }
            // Bitchat's verification code carries a timestamp; a fresh one is signed every two minutes.
            delay(120_000)
        }
    }
    LaunchedEffect(dismissed) {
        if (dismissed != null) { delay(5_000); dismissed = null }
    }
    // A scan is looked up on the device only; nothing goes to a network until a tap.
    LaunchedEffect(scan) {
        val s = scan ?: return@LaunchedEffect
        match = null
        targets = emptyList()
        try { match = api.connectMatch(s) } catch (e: Exception) { e.rethrowCancellation() }
        try { targets = messageTargets(s, api.chatCapabilities()) } catch (e: Exception) { e.rethrowCancellation() }
    }
    fun close() {
        dismissed = scan?.raw
        scan = null
        match = null
    }
    fun pick(key: String) {
        picked = key
        scope.launch { try { if (!share) api.setPref(0, ConnectChipPref, key) } catch (e: Exception) { e.rethrowCancellation() } }
    }

    Scaffold(topBar = {
        TopAppBar(
            title = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
        )
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            Column(Modifier.fillMaxSize()) {
                if (!share) {
                    val note = cameraNote
                    if (note == null) {
                        Box(Modifier.weight(1f).fillMaxWidth().background(Color.Black)) {
                            QrScanner(Modifier.fillMaxSize(), paused = scan != null,
                                onCode = { raw -> if (scan == null && raw != dismissed) scan = parseScan(raw) },
                                onUnavailable = { cameraNote = it })
                            Text("Point the camera at any QR code", color = Color.White, style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.align(Alignment.BottomCenter).padding(8.dp)
                                    .background(Color.Black.copy(alpha = 0.5f), RoundedCornerShape(8.dp)).padding(horizontal = 8.dp, vertical = 4.dp))
                        }
                    } else {
                        Text(note, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.fillMaxWidth().padding(16.dp))
                    }
                }
                Column(Modifier.weight(1f).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                    val list = codes
                    when {
                        list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                        list.isEmpty() -> Text(
                            if (share) "No codes for this contact: they have no phone number, email or network profile link."
                            else "No codes yet. Log in to an account to show your code.",
                            textAlign = TextAlign.Center, modifier = Modifier.padding(24.dp))
                        else -> {
                            val code = list.firstOrNull { it.key == picked } ?: list.first()
                            if (ownerName.isNotBlank() || ownerAvatar.isNotBlank()) {
                                Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
                                    Avatar(ownerName, "", ownerAvatar, api, size = 40)
                                    Spacer(Modifier.width(10.dp))
                                    Text(ownerName.ifBlank { "You" }, style = MaterialTheme.typography.titleMedium,
                                        maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
                            BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                                contentAlignment = Alignment.Center) {
                                val side = minOf(maxWidth, maxHeight)
                                QrImage(code.content, Modifier.size(side))
                            }
                            Text(code.label, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
                            Text(code.handle, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(horizontal = 16.dp))
                            Row(
                                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 8.dp),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                for (c in list) {
                                    FilterChip(selected = c.key == code.key, onClick = { pick(c.key) },
                                        leadingIcon = { Icon(chipGlyph(c.network), contentDescription = null, modifier = Modifier.size(16.dp)) },
                                        label = { Text(if (c.network == "phone" || c.network == "email") c.handle else c.label, maxLines = 1) })
                                }
                            }
                        }
                    }
                    notice?.let {
                        Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                    }
                }
            }
            scan?.let { s ->
                ScanCard(s, match, targets, busy, api,
                    modifier = Modifier.align(Alignment.BottomCenter).padding(12.dp),
                    onOpenPerson = onOpenPerson,
                    onAdd = { adding = true },
                    onMessage = { t ->
                        busy = true
                        scope.launch {
                            try {
                                val conv = api.connectMessage(t)
                                close()
                                onOpenConversation(conv.id, conv.title)
                            } catch (e: Exception) {
                                e.rethrowCancellation(); notice = e.message
                            } finally { busy = false }
                        }
                    },
                    onOpen = { url -> openUrl(url) },
                    onClose = { close() })
            }
        }
    }
    val s = scan
    if (adding && s != null) {
        AddToContactDialog(api, s, match?.persons.orEmpty(), onDismiss = { adding = false }) { personId ->
            adding = false
            scope.launch {
                try {
                    val saved = api.connectSave(s, personId)
                    notice = null
                    close()
                    onOpenPerson(saved)
                } catch (e: Exception) { e.rethrowCancellation(); notice = e.message }
            }
        }
    }
}

/** The card a recognised scan opens (views.md "Connect"). */
@Composable
private fun ScanCard(
    s: Scanned,
    match: ConnectMatch?,
    targets: List<MessageTarget>,
    busy: Boolean,
    api: Api,
    modifier: Modifier,
    onOpenPerson: (Long) -> Unit,
    onAdd: () -> Unit,
    onMessage: (MessageTarget) -> Unit,
    onOpen: (String) -> Unit,
    onClose: () -> Unit,
) {
    Card(modifier.fillMaxWidth(), elevation = CardDefaults.cardElevation(defaultElevation = 6.dp)) {
        Column(Modifier.padding(16.dp).heightIn(max = 420.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(chipGlyph(s.network.ifBlank { if (s.kind == ScanKind.Contact) "all" else "" }), contentDescription = null, modifier = Modifier.size(22.dp))
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(s.networkName, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(s.title, style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
                IconButton(onClick = onClose) { Icon(Glyphs.Close, contentDescription = "Close", modifier = Modifier.size(20.dp)) }
            }
            val details = (s.phones + s.emails).filter { it != s.title }
            if (details.isNotEmpty()) Text(details.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
            match?.bitchat?.let { b ->
                Text(if (b.valid) "Verified Bitchat code · ${b.fingerprint.take(16)}…" else "This Bitchat code's signature doesn't check, or it has expired",
                    style = MaterialTheme.typography.bodySmall,
                    color = if (b.valid) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
            }
            for (p in match?.persons.orEmpty()) {
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onOpenPerson(p.id) }.padding(vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Avatar(p.displayName, p.networks.firstOrNull().orEmpty(), p.avatar, api, size = 32)
                    Spacer(Modifier.width(8.dp))
                    Text("Matches ${p.displayName.ifBlank { "a contact" }}", maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            Spacer(Modifier.height(8.dp))
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (s.savable) Button(onClick = onAdd, enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text("Add to contact…") }
                for (t in targets) {
                    FilledTonalButton(onClick = { onMessage(t) }, enabled = !busy, modifier = Modifier.fillMaxWidth()) {
                        Text("Message on ${networkLabel(t.network)}")
                    }
                }
                val link = s.link?.takeIf { it.startsWith("http") || it.startsWith("tg:") || it.startsWith("mailto:") || it.startsWith("tel:") }
                if (link != null) OutlinedButton(onClick = { onOpen(link) }, modifier = Modifier.fillMaxWidth()) { Text("Open link") }
                if (s.kind == ScanKind.Text) Text(s.raw, style = MaterialTheme.typography.bodySmall, maxLines = 6, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** Picks the person a scanned code joins, or none for a new contact. Saving makes no network call. */
@Composable
private fun AddToContactDialog(api: Api, s: Scanned, matches: List<PersonSummary>, onDismiss: () -> Unit, onPick: (Long) -> Unit) {
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf(matches) }
    LaunchedEffect(query) {
        if (query.isBlank()) { results = matches; return@LaunchedEffect }
        delay(200)
        results = try { api.searchPeople(query, limit = 20, contacts = true) } catch (e: Exception) { e.rethrowCancellation(); results }
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Add to contact") },
        text = {
            Column {
                OutlinedTextField(query, { query = it }, singleLine = true, placeholder = { Text("Search people") }, modifier = Modifier.fillMaxWidth())
                LazyColumn(Modifier.heightIn(max = 300.dp)) {
                    items(results, key = { it.id }) { p -> PersonRow(p, api, onClick = { onPick(p.id) }) }
                }
            }
        },
        confirmButton = { TextButton(onClick = { onPick(0L) }) { Text(if (s.name.isNotBlank()) "New contact: ${s.name}" else "New contact") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
