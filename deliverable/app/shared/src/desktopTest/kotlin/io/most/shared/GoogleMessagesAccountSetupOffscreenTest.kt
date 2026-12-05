package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class)
class GoogleMessagesAccountSetupOffscreenTest {
    @Test
    fun macWithoutAFlowShowsGuidanceAndNeverDispatchesSignIn() {
        val unavailable = assertNotNull(googleMessagesSetupNote(mac = true, network = null))
        assertTrue(unavailable.contains("unavailable on Mac"))
        val choices = accountSetupChoices(emptyList(), emptySet(), emptySet(), emptySet(), mapOf("gmessages" to unavailable))
        val choice = choices.single()
        assertEquals(unavailable, choice.unavailable)
        assertEquals(0, tap(choice, enabled = true))
        assertNull(googleMessagesSetupNote(mac = false, network = null))
    }

    @Test
    fun markedAvailableFlowDispatchesExactlyOneCallback() {
        val marked = NetworkInfo("gmessages", running = true, flows = listOf(LoginFlow("google")))
        assertNull(googleMessagesSetupNote(mac = true, network = marked))
        val choice = accountSetupChoices(emptyList(), setOf(marked.id), emptySet(), emptySet()).single()
        assertEquals(1, tap(choice, marked.running))
    }

    private fun tap(choice: AccountSetupChoice, enabled: Boolean): Int {
        var calls = 0
        val scene = ImageComposeScene(360, 120, Density(1f)) {
            MaterialTheme { AccountSetupPickerRow(choice, enabled, restoreAccess = false) { calls++ } }
        }
        try {
            scene.render(0).close()
            scene.render(16_000_000).close()
            scene.sendPointerEvent(PointerEventType.Press, Offset(90f, 24f), timeMillis = 24,
                type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
            scene.sendPointerEvent(PointerEventType.Release, Offset(90f, 24f), timeMillis = 36,
                type = PointerType.Mouse, buttons = PointerButtons())
        } finally {
            scene.close()
        }
        return calls
    }
}
