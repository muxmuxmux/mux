package io.most.shared

import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class PinSettingsOffscreenTest {
    @Test
    fun appearanceOpensPinSettingsAndLayoutChangesKeepTheExistingInboxChoice() = runTest {
        val saved = mutableMapOf(HubChrome.PINNED_CHATS_IN_INBOX to "1")
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject = when (method) {
                "prefs.get" -> JsonObject(saved.mapValues { JsonPrimitive(it.value) })
                "prefs.set" -> {
                    assertEquals("0", params.getValue("conversation_id").jsonPrimitive.content)
                    saved[params.getValue("key").jsonPrimitive.content] = params.getValue("value").jsonPrimitive.content
                    JsonObject(emptyMap())
                }
                else -> error("Unexpected call: $method")
            }
        })
        val section = mutableStateOf(SettingsSection.Appearance)
        val nav = SettingsNav(
            open = { section.value = (it as Screen.SettingsPage).section },
            openHubRail = { error("Expected a Settings page") },
        )
        val option = "Show pinned chats in the Inbox"
        probePage(content = { SettingsPage(api, section.value, nav, onBack = {}) }) {
            click("Pins")
            await(option) { enabled(option) }
            assertTrue(shows("Stories and statuses"))
            click("Pinned rows")
            assertEquals(PinLayout.PinnedRows, PinPreferences.decode(saved[HubChrome.PIN_PREFERENCES]).layout)
            assertFalse(enabled(option))
            assertEquals("1", saved[HubChrome.PINNED_CHATS_IN_INBOX])
            click("Compact")
            assertEquals(PinAvatarSize.Compact, PinPreferences.decode(saved[HubChrome.PIN_PREFERENCES]).avatarSize)
            click("Avatar strip")
            await(option) { enabled(option) }
            assertEquals("1", saved[HubChrome.PINNED_CHATS_IN_INBOX])
            click(option)
            assertEquals("", saved[HubChrome.PINNED_CHATS_IN_INBOX])
        }
    }
}
