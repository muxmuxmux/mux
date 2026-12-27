package io.most.app

import io.most.shared.AccountExportGuide
import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LinkedInExportOptionsTest {
    private val pageUrl = AccountExportGuide.LinkedIn.url
    private val now = Instant.parse("2026-03-05T23:00:00Z")
    private val download = PageControl(1, "button", "Download archive")
    private val replace = PageControl(2, "button", "Request new archive")

    private fun ready(time: String, categories: String) = PageSnapshot(
        listOf(download, replace),
        "Download my data\nYour request that was made at $time is now available for download. " +
            "By clicking the button below you will begin downloading the following items:\n" +
            categories + "\nDownload archive\nRequest new archive",
        pageUrl,
    )

    @Test
    fun readyTranchesShareRequestTimeButNotArchiveIdentity() {
        val time = "March 5, 2026 at 11:51 PM"
        val first = linkedInArchiveAction(ready(time, "Articles, Invitations, Profile"), now) as LinkedInArchiveAction.Ready
        val second = linkedInArchiveAction(ready(time, "Articles, Connections, Invitations, Messages, Profile"), now) as LinkedInArchiveAction.Ready
        assertTrue(first.partial)
        assertEquals(time, first.requestTime)
        assertNotNull(first.archiveKey)
        assertNotEquals(first.archiveKey, second.archiveKey)
        assertEquals(first.archiveKey,
            (linkedInArchiveAction(ready(time, "Invitations, Profile, Articles"), now) as LinkedInArchiveAction.Ready).archiveKey)
    }

    @Test
    fun onlyAProvenExpiredArchiveCanBeReplaced() {
        val old = ready("March 1, 2026 at 9:00 AM", "Connections, Messages")
        val ambiguous = ready("March 2, 2026 at 11:00 PM", "Connections, Messages")
        val unknownDate = ready("an unknown time", "Connections, Messages")
        val expired = linkedInArchiveAction(old, now) as LinkedInArchiveAction.RequestNew
        assertEquals("March 1, 2026 at 9:00 AM", expired.requestTime)
        assertEquals(replace, expired.control)
        assertNotNull(expired.archiveKey)
        assertTrue(linkedInArchiveAction(ambiguous, now) is LinkedInArchiveAction.Ready)
        assertNull((linkedInArchiveAction(unknownDate, now) as LinkedInArchiveAction.Ready).archiveKey)
        assertEquals(LinkedInArchiveAction.Unverified,
            linkedInArchiveAction(old.copy(controls = listOf(download, replace, replace.copy(i = 3))), now))
        val pending = old.copy(controls = old.controls + PageControl(3, "button", "Request pending", disabled = true))
        assertEquals(LinkedInArchiveAction.Pending, linkedInArchiveAction(pending, now))
        assertEquals(LinkedInArchiveAction.Unverified,
            linkedInArchiveAction(old.copy(url = "https://www.linkedin.com.example.com/mypreferences/d/download-my-data"), now))
    }

    @Test
    fun actualBulletListHasTheSameIdentityAsCommaSeparatedCoverage() {
        val time = "March 5, 2026 at 11:51 PM"
        val list = linkedInArchiveAction(ready(time, "Articles\n◦ Connections\n◦ Messages\nInvitations"), now) as LinkedInArchiveAction.Ready
        val comma = linkedInArchiveAction(ready(time, "Articles, Connections, Messages, Invitations"), now) as LinkedInArchiveAction.Ready
        assertEquals(false, list.partial)
        assertNotNull(list.archiveKey)
        assertEquals(comma.archiveKey, list.archiveKey)
    }

    @Test
    fun actualLargerArchiveFormRequiresExactSelectedControlBeforeSubmit() {
        val larger = PageControl(1, "radio", linkedInLargerArchiveLabels.last(), checked = false)
        val request = PageControl(2, "button", "Request archive")
        val form = PageSnapshot(listOf(larger, request), "Export your data\nRequest archive", pageUrl)
        assertEquals(larger, linkedInLargerArchiveSelection(form)?.control)
        assertNull(linkedInRequestOption(form))
        assertEquals(request, linkedInRequestOption(form.copy(controls = listOf(larger.copy(checked = true), request)))?.control)
        assertNull(linkedInRequestOption(form.copy(controls = listOf(larger.copy(checked = true), request, request.copy(i = 3)))))
    }

    @Test
    fun downloadMustRemainOnTheVerifiedLinkedInOrigin() {
        assertNotNull(verifiedLinkedInDownloadUrl("https://www.linkedin.com/dms/archive.zip", pageUrl))
        for (url in listOf(
            pageUrl,
            "https://www.linkedin.com:444/dms/archive.zip",
            "http://www.linkedin.com/dms/archive.zip",
            "https://evil.example.com/dms/archive.zip",
            "https://www.linkedin.com@evil.example.com/dms/archive.zip",
            "https://alice@www.linkedin.com/dms/archive.zip",
        )) assertNull(verifiedLinkedInDownloadUrl(url, pageUrl))
    }
    @Test
    fun aSetupNavigationCannotPoisonTheLaterDownloadResult() {
        val handoff = LinkedInArchiveHandoff()
        val archiveEndpoint = "https://www.linkedin.com/mysettings-api/settingsApiArchivedMemberDataDownload?token=synthetic"
        handoff.recordBlockedNavigation("GET", redirect = true)
        assertNull(handoff.httpIssue(archiveEndpoint, "GET", 500))
        handoff.beginSelection()
        assertEquals("link_timeout", handoff.missingCallbackIssue())
        assertEquals("provider_error", handoff.httpIssue(archiveEndpoint, "GET", 500))
        assertNull(handoff.httpIssue(archiveEndpoint, "POST", 500))
        assertNull(handoff.httpIssue("https://www.linkedin.com/settings", "GET", 500))
        handoff.recordBlockedNavigation("POST", redirect = true)
        handoff.recordBlockedNavigation("GET", redirect = false)
        assertEquals("link_timeout", handoff.missingCallbackIssue())
        handoff.recordBlockedNavigation("GET", redirect = true)
        assertEquals("link_origin", handoff.missingCallbackIssue())
    }

    @Test
    fun rejectedCallbackDiagnosticsContainOnlyFixedClasses() {
        val bare = "https://linkedin.com/mysettings-api/settingsApiArchivedMemberDataDownload?token=synthetic"
        assertNull(verifiedLinkedInDownloadUrl(bare, pageUrl))
        assertEquals("file destination rejected class=HttpsOrigin origin=LinkedInBare", rejectedLinkedInArchiveCallback(bare))
        assertEquals("file destination rejected class=Blob",
            rejectedLinkedInArchiveCallback("blob:https://www.linkedin.com/synthetic"))
        assertEquals("file destination rejected class=HttpsOrigin origin=Unknown",
            rejectedLinkedInArchiveCallback("https://linkedin.com.example.org/archive?token=synthetic"))
    }

}
