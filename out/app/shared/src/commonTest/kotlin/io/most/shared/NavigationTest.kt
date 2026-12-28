package io.most.shared

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.AbstractApplier
import androidx.compose.runtime.BroadcastFrameClock
import androidx.compose.runtime.Composition
import androidx.compose.runtime.Recomposer
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.coroutines.Continuation
import kotlin.coroutines.resume
import kotlin.coroutines.suspendCoroutine
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNotSame
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class NavigationTest {
    @Test
    fun conversationBackIsRedundantOnlyBesideTheHub() {
        assertTrue(showConversationBack(false, Screen.Hub))
        assertEquals(false, showConversationBack(true, Screen.Hub))
        assertTrue(showConversationBack(true, Screen.Person(7)))
        assertTrue(showConversationBack(true, null))
    }

    @Test
    fun choosingAnotherConversationBesideTheHubReplacesOnlyTheDetailStack() {
        val channel = Screen.Channel(4, "Alice")
        val split = BackStack(Screen.Hub, Screen.Person(7), Screen.Profile(7))
        split.openHubConversation(channel, split = true)
        assertEquals(listOf(Screen.Hub, channel), split.screens)
        assertTrue(split.pop())
        assertEquals(Screen.Hub, split.top.screen)
        val narrow = BackStack(Screen.Hub, Screen.Person(7))
        narrow.openHubConversation(channel, split = false)
        assertEquals(listOf(Screen.Hub, Screen.Person(7), channel), narrow.screens)
    }

    @Test
    fun desktopRailConvertsOldWidthsIntoTwoVisibleModes() {
        assertFalse(desktopRailExpanded(0f))
        assertFalse(desktopRailExpanded(56f))
        assertFalse(desktopRailExpanded(80f))
        assertTrue(desktopRailExpanded(120f))
        assertTrue(desktopRailExpanded(176f))
        assertTrue(desktopRailExpanded(220f))
        assertEquals(64.dp, desktopRailWidth(expanded = false))
        assertEquals(152.dp, desktopRailWidth(expanded = true))
        assertTrue(desktopRailExpanded(DesktopExpandedRailWidth.value))
    }

    @Test
    fun desktopSplitFitsTheFullRailBeforeOpeningAConversationPane() {
        assertNull(hubPaneWidth(711.dp, desktop = true))
        assertEquals(352.dp, hubPaneWidth(712.dp, desktop = true))
        assertEquals(520.dp, hubPaneWidth(1600.dp, desktop = true))
    }

    @Test
    fun wideNavigationFitsBothPanes() {
        assertNull(hubPaneWidth(390.dp))
        assertNull(hubPaneWidth(659.dp))
        assertEquals(300.dp, hubPaneWidth(660.dp))
        val landscape = hubPaneWidth(780.dp)!!
        assertTrue(landscape >= 300.dp && 780.dp - landscape >= 360.dp)
        assertEquals(520.dp, hubPaneWidth(1600.dp))
    }

    @Test
    fun desktopWorkspaceKeepsTheFilteredSourceAndGivesSettingsTheWholeWindow() {
        assertNull(workspacePaneWidth(899.dp))
        assertEquals(432.dp, workspacePaneWidth(900.dp))
        val stack = BackStack(Screen.Hub, Screen.HubChannel(CalendarChannel), Screen.Channel(7, "Chat"))
        val source = stack.entries[1]
        assertEquals(source, workspaceSource(stack.entries))
        val detail = stack.top
        stack.push(Screen.Profile(1))
        stack.openWorkspaceDetail(source.id, detail.screen)
        assertEquals(detail, stack.top)
        assertEquals(source, stack.entries[1])
        stack.push(Screen.Settings)
        assertNull(workspaceSource(stack.entries))
        assertTrue(stack.pop())
        assertEquals(source, workspaceSource(stack.entries))
        assertEquals(detail, stack.top)
    }

    @Test
    fun stackEntryIdsAreUnique() {
        val stack = BackStack(Screen.Hub, Screen.Person(7))
        stack.push(Screen.Person(7)) // the same screen twice is two entries
        stack.pop()
        stack.push(Screen.Profile(7))
        stack.replace(Screen.Channel(42, "Alice"))
        stack.push(Screen.Person(7))
        val ids = stack.entries.map { it.id }
        assertEquals(ids.size, ids.toSet().size)
        // A popped entry's id is never handed out again, so its saved state cannot leak into a new one.
        val seen = ids.toMutableSet()
        repeat(3) { stack.pop(); stack.push(Screen.Person(7)); assertTrue(seen.add(stack.top.id)) }
    }

    @Test
    fun theStackSurvivesBeingSavedAsText() {
        val stack = BackStack(Screen.Hub, Screen.Person(7, listOf("signal")), Screen.SettingsPage(SettingsSection.Accounts), Screen.GraphMap("Ottawa"))
        val back = BackStack.restore(stack.save())!!
        assertEquals(stack.entries.toList(), back.entries.toList())
        back.push(Screen.Logs)
        assertTrue(back.top.id !in stack.entries.map { it.id })
        assertNull(BackStack.restore("not a stack"))
    }

    @Test
    fun restoringTheRetiredBuildChecksEntryPreservesOtherScreens() {
        val saved = BackStack(Screen.Hub, Screen.Accounts, Screen.Person(7)).save()
        val legacy = saved.replace("io.most.shared.Screen.Accounts", "io.most.shared.Screen.Qa")
        assertTrue(legacy != saved)
        val restored = BackStack.restore(legacy)!!
        assertEquals(listOf(Screen.Hub, Screen.Person(7)), restored.screens)
        assertTrue("io.most.shared.Screen.Qa" !in restored.save())
    }

    @Test
    fun restoresExistingScreensWithoutTheRetiredMuxActivityRoute() {
        val saved = BackStack(Screen.Hub, Screen.Accounts, Screen.Person(7)).save()
        val legacy = saved.replace("io.most.shared.Screen.Accounts", "io.most.shared.Screen.MuxAIActivity")
        assertTrue(legacy != saved)
        val restored = BackStack.restore(legacy)!!
        assertEquals(listOf(Screen.Hub, Screen.Person(7)), restored.entries.map { it.screen })
    }

    @Test
    fun pushPopAndReplaceMapToTheirDirection() {
        val hub = StackEntry(0, Screen.Hub)
        val person = StackEntry(1, Screen.Person(7))
        val profile = StackEntry(2, Screen.Profile(7))
        val chat = StackEntry(3, Screen.Channel(42, "Alice"))
        assertEquals(NavDirection.Push, navDirection(listOf(hub, person), listOf(hub, person, profile)))
        assertEquals(NavDirection.Pop, navDirection(listOf(hub, person, profile), listOf(hub, person)))
        assertEquals(NavDirection.Pop, navDirection(listOf(hub, person, profile), listOf(hub)))
        assertEquals(NavDirection.Replace, navDirection(listOf(hub, person), listOf(hub, chat)))
        assertNull(navDirection(listOf(hub, person), listOf(hub, person)))
        // Push and Replace slide the new screen in; Pop slides the top one out.
        assertEquals(0f to 1f, NavDirection.Push.from to NavDirection.Push.to)
        assertEquals(0f to 1f, NavDirection.Replace.from to NavDirection.Replace.to)
        assertEquals(1f to 0f, NavDirection.Pop.from to NavDirection.Pop.to)
        // The front of a transition is always the higher screen.
        assertEquals(NavTransition(person, profile, NavDirection.Push), navTransition(listOf(hub, person), listOf(hub, person, profile)))
        assertEquals(NavTransition(person, profile, NavDirection.Pop), navTransition(listOf(hub, person, profile), listOf(hub, person)))
        assertEquals(NavTransition(person, chat, NavDirection.Replace), navTransition(listOf(hub, person), listOf(hub, chat)))
    }

    @Test
    fun theHubStaysComposedUnderEveryScreen() {
        val hub = StackEntry(0, Screen.Hub)
        val person = StackEntry(1, Screen.Person(7))
        val profile = StackEntry(2, Screen.Profile(7))
        assertEquals(listOf(hub), composedEntries(listOf(hub), null))
        assertEquals(listOf(hub, profile), composedEntries(listOf(hub, person, profile), null))
        assertEquals(listOf(hub, person, profile), composedEntries(listOf(hub, person, profile), NavTransition(person, profile, NavDirection.Push)))
        assertEquals(listOf(hub, person), composedEntries(listOf(hub, person), NavTransition(hub, person, NavDirection.Pop)))
        assertEquals(listOf(hub, person, profile),
            composedEntries(listOf(hub, profile), NavTransition(person, profile, NavDirection.Replace)))
    }

    @Test
    fun aCoveredMapKeepsItsEntryUntilItIsClosed() {
        val hub = StackEntry(0, Screen.Hub)
        val map = StackEntry(1, Screen.GraphMap(focusPerson = 7))
        val profile = StackEntry(2, Screen.Profile(7))
        val covered = listOf(hub, map, profile)
        assertEquals(covered, composedEntries(covered, NavTransition(map, profile, NavDirection.Push)))
        assertEquals(covered, composedEntries(covered, null))
        assertEquals(covered, composedEntries(listOf(hub, map), NavTransition(map, profile, NavDirection.Pop)))
        assertEquals(listOf(hub, map), composedEntries(listOf(hub, map), null))
        assertEquals(listOf(hub), composedEntries(listOf(hub), null))
    }

    @Test
    fun screensSlideFromTheRightOrCrossFadeWithReducedMotion() {
        // Fully open: the front covers, the back sits a quarter to the left under a veil.
        assertEquals(NavLayers(0f, 1f, -NavBackShift, NavBackDim), navLayers(1f, reducedMotion = false))
        // Closed: the front is off to the right, the back in place and clear.
        assertEquals(NavLayers(1f, 1f, -0f, 0f), navLayers(0f, reducedMotion = false))
        val half = navLayers(0.5f, reducedMotion = false)
        assertEquals(0.5f, half.frontShift)
        assertEquals(-NavBackShift / 2, half.backShift)
        // Reduced motion: nothing moves or dims; the front fades.
        assertEquals(NavLayers(0f, 0.5f, 0f, 0f), navLayers(0.5f, reducedMotion = true))
        assertEquals(NavLayers(0f, 1f, 0f, 0f), navLayers(1f, reducedMotion = true))
        // Out of range values (a spring's overshoot) are clamped.
        assertEquals(navLayers(1f, false), navLayers(1.2f, false))
    }

    @Test
    fun aListsScrollPositionSurvivesPushAndPop() = runHeadless {
        val stack = BackStack(Screen.Hub, Screen.Person(7))
        var hubList: LazyListState? = null
        var hubToken: Any? = null
        var personList: LazyListState? = null
        var shown by mutableStateOf(composedEntries(stack.entries, null))
        setContent {
            val holder = rememberSaveableStateHolder()
            NavEntries(shown, holder) { e ->
                val list = rememberLazyListState()
                when (e.screen) {
                    Screen.Hub -> { hubList = list; hubToken = remember { Any() } }
                    is Screen.Person -> personList = list
                    else -> {}
                }
            }
        }
        val hubBefore = hubList!!
        val token = hubToken
        hubBefore.requestScrollToItem(30, 12)
        personList!!.requestScrollToItem(18, 4)
        val personBefore = personList

        // Push a profile: the person view leaves composition, the hub stays.
        stack.push(Screen.Profile(7))
        shown = composedEntries(stack.entries, null)
        frame()
        personList = null
        // Pop back: the hub is the very same, the person view comes back where it was.
        stack.pop()
        shown = composedEntries(stack.entries, null)
        frame()
        assertSame(hubBefore, hubList)
        assertSame(token, hubToken)
        assertEquals(30, hubList!!.firstVisibleItemIndex)
        assertEquals(12, hubList!!.firstVisibleItemScrollOffset)
        assertNotSame(personBefore, personList)
        assertEquals(18, personList!!.firstVisibleItemIndex)
        assertEquals(4, personList!!.firstVisibleItemScrollOffset)
    }

    @Test
    fun coveredInboxSearchRestoresQueryAndAudienceOnlyWithinItsNavigationEntry() = runHeadless {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement =
                error("Unexpected fixture call: $method")
        })
        val stack = BackStack(Screen.Hub)
        val originalAccess = TemporaryHubSearchAccess(api, "work", 1, incognito = false, privacyRevision = 0)
        var access by mutableStateOf(originalAccess)
        var shown by mutableStateOf(composedEntries(stack.entries, null))
        var chrome: HubChrome? = null
        setContent {
            NavEntries(shown, rememberSaveableStateHolder()) {
                val session = LocalTemporaryHubSearch.current?.session(access)
                if (session != null) chrome = remember(session) { HubChrome(api, test, session) }
            }
        }
        val scope = SearchAudienceScope("work", null)
        val filtered = Screen.HubChannel(RailChannel("signal:fixture", "Signal", "signal", accountId = "signal:fixture"))
        val alice = ChatPick(7, "Alice Example")
        val bob = ChatPick(8, "Bob Example")

        for ((source, searchScreen, mode) in listOf(
            Triple(filtered, Screen.HubChannel(null, openSearchOnEntry = true), NewChatMode.Group),
            Triple(Screen.Broadcasts, Screen.HubChannel(null, selectBlastAudience = true), NewChatMode.Blast),
        )) {
            access = originalAccess
            stack.push(source)
            stack.push(searchScreen)
            val entry = stack.top
            shown = composedEntries(stack.entries, null)
            frame()
            val before = checkNotNull(chrome)
            val session = before.searchSession
            assertTrue(session.takeFocusRequest())
            assertEquals(true.takeIf { searchScreen.selectBlastAudience }, session.audienceFor(scope)?.blastOnly)
            session.edit("fictional query")
            session.beginAudience(scope)
            session.toggleAudienceRecipient(scope, alice)
            session.toggleAudienceRecipient(scope, bob)

            val saved = stack.save()
            assertFalse(saved.contains("fictional query"))
            val restored = checkNotNull(BackStack.restore(saved)).top.temporaryHubSearch?.session(originalAccess)
            assertEquals("", checkNotNull(restored).query)
            assertNotSame(session, restored)

            for (destination in listOf(SearchAudienceReview(scope.profileId, mode, listOf(alice, bob)), Screen.Profile(alice.id))) {
                val oldChrome = chrome
                stack.push(destination)
                shown = composedEntries(stack.entries, null)
                assertTrue(entry !in shown)
                frame()
                assertTrue(stack.pop())
                shown = composedEntries(stack.entries, null)
                frame()
                val reopened = checkNotNull(chrome)
                assertNotSame(oldChrome, reopened)
                assertSame(session, reopened.searchSession)
                assertTrue(reopened.search.open)
                assertEquals("fictional query", reopened.searchSession.query)
                assertEquals(searchScreen.selectBlastAudience, reopened.searchSession.audienceFor(scope)?.blastOnly)
                assertEquals(listOf(alice, bob), reopened.searchSession.audienceFor(scope)?.picks)
                assertFalse(reopened.searchSession.takeFocusRequest())
            }

            stack.push(Screen.Profile(alice.id))
            shown = composedEntries(stack.entries, null)
            frame()
            access = originalAccess.copy(incognito = true, privacyRevision = 1)
            assertTrue(stack.pop())
            shown = composedEntries(stack.entries, null)
            frame()
            val privateSearch = checkNotNull(chrome).searchSession
            assertNotSame(session, privateSearch)
            assertEquals("", privateSearch.query)
            assertNull(privateSearch.audienceFor(scope))
            assertFalse(privateSearch.takeFocusRequest())

            assertTrue(stack.pop())
            shown = composedEntries(stack.entries, null)
            frame()
            assertEquals(source, stack.top.screen)
            stack.push(searchScreen)
            shown = composedEntries(stack.entries, null)
            frame()
            assertNotSame(privateSearch, checkNotNull(chrome).searchSession)
            stack.popToRoot()
            shown = composedEntries(stack.entries, null)
            frame()
        }
    }

    @Test
    fun returningFromProfileRetainsTheExactGraphSimulationAndCamera() = runHeadless {
        val stack = BackStack(Screen.Hub, Screen.GraphNetwork())
        var shown by mutableStateOf(composedEntries(stack.entries, null))
        var camera: ForceGraphController? = null
        var layout: ForceSim? = null
        setContent {
            NavEntries(shown, rememberSaveableStateHolder()) { entry ->
                if (entry.screen is Screen.GraphNetwork) {
                    camera = remember { ForceGraphController() }
                    layout = remember { ForceSim(listOf(ForceNode(7, "Alice")), emptyList()) }
                }
            }
        }
        val expectedCamera = checkNotNull(camera)
        val expectedLayout = checkNotNull(layout)
        expectedCamera.pan = Offset(32f, -14f)
        expectedCamera.scale = 0.3f
        repeat(8) { expectedLayout.tick() }
        val x = expectedLayout.x.single()
        val y = expectedLayout.y.single()
        val alpha = expectedLayout.alpha

        for (destination in listOf(Screen.Profile(7), Screen.Group(42), Screen.Channel(43, "Book club"))) {
            stack.push(destination)
            shown = composedEntries(stack.entries, null)
            frame()
            stack.pop()
            shown = composedEntries(stack.entries, null)
            frame()
            assertSame(expectedLayout, layout)
        }
        assertSame(expectedCamera, camera)
        assertSame(expectedLayout, layout)
        assertEquals(Offset(32f, -14f), camera!!.pan)
        assertEquals(0.3f, camera!!.scale)
        assertEquals(x, layout!!.x.single())
        assertEquals(y, layout!!.y.single())
        assertEquals(alpha, layout!!.alpha)

        stack.pop()
        shown = composedEntries(stack.entries, null)
        frame()
        stack.push(Screen.GraphNetwork())
        shown = composedEntries(stack.entries, null)
        frame()
        assertNotSame(expectedLayout, layout)
    }

    @Test
    fun savedContactPreviewArrivesWhileRankedSearchIsPending() = runHeadless {
        val alice = RankedResult(kind = "person", person = PeopleRow(1, "Alice Contact", savedContactPreview = true))
        val bob = RankedResult(kind = "person", person = PeopleRow(2, "Bob Contact", savedContactPreview = true))
        val final = SearchResponse(searchId = "reserved-bob", results = listOf(bob.copy(
            person = PeopleRow(2, "Bob Contact", identities = listOf(IdentityInfo(3, "androidcontacts", "fixture"))),
        )))
        val reservations = listOf("reserved-alice", final.searchId).iterator()
        val methods = mutableListOf<Pair<String, JsonObject>>()
        var aliceReply: Continuation<JsonElement>? = null
        var finalReply: Continuation<JsonElement>? = null
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()

            override suspend fun call(method: String, params: JsonObject): JsonElement {
                methods += method to params
                val query = params["query"]
                return when (method) {
                    "search.contacts_preview" -> if (query == JsonPrimitive("alice")) suspendCoroutine { aliceReply = it }
                        else MostJson.encodeToJsonElement(listOf(bob))
                    "search.reserve" -> JsonObject(mapOf("search_id" to JsonPrimitive(reservations.next())))
                    "search.query" -> if (query == JsonPrimitive("alice")) awaitCancellation() else suspendCoroutine { finalReply = it }
                    "search.cancel" -> JsonObject(emptyMap())
                    else -> error("unexpected search method")
                }
            }
        })
        var query by mutableStateOf("alice")
        var shown: SearchResponse? = null
        try {
            setContent { shown = rememberPeopleSearch(api, query, "hub", "work", rail = HubFilter(accountIds = listOf("phone:1"))).first }
            frame()
            assertNotNull(aliceReply)
            assertNull(shown)

            query = "bob"
            frame()
            val preview = SearchResponse(results = listOf(bob), partial = true)
            assertEquals(preview, shown)
            assertNotNull(finalReply)
            val lookup = methods.single { it.first == "search.contacts_preview" && it.second["query"] == JsonPrimitive("bob") }
            assertTrue(methods.indexOf(lookup) < methods.indexOfFirst { it.first == "search.query" && it.second["query"] == JsonPrimitive("bob") })
            assertEquals(JsonPrimitive("work"), lookup.second["profile_id"])
            assertEquals(railJson(HubFilter(accountIds = listOf("phone:1"))), lookup.second["rail"])
            assertTrue(bob.person!!.isSavedSearchContact)

            aliceReply?.resume(MostJson.encodeToJsonElement(listOf(alice)))
            aliceReply = null
            frame()
            assertEquals(preview, shown, "a delayed preview from the replaced query must be ignored")

            // The final ranking supersedes the preview without creating another row for Bob.
            finalReply?.resume(MostJson.encodeToJsonElement(final))
            finalReply = null
            frame()
            assertEquals(final, shown)
        } finally {
            aliceReply?.resume(JsonArray(emptyList()))
            finalReply?.resume(MostJson.encodeToJsonElement(final))
        }
    }

    @Test
    fun replacingInboxSearchCancelsReservationBeforeLateReply() = runHeadless {
        val alice = SearchResponse(searchId = "reserved-alice",
            results = listOf(RankedResult(kind = "person", person = PeopleRow(id = 1, displayName = "Alice Contact"))))
        val bobMessage = RankedResult(kind = "message", message = SearchHit("item", 7, snippet = "[workspace] Bob"))
        val bobContact = RankedResult(kind = "person", person = PeopleRow(id = 2, displayName = "Bob Contact",
            identities = listOf(IdentityInfo(3, "androidcontacts", "fake-contact"))))
        val bob = SearchResponse(searchId = "reserved-bob",
            results = listOf(bobContact, bobMessage))
        val aliceAgain = "reserved-alice-new"
        val reservations = listOf(alice.searchId, bob.searchId, aliceAgain).iterator()
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val progress = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var heldAlice: Continuation<JsonElement>? = null
        var heldBob: Continuation<JsonElement>? = null
        var aliceReturned = false
        val api = Api(object : CoreClient {
            override val events = progress

            override suspend fun call(method: String, params: JsonObject): JsonElement {
                if (method == "search.contacts_preview") return JsonArray(emptyList())
                calls += method to params
                return when (method) {
                    "search.reserve" -> JsonObject(mapOf("search_id" to JsonPrimitive(reservations.next())))
                    "search.cancel" -> JsonObject(emptyMap())
                    "search.query" -> when (params["query"]) {
                        JsonPrimitive("alice") -> {
                            assertNull(heldAlice)
                            // The fake transport can finish even after the query coroutine is canceled.
                            val response = suspendCoroutine<JsonElement> { heldAlice = it }
                            aliceReturned = true
                            response
                        }
                        JsonPrimitive("bob") -> suspendCoroutine<JsonElement> { heldBob = it }
                        else -> error("unexpected search query")
                    }
                    else -> error("unexpected search method")
                }
            }
        })
        fun releaseAlice(reply: Result<JsonElement> = Result.success(MostJson.encodeToJsonElement(alice))) {
            val continuation = heldAlice ?: return
            heldAlice = null
            continuation.resumeWith(reply)
        }
        fun releaseBob() {
            val continuation = heldBob ?: return
            heldBob = null
            continuation.resume(MostJson.encodeToJsonElement(bob))
        }
        fun emitPreview(id: String, results: List<RankedResult>) {
            assertTrue(progress.tryEmit(JsonObject(mapOf(
                "type" to JsonPrimitive("search.progress"),
                "search_id" to JsonPrimitive(id),
                "results" to MostJson.encodeToJsonElement(results),
            ))))
        }
        fun canceledIds() = calls.filter { it.first == "search.cancel" }.map { it.second["search_id"] }

        var query by mutableStateOf("alice")
        var shown: SearchResponse? = null
        var liveId = ""
        var liveQuery = ""
        val shownAfterReplacement = mutableListOf<String?>()
        try {
            setContent {
                val currentQuery = query
                val (response, live) = rememberPeopleSearch(api, currentQuery, "hub")
                shown = response
                liveId = live.searchId
                liveQuery = live.query
                if (currentQuery == "bob") shownAfterReplacement += response?.searchId
            }
            frame()
            assertNotNull(heldAlice, "Alice entered the transport and remains suspended")
            assertEquals(listOf("search.reserve", "search.query"), calls.map { it.first })
            assertEquals(JsonPrimitive(alice.searchId), calls[1].second["search_id"])
            assertEquals(JsonPrimitive(true), calls[1].second["live"])
            assertEquals(JsonPrimitive(true), calls[1].second["progressive"])
            assertNull(shown)
            emitPreview(alice.searchId, emptyList())
            frame()
            assertNull(shown, "an empty preview must leave the search in progress")
            emitPreview(alice.searchId, alice.results + alice.results)
            frame()
            assertEquals(alice.copy(partial = true), shown)
            assertEquals("", liveId, "early local rows must not reuse live results")
            assertFalse(aliceReturned)

            query = "bob"
            frame()
            assertNotNull(heldAlice)
            assertFalse(aliceReturned)
            assertEquals(listOf("search.reserve", "search.query", "search.cancel", "search.reserve", "search.query"),
                calls.map { it.first })
            assertEquals(listOf(JsonPrimitive(alice.searchId)), canceledIds())
            assertEquals(JsonPrimitive(bob.searchId), calls[4].second["search_id"])
            assertEquals(JsonPrimitive(true), calls[4].second["live"])
            assertNotNull(heldBob)
            assertNull(shown)
            emitPreview(alice.searchId, alice.results)
            frame()
            assertNull(shown, "the replaced reservation cannot republish an old preview")
            emitPreview(bob.searchId, listOf(bobMessage))
            frame()
            assertEquals(bob.copy(results = listOf(bobMessage), partial = true), shown,
                "an available message must render before a slower contact lookup")
            emitPreview(bob.searchId, listOf(bobContact, bobContact))
            frame()
            val bobPreview = bob.copy(results = listOf(bobMessage, bobContact), partial = true)
            assertEquals(bobPreview, shown)
            val sections = searchSections(blendSearchRows(bobPreview.results, emptyList(), null))
            assertEquals(bobContact, (sections[SearchSection.Contacts]?.single() as SearchRow.Local).result)

            releaseAlice()
            frame()
            assertTrue(aliceReturned, "the old transport actually returned after Bob became current")
            assertEquals(bobPreview, shown)

            releaseBob()
            frame()
            assertEquals(bob, shown)
            assertEquals(bob.searchId, liveId)
            assertEquals("bob", liveQuery)
            assertTrue(shownAfterReplacement.all { it == null || it == bob.searchId })
            assertEquals(listOf(JsonPrimitive(alice.searchId)), canceledIds())
            emitPreview(bob.searchId, bob.results.take(1))
            frame()
            assertEquals(bob, shown, "a late progress event must not replace the final ranked rows")

            query = "alice"
            frame()
            assertNull(shown, "revisiting the same text starts with new criteria ownership")
            emitPreview(alice.searchId, alice.results)
            frame()
            assertNull(shown)
            emitPreview(aliceAgain, alice.results)
            frame()
            assertEquals(alice.copy(searchId = aliceAgain, partial = true), shown)
            releaseAlice(Result.failure(IllegalStateException("fixture failure")))
            frame()
            assertEquals(alice.copy(searchId = aliceAgain, failed = true), shown)
            assertEquals(3, calls.count { it.first == "search.query" })
            assertTrue(calls.all { it.first in setOf("search.reserve", "search.query", "search.cancel") })

            setContent {}
            frame()
            assertEquals(listOf(JsonPrimitive(alice.searchId), JsonPrimitive(bob.searchId), JsonPrimitive(aliceAgain)), canceledIds())
        } finally {
            releaseAlice()
            releaseBob()
        }
    }

    @Test
    fun aClosedScreensStateIsForgotten() = runHeadless {
        val stack = BackStack(Screen.Hub, Screen.GraphMap())
        var mapList: LazyListState? = null
        var shown by mutableStateOf(composedEntries(stack.entries, null))
        val holder = mutableStateOf<androidx.compose.runtime.saveable.SaveableStateHolder?>(null)
        setContent {
            val h = rememberSaveableStateHolder()
            holder.value = h
            NavEntries(shown, h) { e -> if (e.screen is Screen.GraphMap) mapList = rememberLazyListState() }
        }
        mapList!!.requestScrollToItem(9)
        val closed = stack.top.id
        stack.pop()
        holder.value!!.removeState(closed)
        shown = composedEntries(stack.entries, null)
        frame()
        // Opened again from the rail: a new entry, so a fresh map.
        stack.push(Screen.GraphMap())
        shown = composedEntries(stack.entries, null)
        frame()
        assertEquals(0, mapList!!.firstVisibleItemIndex)
    }
}

