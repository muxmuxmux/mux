package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class HubThreadPagingTest {
    @Test
    fun anotherPageExtendsRowsWithoutDuplicatingAThreadThatMoved() {
        val first = HubThreadPage(listOf(Thread("a"), Thread("b")), "first")
        val second = first.appendPage(HubThreadPage(listOf(Thread("b"), Thread("c")), "second"))
        assertEquals(listOf("a", "b", "c"), second.threads.map { it.id })
        assertEquals("second", second.nextCursor)
        assertNull(second.appendPage(HubThreadPage(emptyList(), "second")).nextCursor)
    }

    @Test
    fun theSeparateStripStaysWithTheHeadThroughPagingAndARefresh() = runTest {
        val quietPin = Thread("quiet", pinned = true, pinPosition = 1)
        val otherPin = Thread("other", pinned = true, pinPosition = 2)
        val head = HubThreadPage(listOf(Thread("new")), "older", pins = listOf(quietPin, otherPin))
        val paging = HubThreadPaging()
        paging.page = head.appendPage(HubThreadPage(listOf(quietPin), "tail"))
        assertEquals(listOf("new", "quiet"), paging.visibleRows?.map { it.id })
        assertEquals(listOf(quietPin, otherPin), paging.visiblePins)

        val tail = CompletableDeferred<HubThreadPage>()
        val refresh = async {
            paging.refresh { cursor ->
                if (cursor == null) HubThreadPage(listOf(quietPin), "refreshed", pins = listOf(quietPin))
                else tail.await()
            }
        }
        testScheduler.runCurrent()
        assertEquals(listOf("quiet", "new"), paging.visibleRows?.map { it.id })
        assertEquals(listOf(quietPin), paging.visiblePins)
        tail.complete(HubThreadPage(listOf(Thread("new"))))
        assertEquals(listOf(quietPin), refresh.await().pins)
        assertEquals(listOf("quiet", "new"), paging.page?.threads?.map { it.id })
    }

    @Test
    fun pinnedChatsInTheInboxDefaultsOffAndRestoresTheSavedChoice() = runTest {
        val api = Api(FakeCore())
        val chrome = HubChrome(api, this)
        chrome.load(restoreSelection = false)
        assertFalse(chrome.pinnedChatsInInbox)
        chrome.showPinnedChatsInInbox(true)
        testScheduler.runCurrent()
        assertTrue(chrome.pinnedChatsInInbox)
        val reopened = HubChrome(api, this)
        reopened.load(restoreSelection = false)
        assertTrue(reopened.pinnedChatsInInbox)
        reopened.showPinnedChatsInInbox(false)
        testScheduler.runCurrent()
        assertFalse(reopened.pinnedChatsInInbox)
        assertTrue(api.prefs()[HubChrome.PINNED_CHATS_IN_INBOX].isNullOrEmpty())
    }

    @Test
    fun newestRowsAppearBeforeTheTailFinishesAndRemovedRowsDisappear() = runTest {
        val paging = HubThreadPaging()
        val previous = HubThreadPage(listOf(Thread("pinned"), Thread("old"), Thread("removed"), Thread("tail")), "old-cursor")
        paging.page = previous
        val older = CompletableDeferred<HubThreadPage>()
        val refresh = async {
            paging.refresh { cursor ->
                when (cursor) {
                    null -> HubThreadPage(listOf(Thread("pinned"), Thread("new")), "fresh-cursor")
                    "fresh-cursor" -> older.await()
                    else -> error("Unexpected cursor $cursor")
                }
            }
        }
        testScheduler.runCurrent()
        assertSame(previous, paging.page)
        assertEquals(listOf("pinned", "new", "old", "removed", "tail"), paging.visibleRows?.map { it.id })

        older.complete(HubThreadPage(listOf(Thread("new"), Thread("tail"), Thread("old"))))
        assertSame(refresh.await(), paging.page)
        assertEquals(listOf("pinned", "new", "tail", "old"), paging.visibleRows?.map { it.id })
        assertNull(paging.page?.nextCursor)
    }

    @Test
    fun anInterruptedRefreshKeepsThePreviouslyVerifiedRowsAndCursor() = runTest {
        val paging = HubThreadPaging()
        val previous = HubThreadPage(listOf(Thread("old"), Thread("tail")), "old-cursor")
        paging.page = previous
        val older = CompletableDeferred<HubThreadPage>()
        val refresh = launch {
            paging.refresh { cursor ->
                if (cursor == null) HubThreadPage(listOf(Thread("new")), "fresh-cursor") else older.await()
            }
        }
        testScheduler.runCurrent()
        assertEquals(listOf("new", "old", "tail"), paging.visibleRows?.map { it.id })

        refresh.cancelAndJoin()
        assertSame(previous, paging.page)
        assertEquals(previous.threads, paging.visibleRows)
    }

    @Test
    fun aPageLoadsBeforeItsLastRowBecomesVisible() {
        assertFalse(nearHubListEnd(null, 40))
        assertFalse(nearHubListEnd(31, 40))
        assertTrue(nearHubListEnd(32, 40))
        assertTrue(nearHubListEnd(1, 2))
    }

    @Test
    fun returningToAnUnchangedHomeKeepsLoadedPagesAndCursor() {
        val paging = HubThreadPaging()
        val page = HubThreadPage(List(200) { Thread(it.toString()) }, "older")
        assertTrue(paging.needsRefresh(4))
        paging.page = page
        paging.refreshedAt = 4

        repeat(3) { assertFalse(paging.needsRefresh(4)) }
        assertSame(page, paging.page)
        assertEquals("older", paging.page?.nextCursor)
        assertTrue(paging.needsRefresh(5))

        paging.failed = true
        assertTrue(paging.needsRefresh(4))
    }

    @Test
    fun eventsAndForegroundResumeInvalidateRowsWhileHomeIsAway() = runTest {
        val events = MutableSharedFlow<JsonObject>()
        val foreground = MutableStateFlow(true)
        val updates = HubThreadUpdates()
        backgroundScope.launch { updates.observe(events, foreground) }
        testScheduler.runCurrent()

        val paging = HubThreadPaging()
        val readingRevision = updates.revisions.value
        paging.page = HubThreadPage(listOf(Thread("inbox")), "older")
        paging.refreshedAt = readingRevision
        events.emit(JsonObject(mapOf("type" to JsonPrimitive("typing.changed"))))
        testScheduler.runCurrent()
        assertFalse(paging.needsRefresh(updates.revisions.value))

        events.emit(JsonObject(mapOf("type" to JsonPrimitive("item.changed"))))
        testScheduler.runCurrent()
        assertTrue(paging.needsRefresh(updates.revisions.value))
        paging.refreshedAt = updates.revisions.value
        assertFalse(paging.needsRefresh(updates.revisions.value))

        foreground.value = false
        testScheduler.runCurrent()
        assertFalse(paging.needsRefresh(updates.revisions.value))
        foreground.value = true
        testScheduler.runCurrent()
        assertTrue(paging.needsRefresh(updates.revisions.value))
    }
}
