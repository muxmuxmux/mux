package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** What calendar pages show while a read of the core runs or fails, and once a later one succeeds. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class CalendarReadFailureOffscreenTest {
    private class Core(private val answer: suspend (method: String, params: JsonObject) -> JsonElement) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "profiles.list" -> MostJson.encodeToJsonElement(ProfileList(listOf(Profile(GlobalProfileId, "Global", "global"))))
            "prefs.get" -> buildJsonObject {}
            else -> answer(method, params)
        }
        fun emit(type: String) = assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
    }

    private fun TestScope.withScene(content: @Composable () -> Unit, body: (render: () -> Unit, shows: (String) -> Boolean) -> Unit) {
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 640),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 640).use { surface ->
                scene.setContent { MaterialTheme { content() } }
                var frame = 0L
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                body({
                    repeat(6) {
                        Snapshot.sendApplyNotifications()
                        runCurrent()
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                }) { text ->
                    owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.any { node ->
                        node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true
                    }
                }
            }
        } finally { scene.close() }
    }

    @Test
    fun calendarSettingsThatCannotBeReadSayWhy() = runTest {
        val api = Api(Core { _, _ -> throw CoreError("The calendars could not be read") })
        withScene({ CalendarAccountSection(api, "androidcalendar:example/alice@example.com") }) { render, shows ->
            render()
            assertTrue(shows("The calendars could not be read"))
        }
    }

    @Test
    fun aNoticeStatusThatIsReadAgainDropsTheFailure() = runTest {
        var failing = true
        val core = Core { method, _ ->
            when {
                method != "calendar.direct_notice_get" -> JsonNull
                failing -> throw CoreError("busy")
                else -> MostJson.encodeToJsonElement(Broadcast(9, total = 2))
            }
        }
        val api = Api(core)
        val profiles = ProfileState(api, backgroundScope).also { it.load() }
        withScene({
            CompositionLocalProvider(LocalProfiles provides profiles) {
                CalendarAudienceDeliveryPage(api, GlobalProfileId, 9, null, null, saving = false, saveMessage = "", onDone = {})
            }
        }) { render, shows ->
            render()
            assertTrue(shows("Could not refresh notice status."))
            failing = false
            core.emit("broadcasts.changed")
            render()
            assertTrue(shows("0 of 2 sent"))
            assertFalse(shows("Could not refresh notice status."), "the failure stayed after a good read")
        }
    }

    @Test
    fun participantMatchesSurviveAFailedReadAndAWantedPictureRefreshIsNotReplaced() = runTest {
        val pictureReads = mutableListOf<Boolean>()
        var gate: CompletableDeferred<Unit>? = null
        var failing = false
        val core = Core { method, params ->
            if (method != "calendar.participant_contacts") JsonNull
            else {
                pictureReads += params["refresh_avatars"] == JsonPrimitive(true)
                gate?.await()
                if (failing) throw CoreError("busy")
                MostJson.encodeToJsonElement(mapOf("alice@example.com" to AvatarMember(5, "Alice Example")))
            }
        }
        val api = Api(core)
        val profiles = ProfileState(api, backgroundScope).also { it.load() }
        val people = listOf(EventPerson(name = "Alice", email = "alice@example.com"))
        var matches = emptyMap<String, AvatarMember>()
        withScene({
            CompositionLocalProvider(LocalProfiles provides profiles) {
                matches = rememberCalendarParticipantContacts(api, "event-1", people, null)
            }
        }) { render, _ ->
            render()
            assertEquals(listOf(true), pictureReads)
            assertEquals(setOf("alice@example.com"), matches.keys)

            val held = CompletableDeferred<Unit>().also { gate = it }
            core.emit("account.changed")
            render()
            assertEquals(listOf(true, false), pictureReads)
            // Both arrive during that read; the second must not turn the first one's pictures off.
            core.emit("people.changed")
            core.emit("account.changed")
            render()
            gate = null
            failing = true
            held.complete(Unit)
            render()
            assertEquals(listOf(true, false, true), pictureReads)
            assertEquals(setOf("alice@example.com"), matches.keys)
        }
    }

    @Test
    fun aDeliveryStaysShownWhileItsEstimateIsReadAgain() = runTest {
        val end = nowMillis() + 3 * 24 * 60 * 60 * 1000L
        var status = "In transit"
        var gate: CompletableDeferred<Unit>? = null
        val core = Core { method, _ ->
            if (method != "calendar.delivery_estimate") JsonNull
            else {
                gate?.await()
                MostJson.encodeToJsonElement(CalendarDeliveryEstimate(17, "Desk lamp", end - 1000, end, allDay = false,
                    status = status, evidence = "Example Post"))
            }
        }
        val api = Api(core)
        withScene({ CalendarDeliveryDetailsPage(api, null, 17, onBack = {}) }) { render, shows ->
            render()
            assertTrue(shows("In transit"))

            val held = CompletableDeferred<Unit>().also { gate = it }
            status = "Out for delivery"
            core.emit(TrackingChangedEvent)
            render()
            assertTrue(shows("In transit"), "the page went blank while it was read again")
            held.complete(Unit)
            render()
            assertTrue(shows("Out for delivery"))
        }
    }

    @Test
    fun anEventStaysShownWhileItIsReadAgain() = runTest {
        var title = "Planning"
        var gate: CompletableDeferred<Unit>? = null
        val core = Core { method, _ ->
            if (method != "calendar.timeline_occurrence") JsonNull
            else {
                val payload = EventPayload(eventId = "12", title = title, start = 1_797_674_400_000L, end = 1_797_678_000_000L)
                gate?.await()
                MostJson.encodeToJsonElement(Item(31, conversationId = 17, kind = "event", ts = payload.start,
                    payload = MostJson.encodeToJsonElement(payload)))
            }
        }
        val api = Api(core)
        val route = Screen.CalendarEventDetails(null, CalendarEventReference.Timeline(17, 31, 1_797_674_400_000L))
        withScene({ CalendarEventDetailsPage(api, route, onBack = {}) }) { render, shows ->
            render()
            assertTrue(shows("Planning"))

            val held = CompletableDeferred<Unit>().also { gate = it }
            title = "Planning with Bob"
            core.emit("calendar.workspace_changed")
            render()
            assertTrue(shows("Planning"), "the page went blank while it was read again")
            held.complete(Unit)
            render()
            assertTrue(shows("Planning with Bob"))
        }
    }

    @Test
    fun aSearchSaysNothingMatchesOnlyOnceItHasRun() = runTest {
        val api = Api(Core { _, _ -> JsonArray(emptyList()) })
        withScene({
            CalendarWorkspaceContent(api, null, CalendarWorkspace(), query = "lunch", view = CalendarView.Schedule, onView = {},
                requestPhoneAccess = false, subscriptionVersion = 0, onCalendarChange = { _, _ -> CalendarWorkspace() },
                onSubscriptionChange = { CalendarWorkspace() }, header = remember { CalendarHeadingActions() })
        }) { render, shows ->
            render()
            assertFalse(shows("No matching calendar items"), "the search has not run yet")
            advanceTimeBy(200)
            render()
            assertTrue(shows("No matching calendar items"))
        }
    }
}
