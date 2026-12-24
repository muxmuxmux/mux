package io.most.app

import io.most.shared.AccountExportGuide

/** Only a verified activation extends the phase window. DOM mutations do not renew the operation. */
internal class ProviderExportPhaseWait(
    startedAt: Long,
    private val phaseTimeoutMs: Long = 25_000L,
    private val requestTimeoutMs: Long = 180_000L,
) {
    private var phaseDeadline = startedAt + phaseTimeoutMs
    private val requestDeadline = startedAt + requestTimeoutMs
    private var promptStarted: Long? = null

    fun activated(now: Long) {
        phaseDeadline = now + phaseTimeoutMs
    }

    fun observeProviderPrompt(now: Long, present: Boolean) {
        val started = promptStarted
        if (present && started == null && now < phaseDeadline) promptStarted = now
        if (!present && started != null) {
            phaseDeadline += now - started
            promptStarted = null
        }
    }

    fun expired(now: Long): Boolean =
        now >= requestDeadline || promptStarted == null && now >= phaseDeadline
}

internal fun providerExportWaitingText(
    guide: AccountExportGuide,
    stage: ProviderExportDetectorStage,
): String {
    val what = when (stage) {
        ProviderExportDetectorStage.Account -> "verify the linked account"
        ProviderExportDetectorStage.Profile -> "show the linked profile"
        ProviderExportDetectorStage.Format -> "show the archive format"
        ProviderExportDetectorStage.Dates -> "show the date range"
        ProviderExportDetectorStage.Information -> "show the export information"
        ProviderExportDetectorStage.Review -> "show the final request"
        ProviderExportDetectorStage.Receipt -> "confirm the request"
        ProviderExportDetectorStage.Destination -> "show export options"
        ProviderExportDetectorStage.Create -> "show the export form"
        else -> "show the next export step"
    }
    return "Waiting for ${guide.provider} to $what…"
}
