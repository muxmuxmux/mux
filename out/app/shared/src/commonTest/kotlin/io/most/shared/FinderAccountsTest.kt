package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.decodeFromString

class FinderAccountsTest {
    @Test
    fun describesADeferredCheckAndItsSavedFailure() {
        val now = 1_700_000_000_000L
        val status = MostJson.decodeFromString<FinderRefreshStatus>(
            """{"next_at":${now + 120_000},"last_success_at":$now,
                "last_failure":{"stage":"refresh","kind":"rate-limited","status":429}}""",
        )
        assertFalse(status.refreshed)
        assertEquals("Next check in 2 min", status.nextCheckLabel(now))
        assertEquals("Next check in less than a minute", status.nextCheckLabel(now + 110_000))
        assertEquals("Ready to check while Mux is open", status.nextCheckLabel(now + 120_000))
        assertEquals(now, status.lastSuccessAt)
        assertEquals("The Find service asked Mux to wait after the last check.", status.lastFailure?.label())
    }

    @Test
    fun differentiatesOrdinaryProviderAndLegacyWaitsAndShowsRenewalRefusal() {
        val now = 1_700_000_000_000L
        val status = FinderRefreshStatus(nextAt = now + 120_000)
        assertEquals("Mux is honoring an earlier retry schedule.", status.waitLabel(now))
        assertEquals("Mux is waiting after an unsuccessful check.", status.copy(waitReason = "backoff").waitLabel(now))
        assertEquals("The Find service supplied this retry time.", status.copy(waitReason = "retry_after").waitLabel(now))
        assertNull(status.copy(waitReason = "retry_after").waitLabel(status.nextAt))
        val refusal = FinderRefreshFailure("renewal-refused", "renew", 421)
        assertEquals("Apple couldn’t renew the saved session (HTTP 421).", refusal.label())
        assertTrue(refusal.offersReconnect)
        assertFalse(refusal.copy(kind = "rate-limited").offersReconnect)
        val local = status.copy(lastFailure = refusal, waitReason = "backoff")
        assertTrue(local.offersReconnect(now))
        assertFalse(local.copy(waitReason = "").offersReconnect(now))
        assertFalse(local.copy(waitReason = "retry_after").offersReconnect(now))
        assertFalse(local.copy(providerWaitUntil = now + 60_000).offersReconnect(now))
        assertTrue(local.copy(providerWaitUntil = now + 60_000).offersReconnect(now + 60_000))
    }

    @Test
    fun acceptsOnlyExplicitMapPoints() {
        val point = FinderLocation(45.42, -75.69)
        for (text in listOf(
            "45.42, -75.69",
            "https://maps.apple.com/place?name=Example&coordinate=45.42%2C-75.69",
            "https://www.google.com/maps/search/?api=1&query=45.42%2C-75.69",
        )) assertEquals(point, finderLocation(text))
        for (text in listOf(
            "91, 0", "0, -181", "NaN, 12", "12, -0.5 additional text", "12,0\nNew location",
            "https://maps.apple.com.evil.example/place?coordinate=45.42,-75.69",
            "https://maps.apple.com/place?coordinate=45.42,-75.69&coordinate=0,0",
            "https://www.google.com/maps/search/?query=45.42,-75.69",
            "https://www.google.com/maps/search/?api=1&api=0&query=45.42,-75.69",
            "https://find.apple.com/example", "https://maps.app.goo.gl/example",
        )) assertNull(finderLocation(text), text)
    }

    @Test
    fun clipboardDataCanOnlyPrefillItsSelectedProviderAndSingleDevice() {
        val capture = """{"type":"mux.finder.selection","version":1,"provider":"googlefindhub","text":"Fixture phone\nOffline\nLast seen 1970-01-01T00:00:01Z\n45.42, -75.69"}"""
        assertEquals(FinderDeviceDraft("Fixture phone", "offline", FinderLocation(45.42, -75.69), 1_000),
            finderBrowserDraft(FinderProvider.Google, capture))
        assertNull(finderBrowserDraft(FinderProvider.Apple, capture))
        assertNull(finderBrowserDraft(FinderProvider.Google, capture.replace("Offline", "Online\\nOffline")))
        assertNull(finderBrowserDraft(FinderProvider.Google, capture.replace("Fixture phone", "Fixture phone\\nFixture second phone")))
        assertNull(finderBrowserDraft(FinderProvider.Google, capture.replace("45.42, -75.69", "45.42,-75.69\\n0,1")))
        assertNull(finderBrowserDraft(FinderProvider.Google, capture.replace("version\":1", "version\":2")))
        assertNull(finderBrowserDraft(FinderProvider.Google, capture.replace("Fixture phone", "x".repeat(321))))
    }
}
