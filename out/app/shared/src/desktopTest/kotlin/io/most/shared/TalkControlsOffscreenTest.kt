package io.most.shared

import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class TalkControlsOffscreenTest {
    @Test fun restartingAnOpenTakeDoesNotSendAndSettingsAreInOverflow() = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val recorder = FakeVoiceRecorder()
            val open = mutableStateOf(true)
            var settings = 0
            var sends = 0
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement =
                    if (method == "prefs.get") JsonObject(emptyMap()) else error(method)
            })
            frameScene(width = 360, content = {
                if (open.value) TalkPanel(api, conversationId = null, group = false, mux = false,
                    recorder = recorder, host = null, sendability = VoiceSendability.No("Fixture"), voiceLimitMs = null,
                    sendVoice = { sends++; null }, sendText = { sends++; null }, onExit = { open.value = false },
                    onSettings = { settings++ }, listenOnEntry = true, consumeListeningRequest = { true })
            }) {
                assertEquals(1, recorder.started)
                assertTrue(shows("Exit Talk"))
                assertFalse(shows("Talk settings"))
                click("Talk options")
                frame()
                assertTrue(shows("Talk settings"))
                click("Talk settings")
                frame()
                assertEquals(1, settings)
                assertFalse(shows("Talk settings"))

                recorder.feed(2.0)
                click("Restart listening")
                frame()
                assertEquals(2, recorder.started)
                assertEquals(1, recorder.cancelled)
                assertEquals(0, sends)
                assertTrue(shows("Listening… tap to send"))

                click("Exit Talk")
                frame()
                assertFalse(open.value)
                assertEquals(2, recorder.cancelled)
                assertFalse(recorder.running)
                assertEquals(0, sends)
            }
        } finally {
            Dispatchers.resetMain()
        }
    }
}
