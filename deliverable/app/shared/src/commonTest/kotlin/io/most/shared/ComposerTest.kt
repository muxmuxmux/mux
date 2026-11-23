package io.most.shared

import androidx.compose.runtime.mutableStateOf
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The composer's channel choice and subject draft (views.md "Reply channel", "Composer"). */
class ComposerTest {
    private val wa = PersonChannel(id = 1, network = "whatsapp", kind = "dm")
    private val fb = PersonChannel(id = 2, network = "messenger", kind = "dm")
    private val mail = EmailAddressOption(address = "nadja@example.com", defaultAccountId = "gmail:me")

    @Test
    fun filterThenDefaultThenLastUsed() {
        val p = PersonDetail(id = 42, channels = listOf(wa, fb), replyConversationId = 2,
            defaultChannel = DefaultChannel(conversationId = 1))
        // No filter: the default wins over the last used.
        assertEquals(ReplyTarget.Existing(wa), resolveReply(p, null, listOf(mail)))
        // A network filter wins over the default; Email means the email address.
        assertEquals(ReplyTarget.Existing(fb), filterTarget(p, listOf(mail), "messenger"))
        assertEquals(ReplyTarget.Email(mail), filterTarget(p, listOf(mail), "gmail"))
        // A default that vanished falls back silently to the last used.
        val gone = p.copy(defaultChannel = DefaultChannel(conversationId = 99))
        assertEquals(ReplyTarget.Existing(fb), resolveReply(gone, null, listOf(mail)))
        // An email default.
        val byMail = p.copy(defaultChannel = DefaultChannel(address = "Nadja@example.com"))
        assertEquals(ReplyTarget.Email(mail), resolveReply(byMail, null, listOf(mail)))
        assertTrue(isDefault(byMail.defaultChannel, ReplyTarget.Email(mail)))
    }

    @Test
    fun subjectIsKeptInTheDraft() {
        val stored = mutableStateOf("")
        val d = SubjectDraft(stored)
        d.body = "hello"
        assertEquals("hello", stored.value)
        d.subject = "Dinner"
        d.body = "hello there"
        assertEquals("Dinner", d.subject)
        assertEquals("hello there", d.body)
        d.subject = ""
        assertEquals("hello there", stored.value)
    }
}
