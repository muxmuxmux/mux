package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class EmailImagesBannerOffscreenTest {
    @Test
    fun loadOnceReachesTheCoreAfterTheBannerHides() = runTest {
        val answer = CompletableDeferred<Unit>()
        val finished = mutableListOf<JsonElement?>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("email.remote_images_once", method)
                answer.await()
                finished += params["item_ids"]
                return JsonNull
            }
        })
        val images = RemoteImagesScope("conv:test-banner-load-once")
        images.setBlocked(41, true)
        frameScene(content = { EmailImagesBanner(api, images) }) {
            assertTrue(shows("Remote images are blocked"))
            click("Load once")
            frame()
            assertFalse(shows("Remote images are blocked"))
            assertTrue(images.loadsOnce(41))
            answer.complete(Unit)
            frame()
            assertEquals(listOf<JsonElement?>(JsonArray(listOf(JsonPrimitive(41)))), finished, "the request was dropped with the banner")
        }
    }
}
