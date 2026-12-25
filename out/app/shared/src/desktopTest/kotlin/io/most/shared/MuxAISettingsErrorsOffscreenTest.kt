package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

// The errors the Mux AI settings show: they last while they are true. Fictional data only.
class MuxAISettingsErrorsOffscreenTest {
    private class Core(val answer: (String) -> JsonElement) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement = answer(method)
    }

    private fun json(s: String): JsonElement = MostJson.parseToJsonElement(s)
    private fun event(type: String) = JsonObject(mapOf("type" to JsonPrimitive(type)))

    @Test
    fun aFailedCancelKeepsItsErrorBesideTheFollowUp() {
        val core = Core { method ->
            when (method) {
                "muxai.followups.list" -> json("""{"followups":[{"id":"f1","instruction":"Check whether Alice replied",
                    "zone":"UTC","local":"2026-12-03T09:00"}],"zone":"UTC","now_local":"2026-12-02T09:00"}""")
                "muxai.followups.cancel" -> error("The follow-up is running")
                else -> error("Unexpected call: $method")
            }
        }
        val api = Api(core)
        MuxOffscreenPanel.test({ MuxAIScheduledPanel(api, "global") }) { panel ->
            panel.click("Cancel")
            panel.click("Cancel follow-up")
            assertTrue(panel.shows("The follow-up is running"))
            assertTrue(panel.shows("“Check whether Alice replied”"))
        }
    }

    @Test
    fun personalInstructionsThatLoadLaterDropTheLoadError() {
        var down = true
        val core = Core { method ->
            when {
                method != "muxai.instructions.list" -> error("Unexpected call: $method")
                down -> error("Core is restarting")
                else -> json("[]")
            }
        }
        val api = Api(core)
        MuxOffscreenPanel.test({ MuxAIPersonalInstructions(api, "global") }) { panel ->
            assertTrue(panel.shows("Personal instructions couldn’t be loaded."))
            down = false
            core.events.emit(event("core.ready"))
            panel.frame()
            assertTrue(panel.shows("No personal instructions."))
            assertFalse(panel.shows("Personal instructions couldn’t be loaded."))
        }
    }

    @Test
    fun backgroundLimitsThatLoadLaterDropTheLoadError() {
        var down = true
        val core = Core { method ->
            when {
                method == "muxai.providers" -> json("{}")
                method != "muxai.background.get" -> error("Unexpected call: $method")
                down -> error("Core is restarting")
                else -> json("""{"mode":"off"}""")
            }
        }
        val api = Api(core)
        MuxOffscreenPanel.test({ MuxAIBackgroundPanel(api) }) { panel ->
            assertTrue(panel.shows("Core is restarting"))
            down = false
            core.events.emit(event("muxai.turn"))
            panel.frame()
            assertTrue(panel.shows(MuxAIBackgroundMode.Off.title))
            assertFalse(panel.shows("Core is restarting"))
        }
    }
}
