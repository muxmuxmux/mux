package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class FileImportStatus(
    val people: Int = 0,
    val at: Long = 0,
    val messages: Int = 0,
    val invitations: Int = 0,
    val exportState: String = "",
    val exportIssue: String = "",
    val exportDetail: String = "",
    val exportArchiveKey: String = "",
    val folderIssue: String = "",
    val skippedRows: Int = 0,
    val skippedSections: String = "",
    val match: ImportMatch? = null,
) {
    val needsAttention: Boolean get() = exportIssue.isNotBlank() || folderIssue.isNotBlank()

    fun requiresMetaArchiveType(network: String): Boolean =
        network in setOf("messenger", "instagram") && exportState in setOf("waiting", "complete")

    fun needsSetup(watching: Boolean?): Boolean =
        watching == false && at == 0L && exportState.isBlank() && !needsAttention

    fun folderIssueLabel(): String? = when (folderIssue) {
        "access" -> "Check export folder access"
        "unreadable" -> "Couldn't read the export file"
        else -> null
    }

    fun progressLabel(): String? {
        val exportWarning = when (exportIssue) {
            "sign_in" -> "Sign in to continue the import"
            "reauth_required" -> if (exportDetail == "checkpoint") "Complete verification with the provider to continue"
                else "Confirm your Facebook password to continue"
            "error" -> providerImportProblem(exportDetail)
            else -> null
        }
        val folderWarning = folderIssueLabel()
        if (exportWarning != null && folderWarning != null) return "$exportWarning · $folderWarning"
        return exportWarning ?: folderWarning ?: when {
            exportDetail == "reading" -> "Reading export…"
            exportState == "waiting" -> "Waiting for export"
            exportState == "connected" -> "Provider account verified. Check for ready exports."
            else -> null
        }
    }

    fun label(): String {
        if (at == 0L) return "Set up import"
        val records = buildList {
            if (people > 0 || messages == 0 && invitations == 0) {
                add("$people ${if (people == 1) "person" else "people"}")
            }
            if (messages > 0) add("$messages ${if (messages == 1) "message" else "messages"}")
            if (invitations > 0) add("$invitations ${if (invitations == 1) "invitation" else "invitations"}")
            addAll(skippedImportParts(skippedRows, skippedSections))
        }
        return (records + friendlyTime(at, MinuteClock.now)).joinToString(" · ")
    }
}

/** How an import's records matched the user's contacts (data-exports.md "Matching after an import"). */
@Serializable
internal data class ImportMatch(val joined: Int = 0, val suggested: Int = 0, val unmatched: Int = 0)

/** The import result's matching line, such as "2 joined contacts · 1 suggestion · 4 unmatched", or null. */
internal fun ImportMatch?.label(): String? {
    val m = this ?: return null
    if (m.joined + m.suggested + m.unmatched == 0) return null
    return listOf(
        "${m.joined} joined ${if (m.joined == 1) "a contact" else "contacts"}",
        "${m.suggested} ${if (m.suggested == 1) "suggestion" else "suggestions"}",
        "${m.unmatched} unmatched",
    ).joinToString(" · ")
}

internal fun fileImportNetwork(network: String): String? = when (network) {
    "linkedin", "linkedinexport" -> "linkedin"
    "messenger", "fbexport" -> "messenger"
    "instagram" -> "instagram"
    else -> null
}

internal fun isLegacyFileImport(network: String): Boolean = network == "fbexport" || network == "linkedinexport"

/** Reopens the same explicitly picked archive, including non-seekable document providers. */
internal interface PickedExport {
    suspend fun <T> withDescriptor(read: suspend (Int) -> T): T
}

@Composable
internal expect fun rememberProviderExportPicker(onPick: suspend (PickedExport) -> Unit, onError: (String) -> Unit): () -> Unit

@Composable
internal expect fun ExportFolderControls(
    api: Api, accountId: String, network: String, enabled: Boolean, chooseArchiveType: Boolean,
): suspend () -> Unit

/** Null until the saved folder setting has been checked. */
@Composable
internal expect fun exportFolderConfigured(accountId: String): Boolean?

internal expect suspend fun importDirectoryFile(
    api: Api, accountId: String, fd: Int, incremental: Boolean, ownerProfileDigest: String? = null,
): FileImportStatus

private data class FacebookFileReview(val file: PickedExport, val incremental: Boolean, val preview: FacebookOwnerPreview)

private suspend fun Api.fileImportStatus(id: String): FileImportStatus =
    client.request("directory.import_status", buildJsonObject { put("account_id", id) })

