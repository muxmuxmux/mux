package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RequestsTest {
    @Test
    fun groupsByNetworkInRailOrderNewestFirst() {
        val rows = listOf(
            RequestRow("req:1", network = "github", ts = 5),
            RequestRow("conv:2", network = "signal", ts = 1),
            RequestRow("conv:3", network = "messenger", ts = 2),
            RequestRow("conv:4", network = "signal", ts = 9),
            RequestRow("req:5", network = "discord", ts = 3),
        )
        val groups = groupRequests(rows)
        assertEquals(listOf("messenger", "signal", "discord", "github"), groups.map { it.first })
        assertEquals(listOf("conv:4", "conv:2"), groups[1].second.map { it.id })
    }

    @Test
    fun theRequestsFilterReplacesTheThreads() {
        // A filter like Muted, selected by its key, whose rows are the requests rather than threads.
        assertTrue(RequestsChannel.requests)
        assertEquals("Requests", RequestsChannel.label)
        assertFalse(RequestsChannel.matches(Thread("t")))
        assertEquals(HubFilter(), RequestsChannel.apply(HubFilter()))
    }

    @Test
    fun rowsOfferTheirActionsInOrder() {
        val messenger = RequestRow("conv:1", kind = "message", network = "messenger", accept = "Accept", decline = "Delete",
            openUrl = "https://www.messenger.com/t/1", openChat = true)
        assertEquals(listOf("Accept", "Delete", "Open in app", "Open chat"), requestActionLabels(messenger).map { it.first })
        val org = RequestRow("req:2", kind = "org_invite", network = "github", accept = "Accept", openUrl = "https://github.com/orgs/o/invitation")
        assertEquals(listOf("accept", "open_app"), requestActionLabels(org).map { it.second })
        val contact = RequestRow("conv:3", kind = "contact", network = "whatsapp", openUrl = "https://wa.me/15550000000", openChat = true, dismiss = true)
        assertEquals(listOf("Open in app", "Open chat", "Dismiss"), requestActionLabels(contact).map { it.first })
        assertEquals(emptyList<Pair<String, String>>(), requestActionLabels(RequestRow("conv:4", network = "signal")))
    }

    @Test
    fun decodesTheCoreList() {
        val json = """{"requests":[{"id":"conv:7","kind":"message","network":"x","conversation_id":7,"name":"Ada",
            "preview":"hi","ts":10,"accept":"Accept","decline":"Delete","open_chat":true}],"not_in_contacts":[],"count":1,"notify":false}"""
        val l = MostJson.decodeFromString(RequestList.serializer(), json)
        assertEquals(1, l.count)
        assertEquals(false, l.notify)
        assertEquals("Delete", l.requests[0].decline)
        assertEquals(7L, l.requests[0].conversationId)
    }
}
