package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue

@Composable
internal fun ImportsPage(nav: SettingsNav) {
    val photosAccess by GPhotosHook.access.collectAsState()

    SettingsHeader("Photos")
    if (photosAccess == GPhotosAccess.Available) {
        SettingsLinkRow("gphotos", nav, "Set up Takeout, import an archive, or check progress")
    } else {
        SettingsRow("Google Photos", "Takeout import is unavailable on this device")
    }

    StorageBackupHook.importData?.let { open ->
        SettingsHeader("Mux archives")
        SettingsRow("Import mux archive", "Review or restore a mux data archive", onClick = open)
    }
}
