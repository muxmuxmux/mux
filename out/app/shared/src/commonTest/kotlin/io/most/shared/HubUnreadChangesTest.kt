package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class HubUnreadChangesTest {
    @Test
    fun openingUpdatesCachedRowsAndARefreshStartedBeforeTheReadCannotRestoreOldUnread() = runTest {
        val cached = Thread("combined", conversationId = 41, conversationIds = listOf(41, 42), unreadCount = 7,
            unreadMention = true, unreadConversations = mapOf(41L to ThreadUnread(4, true), 42L to ThreadUnread(3)))
        val initialPage = HubThreadPage(listOf(cached))
        val staleReply = CompletableDeferred<JsonElement>()
        val readReply = CompletableDeferred<Unit>()
        var nextPage: HubThreadPage? = null
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "hub.threads_page" -> nextPage?.let { MostJson.encodeToJsonElement(it) } ?: staleReply.await()
                "channel.mark_read" -> {
                    assertEquals(41L, params.long("conversation_id"))
                    assertEquals(JsonPrimitive(true), params["auto"])
                    readReply.await()
                    JsonNull
                }
                else -> error("Unexpected Core method $method")
            }
        })
        val scope = "fictional-scope"
        fun project(thread: Thread, profile: String = scope) = thread.withUnreadChanges(profile, api.hubUnreadChanges.changes.value)
        val stalePage = async(start = CoroutineStart.UNDISPATCHED) { api.hubThreadPage(HubFilter(profileId = scope), 40) }
        val openingRead = async(start = CoroutineStart.UNDISPATCHED) {
            ReadOpening(ReadOpenings(), 1, scope).read(api, 41) { true }
        }
        assertEquals(3, project(cached).unreadCount)
        assertFalse(project(cached).unreadMention)
        assertEquals(cached, project(cached, "other-profile"))

        readReply.complete(Unit)
        openingRead.await()
        staleReply.complete(MostJson.encodeToJsonElement(initialPage))
        assertEquals(3, project(stalePage.await().threads.single()).unreadCount)

        // After the mark operation completes, a fresh read sees an incoming item on that same chat.
        nextPage = HubThreadPage(listOf(cached.copy(unreadCount = 4, unreadConversations =
            mapOf(41L to ThreadUnread(1, true), 42L to ThreadUnread(3)))))
        val fresh = project(api.hubThreadPage(HubFilter(profileId = scope), 40).threads.single())
        assertEquals(4, fresh.unreadCount)
        assertTrue(fresh.unreadMention)
    }

    @Test
    fun newerToggleWinsImmediatelyAndAFailedToggleReturnsToTheLastAcceptedRead() = runTest {
        var refreshed = 0
        val changes = HubUnreadChanges { refreshed++ }
        val scope = "fictional-scope"
        val chat = Thread("one", conversationId = 41, unreadCount = 4, unreadMention = true)
        val allowRead = CompletableDeferred<Unit>()
        val allowUnread = CompletableDeferred<Unit>()
        val calls = mutableListOf<String>()
        val read = async(start = CoroutineStart.UNDISPATCHED) {
            changes.read(scope, 41) { calls += "read"; allowRead.await() }
        }
        fun project() = chat.withUnreadChanges(scope, changes.changes.value)
        assertEquals(0, project().unreadCount)
        val unread = async(start = CoroutineStart.UNDISPATCHED) {
            runCatching { changes.unread(scope, 41) { calls += "unread"; allowUnread.await(); error("Fixture transport failure") } }
        }
        assertTrue(project().unreadCount > 0)
        assertEquals(listOf("read"), calls)
        allowRead.complete(Unit)
        read.await()
        assertEquals(1, project().unreadCount)
        assertFalse(project().unreadMention)
        allowUnread.complete(Unit)
        assertTrue(unread.await().isFailure)
        assertEquals(listOf("read", "unread"), calls)
        assertEquals(0, project().unreadCount)

        changes.unread(scope, 41) { UnreadAction(itemId = 100, count = 2) }
        assertEquals(2, project().unreadCount)
        assertFalse(project().unreadMention)
        changes.read(scope, 41) { }
        assertEquals(0, project().unreadCount)
        assertEquals(4, refreshed)
    }

    @Test
    fun markingACombinedRowReadImmediatelyClearsBothAndRollsBackUnattemptedChildren() = runTest {
        val changes = HubUnreadChanges { }
        val profile = "fictional-scope"
        val chat = Thread("merged", conversationIds = listOf(41, 42), unreadCount = 4,
            unreadConversations = mapOf(41L to ThreadUnread(2), 42L to ThreadUnread(2)))
        val allow = CompletableDeferred<Unit>()
        val calls = mutableListOf<Long>()
        val read = async(start = CoroutineStart.UNDISPATCHED) {
            runCatching {
                changes.readRow(profile, chat.conversationIds) { chatId ->
                    calls += chatId
                    allow.await()
                    error("Fixture transport failure")
                }
            }
        }
        assertEquals(0, chat.withUnreadChanges(profile, changes.changes.value).unreadCount)
        allow.complete(Unit)
        assertTrue(read.await().isFailure)
        assertEquals(listOf(41L), calls)
        assertEquals(4, chat.withUnreadChanges(profile, changes.changes.value).unreadCount)
    }
}
