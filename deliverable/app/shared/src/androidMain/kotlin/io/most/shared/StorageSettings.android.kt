package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private val storageColors = listOf(
    Color(0xFF587BC2), Color(0xFF8D64B8), Color(0xFF438F81), Color(0xFFC7853C),
    Color(0xFFB75F83), Color(0xFF4E8CA9), Color(0xFF77964B), Color(0xFFB46C52),
    Color(0xFF7C75A8), Color(0xFF668487), Color(0xFF858487), Color(0xFF53647C),
)

@Composable
internal actual fun StorageSettings(onGraph: () -> Unit) {
    val context = LocalContext.current
    val storage = remember(context) { AndroidStorage.get(context) }
    var inventory by remember(storage) { mutableStateOf<StorageInventory?>(null) }
    var revision by remember { mutableStateOf(0) }
    var pending by remember { mutableStateOf<CacheAction?>(null) }
    var busy by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var tilesPolicy by remember { mutableStateOf(CachePolicy()) }
    var previewsPolicy by remember { mutableStateOf(CachePolicy()) }
    var imagesPolicy by remember { mutableStateOf(CachePolicy()) }

    LaunchedEffect(storage, revision, pending) {
        busy = true
        error = null
        try {
            pending?.let { action ->
                val ok = withContext(Dispatchers.IO) {
                    if (action.policy == null) action.cache.clear() else action.cache.update(action.policy)
                }
                if (!ok) error = "The cache change could not be completed. Refresh to check its current usage."
            }
            val (tiles, previews, images) = withContext(Dispatchers.IO) {
                Triple(storage.tiles.policy(), storage.previews.policy(), storage.linkImages.policy())
            }
            tilesPolicy = tiles
            previewsPolicy = previews
            imagesPolicy = images
            inventory = storage.inventory()
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = "Storage information is unavailable. Try refreshing."
        } finally {
            busy = false
        }
    }

    fun start(action: CacheAction) {
        busy = true
        pending = action
        revision++
    }

    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        StorageBackupHook.export?.let { export ->
            SettingsRow("Export Google Photos backup", "Encrypted photo index, saved face crops and selected preferences",
                onClick = export)
        }
        StorageBackupHook.schedule?.let { schedule ->
            SettingsRow("Scheduled Google Photos backups", "Choose a folder and how many verified copies to keep",
                onClick = schedule)
        }
        StorageBackupHook.history?.let { history ->
            SettingsRow("Portable history", "Export or read encrypted summaries and local attachments",
                onClick = history)
        }
        val result = inventory
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                if (result == null) "App storage" else {
                    val total = result.usage.sumOf { it.bytes }
                    val files = result.usage.sumOf { it.count }
                    val prefix = if (result.complete) "" else "At least "
                    "$prefix${formatBytes(total)} · $files files"
                },
                Modifier.weight(1f),
                style = MaterialTheme.typography.titleLarge,
            )
            TextButton(enabled = !busy, onClick = { busy = true; pending = null; revision++ }) { Text("Refresh") }
        }
        if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (result != null) {
            UsageBar(result.usage)
            Text("Private app files, measured by file length.", style = MaterialTheme.typography.bodySmall)
            if (!result.complete) {
                Text("Some files could not be measured. The values shown are partial.", color = MaterialTheme.colorScheme.error)
            }
            for (usage in result.usage) {
                val category = usage.category
                HorizontalDivider()
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Canvas(Modifier.size(10.dp)) { drawCircle(storageColors[category.ordinal]) }
                    Spacer(Modifier.width(10.dp))
                    Text(category.label, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
                    Text("${formatBytes(usage.bytes)} · ${usage.count} files", style = MaterialTheme.typography.bodyMedium)
                }
                if (category.detail.isNotEmpty()) Text(category.detail, style = MaterialTheme.typography.bodySmall)
                when (category) {
                    StorageCategory.Tiles -> CacheControls(category.label, tilesPolicy, !busy, false,
                        onClear = { start(CacheAction(storage.tiles)) },
                        onPolicy = { start(CacheAction(storage.tiles, it)) })
                    StorageCategory.Previews -> CacheControls(category.label, previewsPolicy, !busy, true,
                        onClear = { start(CacheAction(storage.previews)) },
                        onPolicy = { start(CacheAction(storage.previews, it)) })
                    StorageCategory.LinkImages -> CacheControls(category.label, imagesPolicy, !busy, true,
                        onClear = { start(CacheAction(storage.linkImages)) },
                        onPolicy = { start(CacheAction(storage.linkImages, it)) })
                    StorageCategory.Graph -> SettingsRow("Graph settings", "Source counts, switches and learned data",
                        onClick = onGraph, trailingIcon = SettingsGlyphs.Shortcut)
                    else -> Unit
                }
            }
        } else {
            SettingsRow("Graph settings", "Source counts, switches and learned data", onClick = onGraph,
                trailingIcon = SettingsGlyphs.Shortcut)
        }
    }
}

