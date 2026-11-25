package io.most.shared

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Android notification content: the avatar badge's look (apps.md) and the email layout (email.md "Notifications"). */
class NotificationContentTest {
    @Test
    fun badgeModeFollowsTheNetworkIconSetting() {
        assertEquals("mono", notificationBadgeMode(colourIcons = false, darkTheme = false))
        assertEquals("mono", notificationBadgeMode(colourIcons = false, darkTheme = true))
        assertEquals("colour", notificationBadgeMode(colourIcons = true, darkTheme = false))
        assertEquals("colour-dark", notificationBadgeMode(colourIcons = true, darkTheme = true))
    }

    @Test
    fun badgeKeyChangesWithTheMode() {
        val colour = notificationBadgeKey("whatsapp", "mxc://example.com/a", "", "colour")
        val mono = notificationBadgeKey("whatsapp", "mxc://example.com/a", "", "mono")
        assertNotEquals(colour, mono)
        assertNotEquals(notificationBadgeKey("whatsapp", "", "Alice", "colour"), notificationBadgeKey("whatsapp", "", "Bob", "colour"))
        assertNotEquals(colour, notificationBadgeKey("telegram", "mxc://example.com/a", "", "colour"))
        assertEquals(colour, notificationBadgeKey("whatsapp", "mxc://example.com/a", "", "colour"))
    }

    @Test
    fun badgeColoursComeFromTheSharedTable() {
        assertNull(notificationBadgeColours("whatsapp", "mono"))
        assertEquals(networkColours("whatsapp"), notificationBadgeColours("whatsapp", "colour"))
        assertEquals(networkColours("telegram"), notificationBadgeColours("telegram", "colour-dark"))
        // The generic glyph keeps the neutral chip in either look.
        assertNull(notificationBadgeColours("somethingelse", "colour"))
    }

    private fun email(name: String, addr: String, subject: String, text: String, summary: String = "") = Item(
        id = 1, kind = "email", senderName = "fallback", summary = summary,
        payload = buildJsonObject {
            put("subject", subject)
            putJsonObject("from") { put("name", name); put("addr", addr) }
            put("text", text)
        },
    )

    @Test
    fun emailLinePicksSenderSubjectAndBody() {
        val l = emailNotificationLine(email("Alice", "alice@example.com", " Lunch ", "Hi Bob,\n\n\n\nSee you   at noon."))!!
        assertEquals("Alice", l.sender)
        assertEquals("Lunch", l.subject)
        assertEquals("Hi Bob,\n\nSee you at noon.", l.body)
        assertEquals("bob@example.com", emailNotificationLine(email("", "bob@example.com", "", ""))!!.sender)
        assertEquals("(no subject)", emailNotificationLine(email("", "bob@example.com", "", ""))!!.subject)
        assertEquals("Lunch — see you", emailNotificationLine(email("", "bob@example.com", "", "", summary = "Lunch — see you"))!!.body)
        assertNull(emailNotificationLine(Item(id = 2, kind = "message", summary = "hi")))
    }

    @Test
    fun emailBodyIsCutAtAWord() {
        val body = emailNotificationBody("word ".repeat(300), max = 50)
        assertTrue(body.length <= 51, body)
        assertTrue(body.endsWith("word…"), body)
        assertEquals("short", emailNotificationBody("short"))
    }

    @Test
    fun oneEmailShowsSenderSubjectAndBody() {
        val t = emailNotificationText(listOf(EmailNotificationLine("Alice", "Lunch", "See you at noon.")))!!
        assertEquals("Alice", t.title)
        assertEquals("Lunch", t.text)
        assertEquals("Lunch", t.subject)
        assertEquals("See you at noon.", t.body)
        assertTrue(t.lines.isEmpty())
        val replied = emailNotificationText(listOf(EmailNotificationLine("Alice", "Lunch", "See you.")), status = "You: Great")!!
        assertEquals("You: Great", replied.text)
        assertEquals("See you.\n\nYou: Great", replied.body)
        assertNull(emailNotificationText(emptyList()))
    }

    @Test
    fun severalEmailsShowALineEach() {
        val t = emailNotificationText(listOf(
            EmailNotificationLine("Alice", "Plans", "a"),
            EmailNotificationLine("Bob", "Re: Plans", "b"),
            EmailNotificationLine("Alice", "Re: Plans", "c"),
        ))
        assertNotNull(t)
        assertEquals("Alice, Bob", t.title)
        assertEquals("Re: Plans", t.text)
        assertEquals(listOf("Alice — Plans", "Bob — Re: Plans", "Alice — Re: Plans"), t.lines)
    }
}
