package io.most.app

import android.webkit.WebView
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import io.most.shared.Glyphs

@Composable
internal fun ProviderBrowserHeader(title: String, closeLabel: String, close: () -> Unit, actions: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        IconButton(onClick = close, modifier = Modifier.testTag("provider-export-back")) {
            Icon(Glyphs.Back, contentDescription = closeLabel, modifier = Modifier.size(22.dp))
        }
        Text(title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        actions()
    }
}

@Composable
internal fun ColumnScope.ProviderBrowserViewport(web: () -> WebView, loading: Boolean = false) {
    Box(Modifier.weight(1f).fillMaxWidth()) {
        AndroidView(factory = { web() }, modifier = Modifier.fillMaxSize().testTag("provider-export-web"))
        if (loading) Box(Modifier.align(Alignment.TopCenter).padding(top = 12.dp)) {
            CircularProgressIndicator()
        }
    }
}

@Composable
internal fun ProviderBrowserPane(typing: Boolean, maxHeight: Dp, content: @Composable ColumnScope.() -> Unit) {
    val paneModifier = if (typing) Modifier.height(0.dp).clipToBounds()
        .clearAndSetSemantics { hideFromAccessibility() }
    else Modifier.heightIn(min = 64.dp.coerceAtMost(maxHeight), max = maxHeight)
    Surface(Modifier.fillMaxWidth().then(paneModifier)
        .semantics { testTagsAsResourceId = true }.testTag("provider-export-pane"),
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        color = MaterialTheme.colorScheme.tertiaryContainer,
        contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
        tonalElevation = 3.dp, shadowElevation = 6.dp) {
        Column(content = content)
    }
}

@Composable
internal fun ProviderBrowserMore(
    importFileEnabled: Boolean,
    openBrowserEnabled: Boolean,
    onImportFile: () -> Unit,
    onOpenBrowser: () -> Unit,
    moreActions: @Composable (close: () -> Unit) -> Unit = {},
) {
    var expanded by remember { mutableStateOf(false) }
    val close = { expanded = false }
    Box {
        IconButton(onClick = { expanded = true }, modifier = Modifier.testTag("provider-export-more")) {
            Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp))
        }
        DropdownMenu(expanded = expanded, onDismissRequest = close) {
            DropdownMenuItem(text = { Text("Import a file") }, enabled = importFileEnabled,
                onClick = { close(); onImportFile() })
            DropdownMenuItem(text = { Text("Open in external browser") }, enabled = openBrowserEnabled,
                onClick = { close(); onOpenBrowser() })
            moreActions(close)
        }
    }
}

@Composable
internal fun ProviderBrowserGuide(text: String, action: String? = null, onAction: () -> Unit = {}) {
    Row(Modifier.fillMaxWidth().semantics { testTagsAsResourceId = true }.testTag("provider-export-guidance")
        .padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(Glyphs.Model, contentDescription = "Mux automation guide",
            modifier = Modifier.size(20.dp).testTag("provider-export-guide-icon"), tint = MaterialTheme.colorScheme.tertiary)
        Text(text, Modifier.weight(1f).testTag("provider-export-status"), style = MaterialTheme.typography.bodyMedium)
        if (action != null) TextButton(modifier = Modifier.testTag("provider-export-guide-action"), onClick = onAction) {
            Text(action)
        }
    }
}
