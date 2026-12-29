package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Test

class LiveLocationServiceTest {
    @Test fun aShareTheCoreStillRunsOutlivesAFailedUpdate() {
        assertEquals(emptyList<String>(), endedLiveShares(listOf("a", "b"), running = listOf("b", "a")))
    }

    @Test fun aShareTheCoreEndedIsEnded() {
        assertEquals(listOf("a"), endedLiveShares(listOf("a", "b"), running = listOf("b")))
        assertEquals(listOf("a", "b"), endedLiveShares(listOf("a", "b"), running = emptyList()))
    }

    @Test fun noShareIsEndedWhileTheCoreDoesNotAnswer() {
        assertEquals(emptyList<String>(), endedLiveShares(listOf("a"), running = null))
    }
}
