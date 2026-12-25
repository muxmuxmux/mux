package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PendingDeviceReportTest {
    @Test fun aWakeSurvivesALaterReportThatDoesNotWake() {
        val report = PendingDeviceReport()
        report.put("network", wake = true)
        report.put("network_lost", wake = false)
        assertEquals("network_lost" to true, report.take())
    }

    @Test fun aReportThatArrivesWhileTheLastOneIsSentIsKept() {
        val report = PendingDeviceReport()
        report.put("screen_off", wake = false)
        assertEquals("screen_off" to false, report.take())
        report.put("idle_exit", wake = true)
        report.put("battery", wake = false)
        assertEquals("battery" to true, report.take())
    }

    @Test fun aSentReportIsNotSentAgain() {
        val report = PendingDeviceReport()
        report.put("screen_on", wake = true)
        report.take()
        assertNull(report.take())
        report.put("unlock", wake = false)
        assertEquals("unlock" to false, report.take())
    }
}
