package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class TranslateSendSheetOffscreenTest {
    @AfterTest
    fun reset() {
        LanguageTools.translation = NoTranslationEngine
    }

    @Test
    fun aDetectedSourceTranslatesOnceAndSendStaysOffWhileASendRuns() = runTest {
        val tr = FakeTranslation()
        tr.installed += tr.languages
        LanguageTools.translation = tr
        val core = FakeCore()
        core.prefs[7] = mutableMapOf(TranslatePrefs.SEND_LAST to "en")
        val api = Api(core)
        val st = ItemTextState(api, CoroutineScope(StandardTestDispatcher(testScheduler)))
        st.loadConversation(7); advanceUntilIdle()
        val sends = mutableListOf<String>()
        val answer = CompletableDeferred<Unit>()
        val ctl = TranslateSend(st, api, 7, { "Ahoj Bob" }, {}, { text -> sends += text; answer.await(); null })
        ctl.open = true
        probePage({ ctl.Sheet() }) {
            awaitText("[sk→en] Ahoj Bob")
            settle()
            assertEquals(1, tr.translations.size, "filling in the detected source is not a new choice")
            assertTrue(shows("Slovak"), "the detected source shows")

            click("Send")
            assertEquals(listOf("[sk→en] Ahoj Bob"), sends)
            // Another target translates again while the send still waits for its answer.
            click("English")
            click("Czech")
            await("the second translation") { tr.translations.size == 2 }
            settle()
            assertFalse(enabled("Send"), "a send that is under way is not offered again")

            answer.complete(Unit)
            await("the sheet to close") { !ctl.open }
            assertEquals(1, sends.size)
        }
    }
}
