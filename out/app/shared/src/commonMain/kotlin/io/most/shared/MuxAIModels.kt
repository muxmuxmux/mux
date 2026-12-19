package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuAnchorType
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Choosing a mux assistant model from the provider's own list (mux-ai.md "Choosing a model"). Typing a model
// id is only the "Custom model id…" fallback.

@Serializable
data class MuxAIModel(val id: String = "", val name: String = "")

@Serializable
data class MuxAIModelList(
    val models: List<MuxAIModel> = emptyList(),
    /** muxai.models: the account's saved model, else the first listed. */
    val current: String = "",
    /** muxai.discover_models: the base URL that answered, to save. */
    val baseUrl: String = "",
    val certificate: MuxAIEndpointCertificate? = null,
)

@Serializable
data class MuxAIEndpointCertificate(
    val origin: String,
    val sha256: String,
    @SerialName("replaces_sha256") val replacesSha256: String = "",
)

@Serializable
private data class MuxAIEndpointCertificateCheck(val certificate: MuxAIEndpointCertificate? = null)

internal fun JsonObjectBuilder.putEndpointCertificate(certificate: MuxAIEndpointCertificate?) {
    if (certificate != null) put("certificate", buildJsonObject {
        put("origin", certificate.origin)
        put("sha256", certificate.sha256)
        if (certificate.replacesSha256.isNotBlank()) put("replaces_sha256", certificate.replacesSha256)
    })
}

internal suspend fun Api.muxAIEndpointCertificate(baseUrl: String, id: String): MuxAIEndpointCertificate? =
    if (baseUrl.startsWith("https://", ignoreCase = true)) {
        client.request<MuxAIEndpointCertificateCheck>("muxai.endpoint_certificate", buildJsonObject {
            put("base_url", baseUrl)
            if (id.isNotBlank()) put("id", id)
        }).certificate
    } else null

internal suspend fun Api.muxAITrustEndpointCertificate(id: String, certificate: MuxAIEndpointCertificate) {
    client.call("muxai.trust_endpoint_certificate", buildJsonObject {
        put("id", id)
        putEndpointCertificate(certificate)
    })
}

suspend fun Api.muxAIModels(id: String): MuxAIModelList =
    client.request("muxai.models", buildJsonObject { put("id", id) })

/** Lists an endpoint's models before it is saved. The key is used for this request only. */
suspend fun Api.muxAIDiscoverModels(baseUrl: String, key: String): MuxAIModelList =
    muxAIDiscoverModels(baseUrl, key, certificate = null)

internal suspend fun Api.muxAIDiscoverModels(
    baseUrl: String,
    key: String,
    id: String = "",
    action: MuxAIEndpointKeyAction? = null,
    certificate: MuxAIEndpointCertificate?,
): MuxAIModelList = client.request("muxai.discover_models", buildJsonObject {
    put("base_url", baseUrl)
    if (id.isNotBlank()) put("id", id)
    if (action != null) put("key_action", action.id)
    if (action == null || action == MuxAIEndpointKeyAction.Replace) put("key", key)
    putEndpointCertificate(certificate)
})

@Composable
internal fun MuxAIEndpointCertificateDialog(certificate: MuxAIEndpointCertificate, onAllow: () -> Unit, onDecline: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDecline,
        title = { Text("Allow this HTTPS certificate?") },
        text = {
            val context = if (certificate.replacesSha256.isBlank()) "${certificate.origin} uses a self-signed certificate."
            else "${certificate.origin} presented a different self-signed certificate."
            Text("$context Compare its SHA-256 fingerprint " +
                "with the certificate on your server before allowing it.\n\n${certificate.sha256}")
        },
        confirmButton = { TextButton(onClick = onAllow) { Text("Allow") } },
        dismissButton = { TextButton(onClick = onDecline) { Text("Don't allow") } },
    )
}

suspend fun Api.muxAISetModel(id: String, model: String) {
    client.call("muxai.set_model", buildJsonObject { put("id", id); put("model", model) })
}

/** The model list as the dropdown shows it. */
sealed interface MuxAIModelsState {
    /** Nothing asked yet, e.g. no base URL entered. */
    data object Idle : MuxAIModelsState
    data object Loading : MuxAIModelsState
    data class Loaded(val models: List<MuxAIModel>) : MuxAIModelsState
    /** The provider's own message. */
    data class Failed(val message: String) : MuxAIModelsState

    /** The listed models, empty unless loaded. */
    val listed: List<MuxAIModel> get() = (this as? Loaded)?.models.orEmpty()
}

/** One step of a model list load. */
sealed interface MuxAIModelsEvent {
    data object Cleared : MuxAIModelsEvent
    data object Started : MuxAIModelsEvent
    data class Listed(val models: List<MuxAIModel>) : MuxAIModelsEvent
    data class Failed(val message: String?) : MuxAIModelsEvent
}

