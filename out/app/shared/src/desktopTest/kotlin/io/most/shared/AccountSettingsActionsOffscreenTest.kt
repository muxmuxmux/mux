package io.most.shared

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.state.ToggleableState
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** Actions on one account's settings page, over a fictional account. */
@OptIn(ExperimentalCoroutinesApi::class)
class AccountSettingsActionsOffscreenTest {
    private class SettingsCore(var accounts: List<Account>, val answer: suspend (method: String) -> JsonElement?) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        override suspend fun call(method: String, params: JsonObject): JsonElement = answer(method) ?: when (method) {
            "accounts.list" -> MostJson.encodeToJsonElement(accounts)
            "networks.list" -> JsonArray(emptyList())
            else -> JsonObject(emptyMap())
        }
    }

    private val arrivals = Account("quickshare:fixture", kind = "files", network = ArrivalsNetwork, state = "CONNECTED")

    @Test
    fun stoppingArrivalsLeavesThePageOnceTheAccountIsGone() = runTest {
        var back = 0
        lateinit var core: SettingsCore
        core = SettingsCore(listOf(arrivals)) { method ->
            if (method != "account.remove") null else {
                // Core announces the removal before it answers, and the page reads the accounts again.
                core.accounts = emptyList()
                core.events.emit(buildJsonObject { put("type", "account.removed") })
                delay(50)
                JsonNull
            }
        }
        AccountPageScene(this) { AccountSettingsScreen(Api(core), arrivals.id, onBack = { back++ }, onLogin = { _, _ -> }) }.use { page ->
            page.tap("Stop using Quick Share arrivals")
            page.tap("Stop")
            page.frame()
            assertEquals(1, back)
        }
    }

    @Test
    fun arrivalsThatCouldNotStopSayWhyAndKeepThePage() = runTest {
        var back = 0
        val core = SettingsCore(listOf(arrivals)) { method ->
            if (method == "account.remove") throw CoreError("The account could not be removed") else null
        }
        AccountPageScene(this) { AccountSettingsScreen(Api(core), arrivals.id, onBack = { back++ }, onLogin = { _, _ -> }) }.use { page ->
            page.tap("Stop using Quick Share arrivals")
            page.tap("Stop")
            assertTrue(page.shows("The account could not be removed"))
            assertEquals(0, back)
        }
    }

    @Test
    fun leavingThePageDuringStopGoesBackOnlyOnce() = runTest {
        var back = 0
        val removal = CompletableDeferred<JsonElement>()
        val core = SettingsCore(listOf(arrivals)) { method -> if (method == "account.remove") removal.await() else null }
        AccountPageScene(this) { AccountSettingsScreen(Api(core), arrivals.id, onBack = { back++ }, onLogin = { _, _ -> }) }.use { page ->
            page.tap("Stop using Quick Share arrivals")
            page.tap("Stop")
        }
        testScheduler.runCurrent()
        removal.complete(JsonNull)
        testScheduler.runCurrent()
        assertEquals(0, back, "the closed page navigates nowhere")
    }

    @Test
    fun missedCallSwitchGoesBackWhenTheChangeFails() = runTest {
        val calls = Account("androidcalllog:fixture", kind = "files", network = "androidcalllog", state = "CONNECTED")
        val core = SettingsCore(listOf(calls)) { method ->
            when (method) {
                "calllog.state" -> buildJsonObject { put("notify_missed", false) }
                "calllog.set_notify" -> throw CoreError("The setting was not saved")
                else -> null
            }
        }
        AccountPageScene(this) { AccountSettingsScreen(Api(core), calls.id, onBack = {}, onLogin = { _, _ -> }) }.use { page ->
            fun switch() = page.nodes().single { it.config.getOrNull(SemanticsProperties.ToggleableState) != null }
            assertTrue(assertNotNull(switch().config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
            page.frame()
            assertTrue(page.shows("The setting was not saved"))
            assertEquals(ToggleableState.Off, switch().config.getOrNull(SemanticsProperties.ToggleableState))
        }
    }
}
