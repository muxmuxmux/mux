package io.most.shared

internal actual val platformCapabilities = PlatformCapabilities(
    deviceSources = false,
    htmlMail = false,
    resizableRail = true,
    linkableNetworks = setOf("imap", "telegram"),
)
