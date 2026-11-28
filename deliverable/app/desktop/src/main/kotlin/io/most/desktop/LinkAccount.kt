package io.most.desktop

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.*

@Composable
internal fun LinkAccountDialog(client: HostClient, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var response by remember { mutableStateOf<JsonObject?>(null) }
    var networks by remember { mutableStateOf(emptyList<JsonObject>()) }
    var configuring by remember { mutableStateOf(false) }
    var apiId by remember { mutableStateOf("") }
    var apiHash by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val input = remember { mutableStateMapOf<String, String>() }
    val step = response?.get("step").obj()
    val type = step.string("type")
    val fields = step["user_input"].obj()["fields"].rows()
    val loginId = response?.string("login_id").orEmpty()

    suspend fun reload() {
        networks = client.call("networks.list").rows().filter { it.string("id") in setOf("imap", "telegram") }
    }
    fun action(block: suspend () -> Unit) {
        busy = true
        error = ""
        scope.launch {
            try {
                block()
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                error = e.message.orEmpty()
            } finally {
                busy = false
            }
        }
    }
    fun next(result: JsonObject) {
        input.clear()
        response = result
        error = result.string("error")
        if (result.flag("done")) onClose()
    }
    fun start(network: String, flow: String) = action {
        next(client.call("login.start", buildJsonObject {
            put("network", network)
            put("flow_id", flow)
        }).obj())
    }
    fun close() {
        if (busy) return
        if (loginId.isBlank()) onClose() else action {
            client.call("login.cancel", buildJsonObject { put("login_id", loginId) })
            onClose()
        }
    }

    LaunchedEffect(Unit) {
        try {
            reload()
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            error = e.message.orEmpty()
        }
    }

    AlertDialog(
        onDismissRequest = ::close,
        title = { Text("Link an account on this Mac") },
        text = {
            Column(
                Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                when {
                    configuring -> {
                        Text("Enter your Telegram application credentials.")
                        OutlinedTextField(apiId, { apiId = it }, label = { Text("API ID") }, singleLine = true)
                        OutlinedTextField(
                            apiHash, { apiHash = it }, label = { Text("API hash") }, singleLine = true,
                            visualTransformation = PasswordVisualTransformation(),
                        )
                        Button({
                            action {
                                client.call("telegram.configure", buildJsonObject {
                                    put("api_id", apiId.toInt())
                                    put("api_hash", apiHash.trim())
                                })
                                apiHash = ""
                                configuring = false
                                reload()
                            }
                        }, enabled = !busy && (apiId.toIntOrNull() ?: 0) > 0 && apiHash.isNotBlank()) {
                            Text("Configure Telegram")
                        }
                    }
                    response == null -> networks.forEach { network ->
                        val id = network.string("id")
                        val flows = network["flows"].rows().filter { id != "telegram" || it.string("id") == "phone" }
                        if (id == "telegram" && network.string("needs_config").isNotBlank()) {
                            OutlinedButton({ configuring = true }, enabled = !busy) { Text("Configure Telegram…") }
                        }
                        flows.forEach { flow ->
                            OutlinedButton({ start(id, flow.string("id")) }, enabled = !busy) {
                                Text(if (id == "imap") "Link IMAP mail…" else "Link Telegram by phone…")
                            }
                        }
                    }
                    else -> {
                        Text(step.string("instructions"))
                        if (type == "user_input") {
                            fields.forEach { field ->
                                val id = field.string("id")
                                val value = input[id] ?: field.string("default_value")
                                val options = (field["options"] as? JsonArray)?.map { it.jsonPrimitive.content }.orEmpty()
                                if (options.isNotEmpty()) {
                                    var optionsOpen by remember(id) { mutableStateOf(false) }
                                    Box {
                                        OutlinedButton({ optionsOpen = true }) { Text(value.ifBlank { field.string("name") }) }
                                        DropdownMenu(optionsOpen, { optionsOpen = false }) {
                                            options.forEach { option ->
                                                DropdownMenuItem(text = { Text(option) }, onClick = {
                                                    input[id] = option
                                                    optionsOpen = false
                                                })
                                            }
                                        }
                                    }
                                } else {
                                    val secret = field.string("type") == "password"
                                    OutlinedTextField(
                                        value, { input[id] = it }, Modifier.fillMaxWidth(), enabled = !busy,
                                        label = { Text(field.string("name")) }, singleLine = true,
                                        visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
                                        keyboardOptions = KeyboardOptions(keyboardType = if (secret) KeyboardType.Password else KeyboardType.Text),
                                    )
                                }
                            }
                        } else if (type != "display_and_wait") Text("This provider step is unavailable in the preview.")
                    }
                }
                if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error)
            }
        },
        confirmButton = {
            if (type == "user_input" || type == "display_and_wait") {
                Button({
                    action {
                        next(client.call(if (type == "user_input") "login.submit" else "login.wait", buildJsonObject {
                            put("login_id", loginId)
                            put("step_id", step.string("step_id"))
                            if (type == "user_input") putJsonObject("input") {
                                fields.forEach { field ->
                                    val id = field.string("id")
                                    put(id, input[id] ?: field.string("default_value"))
                                }
                            }
                        }).obj())
                    }
                }, enabled = !busy) { Text("Continue") }
            }
        },
        dismissButton = { TextButton(::close, enabled = !busy) { Text("Close") } },
    )
}
