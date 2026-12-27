package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class DiscordServersReconnectOffscreenTest {
    private class SpacesCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        var reconnect = CompletableDeferred<Unit>()
        var reconnects = 0

        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "account.spaces", "account.set_space" -> MostJson.parseToJsonElement("""{"spaces":[{"id":"1","name":"Hiking club"}]}""")
            "account.reconnect" -> { reconnects++; reconnect.await(); JsonNull }
            else -> error(method)
        }
    }

    @Test
    fun aServerSwitchedDuringAReconnectStillOffersAnother() = runTest {
        val core = SpacesCore()
        val api = Api(core)
        frameScene(content = { DiscordServersSection(api, "discord:fixture") }) {
            assertFalse(shows("Reconnect now"))
            toggle()
            frame()
            click("Reconnect now")
            frame()
            toggle()
            frame()
            core.reconnect.complete(Unit)
            frame()
            assertTrue(shows("Reconnect now"))
            click("Reconnect now")
            frame()
            assertEquals(2, core.reconnects)
            assertFalse(shows("Reconnect now"))
        }
    }

    @Test
    fun aFailedReconnectCanBeTriedAgain() = runTest {
        val core = SpacesCore()
        val api = Api(core)
        frameScene(content = { DiscordServersSection(api, "discord:fixture") }) {
            toggle()
            frame()
            click("Reconnect now")
            core.reconnect.completeExceptionally(IllegalStateException("offline"))
            frame()
            assertTrue(shows("offline"))
            core.reconnect = CompletableDeferred(Unit)
            click("Reconnect now")
            frame()
            assertEquals(2, core.reconnects)
            assertFalse(shows("Reconnect now"))
        }
    }
}
