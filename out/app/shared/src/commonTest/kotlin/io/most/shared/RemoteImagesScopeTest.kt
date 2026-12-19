package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RemoteImagesScopeTest {
    @Test
    fun loadOnceCoversOnlyTheEmailsShownAtTheTapEvenWithoutASender() {
        val scope = RemoteImagesScope("conv:test-load-once")
        scope.setBlocked(1, true)
        scope.setBlocked(2, true, senderId = 7)
        assertEquals(setOf(1L, 2L), scope.blockedItems)
        assertEquals(null, scope.permanentSenderId)
        assertFalse(scope.loadsOnce(1))

        scope.loadOnceHere(scope.blockedItems.toList())
        scope.setBlocked(3, true)
        assertTrue(scope.loadsOnce(1))
        assertTrue(scope.loadsOnce(2))
        assertFalse(scope.loadsOnce(3))
        assertTrue(RemoteImagesScope("conv:test-load-once").loadsOnce(1))
        assertFalse(RemoteImagesScope("conv:other").loadsOnce(1))
    }

    @Test
    fun permanentApprovalRequiresOneVerifiedSenderForEveryBlockedEmail() {
        val scope = RemoteImagesScope("conv:test-senders")
        scope.setBlocked(1, true, senderId = 7)
        scope.setBlocked(2, true, senderId = 7)
        assertEquals(7L, scope.permanentSenderId)

        scope.setBlocked(3, true, senderId = 8)
        assertEquals(null, scope.permanentSenderId)
        scope.setBlocked(3, true)
        assertEquals(null, scope.permanentSenderId)
        scope.setBlocked(3, false)
        assertEquals(7L, scope.permanentSenderId)
    }

    @Test
    fun approvingClearsTheBlockedSetAndRefetches() {
        val s = RemoteImagesScope("person:test-2")
        s.setBlocked(5, true)
        s.setBlocked(6, false)
        assertEquals(setOf(5L), s.blockedItems)
        val before = s.version
        s.approved()
        assertTrue(s.blockedItems.isEmpty())
        assertEquals(before + 1, s.version)
    }

    @Test
    fun threadChoiceStartsBlockedAndCoversOnlyMatchingCurrentAndFutureEmails() {
        val thread = RemoteImagesThread(15, "mail:fixture", "profile:fixture")
        val scope = RemoteImagesScope("conv:15", thread)
        val current = Item(1, accountId = thread.accountId, conversationId = thread.conversationId, kind = "email")
        assertFalse(scope.loadsInThread(current))
        assertFalse(scope.canChangeThreadChoice)

        scope.applyThreadChoice(false)
        assertFalse(scope.loadsInThread(current))
        assertTrue(scope.canChangeThreadChoice)

        scope.applyThreadChoice(true)
        assertTrue(scope.loadsInThread(current))
        assertTrue(scope.loadsInThread(current.copy(id = 2)))
        assertFalse(scope.loadsInThread(current.copy(conversationId = 16)))
        assertFalse(scope.loadsInThread(current.copy(accountId = "mail:other")))
        assertFalse(scope.loadsInThread(current.copy(archiveReadOnly = true)))
        assertFalse(RemoteImagesScope("conv:15", thread.copy(profileId = "profile:other")).loadsInThread(current))
        assertFalse(RemoteImagesScope("person:15").loadsInThread(current))

        scope.applyThreadChoice(false)
        assertFalse(scope.loadsInThread(current))
        assertTrue(scope.canChangeThreadChoice)

        scope.applyThreadChoice(true)
        scope.applyThreadChoice(null)
        assertFalse(scope.canChangeThreadChoice)
        assertFalse(scope.loadsInThread(current))
    }
}