/** No UI nodes: these tests compose state only. */
private object NoNodes : AbstractApplier<Unit>(Unit) {
    override fun insertTopDown(index: Int, instance: Unit) {}
    override fun insertBottomUp(index: Int, instance: Unit) {}
    override fun remove(index: Int, count: Int) {}
    override fun move(from: Int, to: Int, count: Int) {}
    override fun onClear() {}
}

@OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
private class Headless(
    val test: TestScope, val clock: BroadcastFrameClock, val composition: Composition, val recomposer: Recomposer,
) {
    fun setContent(content: @androidx.compose.runtime.Composable () -> Unit) = composition.setContent(content)

    /**
     * Applies the state changes and runs recomposition until the recomposer is idle. Other desktop
     * tests start Compose's global snapshot manager, which can deliver this test's apply
     * notification from its own thread a moment later, so one pass is not always enough: the
     * frame repeats while the recomposer has work, and waits briefly for a late notification.
     */
    fun frame() {
        Snapshot.sendApplyNotifications()
        test.advanceUntilIdle()
        clock.sendFrame(0L)
        test.advanceUntilIdle()
        val start = kotlin.time.TimeSource.Monotonic.markNow()
        var quiet = 0
        // Settle: at least 20 ms and 200 quiet passes in a row, at most 2 s.
        while (start.elapsedNow() < kotlin.time.Duration.parse("2s") &&
            (quiet < 200 || start.elapsedNow() < kotlin.time.Duration.parse("20ms"))) {
            Snapshot.sendApplyNotifications()
            test.advanceUntilIdle()
            if (recomposer.hasPendingWork) {
                clock.sendFrame(0L)
                test.advanceUntilIdle()
                quiet = 0
            } else {
                quiet++
            }
        }
    }
}

private fun runHeadless(block: Headless.() -> Unit) = runTest {
    val clock = BroadcastFrameClock()
    withContext(clock) {
        val recomposer = Recomposer(coroutineContext)
        val job = launch { recomposer.runRecomposeAndApplyChanges() }
        val composition = Composition(NoNodes, recomposer)
        try {
            Headless(this@runTest, clock, composition, recomposer).block()
        } finally {
            composition.dispose()
            recomposer.cancel()
            job.cancel()
        }
    }
}
