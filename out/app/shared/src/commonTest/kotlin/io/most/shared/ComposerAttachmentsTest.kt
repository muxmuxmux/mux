package io.most.shared

import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class ComposerAttachmentsTest {
    private val route = ComposerAttachmentRoute(17, "fixture:one", "fixture")
    private val first = PickedFile("/fixture/first.jpg", "image/jpeg", "first.jpg", 18, 24)
    private val second = PickedFile("/fixture/second.pdf", "application/pdf", "second.pdf")

    @Test
    fun acceptedCameraPhotoCanReturnToTheRecreatedExactDraft() {
        val capture = ComposerCameraCapture(route, "fixture-profile", "fixture-scope", first)
        val serializer = ComposerCameraCapture.serializer()
        val restored = Json.decodeFromString(serializer, Json.encodeToString(serializer, capture))
        val liveDraft = ComposerAttachments(route)
        val recreated = ComposerAttachments(route)
        assertEquals(first, restored.photo)
        assertSame(recreated, restored.draftFor(recreated, null, "fixture-profile", "fixture-scope"))
        assertSame(liveDraft, restored.draftFor(liveDraft, liveDraft, "fixture-profile", "fixture-scope"))
        assertNull(restored.draftFor(recreated, liveDraft, "fixture-profile", "fixture-scope"))
    }

    @Test
    fun restoredCameraPhotoCannotMoveToAnotherRouteOrProfile() {
        val capture = ComposerCameraCapture(route, "fixture-profile", "fixture-scope", first)
        for (changed in listOf(route.copy(chat = 55), route.copy(account = "fixture:two"), route.copy(network = "other"))) {
            assertNull(capture.draftFor(ComposerAttachments(changed), null, "fixture-profile", "fixture-scope"))
        }
        val draft = ComposerAttachments(route)
        assertNull(capture.draftFor(draft, null, "other-profile", "fixture-scope"))
        assertNull(capture.draftFor(draft, null, "fixture-profile", "other-scope"))
        assertNull(capture.draftFor(null, null, "fixture-profile", "fixture-scope"))
    }

    @Test
    fun pickingAndRemovingNeverSubmitsAndOneSendUsesTheExistingTextAndReply() = runTest {
        val draft = ComposerAttachments(route)
        val calls = mutableListOf<Triple<PickedFile, String, String?>>()
        draft.add(PickSource.Gallery, second, "file")
        draft.add(PickSource.Gallery, first, "image")
        draft.add(PickSource.File, second, "file")
        draft.remove(draft.files.first().id)
        assertTrue(calls.isEmpty())
        val result = submitComposerAttachments(17, draft.files.map { it to MediaKind(caption = it.kind == "image") },
            "Existing composer text", "fixture-reply", false, { true },
            sendFile = { entry, caption, reply ->
                calls += Triple(entry.file, caption, reply)
                Item(calls.size.toLong(), conversationId = 17)
            }, sendText = { error("The photo takes the text") },
            onAccepted = { draft.remove(it.id) }, onUnconfirmed = { error("Expected an accepted item") })
        assertEquals(listOf(Triple(first, "Existing composer text", "fixture-reply"), Triple(second, "", null)), calls)
        assertEquals(2, result.accepted)
        assertEquals(1L, result.textItem?.id)
        assertTrue(draft.files.isEmpty())
    }

    @Test
    fun acceptedFilesLeaveTheDraftAndTheFirstRejectedFileStaysWithLaterFiles() = runTest {
        val draft = ComposerAttachments(route)
        draft.add(PickSource.Gallery, first, "image")
        draft.add(PickSource.File, second, "file")
        draft.add(PickSource.Gallery, first.copy(name = "later.jpg"), "image")
        val sent = mutableListOf<String>()
        val result = submitComposerAttachments(17, draft.files.map { it to MediaKind() },
            "Keep this text", null, false, { true },
            sendFile = { file, _, _ ->
                sent += file.file.name
                if (file.kind == "file") throw CoreError("the file is empty")
                Item(1, conversationId = 17, sendStatus = "pending")
            }, sendText = { error("Keep accompanying text until the files are accepted") },
            onAccepted = { draft.remove(it.id) }, onUnconfirmed = { error("A known rejection is recoverable") })
        assertEquals(listOf("first.jpg", "second.pdf"), sent)
        assertEquals(listOf("second.pdf", "later.jpg"), draft.files.map { it.file.name })
        assertEquals(1, result.accepted)
        assertEquals(null, result.textItem)
        assertTrue(result.error.orEmpty().contains("the file is empty"))
    }

    @Test
    fun assistantGetsTheTextAfterAllFilesAndAnUnconfirmedFileIsHeld() = runTest {
        val draft = ComposerAttachments(route)
        draft.add(PickSource.Gallery, first, "image")
        draft.add(PickSource.File, second, "file")
        val sent = mutableListOf<String>()
        val result = submitComposerAttachments(17, draft.files.map { it to MediaKind(caption = true) },
            "Compare the files", null, true, { true },
            sendFile = { file, caption, _ ->
                assertEquals("", caption)
                sent += file.file.name
                Item(1, conversationId = 17)
            }, sendText = { text -> sent += text; Item(2, conversationId = 17) },
            onAccepted = { draft.remove(it.id) }, onUnconfirmed = { error("Expected an accepted item") })
        assertEquals(listOf("first.jpg", "second.pdf", "Compare the files"), sent)
        assertEquals(2L, result.textItem?.id)

        draft.add(PickSource.Gallery, first, "image")
        val blocked = submitComposerAttachments(17, draft.files.map { it to MediaKind(caption = true) },
            "Maybe accepted", null, false, { true },
            sendFile = { _, _, _ -> throw IllegalStateException("The response ended") },
            sendText = { error("No retry") }, onAccepted = { error("No confirmed enqueue") },
            onUnconfirmed = { draft.markUnconfirmed(it.id) })
        assertTrue(draft.files.single().unconfirmed)
        assertTrue(blocked.textUnconfirmed)
        assertEquals(0, blocked.accepted)
    }

    @Test
    fun aNewChatDraftRebindsOnlyToItsVerifiedConversation() {
        val owner = ComposerAttachmentOwner()
        val draft = owner.select(ComposerAttachmentRoute(null, route.account, route.network, identity = 7))
        draft.add(PickSource.Gallery, first, "image")
        draft.bindStartedConversation(17)
        assertTrue(draft === owner.select(route))
        assertFalse(draft === owner.select(route.copy(chat = 18)))
        assertTrue(owner.select(route.copy(chat = 18)).files.isEmpty())
    }
}
