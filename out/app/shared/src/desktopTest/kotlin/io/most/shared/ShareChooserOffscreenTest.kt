package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

/** Share to with a second share arriving before the first is done. Nothing leaves the fake core. */
class ShareChooserOffscreenTest {
    private class SharingCore : CoreClient {
        val sends = mutableListOf<Pair<Long, String>>()
        val answer = CompletableDeferred<Unit>()
        override val events: SharedFlow<JsonObject> = MutableSharedFlow()
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "hub.threads" -> MostJson.encodeToJsonElement(listOf(chat(11, "Garden group"), chat(12, "Book group")))
            "channel.features" -> MostJson.encodeToJsonElement(ChatFeatures(chat = true, send = true))
            "directory.prioritize_avatar" -> JsonNull
            "channel.send" -> {
                val chat = params.long("conversation_id")!!
                sends += chat to (params["text"] as JsonPrimitive).content
                answer.await()
                MostJson.encodeToJsonElement(Item(id = 100 + chat, conversationId = chat, fromMe = true))
            }
            else -> error("Unexpected call: $method")
        }

        private fun chat(id: Long, title: String) = Thread(id = "c:$id", conversationId = id, conversationKind = "group",
            title = title, networks = listOf("telegram"), accountIds = listOf("telegram:fictional"))
    }

    @AfterTest
    fun reset() {
        ShareHook.incoming.value = null
    }

    private fun OffscreenPageProbe.reviewBoth() {
        click("Garden group")
        click("Book group")
        click("Next (2)")
        awaitText("Share to 2 chats")
    }

    @Test
    fun aNewShareWaitsUntilTheRunningOneHasReachedEveryChat() = runTest {
        val core = SharingCore()
        val api = Api(core)
        ShareHook.incoming.value = SharedContent("First note")
        probePage({ ShareHost(api) }) {
            reviewBoth()
            click("Send")
            assertEquals(listOf(11L to "First note"), core.sends)
            val direct = SharedContent("Second note", destination = ShareDestination.Chat(13, "Reading group"))
            ShareHook.incoming.value = direct
            settle()
            core.answer.complete(Unit)
            awaitText("Done")
            assertEquals(listOf(11L to "First note", 12L to "First note"), core.sends)
            assertEquals(direct, ShareHook.incoming.value, "the newer share is still waiting")
        }
    }

    @Test
    fun aNewShareStartsItsOwnChooser() = runTest {
        val core = SharingCore()
        val api = Api(core)
        ShareHook.incoming.value = SharedContent("First note")
        probePage({ ShareHost(api) }) {
            reviewBoth()
            ShareHook.incoming.value = SharedContent("Second note")
            awaitText("Second note")
            assertFalse(shows("Share to 2 chats"), "the older share's chats are not carried over")
            assertFalse(shows("First note"))
            assertEquals(emptyList(), core.sends)
        }
    }
}
