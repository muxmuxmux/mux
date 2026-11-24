package io.most.shared

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// views.md "One-time codes": Why?, Not a code and Settings → One-time codes.
class OneTimeCodeSourceTest {
    @Test
    fun parsesWhyAndChoices() {
        val evt = Json.parseToJsonElement("""
            {"type":"item.added","conversation_id":7,"item":{"id":42},"conversation":{"id":7,"title":"Example"},
             "otp":{"code":"120934","display":"120 934","network":"gmail","expires_at":9,"confidence":"high","score":8,
              "why":"“verification code” right next to it · from no-reply@example.com · score 8",
              "choices":[{"kind":"sender","value":"no-reply@example.com","label":"This sender (no-reply@example.com)"},
                         {"kind":"subject","value":"updated invitation","label":"Emails starting “updated invitation”"}]}}
        """).jsonObject
        val c = oneTimeCodeOf(evt)!!
        assertEquals(8, c.score)
        assertTrue(c.why.startsWith("“verification code”"))
        assertEquals(listOf("sender", "subject"), c.choices.map { it.kind })
        assertEquals("No more codes from emails starting “updated invitation”", otpRuledOutText(c.choices[1]))
    }

    @Test
    fun highlightsTheCodeAsWritten() {
        val text = "Your code is 123-456. Ref 1234567."
        assertEquals(listOf(13 until 20), codeHighlights(text, "123-456", "123456"))
        // Falls back to the value, never inside a longer number.
        assertEquals(listOf(4 until 10), codeHighlights("Use 482913 now, not 14829130", "", "482913"))
        assertEquals(emptyList(), codeHighlights("nothing here", "999", "999"))
    }

    @Test
    fun rulesReadAsTheSettingsListShowsThem() {
        assertEquals("Sender no-reply@example.com", otpRuleText(OtpRule(kind = "sender", value = "no-reply@example.com")))
        assertEquals("Domain example.com", otpRuleText(OtpRule(kind = "domain", value = "example.com")))
        assertEquals("Subject “updated invitation”", otpRuleText(OtpRule(kind = "subject", value = "updated invitation")))
        assertEquals("Chat Alice", otpRuleText(OtpRule(kind = "chat", value = "!abc:most.local", label = "Alice")))
    }

    @Test
    fun decodesTheExplanationAndDetections() {
        val ex = MostJson.decodeFromJsonElement<OtpExplanation>(Json.parseToJsonElement("""
            {"item_id":5,"conversation_id":7,"title":"Bob","network":"gmail","email":true,"subject":"Your code",
             "text":"Code: 482913","ts":1,"threshold":4,"why":"“Code” right next to it · score 6",
             "code":{"code":"482913","display":"482 913","score":6,"match":"482913","keyword":"Code","reasons":["a short message"]},
             "ruled":{"id":3,"kind":"domain","value":"example.com"},
             "choices":[{"kind":"chat","value":"!x","label":"This chat (Bob)"}]}
        """))
        assertEquals(6, ex.code?.score)
        assertEquals("domain", ex.ruled?.kind)
        assertEquals(1, ex.choices.size)
        val ds = MostJson.decodeFromJsonElement<List<OtpDetection>>(Json.parseToJsonElement("""
            [{"id":1,"item_id":5,"conversation_id":7,"network":"gmessages","sender":"Example","masked":"•••• 34","why":"w","score":7,"ts":2}]
        """))
        assertEquals("•••• 34", ds.single().masked)
        assertEquals(5L, ds.single().itemId)
    }

    @Test
    fun notificationOpensTheSourceView() {
        val stack = mutableListOf<Screen>(Screen.Hub)
        applyNavRequest(stack, NavRequest.CodeSource(5, notACode = true))
        assertEquals(Screen.CodeSource(5, true), stack.last())
        applyNavRequest(stack, NavRequest.CodeSource(5, notACode = false))
        assertEquals(listOf(Screen.Hub, Screen.CodeSource(5, false)), stack)
    }
}