private data class CacheAction(val cache: ManagedFileCache, val policy: CachePolicy? = null)

@Composable
private fun UsageBar(usage: List<StorageUsage>) {
    val total = usage.sumOf { it.bytes }
    val empty = MaterialTheme.colorScheme.surfaceVariant
    Canvas(Modifier.fillMaxWidth().height(12.dp)) {
        if (total == 0L) drawRect(empty)
        var left = 0f
        for (entry in usage) {
            val width = (size.width * (entry.bytes.toDouble() / total.coerceAtLeast(1))).toFloat()
            if (width > 0) drawRect(storageColors[entry.category.ordinal], Offset(left, 0f), Size(width, size.height))
            left += width
        }
    }
}

@Composable
private fun CacheControls(
    label: String,
    policy: CachePolicy,
    enabled: Boolean,
    allowOff: Boolean,
    onClear: () -> Unit,
    onPolicy: (CachePolicy) -> Unit,
) {
    var clear by remember { mutableStateOf(false) }
    var limit by remember { mutableStateOf<String?>(null) }
    if (allowOff) {
        SettingsSwitchRow("Store on disk", "Keep this cache for reuse", policy.store, enabled = enabled) {
            onPolicy(policy.copy(store = it))
        }
    }
    Row {
        TextButton(enabled = enabled, onClick = { limit = policy.limitMiB.toString() }) {
            Text(if (policy.limitMiB == 0) "Set size limit" else "Limit · ${policy.limitMiB} MiB")
        }
        TextButton(enabled = enabled, onClick = { clear = true }) { Text("Clear cache") }
    }
    if (clear) AlertDialog(
        onDismissRequest = { clear = false },
        title = { Text("Clear $label?") },
        text = { Text("The app can fetch this data again when needed.") },
        confirmButton = { TextButton(onClick = { clear = false; onClear() }) { Text("Clear") } },
        dismissButton = { TextButton(onClick = { clear = false }) { Text("Cancel") } },
    )
    limit?.let { input ->
        val value = input.toIntOrNull()?.takeIf { it in 0..1024 }
        AlertDialog(
            onDismissRequest = { limit = null },
            title = { Text("$label size limit") },
            text = {
                OutlinedTextField(input, { next -> if (next.length <= 4 && next.all { it in '0'..'9' }) limit = next },
                    label = { Text("MiB (0 for no limit)") }, singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    supportingText = { Text("1–1024 MiB. Older cache files are removed first.") })
            },
            confirmButton = { TextButton(enabled = value != null, onClick = {
                value?.let { onPolicy(policy.copy(limitMiB = it)) }
                limit = null
            }) { Text("Save") } },
            dismissButton = { TextButton(onClick = { limit = null }) { Text("Cancel") } },
        )
    }
}

private fun formatBytes(bytes: Long): String {
    val units = listOf("B", "KiB", "MiB", "GiB", "TiB")
    var value = bytes.toDouble()
    var unit = 0
    while (value >= 1024 && unit < units.lastIndex) {
        value /= 1024
        unit++
    }
    return if (unit == 0) "$bytes B" else String.format(java.util.Locale.getDefault(), "%.1f %s", value, units[unit])
}
