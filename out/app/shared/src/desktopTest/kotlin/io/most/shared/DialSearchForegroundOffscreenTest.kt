package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.fail

/** The Hub's dial pad data is not rebuilt while the app is in the background ([AppForeground]). */
class DialSearchForegroundOffscreenTest {
    private val foreground = AppForeground.visible.value
    private val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
    private val contactReads = AtomicInteger()
    private val recentReads = AtomicInteger()
    private val api = Api(object : CoreClient {
        override val events = changes
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            when (method) {
                "contacts.dial_numbers" -> contactReads.incrementAndGet()
                "calllog.recent_dial_numbers" -> recentReads.incrementAndGet()
                else -> error(method)
            }
            return MostJson.parseToJsonElement("""[{"name":"Alice","number":"+16135550101","person_id":4}]""")
        }
    })

    @AfterTest
    fun restoreForeground() = AppForeground.set(foreground)

    private fun event(type: String) = JsonObject(mapOf("type" to JsonPrimitive(type)))

    /** The index is built on another thread, so the screen is polled. */
    private fun FrameScene.settle(what: String, done: () -> Boolean) {
        repeat(300) {
            frame()
            if (done()) return
            java.lang.Thread.sleep(10)
        }
        fail("Timed out waiting for $what")
    }

    private fun TestScope.dialData(pauseInBackground: Boolean, steps: FrameScene.(data: () -> DialSearchData) -> Unit) {
        AppForeground.set(true)
        var data = DialSearchData()
        frameScene(content = {
            data = rememberDialSearchData(api, "fixture-profile", enabled = true, callAccess = true, contactAccess = true,
                pauseInBackground = pauseInBackground)
        }) { steps { data } }
    }

    @Test
    fun changesInTheBackgroundAreReadOnceOnReturn() = runTest {
        dialData(pauseInBackground = true) { data ->
            settle("the first read") { data().contacts != null && data().recents.isNotEmpty() }
            assertEquals(1 to 1, contactReads.get() to recentReads.get())
            AppForeground.set(false)
            repeat(3) {
                changes.tryEmit(event("people.changed"))
                frame()
                java.lang.Thread.sleep(20)
            }
            assertEquals(1, contactReads.get())
            changes.tryEmit(event("profiles.changed"))
            settle("the old profile's numbers to go") { data().contacts == null && data().recents.isEmpty() }
            assertEquals(1 to 1, contactReads.get() to recentReads.get())
            AppForeground.set(true)
            settle("the read on return") { data().contacts != null && data().recents.isNotEmpty() }
            assertEquals(2 to 2, contactReads.get() to recentReads.get())
        }
    }

    @Test
    fun theDialScreenOutsideTheAppKeepsReading() = runTest {
        dialData(pauseInBackground = false) { data ->
            settle("the first read") { data().contacts != null }
            AppForeground.set(false)
            changes.tryEmit(event("people.changed"))
            settle("the second read") { contactReads.get() == 2 }
        }
    }
}
