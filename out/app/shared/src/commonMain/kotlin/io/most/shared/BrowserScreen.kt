package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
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
internal fun BrowserScreen(
    workspace: BrowserWorkspace, active: Boolean, onBack: () -> Unit, onShare: () -> Unit,
    pageContent: @Composable (BrowserEngine, Modifier) -> Unit = { engine, modifier -> BrowserEngineView(engine, modifier) },
) {
    val tab = workspace.selected
    val page = tab?.page
    val launcher = LocalHubMuxAIDock.current.takeIf { active }
    val canShare = active && !IncognitoState.on
    val sharingReady = workspace.sharingReady
    fun share() { if (canShare) workspace.shareSelected() }
    LaunchedEffect(workspace, canShare, sharingReady) {
        if (canShare && sharingReady) onShare()
    }
    LaunchedEffect(workspace, active) {
        if (active && workspace.tabs.isEmpty()) workspace.addTab()
    }
    PlatformBackHandler(enabled = active && page?.canBack == true) { tab?.engine?.back() }
    Column(Modifier.fillMaxSize().safeDrawingPadding()) {
        Row(Modifier.fillMaxWidth().height(48.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            BrowserIconButton(Glyphs.Back, "Back to Mux", onBack, active)
            if (workspace.supported) {
                Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                    for (entry in workspace.tabs) key(entry.id) {
                        BrowserTabPill(entry.label, selected = tab == entry, shared = workspace.isShared(entry), enabled = active,
                            onSelect = { workspace.select(entry) }, onClose = { workspace.closeTab(entry) })
                    }
                }
                BrowserIconButton(Glyphs.Add, "New browser tab", { workspace.addTab() }, active && workspace.canAddTab)
            } else Text("Browser", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
            launcher?.let { MuxAILauncherSlot(it, 48.dp, browser = true) }
        }
        if (tab != null && page != null) {
            var address by remember(tab.id) { mutableStateOf(page.url) }
            var addressFocused by remember(tab.id) { mutableStateOf(false) }
            var launchError by remember(tab.id) { mutableStateOf<String?>(null) }
            LaunchedEffect(tab.id, page.url) {
                if (!addressFocused && page.url.isNotEmpty()) address = page.url
                launchError = null
            }
            val focus = LocalFocusManager.current
            val links = rememberLinkPlatform()
            val typography = MaterialTheme.typography
            // The outlined label changes its intrinsic height when it floats. Reserve the same
            // browser chrome for either state, with room for the label and address text.
            val addressHeight = with(LocalDensity.current) {
                26.dp + typography.bodyLarge.lineHeight.toDp() + typography.bodySmall.lineHeight.toDp()
            }
            fun go() { if (active && workspace.go(tab, address)) focus.clearFocus() }
            Row(Modifier.fillMaxWidth().height(addressHeight).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                BrowserIconButton(Glyphs.Back, "Previous browser page", tab.engine::back, active && page.canBack)
                BrowserIconButton(MenuGlyphs.Forward, "Next browser page", tab.engine::forward, active && page.canForward)
                OutlinedTextField(address, { address = it }, Modifier.weight(1f).fillMaxHeight()
                    .onFocusChanged { addressFocused = it.isFocused },
                    enabled = active, singleLine = true, shape = CircleShape,
                    label = { Text("Web address") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { go() }))
                TextButton(onClick = ::go, enabled = active) { Text("Go") }
            }
            Row(Modifier.fillMaxWidth().height(48.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                val shared = workspace.isShared(tab)
                val waiting = if (workspace.sharing && !sharingReady) "Sharing…" else null
                val status = launchError ?: page.error ?: waiting ?: workspace.status
                    ?: if (shared) "Shared with Mux AI" else browserOrigin(page.url).orEmpty()
                Text(status, Modifier.weight(1f).padding(start = 6.dp).semantics { liveRegion = LiveRegionMode.Polite },
                    style = MaterialTheme.typography.labelMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val shareEnabled = canShare && page.url.isNotEmpty() && !page.loading && page.error == null
                if (workspace.sharing) {
                    if (!shared) BrowserIconButton(MenuGlyphs.Share, "Share this tab with Mux AI", ::share, shareEnabled)
                    TextButton(onClick = workspace::stopSharing, enabled = active) { Text("Stop sharing") }
                } else {
                    TextButton(onClick = ::share, enabled = shareEnabled) { Text("Share with Mux AI") }
                }
                BrowserIconButton(Glyphs.OpenExternal, "Open in browser", {
                    if (workspace.selected === tab) {
                        browserAddress(tab.page.url)?.let { launchError = links.open(it, LinkOpenHow.BrowserApp, inAppBrowser = false) }
                    }
                }, active && browserAddress(page.url) != null)
                BrowserIconButton(
                    if (page.loading) Glyphs.Close else MenuGlyphs.Refresh,
                    if (page.loading) "Stop loading" else "Reload",
                    if (page.loading) tab.engine::stop else tab.engine::reload,
                    active && (page.loading || page.url.isNotEmpty()),
                )
            }
        }
        Box(Modifier.fillMaxWidth().height(2.dp)) {
            if (page?.loading == true) LinearProgressIndicator(Modifier.fillMaxSize())
            else HorizontalDivider(Modifier.align(Alignment.BottomCenter))
        }
        Box(Modifier.weight(1f).fillMaxWidth().onGloballyPositioned {
            launcher?.browserContentTop = it.boundsInWindow().top
        }) {
            when {
                tab != null && active -> key(tab.id) { pageContent(tab.engine, Modifier.fillMaxSize()) }
                !workspace.supported -> Text("An isolated browser isn’t available on this device.", Modifier.padding(16.dp))
                tab == null && workspace.status != null -> Text(workspace.status.orEmpty(), Modifier.padding(16.dp))
            }
        }
    }
}

@Composable
private fun BrowserTabPill(label: String, selected: Boolean, shared: Boolean, enabled: Boolean, onSelect: () -> Unit, onClose: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    Box(Modifier.width(124.dp).height(48.dp).semantics { isTraversalGroup = true }, contentAlignment = Alignment.Center) {
        Box(Modifier.fillMaxWidth().height(36.dp)
            .background(if (selected) colors.secondaryContainer else colors.surfaceContainerHigh, CircleShape))
        Row(Modifier.fillMaxSize(), verticalAlignment = Alignment.CenterVertically) {
            Row(Modifier.weight(1f).fillMaxSize().selectable(selected, enabled, Role.Tab, onClick = onSelect)
                .semantics { if (shared) stateDescription = "Shared with Mux AI" }.padding(start = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                if (shared) Text("AI", style = MaterialTheme.typography.labelSmall, color = colors.primary)
                Text(label, Modifier.weight(1f), style = MaterialTheme.typography.labelLarge,
                    color = if (selected) colors.onSecondaryContainer else colors.onSurfaceVariant,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            BrowserIconButton(Glyphs.Close, "Close ${label.take(80)}", onClose, enabled, iconSize = 16)
        }
    }
}

@Composable
internal fun BrowserWorkspaceHost(
    workspace: BrowserWorkspace,
    browserVisible: Boolean,
    onOpen: (BrowserTab) -> Unit,
    content: @Composable (Modifier) -> Unit,
) {
    Column(Modifier.fillMaxSize()) {
        content(Modifier.weight(1f))
        if (!browserVisible && !IncognitoState.on) SharedBrowserBar(workspace, onOpen)
    }
}

@Composable
private fun SharedBrowserBar(workspace: BrowserWorkspace, onOpen: (BrowserTab) -> Unit) {
    val tab = workspace.sharedTab ?: return
    val label = when {
        !workspace.sharingReady -> "Sharing Browser…"
        workspace.workingTurn != null -> "Mux AI is using Browser"
        else -> "Browser shared with Mux AI"
    }
    Column(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainer)
        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))) {
        HorizontalDivider()
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = { onOpen(tab) }, modifier = Modifier.weight(1f)) {
                Column(Modifier.fillMaxWidth()) {
                    Text(label, style = MaterialTheme.typography.labelMedium, modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    })
                    Text(tab.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            TextButton(onClick = workspace::stopSharing) { Text("Stop sharing") }
        }
    }
}

@Composable
private fun BrowserIconButton(icon: ImageVector, label: String, action: () -> Unit, enabled: Boolean, iconSize: Int = 20) {
    IconButton(onClick = action, enabled = enabled, modifier = Modifier.size(44.dp)) {
        Icon(icon, contentDescription = label, modifier = Modifier.size(iconSize.dp))
    }
}
