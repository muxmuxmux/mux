package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class EmailHeaderTest {
    @Test
    fun fieldsShowSenderAndSubjectWithOnlyThePresentRecipients() {
        val email = EmailPayload(
            subject = "Picnic",
            from = EmailAddress("Alice", "alice@example.com"),
            cc = listOf(EmailAddress(addr = "bob@example.com")),
        )
        val item = Item(1)
        val bcc = listOf(EmailAddress("Carol", "carol@example.com"))
        assertEquals(
            listOf("From" to "Alice <alice@example.com>", "Subject" to "Picnic", "CC" to "bob@example.com"),
            emailHeaderFields(item, email, bcc),
        )
        assertEquals(
            "BCC" to "Carol <carol@example.com>",
            emailHeaderFields(item.copy(fromMe = true), email, bcc).last(),
        )
        assertEquals(
            listOf("From" to "Alice", "Subject" to "No subject"),
            emailHeaderFields(item.copy(senderName = "Alice"), EmailPayload(), emptyList()),
        )
    }
}
