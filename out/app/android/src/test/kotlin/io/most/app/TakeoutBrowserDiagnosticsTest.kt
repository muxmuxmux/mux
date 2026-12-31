package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TakeoutBrowserDiagnosticsTest {
    @Test fun reportsVerificationReturnAndRecoveryInOrder() {
        var millis = 5_000L
        val report = TakeoutBrowserDiagnostics(TakeoutDiagnosticMode.Download) { millis }
        val challenge = TakeoutDiagnosticEvent.Navigation(
            TakeoutDiagnosticNavigationStage.Committed, TakeoutDiagnosticPage.GoogleAccount,
        )
        val takeout = TakeoutDiagnosticEvent.Navigation(
            TakeoutDiagnosticNavigationStage.Finished, TakeoutDiagnosticPage.Takeout,
        )
        val before = listOf(challenge, TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.WaitingForVerification),
            TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.WindowUnfocused),
            TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.Paused))
        for (event in before) {
            report.record(event)
            millis += 1_000
        }
        assertTrue(report.snapshot().contains("Step: Waiting for Google verification"))
        assertTrue(report.snapshot().contains("Activity: Paused"))
        assertFalse(report.snapshot().contains("Window: Unfocused"))

        val after = listOf(
            TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.Resumed),
            TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.WindowFocused),
            TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.ContinueRequested), takeout,
            TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.VerifyingAccount),
            TakeoutDiagnosticEvent.Progress(handed = 1, total = 2, completed = 0),
        )
        for (event in after) {
            report.record(event)
            millis += 1_000
        }
        val text = report.snapshot()
        assertTrue(text.contains("Mode: Download export"))
        assertTrue(text.contains("Step: Verifying Takeout account"))
        assertTrue(text.contains("Last page event: Finished · Takeout"))
        assertTrue(text.contains("Activity: Resumed"))
        assertTrue(text.contains("Window: Focused"))
        assertTrue(text.contains("Parts: 1 of 2 handed over · 0 imported"))
        assertEquals(listOf(
            "+0 ms · Committed · Google Account", "+1000 ms · Waiting for Google verification",
            "+2000 ms · Window lost focus", "+3000 ms · Paused", "+4000 ms · Resumed",
            "+5000 ms · Window focused", "+6000 ms · Continue requested", "+7000 ms · Finished · Takeout",
            "+8000 ms · Verifying Takeout account", "+9000 ms · Parts: 1 of 2 handed over · 0 imported",
        ), text.lines().filter { it.startsWith("+") })
    }

    @Test fun keepsLatest24EventsAndRetainsCurrentStatusSeparately() {
        var millis = 0L
        val report = TakeoutBrowserDiagnostics(TakeoutDiagnosticMode.Setup) { millis++ }
        report.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.RequestingExport))
        repeat(30) {
            val state = if (it % 2 == 0) TakeoutDiagnosticLifecycle.WindowFocused
                else TakeoutDiagnosticLifecycle.WindowUnfocused
            report.record(TakeoutDiagnosticEvent.Lifecycle(state))
        }
        val text = report.snapshot()
        assertTrue(text.contains("Mode: Set up scheduled export"))
        assertTrue(text.contains("Step: Requesting export"))
        assertTrue(text.contains("Window: Unfocused"))
        val history = text.lines().filter { it.startsWith("+") }
        assertEquals(24, history.size)
        assertEquals("+8 ms · Window focused", history.first())
        assertEquals("+31 ms · Window lost focus", history.last())
    }

    @Test fun repeatedPollingDoesNotDisplaceFixedPageAndErrorEvidence() {
        val report = TakeoutBrowserDiagnostics(TakeoutDiagnosticMode.Download) { 0L }
        report.record(TakeoutDiagnosticEvent.Navigation(
            TakeoutDiagnosticNavigationStage.Started, TakeoutDiagnosticPage.Other,
        ))
        repeat(60) {
            report.record(TakeoutDiagnosticEvent.Progress(handed = 0, total = 0, completed = 0))
            report.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.CoreStatusUnavailable))
        }
        report.record(TakeoutDiagnosticEvent.Progress(handed = 1, total = 0, completed = 0))
        val text = report.snapshot()
        assertTrue(text.contains("Last page event: Started · Other"))
        assertTrue(text.contains("Last error: Import status unavailable"))
        assertTrue(text.contains("Parts: 1 handed over · 0 imported"))
        assertEquals(4, text.lines().count { it.startsWith("+") })
        assertFalse(text.contains("https://"))
        assertFalse(text.contains("takeout.google.com"))
    }
}
