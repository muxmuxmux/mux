package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Saving in Labels… replaces the thread's labels, so it needs to know them first (views.md "Labels"). */
class LabelPickerOffscreenTest {
    private val state = CompletableDeferred<JsonElement>()
    private val saves = mutableListOf<JsonObject>()

    /** A core that answers `thread.state` with [state] and keeps the saves. */
    private val api = Api(object : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "labels.list" -> Json.parseToJsonElement(
                """{"labels":[{"id":1,"name":"Family","color":"red"},{"id":2,"name":"Climbing","color":"blue"}]}""")
            "thread.state" -> state.await()
            "thread.set_labels" -> { saves += params; JsonObject(emptyMap()) }
            else -> error("Unexpected call: $method")
        }
    })

    @Test
    fun saveWaitsForTheThreadsOwnLabelsAndKeepsThem() = runTest {
        buttonScene({ LabelPickerDialog(api, "person:1", 0, onDone = {}) }) {
            assertFalse(isOn("Save"), "Save is offered before the thread's labels are known")
            assertFalse(isOn("New label…"))
            state.complete(Json.parseToJsonElement("""{"thread_id":"person:1","labels":[2]}"""))
            frame()
            press("Save")
            frame()
            assertEquals("[2]", saves.single()["label_ids"].toString())
        }
    }

    @Test
    fun aFailedReadOffersNoSave() = runTest {
        buttonScene({ LabelPickerDialog(api, "person:1", 0, onDone = {}) }) {
            state.completeExceptionally(CoreError("The database is busy"))
            frame()
            assertTrue(shows("The database is busy"))
            assertFalse(isOn("Save"), "Save would remove labels that were never read")
            assertFalse(isOn("New label…"))
        }
    }
}
