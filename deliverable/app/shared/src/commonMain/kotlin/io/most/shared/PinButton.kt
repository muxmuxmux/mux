package io.most.shared

import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import kotlinx.coroutines.launch

/**
 * The channel view's pin action (views.md): it pins the thread the conversation belongs to, so a
 * 1:1 chat pins its person thread.
 */
@Composable
fun ThreadPinButton(api: Api, conversationId: Long) {
    var info by remember { mutableStateOf<ThreadInfo?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(conversationId) {
        suspend fun load() { info = try { api.threadOfConversation(conversationId) } catch (e: Exception) { e.rethrowCancellation(); null } }
        load()
        api.client.events.collect { if (it.isPeopleEvent()) load() }
    }
    val i = info ?: return
    TextButton(onClick = {
        scope.launch { info = try { if (i.pinned) api.unpin(i.threadId) else api.pin(i.threadId) } catch (e: Exception) { e.rethrowCancellation(); i } }
    }) { Text(if (i.pinned) "Unpin" else "Pin") }
}
