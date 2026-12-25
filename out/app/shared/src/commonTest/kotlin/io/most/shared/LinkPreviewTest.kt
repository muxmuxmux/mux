package io.most.shared

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Link previews (chat-networks.md "Link previews"): the network's, OpenGraph parsing, YouTube. */
class LinkPreviewTest {
    @Test
    fun readsTheNetworksPreview() {
        val item = Item(id = 1, summary = "look https://example.com/a", payload = buildJsonObject {
            put("msgtype", "m.text")
            put("com.beeper.linkpreviews", JsonArray(listOf(buildJsonObject {
                put("matched_url", "https://example.com/a"); put("og:title", "A page"); put("og:description", "About it")
                put("og:image", "mxc://most.local/abc"); put("og:site_name", "Example")
            })))
        })
        val c = networkPreviews(item).single()
        assertEquals("A page", c.title)
        assertEquals("mxc://most.local/abc", c.imageMxc)
        assertTrue(networkPreviews(Item(id = 2)).isEmpty())
    }

    @Test
    fun parsesOpenGraph() {
        val html = """<html><head><title>Fallback</title>
            <meta content="Café &amp; bar" property="og:title">
            <meta property='og:description' content='Open late'>
            <meta property="og:image" content="/img/cover.jpg">
            <meta name="og:site_name" content="Bistro"></head></html>"""
        val c = parseOpenGraph(html, "https://bistro.example/menu")!!
        assertEquals("Café & bar", c.title)
        assertEquals("Open late", c.description)
        assertEquals("https://bistro.example/img/cover.jpg", c.imageUrl)
        assertEquals("Bistro", c.site)
        assertEquals("Only title", parseOpenGraph("<title>Only title</title>", "https://x.example")?.title)
        assertNull(parseOpenGraph("<p>nothing</p>", "https://x.example"))
    }

    @Test
    fun anEscapedAmpersandIsDecodedOnce() {
        val html = """<meta property="og:title" content="Write &amp;lt;b&amp;gt; for bold &amp;amp; &lt;i&gt; for italic">"""
        assertEquals("Write &lt;b&gt; for bold &amp; <i> for italic", parseOpenGraph(html, "https://example.com/help")?.title)
    }

    @Test
    fun aCachedCardOfAnotherLinkIsNotThisLinksCard() {
        // Two links with the same String hash.
        val shown = "https://example.com/Aa"
        val other = "https://example.com/BB"
        assertEquals(shown.hashCode(), other.hashCode())
        val cached = listOf(other, "Another page", "", "", "").joinToString("\u0001")
        assertEquals("Another page", cachedLinkCard(cached, other)?.title)
        assertNull(cachedLinkCard(cached, shown))
        assertNull(cachedLinkCard("not a card", shown))
    }

    @Test
    fun linksWithTheSameStringHashKeepTheirOwnCacheFile() {
        val alice = "https://example.com/Aa"
        val bob = "https://example.com/BB"
        assertEquals(alice.hashCode(), bob.hashCode())
        assertNotEquals(linkPreviewCacheKey(alice), linkPreviewCacheKey(bob))
        assertEquals(linkPreviewCacheKey(alice), linkPreviewCacheKey(alice))
        for (link in listOf("", alice, bob, "https://example.com/caf\u00e9?a=1&b=2")) {
            assertTrue(linkPreviewCacheFile.matches(linkPreviewCacheKey(link)), linkPreviewCacheKey(link))
        }
        // Clear and eviction also cover files under the shorter names.
        assertTrue(linkPreviewCacheFile.matches("og-7f3a"))
    }

    @Test
    fun youtubeAndDomains() {
        assertEquals("dQw4w9WgXcQ", youtubeId("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1"))
        assertEquals("dQw4w9WgXcQ", youtubeId("https://youtu.be/dQw4w9WgXcQ"))
        assertEquals("dQw4w9WgXcQ", youtubeId("https://youtube.com/shorts/dQw4w9WgXcQ"))
        assertNull(youtubeId("https://example.com/watch?v=dQw4w9WgXcQ"))
        assertEquals("example.com", domainOf("https://www.Example.com/path?q=1"))
    }
}
