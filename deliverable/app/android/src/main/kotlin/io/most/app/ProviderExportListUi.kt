package io.most.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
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
    receiptBindings: Map<String, String>, verified: Boolean, busy: Boolean, typing: Boolean,
    pinnedExportKey: String?,
    onIngest: (ProviderExportEntry) -> Unit, onRequest: () -> Unit,
) {
    var expanded by remember { mutableStateOf(true) }
    val entries = listing?.entries.orEmpty()
    val represented = entries.map { providerExportReceiptKey(guide, it.key, receiptBindings) }.toSet()
    Surface(color = MaterialTheme.colorScheme.primaryContainer, contentColor = MaterialTheme.colorScheme.onPrimaryContainer) {
        Column(Modifier.fillMaxWidth().semantics { testTagsAsResourceId = true }.testTag("provider-export-list")) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Exports", Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
                TextButton(onClick = { expanded = !expanded }) { Text(if (expanded) "Collapse" else "Expand") }
            }
            if (expanded) Column(Modifier.fillMaxWidth().heightIn(max = if (typing) 100.dp else 220.dp)
                .verticalScroll(rememberScrollState()).padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (verified && listing?.state == ProviderExportState.NoExports) Text("No exports", style = MaterialTheme.typography.bodyMedium)
                if (verified && listing?.state in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous))
                    Text("The provider’s export list couldn’t be verified. Check the page or scan again.", style = MaterialTheme.typography.bodyMedium)
                for (entry in entries) {
                    val receipt = receipts.firstOrNull { it.key == providerExportReceiptKey(guide, entry.key, receiptBindings) }
                    val local = when {
                        receipt?.importedAt?.let { it > 0 } == true -> "Ingested"
                        receipt?.state == "partial" -> if (receipt.completedParts == 0) "Not imported · 0 of ${receipt.partCount} files verified"
                            else "Partial · ${receipt.completedParts} of ${receipt.partCount} files verified"
                        else -> null
                    }
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(entry.providerDate ?: "Provider date unavailable", style = MaterialTheme.typography.bodyMedium)
                            Text(listOfNotNull(entry.state.name, local).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                        }
                        if (entry.state == ProviderExportState.Ready && receipt?.importedAt?.let { it > 0 } != true)
                            TextButton(enabled = verified && !busy && (pinnedExportKey == null || pinnedExportKey == entry.key) && listing?.state !in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous), onClick = { onIngest(entry) },
                                modifier = Modifier.testTag("provider-export-ingest-${entry.key}")) { Text("Ingest") }
                    }
                }
                for (receipt in receipts.filter { it.key !in represented }) {
                    val state = when {
                        receipt.importedAt > 0 -> "Ingested ${Instant.ofEpochMilli(receipt.importedAt).atZone(ZoneId.systemDefault()).toLocalDate()}"
                        receipt.state == "partial" -> if (receipt.completedParts == 0) "Not imported · 0 of ${receipt.partCount} files verified"
                            else "Partial · ${receipt.completedParts} of ${receipt.partCount} files verified"
                        else -> receipt.state.replaceFirstChar(Char::uppercase)
                    }
                    Text("${receipt.requested ?: "Provider date unavailable"} · $state", style = MaterialTheme.typography.bodySmall)
                }
                HorizontalDivider()
                TextButton(enabled = verified && !busy && pinnedExportKey == null && listing?.requestAllowed == true,
                    modifier = Modifier.fillMaxWidth().testTag("provider-export-request"), onClick = onRequest) {
                    Text("Request new export")
                }
            }
        }
    }
}

internal fun providerExportReceiptKey(guide: AccountExportGuide, row: String, bindings: Map<String, String>): String? =
    bindings[row] ?: row.takeIf { guide == AccountExportGuide.LinkedIn }
