package io.most.app

import java.net.URI
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LinkedInBrowserBlobTest {
    private val document = "https://www.linkedin.com/mypreferences/d/download-my-data"
    private val url = "blob:https://www.linkedin.com/00000000-0000-4000-8000-000000000000"
    private val callback = ArchiveDownloadSignal(url, "test-agent", navigationSource = document, navigationGeneration = 17)

    @Test fun blobNeedsExactSelectedSetupDocumentAndNavigation() {
        assertTrue(linkedInBlobCallbackMatches(callback, document, 17, 17))
        assertFalse(linkedInBlobCallbackMatches(callback, document, 17, 18))
        assertFalse(linkedInBlobCallbackMatches(callback.copy(navigationGeneration = 16), document, 17, 17))
        assertFalse(linkedInBlobCallbackMatches(callback.copy(navigationSource = "$document?older"), document, 17, 17))
        assertFalse(linkedInBlobCallbackMatches(callback, document, null, null))
        assertFalse(verifiedLinkedInBrowserBlob(url, "https://www.linkedin.com/feed"))
    }

    @Test fun blobCannotRelaxExactSchemeHostPortOrOpaqueIdentifier() {
        for (destination in listOf(
            url.replace("blob:https:", "blob:http:"),
            url.replace("www.linkedin.com", "linkedin.com"),
            url.replace("www.linkedin.com", "www.linkedin.com.example.com"),
            url.replace("www.linkedin.com", "www.linkedin.com:8443"),
            url.replace("www.linkedin.com", "person@www.linkedin.com"),
            "$url?redirect",
            "$url#fragment",
            "$url/extra",
            "data:application/zip,PK",
        )) assertFalse(verifiedLinkedInBrowserBlob(destination, document))
    }

    @Test fun sameOriginBytesStillNeedAnArchiveSignature() {
        assertTrue(validLinkedInArchivePrefix(byteArrayOf(0x50, 0x4b, 0x03, 0x04, 0)))
        assertFalse(validLinkedInArchivePrefix(byteArrayOf(0x50, 0x4b, 0x03)))
        assertFalse(validLinkedInArchivePrefix("<html>".toByteArray()))
        assertFalse(validLinkedInArchivePrefix(byteArrayOf(0x50, 0x4b, 0x05, 0x06)))
    }

    @Test fun exportCallbacksKeepBlobReadsInTheVerifiedDocumentAndHttpsDownloadsOnLinkedIn() {
        assertEquals(LinkedInArchiveTarget.BrowserBlob, linkedInArchiveTarget(callback, document, 17, 17))
        assertNull(linkedInArchiveTarget(callback, document, 17, 18))
        assertNull(linkedInArchiveTarget(callback.copy(navigationSource = "$document?new"), document, 17, 17))
        val direct = "https://www.linkedin.com/dms/archive.zip"
        assertEquals(LinkedInArchiveTarget.Https(URI(direct)),
            linkedInArchiveTarget(callback.copy(url = direct), document, 17, 17))
        assertNull(linkedInArchiveTarget(callback.copy(url = "https://www.linkedin.com.example.com/archive.zip"), document, 17, 17))
    }
}
