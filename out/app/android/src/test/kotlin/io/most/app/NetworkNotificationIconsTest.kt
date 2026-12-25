package io.most.app

import io.most.shared.MuxAINetwork
import io.most.shared.NetworkSpecs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class NetworkNotificationIconsTest {
    @Test
    fun everyNetworkAndAccountSourceHasASmallIcon() {
        val sources = listOf(
            "androidcontacts", "maccontacts", "qrcontacts", "androidcalendar", "maccalendar",
            "calendarfeed", "gcal", "tracking", "email", "smtp", "emailsig", "marketplace", "fbexport", "igexport",
        )
        for (network in NetworkSpecs.map { it.id } + sources) {
            assertNotEquals(network, R.drawable.ic_net_generic, NotificationIcons.smallIcon(network))
        }
        assertEquals(R.drawable.ic_net_muxai, NotificationIcons.smallIcon(MuxAINetwork))
    }

    @Test
    fun knownSourcesUseTheirNotificationMarks() {
        assertEquals(R.drawable.ic_net_gmail, NotificationIcons.noticeSmallIcon("gmail"))
        assertEquals(R.drawable.ic_net_messenger, NotificationIcons.noticeSmallIcon("fbexport"))
        assertEquals(R.drawable.ic_net_gphotos, NotificationIcons.noticeSmallIcon("gphotos"))
        assertEquals(R.drawable.ic_net_imessage, NotificationIcons.noticeSmallIcon("imessage"))
        assertEquals(R.drawable.ic_net_androidsms, NotificationIcons.noticeSmallIcon("androidsms"))
        assertEquals(R.drawable.ic_net_gcal, NotificationIcons.calendarSmallIcon("gcal"))
        assertEquals(R.drawable.ic_net_calendar, NotificationIcons.calendarSmallIcon("calendarfeed"))
        assertEquals(R.drawable.ic_net_calendar, NotificationIcons.calendarSmallIcon(""))
    }

    @Test
    fun mixedUnknownAndFirstPartySourcesUseTheMuxMark() {
        for (network in listOf("", "unknown-source", MuxAINetwork, "muxchat")) {
            assertEquals(network, R.drawable.ic_notification, NotificationIcons.noticeSmallIcon(network))
        }
        assertEquals("messenger", sharedNotificationSource(listOf("fbexport", "messenger")))
        assertEquals("", sharedNotificationSource(listOf("imap", "pop3")))
        assertEquals("", sharedNotificationSource(listOf("whatsapp", "")))
    }
}
