package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MessageMenuViewerOffscreenTest {
    @Test
    fun aSeparateViewerDismissesTheOpenMessageMenuUntilTheUserReopensIt() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = error("Unexpected read: $method")
        })
        val message = Item(1, conversationId = 2, kind = "message", summary = "🙂")
        val replies = mutableListOf<Long>()
        val actions = MessageActions(
            ChatFeatures(reply = true, react = true), onReply = { replies += it.id },
            onEdit = { error("Unexpected edit") }, onReact = { _, _ -> error("Unexpected reaction") },
            onDelete = { error("Unexpected delete") }, onQuoteTap = { error("Unexpected quote") }, onSender = null,
        )
        MediaViewerState.close()
        try {
            buttonScene({
                MessageRow(api, message, isGroup = false, reveal = rememberTimeReveal(), actions = actions)
            }) {
                longPress(message.summary)
                frame()
                assertTrue(shows("Reply"))

                MediaViewerState.openFile("fixture-photo.jpg", "image/jpeg", "Fixture photo")
                frame()
                assertFalse(shows("Reply"))
                longPress(message.summary)
                frame()
                assertFalse(shows("Reply"))

                MediaViewerState.close()
                frame()
                assertFalse(shows("Reply"))
                longPress(message.summary)
                frame()
                press("Reply")
                assertEquals(listOf(message.id), replies)
            }
        } finally {
            MediaViewerState.close()
        }
    }
}
