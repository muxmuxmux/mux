package io.most.shared

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class DeviceSyncSettingsTest {
    @Test
    fun settingsFindsDevicePairingOnBothPlatforms() {
        assertEquals(Screen.SettingsPage(SettingsSection.DeviceSync), settingsRouteScreen("device-sync"))
        assertEquals(SettingsSection.DeviceSync.target, searchSettings("pair devices").first().destination())
    }

    @Test
    fun receivingAndSendingHistoryShowIndependentProgress() = runTest {
        val core = TestCore()
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()
        assertEquals("Waiting for sync", deviceSyncProgressLabel(session.status?.peers?.single()?.receivingHistory))

        core.peer = """{"id":"fake-peer","name":"My Mac","connected":true,
            "last_sync":100,"receiving_history":"preparing","sending_history":"caught_up"}"""
        core.events.emit(buildJsonObject { put("type", "devicesync.changed") })
        runCurrent()
        val peer = assertNotNull(session.status).peers.single()
        assertTrue(peer.connected)
        assertEquals(100L, peer.lastSync)
        assertEquals("Preparing history", deviceSyncProgressLabel(peer.receivingHistory))
        assertEquals("Caught up at last check", deviceSyncProgressLabel(peer.sendingHistory))
        assertEquals("Progress unavailable", deviceSyncProgressLabel("unknown"))
    }

    @Test
    fun backgroundProcessingRendersAggregateStatusFromDeviceSync() = runTest {
        val core = TestCore().also {
            it.peer = """{"id":"fake-peer","name":"Fixture phone","connected":true,
                "purpose":"history_and_messages","background_processing":"offloaded"}"""
        }
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()
        assertEquals("Offloaded to Fixture phone", backgroundProcessingLabel(assertNotNull(session.status).peers.single()))
        assertEquals(listOf("devicesync.status"), core.calls.map { it.first })

        core.peer = """{"id":"fake-peer","name":"Fixture phone","connected":false,
            "purpose":"history_and_messages","background_processing":"offloaded_disconnected"}"""
        core.events.emit(buildJsonObject { put("type", "devicesync.changed") })
        runCurrent()
        assertEquals("Offloaded to Fixture phone, waiting for it to connect",
            backgroundProcessingLabel(assertNotNull(session.status).peers.single()))
        assertTrue(core.calls.all { it.first == "devicesync.status" })
    }

    @Test
    fun oneDeviceInvitationCreatesAndConfirmsBothGrants() = runTest {
        val core = TestCore().also { it.previewPurpose = CombinedPurpose }
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()

        assertEquals("Pair a device", deviceSyncPairingTitle(false))
        assertEquals("Pair another device", deviceSyncPairingTitle(true))
        session.createInvitation("Test Mac", "")
        runCurrent()
        assertEquals(CombinedPurpose, assertNotNull(session.invitation).purpose)
        assertEquals(buildJsonObject {
            put("name", "Test Mac")
            put("purpose", CombinedPurpose)
        }, core.calls.single { it.first == "devicesync.invite" }.second)
        session.cancelInvitation()
        runCurrent()

        session.previewInvitation("combined-fixture", "Test phone", "")
        runCurrent()
        val reviewed = assertNotNull(session.review)
        assertEquals(CombinedPurpose, reviewed.preview.purpose)
        assertEquals("History sync and messages", deviceSyncPurposeLabel(reviewed.preview.purpose))
        val explanation = deviceSyncInvitationExplanation(reviewed.preview.purpose)
        assertTrue(explanation.contains("eligible account history"))
        assertTrue(explanation.contains("Global Matters"))
        assertTrue(explanation.contains("direct Mux messages"))
        assertTrue(core.calls.none { it.first == "devicesync.pair" })

        session.confirmPairing(reviewed)
        runCurrent()
        assertEquals(buildJsonObject {
            put("invite", "combined-fixture")
            put("name", "Test phone")
            put("purpose", CombinedPurpose)
        }, core.calls.single { it.first == "devicesync.pair" }.second)
    }

    @Test
    fun oldMessagesOnlyInvitationRetainsItsReviewAndConfirmedScope() = runTest {
        val core = TestCore().also { it.previewPurpose = MessagesOnlyPurpose }
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()

        session.previewInvitation("old-message-fixture", "Test phone", "")
        runCurrent()
        val reviewed = assertNotNull(session.review)
        assertEquals("Messages only", deviceSyncPurposeLabel(reviewed.preview.purpose))
        val explanation = deviceSyncInvitationExplanation(reviewed.preview.purpose)
        assertFalse(explanation.contains("history"))
        assertFalse(explanation.contains("Follow-ups"))
        session.confirmPairing(reviewed)
        runCurrent()
        assertEquals(buildJsonObject {
            put("invite", "old-message-fixture")
            put("name", "Test phone")
            put("purpose", MessagesOnlyPurpose)
        }, core.calls.single { it.first == "devicesync.pair" }.second)
    }

    @Test
    fun reviewedInvitationBindsTheExactCodeAndDeviceBeforePairing() = runTest {
        val core = TestCore()
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()

        session.previewInvitation(" fake-invitation ", " My phone ", " ")
        runCurrent()
        assertEquals(0, core.calls.count { it.first == "devicesync.pair" })
        val reviewed = assertNotNull(session.review)
        assertEquals("My Mac", reviewed.preview.name)
        assertEquals("abcd", reviewed.preview.fingerprint)

        session.cancelReview()
        session.confirmPairing(reviewed)
        runCurrent()
        assertEquals(0, core.calls.count { it.first == "devicesync.pair" })

        session.previewInvitation("fake-invitation", "My phone", "192.168.1.10")
        runCurrent()
        session.confirmPairing(assertNotNull(session.review))
        runCurrent()
        assertNull(session.review)
        assertEquals("Devices paired.", session.note)
        assertEquals(buildJsonObject {
            put("invite", "fake-invitation")
            put("name", "My phone")
            put("address", "192.168.1.10")
        }, core.calls.single { it.first == "devicesync.pair" }.second)
    }

    @Test
    fun onlyCurrentPeerCanSyncOrUnpairAndInvitationCanBeRevoked() = runTest {
        val core = TestCore()
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()

        session.createInvitation("My Mac", "")
        runCurrent()
        assertEquals("new-invitation", session.invitation?.invite)
        assertEquals(buildJsonObject {
            put("name", "My Mac")
            put("purpose", CombinedPurpose)
        }, core.calls.single { it.first == "devicesync.invite" }.second)
        session.cancelInvitation()
        runCurrent()
        assertNull(session.invitation)
        assertEquals(1, core.calls.count { it.first == "devicesync.cancel_invite" })

        val peer = assertNotNull(session.status).peers.single()
        assertFalse(peer.connected)
        session.sync(peer)
        runCurrent()
        session.unpair(peer)
        runCurrent()
        session.sync(peer)
        runCurrent()
        assertTrue(assertNotNull(session.status).peers.isEmpty())
        val peerParam = buildJsonObject { put("peer_id", "fake-peer") }
        assertEquals(peerParam, core.calls.single { it.first == "devicesync.sync" }.second)
        assertEquals(peerParam, core.calls.single { it.first == "devicesync.unpair" }.second)
    }

    @Test
    fun failedPreviewDoesNotSurfaceCoreTextOrLeaveAReview() = runTest {
        val core = TestCore(rejectPreview = true)
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()
        session.previewInvitation("secret-input", "My phone", "")
        runCurrent()
        assertNull(session.review)
        assertFalse(assertNotNull(session.error).contains("secret-input"))
        assertEquals(0, core.calls.count { it.first == "devicesync.pair" })
    }

    @Test
    fun oneUseInvitationDisappearsWhenCoreReportsItConsumed() = runTest {
        val core = TestCore()
        val session = DeviceSyncSession(Api(core), backgroundScope, nowSeconds = { 100 })
        backgroundScope.launch { session.observe() }
        runCurrent()

        session.createInvitation("My Mac", "")
        runCurrent()
        assertNotNull(session.invitation)

        core.inviteActive = false
        core.events.emit(buildJsonObject { put("type", "devicesync.changed") })
        runCurrent()
        assertNull(session.invitation)
    }

    @Test
    fun peerAccountAppearsInItsProvidersCategoryAndKeepsLocalSetup() {
        val peer = Account("fake-account", network = MacMessagesNetwork, state = "DISCONNECTED",
            peerDeviceId = "fake-device", peerDeviceName = "My Mac")
        assertTrue(peer.isPeerOnly)
        assertEquals("From My Mac", peer.peerSourceLabel())
        assertEquals("Device disconnected", peer.peerConnectionLabel())
        assertEquals(listOf(peer), accountsLayout(listOf(peer)).groups[AccountGroup.Chats])
        val accounts = accountsWithNativeSetup(listOf(peer), mapOf(MacMessagesNetwork to "stopped"))
        assertTrue(accounts.any { it.id == setupAccountId(MacMessagesNetwork) && !it.isPeerOnly })
    }

    private class TestCore(private val rejectPreview: Boolean = false) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 1)
        val calls = mutableListOf<Pair<String, JsonObject>>()
        private var paired = true
        var inviteActive = false
        var peer = """{"id":"fake-peer","name":"My Mac","connected":false}"""
        var previewPurpose = ""

        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method to params
            return when (method) {
                "devicesync.status" -> MostJson.parseToJsonElement(
                    """{"enabled":true,"invite_active":$inviteActive,"peers":${if (paired) "[$peer]" else "[]"}}""")
                "devicesync.invite" -> {
                    inviteActive = true
                    MostJson.parseToJsonElement(
                        """{"invite":"new-invitation","fingerprint":"abcd","expires_at":300,"purpose":"$CombinedPurpose"}""")
                }
                "devicesync.preview" -> {
                    if (rejectPreview) throw CoreError("invalid secret-input")
                    MostJson.parseToJsonElement(
                        """{"name":"My Mac","fingerprint":"abcd","expires_at":300,"purpose":"$previewPurpose"}""")
                }
                "devicesync.pair" -> MostJson.parseToJsonElement("""{"peer":$peer}""")
                "devicesync.unpair" -> { paired = false; ok() }
                "devicesync.cancel_invite" -> { inviteActive = false; ok() }
                "devicesync.sync" -> ok()
                else -> error("Unexpected Core call: $method")
            }
        }

        private fun ok() = buildJsonObject { put("ok", true) }

    }
}
