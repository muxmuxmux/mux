package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PersonPresenceTest {
    @Test
    fun combinesOnlyExactCurrentSignalsForTheSamePerson() {
        val now = 400_000L
        val online = listOf(OnlineContact(personId = 1), OnlineContact(personId = 2), OnlineContact(personId = 0))
        val live = listOf(
            LivePosition(personId = 2, lat = 45.0, lng = -75.0, updatedTs = now - 10, untilTs = now + 10),
            LivePosition(personId = 3, lat = 45.0, lng = -75.0, updatedTs = now - 10, untilTs = now + 10),
            LivePosition(personId = 4, lat = 100.0, lng = -75.0, updatedTs = now - 10, untilTs = now + 10),
        )
        val finder = FinderDeviceSummary(accountId = "fixture", provider = "applefindmy", deviceId = "watch", name = "Watch", personId = 5, conversationId = 10, mapContact = FinderMapContact(5, "Alice"),
            source = "provider", lastSeenAt = now - 50, location = FinderLocation(45.1, -75.0, current = true))
        assertEquals(mapOf(1L to PersonPresence.Online, 2L to PersonPresence.Live, 3L to PersonPresence.Live,
            5L to PersonPresence.Live), resolvePersonPresence(online, live, listOf(finder), now))
        assertEquals(mapOf(1L to PersonPresence.Online, 2L to PersonPresence.Online),
            resolvePersonPresence(online, live, listOf(finder, finder.copy(personId = 6),
                finder.copy(personId = 7, mapContact = FinderMapContact(7, "Rowan"), source = "manual")), now + 900_000))
        assertEquals(mapOf(5L to PersonPresence.Live),
            resolvePersonPresence(emptyList(), emptyList(), listOf(finder, finder.copy(personId = 6)), now))
    }

    @Test
    fun offlineFamilyDeviceSuppliesOneCanonicalLivePresenceUntilItsReportExpires() {
        val report = 1_000_000L
        val now = report + 600_000L
        val family = FinderDeviceSummary("fixture-account", "applefindmy", "fixture-device", "Tablet",
            status = "offline", source = "provider", relationship = "family_shared", personId = 8, conversationId = 24,
            mapContact = FinderMapContact(8, "Alice"),
            location = FinderLocation(45.1, -75.0, current = true, observedAt = report, receivedAt = now))
        val visible = listOf(family, family.copy(deviceId = "second-device", conversationId = 25),
            family.copy(personId = 9), family.copy(personId = 10, mapContact = null))
        assertEquals(mapOf(8L to PersonPresence.Live), resolvePersonPresence(emptyList(), emptyList(), visible, now))
        val scoped = ScopedPersonPresence("fixture-profile", emptyList(), LiveMapRead(emptyList()), FinderDevicesState(visible),
            now, mapOf(8L to PersonPresence.Live), {}, ForegroundSelfPresence())
        assertEquals(listOf(OnlineContact(8, "Alice", locationOnly = true)), scoped.shortcutPeople())
        assertTrue(family.contactMapMarker(now)?.observationLive == true)
        val expire = report + 900_000L
        assertFalse(checkNotNull(family.contactMapMarker(expire)).observationLive)
        assertEquals(emptyMap(), resolvePersonPresence(emptyList(), emptyList(), visible, expire))
    }

    @Test
    fun shortcutsReuseOnlyCurrentContactObservationsAndPreferRealOnlineAccounts() {
        val now = 1_500_000L
        val live = listOf(
            LivePosition(personId = 2, name = "Alice", lat = 45.0, lng = -75.0, updatedTs = now - 1),
            LivePosition(personId = 3, name = "Ren", lat = 45.0, lng = -75.0, updatedTs = now - 1),
        )
        val watch = FinderDeviceSummary(accountId = "fixture", provider = "applefindmy", deviceId = "watch",
            name = "Watch", personId = 4, conversationId = 10, mapContact = FinderMapContact(4, "Jo"),
            source = "provider", lastSeenAt = now - 1, location = FinderLocation(45.1, -75.0, current = true))
        val online = listOf(OnlineContact(1, nearbyOnly = true), OnlineContact(2, nearbyOnly = true),
            OnlineContact(3, name = "Ren", networks = listOf("discord")))
        val finder = listOf(watch, watch.copy(personId = 5, deviceId = "other"), watch.copy(
            personId = 6, conversationId = 12, mapContact = FinderMapContact(6, "Jamie"),
            location = watch.location?.copy(observedAt = now - 900_000L, receivedAt = now),
        ))
        val scoped = ScopedPersonPresence("fixture", online, LiveMapRead(live), FinderDevicesState(devices = finder), now,
            mapOf(7L to PersonPresence.SelfLive), {}, ForegroundSelfPresence())
        assertEquals(listOf(online.last(), OnlineContact(2, "Alice", locationOnly = true),
            OnlineContact(4, "Jo", locationOnly = true)), scoped.shortcutPeople())
    }

    @Test
    fun separateReportedPointsSurviveWithoutAHomeAndSelfReplacesOnlyItsOwnColocatedAlias() {
        val self = GraphMapPerson(1, "My profile", lat = 45.0, lon = -75.0, markerId = "self", selfFix = true)
        val ordinary = self.copy(markerId = "home", selfFix = false)
        val live = self.copy(id = 2, name = "Alice", markerId = "live", liveShare = true, selfFix = false)
        val finder = live.copy(markerId = "finder", lon = -75.02, observationId = 22, observationLive = true, liveShare = false)
        val markers = distinctWorldMapPeople(listOf(self, ordinary, live, finder).associateBy { it.stableKey }, exact = false)
        assertEquals(setOf("self", "live", "finder"), markers.keys)
        assertTrue(markers.values.all { it.protectedPosition })
        assertFalse(ordinary.protectedPosition)
        assertEquals("My live location", self.mapPresenceLabel())
        assertTrue(separateMapCapture(listOf(self), hasStatus = false))
        assertNull(mapAIViewport(GeoCamera(self.lat, self.lon, 13), devicePositionVisible = true, protectedViewport = true))
    }
}
