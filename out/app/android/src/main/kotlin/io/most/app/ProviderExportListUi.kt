package io.most.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.unit.dp
import io.most.shared.AccountExportGuide

internal data class ProviderBrowserReceipt(
    val key: String, val state: String, val requested: String?, val importedAt: Long,
    val partCount: Int, val completedParts: Int,
)

internal fun ProviderExportListing.verifiedReadyArchives(): List<ProviderExportEntry> {
    if (state in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous)) return emptyList()
    return entries.groupBy { it.key }.values.mapNotNull { rows ->
        rows.singleOrNull()?.takeIf {
            it.state == ProviderExportState.Ready && it.key.isNotBlank() && it.documentSignature.isNotBlank() &&
                it.control?.let { control -> !control.disabled && control.role in setOf("button", "link") } == true
        }
    }
}

internal fun ProviderExportListing.currentImportSelection(selected: ProviderExportEntry): ProviderExportEntry? =
    verifiedReadyArchives().singleOrNull { it.key == selected.key && it.documentSignature == selected.documentSignature }

internal val ProviderExportListing.hasPendingRequest: Boolean get() =
    state == ProviderExportState.Processing || entries.any { it.state == ProviderExportState.Processing }

@Composable
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
internal fun ProviderExportRows(
    guide: AccountExportGuide, listing: ProviderExportListing, receipts: List<ProviderBrowserReceipt>,
    receiptBindings: Map<String, String>, completedKeys: Set<String>, context: ProviderActionContext,
    onAction: (ProviderExportEntry, ProviderActionKind) -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp)
        .semantics { testTagsAsResourceId = true }.testTag("provider-export-list")) {
        for (entry in listing.verifiedReadyArchives()) {
            val key = providerExportReceiptKey(guide, entry.key, receiptBindings)
            val receipt = receipts.firstOrNull { it.key == key }
            val local = receipt?.let { ProviderActionReceipt(it.importedAt > 0, it.state == "partial", it.completedParts, it.partCount) }
                ?: key?.takeIf { it in completedKeys }?.let { ProviderActionReceipt(imported = true) }
            val shown = providerExportRowPresentation(entry.key, entry.state, local,
                hasImportControl = entry.control?.disabled == false && (local?.imported != true || entry.documentSignature.isNotBlank()),
                context = context)
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Column(Modifier.weight(1f)) {
                    Text(entry.providerDate ?: "Export", style = MaterialTheme.typography.bodyMedium)
                    val state = if (shown.localState != ProviderLocalImport.NotYetImported)
                        "${shown.availability} · ${shown.localLabel}" else shown.availability
                    Text(state, style = MaterialTheme.typography.bodySmall)
                    if (shown.localState == ProviderLocalImport.Partial)
                        shown.progressLabel?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                }
                shown.action?.takeIf { it.enabled }?.let { action ->
                    Box(Modifier.testTag("provider-export-row-action-${entry.key}")) {
                        TextButton(onClick = { onAction(entry, action.kind) },
                            modifier = Modifier.testTag("provider-export-ingest-${entry.key}")) { Text("Import") }
                    }
                }
            }
        }
    }
}

internal fun providerExportReceiptKey(guide: AccountExportGuide, row: String, bindings: Map<String, String>): String? =
    bindings[row] ?: row.takeIf { guide == AccountExportGuide.LinkedIn }
