package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** The older-history controls and their chat picker, over fictional accounts. */
class AccountHistoryOffscreenTest {
    private class HistoryCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var readFailure: String? = null
        var changeFailure: String? = null
        var pageFailure: String? = null
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "account_history.get" -> {
                readFailure?.let { throw CoreError(it) }
                buildJsonObject { put("supported", true); put("mode", "on_demand"); put("effective", "on_demand") }
            }
            "account_history.set" -> { changeFailure?.let { throw CoreError(it) }; JsonNull }
            "account_history.chats" -> {
                val after = params.long("after") ?: 0
                if (after != 0L) pageFailure?.let { throw CoreError(it) }
                MostJson.encodeToJsonElement((after + 1..after + 30).map { Conversation(it, network = "matrix", title = "Fixture chat $it") })
            }
            else -> error("Unexpected $method")
        }
        fun changed() = events.tryEmit(buildJsonObject { put("type", "account_history.changed") })
    }

    @Test
    fun aFailedRefreshClearsWithTheNextOneAndARefusedChangeStays() = runTest {
        val core = HistoryCore()
        AccountPageScene(this) { Column { AccountHistoryControls(Api(core)) } }.use { page ->
            assertTrue(page.shows("Account history default"))
            core.readFailure = "Core is restarting"
            assertTrue(core.changed())
            page.frame()
            assertTrue(page.shows("Core is restarting"))
            core.readFailure = null
            core.changed()
            page.frame()
            assertFalse(page.shows("Core is restarting"), "a refresh that works clears the last one's failure")

            core.changeFailure = "The change was refused"
            page.tap("Account history default")
            page.tap("Weekly")
            assertTrue(page.shows("The change was refused"))
            core.changed()
            page.frame()
            assertTrue(page.shows("The change was refused"), "a refresh in the background does not hide a refused change")
        }
    }

    @Test
    fun firstPageShowsItsChatsAfterTheNextPageFailed() = runTest {
        val core = HistoryCore().apply { pageFailure = "The page could not be read" }
        val account = Account("matrix:fixture", network = "matrix")
        AccountPageScene(this) { Column { AccountHistoryControls(Api(core), account) } }.use { page ->
            page.tap("Pull older history")
            assertTrue(page.shows("Fixture chat 1"))
            val scroll = page.nodes().firstNotNullOfOrNull { it.config.getOrNull(SemanticsActions.ScrollToIndex)?.action }
            assertTrue(assertNotNull(scroll).invoke(30))
            page.frame()
            page.tap("Next page")
            assertTrue(page.shows("The page could not be read"))
            page.tap("First page")
            assertTrue(page.shows("Fixture chat 1"))
            assertFalse(page.shows("The page could not be read"))
        }
    }
}
