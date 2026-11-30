package io.most.app

import java.net.URI

/** Diagnostic classification only. It never grants navigation or returns any URL component. */
internal enum class ProviderDestinationDiagnostic {
    AboutBlank, About, Blob, Data, Intent, NonHttps, Malformed, HttpsUserInfo, HttpsPort, HttpsOrigin, Allowed,
}

internal fun providerDestinationDiagnostic(url: String, policy: ExportBrowserPolicy): ProviderDestinationDiagnostic {
    val uri = runCatching { URI(url) }.getOrNull() ?: return ProviderDestinationDiagnostic.Malformed
    return when (uri.scheme) {
        "about" -> if (uri.schemeSpecificPart == "blank") ProviderDestinationDiagnostic.AboutBlank else ProviderDestinationDiagnostic.About
        "blob" -> ProviderDestinationDiagnostic.Blob
        "data" -> ProviderDestinationDiagnostic.Data
        "intent" -> ProviderDestinationDiagnostic.Intent
        "https" -> when {
            uri.rawUserInfo != null -> ProviderDestinationDiagnostic.HttpsUserInfo
            uri.port !in setOf(-1, 443) -> ProviderDestinationDiagnostic.HttpsPort
            uri.host == null -> ProviderDestinationDiagnostic.Malformed
            policy.allows(url) -> ProviderDestinationDiagnostic.Allowed
            else -> ProviderDestinationDiagnostic.HttpsOrigin
        }
        null -> ProviderDestinationDiagnostic.Malformed
        else -> ProviderDestinationDiagnostic.NonHttps
    }
}

internal enum class ProviderNavigationDiagnosticScope { Root, Confirmation, Other }

/** Fixed classes only. The rejected URL and provider data never enter this formatter. */
internal fun providerRejectedNavigationDiagnostic(
    scope: ProviderNavigationDiagnosticScope,
    destination: ProviderDestinationDiagnostic,
    hasGesture: Boolean,
    isRedirect: Boolean,
): String = "browser destination rejected scope=${scope.name} class=${destination.name} gesture=$hasGesture redirect=$isRedirect"
