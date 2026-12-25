package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** An open Matter while messages change elsewhere, and after a read that failed. */
class FollowUpLiveReloadOffscreenTest {
    private class MatterCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        var reads = 0
        var pending: CompletableDeferred<Unit>? = null
        var fails = false

        override suspend fun call(method: String, params: JsonObject): JsonElement = MostJson.parseToJsonElement(when (method) {
            "accounts.list" -> "[]"
            "followups.mark_read" -> "{}"
            "followups.get" -> {
                reads++
                pending?.await()
                if (fails) throw CoreError("busy")
                """{"id":17,"revision":9,"title":"Fixture","status":"open",
                    "links":[{"kind":"chat","id":322,"title":"Trip chat"}],
                    "timeline":[{"revision":3,"sequence":41,"ts":10,"kind":"user","text":"First message"}]}"""
            }
            else -> error(method)
        })

        fun changed(conversation: Long) = events.tryEmit(buildJsonObject {
            put("type", "item.changed")
            put("conversation_id", conversation)
        })
    }

    private fun TestScope.matter(core: MatterCore, steps: FrameScene.() -> Unit) {
        val api = Api(core)
        frameScene(content = { FollowUpPage(api, "fixture-profile", 17, onBack = {}, onSource = { _, _ -> }) }, steps = steps)
    }

    @Test
    fun aMessageInAnUnrelatedChatReloadsTheMatterInPlace() = runTest {
        val core = MatterCore()
        matter(core) {
            assertTrue(shows("Fixture"))
            val before = core.reads
            core.pending = CompletableDeferred()
            core.changed(900)
            frame()
            assertEquals(before + 1, core.reads)
            assertTrue(shows("Fixture"), "the open Matter went blank")
        }
    }

    @Test
    fun aMessageInALinkedChatHidesTheMatterUntilItIsReadAgain() = runTest {
        val core = MatterCore()
        matter(core) {
            core.pending = CompletableDeferred()
            core.changed(322)
            frame()
            assertFalse(shows("Fixture"))
            core.pending?.complete(Unit)
            frame()
            assertTrue(shows("Fixture"))
        }
    }

    @Test
    fun aSuccessfulReadClearsTheLoadError() = runTest {
        val core = MatterCore().apply { fails = true }
        matter(core) {
            assertTrue(shows("Couldn't load this Matter."))
            core.fails = false
            core.changed(900)
            frame()
            assertTrue(shows("Fixture"))
            assertFalse(shows("Couldn't load this Matter."))
        }
    }

    @Test
    fun aMatterInTheBackgroundIsReadOnceOnReturn() = runTest {
        val core = MatterCore()
        val foreground = AppForeground.visible.value
        try {
            matter(core) {
                val before = core.reads
                AppForeground.set(false)
                repeat(5) { core.changed(900); frame() }
                assertEquals(before, core.reads)
                AppForeground.set(true)
                frame()
                assertEquals(before + 1, core.reads)
            }
        } finally {
            AppForeground.set(foreground)
        }
    }

    @Test
    fun onlyKnownOtherConversationsAreUnrelated() {
        fun link(kind: String, id: Long, conversation: Long = 0) = FollowUpLink(kind, id, conversation)
        fun matter(vararg links: FollowUpLink) = FollowUp(id = 17, revision = 1, title = "Fixture", status = "open", links = links.toList())
        assertFalse(matter().canShowFrom(5))
        assertTrue(matter(link("chat", 5)).canShowFrom(5))
        assertFalse(matter(link("chat", 6), link("person", 5)).canShowFrom(5))
        assertTrue(matter(link("message", 70, 5)).canShowFrom(5))
        assertFalse(matter(link("message", 5, 6)).canShowFrom(5))
        assertTrue(matter(link("message", 70)).canShowFrom(5), "a source without a conversation may be this one")
        val evidence = FollowUpEvidence(conversationId = 5, itemId = 70)
        assertTrue(matter().copy(evidence = listOf(evidence)).canShowFrom(5))
        val older = FollowUpThreadEntry(revision = 1, sequence = 2, ts = 3, kind = "user", links = listOf(link("chat", 5)))
        assertTrue(matter().canShowFrom(5, listOf(older)))
    }
}
