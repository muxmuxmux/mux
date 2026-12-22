package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

@OptIn(ExperimentalComposeUiApi::class)
class FacebookOwnerImportOffscreenTest {
    @Test
    fun explicitCheckboxBindsReviewedDigestAndRejectsMismatch() {
        for (state in listOf("verified", "archive_only", "mismatch", "not_present")) {
            val preview = FacebookOwnerPreview(state, listOf("email", "previous_names", "pending_email"), digest = "fixture-digest")
            assertEquals(listOf("Current email", "Previous names"), preview.fieldLabels)
            val selected = mutableStateOf(false)
            val scene = ImageComposeScene(360, 200, Density(1f)) {
                MaterialTheme { FacebookOwnerImportChoice(preview, selected.value) { selected.value = it } }
            }
            try {
                scene.render(16_000_000).close()
                assertEquals("{}", buildJsonObject { facebookOwnerConsent(preview.chosenDigest(selected.value)) }.toString())
                val point = Offset(110f, 18f)
                scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                val expected = if (state in listOf("verified", "archive_only"))
                    """{"include_owner_profile":true,"owner_profile_digest":"fixture-digest"}""" else "{}"
                assertEquals(expected, buildJsonObject { facebookOwnerConsent(preview.chosenDigest(selected.value)) }.toString())
            } finally { scene.close() }
        }
    }

    @Test
    fun previewAndReadbackUseSelectedAccountAndPreviewHasNoPrivateValues() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return Json.parseToJsonElement(when (method) {
                    "directory.facebook_profile_preview" -> """{"state":"archive_only","fields":["email","birthday"],
                        "people":0,"owner_profile_digest":"fixture-digest"}"""
                    "directory.facebook_profile" -> """{"profile":{"source":"facebook_archive","verification":"archive_only",
                        "email":"alice@example.com","birthday":{"month":7,"day":9}}}"""
                    else -> error(method)
                })
            }
        })
        val preview = api.previewFacebookOwner("fixture-account", 17)
        assertFalse(preview.toString().contains("alice@example.com"))
        assertEquals("07-09", api.facebookImportedOwner("fixture-account")?.birthday?.label())
        assertEquals(listOf(
            "directory.facebook_profile_preview" to """{"account_id":"fixture-account","fd":17}""",
            "directory.facebook_profile" to """{"account_id":"fixture-account"}""",
        ), calls.map { it.first to it.second.toString() })
    }
}
