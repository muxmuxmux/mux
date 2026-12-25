package io.most.shared

import androidx.compose.runtime.CompositionLocalProvider
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ActivityPagingOffscreenTest {
    private fun entry(id: Long, text: String) =
        TimelineEntry("item", ts = id * 1_000, network = "whatsapp", item = Item(id, ts = id * 1_000, summary = text))

    /** views.md "What a profile scopes": All activity shows only the active profile's conversations. */
    @Test
    fun anOlderPageOfTheProfileLeftBehindNeverJoinsTheNewOne() = runTest {
        val globalOlder = CompletableDeferred<Unit>()
        val olderAsked = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(listOf(Profile(GlobalProfileId), Profile("work", "Work"))))
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(5, displayName = "Alice"))
                "person.activity" -> {
                    val profile = (params["profile_id"] as JsonPrimitive).content
                    val older = params.long("before_ts") != null
                    if (older) olderAsked += profile
                    if (older && profile == GlobalProfileId) globalOlder.await()
                    MostJson.encodeToJsonElement(listOf(when {
                        profile == GlobalProfileId -> if (older) entry(10, "Older global note") else entry(20, "Global note")
                        older && params.long("before_ts") == 40_000L -> entry(30, "Older work note")
                        older -> null
                        else -> entry(40, "Work note")
                    }).filterNotNull())
                }
                else -> JsonObject(emptyMap())
            }
        })
        val profiles = ProfileState(api, this).also { it.load() }
        AccountPageScene(this) {
            CompositionLocalProvider(LocalProfiles provides profiles) {
                ActivityScreen(api, 5, onBack = {}, onOpenConversation = { _, _ -> })
            }
        }.use { page ->
            assertTrue(page.shows("Global note"))
            assertEquals(listOf(GlobalProfileId), olderAsked)

            profiles.select("work")
            page.frame()
            assertTrue(page.shows("Work note"))
            globalOlder.complete(Unit)
            page.frame()
            page.frame()
            assertFalse(page.shows("Older global note"))
            assertTrue(page.shows("Older work note"), "the new list still loads its own earlier rows")
            assertTrue(page.shows("Work note"))
        }
    }
}
