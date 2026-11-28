package io.most.app

import io.most.shared.AccountExportGuide
import io.most.shared.PageControl
import io.most.shared.PageSnapshot

internal fun exportPolicy(guide: AccountExportGuide): ExportBrowserPolicy = when (guide) {
    AccountExportGuide.LinkedIn -> ExportBrowserPolicy(
        setOf("www.linkedin.com", "linkedin.com"),
        "www.linkedin.com",
        Regex("/mypreferences/(?:[dm]/)?download-my-data/?"),
        "Account:",
    )
    AccountExportGuide.Facebook -> metaExportPolicy("facebook.com")
    AccountExportGuide.Instagram -> metaExportPolicy("instagram.com")
}

private fun metaExportPolicy(domain: String) = ExportBrowserPolicy(
    setOf(domain, "www.$domain", "m.$domain", "accountscenter.$domain"),
    "accountscenter.$domain",
    Regex("/info_and_permissions(?:/.*)?"),
    "Account:",
)

internal data class AccountExportOption(val control: PageControl, val requiredLines: Set<String>)

private fun String.pageLine() = replace(Regex("[\\s\\u00a0]+"), " ").trim()

/** One reversible option on the page the user is reviewing. Submit and Save are never candidates. */
internal fun accountExportOption(guide: AccountExportGuide, accountName: String, page: PageSnapshot): AccountExportOption? {
    if (!exportPolicy(guide).acceptsSetup(page.url)) return null
    val lines = page.text.lineSequence().map { it.pageLine() }.toSet()
    val context: Set<String>
    val labels: Set<String>
    val role: String
    if (guide == AccountExportGuide.LinkedIn) {
        context = setOf("Download your data", "Request archive")
        labels = setOf("Download larger data archive")
        role = "radio"
    } else {
        val name = accountName.pageLine()
        if (name.isEmpty()) return null
        val profile = "$name • ${guide.provider}"
        val heading = listOf("Choose where to export", "Format", "Date range").singleOrNull { it in lines } ?: return null
        context = setOf(profile, heading)
        role = if (heading == "Choose where to export") "button" else "radio"
        labels = when (heading) {
            "Choose where to export" -> setOf("Export to device")
            "Format" -> setOf("JSON", "JSON This format allows you to import your data into another site or app.")
            else -> setOf("All time", "All time May take longer to export")
        }
    }
    if (!lines.containsAll(context)) return null
    val control = page.controls.singleOrNull { !it.disabled && it.role == role && it.label.pageLine() in labels }
        ?: return null
    if (role == "radio" && control.checked != false) return null
    return AccountExportOption(control, context)
}
