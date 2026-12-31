package io.most.shared

import androidx.compose.ui.input.pointer.PointerIcon

internal actual val platformCapabilities = PlatformCapabilities(
    macSystemSources = true,
    deviceSources = false,
    resizableRail = true,
    dialPad = false,
    refreshButton = true,
    inPaneEmailReader = true,
    separateMediaViewerWindow = true,
)

internal actual val horizontalResizePointer: PointerIcon = PointerIcon(java.awt.Cursor.getPredefinedCursor(java.awt.Cursor.E_RESIZE_CURSOR))
