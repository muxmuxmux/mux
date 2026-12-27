package io.most.app

import io.most.shared.AccountExportGuide
import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import java.net.URI
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class MetaReadyArchiveTest {
    private val facebook = AccountExportGuide.Facebook
    private val instagram = AccountExportGuide.Instagram
    private val control = PageControl(4, "button", "Download")

    private fun page(guide: AccountExportGuide = facebook, date: String = "") = PageSnapshot(
        controls = listOf(control, PageControl(5, "button", "Create export")),
        url = guide.url,
        dialogOpen = true,
        text = """
            Export your information
            Current activity
            Available downloads
            Alice Example (${guide.provider})
            Available information
            Export to Device · Once · JSON
            $date
            Download
            The download is available for four days.
        """.trimIndent(),
    )

    @Test fun archiveDeliveryAllowsScopedHostsOutsideGeneralBrowsing() {
        val policy = exportPolicy(instagram)
        val delivery = "https://bigzipfiles.instagram.com/fixture-part?synthetic=yes"
        assertTrue(isInstagramArchiveDelivery(URI(delivery)))
        assertFalse(policy.allows(delivery))
        listOf("https://instagram.com/fixture", "https://files.fbcdn.net/fixture",
            "https://files.cdninstagram.com/fixture", "https://bigzipfiles.instagram.com:443/fixture")
            .forEach { assertTrue(isInstagramArchiveDelivery(URI(it))) }
        assertFalse(policy.acceptsSetup("https://bigzipfiles.instagram.com/info_and_permissions/"))
        listOf(
            "https://bigzipfiles.instagram.com.evil.test/fixture",
            "https://bigzipfiles.instagram.com./fixture",
            "https://user@bigzipfiles.instagram.com/fixture",
            "https://bigzipfiles.instagram.com/fixture#",
            "https://bigzipfiles.instagram.com",
            "http://bigzipfiles.instagram.com/fixture",
        ).forEach { assertFalse(isInstagramArchiveDelivery(URI(it))) }
    }

    @Test fun actualReadyCardsVerifyImportWithoutInferringDatesOrTreatingCreateAsDownload() {
        for (guide in listOf(facebook, instagram)) {
            val ready = metaReadyArchive(guide, "Alice Example", page(guide))!!
            assertEquals(control, ready.control)
            assertNull(ready.key)
            assertNull(ready.requested)
            assertNull(metaReadyArchive(guide, "Bob Example", page(guide)))
            assertNull(metaReadyArchive(guide, "Alice Example", page(guide).copy(controls = listOf(control, control.copy(i = 5)))))
        }
        assertNull(metaReadyArchive(facebook, "Alice Example", page().copy(url = "https://facebook.invalid/info_and_permissions/")))
    }

    @Test fun facebookFriendsExpiryIsNotAReceiptAndASwitchOfReadyCardInvalidatesTheOperation() {
        val broad = page(date = "Expires 12/30/26 · Less than 1 MB")
        val friends = broad.copy(text = broad.text.replace("Available information", "Friends"))
        val ready = checkNotNull(metaReadyArchive(facebook, "Alice Example", friends))
        assertEquals(control, ready.control)
        assertNull(ready.requested)
        assertNull(ready.key)
        assertNull(metaReadyArchive(facebook, "Alice Example", friends, allowNarrowScope = false))
        assertNull(metaReadyArchive(facebook, "Bob Example", friends))
        assertNull(metaReadyArchive(facebook, "Alice Example", friends.copy(controls = listOf(control.copy(disabled = true)))))
        for (changed in listOf(broad, friends.copy(text = friends.text.replace("12/30/26", "12/31/26")))) {
            val other = checkNotNull(metaReadyArchive(facebook, "Alice Example", changed))
            assertEquals(MetaReadyPage.ChangedArchive, metaReadyPage(ready, "alice", "alice", other, ""))
        }
        val instagramPage = page(instagram).let { it.copy(text = it.text.replace("Available information", "Friends")) }
        assertNull(metaReadyArchive(instagram, "Alice Example", instagramPage))
    }

    @Test fun passwordAndCheckpointPreserveTheOriginalOperationAndWrongAccountsAreRejected() {
        val initial = metaReadyArchive(facebook, "Alice Example", page(date = "Requested on 2/28/26"))!!
        assertNotNull(initial.key)
        assertEquals(MetaReadyPage.Password, metaReadyPage(initial, "alice", "alice", null, "password"))
        assertEquals(MetaReadyPage.Checkpoint, metaReadyPage(initial, "alice", "alice", null, "checkpoint"))
        assertEquals(MetaReadyPage.ChangedAccount, metaReadyPage(initial, "alice", "bob", null, "password"))
        assertEquals(MetaReadyPage.Continue, metaReadyPage(initial, "alice", "alice", initial, ""))
        assertEquals(MetaReadyPage.ReadyAgain, metaReadyPage(initial, "alice", "alice", initial, "", returnedFromChallenge = true))
        val other = metaReadyArchive(facebook, "Alice Example", page(date = "Requested on 3/1/26"))!!
        assertEquals(MetaReadyPage.ChangedArchive, metaReadyPage(initial, "alice", "alice", other, ""))
    }

    @Test fun instagramFollowersExportIsVerifiedAndDistinctFromTheFullExportOnTheSameDay() {
        val full = page(instagram, date = "Requested on 12/26/26")
        val followers = full.copy(text = full.text.replace("Available information", "Followers and following"))
        val broad = checkNotNull(metaReadyArchive(instagram, "Alice Example", full))
        val narrow = checkNotNull(metaReadyArchive(instagram, "Alice Example", followers))
        assertEquals(control, narrow.control)
        assertEquals(broad.requested, narrow.requested)
        assertEquals(MetaReadyPage.ChangedArchive, metaReadyPage(narrow, "alice", "alice", broad, ""))
        assertNull(metaReadyArchive(instagram, "Alice Example", followers, allowNarrowScope = false))
        assertNull(metaReadyArchive(instagram, "Bob Example", followers))
        assertNull(metaReadyArchive(instagram, "Alice Example", followers.copy(
            text = followers.text.replace("· JSON", "· HTML"),
        )))
    }
}
