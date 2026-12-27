package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class AnalyzerSettingsTest {
    private val unavailable = AnalyzerStatus("global", true, 7, false, "runtime_unavailable", 8, 0,
        providerLabel = "Fictional", providerModel = "fixture", providerApproval = "confirmation")

    @Test
    fun availabilityPermissionsAndPendingHaveDistinctLabels() {
        assertEquals("The selected provider is unavailable", unavailable.label)
        val ready = unavailable.copy(runtimeAvailable = true, enabled = true)
        assertEquals("Paused", ready.copy(enabled = false, reason = "disabled").label)
        assertEquals("Paused in Incognito", ready.copy(reason = "incognito").label)
        assertEquals("Waiting for suitable device conditions", ready.copy(reason = "host_ineligible").label)
        assertEquals("Daily call limit reached", ready.copy(reason = "eligible", callsToday = 8).label)
        assertEquals("Ready for incoming items", ready.copy(reason = "eligible", callLimit = 0, callsToday = 24).label)
        assertEquals("Waiting to retry the selected provider", ready.copy(reason = "provider_backoff").label)
        assertEquals("Approve the selected Mux AI provider to resume", ready.copy(enabled = false, reason = "provider_approval_required").label)
    }

    @Test
    fun profileCanPauseAndConfirmItsProviderWhenUnavailable() = runTest {
        val calls = mutableListOf<Pair<String, String>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params.toString()
                val resumed = calls.size == 2
                return Json.parseToJsonElement("""{"profile_id":"global","enabled":$resumed,"generation":${7 + calls.size},
                    "runtime_available":false,"reason":"runtime_unavailable","call_limit":8,"calls_today":0,
                    "provider_label":"Fictional","provider_model":"fixture","provider_approval":"confirmation"}""")
            }
        })
        val paused = api.setAnalyzerEnabled(unavailable, false)
        assertEquals(8L, paused.generation)
        assertEquals("Paused", paused.label)
        assertEquals("The selected provider is unavailable", api.setAnalyzerEnabled(paused, true).label)
        assertEquals(listOf(
            "muxai.incoming.set_enabled" to """{"profile_id":"global","generation":7,"enabled":false}""",
            "muxai.incoming.set_enabled" to """{"profile_id":"global","generation":8,"enabled":true,"provider_approval":"confirmation"}""",
        ), calls)
        assertFailsWith<CoreError> { api.analyzerStatus("other") }
        assertFailsWith<CoreError> { api.setAnalyzerEnabled(unavailable.copy(profile = "other"), false) }
    }
}
