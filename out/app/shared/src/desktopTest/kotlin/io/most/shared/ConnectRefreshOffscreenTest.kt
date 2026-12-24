package io.most.shared

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * Connect re-reads the user's codes every two minutes for Bitchat's timed verification code
 * (views.md "Connect"). That read stops while the app is in the background and runs once on return.
 */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ConnectRefreshOffscreenTest {
    @Test
    fun theCodesAreNotReadAgainWhileTheAppIsInTheBackground() = runTest {
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "connect.self" -> {
                    reads++
                    buildJsonObject {
                        put("name", "Alice Example")
                        put("phones", JsonArray(listOf(JsonPrimitive("+16135550101"))))
                    }
                }
                else -> JsonObject(emptyMap())
            }
        })
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        val scene = ImageComposeScene(400, 860, Density(1f), coroutineContext = coroutineContext) {
            CompositionLocalProvider(
                LocalConnectScanner provides { modifier, _, _, _ -> androidx.compose.foundation.layout.Box(modifier) },
            ) {
                MostTheme { ConnectScreen(api, onBack = {}, onOpenConversation = { _, _ -> }, onOpenPerson = {}) }
            }
        }
        var time = 0L
        fun frames(n: Int) = repeat(n) {
            scene.render(time * 1_000_000L).close()
            time += 16
            runCurrent()
        }
        try {
            frames(30)
            assertEquals(1, reads, "the codes were not read when Connect opened")

            // On screen, the codes are read again every two minutes.
            advanceTimeBy(121_000)
            frames(2)
            assertEquals(2, reads, "the codes were not refreshed after two minutes on screen")

            AppForeground.set(false)
            advanceTimeBy(10 * 60_000L)
            frames(2)
            assertEquals(2, reads, "the codes were read while the app was in the background")

            AppForeground.set(true)
            frames(2)
            assertEquals(3, reads, "the codes were not refreshed once on return")
            advanceTimeBy(121_000)
            frames(2)
            assertEquals(4, reads, "the two-minute refresh did not resume")
        } finally {
            scene.close()
            AppForeground.set(foreground)
        }
    }
}
