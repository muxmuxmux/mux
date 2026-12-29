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
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MuxAIMapCaptureTest {
    @Test fun aSavedFinderMarkerStillRequiresACaptureThatOmitsItsPosition() {
        val ordinary = GraphMapPerson(id = 3, name = "Alice", lat = 46.0, lon = -75.0)
        val saved = ordinary.copy(markerId = "observation/42", observationId = 42, observationLive = false)
        assertFalse(separateMapCapture(listOf(ordinary), hasStatus = false))
        assertTrue(separateMapCapture(listOf(saved), hasStatus = false))
        assertTrue(saved.protectedPosition)
        assertFalse(ordinary.protectedPosition)
        assertTrue(ordinary.copy(liveShare = true).protectedPosition)
    }

    @Test fun aProtectedCentreSuppliesNeitherAViewportAttachmentNorASharePictureCentre() {
        val camera = GeoCamera(44.1253, -78.8724, 13.0)
        assertNull(mapAIViewport(camera, devicePositionVisible = false, protectedViewport = true))
        assertEquals(initialCamera(null, null), mapPictureCamera(camera, protectedViewport = true))
        assertEquals(camera, mapPictureCamera(camera, protectedViewport = false))
        assertEquals(MuxAIMapViewport(44.1253, -78.8724, 13.0), mapAIViewport(camera, devicePositionVisible = false))
    }

    @Test fun implicitMapSelectionKeepsAuthorizedPlacesAndOmitsProtectedLocationDetails() {
        val point = MapsTarget(lat = 45.42, lng = -75.69, label = "Fixture location")
        val privatePreview = muxAIMapPage(3, "Alice", "place-3", point, protectedLocation = true)
        val ordinary = muxAIMapPage(3, "Alice", "place-3", point)
        assertEquals(MuxAIPageContext(MuxAIPage.Map), privatePreview.context)
        assertEquals(45.42, ordinary.context.latitude)
        assertEquals(-75.69, ordinary.context.longitude)
        assertEquals("place-3", ordinary.context.placeId)
    }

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