/** The next model list state. A failure with no message still says something. */
fun MuxAIModelsState.after(e: MuxAIModelsEvent): MuxAIModelsState = when (e) {
    MuxAIModelsEvent.Cleared -> MuxAIModelsState.Idle
    MuxAIModelsEvent.Started -> MuxAIModelsState.Loading
    is MuxAIModelsEvent.Listed -> MuxAIModelsState.Loaded(e.models.filter { it.id.isNotBlank() }.distinctBy { it.id })
    is MuxAIModelsEvent.Failed -> MuxAIModelsState.Failed(e.message?.trim().orEmpty().ifBlank { "The models could not be listed." })
}

/**
 * The dropdown's entries: the listed models, and a chosen model the list lacks (a custom id, or a
 * model the provider no longer lists) kept first so the current choice always shows.
 */
fun muxAIModelOptions(models: List<MuxAIModel>, chosen: String): List<MuxAIModel> {
    val c = chosen.trim()
    return if (c.isEmpty() || models.any { it.id == c }) models else listOf(MuxAIModel(c, c)) + models
}

/** The name shown for model [id]: the provider's display name when listed, else the id. */
fun muxAIModelName(models: List<MuxAIModel>, id: String): String =
    models.firstOrNull { it.id == id }?.name?.ifBlank { null } ?: id

/** Whether the add form can list models yet: an http or https URL with a host. */
fun muxAIDiscoverable(baseUrl: String): Boolean {
    val u = baseUrl.trim()
    val rest = when {
        u.startsWith("https://", ignoreCase = true) -> u.substring(8)
        u.startsWith("http://", ignoreCase = true) -> u.substring(7)
        else -> return false
    }
    val host = rest.substringBefore('/').substringBefore('?').substringBefore('#')
    return host.isNotBlank() && !host.contains(' ') && !host.endsWith(':') && !host.startsWith(':')
}

/**
 * The model the add form holds after a list arrives: the user's choice while still listed or typed
 * as a custom id, else the first listed model, else nothing.
 */
fun muxAIPickAfterList(models: List<MuxAIModel>, chosen: String, custom: Boolean): String = when {
    chosen.isNotBlank() && (custom || models.any { it.id == chosen }) -> chosen
    else -> models.firstOrNull()?.id.orEmpty()
}

/** The status line under the dropdown, or null when the list is there. */
fun muxAIModelsStatus(state: MuxAIModelsState, idleHint: String = ""): String? = when (state) {
    MuxAIModelsState.Idle -> idleHint.ifBlank { null }
    MuxAIModelsState.Loading -> "Loading models…"
    is MuxAIModelsState.Failed -> state.message
    is MuxAIModelsState.Loaded -> if (state.models.isEmpty()) "No models listed" else null
}

/**
 * The model dropdown: the listed models, a status with Retry while loading, failed or empty, and
 * "Custom model id…" last. [compact] draws a text anchor instead of a field; [icon] draws the
 * composer's model icon button, described by [iconLabel].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MuxAIModelDropdown(
    state: MuxAIModelsState,
    selected: String,
    onSelect: (String) -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
    compact: Boolean = false,
    enabled: Boolean = true,
    idleHint: String = "",
    onOpen: () -> Unit = {},
    icon: Boolean = false,
    iconLabel: String = "Choose model",
) {
    var expanded by remember { mutableStateOf(false) }
    var custom by remember { mutableStateOf(false) }
    val options = muxAIModelOptions(state.listed, selected)
    val shown = if (selected.isBlank()) "Choose a model" else muxAIModelName(options, selected)
    val status = muxAIModelsStatus(state, idleHint)
    val canRetry = state is MuxAIModelsState.Failed || (state is MuxAIModelsState.Loaded && state.models.isEmpty())
    Column(modifier) {
        ExposedDropdownMenuBox(expanded, onExpandedChange = { open ->
            if (enabled) {
                expanded = open
                if (open) onOpen()
            }
        }) {
            if (icon) {
                Box(Modifier.menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable, enabled).size(40.dp),
                    contentAlignment = Alignment.Center) {
                    Icon(Glyphs.Model, contentDescription = iconLabel, modifier = Modifier.size(20.dp),
                        tint = if (enabled) MaterialTheme.colorScheme.onSurfaceVariant
                        else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.38f))
                }
            } else if (compact) {
                Text("$shown ▾", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable, enabled).padding(vertical = 6.dp))
            } else {
                OutlinedTextField(shown, {}, readOnly = true, singleLine = true, enabled = enabled,
                    label = { Text("Model") },
                    trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded) },
                    modifier = Modifier.menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable, enabled).fillMaxWidth())
            }
            ExposedDropdownMenu(expanded, onDismissRequest = { expanded = false }, matchAnchorWidth = !compact && !icon) {
                if (status != null) {
                    DropdownMenuItem(text = {
                        Text(status, style = MaterialTheme.typography.bodySmall,
                            color = if (state is MuxAIModelsState.Failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                    }, onClick = {}, enabled = false)
                }
                if (canRetry) DropdownMenuItem(text = { Text("Retry") }, onClick = { expanded = false; onRetry() })
                for (m in options) {
                    DropdownMenuItem(text = {
                        Column {
                            Text(m.name.ifBlank { m.id }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (m.name.isNotBlank() && m.name != m.id) Text(m.id, style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }, leadingIcon = { RadioButton(selected = m.id == selected, onClick = null) },
                        onClick = { expanded = false; if (m.id != selected) onSelect(m.id) })
                }
                HorizontalDivider()
                DropdownMenuItem(text = { Text("Custom model id…", style = MaterialTheme.typography.bodySmall) },
                    onClick = { expanded = false; custom = true })
            }
        }
        if (!compact && !icon && status != null) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Text(status, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f),
                    color = if (state is MuxAIModelsState.Failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                if (canRetry) TextButton(onClick = onRetry) { Text("Retry") }
            }
        }
    }
    if (custom) {
        var text by remember { mutableStateOf(selected) }
        AlertDialog(onDismissRequest = { custom = false },
            title = { Text("Custom model id") },
            text = {
                OutlinedTextField(text, { text = it }, singleLine = true, label = { Text("Model id") },
                    supportingText = { Text("Exactly as the provider names it.") })
            },
            confirmButton = {
                TextButton(enabled = text.isNotBlank(), onClick = { custom = false; onSelect(text.trim()) }) { Text("Use") }
            },
            dismissButton = { TextButton(onClick = { custom = false }) { Text("Cancel") } })
    }
}

/** A saved provider's model list, loaded on demand and reloaded on Retry. */
@Stable
class MuxAIProviderModels {
    var state by mutableStateOf<MuxAIModelsState>(MuxAIModelsState.Idle)
    var current by mutableStateOf("")
    var certificate by mutableStateOf<MuxAIEndpointCertificate?>(null)
        private set

