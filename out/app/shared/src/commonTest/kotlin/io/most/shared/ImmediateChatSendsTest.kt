package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ImmediateChatSendsTest {
    private val chat = ImmediateChatRoute(7, "signal:fixture", "personal")

    @Test
    fun photoPreviewIsImmediateAndExactDurableEchoReplacesItEvenBeforeRpcReturns() {
        val sends = ImmediateChatSends()
        val file = PickedFile("/fixture/photo.png", "image/png", "photo.png")
        val photo = sends.add(chat, "A caption", file, "Earlier message")
        assertEquals(listOf(photo), sends.visible(listOf(chat), emptyList()))
        assertEquals("pending", photo.status)
        assertEquals(file, photo.file)
        assertTrue(sends.visible(listOf(chat.copy(profileId = "work")), emptyList()).isEmpty())
        val different = Item(10, accountId = chat.accountId, conversationId = 9, fromMe = true, nativeId = photo.nativeId)
        assertEquals(listOf(photo), sends.visible(listOf(chat), listOf(different)))
        val queued = different.copy(conversationId = chat.conversationId, sendStatus = "pending")
        assertTrue(sends.visible(listOf(chat), listOf(queued)).isEmpty())
        sends.reconcile(listOf(chat), listOf(queued))
        sends.acknowledged(photo, queued) // timeline event already won the race
        assertTrue(sends.visible(listOf(chat), emptyList()).isEmpty())
    }

    @OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
    @Test
    fun reentrantTextHasAPreviewWhileEarlierMediaIsStillPreparing() = runTest {
        val sends = ImmediateChatSends()
        val fit = CompletableDeferred<Unit>()
        val dispatched = mutableListOf<String>()
        val photo = sends.add(chat, "Photo", PickedFile("/fixture/a.png", "image/png", "a.png"))
        launch { sends.submitInOrder(chat) { fit.await(); dispatched += photo.id } }
        runCurrent()
        val text = sends.add(chat, "Second draft")
        launch { sends.submitInOrder(chat) { dispatched += text.id } }
        runCurrent()
        assertEquals(listOf(text, photo), sends.visible(listOf(chat), emptyList()))
        assertTrue(dispatched.isEmpty())
        fit.complete(Unit)
        runCurrent()
        assertEquals(listOf(photo.id, text.id), dispatched)
    }

    @Test
    fun unconfirmedPreviewPersistsUntilExactReceiptAndNeverLooksDelivered() {
        val sends = ImmediateChatSends()
        val text = sends.add(chat, "Test")
        sends.unconfirmed(text)
        val visible = sends.visible(listOf(chat), emptyList()).single()
        assertEquals("uncertain", visible.status)
        assertTrue(visible.detail.contains("before sending it again"))
        val echo = Item(21, accountId = chat.accountId, conversationId = chat.conversationId, fromMe = true, nativeId = text.nativeId)
        sends.reconcile(listOf(chat), listOf(echo))
        assertTrue(sends.visible(listOf(chat), emptyList()).isEmpty())
    }
}
