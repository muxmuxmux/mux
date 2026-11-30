package io.most.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.most.shared.AccountExportGuide
import java.time.Instant
import java.time.ZoneId

internal data class ProviderBrowserReceipt(
    val key: String, val state: String, val requested: String?, val importedAt: Long,
    val partCount: Int, val completedParts: Int,
)

@Composable
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
internal fun ProviderExportRows(
    guide: AccountExportGuide, listing: ProviderExportListing?, receipts: List<ProviderBrowserReceipt>,
    receiptBindings: Map<String, String>, completedKeys: Set<String>, context: ProviderActionContext,
    canResumeCurrent: Boolean, reimportCurrent: Boolean, activeProgress: ProviderActionProgress?,
    onAction: (ProviderExportEntry, ProviderActionKind) -> Unit, onRecovery: (ProviderActionBlocker) -> Unit,
) {
    var expanded by remember { mutableStateOf(true) }
    val scroll = rememberScrollState()
    val entries = listing?.entries.orEmpty()
    val represented = entries.mapNotNull { providerExportReceiptKey(guide, it.key, receiptBindings) }.toSet()
    Column(Modifier.fillMaxWidth().semantics { testTagsAsResourceId = true }.testTag("provider-export-list")) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("Exports", Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
            TextButton(modifier = Modifier.testTag("provider-export-expand-toggle"), onClick = { expanded = !expanded }) {
                Text(if (expanded) "Collapse" else "Expand")
            }
        }
        if (expanded) Column(Modifier.fillMaxWidth().heightIn(max = 220.dp).verticalScroll(scroll)
            .padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (context.account == ProviderActionAccount.Verified && listing?.state == ProviderExportState.NoExports)
                Text("No exports", style = MaterialTheme.typography.bodyMedium)
            if (context.account == ProviderActionAccount.Verified && listing?.state in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous))
                Text("The provider’s export list couldn’t be verified. Open the export page and scan again.", style = MaterialTheme.typography.bodyMedium)
            for (entry in entries) {
                val key = providerExportReceiptKey(guide, entry.key, receiptBindings)
                val receipt = receipts.firstOrNull { it.key == key }
                val local = receipt?.let { ProviderActionReceipt(it.importedAt > 0, it.state == "partial", it.completedParts, it.partCount) }
                    ?: key?.takeIf { it in completedKeys }?.let { ProviderActionReceipt(imported = true) }
                val bound = context.pinnedExportKey == entry.key && canResumeCurrent
                val shown = providerExportRowPresentation(entry.key, entry.state, local,
                    canResume = bound, activeReimportCanContinue = bound && reimportCurrent,
                    activeProgress = activeProgress.takeIf { bound },
                    hasImportControl = entry.control?.disabled == false && (local?.imported != true || entry.documentSignature.isNotBlank()),
                    context = context)
                Column(Modifier.fillMaxWidth()) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(entry.providerDate ?: "Provider date unavailable", style = MaterialTheme.typography.bodyMedium)
                            Text("${shown.availability} · ${shown.localLabel}", style = MaterialTheme.typography.bodySmall)
                            shown.progressLabel?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                        }
                        shown.action?.let { action ->
                            Box(Modifier.testTag("provider-export-row-action-${entry.key}")) {
                                // Keep the established automation tag while the product label describes the action.
                                TextButton(enabled = action.enabled, onClick = { onAction(entry, action.kind) },
                                    modifier = Modifier.testTag("provider-export-ingest-${entry.key}")) { Text(action.label) }
                            }
                        }
                    }
                    shown.blocker?.let { blocker ->
                        ProviderActionReason(blocker, Modifier.testTag("provider-export-row-blocker-${entry.key}"), onRecovery)
                    }
                }
            }
            val past = receipts.filter { it.key !in represented && (it.importedAt > 0 || it.partCount > 0) }
            if (past.isNotEmpty()) {
                HorizontalDivider()
                Text("Saved import history", style = MaterialTheme.typography.titleSmall)
                for (receipt in past) {
                    val state = when {
                        receipt.importedAt > 0 -> "Imported ${Instant.ofEpochMilli(receipt.importedAt).atZone(ZoneId.systemDefault()).toLocalDate()}"
                        receipt.state == "partial" && receipt.completedParts > 0 -> "Partial · ${receipt.completedParts} of ${receipt.partCount} files verified"
                        receipt.state == "partial" -> "Not yet imported · 0 of ${receipt.partCount} files verified"
                        else -> receipt.state.replaceFirstChar(Char::uppercase)
                    }
                    Text("${receipt.requested ?: "Provider date unavailable"} · $state", style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

/** Pinned outside the row scroller and collapse state, including in a short window. */
@Composable
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
internal fun ProviderExportRequest(
    context: ProviderActionContext, listing: ProviderExportListing?, maxHeight: Dp,
    onRequest: () -> Unit, onRecovery: (ProviderActionBlocker) -> Unit,
) {
    val action = providerRequestPresentation(context, listing?.requestAllowed == true)
    val scroll = rememberScrollState()
    Column(Modifier.fillMaxWidth().heightIn(max = maxHeight).verticalScroll(scroll)
        .semantics { testTagsAsResourceId = true }.padding(horizontal = 12.dp)) {
        HorizontalDivider()
        TextButton(enabled = action.enabled, modifier = Modifier.fillMaxWidth().testTag("provider-export-request"), onClick = onRequest) {
            Text(action.label)
        }
        action.blocker?.let { ProviderActionReason(it, Modifier.testTag("provider-export-request-blocker"), onRecovery) }
    }
}

@Composable
private fun ProviderActionReason(blocker: ProviderActionBlocker, modifier: Modifier, onRecovery: (ProviderActionBlocker) -> Unit) {
    Column(modifier) {
        Text(blocker.reason, style = MaterialTheme.typography.bodySmall)
        if (blocker.recovery != ProviderActionRecovery.Wait)
            TextButton(onClick = { onRecovery(blocker) }) { Text(blocker.nextActionLabel) }
    }
}

internal fun providerExportReceiptKey(guide: AccountExportGuide, row: String, bindings: Map<String, String>): String? =
    bindings[row] ?: row.takeIf { guide == AccountExportGuide.LinkedIn }
