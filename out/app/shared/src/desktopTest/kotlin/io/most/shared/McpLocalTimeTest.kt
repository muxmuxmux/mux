package io.most.shared

import java.util.TimeZone
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals

class McpLocalTimeTest {
    private val zone = TimeZone.getDefault()

    @BeforeTest
    fun useTokyo() { TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo")) }

    @AfterTest
    fun reset() { TimeZone.setDefault(zone) }

    @Test
    fun coreTimesShowInTheDevicesZone() {
        assertEquals("2026-12-02 01:05:09", mcpLocalTime("2026-12-01T16:05:09Z"))
        assertEquals("2026-12-02 01:05:09", mcpLocalTime("2026-12-01T11:05:09.123456789-05:00"))
        assertEquals("Last used 2026-12-02", mcpClientSubtitle(McpClient("1", lastUsed = "2026-12-01T16:05:09Z")))
        assertEquals("", mcpLocalTime(""))
        assertEquals("not a time", mcpLocalTime("not a time"))
    }
}
