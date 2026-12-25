package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class SuggestionActionsTest {
    private class TestCore(private val respond: suspend (String) -> String) : CoreClient {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        override val events = MutableSharedFlow<JsonObject>()

        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method to params
            return MostJson.parseToJsonElement(respond(method))
        }
    }

    @Test
    fun badgeSeedsOnlyTheMatchingActiveProfileAndScope() = runTest {
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> """[{"id":"people","persons":[{"id":1},{"id":2}]}]"""
                "groups.suggestions" -> "[]"
                else -> error(method)
            }
        }
        val api = Api(core)
        val badgeScope = SuggestionScope(EverythingProfileId, GlobalProfileId)
        assertEquals(1, api.suggestionCardCount(badgeScope))
        val different = SuggestionsState(this, EverythingProfileId, EverythingProfileId)
        different.seed(api)
        assertEquals(0, different.count)
        val matching = SuggestionsState(this, badgeScope.profileId, badgeScope.activeProfileId)
        matching.seed(api)
        assertEquals(listOf("p:people"), shownSuggestionKeys(matching))
        assertFalse(matching.peopleActionsReady)
        val incognito = SuggestionsState(this, badgeScope.profileId, badgeScope.activeProfileId, incognito = true)
        incognito.seed(api)
        assertEquals(0, incognito.count)
        matching.reload(api)
        assertTrue(matching.peopleActionsReady)
        assertEquals(2, core.calls.size)
        api.suggestionReads.invalidate(accessChanged = true)
        val revoked = SuggestionsState(this, badgeScope.profileId, badgeScope.activeProfileId)
        revoked.seed(api)
        assertEquals(0, revoked.count)
    }

    @Test
    fun aCountWhoseDataKeepsChangingFailsInsteadOfReadingZero() = runTest {
        lateinit var api: Api
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> {
                    api.suggestionReads.invalidate()
                    """[{"id":"people","persons":[{"id":1},{"id":2}]}]"""
                }
                "groups.suggestions" -> "[]"
                else -> error(method)
            }
        }
        api = Api(core)
        assertFailsWith<CoreError> { api.suggestionCardCount(SuggestionScope(EverythingProfileId, GlobalProfileId)) }
    }

    @Test
    fun aMergeAndItsEventBurstKeepOtherCardsAndShareOneFreshRead() = runTest {
        val survivor = """{"id":"other","persons":[{"id":3},{"id":4},{"id":5}]}"""
        val merged = CompletableDeferred<Unit>()
        val updated = CompletableDeferred<Unit>()
        var peopleReads = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (++peopleReads == 1) {
                    """[{"id":"acted","persons":[{"id":1},{"id":2}]},$survivor]"""
                } else {
                    updated.await()
                    "[$survivor]"
                }
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    merged.await()
                    """{"person_id":1,"undo":["fixture-op"]}"""
                }
                else -> error(method)
            }
        }
        val api = Api(core)
        val state = SuggestionsState(this, EverythingProfileId)
        backgroundScope.launch(start = CoroutineStart.UNDISPATCHED) { api.observeSuggestionReads() }
        backgroundScope.launch(start = CoroutineStart.UNDISPATCHED) { state.watchRefreshes(api) }
        testScheduler.runCurrent()
        val acted = state.personCardList.first()
        val selection = CardSelection(listOf(1, 2))
        state.mergePersons(api, acted, selection)
        state.mergePersons(api, acted, selection)
        testScheduler.runCurrent()

        repeat(3) {
            for (type in listOf("hub.changed", "people.changed", "discovery.changed", "account.changed")) {
                core.events.emit(buildJsonObject { put("type", type) })
            }
        }
        testScheduler.runCurrent()
        assertEquals(0L, api.suggestionReads.accessRevision.value)
        assertEquals(1, peopleReads)
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        assertFalse(state.initialLoading)

        merged.complete(Unit)
        testScheduler.runCurrent()
        assertEquals(2, peopleReads)
        assertEquals(listOf("fixture-op"), state.lastUndo?.ops)
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        assertFalse(state.initialLoading)
        assertEquals(1, core.calls.count { it.first == "people.cluster_review_merge" })

        updated.complete(Unit)
        testScheduler.advanceTimeBy(500)
        testScheduler.runCurrent()
        assertEquals(2, peopleReads)
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        assertFalse(state.initialLoading)
    }

    @Test
    fun accessRevocationRejectsAnInFlightReadAndOldActions() = runTest {
        val stale = CompletableDeferred<Unit>()
        var peopleReads = 0
        val original = """[{"id":"old","persons":[{"id":1},{"id":2}]}]"""
        val api = Api(TestCore { method ->
            when (method) {
                "people.clusters" -> when (++peopleReads) {
                    1 -> original
                    2 -> { stale.await(); original }
                    else -> "[]"
                }
                "groups.suggestions" -> "[]"
                else -> error(method)
            }
        })
        val state = SuggestionsState(this, EverythingProfileId) { api.suggestionReads.accessRevision.value == 0L }
        state.reload(api)
        api.suggestionReads.onEvent(buildJsonObject { put("type", "people.changed") })
        val request = launch { state.reload(api) }
        testScheduler.runCurrent()
        assertEquals(2, peopleReads)
        api.suggestionReads.onEvent(buildJsonObject {
            put("type", "account.changed")
            put("account", buildJsonObject { put("state", "CONTACTS_OFF") })
        })
        assertFalse(state.canOpenPerson())
        assertFalse(state.canOpenGroup())
        val current = SuggestionsState(this, EverythingProfileId)
        current.seed(api)
        assertEquals(0, current.count)
        stale.complete(Unit)
        request.join()
        current.reload(api)
        assertEquals(0, current.count)
        assertFalse(current.initialLoading)
    }

    @Test
    fun acceptedPersonDismissStaysRemovedWhenTheBackgroundReadFails() = runTest {
        var dismissed = false
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (dismissed) throw CoreError("People refresh failed") else
                    """[{"id":"acted","persons":[{"id":1},{"id":2}]},{"id":"other","persons":[{"id":3},{"id":4}]}]"""
                "groups.suggestions" -> "[]"
                "people.cluster_dismiss" -> { dismissed = true; """{"undo":["fixture-dismiss"]}""" }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, EverythingProfileId)
        val api = Api(core)
        state.reload(api)
        state.dismissPersons(api, state.personCardList.first())
        testScheduler.runCurrent()
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        assertEquals(listOf("fixture-dismiss"), state.lastUndo?.ops)
        assertEquals("People refresh failed", state.error)
        assertFalse(state.initialLoading)
    }

    @Test
    fun acceptedGroupMergeStaysRemovedWhenTheBackgroundReadFails() = runTest {
        var merged = false
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> """[{"id":"other","persons":[{"id":3},{"id":4}]}]"""
                "groups.suggestions" -> if (merged) throw CoreError("Group refresh failed") else
                    """[{"id":"pair","exact_roster":true,"conversations":[{"id":1},{"id":2}]}]"""
                "groups.merge_suggestions" -> { merged = true; """{"conversation_id":1}""" }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, EverythingProfileId)
        val api = Api(core)
        state.reload(api)
        state.reviewGroups(checkNotNull(state.groupCardList.single().review(CardSelection(listOf(1, 2)))))
        state.confirmGroupMerge(api)
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        testScheduler.runCurrent()
        assertEquals(listOf("p:other"), shownSuggestionKeys(state))
        assertEquals("Group refresh failed", state.error)
    }

    @Test
    fun readyPeopleAppearWhileGroupReadStillWaitsAndSurviveItsFailure() = runTest {
        val peopleReady = CompletableDeferred<Unit>()
        val groupsReady = CompletableDeferred<Unit>()
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> {
                    peopleReady.await()
                    """[{"id":"people","persons":[{"id":1},{"id":2}]}]"""
                }
                "groups.suggestions" -> {
                    groupsReady.await()
                    throw CoreError("Group lookup failed")
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, EverythingProfileId)
        val request = launch { state.reload(Api(core)) }
        testScheduler.runCurrent()
        assertEquals(setOf("people.clusters", "groups.suggestions"), core.calls.map { it.first }.toSet())
        peopleReady.complete(Unit)
        testScheduler.runCurrent()
        assertTrue(state.loading)
        assertEquals(listOf("p:people"), shownSuggestionKeys(state))
        groupsReady.complete(Unit)
        request.join()
        assertFalse(state.loading)
        assertEquals("Group lookup failed", state.error)
        assertEquals(listOf("p:people"), shownSuggestionKeys(state))
    }

    @Test
    fun anInFlightResponseCannotRepopulateAnInvalidatedSnapshot() = runTest {
        val oldRead = CompletableDeferred<Unit>()
        var reads = 0
        val core = TestCore { method ->
            check(method == "people.clusters")
            if (++reads == 1) {
                oldRead.await()
                """[{"id":"stale","persons":[{"id":1},{"id":2}]}]"""
            } else "[]"
        }
        val api = Api(core)
        val key = SuggestionScope("fixture-profile", "fixture-profile")
        val request = launch { api.suggestionReads.people(api, key) }
        testScheduler.runCurrent()
        assertEquals(1, reads)
        api.suggestionReads.invalidate(accessChanged = true)
        oldRead.complete(Unit)
        request.join()
        assertEquals(2, reads)
        assertEquals(emptyList(), api.suggestionReads.cachedPeople(key))
    }

    @Test
    fun forceStaysBusyUntilRecalculationAndBothListsComplete() = runTest {
        val recalculated = CompletableDeferred<Unit>()
        val groupsLoaded = CompletableDeferred<Unit>()
        val core = TestCore { method ->
            when (method) {
                "people.recalculate_suggestions" -> {
                    recalculated.await()
                    """{"ok":true}"""
                }
                "people.clusters" -> """[{"id":"people","persons":[{"id":1},{"id":2}]}]"""
                "groups.suggestions" -> {
                    groupsLoaded.await()
                    """[{"id":"rooms","exact_roster":true,"member_count":2,"conversations":[{"id":1},{"id":2}]}]"""
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "example-profile")
        state.requestRecalculation()
        val request = launch(start = CoroutineStart.UNDISPATCHED) { state.reload(Api(core)) }

        state.requestRecalculation()
        assertTrue(state.recalculating)
        assertEquals(listOf("people.recalculate_suggestions"), core.calls.map { it.first })

        recalculated.complete(Unit)
        testScheduler.runCurrent()
        assertTrue(state.recalculating)
        assertEquals(listOf("people.recalculate_suggestions", "people.clusters", "groups.suggestions"), core.calls.map { it.first })

        groupsLoaded.complete(Unit)
        request.join()
        assertFalse(state.recalculating)
        assertNull(state.recalculationError)
        assertEquals(2, state.count)
        val scope = JsonPrimitive("example-profile")
        assertEquals(scope, core.calls.first().second["profile_id"])
        assertEquals(scope, core.calls.last().second["profile_id"])
    }

    @Test
    fun failedRecalculationKeepsTheCurrentCardsAndShowsTheError() = runTest {
        val core = TestCore { method ->
            if (method == "people.recalculate_suggestions") throw CoreError("Local recalculation failed")
            error(method)
        }
        val state = SuggestionsState(this, EverythingProfileId)
        state.loaded(listOf(ClusterView("people", persons = listOf(PersonSummary(1), PersonSummary(2)))), emptyList())
        state.requestRecalculation()
        state.reload(Api(core))
        assertEquals(1, state.count)
        assertFalse(state.recalculating)
        assertEquals("Local recalculation failed", state.recalculationError)
    }

    @Test
    fun anOlderRefreshCannotHideTheRestoredCard() = runTest {
        val oldGroupRead = CompletableDeferred<Unit>()
        var undone = false
        var groupReads = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (undone) """[{"id":"people","persons":[{"id":1},{"id":3}]}]""" else "[]"
                "groups.suggestions" -> {
                    if (groupReads++ == 0) oldGroupRead.await()
                    "[]"
                }
                "people.undo_ops" -> {
                    undone = true
                    "null"
                }
                else -> error(method)
            }
        }
        val api = Api(core)
        val state = SuggestionsState(this, EverythingProfileId)
        state.lastUndo = SuggestionUndo("Merged 2 contacts", listOf("merge-op"))

        val oldRefresh = launch(start = CoroutineStart.UNDISPATCHED) { state.reload(api) }
        testScheduler.runCurrent()
        assertEquals(1, groupReads)
        state.undoLast(api)
        testScheduler.runCurrent()
        assertTrue(undone)
        oldGroupRead.complete(Unit)
        oldRefresh.join()
        testScheduler.runCurrent()

        assertEquals(listOf("p:people"), shownSuggestionKeys(state))
        assertEquals(listOf(1L, 3L), state.personCardList.single().members.map { it.id })
    }

    @Test
    fun partialReviewSendsOnlyTheChosenMergeAndUndoRestoresTheCard() = runTest {
        val initial = """[{"id":"fixture","persons":[{"id":1},{"id":2},{"id":3},{"id":4}]}]"""
        val updated = """[{"id":"fresh","persons":[{"id":1},{"id":3},{"id":4},{"id":5}],"pairs":[[1,3],[1,5]]}]"""
        var merged = false
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (merged) updated else initial
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    merged = true
                    """{"person_id":1,"undo":["merge-only"],"overflow_person_ids":[5]}"""
                }
                "people.undo_ops" -> {
                    merged = false
                    "null"
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "fixture-profile")
        val api = Api(core)
        state.reload(api)
        val card = state.personCardList.single()
        state.mergePersons(api, card, CardSelection(listOf(1, 2, 3, 4), setOf(1, 2)))
        testScheduler.runCurrent()
        assertEquals("p:fixture", state.personCardList.single().key)
        assertEquals(listOf(3L, 4L, 1L, 5L), state.personCardList.single().members.map { it.id })
        val review = core.calls.single { it.first == "people.cluster_review_merge" }.second
        assertEquals("[1,2]", review["person_ids"].toString())
        assertEquals("[3,4]", review["rest_ids"].toString())
        assertEquals(JsonPrimitive("fixture-profile"), review["profile_id"])
        state.undoLast(api)
        testScheduler.runCurrent()
        assertEquals(listOf(1L, 2L, 3L, 4L), state.personCardList.single().members.map { it.id })
    }

    @Test
    fun acceptedThreeWayCardStaysClosedWhileNewMatchesRemainVisible() = runTest {
        val original = """{"id":"original","persons":[{"id":1},{"id":2},{"id":3}]}"""
        val second = """{"id":"second","persons":[{"id":5},{"id":6}]}"""
        val third = """{"id":"third","persons":[{"id":7},{"id":8}]}"""
        val fresh = """{"id":"fresh","persons":[{"id":1},{"id":9}],"pairs":[[1,9]]}"""
        var merges = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> when (merges) {
                    0 -> "[$original,$second,$third]"
                    1 -> "[$second,$third]"
                    2 -> "[$third]"
                    else -> "[$original,$fresh]"
                }
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> when (++merges) {
                    1 -> """{"person_id":1,"undo":["merge-first"]}"""
                    2 -> """{"person_id":5,"undo":["merge-second"]}"""
                    3 -> """{"person_id":7,"undo":["merge-third"]}"""
                    else -> error("accepted suggestion was submitted again")
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "fixture-profile")
        val api = Api(core)
        state.reload(api)
        val originalCard = state.personCardList.first()
        repeat(3) {
            val current = state.personCardList.first()
            state.mergePersons(api, current, CardSelection(current.members.map { it.id }))
            testScheduler.runCurrent()
        }
        assertEquals(listOf("p:fresh"), shownSuggestionKeys(state))
        assertEquals(listOf(1L, 9L), state.personCardList.single().members.map { it.id })
        state.mergePersons(api, originalCard, CardSelection(listOf(1, 2, 3)))
        testScheduler.runCurrent()
        assertEquals(3, core.calls.count { it.first == "people.cluster_review_merge" })
    }

    @Test
    fun threeWayMergeKeepsSelectedSeatsHiddenAcrossRekeyAndFailedRefresh() = runTest {
        val first = """{"id":101,"network":"gmail","native_id":"first@example.com"}"""
        val second = """{"id":102,"network":"telegram","native_id":"fixture-second"}"""
        val third = """{"id":103,"network":"whatsapp","native_id":"fixture-third"}"""
        val captured = """{"id":1,"identities":[$first]},{"id":2,"identities":[$second]},{"id":3,"identities":[$third]}"""
        val separate = """{"id":"separate","persons":[{"id":7},{"id":8}]}"""
        val reviewed = CompletableDeferred<Unit>()
        val staleRead = CompletableDeferred<Unit>()
        val failedRead = CompletableDeferred<Unit>()
        var peopleReads = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> when (++peopleReads) {
                    1 -> """[{"id":"original","persons":[$captured]}]"""
                    2 -> {
                        staleRead.await()
                        """[{"id":"rekeyed","persons":[$captured,{"id":4}]},$separate]"""
                    }
                    3 -> {
                        failedRead.await()
                        throw CoreError("People refresh failed")
                    }
                    else -> """[{"id":"fresh","persons":[{"id":1,"identities":[$first,$second,$third]},{"id":4}]},$separate]"""
                }
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    reviewed.await()
                    """{"person_id":1,"undo":["one-merge"]}"""
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "fixture-profile")
        val api = Api(core)
        state.reload(api)
        state.mergePersons(api, state.personCardList.single(), CardSelection(listOf(1, 2, 3)))
        testScheduler.runCurrent()

        api.suggestionReads.invalidate()
        val refresh = launch { state.reload(api) }
        testScheduler.runCurrent()
        assertEquals(2, peopleReads)
        staleRead.complete(Unit)
        refresh.join()
        assertEquals(listOf("p:separate"), shownSuggestionKeys(state))

        reviewed.complete(Unit)
        testScheduler.runCurrent()
        assertEquals(3, peopleReads)
        assertEquals(listOf("one-merge"), state.lastUndo?.ops)
        assertEquals(listOf("p:separate"), shownSuggestionKeys(state))
        failedRead.complete(Unit)
        testScheduler.runCurrent()
        assertEquals("People refresh failed", state.error)
        assertEquals(listOf("p:separate"), shownSuggestionKeys(state))

        state.reload(api)
        assertEquals(listOf("p:fresh", "p:separate"), shownSuggestionKeys(state))
        assertEquals(listOf(1L, 4L), state.personCardList.first().members.map { it.id })
    }

    @Test
    fun failedMergeRestoresTheSelectedPeopleInTheLatestCard() = runTest {
        val captured = """{"id":1,"identities":[{"id":101,"network":"gmail","native_id":"first@example.com"}]},{"id":2,"identities":[{"id":102,"network":"telegram","native_id":"fixture-second"}]}"""
        val review = CompletableDeferred<Unit>()
        var reads = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (++reads == 1) """[{"id":"original","persons":[$captured]}]"""
                    else """[{"id":"current","persons":[$captured,{"id":3}]}]"""
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    review.await()
                    throw CoreError("Merge could not complete")
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "fixture-profile")
        val api = Api(core)
        state.reload(api)
        state.mergePersons(api, state.personCardList.single(), CardSelection(listOf(1, 2)))
        testScheduler.runCurrent()
        api.suggestionReads.invalidate()
        state.reload(api)
        assertEquals(emptyList(), shownSuggestionKeys(state))

        review.complete(Unit)
        testScheduler.runCurrent()
        assertEquals(listOf("p:current"), shownSuggestionKeys(state))
        assertEquals(listOf(1L, 2L, 3L), state.personCardList.single().members.map { it.id })
        assertNull(state.lastUndo)
    }

    @Test
    fun staleServerReviewReloadsInsteadOfRestoringTheOldCard() = runTest {
        var calls = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (calls == 0) {
                    """[{"id":"original","persons":[{"id":1,"identities":[{"id":101}]},{"id":2,"identities":[{"id":102}]}]}]"""
                } else {
                    """[{"id":"current","persons":[{"id":1,"identities":[{"id":101},{"id":102}]},{"id":3,"identities":[{"id":103}]}]}]"""
                }
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    calls++
                    throw CoreError("the contact suggestion has changed", "suggestion_changed")
                }
                else -> error(method)
            }
        }
        val state = SuggestionsState(this, "fixture-profile")
        val api = Api(core)
        state.reload(api)
        state.mergePersons(api, state.personCardList.single(), CardSelection(listOf(1, 2)))
        testScheduler.runCurrent()
        assertEquals(listOf("p:current"), shownSuggestionKeys(state))
        assertEquals("The selected contacts changed. Review the refreshed list.", state.error)
        val review = core.calls.single { it.first == "people.cluster_review_merge" }.second
        assertEquals("""{"1":[101],"2":[102]}""", review["expected_identities"].toString())
    }

    @Test
    fun reviewedThreeWayMergeWaitsForExplicitConfirmationAndOffersUndo() = runTest {
        val initial = """[{"id":"original","persons":[{"id":1,"identities":[{"id":101,"network":"gmail","native_id":"first@example.com"}]},{"id":2,"identities":[{"id":102,"network":"gmail","native_id":"second@example.com"}]},{"id":3,"identities":[{"id":103,"network":"telegram","native_id":"301"}]}]}]"""
        var attempts = 0
        var merged = false
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (merged) "[]" else initial
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    if (++attempts <= 2) throw CoreError("confirm", "confirm_reviewed_contacts")
                    merged = true
                    """{"person_id":1,"undo":["one-merge"]}"""
                }
                "people.undo_ops" -> {
                    merged = false
                    "null"
                }
                else -> error(method)
            }
        }
        val api = Api(core)
        val state = SuggestionsState(this, "fixture-profile")
        state.reload(api)
        val selection = CardSelection(listOf(1, 2, 3))
        state.mergePersons(api, state.personCardList.single(), selection)
        testScheduler.runCurrent()
        assertEquals(selection, state.personMergeConfirmation?.selection)
        assertNull(state.lastUndo)
        state.closePersonMerge()
        assertNull(state.personMergeConfirmation)
        assertEquals(1, attempts)
        state.mergePersons(api, state.personCardList.single(), selection)
        testScheduler.runCurrent()
        state.confirmPersonMerge(api)
        testScheduler.runCurrent()
        val requests = core.calls.filter { it.first == "people.cluster_review_merge" }.map { it.second }
        assertNull(requests.first()["confirm_reviewed"])
        assertEquals(JsonPrimitive(true), requests.last()["confirm_reviewed"])
        assertEquals(requests.first()["expected_refs"], requests.last()["expected_refs"])
        assertEquals("""{"101":{"network":"gmail","native_id":"first@example.com"},"102":{"network":"gmail","native_id":"second@example.com"},"103":{"network":"telegram","native_id":"301"}}""", requests.last()["expected_refs"].toString())
        assertEquals(listOf("one-merge"), state.lastUndo?.ops)
        assertEquals(emptyList(), shownSuggestionKeys(state))
        state.undoLast(api)
        testScheduler.runCurrent()
        assertEquals(listOf("p:original"), shownSuggestionKeys(state))
    }

    @Test
    fun alreadyLinkedContactRechecksThroughReadOnlyRequestBeforeOpening() = runTest {
        var calls = 0
        val core = TestCore { method ->
            when (method) {
                "people.clusters" -> if (calls == 0) """[{"id":"original","persons":[{"id":1,"identities":[{"id":101}]},{"id":2,"identities":[{"id":102}]}]}]""" else "[]"
                "groups.suggestions" -> "[]"
                "people.cluster_review_merge" -> {
                    calls++
                    """{"person_id":9,"already_linked":true}"""
                }
                else -> error(method)
            }
        }
        val api = Api(core)
        val state = SuggestionsState(this, "fixture-profile")
        state.reload(api)
        state.mergePersons(api, state.personCardList.single(), CardSelection(listOf(1, 2)))
        testScheduler.runCurrent()
        assertTrue(state.alreadyLinkedPerson != null)
        assertNull(state.lastUndo)
        var opened: Long? = null
        state.openAlreadyLinkedPerson(api) { opened = it }
        testScheduler.runCurrent()
        assertEquals(9L, opened)
        assertEquals(JsonPrimitive(true), core.calls.last().second["check_linked_only"])
    }

    @Test
    fun settingsUseDeviceWideWireAndDecodeBothModes() = runTest {
        val core = TestCore { method ->
            when (method) {
                "people.suggestion_settings" -> """{"people_mode":"standard","include_possible_groups":true}"""
                "people.set_suggestion_settings" -> """{"people_mode":"strict","include_possible_groups":false}"""
                else -> error(method)
            }
        }
        val api = Api(core)
        val current = api.suggestionSettings()
        assertEquals(SuggestionSettings(PeopleSuggestionMode.Standard, true), current)
        val draft = current.copy(peopleMode = PeopleSuggestionMode.Strict, includePossibleGroups = false)
        assertEquals(draft, api.setSuggestionSettings(draft))
        assertEquals(emptyMap(), core.calls.first().second)
        assertEquals(buildJsonObject {
            put("people_mode", "strict")
            put("include_possible_groups", false)
        }, core.calls.last().second)
    }
}