/** Whether an event may change [accountId]'s import status; one that names no account may change any. */
internal fun JsonObject.importChangedFor(accountId: String): Boolean {
    if (type() != "directory.import_changed") return false
    val changed = (this["account_id"] as? JsonPrimitive)?.content
    return changed == null || changed == accountId
}

internal fun accountImportLabels(
    network: String, status: FileImportStatus?, watching: Boolean?, legacy: Boolean, attentionText: String = "",
): Pair<String, String?> {
    val title = if (legacy) "Earlier $network Import" else "$network Import"
    val summary = status?.progressLabel() ?: attentionText.takeIf { status == null && it.isNotBlank() } ?: when {
        status != null && status.at > 0 -> status.label()
        watching == true -> "Watching export folder"
        !legacy && status?.needsSetup(watching) == true -> "Not set up"
        else -> null
    }
    return title to summary
}

@Composable
internal fun FileImportRow(api: Api, owner: Account, network: String, ownerLabel: String? = null,
    onOpen: (FileImportStatus) -> Unit,
) {
    val legacy = isLegacyFileImport(owner.network)
    val watching = if (legacy) false else exportFolderConfigured(owner.id)
    var status by remember(owner.id) { mutableStateOf<FileImportStatus?>(null) }
    LaunchedEffect(api, owner.id) {
        suspend fun load() {
            status = try { api.fileImportStatus(owner.id) } catch (e: Exception) { e.rethrowCancellation(); null }
        }
        api.client.refreshOnEvents({ it.importChangedFor(owner.id) }) { load() }
    }
    val provider = AccountExportGuide.forNetwork(network)?.provider ?: networkLabel(network)
    val importAttention = owner.attention?.takeIf { status == null && it.isProviderImportAttention() }
    val (title, summary) = accountImportLabels(provider, status, watching, legacy, importAttention?.text.orEmpty())
    val needsAttention = status?.needsAttention == true || importAttention != null
    val detail = listOfNotNull(ownerLabel, summary).joinToString(" · ").ifBlank { null }
    AccountImportEntry(title, detail, needsAttention,
        modifier = Modifier.testTag("account-provider-import-${owner.id}"), icon = { NetworkIcon(network, 20) },
        onOpen = { onOpen(status ?: FileImportStatus()) })
}

