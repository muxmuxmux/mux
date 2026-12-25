package io.most.app

import io.most.shared.AccountExportGuide
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ProviderExportPhaseWaitTest {
    @Test fun transientObservationsDoNotRenewAnUnverifiedPhase() {
        val wait = ProviderExportPhaseWait(500, phaseTimeoutMs = 100, requestTimeoutMs = 350)
        assertFalse(wait.expired(501))
        assertFalse(wait.expired(550))
        assertFalse(wait.expired(599))
        assertTrue(wait.expired(600))
    }

    @Test fun verifiedActivationRenewsPhaseButCannotExtendTheRequest() {
        val wait = ProviderExportPhaseWait(500, phaseTimeoutMs = 100, requestTimeoutMs = 225)
        wait.activated(575)
        assertFalse(wait.expired(650))
        wait.activated(670)
        assertFalse(wait.expired(724))
        assertTrue(wait.expired(725))
    }

    @Test fun providerChallengePausesThePhaseWithinTheOverallWindow() {
        val wait = ProviderExportPhaseWait(500, phaseTimeoutMs = 100, requestTimeoutMs = 250)
        wait.observeProviderPrompt(575, present = true)
        assertFalse(wait.expired(650))
        wait.observeProviderPrompt(675, present = false)
        assertFalse(wait.expired(699))
        assertTrue(wait.expired(700))
        wait.observeProviderPrompt(710, present = true)
        assertTrue(wait.expired(711))
        assertTrue(wait.expired(750))
    }

    @Test fun phasesTellTheUserWhichProviderControlTheyAreWaitingFor() {
        assertEquals("Waiting for Facebook to show the linked profile…",
            providerExportWaitingText(AccountExportGuide.Facebook, ProviderExportDetectorStage.Profile))
        assertEquals("Waiting for Instagram to show export options…",
            providerExportWaitingText(AccountExportGuide.Instagram, ProviderExportDetectorStage.Destination))
        assertEquals("Waiting for LinkedIn to confirm the request…",
            providerExportWaitingText(AccountExportGuide.LinkedIn, ProviderExportDetectorStage.Receipt))
    }
}
