package io.most.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CallHistoryConsentTest {
    @Test
    fun assistantRoleGrantAloneDoesNotEnablePhoneHistory() {
        assertFalse(callHistoryPreferenceAllowsRead(consented = false) { true })
    }

    @Test
    fun priorPhoneHistoryConsentAppliesWithTheAssistantRole() {
        assertTrue(callHistoryPreferenceAllowsRead(consented = true) { true })
    }

    @Test
    fun permissionsOutsideTheAssistantRoleKeepTheirExistingBehavior() {
        assertTrue(callHistoryPreferenceAllowsRead(consented = false) { false })
    }
}
