package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class)
class GooglePhotosPersonStripOffscreenTest {
    @Test
    fun aStripAsksOnlyForThePicturesNearTheScreen() {
        var pictures = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "gphotos.person_photos" -> MostJson.encodeToJsonElement(GPhotosPersonPhotos(total = 60,
                    photos = (1..60).map { GPhotosPersonPhoto(uri = "strip-fixture-$it.jpg", id = it.toLong(), taken = it * 86_400_000L) }))
                "media.path" -> { pictures++; JsonNull }
                else -> JsonNull
            }
        })
        val scene = ImageComposeScene(360, 240, Density(1f)) {
            MaterialTheme { GPhotosPersonStrip(api, personId = 5, name = "Alice Example") }
        }
        try {
            for (millis in 0L..160L step 16) scene.render(millis * 1_000_000).close()
            assertTrue(pictures in 3..10, "asked for $pictures pictures; three or four fit")
        } finally {
            scene.close()
        }
    }
}
