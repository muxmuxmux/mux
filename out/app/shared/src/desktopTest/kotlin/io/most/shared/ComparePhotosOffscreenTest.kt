package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Compare people's shared photo gallery while its photos change. */
class ComparePhotosOffscreenTest {
    private class Core : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        /** One photo per page. */
        var photos = listOf(photo(1), photo(2), photo(3))
        var failing = false
        var answers = CompletableDeferred(Unit)
        val cursors = mutableListOf<String>()
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            check(method == "people.compare_photos") { "Unexpected $method" }
            val cursor = (params["cursor"] as? JsonPrimitive)?.content.orEmpty()
            cursors += cursor
            answers.await()
            if (failing) throw CoreError("busy")
            val at = cursor.toIntOrNull() ?: 0
            return MostJson.encodeToJsonElement(ComparisonPhotoPage(enabled = true, photos = photos.drop(at).take(1),
                total = photos.size, nextCursor = if (at + 1 < photos.size) "${at + 1}" else ""))
        }
    }

    @Test
    fun aChangeKeepsThePagesAndTheOpenPhoto() = runTest {
        val core = Core()
        val api = Api(core)
        var revision by mutableIntStateOf(0)
        try {
            frameScene(content = { ComparisonPhotoGallery(api, "global", listOf(5, 6), emptyList(), revision) {} }) {
                click("Show more photos")
                frame()
                assertEquals(listOf("", "1"), core.cursors)
                openViewer(core.photos.take(2))

                core.cursors.clear()
                core.answers = CompletableDeferred()
                revision++
                frame()
                assertEquals(listOf(""), core.cursors)
                assertTrue(shows("3 photos together"), "the gallery was emptied during the read")
                assertNotNull(MediaViewerState.start, "the open photo closed")
                core.answers.complete(Unit)
                frame()
                assertEquals(listOf("", "1"), core.cursors, "the loaded pages were not read again")
                assertTrue(shows("Show more photos"))
                assertNotNull(MediaViewerState.start, "the open photo closed")

                core.photos = listOf(photo(1), photo(3))
                revision++
                frame()
                assertTrue(shows("2 photos together"))
                assertNull(MediaViewerState.start, "a photo that is no longer shared stayed open")
            }
        } finally { MediaViewerState.close() }
    }

    @Test
    fun photosFromBeforeAChangeGoWhenTheyCannotBeReadAgain() = runTest {
        val core = Core()
        val api = Api(core)
        var revision by mutableIntStateOf(0)
        try {
            frameScene(content = { ComparisonPhotoGallery(api, "global", listOf(5, 6), emptyList(), revision) {} }) {
                openViewer(core.photos.take(1))
                core.failing = true
                revision++
                frame()
                assertFalse(shows("3 photos together"))
                assertNull(MediaViewerState.start)
                core.failing = false
                click("Couldn\u2019t load photos. Retry")
                frame()
                assertTrue(shows("3 photos together"))
            }
        } finally { MediaViewerState.close() }
    }

    /** Opens the viewer as the gallery's own tiles do. */
    private fun openViewer(photos: List<GPhotosPersonPhoto>) = MediaViewerState.openList(
        viewerPhotos(photos, includeUnavailable = true).map { it.copy(key = "compare/global/5,6/" + it.key) }, 0)

    private companion object {
        fun photo(id: Long) = GPhotosPersonPhoto(taken = 1_797_674_400_000L, id = id, source = "device")
    }
}
