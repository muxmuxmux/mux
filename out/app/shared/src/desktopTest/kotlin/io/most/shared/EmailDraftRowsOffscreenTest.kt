package io.most.shared

import androidx.compose.runtime.getValue
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class EmailDraftRowsOffscreenTest {
    @Test
    fun aFailedReloadKeepsTheOpenDraft() = runTest {
        val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        var fails = false
        var drafts = listOf(EmailDraft("draft-1", "mail", listOf("alice@example.com"), subject = "Lunch", body = "Noon?"))
        val api = Api(object : CoreClient {
            override val events = changes
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                if (method != "email.drafts") error(method)
                if (fails) throw CoreError("busy")
                return JsonArray(drafts.map { MostJson.encodeToJsonElement(it) })
            }
        })
        val changed = JsonObject(mapOf("type" to JsonPrimitive("email.drafts.changed")))
        frameScene(content = {
            val rows by rememberEmailDrafts(api)
            EmailDraftRows(api, rows)
        }) {
            click("Lunch")
            frame()
            assertTrue(shows("New email"))
            fails = true
            changes.tryEmit(changed)
            frame()
            assertTrue(shows("New email"), "a failed read closed the draft being written")
            fails = false
            drafts = emptyList()
            changes.tryEmit(changed)
            frame()
            assertFalse(shows("New email"), "a deleted draft stays open")
        }
    }
}
