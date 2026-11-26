package io.most.shared

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ChatPhotoBubbleTest {
    private fun photo(id: Long, body: String = "photo.jpg") = Item(
        id = id, conversationId = 1, ts = id * 1_000, blobRef = "fixture-$id",
        payload = buildJsonObject {
            put("msgtype", "m.image")
            put("body", body)
            put("filename", "photo.jpg")
        },
    )

    @Test
    fun bareIncomingPhotoNeedsNoFooter() {
        val incoming = photo(1)
        assertFalse(photoBubbleHasFooter(incoming, incoming.caption()))
        val whitespace = photo(2, "   ")
        assertFalse(photoBubbleHasFooter(whitespace, whitespace.caption()))
    }

    @Test
    fun photoKeepsCaptionsEditsAndDeliveryInformation() {
        val captioned = photo(1, "Saturday walk")
        assertTrue(photoBubbleHasFooter(captioned, captioned.caption()))
        val edited = photo(2).copy(edited = true)
        assertTrue(photoBubbleHasFooter(edited, edited.caption()))
        for (status in listOf("pending", "sent", "delivered", "read", "failed")) {
            val outgoing = photo(3).copy(fromMe = true, sendStatus = status)
            assertTrue(photoBubbleHasFooter(outgoing, outgoing.caption()), status)
        }
    }

    @Test
    fun albumFooterUsesTheSourceOfItsCaption() {
        val first = photo(1)
        val last = photo(2, "Saturday walk")
        val album = Album(listOf(first, last))
        assertEquals(last.id, album.captionItem.id)
        assertTrue(photoBubbleHasFooter(first, album.caption))
        assertFalse(photoBubbleHasFooter(first, Album(listOf(first, photo(3))).caption))
    }
}
