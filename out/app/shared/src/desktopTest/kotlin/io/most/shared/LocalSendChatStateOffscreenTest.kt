package io.most.shared

import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/** An open LocalSend chat shows the offers made to it (localsend.md "Receiving"). */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class LocalSendChatStateOffscreenTest {
    @Test
    fun anOfferThatArrivesDuringTheFirstReadIsShown() = runTest {
        val offer = """{"id":"o1","conversation_id":7,"device":{"fingerprint":"CD","alias":"Bob's laptop"},"verified":true}"""
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
        val first = CompletableDeferred<JsonElement>()
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("localsend.chat_state", method)
                reads++
                return if (reads == 1) first.await() else Json.parseToJsonElement("""{"offer":$offer}""")
            }
        })
        var state = LocalSendChatState()
        val scene = ImageComposeScene(100, 100, Density(1f), coroutineContext = coroutineContext) {
            state = rememberLocalSendChatState(api, 7, EverythingProfileId, active = true)
        }
        var nanos = 0L
        fun frames() = repeat(3) {
            scene.render(nanos).close()
            nanos += 16_000_000L
            runCurrent()
        }
        try {
            frames()
            assertEquals(1, reads)
            pushed.tryEmit(Json.parseToJsonElement("""{"type":"localsend.offer","offer":$offer}""").jsonObject)
            frames()
            assertNull(state.offer)
            first.complete(Json.parseToJsonElement("{}"))
            frames()
            assertEquals(2, reads)
            assertEquals("o1", state.offer?.id)
        } finally {
            scene.close()
        }
    }
}
