package io.most.app

import io.most.shared.AccountExportGuide
import java.net.URI
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class InstagramArchiveTransferTest {
    @Test
    fun browserHeadersAreScopedAndTheTransferRequestsTheWholeFile() {
        val source = AccountExportGuide.Instagram.url
        val signal = ArchiveDownloadSignal(
            url = "https://bigzipfiles.instagram.com/fixture",
            userAgent = "WebView fixture",
            navigationSource = source,
            navigationHeaders = mapOf(
                "accept" to "fixture-accept",
                "Cookie" to "fixture=discard",
                "Range" to "bytes=0-1",
                "Sec-Fetch-Site" to "same-site",
                "Referer" to "$source?private=fixture",
            ),
        )
        val initial = instagramArchiveRequestHeaders(signal, URI(signal.url), first = true)
        assertEquals("WebView fixture", initial["User-Agent"])
        assertEquals("fixture-accept", initial["Accept"])
        assertEquals("same-site", initial["Sec-Fetch-Site"])
        assertEquals("https://accountscenter.instagram.com/", initial["Referer"])
        assertFalse("Cookie" in initial)
        assertFalse("Range" in initial)

        val cdn = instagramArchiveRequestHeaders(signal, URI("https://files.fbcdn.net/fixture"), first = false)
        assertEquals("cross-site", cdn["Sec-Fetch-Site"])
        assertEquals(initial["Referer"], cdn["Referer"])
        assertFalse("Cookie" in cdn)
    }

    @Test
    fun recognizesFixedAuthMarkersWithoutReadingRefreshQueryValues() {
        assertEquals(
            "login" to "checkpoint",
            instagramArchivePageMarkers("""<title>log in</title><meta http-equiv="refresh" content="0; url=/checkpoint/">"""),
        )
        assertEquals(
            "none" to "none",
            instagramArchivePageMarkers("""<title>download</title><meta http-equiv="refresh" content="0; url=/file?next=/checkpoint">"""),
        )
    }
}
