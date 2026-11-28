package io.most.desktop

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.*
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

private val timestamp = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT).withZone(ZoneId.systemDefault())

@Composable
internal fun ThreadPane(
    client: HostClient,
    row: JsonObject,
    accountScope: String,
    accounts: List<JsonObject>,
    generation: Int,
    connected: Boolean,
    modifier: Modifier,
    refresh: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var sources by remember { mutableStateOf(emptyList<JsonObject>()) }
    var messages by remember { mutableStateOf(emptyList<JsonObject>()) }
    var routeId by remember { mutableLongStateOf(0) }
    var error by remember { mutableStateOf("") }
    var menu by remember { mutableStateOf(false) }
    var olderThan by remember { mutableLongStateOf(0) }
    val route = sources.firstOrNull { it.number("id") == routeId }
    val account = accounts.firstOrNull { it.string("id") == route?.string("account_id") }
    val canReply = connected && when (route?.string("network")) {
        "imap" -> account?.flag("outgoing_smtp") == true
        "telegram" -> account != null
        else -> false
    }
    fun routeName(source: JsonObject): String {
        val linked = accounts.firstOrNull { it.string("id") == source.string("account_id") }
        val name = linked?.get("prefs").obj().string("label").ifBlank {
            linked?.string("remote_name").orEmpty().ifBlank { source.string("network") }
        }
        return "${source.string("title").ifBlank { "Conversation" }} · $name"
    }
    val conversationIds = (row["conversation_ids"] as? JsonArray)
        ?.mapNotNull { (it as? JsonPrimitive)?.longOrNull }.orEmpty()
        .ifEmpty { listOf(row.number("conversation_id")) }

    LaunchedEffect(connected, generation, conversationIds, accountScope, olderThan) {
        if (!connected) return@LaunchedEffect
        try {
            sources = conversationIds.mapNotNull { id ->
                client.call("conversation.get", conversationId(id)).obj()
                    .takeIf { it.number("id") == id && (accountScope.isBlank() || it.string("account_id") == accountScope) }
            }
            if (routeId == 0L && sources.size == 1) routeId = sources.single().number("id")
            val page = sources.flatMap { source ->
                client.call("channel.items", buildJsonObject {
                    put("conversation_id", source.number("id"))
                    put("limit", 50)
                    if (olderThan > 0) put("before_ts", olderThan)
                }).rows()
            }
            messages = (if (olderThan == 0L) page else page + messages)
                .distinctBy { it.number("id") }.sortedBy { it.number("ts") }
            error = ""
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            error = e.message.orEmpty()
        }
    }

    Column(modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(row.string("title").ifBlank { "Conversation" }, style = MaterialTheme.typography.headlineSmall)
        if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error)
        if (messages.isNotEmpty()) TextButton({ olderThan = messages.first().number("ts") }) { Text("Load older messages") }
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(messages, key = { it.number("id") }) { item ->
                val source = sources.firstOrNull { it.number("id") == item.number("conversation_id") }
                val sender = if (item.flag("from_me")) "You" else item.string("sender_name").ifBlank { "Sender" }
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(
                            listOfNotNull(sender, source?.let(::routeName),
                                item.number("ts").takeIf { it > 0 }?.let { timestamp.format(Instant.ofEpochMilli(it)) })
                                .joinToString(" · "),
                            style = MaterialTheme.typography.labelMedium,
                        )
                        val payload = item["payload"].obj()
                        val body = payload.string(if (item.string("kind") == "email") "text" else "body")
                            .ifBlank { item.string("summary") }
                        SelectionContainer { Text(body) }
                        item.string("send_status").takeIf { it.isNotBlank() }?.let { Text(it) }
                    }
                }
            }
        }
        Box {
            OutlinedButton({ menu = true }, enabled = sources.isNotEmpty()) {
                Text(route?.let { "Reply via ${routeName(it)}" } ?: "Choose a reply route")
            }
            DropdownMenu(menu, { menu = false }) {
                sources.forEach { source ->
                    DropdownMenuItem(text = { Text(routeName(source)) }, onClick = {
                        routeId = source.number("id")
                        menu = false
                    })
                }
            }
        }
        if (route != null) {
            key(routeId) {
                ReplyComposer(client, routeId, canReply, connected, scope, refresh)
            }
        }
    }
}

internal fun conversationId(id: Long) = buildJsonObject { put("conversation_id", id) }

@Composable
private fun ReplyComposer(
    client: HostClient,
    routeId: Long,
    canReply: Boolean,
    connected: Boolean,
    scope: kotlinx.coroutines.CoroutineScope,
    refresh: () -> Unit,
) {
    var draft by remember { mutableStateOf("") }
    var loaded by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var uncertain by remember { mutableStateOf(false) }
    var feedback by remember { mutableStateOf("") }

    LaunchedEffect(connected) {
        if (!connected || loaded) return@LaunchedEffect
        try {
            draft = client.call("draft.get", conversationId(routeId)).obj().string("text")
            loaded = true
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            feedback = e.message.orEmpty()
        }
    }

    fun act(send: Boolean) {
        val text = draft
        busy = true
        feedback = ""
        scope.launch {
            try {
                val result = client.call(if (send) "channel.send" else "draft.set", buildJsonObject {
                    put("conversation_id", routeId)
                    put("text", text)
                })
                when {
                    !send -> feedback = "Draft saved"
                    result.obj().string("send_status") in setOf("failed", "uncertain") -> {
                        uncertain = true
                        feedback = "Check the conversation before sending again."
                    }
                    else -> draft = ""
                }
                refresh()
            } catch (e: Exception) {
                if (e is CancellationException && e !is TimeoutCancellationException) throw e
                if (send) {
                    uncertain = true
                    feedback = "Send could not be confirmed. Check the conversation before sending again."
                } else feedback = e.message.orEmpty().ifBlank { "Could not save the draft." }
            } finally {
                busy = false
            }
        }
    }

    OutlinedTextField(
        draft, { draft = it }, Modifier.fillMaxWidth(), enabled = loaded && !busy,
        label = { Text("Reply") }, minLines = 2, maxLines = 5,
    )
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton({ act(false) }, enabled = connected && loaded && !busy) { Text("Save draft") }
        Button({ act(true) }, enabled = canReply && !busy && !uncertain && draft.isNotBlank()) { Text("Send") }
        if (uncertain) TextButton({ uncertain = false }) { Text("I checked the conversation") }
    }
    if (!canReply && connected) Text("Sending is unavailable on this route.")
    if (feedback.isNotBlank()) Text(feedback)
}
