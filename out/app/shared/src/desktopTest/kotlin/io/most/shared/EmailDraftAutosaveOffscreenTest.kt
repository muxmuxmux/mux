package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** A new email's draft while its dialog is typed in, closed, sent and discarded (email.md "Drafts"). */
class EmailDraftAutosaveOffscreenTest {
    private val message = 3 // To, Cc, Subject, Message
    private val saved = EmailDraft("draft-1", "mail", listOf("alice@example.com"), subject = "Lunch", body = "Noon?")

    private class DraftCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        val calls = mutableListOf<Pair<String, JsonObject>>()
        var saving: CompletableDeferred<Unit>? = null
        var sending = CompletableDeferred<Unit>()
        var savesFinished = 0

        fun bodies(method: String) = calls.filter { it.first == method }.map { (it.second["body"] as? JsonPrimitive)?.content }
        fun ids(method: String) = calls.filter { it.first == method }
            .map { ((it.second["id"] ?: it.second["draft_id"]) as? JsonPrimitive)?.content }

        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method to params
            return when (method) {
                "email.draft.set" -> {
                    saving?.await()
                    savesFinished++
                    MostJson.encodeToJsonElement(EmailDraft("draft-1", "mail"))
                }
                "email.draft.delete" -> JsonNull
                "email.compose" -> {
                    sending.await()
                    MostJson.encodeToJsonElement(Item(8, accountId = "mail", kind = "email"))
                }
                else -> error("unexpected $method")
            }
        }
    }

    private fun TestScope.newEmail(core: DraftCore, draft: EmailDraft?, steps: FrameScene.(open: () -> Boolean) -> Unit) {
        var open by mutableStateOf(true)
        val api = Api(core)
        frameScene(content = {
            if (open) EmailComposeDialog(api, reply = null, onDismiss = { open = false }, draft = draft)
        }) { steps { open } }
    }

    @Test
    fun closingRightAfterTypingKeepsTheLastWords() = runTest {
        val core = DraftCore().apply { saving = CompletableDeferred() }
        newEmail(core, saved) { open ->
            type("Noon at the usual place?", message)
            frame()
            click("Close")
            frame()
            assertFalse(open())
            assertEquals(listOf<String?>("Noon at the usual place?"), core.bodies("email.draft.set"))
            assertEquals(listOf<String?>("draft-1"), core.ids("email.draft.set"))
            core.saving?.complete(Unit)
            frame()
            assertEquals(1, core.savesFinished, "the save was abandoned when the dialog closed")
        }
    }

    @Test
    fun anUntouchedDraftIsNotSavedAgain() = runTest {
        val core = DraftCore()
        newEmail(core, saved) {
            pass(2_000)
            click("Close")
            frame()
            assertEquals(emptyList(), core.calls.map { it.first })
        }
    }

    @Test
    fun typingAfterClearingTheDraftStartsANewOne() = runTest {
        val core = DraftCore()
        newEmail(core, saved.copy(subject = "")) {
            type("", message)
            frame()
            pass(900)
            type("Dinner instead?", message)
            frame()
            pass(900)
            assertEquals(listOf<String?>("", "Dinner instead?"), core.bodies("email.draft.set"))
            assertEquals(listOf("draft-1", null), core.ids("email.draft.set"))
        }
    }

    @Test
    fun typingDuringTheFirstSaveContinuesTheSameDraft() = runTest {
        val core = DraftCore().apply { saving = CompletableDeferred() }
        newEmail(core, null) {
            type("Noon", message)
            frame()
            pass(900)
            assertEquals(1, core.calls.size)
            type("Noon at the usual place?", message)
            frame()
            pass(900)
            assertEquals(1, core.calls.size, "a second save started before the first returned the draft's ID")
            core.saving?.complete(Unit)
            frame()
            pass(900)
            assertEquals(listOf<String?>("Noon", "Noon at the usual place?"), core.bodies("email.draft.set"))
            assertEquals(listOf(null, "draft-1"), core.ids("email.draft.set"))
        }
    }

    @Test
    fun aSendInFlightSavesNoDraft() = runTest {
        val core = DraftCore()
        newEmail(core, saved) { open ->
            type("Noon at the usual place?", message)
            frame()
            click("Send", times = 2)
            frame()
            pass(2_000)
            assertEquals(listOf("email.compose"), core.calls.map { it.first })
            assertEquals(listOf<String?>("draft-1"), core.ids("email.compose"))
            core.sending.complete(Unit)
            frame()
            pass(2_000)
            assertFalse(open())
            assertEquals(listOf("email.compose"), core.calls.map { it.first }, "a sent email came back as a draft")
        }
    }

    @Test
    fun aSendThatWaitsForADraftSaveGoesToTheRecipientsAtTheTap() = runTest {
        val core = DraftCore().apply { saving = CompletableDeferred() }
        newEmail(core, saved) {
            type("Noon at the usual place?", message)
            frame()
            pass(900)
            assertEquals(listOf("email.draft.set"), core.calls.map { it.first })
            click("Send")
            frame()
            type("bob@example.com", 0)
            frame()
            core.saving?.complete(Unit)
            frame()
            val send = core.calls.single { it.first == "email.compose" }.second
            assertEquals<JsonElement?>(JsonArray(listOf(JsonPrimitive("alice@example.com"))), send["to"])
            assertEquals<JsonElement?>(JsonPrimitive("Noon at the usual place?"), send["body"])
        }
    }

    @Test
    fun aFailedSendKeepsTheTypedTextAsTheDraft() = runTest {
        val core = DraftCore()
        newEmail(core, saved) { open ->
            type("Noon at the usual place?", message)
            frame()
            click("Send")
            frame()
            pass(2_000)
            core.sending.completeExceptionally(IllegalStateException("The mail server refused the message"))
            frame()
            assertTrue(open())
            assertEquals(1, core.bodies("email.compose").size)
            assertEquals(listOf<String?>("Noon at the usual place?"), core.bodies("email.draft.set"))
        }
    }

    @Test
    fun discardingRightAfterTypingLeavesNoDraft() = runTest {
        val core = DraftCore()
        newEmail(core, saved) { open ->
            type("Never mind", message)
            frame()
            click("Discard")
            frame()
            pass(2_000)
            assertFalse(open())
            assertEquals(listOf("email.draft.delete"), core.calls.map { it.first })
        }
    }
}
