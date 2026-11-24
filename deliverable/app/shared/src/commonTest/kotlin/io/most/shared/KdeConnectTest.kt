package io.most.shared

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** KDE Connect in the app (kdeconnect.md): branding, the state the core pushes, devices and pairing. */
class KdeConnectTest {
    private val laptop = KdeDevice(id = "0123456789abcdef0123456789abcdef", name = "Laptop", type = "laptop")

    @Test
    fun branding() {
        assertEquals("KDE Connect", networkLabel("kdeconnect"))
        assertEquals(Glyphs.KdeConnect, networkGlyph("kdeconnect"))
        assertNotNull(networkColours("kdeconnect"))
    }

    @Test
    fun stateEvent() {
        val evt = Json.parseToJsonElement(
            """{"type":"kdeconnect.state","state":{"enabled":true,"mode":"always","name":"most","device_id":"d","running":true,
              "addresses":["192.0.2.10"],"devices":[{"id":"x","name":"Laptop","type":"laptop","reachable":true,"paired":false,
              "state":"requested_by_peer","verification_key":"1A2B3C4D","fingerprint":"ff"}]}}""",
        ).jsonObject
        val st = kdeconnectStateOf(evt)!!
        assertEquals("always", st.mode)
        assertEquals(listOf("192.0.2.10"), st.addresses)
        assertEquals("1A2B3C4D", st.devices.single().verification_key)
        assertNull(kdeconnectStateOf(Json.parseToJsonElement("""{"type":"bitchat.state"}""").jsonObject))
    }

    @Test
    fun deviceRows() {
        val nearby = laptop.copy(reachable = true)
        assertEquals("Not paired", kdeDeviceLabel(nearby))
        assertEquals(listOf("pair"), kdeDeviceActions(nearby))

        val asking = nearby.copy(state = "requested_by_peer", verification_key = "1A2B3C4D")
        assertEquals("Wants to pair", kdeDeviceLabel(asking))
        assertEquals(listOf("accept", "reject"), kdeDeviceActions(asking))
        assertEquals(listOf("Pair", "Reject"), kdeDeviceActions(asking).map(::kdeActionLabel))

        val waiting = nearby.copy(state = "requested", verification_key = "1A2B3C4D")
        assertEquals("Waiting for Laptop…", kdeDeviceLabel(waiting))
        assertEquals(listOf("Cancel"), kdeDeviceActions(waiting).map(::kdeActionLabel))

        val connected = nearby.copy(paired = true, state = "paired")
        assertEquals("Connected", kdeDeviceLabel(connected))
        assertEquals(listOf("ping", "unpair"), kdeDeviceActions(connected))

        val away = connected.copy(reachable = false)
        assertEquals("Not connected", kdeDeviceLabel(away))
        assertEquals(listOf("unpair"), kdeDeviceActions(away))
    }

    @Test
    fun pairPrompt() {
        val asking = laptop.copy(reachable = true, state = "requested_by_peer", verification_key = "1A2B3C4D")
        val (title, text) = kdePairPrompt(asking)
        assertEquals("Pair with Laptop?", title)
        assertTrue("1A2B3C4D" in text)

        val st = KdeConnectStatus(devices = listOf(laptop.copy(paired = true, state = "paired"), asking))
        assertEquals(asking, pendingPairRequest(st, emptySet()))
        assertNull(pendingPairRequest(st, setOf(asking.id)), "a dismissed request stays closed")
        assertNull(pendingPairRequest(st.copy(devices = listOf(asking.copy(verification_key = ""))), emptySet()))
        assertNull(pendingPairRequest(null, emptySet()))
    }
}
