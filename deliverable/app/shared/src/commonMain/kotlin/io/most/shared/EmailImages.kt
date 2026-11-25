package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Row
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

// Remote images in emails (email.md, Rendering): one prompt for a whole thread or person view.

/** Views whose remote images the user loaded once, until the app restarts. */
object RemoteImagesSession {
    val loadedOnce = mutableStateMapOf<String, Boolean>()
}

/**
 * The remote-image state of one thread or person view: whether the user loaded them once here, an
 * approval counter that makes bubbles fetch again after "Always for this contact", and which emails
 * still have blocked images.
 */
class RemoteImagesScope(val viewKey: String) {
    val loadOnce: Boolean get() = RemoteImagesSession.loadedOnce[viewKey] == true
    var version by mutableIntStateOf(0)
        private set
    private val blocked = mutableStateMapOf<Long, Boolean>()

    val blockedItems: Set<Long> get() = blocked.keys

    fun setBlocked(itemId: Long, isBlocked: Boolean) {
        if (isBlocked) blocked[itemId] = true else blocked.remove(itemId)
    }

    fun loadOnceHere() {
        RemoteImagesSession.loadedOnce[viewKey] = true
    }

    fun approved() {
        EmailRenderCache.clearPrepared()
        blocked.clear()
        version++
    }
}

@Composable
fun rememberRemoteImages(viewKey: String): RemoteImagesScope = remember(viewKey) { RemoteImagesScope(viewKey) }

/**
 * The banner at the top of a timeline when any email in it has blocked remote images. "Load once"
 * covers every email of this view for the session; "Always for this contact" approves the people (or
 * senders) of the blocked emails in the core. Tracking pixels stay removed either way.
 */
@Composable
fun EmailImagesBanner(api: Api, scope: RemoteImagesScope) {
    val blocked = scope.blockedItems
    if (blocked.isEmpty() || scope.loadOnce) return
    var error by remember { mutableStateOf<String?>(null) }
    val co = rememberCoroutineScope()
    Row(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 12.dp, vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(error ?: "Remote images are blocked", style = MaterialTheme.typography.labelMedium,
            color = if (error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSecondaryContainer,
            modifier = Modifier.weight(1f))
        TextButton(onClick = {
            val items = blocked.toList()
            scope.loadOnceHere()
            // The core remembers these emails, so a shop email's product pictures load for its order.
            co.launch { try { api.emailRemoteImagesOnce(items) } catch (e: Exception) { e.rethrowCancellation() } }
        }) { Text("Load once", style = MaterialTheme.typography.labelMedium) }
        TextButton(onClick = {
            val items = blocked.toList()
            co.launch {
                try {
                    api.emailRemoteImages(items, always = true)
                    scope.approved()
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = e.message
                }
            }
        }) { Text("Always for this contact", style = MaterialTheme.typography.labelMedium) }
    }
}

/** The contact profile's "Remote images: always load · Revoke" row, shown only when approved. */
@Composable
fun RemoteImagesProfileRow(api: Api, personId: Long) {
    var always by remember(personId) { mutableStateOf(false) }
    val co = rememberCoroutineScope()
    LaunchedEffect(personId) {
        always = try { api.emailRemoteImagesPerson(personId).alwaysRemote } catch (e: Exception) { e.rethrowCancellation(); false }
    }
    if (!always) return
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        Text("Remote images: always load", style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
        TextButton(onClick = {
            co.launch {
                try {
                    always = api.emailRemoteImagesPerson(personId, revoke = true).alwaysRemote
                    EmailRenderCache.clearPrepared()
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
            }
        }) { Text("Revoke") }
    }
}
