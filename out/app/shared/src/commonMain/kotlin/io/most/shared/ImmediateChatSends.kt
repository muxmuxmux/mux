package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.put
import kotlin.uuid.ExperimentalUuidApi
import kotlin.uuid.Uuid

internal const val NotQueued = "composer_not_queued"

internal data class ImmediateChatRoute(val conversationId: Long, val accountId: String, val profileId: String)

internal data class ImmediateChatSend(
    val id: String,
    val route: ImmediateChatRoute,
    val text: String,
    val file: PickedFile?,
    val reply: String?,
    val ts: Long,
    val status: String = "pending",
    val detail: String = "",
    val receipt: Long? = null,
) {
    val nativeId: String get() = "\$composer-$id:most.local"

    fun matches(item: Item): Boolean = item.fromMe && item.conversationId == route.conversationId &&
        item.accountId == route.accountId && (item.nativeId == nativeId || item.id == receipt)

    fun addTo(params: JsonObjectBuilder) {
        params.put("client_send_id", id)
        params.put("expected_account_id", route.accountId)
    }
}

/** UI previews are temporary. Their exact durable rows and provider states belong to Core. */
internal class ImmediateChatSends {
    private val previews = mutableStateListOf<ImmediateChatSend>()
    private class Lane(val mutex: Mutex = Mutex(), var senders: Int = 0)
    private val lanes = mutableMapOf<ImmediateChatRoute, Lane>()

    suspend fun <T> submitInOrder(route: ImmediateChatRoute, send: suspend () -> T): T {
        val lane = lanes.getOrPut(route) { Lane() }
        lane.senders++
        try {
            return lane.mutex.withLock { send() }
        } finally {
            if (--lane.senders == 0) lanes.remove(route)
        }
    }

    @OptIn(ExperimentalUuidApi::class)
    fun add(route: ImmediateChatRoute, text: String, file: PickedFile? = null, reply: String? = null): ImmediateChatSend {
        // Completed previews can expire when their conversation is never opened again.
        val now = nowMillis()
        previews.removeAll { it.receipt != null && now - it.ts > 30_000 }
        if (previews.size >= 128) throw CoreError("There are too many outstanding chat sends. Check the conversation.", NotQueued)
        return ImmediateChatSend(Uuid.random().toString().replace("-", ""), route, text, file, reply, now)
            .also { previews.add(it) }
    }

    fun acknowledged(attempt: ImmediateChatSend, item: Item) {
        val sameRoute = item.id > 0 && attempt.matches(item)
        if (sameRoute) update(attempt) { it.copy(receipt = item.id, status = item.sendStatus.ifBlank { "pending" }, detail = item.sendError) }
        else unconfirmed(attempt)
    }

    fun unconfirmed(attempt: ImmediateChatSend) = update(attempt) {
        it.copy(status = "uncertain", detail = "Check the conversation before sending it again.")
    }

    fun rejected(attempt: ImmediateChatSend, reason: String) = update(attempt) {
        it.copy(status = "failed", detail = reason)
    }

    fun remove(attempt: ImmediateChatSend) {
        previews.removeAll { it.id == attempt.id }
    }

    fun visible(routes: Collection<ImmediateChatRoute>, items: List<Item>): List<ImmediateChatSend> =
        previews.asReversed().filter { entry -> entry.route in routes && items.none(entry::matches) }

    fun reconcile(routes: Collection<ImmediateChatRoute>, items: List<Item>) {
        previews.removeAll { entry -> entry.route in routes && items.any(entry::matches) }
    }

    private fun update(attempt: ImmediateChatSend, change: (ImmediateChatSend) -> ImmediateChatSend) {
        val index = previews.indexOfFirst { it.id == attempt.id }
        if (index >= 0) previews[index] = change(previews[index])
    }
}

internal suspend fun Api.sendImmediateComposerText(
    route: ImmediateChatRoute, text: String, quote: Item?, openedAccountId: String? = null,
): Item {
    val attempt = immediateChatSends.add(route, text, reply = quote?.summary)
    var dispatching = false
    return try {
        immediateChatSends.submitInOrder(route) {
            dispatching = true
            sendMessage(route.conversationId, text, quote?.nativeId, profileId = route.profileId,
                openedAccountId = openedAccountId, immediate = attempt).also { immediateChatSends.acknowledged(attempt, it) }
        }
    } catch (e: Exception) {
        if (!dispatching) immediateChatSends.remove(attempt)
        else if (e is CoreError && e.code == NotQueued) immediateChatSends.rejected(attempt, e.message.orEmpty())
        else immediateChatSends.unconfirmed(attempt)
        if (e is CancellationException) throw e
        if (e is CoreError && e.code == NotQueued) throw e
        throw CoreError("Couldn’t confirm the message. Check the conversation before sending it again.")
    }
}

@Composable
internal fun immediateChatPreviews(api: Api, routes: Collection<ImmediateChatRoute>, items: List<Item>): List<ImmediateChatSend> {
    val visible = api.immediateChatSends.visible(routes, items)
    LaunchedEffect(api, routes, items) { api.immediateChatSends.reconcile(routes, items) }
    return visible
}

@Composable
internal fun ImmediateSendBubble(entry: ImmediateChatSend, dismiss: () -> Unit) {
    val account = entry.route.accountId
    val item = Item(0, accountId = account, conversationId = entry.route.conversationId, fromMe = true,
        ts = entry.ts, sendStatus = entry.status, sendError = entry.detail)
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.End) {
        MessageWithStatus(item, account.substringBefore(':'), accountLabel(LocalAccounts.current, account)) {
            Column(Modifier.widthIn(max = 300.dp).clip(RoundedCornerShape(14.dp))
                .background(MaterialTheme.colorScheme.primaryContainer).padding(8.dp)) {
                entry.reply?.takeIf(String::isNotBlank)?.let {
                    Text(it, style = MaterialTheme.typography.labelMedium, maxLines = 2)
                }
                entry.file?.let { file ->
                    Box(Modifier.heightIn(min = 36.dp, max = 180.dp), contentAlignment = Alignment.Center) {
                        val preview = rememberPickedPreview(file, 480)
                        if (preview is ContentLoad.Ready) Image(preview.content, file.name, contentScale = ContentScale.Fit)
                        else Text(file.name, maxLines = 2)
                    }
                }
                if (entry.text.isNotBlank()) Text(entry.text)
            }
        }
        if (entry.status == "failed" || entry.status == "uncertain") {
            TextButton(onClick = dismiss) { Text("Dismiss") }
        }
    }
}
