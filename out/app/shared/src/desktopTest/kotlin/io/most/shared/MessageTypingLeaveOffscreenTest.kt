package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlin.test.Test
import kotlin.test.assertEquals

// Leaving a chat while typing (chat-networks.md "Typing indicators").
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class MessageTypingLeaveOffscreenTest {
    private class Typing {
        val requests = mutableListOf<Pair<Long, Boolean>>()
        var chat by mutableLongStateOf(17)
        var draft by mutableStateOf("")
        var canType by mutableStateOf(true)
        var open by mutableStateOf(true)
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("channel.typing", method)
                requests += params.long("conversation_id")!! to (params.getValue("typing") as JsonPrimitive).boolean
                return JsonNull
            }
        })
    }

    private fun typingTest(body: TestScope.(Typing, frames: () -> Unit) -> Unit) = runTest {
        val typing = Typing()
        val scene = ImageComposeScene(80, 80, Density(1f), coroutineContext = coroutineContext) {
            if (typing.open) TypingSender(typing.api, typing.chat, typing.draft, typing.canType)
        }
        var frameTime = 0L
        val frames = {
            repeat(2) {
                Snapshot.sendApplyNotifications()
                runCurrent()
                scene.render(frameTime).close()
                frameTime += 16_000_000L
                runCurrent()
            }
        }
        try {
            frames()
            body(typing, frames)
        } finally {
            scene.close()
        }
    }

    @Test
    fun leavingWhileTypingSendsStoppedOnce() = typingTest { typing, frames ->
        typing.draft = "Hi Alice"
        frames()
        assertEquals(listOf(17L to true), typing.requests)
        typing.open = false
        frames()
        assertEquals(listOf(17L to true, 17L to false), typing.requests)
    }

    @Test
    fun switchingChatsStopsTypingInTheOneThatWasLeft() = typingTest { typing, frames ->
        typing.draft = "Hi Alice"
        frames()
        Snapshot.withMutableSnapshot { typing.chat = 18; typing.canType = false }
        frames()
        assertEquals(listOf(17L to true, 17L to false), typing.requests)
    }

    @Test
    fun leavingSendsNothingWhenNotTyping() = typingTest { typing, frames ->
        typing.open = false
        frames()
        assertEquals(emptyList(), typing.requests)
        typing.open = true
        frames()
        typing.draft = "Hi Alice"
        frames()
        typing.draft = ""
        frames()
        assertEquals(listOf(17L to true, 17L to false), typing.requests)
        typing.open = false
        frames()
        assertEquals(listOf(17L to true, 17L to false), typing.requests)
    }

    @Test
    fun leavingAfterTypingWasSwitchedOffSendsNothing() = typingTest { typing, frames ->
        typing.draft = "Hi Alice"
        frames()
        typing.canType = false
        frames()
        typing.open = false
        frames()
        assertEquals(listOf(17L to true), typing.requests)
    }
}
