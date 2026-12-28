package io.most.app

import io.most.shared.DeviceConnectivity
import org.junit.Assert.assertEquals
import org.junit.Test

class DeviceConnectivityTest {
    @Test
    fun validatedWifiWinsOverAirplaneMode() {
        assertEquals(DeviceConnectivity.Connected, androidConnectivity(validated = true, airplane = true))
        assertEquals(DeviceConnectivity.AirplaneMode, androidConnectivity(validated = false, airplane = true))
        assertEquals(DeviceConnectivity.NoInternet, androidConnectivity(validated = false, airplane = false))
        assertEquals(DeviceConnectivity.Unknown, androidConnectivity(validated = null, airplane = true))
    }
}
