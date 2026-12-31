package io.most.shared

import androidx.compose.ui.input.pointer.PointerIcon

internal data class PlatformCapabilities(
    val macSystemSources: Boolean = false,
    val deviceSources: Boolean = true,
    val htmlMail: Boolean = true,
    val resizableRail: Boolean = false,
    val linkableNetworks: Set<String>? = null,
    /** The hub's Dial pad button (views.md "Hub buttons"): absent where nothing can dial. */
    val dialPad: Boolean = true,
    /** A Refresh button in the hub's top bar, where pull-to-refresh is not a gesture. */
    val refreshButton: Boolean = false,
    val inPaneEmailReader: Boolean = false,
    val nativeCodeNotifications: Boolean = false,
    val separateMediaViewerWindow: Boolean = false,
)

internal expect val platformCapabilities: PlatformCapabilities

internal expect val horizontalResizePointer: PointerIcon
