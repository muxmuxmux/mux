package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Remote images in emails (email.md, Rendering): one prompt for a whole thread or person view.

/** Exact emails the user loaded once in each view, until the app restarts. */
object RemoteImagesSession {
    val loadedOnce = mutableStateMapOf<String, Set<Long>>()
}

data class RemoteImagesThread(val conversationId: Long, val accountId: String, val profileId: String) {
    fun contains(item: Item): Boolean = item.kind == "email" && item.conversationId == conversationId &&
        item.accountId == accountId && !item.archiveReadOnly
}

private suspend fun Api.remoteImagesThread(thread: RemoteImagesThread, always: Boolean? = null): Boolean {
    val response = client.call("email.remote_images_thread", buildJsonObject {
        put("conversation_id", thread.conversationId)
        put("account_id", thread.accountId)
        put("profile_id", thread.profileId)
        if (always != null) put("always", always)
    })
    val value = (response as? JsonObject)?.get("always_remote") as? JsonPrimitive
    return value?.takeUnless { it.isString }?.booleanOrNull ?: error("Invalid remote image status")
}

/**
 * Remote-image choices and blocked emails in one view. Only an exact email thread can restore
 * its own persistent choice. Contact approval refreshes the prepared email cache.
 */
class RemoteImagesScope(val viewKey: String, val thread: RemoteImagesThread? = null) {
    var version by mutableIntStateOf(0)
        private set
    private var threadChoice by mutableStateOf<Boolean?>(null)
    val alwaysInThread: Boolean get() = threadChoice == true
    val canChangeThreadChoice: Boolean get() = threadChoice != null
    private val blocked = mutableStateMapOf<Long, Long?>()

    val blockedItems: Set<Long> get() = blocked.keys - RemoteImagesSession.loadedOnce[viewKey].orEmpty()

    val permanentSenderId: Long? get() = blockedItems.map { blocked[it] }.toSet().singleOrNull()

    fun setBlocked(itemId: Long, isBlocked: Boolean, senderId: Long? = null) {
        if (isBlocked) blocked[itemId] = senderId else blocked.remove(itemId)
    }

    fun loadsOnce(itemId: Long): Boolean = itemId in RemoteImagesSession.loadedOnce[viewKey].orEmpty()

    fun loadsInThread(item: Item): Boolean = alwaysInThread && thread?.contains(item) == true

    fun applyThreadChoice(always: Boolean?) {
        threadChoice = if (thread == null) null else always
    }

    fun loadOnceHere(itemIds: Collection<Long>) {
        RemoteImagesSession.loadedOnce[viewKey] = RemoteImagesSession.loadedOnce[viewKey].orEmpty() + itemIds
    }

    fun approved() {
        EmailRenderCache.clearPrepared()
        blocked.clear()
        version++
    }
}

@Composable
fun rememberRemoteImages(viewKey: String, thread: RemoteImagesThread? = null, api: Api? = null): RemoteImagesScope =
    remember(viewKey, thread, api) { RemoteImagesScope(viewKey, thread) }

/** Shows the exact thread choice alongside per-message and verified-contact approvals. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun EmailImagesBanner(api: Api, scope: RemoteImagesScope) {
    val thread = scope.thread
    var savingThread by remember(api, scope) { mutableStateOf(false) }
    var error by remember(scope) { mutableStateOf<String?>(null) }
    LaunchedEffect(api, scope) {
        if (thread == null) return@LaunchedEffect
        try {
            scope.applyThreadChoice(api.remoteImagesThread(thread))
        } catch (e: Exception) {
            e.rethrowCancellation()
            scope.applyThreadChoice(null)
        }
    }
    // Kept while the banner hides itself, so a tap that empties it still finishes its request.
    val co = rememberCoroutineScope()
    val blocked = scope.blockedItems
    if (blocked.isEmpty() && !scope.alwaysInThread && error == null) return
    val senderId = scope.permanentSenderId
    Column(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 12.dp, vertical = 2.dp),
    ) {
        Text(error ?: if (scope.alwaysInThread) "Remote images always load in this thread" else "Remote images are blocked",
            style = MaterialTheme.typography.labelMedium,
            color = if (error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSecondaryContainer)
        FlowRow {
            if (blocked.isNotEmpty()) {
                TextButton(onClick = {
                    val items = blocked.toList()
                    error = null
                    scope.loadOnceHere(items)
                    // The core remembers these emails, so a shop email's product pictures load for its order.
                    co.launch { try { api.emailRemoteImagesOnce(items) } catch (e: Exception) { e.rethrowCancellation() } }
                }) { Text("Load once", style = MaterialTheme.typography.labelMedium) }
            }
            if (thread != null && scope.canChangeThreadChoice) {
                TextButton(enabled = !savingThread, onClick = {
                    val always = !scope.alwaysInThread
                    savingThread = true
                    error = null
                    co.launch {
                        try {
                            scope.applyThreadChoice(api.remoteImagesThread(thread, always))
                        } catch (e: Exception) {
                            e.rethrowCancellation()
                            scope.applyThreadChoice(null)
                            error = "Could not save remote image permission"
                        } finally {
                            savingThread = false
                        }
                    }
                }) {
                    Text(if (scope.alwaysInThread) "Stop always loading" else "Always load in this thread",
                        style = MaterialTheme.typography.labelMedium)
                }
            }
            if (senderId != null) TextButton(onClick = {
                val items = blocked.toList()
                co.launch {
                    try {
                        api.emailRemoteImages(items, senderId)
                        error = null
                        scope.approved()
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        error = "Could not save remote image permission"
                    }
                }
            }) { Text("Always for this contact", style = MaterialTheme.typography.labelMedium) }
        }
    }
}
