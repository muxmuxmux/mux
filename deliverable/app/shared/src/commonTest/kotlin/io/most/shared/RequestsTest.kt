package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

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
