package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class DesktopAppBuildInfoTest {
    @Test
    fun packagedDesktopShowsItsVisibleVersion() {
        val build = desktopAppBuildInfo("/Applications/mux.app/Contents/MacOS/mux", "1.2.3")
        assertEquals("1.2.3", build.versionName)
        assertEquals("1.2.3", build.line)
    }

    @Test
    fun developmentLaunchKeepsItsVersionLabel() {
        assertEquals("1.0.0 (build 1)", desktopAppBuildInfo(null, "1.2.3").line)
        assertEquals("1.0.0 (build 1)", desktopAppBuildInfo("/Applications/mux.app/Contents/MacOS/mux", null).line)
    }
}
