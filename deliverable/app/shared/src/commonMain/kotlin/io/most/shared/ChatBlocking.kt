package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private enum class BlockingAction(val apiName: String, val title: String) {
    Block("block", "Block"),
    Unblock("unblock", "Unblock"),
    Report("block_report_spam", "Block and report spam"),
}

private data class BlockingRoute(val id: Long, val account: String, val network: String, val name: String)
private data class BlockingRequest(val profileId: String, val title: String, val routes: List<BlockingRoute>)
private data class BlockingChoice(val route: BlockingRoute, val action: BlockingAction)

private fun ChatFeatures.blockingActions(): List<BlockingAction> = when {
    !networkBlock -> emptyList()
    networkBlocked -> listOf(BlockingAction.Unblock)
    networkBlockReportSpam -> listOf(BlockingAction.Block, BlockingAction.Report)
    else -> listOf(BlockingAction.Block)
}

private fun ProfileState?.blockingScope(): String? = if (this?.loaded == false) null else this?.scopeId ?: EverythingProfileId

private suspend fun Api.blockingChoices(routes: List<BlockingRoute>): List<BlockingChoice> = routes.flatMap { route ->
    val actions = try {
        features(route.id).blockingActions()
    } catch (e: Exception) {
        e.rethrowCancellation()
        emptyList()
    }
    actions.map { BlockingChoice(route, it) }
}

internal class ChatBlockingActions(private val api: Api, private val scope: CoroutineScope) {
    private var request by mutableStateOf<BlockingRequest?>(null)

    @Composable
    fun ChannelItem(conv: Conversation, features: ChatFeatures, dismiss: () -> Unit) {
        val profile = LocalProfiles.current.blockingScope() ?: return
        val actions = features.blockingActions()
        val title = if (BlockingAction.Report in actions) "Report" else actions.singleOrNull()?.title ?: return
        val route = BlockingRoute(conv.id, conv.accountId, conv.network, conv.title)
        MenuItem(BlockingRequest(profile, title, listOf(route)), dismiss)
    }

    @Composable
    fun PersonItem(person: PersonDetail, channels: List<PersonChannel>, dismiss: () -> Unit) {
        val profile = LocalProfiles.current.blockingScope() ?: return
        if (person.isSelf) return
        val routes = channels.filter { channel ->
            channel.kind == "dm" && channel.network in setOf("gmessages", "telegram", "whatsapp")
        }.distinctBy { it.id }.map { BlockingRoute(it.id, it.accountId, it.network, it.title.ifBlank { person.displayName }) }
        if (routes.isEmpty()) return
        val accounts = LocalAccounts.current
        val choices by produceState(emptyList<BlockingChoice>(), profile, routes, accounts) {
            value = api.blockingChoices(routes)
        }
        val title = when {
            choices.isEmpty() -> return
            choices.any { it.action == BlockingAction.Report } -> "Report"
            choices.all { it.action == BlockingAction.Block } -> "Block"
            choices.all { it.action == BlockingAction.Unblock } -> "Unblock"
            else -> "Manage blocking"
        }
        MenuItem(BlockingRequest(profile, title, routes), dismiss)
    }

    @Composable
    private fun MenuItem(target: BlockingRequest, dismiss: () -> Unit) {
        DropdownMenuItem(
            leadingIcon = menuIcon(if (target.title == "Report") MenuGlyphs.Report else MenuGlyphs.Block),
            text = { Text("${target.title}…") },
            onClick = { dismiss(); request = target },
        )
    }

    @Composable
    fun Dialog() {
        val target = request ?: return
        val profile = LocalProfiles.current
        if (profile.blockingScope() != target.profileId) {
            LaunchedEffect(target) { request = null }
            return
        }
        BlockingDialog(api, scope, target, profile) { if (request == target) request = null }
    }
}

@Composable
private fun BlockingDialog(api: Api, scope: CoroutineScope, target: BlockingRequest, profile: ProfileState?, dismiss: () -> Unit) {
    val accounts = LocalAccounts.current
    var choices by remember(target) { mutableStateOf<List<BlockingChoice>?>(null) }
    var selected by remember(target) { mutableStateOf<BlockingChoice?>(null) }
    var failure by remember(target) { mutableStateOf<String?>(null) }
    var busy by remember(target) { mutableStateOf(false) }
    LaunchedEffect(api, target) {
        choices = api.blockingChoices(target.routes)
        selected = choices?.singleOrNull()
    }
    AlertDialog(
        onDismissRequest = { if (!busy) dismiss() },
        title = { Text(target.title) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                val available = choices
                when {
                    failure != null -> Text(failure.orEmpty(), color = MaterialTheme.colorScheme.error)
                    available == null -> Text("Checking available actions…")
                    available.isEmpty() -> Text("None of these chats can be blocked right now.")
                    else -> for (choice in available) {
                        val route = choice.route
                        val network = networkLabel(route.network)
                        val name = route.name.ifBlank { "this contact" }
                        val account = accounts.firstOrNull { it.id == route.account }?.let(::shortAccountName)
                        Row(
                            Modifier.fillMaxWidth().selectable(selected == choice, enabled = !busy, role = Role.RadioButton) { selected = choice }
                                .padding(vertical = 8.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            RadioButton(selected == choice, onClick = null, enabled = !busy)
                            Column(Modifier.padding(start = 10.dp)) {
                                Text("${choice.action.title} on $network", style = MaterialTheme.typography.bodyMedium)
                                Text(listOfNotNull(name, account).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                                if (choice.action == BlockingAction.Report) Text(
                                    "Google Messages requires blocking to report spam. This can share recent messages and sender details.",
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (failure != null || choices?.isEmpty() == true) {
                TextButton(onClick = dismiss) { Text("Done") }
            } else {
                val choice = selected
                TextButton(enabled = !busy && choice != null, onClick = {
                    if (!busy && choice != null && profile.blockingScope() == target.profileId) {
                        busy = true
                        scope.launch {
                            failure = runAction {
                                api.client.call("chat.blocking", buildJsonObject {
                                    put("conversation_id", choice.route.id)
                                    put("profile_id", target.profileId)
                                    put("action", choice.action.apiName)
                                })
                            }
                            busy = false
                            if (failure == null) dismiss()
                        }
                    }
                }) { Text(choice?.action?.title ?: "Confirm") }
            }
        },
        dismissButton = { if (failure == null && choices?.isEmpty() != true) TextButton(enabled = !busy, onClick = dismiss) { Text("Cancel") } },
    )
}
