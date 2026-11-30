package io.most.desktop

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import io.most.shared.BackupSelectionRow
import io.most.shared.archiveLabel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.runInterruptible
import kotlinx.serialization.json.*
import java.nio.file.Path
import java.util.UUID

private const val ArchiveCodeRequired = "Backup recovery code required"
private const val ArchiveGenericFailure = "The backup operation could not be completed"

internal class MacArchive(private val executable: Path, private val source: Path) {
    val id: String = UUID.randomUUID().toString()

    suspend fun call(method: String, fields: JsonObject = buildJsonObject {}): JsonObject =
        runInterruptible(Dispatchers.IO) {
            val request = buildJsonObject {
                put("method", method)
                put("path", source.toString())
                fields.forEach { (key, value) -> put(key, value) }
            }
            val child = ProcessBuilder(executable.toString(), "--archive", id)
                .redirectError(ProcessBuilder.Redirect.DISCARD).start()
            try {
                child.outputStream.use { it.write(request.toString().encodeToByteArray()) }
                val reply = child.inputStream.use { it.readNBytes(1024 * 1024) }
                check(child.waitFor() == 0 && reply.isNotEmpty() && reply.size < 1024 * 1024)
                Json.parseToJsonElement(reply.decodeToString()).jsonObject
            } finally {
                if (child.isAlive) child.destroy()
            }
        }
}

