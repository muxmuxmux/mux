package io.most.shared

import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertContains
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MacNotificationStatusTest {
    private fun status(
        authorization: String, alerts: Boolean = false, requesting: Boolean = false, requestFailed: Boolean = false,
    ): MacNotificationStatus = MacNotificationStatus.read(Json.parseToJsonElement(
        """{"authorization":"$authorization","alerts":$alerts,"requesting":$requesting,"requestFailed":$requestFailed}""",
    ))

    @Test
    fun aPermissionRequestIsOnlyAvailableWhileMacOSHasYetToDecide() {
        val needed = status("undetermined")
        assertEquals(MacNotificationAction.Request, needed.action)
        assertNull(needed.action?.settingsMethod)
        val pending = status("undetermined", requesting = true)
        assertNull(pending.action)
        assertContains(pending.label, "Waiting for macOS")
        val failed = status("undetermined", requestFailed = true)
        assertEquals(MacNotificationAction.Request, failed.action)
        assertContains(failed.label, "could not start")
    }

    @Test
    fun deniedOrDisabledAlertsOfferAnExplicitSettingsAction() {
        for (authorization in listOf("denied", "authorized", "provisional", "ephemeral")) {
            val state = status(authorization)
            assertEquals(MacNotificationAction.Settings, state.action)
            assertEquals("desktop.notifications.open_settings", state.action?.settingsMethod)
        }
        for (authorization in listOf("authorized", "provisional", "ephemeral")) {
            assertNull(status(authorization, alerts = true).action)
        }
        assertContains(status("authorized", alerts = true).label, "Banners allowed")
        assertContains(status("authorized").label, "Banners off")
    }

    @Test
    fun unsupportedAndMalformedStatusNeverOfferAnAuthorizationRequest() {
        assertEquals(MacNotificationAction.Refresh, status("unavailable").action)
        assertEquals(MacNotificationAction.Refresh, status("future_status").action)
        assertEquals(MacNotificationStatus.Unknown, MacNotificationStatus.read(Json.parseToJsonElement(
            """{"authorization":"undetermined","requesting":false,"requestFailed":false}""",
        )))
        assertEquals(MacNotificationStatus.Unknown, MacNotificationStatus.read(Json.parseToJsonElement("true")))
    }
}
