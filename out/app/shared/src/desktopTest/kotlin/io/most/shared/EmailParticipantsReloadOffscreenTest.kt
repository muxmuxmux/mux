package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

/** How often an open email thread reads its participants (email.md "Thread participants"). */
class EmailParticipantsReloadOffscreenTest {
    @Test
    fun aBurstOfChangesSharesReadsAndTheLastOneIsSeen() = runTest {
        val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
        val gate = CompletableDeferred<Unit>()
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = changes
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("email.thread_participants", method)
                val read = ++reads
                gate.await()
                return MostJson.parseToJsonElement("""{"first_item_id":$read}""")
            }
        })
        fun changed(conversation: Long) = changes.tryEmit(buildJsonObject {
            put("type", "item.changed")
            put("conversation_id", conversation)
        })
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        var shown: EmailThreadScope? = null
        try {
            frameScene(content = { shown = rememberEmailThreadParticipants(api, 15) }) {
                assertEquals(1, reads)
                repeat(20) { changed(15); frame() }
                assertEquals(1, reads)
                gate.complete(Unit)
                frame()
                assertEquals(2, reads)
                assertEquals(2L, shown?.participants?.firstItemId)
                changed(16)
                frame()
                assertEquals(2, reads)

                AppForeground.set(false)
                repeat(5) { changed(15); frame() }
                assertEquals(2, reads)
                AppForeground.set(true)
                frame()
                // One read was already waiting for the app, and the changes behind it share another.
                assertEquals(4, reads)
                assertEquals(4L, shown?.participants?.firstItemId)
            }
        } finally {
            AppForeground.set(foreground)
        }
    }
}
