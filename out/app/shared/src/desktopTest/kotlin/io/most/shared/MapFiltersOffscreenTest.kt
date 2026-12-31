package io.most.shared

import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MapFiltersOffscreenTest {
    @Test
    fun oneButtonOpensThePeriodChoicesAndSelectionClosesIt() = runTest {
        val past = mutableStateOf(false)
        buttonScene({
            MapFiltersMenu(loading = false, active = true) { close ->
                MapFilterMenuItem("Upcoming and recent", !past.value) { past.value = false; close() }
                MapFilterMenuItem("Past", past.value) { past.value = true; close() }
            }
        }) {
            assertTrue(shows("Map filters"))
            assertFalse(shows("Past"))
            press("Map filters")
            frame()
            assertTrue(shows("Upcoming and recent"))
            press("Past")
            assertTrue(past.value)
            frame()
            assertFalse(shows("Past"))
        }
    }
}
