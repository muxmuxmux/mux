package io.most.shared

import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** What a page shows after a read or an action fails, and after the next one works. */
class PageErrorsOffscreenTest {
    /** Answers with [answer] and lets a test push events. */
    private class ScriptedCore(private val answer: suspend (String, JsonObject) -> JsonElement) : CoreClient {
        val calls = mutableListOf<String>()
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method
            return answer(method, params)
        }
        fun push(type: String) = assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
    }

    @Test
    fun myAddressesClearsALoadErrorButKeepsAnActionsError() = runTest {
        var failLoad = true
        val core = ScriptedCore { method, _ ->
            when (method) {
                "people.self_addresses" -> if (failLoad) throw CoreError("Core is starting") else MostJson.encodeToJsonElement(SelfAddresses(
                    addresses = listOf(SelfAddress(identityId = 5, network = "gmail", nativeId = "alice.alias@example.com", marked = true))))
                "people.self_unmark" -> throw CoreError("Could not remove it")
                else -> error("Unexpected call: $method")
            }
        }
        val api = Api(core)
        probePage({ MyAddressesPage(api) }) {
            awaitText("Core is starting")
            failLoad = false
            core.push("people.changed")
            awaitText("alice.alias@example.com")
            assertFalse(shows("Core is starting"), "a good reload clears the load error")
            click("Remove")
            awaitText("Could not remove it")
            val loads = core.calls.count { it == "people.self_addresses" }
            core.push("people.changed")
            await("the reload") { core.calls.count { it == "people.self_addresses" } > loads }
            settle()
            assertTrue(shows("Could not remove it"), "a reload does not hide why the action failed")
        }
    }

    @Test
    fun aFailedUnsubscribeReadKeepsTheKnownState() = runTest {
        var fail = false
        var now by mutableStateOf(Conversation(7, kind = "email_thread", lastActivityTs = 1))
        val core = ScriptedCore { method, _ ->
            assertEquals("email.unsubscribe.info", method)
            if (fail) throw CoreError("Core is restarting")
            MostJson.encodeToJsonElement(UnsubSender(address = "digest@news.example.com", name = "Weekly News"))
        }
        val api = Api(core)
        probePage({ Text(rememberUnsubscribe(api, now)?.sender?.label ?: "Unknown sender") }) {
            awaitText("Weekly News")
            fail = true
            now = now.copy(lastActivityTs = 2)
            await("the second read") { core.calls.size == 2 }
            settle()
            assertTrue(shows("Weekly News"))
        }
    }

    @Test
    fun aFailedTripCandidatesReadReportsItsErrorInsteadOfAnEmptyList() = runTest {
        var fail = true
        val core = ScriptedCore { method, _ ->
            assertEquals("tracking.trip_candidates", method)
            if (fail) throw CoreError("Core is restarting") else JsonArray(emptyList())
        }
        val errors = mutableListOf<String?>()
        val api = Api(core)
        probePage({ TripCard(api, TrackingCard(conversationId = 7, kind = "trip"), onOpenConversation = {}, onChanged = {}, onError = { errors += it }) }) {
            click("Add an item…")
            assertEquals(listOf<String?>("Core is restarting"), errors)
            assertFalse(shows("Add to this trip"))
            fail = false
            click("Add an item…")
            awaitText("No other flights, stays or rentals.")
            assertEquals(null, errors.last())
        }
    }

    @Test
    fun suggestedRepliesKeepsAnActionsErrorAcrossItsReload() = runTest {
        val core = ScriptedCore { method, _ ->
            when (method) {
                "replies.status" -> JsonObject(emptyMap())
                "replies.list", "replies.examples" -> JsonArray(emptyList())
                "replies.rebuild" -> throw CoreError("Could not start the rebuild")
                else -> error("Unexpected call: $method")
            }
        }
        val api = Api(core)
        probePage({ SuggestedRepliesPage(api) }) {
            val loads = core.calls.count { it == "replies.status" }
            click("Rebuild from my messages")
            await("the reload") { core.calls.count { it == "replies.status" } > loads }
            settle()
            assertTrue(shows("Could not start the rebuild"))
        }
    }
}
