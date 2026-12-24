package io.most.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DefaultNetworkChangesTest {
    @Test fun theNetworkTheServiceStartedOnIsNotAChange() {
        val networks = DefaultNetworkChanges<String>()
        assertFalse(networks.available("wifi"))
        assertFalse(networks.available("wifi"))
    }

    @Test fun anotherNetworkIsAChange() {
        val networks = DefaultNetworkChanges<String>()
        networks.available("wifi")
        assertTrue(networks.available("cellular"))
        assertFalse(networks.available("cellular"))
    }

    @Test fun theNetworkComingBackAfterNoneIsAChange() {
        val networks = DefaultNetworkChanges<String>()
        networks.available("wifi")
        networks.lost("wifi")
        assertTrue(networks.available("wifi"))
        assertFalse(networks.available("wifi"))
    }

    @Test fun losingANetworkThatIsNoLongerCurrentKeepsTheCurrentOne() {
        val networks = DefaultNetworkChanges<String>()
        networks.available("wifi")
        networks.available("cellular")
        networks.lost("wifi")
        assertFalse(networks.available("cellular"))
    }
}
