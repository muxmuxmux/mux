package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.graphics.ImageBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.uuid.ExperimentalUuidApi
import kotlin.uuid.Uuid

internal data class StoryMediaSource(val blobRef: String, val kind: String)

internal fun GraphStory.mediaSource(): StoryMediaSource? =
    StoryMediaSource(blobRef, kind).takeIf { !stub && blobRef.isNotBlank() && (kind == "image" || kind == "video") }

internal data class StoryMedia(
    val path: String?,
    val image: ImageBitmap? = null,
    val lookupFailure: StoryVideoFailure? = null,
)

internal suspend fun resolveStoryMedia(api: Api, source: StoryMediaSource): StoryMedia {
    val lookup = withTimeoutOrNull(8_000) {
        try {
            api.mediaPath("mxc://most.local/${source.blobRef}").orEmpty()
        } catch (e: Exception) {
            e.rethrowCancellation()
            ""
        }
    }
    val path = lookup?.takeIf { it.isNotBlank() }
    if (path == null) {
        return StoryMedia(null, lookupFailure = if (lookup == null) StoryVideoFailure.CacheLookupTimeout else StoryVideoFailure.CacheLookup)
    }
    val image = if (source.kind == "image") withContext(Dispatchers.Default) {
        loadImageUpright(path, 2048) ?: loadImageFile(path, 2048)
    } else null
    return StoryMedia(path, image)
}

internal data class StoryProviderTarget(val key: String, val personId: Long)

internal data class StoryLoadRequest(val target: StoryProviderTarget, val retry: Int)

internal data class StoryLoadFailure(val request: StoryLoadRequest, val message: String, val canRetry: Boolean)

@OptIn(ExperimentalUuidApi::class)
internal suspend fun watchStoryLoad(
    client: CoreClient,
    activeProfile: String,
    profileId: String?,
    requests: Flow<StoryLoadRequest?>,
    onFailure: (StoryLoadFailure?) -> Unit,
) = coroutineScope {
    val viewer = Uuid.random().toString()
    val viewerParam = buildJsonObject { put("viewer", viewer) }
    var registered = false
    var load: Job? = null
    fun fail(request: StoryLoadRequest, error: Exception? = null) {
        val code = (error as? CoreError)?.code
        val message = when (code) {
            "instagram_story_busy" -> "Instagram is already checking for stories. Try again shortly."
            "instagram_story_spaced" -> "Instagram story requests are spaced. Wait a moment and retry."
            "instagram_story_paused" -> "Story requests are paused for this Instagram account."
            "instagram_story_gone" -> "This story changed. Reopen the viewer to see the latest stories."
            else -> "Couldn’t load this story"
        }
        onFailure(StoryLoadFailure(request, message, canRetry = code != "instagram_story_gone"))
    }
    suspend fun clearSelection() {
        if (!registered) return
        try {
            client.call("graph.story.clear", viewerParam)
            registered = false
        } catch (e: Exception) {
            e.rethrowCancellation()
        }
    }
    try {
        requests.collect { request ->
            load?.cancel()
            onFailure(null)
            if (request == null) {
                clearSelection()
                return@collect
            }
            val target = request.target
            val params = buildJsonObject {
                put("viewer", viewer)
                put("active_profile_id", activeProfile)
                put("person_id", target.personId)
                put("key", target.key)
                if (profileId != null) put("profile_id", profileId)
            }
            registered = true
            val selection = try {
                client.request<Long>("graph.story.select", params)
            } catch (e: Exception) {
                currentCoroutineContext().ensureActive()
                clearSelection()
                fail(request, e)
                return@collect
            }
            // The collector remains free to cancel via Core even if a native load call is blocked.
            load = launch {
                try {
                    client.call("graph.story.load", buildJsonObject {
                        params.forEach { (key, value) -> put(key, value) }
                        put("selection", selection)
                    })
                    // The feed update removes this stub from the selection and cancels this wait.
                    delay(5_000)
                    fail(request)
                } catch (e: Exception) {
                    currentCoroutineContext().ensureActive()
                    fail(request, e)
                }
            }
        }
    } finally {
        load?.cancel()
        withContext(NonCancellable) { clearSelection() }
    }
}

internal fun GraphStory.providerLoadTarget(): StoryProviderTarget? =
    if (stub && personId > 0 && key.isNotBlank() && (network == "messenger" || network == "telegram" || network == "instagram"))
        StoryProviderTarget(key, personId) else null

internal fun GraphStory.providerPrefetchTarget(): StoryProviderTarget? =
    if (network == "messenger") providerLoadTarget() else null

/** Resolving the current stub can free the provider read slot for the next item. */
internal data class StoryMediaInterest(val currentKey: String, val currentIsStub: Boolean, val next: StoryProviderTarget?)

@OptIn(ExperimentalUuidApi::class)
@Composable
internal fun rememberStoryMediaCache(api: Api): StoryMediaCache {
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId
    val activeProfile = profiles?.active ?: GlobalProfileId
    val cache = remember(api, profileId, activeProfile) { StoryMediaCache() }
    val foreground by AppForeground.visible.collectAsState()
    val enabled = foreground && profiles?.loaded != false
    LaunchedEffect(cache, enabled) {
        if (!enabled) return@LaunchedEffect
        val viewer = Uuid.random().toString()
        var issued = false
        try {
            snapshotFlow { cache.interest }.collect { interest ->
                if (interest?.next == null && !issued) return@collect
                issued = true
                try {
                    api.client.call("graph.story.prefetch", buildJsonObject {
                        put("viewer", viewer)
                        put("active_profile_id", activeProfile)
                        if (profileId != null) put("profile_id", profileId)
                        if (interest != null) put("current_key", interest.currentKey)
                        interest?.next?.let { next ->
                            put("key", next.key)
                            put("person_id", next.personId)
                        }
                    })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
            }
        } finally {
            if (issued) withContext(NonCancellable) {
                runCatching { api.client.call("graph.story.prefetch.cancel", buildJsonObject { put("viewer", viewer) }) }
            }
        }
    }
    return cache
}

/** Keeps only the media the viewer can reach next, without mounting another player. */
internal class StoryMediaCache {
    private val prepared = mutableStateMapOf<StoryMediaSource, StoryMedia>()
    var interest by mutableStateOf<StoryMediaInterest?>(null)

    fun get(source: StoryMediaSource): StoryMedia? = prepared[source]

    fun retain(sources: List<StoryMediaSource>) {
        for (source in prepared.keys.toSet() - sources.toSet()) prepared.remove(source)
    }

    suspend fun prepare(api: Api, sources: List<StoryMediaSource>) {
        for (source in sources) {
            if (source in prepared) continue
            val media = resolveStoryMedia(api, source)
            if (media.path != null && (source.kind == "video" || media.image != null)) prepared[source] = media
        }
    }
}
