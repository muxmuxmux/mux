package io.most.app

import java.net.URI

/** Diagnostic classification only. It never grants navigation or returns any URL component. */
internal enum class ProviderDestinationDiagnostic {
    AboutBlank, About, Blob, Data, Intent, NonHttps, Malformed, HttpsUserInfo, HttpsPort, HttpsOrigin, Allowed,
}

internal enum class ProviderOriginFamily {
    FacebookAccountsCenter, InstagramAccountsCenter, MetaFbcdn, MetaInstagramCdn, MetaFbsbx, IpAddress, Unknown,
}

internal data class ProviderDestinationLabel(
    val classification: ProviderDestinationDiagnostic,
    val originFamily: ProviderOriginFamily? = null,
)

private val ipv4Host = Regex("(?:[0-9]{1,3}\\.){3}[0-9]{1,3}")

private fun publicOriginFamily(host: String): ProviderOriginFamily {
    val name = host.lowercase()
    fun inFamily(domain: String) = name == domain || name.endsWith(".$domain")
    // Membership in a known public DNS family says nothing about the destination’s purpose.
    return when {
        name == "accountscenter.facebook.com" -> ProviderOriginFamily.FacebookAccountsCenter
        name == "accountscenter.instagram.com" -> ProviderOriginFamily.InstagramAccountsCenter
        inFamily("fbcdn.net") -> ProviderOriginFamily.MetaFbcdn
        inFamily("cdninstagram.com") -> ProviderOriginFamily.MetaInstagramCdn
        inFamily("fbsbx.com") -> ProviderOriginFamily.MetaFbsbx
        name.startsWith('[') || ipv4Host.matches(name) -> ProviderOriginFamily.IpAddress
        else -> ProviderOriginFamily.Unknown
    }
}

internal fun providerDestinationDiagnostic(url: String, policy: ExportBrowserPolicy): ProviderDestinationLabel {
    val uri = runCatching { URI(url) }.getOrNull() ?: return ProviderDestinationLabel(ProviderDestinationDiagnostic.Malformed)
    val host = uri.host
    val classification = when (uri.scheme) {
        "about" -> if (uri.schemeSpecificPart == "blank") ProviderDestinationDiagnostic.AboutBlank else ProviderDestinationDiagnostic.About
        "blob" -> ProviderDestinationDiagnostic.Blob
        "data" -> ProviderDestinationDiagnostic.Data
        "intent" -> ProviderDestinationDiagnostic.Intent
        "https" -> when {
            uri.rawUserInfo != null -> ProviderDestinationDiagnostic.HttpsUserInfo
            uri.port !in setOf(-1, 443) -> ProviderDestinationDiagnostic.HttpsPort
            host == null -> ProviderDestinationDiagnostic.Malformed
            policy.allows(url) -> ProviderDestinationDiagnostic.Allowed
            else -> ProviderDestinationDiagnostic.HttpsOrigin
        }
        null -> ProviderDestinationDiagnostic.Malformed
        else -> ProviderDestinationDiagnostic.NonHttps
    }
    val family = host?.takeIf { classification == ProviderDestinationDiagnostic.HttpsOrigin }?.let(::publicOriginFamily)
    return ProviderDestinationLabel(classification, family)
}

internal enum class ProviderNavigationDiagnosticScope { Root, Confirmation, Other }

/** Fixed classes only. The rejected URL and provider data never enter this formatter. */
internal fun providerRejectedNavigationDiagnostic(
    scope: ProviderNavigationDiagnosticScope,
    destination: ProviderDestinationLabel,
    hasGesture: Boolean,
    isRedirect: Boolean,
): String = "browser destination rejected scope=${scope.name} class=${destination.classification.name} " +
    "gesture=$hasGesture redirect=$isRedirect" + destination.originField()

internal fun providerRejectedFileDestinationDiagnostic(destination: ProviderDestinationLabel): String =
    "file destination rejected class=${destination.classification.name}" + destination.originField()

private fun ProviderDestinationLabel.originField(): String = originFamily?.let { " origin=${it.name}" }.orEmpty()
