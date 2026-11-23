package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class EmailRenderingTest {
    @Test
    fun linksAreFoundInPlainText() {
        val links = findLinks("See https://example.com/a?b=1, or www.most.example. Not a link: foo.bar")
        assertEquals(listOf("https://example.com/a?b=1", "https://www.most.example"), links.map { it.second })
    }

    @Test
    fun linkifyKeepsTheTextAndAddsLinks() {
        val opened = mutableListOf<String>()
        val text = linkify("Go to https://example.com now") { opened.add(it) }
        assertEquals("Go to https://example.com now", text.text)
        assertEquals(1, text.getLinkAnnotations(0, text.length).size)
    }

    @Test
    fun documentCarriesTheCspAndALightCard() {
        val doc = buildEmailDocument("<p>Hi</p>", "default-src 'none'; img-src data:")
        assertTrue(doc.contains("http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:\""), doc)
        assertTrue(doc.contains("width=device-width"), doc)
        assertTrue(doc.contains("background:#ffffff"), doc)
        assertTrue(doc.contains("<body><p>Hi</p></body>"), doc)
    }

    @Test
    fun theCspCannotBeBrokenOutOf() {
        val doc = buildEmailDocument("", "a\"><script>x</script>")
        assertTrue(!doc.contains("<script>"), doc)
    }

    @Test
    fun preparedEmailsAreSanitizedAndCached() = kotlinx.coroutines.test.runTest {
        val fake = RenderFake()
        val api = Api(fake)
        val p = prepareEmail(api, 4242L, false)
        assertTrue(p.body.contains("<p>Hi</p>") && !p.body.contains("script") && !p.body.contains("onclick"), p.body)
        assertTrue(p.quoted!!.contains("Old"), p.quoted)
        prepareEmail(api, 4242L, false)
        assertEquals(1, fake.calls)
    }
}

private class RenderFake : CoreClient {
    var calls = 0
    override val events: SharedFlow<JsonObject> = MutableSharedFlow()
    override suspend fun call(method: String, params: JsonObject): JsonElement {
        check(method == "email.html") { method }
        calls++
        return MostJson.parseToJsonElement(
            """{"rendered":{"html":"<p onclick=\"x()\">Hi</p><script>alert(1)</script>","quoted":"<blockquote>Old</blockquote>","csp":"default-src 'none'","remote_images":true},"remote_allowed":false}""",
        )
    }
}
