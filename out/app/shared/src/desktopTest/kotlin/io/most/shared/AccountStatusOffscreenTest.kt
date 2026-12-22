package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class AccountStatusOffscreenTest {
    @Test
    fun stationaryAccountsAndSettingsRefreshWhileNetworkMetadataIsBlocked() = runTest {
        for (settings in listOf(false, true)) {
            val stream = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
            val networkRead = CompletableDeferred<Unit>()
            var state = "BAD_CREDENTIALS"
            var accountReads = 0
            var lastReadState = ""
            val api = Api(object : CoreClient {
                override val events = stream
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    return when (method) {
                        "accounts.list" -> {
                            accountReads++
                            lastReadState = state
                            Json.parseToJsonElement("""[{"id":"fixture","network":"googlechat","state":"$state"}]""")
                        }
                        "networks.list" -> { networkRead.await(); Json.parseToJsonElement("[]") }
                        else -> Json.parseToJsonElement("{}")
                    }
                }
            })
            val scene = ImageComposeScene(400, 700, Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    if (settings) AccountSettingsScreen(api, "fixture", onBack = {}, onLogin = { _, _ -> })
                    else AccountsScreen(api, onBack = {}, onLogin = { _, _ -> }, onTelegramSetup = {})
                }
            }
            try {
                repeat(3) { scene.render().close(); runCurrent() }
                assertEquals(1, accountReads)
                state = "CONNECTED"
                stream.emit(buildJsonObject { put("type", "account.changed"); put("state", "BAD_CREDENTIALS") })
                repeat(3) { scene.render().close(); runCurrent() }
                assertEquals(2, accountReads, "Stationary screen must refresh before metadata returns")
                assertEquals("CONNECTED", lastReadState)
            } finally { scene.close(); runCurrent() }
        }
    }
}