@Composable
internal fun AccountImportEntry(
    title: String, summary: String?, needsAttention: Boolean = false, modifier: Modifier = Modifier,
    icon: @Composable () -> Unit, onOpen: () -> Unit,
) {
    Row(modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClickLabel = "Open import", onClick = onOpen)
        .padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        icon()
        Column(Modifier.weight(1f).padding(start = 14.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge)
            if (summary != null) Text(summary, style = MaterialTheme.typography.bodySmall,
                color = if (needsAttention) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** The browser menu and Accounts both use the document picker, validation and Facebook review. */
@Composable
fun rememberLinkedProviderFileImport(
    api: Api, guide: AccountExportGuide, accountId: String, accountName: String,
    canImport: () -> Boolean, withArchiveRead: suspend (suspend () -> Unit) -> Unit,
    onBusy: (Boolean) -> Unit, onError: (String?) -> Unit, onImported: () -> Unit,
): () -> Unit {
    val picker = rememberDirectoryFilePicker(
        api, accountId, accountName, facebook = guide == AccountExportGuide.Facebook,
        isCurrent = canImport,
        checkAccount = {
            if (api.accounts().none { it.id == accountId && linkedProviderExportGuide(it, guide.network) == guide }) {
                throw CoreError("This import account is no longer linked. Reopen Imports and select the account again.")
            }
        },
        withArchiveRead = withArchiveRead, onBusy = onBusy, onError = onError, onImported = { onImported() },
    )
    // Provider downloads can cover only a date range; keep earlier Meta imports.
    return if (guide == AccountExportGuide.LinkedIn) picker.full else picker.monthly
}

private data class DirectoryFilePicker(val full: () -> Unit, val monthly: () -> Unit)

@Composable
private fun rememberDirectoryFilePicker(
    api: Api, accountId: String, accountName: String, facebook: Boolean, isCurrent: () -> Boolean,
    reviewTarget: Any? = accountId, holdReview: Boolean = true,
    withArchiveRead: suspend (suspend () -> Unit) -> Unit = { read -> read() },
    checkAccount: suspend () -> Unit = {}, onBusy: (Boolean) -> Unit, onError: (String?) -> Unit,
    onImported: (FileImportStatus) -> Unit,
): DirectoryFilePicker {
    val scope = rememberCoroutineScope()
    var reading by remember(api, accountId) { mutableStateOf(false) }
    var review by remember(api, accountId, reviewTarget) { mutableStateOf<FacebookFileReview?>(null) }
    fun startReading(): Boolean {
        if (reading || review != null || !isCurrent()) return false
        reading = true
        onBusy(true)
        onError(null)
        return true
    }
    fun finishReading() {
        reading = false
        onBusy(holdReview && review != null)
    }
    suspend fun importFile(file: PickedExport, incremental: Boolean, ownerProfileDigest: String? = null) {
        if (!startReading()) return
        try {
            withArchiveRead {
                checkAccount()
                if (!isCurrent()) return@withArchiveRead
                val status = file.withDescriptor { importDirectoryFile(api, accountId, it, incremental, ownerProfileDigest) }
                onImported(status)
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            onError(e.message ?: "Couldn’t read this archive.")
        } finally {
            finishReading()
        }
    }
    suspend fun picked(file: PickedExport, incremental: Boolean) {
        if (!facebook) {
            importFile(file, incremental)
            return
        }
        if (!startReading()) return
        try {
            withArchiveRead {
                checkAccount()
                if (!isCurrent()) return@withArchiveRead
                val preview = file.withDescriptor { api.previewFacebookOwner(accountId, it) }
                if (isCurrent()) review = FacebookFileReview(file, incremental, preview)
            }
        } finally {
            finishReading()
        }
    }
    fun dismissReview() {
        review = null
        onBusy(false)
    }
    review?.let { pending ->
        var includeOwner by remember(pending) { mutableStateOf(false) }
        val consent = pending.preview.chosenDigest(includeOwner)
        AlertDialog(
            onDismissRequest = { if (!reading) dismissReview() },
            title = { Text("Review Facebook export") },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    Text(accountName.ifBlank { "Selected Facebook account" })
                    if (pending.preview.people > 0) Text("${pending.preview.people} friends in this export")
                    FacebookOwnerImportChoice(pending.preview, includeOwner) { includeOwner = it }
                    if (pending.preview.people == 0 && !pending.preview.canInclude)
                        Text("This export has no data available to import for this account.")
                }
            },
            confirmButton = {
                TextButton(enabled = isCurrent() && !reading && (pending.preview.people > 0 || consent != null), onClick = {
                    dismissReview()
                    scope.launch(start = CoroutineStart.UNDISPATCHED) { importFile(pending.file, pending.incremental, consent) }
                }) { Text("Import") }
            },
            dismissButton = { TextButton(onClick = ::dismissReview, enabled = !reading) { Text("Cancel") } },
        )
    }
    val pick = rememberProviderExportPicker(onPick = { picked(it, incremental = false) }, onError = onError)
    val pickMonthly = rememberProviderExportPicker(onPick = { picked(it, incremental = true) }, onError = onError)
    return DirectoryFilePicker(pick, pickMonthly)
}

@Composable
internal fun FileImportPanel(api: Api, accountId: String, network: String, onDone: () -> Unit,
    legacy: Boolean = false, accountName: String = "") {
    val guide = AccountExportGuide.forNetwork(network)
    var status by remember(accountId) { mutableStateOf(FileImportStatus()) }
    var activityError by remember(accountId) { mutableStateOf<String?>(null) }
    var error by remember(accountId) { mutableStateOf<String?>(null) }
    var busy by remember(accountId) { mutableStateOf(false) }
    var forgetting by remember(accountId) { mutableStateOf(false) }
    var viewArchive by remember(accountId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val active = LocalScreenActive.current
    val selectedProfile = LocalProfiles.current?.active
    val target = accountId to selectedProfile
    val visibleTarget by rememberUpdatedState(target.takeIf { active })
    val facebook = network == "messenger" && !legacy
    val ownerProfile = rememberFacebookImportedOwner(api, accountId, facebook)
    suspend fun load() {
        try {
            status = api.fileImportStatus(accountId)
            activityError = null
        } catch (e: Exception) {
            e.rethrowCancellation()
            activityError = "Couldn’t read import status"
            return
        }
    }
    LaunchedEffect(api, accountId) {
        api.client.refreshOnEvents({ it.importChangedFor(accountId) }) { load() }
    }
    val (pick, pickMonthly) = rememberDirectoryFilePicker(api, accountId, accountName, facebook,
        isCurrent = { visibleTarget == target }, reviewTarget = target.takeIf { active }, holdReview = false,
        onBusy = { busy = it }, onError = { error = it },
        onImported = { status = it })
    val browser = LocalUriHandler.current
    val watching = if (legacy) false else exportFolderConfigured(accountId)
    val canSetUp = !legacy && guide != null
    val chooseArchiveType = !legacy && status.requiresMetaArchiveType(network)
    val setupFirst = canSetUp && status.needsSetup(watching)
    fun openSetup() {
        if (guide != null) {
            error = null
            runCatching {
                browser.openUri(guide.url)
            }.onFailure { error = "Couldn’t open the ${guide.provider} export page" }
        }
    }
    val startSetup = { openSetup() }
    val title = "${guide?.provider ?: networkLabel(network)} Import"

    if (viewArchive) {
        LinkedInArchivePanel(api, accountId, status, onBack = { viewArchive = false })
        return
    }
    var stopWatching: suspend () -> Unit = {}
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        if (setupFirst) Button(onClick = startSetup, enabled = !busy) { Text("Start browser setup") }
        if (!legacy) {
            val label = when {
                busy -> "Reading…"
                chooseArchiveType -> "Choose full archive"
                else -> "Choose file"
            }
            if (setupFirst) TextButton(onClick = pick, enabled = !busy) { Text(label) }
            else Button(onClick = pick, enabled = !busy) { Text(label) }
            if (chooseArchiveType) {
                TextButton(onClick = pickMonthly, enabled = !busy) { Text("Choose monthly archive") }
                Text("Use the monthly option for a date-limited export. It keeps people from earlier imports.",
                    style = MaterialTheme.typography.bodySmall)
            }
        }
        if (canSetUp && !setupFirst) TextButton(onClick = startSetup, enabled = !busy) { Text("Start browser setup") }
        status.progressLabel()?.let { label ->
            Text(label, style = MaterialTheme.typography.bodySmall,
                color = if (status.needsAttention) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (status.at > 0L) Text(status.label(), style = MaterialTheme.typography.bodySmall)
        if (status.at > 0L) status.match.label()?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
        ownerProfile?.let { FacebookImportedOwnerDetails(it, accountName) }
        (error ?: activityError)?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (legacy) {
            Text("This import was saved before imports belonged to individual accounts.")
        } else if (network == "linkedin") {
            guide?.let { Text(it.instructions) }
            Text("Mux imports connections, messages and invitations from the ZIP. New exports may omit connection emails, companies and job titles.")
            Text("When LinkedIn emails you, download the archive within 72 hours. Choose the ZIP or Connections.csv, or save it in your export folder.")
        } else if (network == "instagram") {
            guide?.let { Text(it.instructions) }
            if (!chooseArchiveType) Text("When Meta has prepared the export, choose the ZIP or save it in your export folder.")
        } else {
            guide?.let { Text(it.instructions) }
            if (!chooseArchiveType) Text("When Facebook makes the archive available, choose the ZIP or friends JSON, or save it in your export folder.")
        }
        if (!legacy) stopWatching = ExportFolderControls(api, accountId, network, enabled = !busy, chooseArchiveType = chooseArchiveType)
        if (network == "linkedin" && (status.messages > 0 || status.invitations > 0)) {
            TextButton(onClick = { viewArchive = true }, enabled = !busy) { Text("View archive") }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            if (status.at > 0L || status.exportState.isNotBlank()) {
                TextButton(onClick = { forgetting = true }, enabled = !busy) { Text("Forget") }
            }
            TextButton(onClick = onDone, enabled = !busy) { Text("Done") }
        }
    }
    if (forgetting) AlertDialog(
        onDismissRequest = { forgetting = false },
        title = { Text("Forget this import?") },
        text = { Text("Mux stops export setup and removes imported people, facts and archive history. Your live chats stay here.") },
        confirmButton = { TextButton(onClick = {
            forgetting = false
            busy = true
            error = null
            scope.launch {
                try {
                    stopWatching()
                    status = api.client.request("directory.remove_import", buildJsonObject { put("account_id", accountId) })
                    if (guide != null) AccountExportBrowserHook.forgetSetup?.invoke(guide, accountId)
                    if (legacy) onDone()
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = "Couldn't forget this import"
                } finally {
                    busy = false
                }
            }
        }) { Text("Forget") } },
        dismissButton = { TextButton(onClick = { forgetting = false }) { Text("Cancel") } },
    )
}

internal fun skippedImportParts(rows: Int, sections: String): List<String> = buildList {
    if (rows > 0) add("$rows ${if (rows == 1) "row" else "rows"} skipped")
    sections.split(',').mapNotNull {
        when (it) {
            "connections.csv" -> "connections"
            "messages.csv" -> "messages"
            "invitations.csv" -> "invitations"
            else -> null
        }
    }.takeIf { it.isNotEmpty() }?.let { add("couldn’t read ${it.joinToString(", ")}") }
}
