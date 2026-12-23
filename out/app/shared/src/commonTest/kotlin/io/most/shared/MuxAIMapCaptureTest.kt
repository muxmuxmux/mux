package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class MuxAIMapCaptureTest {
    @Test fun onlySendingFromTheSameVisibleProfileAndMapCapturesTheViewport() = runTest {
        val requests = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("muxai.ask_from_page", method)
                requests += params
                return buildJsonObject {
                    put("conversation_id", 42)
                    put("turn_id", "fixture")
                    put("item_id", "fixture")
                }
            }
        })
        val camera = GeoCamera(44.1253, -78.8724, 13.0)
        val visible = mapAIViewport(camera, devicePositionVisible = true)
        assertEquals(MuxAIMapViewport(44.13, -78.87, 13.0), visible)
        var renders = 0
        var changeRoute = false
        val map = MuxAIMapCapture {
            renders++
            if (changeRoute) FloatingMuxAIPage.publish(MuxPageContext("accounts", "fixture", null), "fixture")
            byteArrayOf(1, 2, 3)
        }.apply { drawn = visible }
        val page = MuxPageContext("graph-map", "fixture", null, map)
        val state = FloatingMuxAIState()
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(page, "fixture")
            state.open()
            assertEquals(0, renders)
            assertEquals(0, requests.size)
            FloatingMuxAIContent(state, "fixture").send(api, 42, "Read the map.")
            val sent = requests.single()
            assertEquals(JsonPrimitive("AQID"), sent["map_png"])
            assertEquals(JsonPrimitive(44.13), sent.getValue("context").jsonObject.getValue("viewport").jsonObject["latitude"])
            assertEquals(JsonPrimitive("map"), sent.getValue("context").jsonObject["page"])
            changeRoute = true
            assertFailsWith<IllegalStateException> { FloatingMuxAIContent(state, "fixture").send(api, 42, "Old map.") }
            assertEquals(1, requests.size)
            assertEquals(2, renders)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }
}
