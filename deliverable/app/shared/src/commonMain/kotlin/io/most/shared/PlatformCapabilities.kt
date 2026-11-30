package io.most.shared

internal data class PlatformCapabilities(
    val macSystemSources: Boolean = false,
    val deviceSources: Boolean = true,
    val htmlMail: Boolean = true,
    val resizableRail: Boolean = false,
    val linkableNetworks: Set<String>? = null,
)

internal expect val platformCapabilities: PlatformCapabilities
