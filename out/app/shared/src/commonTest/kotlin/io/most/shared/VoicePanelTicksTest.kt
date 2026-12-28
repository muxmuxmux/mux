package io.most.shared

import androidx.compose.runtime.snapshots.Snapshot
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class VoicePanelTicksTest {
    @Test
    fun theRecorderIsReadOnlyWhileRecordingAndNothingWakesWhilePaused() = runTest {
        val recorder = FakeVoiceRecorder()
        val media = MediaFeatures(kinds = mapOf("voice" to MediaKind(mapOf("audio/ogg" to 2), maxDurationS = 60)))
        val session = VoiceSession(recorder, voiceSendability(media), voiceMaxDurationMs(media), FakeTranscriber(ready = false), this)
        session.start()
        val ticks = launch { runVoicePanelTicks(session) }
        recorder.feed(1.0)
        advanceTimeBy(150)
        runCurrent()
        assertEquals(1_000L, session.elapsedMs)

        session.pause()
        advanceTimeBy(500)
        runCurrent()
        var reads = 0
        Snapshot.observe(readObserver = { reads++ }) {
            advanceTimeBy(60_000)
            runCurrent()
        }
        assertEquals(0, reads, "a paused panel does no work")

        session.resume()
        Snapshot.sendApplyNotifications()
        recorder.feed(1.0)
        advanceTimeBy(150)
        runCurrent()
        assertEquals(2_000L, session.elapsedMs, "ticking goes on after Resume")

        session.close()
        advanceTimeBy(150)
        runCurrent()
        assertTrue(ticks.isCompleted)
    }
}