@Composable
internal fun MacArchiveDialog(archive: MacArchive, onClose: () -> Unit, openLibrary: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    var receipt by remember(archive) { mutableStateOf<JsonObject?>(null) }
    var code by remember(archive) { mutableStateOf("") }
    var needsCode by remember(archive) { mutableStateOf(false) }
    var busy by remember(archive) { mutableStateOf(false) }
    var issue by remember(archive) { mutableStateOf<String?>(null) }
    var categories by remember(archive) { mutableStateOf(setOf<String>()) }
    var networks by remember(archive) { mutableStateOf(setOf<String>()) }
    var prepared by remember(archive) { mutableStateOf<JsonObject?>(null) }
    var restored by remember(archive) { mutableStateOf(false) }
    val manifest = receipt?.get("manifest")?.jsonObject
    val coverage = manifest?.get("coverage")?.jsonArray.orEmpty().map { it.jsonObject }
    val allCategories = coverage.map { it.text("category") }.distinct()
    val allNetworks = coverage.map { it.text("network") }.distinct().filter { it != "local" }
    val hasSelection = coverage.any { it.text("category") in categories &&
        (it.text("network") == "local" || it.text("network") in networks) }

    suspend fun request(method: String, fields: JsonObject = buildJsonObject {}): JsonObject? {
        busy = true
        issue = null
        return try {
            val response = archive.call(method, fields)
            if (response["ok"]?.jsonPrimitive?.booleanOrNull == true) {
                response["result"] as? JsonObject ?: buildJsonObject {}
            } else {
                val error = response.text("error")
                if (method == "unified.verify") {
                    needsCode = error == ArchiveCodeRequired || (needsCode && error == ArchiveGenericFailure)
                    if (!needsCode) code = ""
                    issue = when {
                        error == ArchiveCodeRequired -> null
                        error == ArchiveGenericFailure && needsCode ->
                            "Couldn’t unlock this archive. Check the recovery code or try a complete copy."
                        error == ArchiveGenericFailure ->
                            "Couldn’t verify this Mux archive. Try a complete copy or make a new backup."
                        else -> error
                    }
                } else issue = error
                null
            }
        } catch (error: kotlinx.coroutines.CancellationException) {
            throw error
        } catch (_: Exception) {
            issue = "The archive operation could not be completed."
            null
        } finally {
            busy = false
        }
    }

    suspend fun verify() {
        val review = request("unified.verify", buildJsonObject { if (needsCode && code.isNotEmpty()) put("code", code) }) ?: return
        receipt = review
        needsCode = false
        val rows = review.getValue("manifest").jsonObject["coverage"]?.jsonArray.orEmpty()
        categories = rows.map { it.jsonObject.text("category") }.toSet()
        networks = rows.map { it.jsonObject.text("network") }.toSet() - "local"
    }

    fun close() {
        if (busy) return
        if (restored) onClose()
        else scope.launch {
            request("archive.close")
            onClose()
        }
    }

    LaunchedEffect(archive) { verify() }
    AlertDialog(
        onDismissRequest = ::close,
        title = { Text(if (restored) "Library restored" else "Import mux archive") },
        text = {
            Column(Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState())) {
                if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                issue?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                when {
                    restored -> Text("Your restored data is in a separate library. Sign in there to reconnect accounts.")
                    prepared != null -> {
                        Text("${prepared?.text("materializedRows")} records will be restored. " +
                            "${prepared?.text("recoveryOnlyRows")} records will be kept for recovery.")
                        Text("Restore into a separate library and keep your current library available.")
                    }
                    needsCode -> OutlinedTextField(
                        value = code, onValueChange = { code = it.take(256) }, enabled = !busy,
                        label = { Text("Recovery code") }, singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    manifest != null -> {
                        Text("${manifest.text("createdAt")} · ${receipt?.text("bytes")} bytes")
                        Text(if (manifest.text("encrypted") == "true") "Encrypted archive" else "Plain archive")
                        Text("Choose categories")
                        allCategories.forEach { category ->
                            ArchiveChoice(category, coverage.filter { it.text("category") == category },
                                category in categories, !busy) { checked ->
                                categories = if (checked) categories + category else categories - category
                            }
                        }
                        if (allNetworks.isNotEmpty()) Text("Choose networks")
                        allNetworks.forEach { network ->
                            ArchiveChoice(network, coverage.filter { it.text("network") == network },
                                network in networks, !busy) { checked ->
                                networks = if (checked) networks + network else networks - network
                            }
                        }
                    }
                }
            }
        },
        dismissButton = { TextButton(enabled = !busy, onClick = ::close) { Text(if (restored) "Done" else "Cancel") } },
        confirmButton = {
            when {
                restored -> TextButton(onClick = { openLibrary(archive.id); onClose() }) { Text("Open library") }
                prepared != null -> TextButton(enabled = !busy && (prepared?.text("selectedRows")?.toLongOrNull() ?: 0L) > 0, onClick = {
                    scope.launch {
                        val completed = request("unified.activate", buildJsonObject {
                            put("token", prepared!!.text("token"))
                        })
                        if (completed != null) { code = ""; restored = true }
                    }
                }) { Text("Restore into separate library") }
                manifest != null -> TextButton(enabled = !busy && hasSelection, onClick = {
                    scope.launch {
                        prepared = request("unified.prepare", buildJsonObject {
                            val verified = checkNotNull(receipt)
                            put("bytes", verified.getValue("bytes"))
                            put("digest", verified.getValue("digest"))
                            put("encrypted", manifest.getValue("encrypted"))
                            if (code.isNotEmpty()) put("code", code)
                            put("selection", buildJsonObject {
                                put("categories", JsonArray(categories.map(::JsonPrimitive)))
                                put("networks", JsonArray(networks.map(::JsonPrimitive)))
                            })
                        })
                    }
                }) { Text("Review restore") }
                needsCode -> TextButton(enabled = !busy && code.isNotBlank(),
                    onClick = { scope.launch { verify() } }) { Text("Verify") }
                issue != null -> TextButton(enabled = !busy, onClick = { scope.launch { verify() } }) { Text("Try again") }
            }
        },
    )
}

@Composable
private fun ArchiveChoice(
    name: String, rows: List<JsonObject>, selected: Boolean, enabled: Boolean, onSelect: (Boolean) -> Unit,
) {
    val count = rows.sumOf { it.text("rows").toLongOrNull() ?: 0L }
    BackupSelectionRow("${archiveLabel(name)} · $count", selected, enabled, onSelect)
}

private fun JsonObject.text(key: String): String = this[key]?.jsonPrimitive?.contentOrNull.orEmpty()
