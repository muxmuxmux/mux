package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MessengerHistorySettingsTest {
    @Test
    fun restoreNeedsSixDigitsAndAttemptsLeft() {
        assertTrue(encryptedHistoryCanAttempt("123456", null, false))
        assertTrue(encryptedHistoryCanAttempt("123456", 5, false))
        assertFalse(encryptedHistoryCanAttempt("12345", 5, false))
        assertFalse(encryptedHistoryCanAttempt("12a456", 5, false))
        assertFalse(encryptedHistoryCanAttempt("123456", 0, true))
    }

    @Test
    fun fewAttemptsLeftNeedTheRiskConfirmed() {
        assertFalse(encryptedHistoryCanAttempt("123456", 2, false))
        assertFalse(encryptedHistoryCanAttempt("123456", 1, false))
        assertTrue(encryptedHistoryCanAttempt("123456", 2, true))
        assertTrue(encryptedHistoryCanAttempt("123456", 3, false))
    }

    @Test
    fun summaryShowsProgress() {
        assertEquals("3 of 10 chats · 75 messages restored",
            encryptedHistorySummary(EncryptedHistoryProgress(supported = true, active = true, total = 10, done = 3, messages = 75)))
        assertEquals("Paused · 3 of 10 chats · 75 messages",
            encryptedHistorySummary(EncryptedHistoryProgress(supported = true, active = true, paused = true, total = 10, done = 3, messages = 75)))
        assertEquals("Restored 75 messages from 10 chats.",
            encryptedHistorySummary(EncryptedHistoryProgress(supported = true, status = "Restored 75 messages from 10 chats.")))
    }
}
