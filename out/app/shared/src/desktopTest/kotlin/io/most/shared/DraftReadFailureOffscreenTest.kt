package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** A composer whose saved draft could not be read when it opened (views.md "Drafts"). */
class DraftReadFailureOffscreenTest {
    private class Core(@Volatile var saved: String) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        @Volatile var failing = true
        /** Drafts are written from another thread once the composer is gone. */
        val writes = CopyOnWriteArrayList<String>()
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "draft.get" -> if (failing) throw CoreError("busy") else buildJsonObject { put("text", saved) }
            "draft.set" -> {
                saved = assertNotNull(params["text"] as? JsonPrimitive).content
                writes += saved
                JsonNull
            }
            else -> error("Unexpected $method")
        }
        fun ready() = assertTrue(events.tryEmit(buildJsonObject { put("type", "core.ready") }))
    }

    @Test
    fun typingNeverReplacesADraftThatWasNotRead() = runTest {
        val core = Core("Lunch at noon?")
        val api = Api(core)
        lateinit var draft: DraftState
        frameScene(content = { draft = rememberDraft(api, conversationId = 17) }) {
            draft.value = "Or"
            frame()
            assertEquals(emptyList(), core.writes.toList(), "the unread draft was replaced")
            assertEquals("Or", draft.value)
            core.failing = false
            draft.value = "Or later"
            frame()
            assertEquals("Lunch at noon?\nOr later", draft.value)
            draft.value = ""
            frame()
            assertEquals(listOf("Lunch at noon?\nOr later", ""), core.writes.toList())
        }
    }

    @Test
    fun theDraftShowsOnceCoreIsReadyAndASentTextDoesNotClearIt() = runTest {
        val core = Core("Lunch at noon?")
        val api = Api(core)
        lateinit var draft: DraftState
        frameScene(content = { draft = rememberDraft(api, conversationId = 17) }) {
            draft.value = "Hello"
            draft.value = "" // Send takes the text out of the composer.
            frame()
            core.failing = false
            core.ready()
            frame()
            assertEquals("Lunch at noon?", draft.value)
            assertEquals(emptyList(), core.writes.toList())
        }
    }

    @Test
    fun textTypedBeforeLeavingJoinsTheUnreadDraft() = runTest {
        val core = Core("Lunch at noon?")
        val api = Api(core)
        var open by mutableStateOf(true)
        lateinit var draft: DraftState
        frameScene(content = { if (open) draft = rememberDraft(api, conversationId = 17) }) {
            draft.value = "Or later"
            frame()
            core.failing = false
            open = false
            frame()
            repeat(1_000) {
                if (core.writes.isEmpty()) java.lang.Thread.sleep(10)
            }
            assertEquals(listOf("Lunch at noon?\nOr later"), core.writes.toList())
        }
    }

    @Test
    fun anEmailsSubjectStaysTheFirstLineOfTheJoinedDraft() {
        fun draftOf(subject: String, body: String) = DraftState {}.also {
            SubjectDraft(it).apply { this.body = body; this.subject = subject }
        }
        fun joined(typed: DraftState, saved: DraftState): Pair<String, String> {
            val both = DraftState {}.also { it.local.value = typed.local.value.after(saved.local.value) }
            return SubjectDraft(both).let { it.subject to it.body }
        }
        assertEquals("Lunch" to "At noon?\nOr later", joined(draftOf("", "Or later"), draftOf("Lunch", "At noon?")))
        assertEquals("Dinner" to "At noon?\nOr later", joined(draftOf("Dinner", "Or later"), draftOf("Lunch", "At noon?")))
        assertEquals("Lunch" to "At noon?", joined(draftOf("Lunch", ""), draftOf("", "At noon?")))
        val alice = ChatMentionContext(17, GlobalProfileId, listOf(ChatMentionSpan("alice", 0, 6)))
        assertEquals(alice.shifted("At noon?\n".length), ComposerDraft("@Alice hi", alice).after(ComposerDraft("At noon?")).mentionContext)
    }
}
