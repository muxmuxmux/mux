package io.most.app

internal enum class TakeoutDiagnosticMode(val label: String) {
    Setup("Set up scheduled export"),
    Download("Download export"),
}

internal enum class TakeoutDiagnosticNavigationStage(val label: String) {
    Started("Started"), Committed("Committed"), Finished("Finished"), HistoryUpdated("History updated"),
}

internal enum class TakeoutDiagnosticPage(val label: String) {
    GoogleAccount("Google Account"), Takeout("Takeout"), Download("Download"), Other("Other"),
}

internal enum class TakeoutDiagnosticLifecycle(val label: String) {
    Resumed("Resumed"), Paused("Paused"), WindowFocused("Window focused"), WindowUnfocused("Window lost focus"),
}

internal enum class TakeoutDiagnosticPhase(val label: String) {
    Loading("Loading"),
    WaitingForVerification("Waiting for Google verification"),
    VerifyingAccount("Verifying Takeout account"),
    ConfirmingAccount("Waiting for account confirmation"),
    RequestingExport("Requesting export"),
    WaitingForDownload("Waiting for download"),
    VerifyingDownload("Verifying download"),
    HandingOver("Handing parts to Mux"),
    ReadyToClose("Ready to close"),
    Manual("Manual steps"),
    Error("Error"),
}

internal enum class TakeoutDiagnosticRecovery(val label: String) {
    ContinueRequested("Continue requested"),
    ExternalBrowserRequested("External browser requested"),
    FilePickerRequested("File picker requested"),
    PickAnotherRequested("Pick another account requested"),
    CancelRequested("Cancel requested"),
}

internal enum class TakeoutDiagnosticError(val label: String) {
    ProviderBrowserRefused("Google refused embedded browser"),
    MainFrameLoadFailed("Page load failed"),
    AccountNotVerified("Takeout account could not be verified"),
    AccountChanged("The active Takeout account changed"),
    CoreStatusUnavailable("Import status unavailable"),
    PartHandoffFailed("Part handoff failed"),
    NoResponse("No provider response"),
}

internal sealed interface TakeoutDiagnosticEvent {
    data class Navigation(val stage: TakeoutDiagnosticNavigationStage, val page: TakeoutDiagnosticPage) :
        TakeoutDiagnosticEvent
    data class Lifecycle(val state: TakeoutDiagnosticLifecycle) : TakeoutDiagnosticEvent
    data class Phase(val phase: TakeoutDiagnosticPhase) : TakeoutDiagnosticEvent
    data class Progress(val handed: Int, val total: Int, val completed: Int) : TakeoutDiagnosticEvent
    data class Recovery(val action: TakeoutDiagnosticRecovery) : TakeoutDiagnosticEvent
    data class Error(val reason: TakeoutDiagnosticError) : TakeoutDiagnosticEvent
}

/** Activity-local report. Its event types cannot carry provider content or identifiers. */
internal class TakeoutBrowserDiagnostics(
    private val mode: TakeoutDiagnosticMode,
    private val elapsedMillis: () -> Long = { System.nanoTime() / 1_000_000L },
) {
    private data class Entry(val millis: Long, val event: TakeoutDiagnosticEvent)

    private val openedAt = elapsedMillis()
    private val entries = ArrayDeque<Entry>()
    private var page: TakeoutDiagnosticEvent.Navigation? = null
    private var resumed: Boolean? = null
    private var focused: Boolean? = null
    private var phase: TakeoutDiagnosticPhase? = null
    private var progress: TakeoutDiagnosticEvent.Progress? = null
    private var lastRecovery: TakeoutDiagnosticRecovery? = null
    private var lastError: TakeoutDiagnosticError? = null

    @Synchronized
    fun record(event: TakeoutDiagnosticEvent) {
        when (event) {
            is TakeoutDiagnosticEvent.Navigation -> page = event
            is TakeoutDiagnosticEvent.Lifecycle -> when (event.state) {
                TakeoutDiagnosticLifecycle.Resumed -> resumed = true
                TakeoutDiagnosticLifecycle.Paused -> {
                    resumed = false
                    focused = null
                }
                TakeoutDiagnosticLifecycle.WindowFocused -> focused = true
                TakeoutDiagnosticLifecycle.WindowUnfocused -> focused = false
            }
            is TakeoutDiagnosticEvent.Phase -> {
                if (phase == event.phase) return
                phase = event.phase
            }
            is TakeoutDiagnosticEvent.Progress -> {
                if (progress == event) return
                progress = event
            }
            is TakeoutDiagnosticEvent.Recovery -> lastRecovery = event.action
            is TakeoutDiagnosticEvent.Error -> lastError = event.reason
        }
        if (entries.lastOrNull()?.event == event) return
        if (entries.size == 24) entries.removeFirst()
        entries.addLast(Entry((elapsedMillis() - openedAt).coerceAtLeast(0), event))
    }

    @Synchronized
    fun snapshot(): String = buildString {
        appendLine("Google Photos export diagnostics")
        appendLine("Mode: ${mode.label}")
        phase?.let { appendLine("Step: ${it.label}") }
        page?.let { appendLine("Last page event: ${it.description()}") }
        resumed?.let { appendLine(if (it) "Activity: Resumed" else "Activity: Paused") }
        focused?.let { appendLine(if (it) "Window: Focused" else "Window: Unfocused") }
        progress?.let { appendLine(it.description()) }
        lastRecovery?.let { appendLine("Last recovery: ${it.label}") }
        lastError?.let { appendLine("Last error: ${it.label}") }
        if (entries.isNotEmpty()) {
            appendLine("Recent events")
            for ((millis, event) in entries) appendLine("+${millis} ms · ${event.description()}")
        }
    }.trimEnd()
}

private fun TakeoutDiagnosticEvent.description(): String = when (this) {
    is TakeoutDiagnosticEvent.Navigation -> "${stage.label} · ${page.label}"
    is TakeoutDiagnosticEvent.Lifecycle -> state.label
    is TakeoutDiagnosticEvent.Phase -> phase.label
    is TakeoutDiagnosticEvent.Progress -> {
        val count = if (total > 0) "${handed.coerceAtLeast(0)} of $total" else "${handed.coerceAtLeast(0)}"
        "Parts: $count handed over · ${completed.coerceAtLeast(0)} imported"
    }
    is TakeoutDiagnosticEvent.Recovery -> action.label
    is TakeoutDiagnosticEvent.Error -> reason.label
}
