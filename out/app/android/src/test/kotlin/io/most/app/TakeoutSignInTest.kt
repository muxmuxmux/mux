package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TakeoutSignInTest {
    private val takeout = "https://takeout.google.com/?pli=1"
    private val challenge = "https://accounts.google.com/challenge/prompt"
    private val account = "Google Account: Alice (alice@example.com)"

    @Test fun delayedTakeoutDocumentIsReadAfterGoogleVerification() {
        val signIn = TakeoutSignIn()
        signIn.restart()
        assertNull(signIn.next(challenge))
        repeat(3) {
            val read = checkNotNull(signIn.next(takeout))
            assertNull(signIn.complete(read, takeout, takeout, "")!!.label)
        }
        assertEquals(account, signIn.complete(checkNotNull(signIn.next(takeout)), takeout, takeout, account)?.label)
    }

    @Test fun returningToTheBrowserRejectsAnEarlierReplyEvenAtTheSameUrl() {
        val signIn = TakeoutSignIn()
        signIn.restart()
        val old = checkNotNull(signIn.next(takeout))
        signIn.stop()
        signIn.restart()
        val current = checkNotNull(signIn.next(takeout))
        assertNull(signIn.complete(old, takeout, takeout, account))
        assertNull(signIn.next(takeout))
        assertEquals(account, signIn.complete(current, takeout, takeout, account)?.label)
    }

    @Test fun noAccountEvidenceFromChallengeStaleDocumentOrAmbiguousLabel() {
        val signIn = TakeoutSignIn().apply { restart() }
        assertNull(signIn.complete(checkNotNull(signIn.next(takeout)), takeout, challenge, account)?.label)
        assertNull(signIn.complete(checkNotNull(signIn.next(takeout)), takeout, takeout, "alice@example.com")?.label)
        assertNull(signIn.complete(checkNotNull(signIn.next(takeout)), takeout, takeout,
            "Google Account: alice@example.com and bob@example.com")?.label)
        assertNull(signIn.complete(checkNotNull(signIn.next(takeout)), challenge, takeout, account))
    }

    @Test fun accountReadIsBoundedAndRestrictedToExactBrowserOrigins() {
        val signIn = TakeoutSignIn().apply { restart() }
        for (unknown in listOf("http://takeout.google.com/", "https://takeout.google.com.evil.example/",
            "https://alice@takeout.google.com/", "https://takeout.google.com:444/", challenge)) {
            assertNull(signIn.next(unknown))
        }
        repeat(8) { assertNull(signIn.complete(checkNotNull(signIn.next(takeout)), takeout, takeout, null)?.label) }
        assertFalse(signIn.pending)
        assertNull(signIn.next(takeout))
        signIn.restart()
        assertTrue(signIn.pending)
        assertEquals("accounts.google.com", takeoutSetupHost(challenge))
    }
}
