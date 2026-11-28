package io.most.shared

internal actual val platformCapabilities = PlatformCapabilities(
    deviceSources = false,
    htmlMail = false,
    linkableNetworks = setOf("imap", "telegram"),
)