    suspend fun load(api: Api, providerId: String) {
        certificate = null
        state = state.after(MuxAIModelsEvent.Started)
        state = try {
            val list = api.muxAIModels(providerId)
            if (list.current.isNotBlank()) current = list.current
            certificate = list.certificate
            if (list.certificate == null) state.after(MuxAIModelsEvent.Listed(list.models))
            else MuxAIModelsState.Failed("Verify the endpoint's HTTPS certificate to list models.")
        } catch (e: Exception) {
            e.rethrowCancellation()
            state.after(MuxAIModelsEvent.Failed(e.message))
        }
    }

    fun declineCertificate() {
        certificate = null
        state = MuxAIModelsState.Failed("The HTTPS certificate wasn't allowed.")
    }

    suspend fun allowCertificate(api: Api, providerId: String, approved: MuxAIEndpointCertificate) {
        if (certificate != approved) return
        certificate = null
        state = MuxAIModelsState.Loading
        try {
            api.muxAITrustEndpointCertificate(providerId, approved)
            load(api, providerId)
        } catch (e: Exception) {
            e.rethrowCancellation()
            state = state.after(MuxAIModelsEvent.Failed(e.message))
        }
    }
}

/**
 * A saved provider's model dropdown. Choosing saves the provider's model for the next turn and
 * calls [onChanged]. [eager] lists the models at once; otherwise on first open.
 */
@Composable
fun MuxAIProviderModelPicker(
    api: Api,
    provider: MuxAIProvider,
    onChanged: () -> Unit,
    onError: (String?) -> Unit = {},
    modifier: Modifier = Modifier,
    compact: Boolean = false,
    eager: Boolean = !compact,
    icon: Boolean = false,
    models: MuxAIProviderModels = remember(provider.id) { MuxAIProviderModels() },
) {
    val scope = rememberCoroutineScope()
    var tries by remember(provider.id) { mutableIntStateOf(if (eager) 1 else 0) }
    LaunchedEffect(provider.id, tries) { if (tries > 0) models.load(api, provider.id) }
    val selected = if (provider.kind == "endpoint") provider.model else provider.model.ifBlank { models.current }
    MuxAIModelDropdown(models.state, selected, modifier = modifier, compact = compact, enabled = provider.ready,
        icon = icon, iconLabel = muxAIModelButtonLabel(muxAIModelName(models.state.listed, selected)),
        onOpen = { if (models.state == MuxAIModelsState.Idle) tries++ },
        onRetry = { tries++ },
        onSelect = { model ->
            scope.launch {
                try {
                    api.muxAISetModel(provider.id, model); onError(null); onChanged()
                } catch (e: Exception) {
                    e.rethrowCancellation(); onError(e.message)
                }
            }
        })
    models.certificate?.let { certificate ->
        MuxAIEndpointCertificateDialog(certificate,
            onAllow = { scope.launch { models.allowCertificate(api, provider.id, certificate) } },
            onDecline = models::declineCertificate)
    }
}

/** The icon-style model picker's spoken label: "Choose model, now gpt-test", or "Choose model". */
fun muxAIModelButtonLabel(model: String): String =
    if (model.isBlank()) "Choose model" else "Choose model, now $model"
