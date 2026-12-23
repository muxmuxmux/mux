package io.most.shared

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

internal val BrowserGlyph = glyph("browser") {
    stroked {
        moveTo(3f, 5f); lineTo(21f, 5f); lineTo(21f, 19f); lineTo(3f, 19f); close()
        moveTo(3f, 9f); lineTo(21f, 9f)
        moveTo(7f, 7f); lineTo(7.1f, 7f)
    }
}

@Composable
internal fun BrowserScreen(workspace: BrowserWorkspace, active: Boolean, onBack: () -> Unit, onShare: () -> Unit) {
    val tab = workspace.selected
    val page = tab?.page
    val canShare = active && !IncognitoState.on
    fun share() { if (canShare && workspace.shareSelected()) onShare() }
    LaunchedEffect(workspace, active) {
        if (active && workspace.tabs.isEmpty()) workspace.addTab()
    }
    PlatformBackHandler(enabled = active && page?.canBack == true) { tab?.engine?.back() }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(end = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Glyphs.Back, "Back to Mux") }
            Text("Browser", Modifier.weight(1f), style = MaterialTheme.typography.titleLarge)
            if (workspace.sharing) {
                TextButton(onClick = workspace::stopSharing) { Text("Stop sharing") }
            } else if (page != null && page.url.isNotEmpty()) {
                TextButton(onClick = ::share, enabled = canShare && !page.loading && page.error == null) {
                    Text("Share with Mux AI")
                }
            }
        }
        when {
            !active -> Unit
            !workspace.supported -> Text("An isolated browser isn’t available on this device.", Modifier.padding(16.dp))
            else -> {
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                    for (entry in workspace.tabs) key(entry.id) {
                        FilterChip(
                            selected = tab == entry,
                            onClick = { workspace.select(entry) },
                            label = { Text(entry.label.take(32), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                        )
                        IconButton(onClick = { workspace.closeTab(entry) }) { Icon(Glyphs.Close, "Close ${entry.label}") }
                    }
                    IconButton(onClick = { workspace.addTab() }, enabled = workspace.canAddTab) { Icon(Glyphs.Add, "New browser tab") }
                }
                if (tab != null && page != null) {
                    var address by remember(tab.id, page.url) { mutableStateOf(page.url) }
                    val focus = LocalFocusManager.current
                    fun go() { if (workspace.go(tab, address)) focus.clearFocus() }
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        IconButton(onClick = tab.engine::back, enabled = page.canBack) { Icon(Glyphs.Back, "Previous browser page") }
                        IconButton(onClick = tab.engine::forward, enabled = page.canForward) { Icon(MenuGlyphs.Forward, "Next browser page") }
                        OutlinedTextField(address, { address = it }, Modifier.weight(1f), singleLine = true,
                            label = { Text("Web address") },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                            keyboardActions = KeyboardActions(onGo = { go() }))
                        TextButton(onClick = ::go) { Text("Go") }
                    }
                    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                        val shared = workspace.isShared(tab)
                        Text(if (shared) "Shared with Mux AI" else browserOrigin(page.url).orEmpty(), Modifier.weight(1f),
                            style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (workspace.sharing && !shared && page.url.isNotEmpty()) {
                            TextButton(onClick = ::share, enabled = canShare && !page.loading && page.error == null) {
                                Text("Share this tab")
                            }
                        }
                        if (page.loading) TextButton(onClick = tab.engine::stop) { Text("Stop loading") }
                        else TextButton(onClick = tab.engine::reload, enabled = page.url.isNotEmpty()) { Text("Reload") }
                    }
                    val status = page.error ?: workspace.status
                    if (status != null) Text(status,
                        Modifier.padding(horizontal = 16.dp, vertical = 4.dp).semantics { liveRegion = LiveRegionMode.Polite },
                        style = MaterialTheme.typography.labelMedium)
                    if (page.loading) LinearProgressIndicator(Modifier.fillMaxWidth()) else HorizontalDivider()
                    Box(Modifier.weight(1f).fillMaxWidth()) {
                        if (page.url.isNotEmpty()) key(tab.id) { BrowserEngineView(tab.engine, Modifier.fillMaxSize()) }
                    }
                } else if (workspace.status != null) {
                    Text(workspace.status.orEmpty(), Modifier.padding(16.dp))
                }
            }
        }
    }
}
