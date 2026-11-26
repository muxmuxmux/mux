package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.decodeFromJsonElement

@Serializable
enum class QaDestination(val label: String) {
    @SerialName("inbox") Inbox("Inbox"),
    @SerialName("map") Map("Map"),
    @SerialName("calendar") Calendar("Calendar"),
    @SerialName("graph") Graph("Graph"),
    @SerialName("accounts") Accounts("Accounts"),
    @SerialName("settings") Settings("Settings"),
    @SerialName("new-conversation") NewConversation("New conversation"),
    @SerialName("qa") Checklist("QA checklist"),
}

@Serializable
data class QaItem(
    val id: String,
    val description: String,
    val destination: QaDestination,
    val instructions: String? = null,
)

@Serializable
private data class QaManifest(
    val schemaVersion: Int = 1,
    val buildId: String,
    val items: List<JsonElement> = emptyList(),
)

@Serializable
internal data class QaProgress(
    val pending: List<QaItem> = emptyList(),
    val dismissed: Set<String> = emptySet(),
) {
    fun include(items: List<QaItem>) =
        copy(pending = (items + pending).distinctBy { it.id }.filterNot { it.id in dismissed })

    fun dismiss(id: String) = copy(
        pending = pending.filterNot { it.id == id },
        dismissed = dismissed + id,
    )
}

private val qaJson = Json { ignoreUnknownKeys = true }
private val qaId = Regex("[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}")

internal fun qaBuildItems(manifestText: String?, fallbackBuildId: String, versionName: String): List<QaItem> {
    val manifest = manifestText?.let { runCatching { qaJson.decodeFromString<QaManifest>(it) }.getOrNull() }
        ?.takeIf { it.schemaVersion == 1 && qaId.matches(it.buildId) }
    val items = manifest?.items.orEmpty().mapNotNull { entry ->
        runCatching { qaJson.decodeFromJsonElement<QaItem>(entry) }.getOrNull()
            ?.takeIf { qaId.matches(it.id) && it.description.isNotBlank() }
    }
    val buildKey = if (manifest == null) "local:$fallbackBuildId" else "release:${manifest.buildId}"
    val buildLabel = manifest?.let { "$versionName, ${it.buildId}" } ?: "$versionName, local $fallbackBuildId"
    val smokeTest = QaItem(
        id = "build:$buildKey",
        description = "Check that this build ($buildLabel) opens the Inbox.",
        destination = QaDestination.Inbox,
        instructions = "Confirm the Inbox loads and you can scroll it when it has entries.",
    )
    return (items + smokeTest).distinctBy { it.id }
}

class QaChecklist(
    manifestText: String?,
    fallbackBuildId: String,
    versionName: String,
    savedProgress: String?,
    private val saveProgress: (String) -> Unit,
) {
    private var progress by mutableStateOf(
        (savedProgress?.let { runCatching { qaJson.decodeFromString<QaProgress>(it) }.getOrNull() }
            ?: QaProgress()).include(qaBuildItems(manifestText, fallbackBuildId, versionName))
    )

    val pending: List<QaItem> get() = progress.pending

    init {
        val updated = qaJson.encodeToString(progress)
        if (updated != savedProgress) saveProgress(updated)
    }

    fun dismiss(id: String) {
        if (pending.none { it.id == id }) return
        progress = progress.dismiss(id)
        saveProgress(qaJson.encodeToString(progress))
    }
}

internal fun QaDestination.screen(): Screen = when (this) {
    QaDestination.Inbox, QaDestination.Calendar -> Screen.Hub
    QaDestination.Map -> Screen.GraphMap()
    QaDestination.Graph -> Screen.GraphNetwork()
    QaDestination.Accounts -> Screen.Accounts
    QaDestination.Settings -> Screen.Settings
    QaDestination.NewConversation -> Screen.NewConversation
    QaDestination.Checklist -> Screen.Qa
}
