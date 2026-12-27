package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The "Sign in with ChatGPT" step when Core's answer does not arrive (mux-ai.md "ChatGPT sign-in").
 * An attempt that cannot start because the Mac's host is gone stays on the step: the failure is
 * caught and the saved state is read again. Leaving the step ends an attempt Core still runs.
 */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChatGPTSignInOffscreenTest {
    @Test
    fun aSignInThatCannotReachCoreReturnsToTheStep() = runTest {
        val calls = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                // The sign-in page is never opened: the attempt fails before it has an address.
                if (method == "muxai.chatgpt.begin") throw IOException("The Mac sync service disconnected.")
                return JsonObject(emptyMap())
            }
        })
        var done: Boolean? = null
        val scene = ImageComposeScene(360, 240, Density(1f), coroutineContext = coroutineContext) {
            MostTheme { ChatGPTSignIn(api, "chatgpt-1", onDone = { done = it }) }
        }
        var time = 0L
        fun frames(n: Int) = repeat(n) {
            scene.render(time * 1_000_000L).close()
            time += 16
            runCurrent()
        }
        fun tap(point: Offset) {
            scene.sendPointerEvent(PointerEventType.Press, point, timeMillis = time, type = PointerType.Mouse,
                buttons = PointerButtons(isPrimaryPressed = true))
            scene.sendPointerEvent(PointerEventType.Release, point, timeMillis = time + 12, type = PointerType.Mouse,
                buttons = PointerButtons())
            time += 16
            runCurrent()
        }
        try {
            frames(5)
            assertEquals(listOf("muxai.chatgpt.status"), calls)

            // The step's only control is "Sign in with ChatGPT", somewhere under its explanation.
            var y = 8f
            while ("muxai.chatgpt.begin" !in calls && y < 240f) {
                tap(Offset(60f, y))
                frames(2)
                y += 8f
            }
            frames(5)
            assertEquals(listOf("muxai.chatgpt.status", "muxai.chatgpt.begin", "muxai.chatgpt.status"), calls)
            assertEquals(null, done)
        } finally {
            scene.close()
        }
    }

    @Test
    fun leavingTheStepEndsAnAttemptCoreStillRuns() = runTest {
        var statusReads = 0
        val cancelled = CompletableDeferred<String?>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                // A wait that ended without Core's answer leaves the step idle while the attempt goes on.
                if (method == "muxai.chatgpt.status") {
                    statusReads++
                    return buildJsonObject { put("pending", true) }
                }
                if (method == "muxai.chatgpt.cancel") cancelled.complete((params["account_id"] as? JsonPrimitive)?.content)
                return JsonObject(emptyMap())
            }
        })
        var shown by mutableStateOf(true)
        val scene = ImageComposeScene(360, 240, Density(1f), coroutineContext = coroutineContext) {
            if (shown) MostTheme { ChatGPTSignIn(api, "chatgpt-1", onDone = {}) }
        }
        var time = 0L
        fun frames(n: Int) = repeat(n) {
            Snapshot.sendApplyNotifications()
            runCurrent()
            scene.render(time * 1_000_000L).close()
            time += 16
            runCurrent()
        }
        try {
            frames(5)
            assertEquals(1, statusReads)
            assertEquals(false, cancelled.isCompleted)

            shown = false
            frames(5)
            // The cancel runs on its own scope, off the test's virtual time.
            val account = withContext(Dispatchers.Default) { withTimeoutOrNull(10_000) { cancelled.await() } }
            assertEquals("chatgpt-1", account)
        } finally {
            scene.close()
        }
    }
}
