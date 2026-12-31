package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TakeoutDownloadRecoveryTest {
    private val accountPage = "https://takeout.google.com/?pli=1"
    private val manage = "https://takeout.google.com/manage/export"
    private val part = "https://takeout.google.com/download?j=fictional&i=2&authuser=3"
    private val challenge = "https://accounts.google.com/challenge/prompt?continue=https://example.com/"

    @Test fun verificationReturnWithoutNavigationCanReopenOnlyTheCurrentSelectedTarget() {
        val recovery = TakeoutDownloadRecovery()
        recovery.select(manage)
        assertEquals(manage, recovery.continueTo(TakeoutDownloadWait.GoogleVerification, challenge, accountPage))
        assertTrue(recovery.needsAccount)
        assertNull(recovery.accountVerified())

        recovery.select(part)
        recovery.requireAccount()
        assertEquals(part, recovery.continueTo(TakeoutDownloadWait.GoogleVerification, challenge, accountPage))
        assertEquals(part, recovery.continueTo(TakeoutDownloadWait.LoadFailed, part, accountPage))
        assertTrue(recovery.needsAccount)
    }

    @Test fun directFileBeforeAccountEvidenceReopensTheOriginalPartAfterAccountVerification() {
        val recovery = TakeoutDownloadRecovery()
        recovery.select(part)
        assertEquals(accountPage, recovery.continueTo(TakeoutDownloadWait.AccountBeforeFile, challenge, accountPage))
        assertEquals(accountPage, recovery.continueTo(TakeoutDownloadWait.GoogleVerification, challenge, accountPage))
        assertTrue(recovery.needsAccount)
        assertEquals(part, recovery.accountVerified())
        assertFalse(recovery.needsAccount)
        assertNull(recovery.accountVerified())
    }

    @Test fun uncertainOrForeignPageCannotSupplyANewTarget() {
        val recovery = TakeoutDownloadRecovery()
        recovery.select(part)
        for (url in listOf("http://accounts.google.com/", "https://accounts.google.com.evil.example/",
            "https://user@accounts.google.com/", "https://takeout.google.com:444/")) {
            assertNull(recovery.continueTo(TakeoutDownloadWait.GoogleVerification, url, accountPage))
        }
        assertNull(recovery.continueTo(TakeoutDownloadWait.CheckingAccount, accountPage, accountPage))
        assertNull(recovery.continueTo(TakeoutDownloadWait.AccountBeforeFile, challenge, "https://example.com/"))
    }
    @Test fun lateFileCannotBeRelabeledAsTheNextPart() {
        val callbacks = TakeoutDownloadCallbacks()
        val priorPart = "https://takeout.google.com/download?j=fictional&i=1&authuser=3"
        val priorFile = "https://takeout-download.usercontent.google.com/blob?i=1"
        assertEquals(1, callbacks.part(priorPart, 1, 1, 3, priorFile, "takeout-fixture-002.zip", emptySet()))
        callbacks.recordHandoff(priorFile)

        assertNull(callbacks.part(part, 2, 2, 3, priorFile, "takeout-fixture-002.zip", setOf(1)))
        assertNull(callbacks.part(part, 2, 2, 3, "https://takeout-download.usercontent.google.com/new-token?i=1",
            "download.zip", setOf(1)))
        assertNull(callbacks.part(part, 2, 2, 3, "https://takeout-download.usercontent.google.com/other-blob",
            "takeout-fixture-002.tgz", setOf(1)))
        assertNull(callbacks.part(part, 2, 2, 3, "https://takeout-download.usercontent.google.com/blob?j=other",
            "takeout-fixture-003.zip", setOf(1)))
        assertNull(callbacks.part(part, 2, 2, 3, "https://takeout-download.usercontent.google.com/u/2/blob?authuser=3",
            "takeout-fixture-003.zip", setOf(1)))
    }

    @Test fun opaqueFileUsesItsArmedRouteOnlyOnce() {
        val callbacks = TakeoutDownloadCallbacks()
        val opaque = "https://takeout-download.usercontent.google.com/blob"
        assertNull(callbacks.part(null, 2, 2, 3, opaque, "download.zip", emptySet()))
        assertEquals(2, callbacks.part(part, null, 0, 3, opaque, "download.zip", emptySet()))
        assertNull(callbacks.part(part, null, 0, 3, opaque, "download.zip", setOf(2)))
        callbacks.recordHandoff(opaque)
        val nextPart = "https://takeout.google.com/download?j=fictional&i=3&authuser=3"
        assertNull(callbacks.part(nextPart, 3, 3, 3, opaque, "download.zip", setOf(2)))
        assertEquals(3, callbacks.part(nextPart, 3, 3, 3, opaque + "2", "download.zip", setOf(2)))
    }

}
