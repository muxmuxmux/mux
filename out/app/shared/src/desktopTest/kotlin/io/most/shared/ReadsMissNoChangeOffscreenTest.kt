package io.most.shared

import androidx.compose.material3.Text
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Pages that read the core once and then follow its events: a change during a read is shown too. */
class ReadsMissNoChangeOffscreenTest {
    /** Answers [method] with what [answer] gives when the call starts, once [gate] is open. */
    private class Core(private val method: String, private val answer: () -> JsonElement) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var gate = CompletableDeferred<Unit>()
        var reads = 0
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            if (method != this.method) return JsonNull
            reads++
            val given = answer()
            gate.await()
            return given
        }
        fun changed(type: String) = assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
    }

    @Test
    fun aPolicyChangedDuringItsFirstReadIsReadAgain() = runTest {
        val core = Core("approval.policy.get") { MostJson.encodeToJsonElement(ApprovalPolicyView()) }
        val api = Api(core)
        frameScene(content = { AssistantApprovalSettings(api) }) {
            assertEquals(1, core.reads)
            core.changed("approval.policy.changed")
            frame()
            core.gate.complete(Unit)
            frame()
            assertEquals(2, core.reads)
        }
    }

    @Test
    fun aDraftListChangedDuringItsFirstReadIsReadAgain() = runTest {
        var drafts = emptyList<EmailDraft>()
        val core = Core("email.drafts") { MostJson.encodeToJsonElement(drafts) }
        val api = Api(core)
        frameScene(content = { Text("Drafts: ${rememberEmailDrafts(api).value.size}") }) {
            drafts = listOf(EmailDraft("draft-1", "mail", listOf("alice@example.com"), subject = "Lunch"))
            core.changed("email.drafts.changed")
            frame()
            core.gate.complete(Unit)
            frame()
            assertTrue(shows("Drafts: 1"))
        }
    }

    @Test
    fun aBitchatStateDuringTheFirstReadReplacesItsOlderAnswer() = runTest {
        val core = Core("bitchat.status") { MostJson.encodeToJsonElement(BitchatStatus(enabled = true, nearby = 1)) }
        val api = Api(core)
        frameScene(content = { BitchatNearbyChip(api) }) {
            assertTrue(core.events.tryEmit(buildJsonObject {
                put("type", "bitchat.state")
                put("state", MostJson.encodeToJsonElement(BitchatStatus(enabled = true, nearby = 3)))
            }))
            frame()
            core.gate.complete(Unit)
            frame()
            assertTrue(shows("· 3 nearby"))
        }
    }

    @Test
    fun anEmailsNamesStayWhileAGraphChangeIsReadAndGoWithTheProfile() = runTest {
        var name = "Alice"
        val core = Core("email.display") {
            MostJson.encodeToJsonElement(EmailDisplay(contacts = mapOf("alice@example.com" to EmailHeaderContact(5, name))))
        }
        core.gate.complete(Unit)
        val api = Api(core)
        val email = Item(31, conversationId = 17, kind = "email")
        frameScene(content = {
            Text(rememberEmailDisplay(api, email).contacts.values.firstOrNull()?.name ?: "No names")
        }) {
            assertTrue(shows("Alice"))
            core.gate = CompletableDeferred()
            name = "Alice Example"
            core.changed("graph.changed")
            frame()
            assertTrue(shows("Alice"), "the header went blank while its names were read again")
            core.gate.complete(Unit)
            frame()
            assertTrue(shows("Alice Example"))

            core.gate = CompletableDeferred()
            core.changed("profiles.changed")
            frame()
            assertTrue(shows("No names"), "names of another profile stay while its own are read")
        }
    }

    @Test
    fun anImportRowFollowsItsOwnAccountOnly() {
        fun event(account: String?) = buildJsonObject {
            put("type", "directory.import_changed")
            account?.let { put("account_id", it) }
        }
        assertTrue(event("linkedin:alice").importChangedFor("linkedin:alice"))
        assertTrue(event(null).importChangedFor("linkedin:alice"))
        assertFalse(event("linkedin:bob").importChangedFor("linkedin:alice"))
        assertFalse(buildJsonObject { put("type", "account.changed") }.importChangedFor("linkedin:alice"))
    }
}
