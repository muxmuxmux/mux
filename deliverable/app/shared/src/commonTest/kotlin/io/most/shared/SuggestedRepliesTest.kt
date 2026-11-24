package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SuggestedRepliesTest {
    private val on = ReplySettings(learned = true)
    private val dm = Conversation(id = 1, network = "whatsapp", kind = "dm", title = "Alice")
    private val theirs = listOf(Item(id = 1, summary = "Hi"), Item(id = 2, summary = "Are you free tonight?"))
    private val mine = theirs + Item(id = 3, summary = "Yes", fromMe = true)

    @Test
    fun chipRowShowsOnlyWhenTheLastMessageIsTheirs() {
        assertTrue(replyChipsShown(on, dm, theirs, draft = "", replying = false, editing = false))
        assertFalse(replyChipsShown(on, dm, mine, "", false, false), "after the user's own message")
        assertFalse(replyChipsShown(on, dm, emptyList(), "", false, false), "an empty chat")
        // A call or event after their message does not count as a message.
        assertTrue(replyChipsShown(on, dm, theirs + Item(id = 4, kind = "call"), "", false, false))
    }

    @Test
    fun chipRowHidesWhileComposingOrOff() {
        assertFalse(replyChipsShown(on, dm, theirs, draft = "Sure", replying = false, editing = false), "typing")
        assertFalse(replyChipsShown(on, dm, theirs, "", replying = true, editing = false), "replying to a message")
        assertFalse(replyChipsShown(on, dm, theirs, "", replying = false, editing = true), "editing")
        assertFalse(replyChipsShown(ReplySettings(), dm, theirs, "", false, false), "learned suggestions off by default")
        assertFalse(replyChipsShown(on.copy(chats = false), dm, theirs, "", false, false), "Show in chats off")
        assertFalse(replyChipsShown(null, dm, theirs, "", false, false), "settings not read yet")
        assertFalse(replyChipsShown(on, dm.copy(kind = "email_thread", network = "gmail"), theirs, "", false, false), "email")
        assertFalse(replyChipsShown(on, dm.copy(network = "github"), theirs, "", false, false), "GitHub")
    }

    /** The person view: the chips follow the chat the Send dropdown targets, and only its messages. */
    @Test
    fun personViewChipsFollowTheTargetChat() {
        val wa = PersonChannel(id = 10, network = "whatsapp", kind = "dm", title = "Alice")
        val tg = PersonChannel(id = 20, network = "telegram", kind = "dm", title = "Alice")
        // Alice asked on WhatsApp; the user's latest message is on Telegram, after it.
        val timeline = listOf(
            Item(id = 1, conversationId = 10, summary = "Are you free tonight?"),
            Item(id = 2, conversationId = 20, summary = "Sent the file", fromMe = true),
        )
        assertEquals(10L, replyChipsTarget(on, ReplyTarget.Existing(wa), timeline, "", false, false))
        assertEquals(null, replyChipsTarget(on, ReplyTarget.Existing(tg), timeline, "", false, false), "Telegram's last message is the user's")
        // Typing, a reply in progress, or learned suggestions off hide them.
        assertEquals(null, replyChipsTarget(on, ReplyTarget.Existing(wa), timeline, "Sure", false, false))
        assertEquals(null, replyChipsTarget(on, ReplyTarget.Existing(wa), timeline, "", replying = true, editing = false))
        assertEquals(null, replyChipsTarget(ReplySettings(), ReplyTarget.Existing(wa), timeline, "", false, false))
        // No chips for a target that is not an existing chat, or an email thread.
        assertEquals(null, replyChipsTarget(on, null, timeline, "", false, false))
        val mail = PersonChannel(id = 30, network = "gmail", kind = "email_thread")
        assertEquals(null, replyChipsTarget(on, ReplyTarget.Existing(mail), timeline + Item(id = 3, conversationId = 30, summary = "Hi"), "", false, false))
    }

    @Test
    fun settingsDecodeWithTheDocumentedDefaults() {
        val defaults = MostJson.decodeFromString(ReplySettings.serializer(), "{}")
        assertTrue(defaults.system, "system suggestions on by default")
        assertFalse(defaults.learned, "learned suggestions off by default")
        assertEquals(listOf(true, true, 20, 3, 60), listOf(defaults.chats, defaults.notifications, defaults.candidates, defaults.show, defaults.halfLifeDays))
        val s = MostJson.decodeFromString(ReplySettings.serializer(),
            """{"system":false,"learned":true,"chats":true,"notifications":false,"candidates":30,"show":2,"half_life_days":90,"built_ts":5}""")
        assertEquals(ReplySettings(false, true, true, false, 30, 2, 90, 5), s)
    }

    private class Recorder : CoreClient {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        override val events: SharedFlow<JsonObject> = MutableSharedFlow()
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method to params
            return if (method == "replies.set") buildJsonObject { put("learned", true); put("candidates", 10) } else JsonNull
        }
    }

    @Test
    fun settingsChangesSendOnlyWhatChanged() = runTest {
        val core = Recorder()
        val s = Api(core).setReplySettings(learned = true, candidates = 10)
        assertEquals("replies.set", core.calls.single().first)
        assertEquals(buildJsonObject { put("learned", true); put("candidates", 10) }, core.calls.single().second)
        assertTrue(s.learned)
        assertEquals(10, s.candidates)
        Api(core).deleteReply(7)
        assertEquals("replies.delete" to buildJsonObject { put("group_id", 7) }, core.calls.last())
        Api(core).pinReply("Talk soon")
        assertEquals("replies.pin" to buildJsonObject { put("text", "Talk soon") }, core.calls.last())
    }

    @Test
    fun groupDetailsAndStates() {
        val g = ReplyGroup(id = 1, text = "Okay!", lang = "en", uses = 12, score = 4.24, state = "candidate",
            variants = listOf(ReplyVariant("Okay!", 6), ReplyVariant("ok", 4), ReplyVariant("k", 2)))
        assertEquals("12 uses · score 4.2 · English · also: ok, k", replyGroupDetail(g))
        assertEquals("1 use · score 1.0 · any language", replyGroupDetail(ReplyGroup(text = "👍", uses = 1, score = 1.0)))
        assertEquals("Suggested", replyStateLabel("candidate"))
        assertEquals("Faded", replyStateLabel("faded"))
        assertEquals("1 use", replyStateLabel("single"))
        assertEquals("Deleted", replyStateLabel("deleted"))
        assertEquals("Reading your messages… 2000 of 8000", replyProgressLabel(ReplyStatus(running = true, scanned = 2000, total = 8000)))
        assertEquals("Reads your short sent messages of the last 2 years", replyProgressLabel(ReplyStatus()))
    }

    @Test
    fun notificationChoices() {
        val evt = buildJsonObject {
            put("system_replies", true)
            put("replies", buildJsonArray { add(kotlinx.serialization.json.JsonPrimitive("Yes!")); add(kotlinx.serialization.json.JsonPrimitive("No")); add(kotlinx.serialization.json.JsonPrimitive(" ")) })
            put("reply_note", "")
        }
        assertEquals(NotificationReplySpec(listOf("Yes!", "No"), allowGenerated = true, label = "Reply"), notificationReplySpec(evt))
        // System suggestions off, no learned ones: no choices and no generated replies.
        assertEquals(NotificationReplySpec(emptyList(), false, "Reply"),
            notificationReplySpec(buildJsonObject { put("system_replies", false) }))
        // An older core without the fields keeps the system's suggestions on.
        assertTrue(notificationReplySpec(buildJsonObject { }).allowGenerated)
        // Incognito: the label says what replying reveals.
        assertEquals("Reply · marks read on WhatsApp", notificationReplySpec(buildJsonObject { put("reply_note", "marks read on WhatsApp") }).label)
    }
}
