package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

// Google Photos on the Accounts page and the guided export setup (google-photos.md "On the Accounts
// page", "Guided export setup").

/** The account's ID and network. */
const val GPhotosAccountId = "gphotos:takeout"
const val GPhotosNetwork = "gphotos"

/** Takeout's start page for a new export. */
const val TakeoutStartUrl = "https://takeout.google.com/?pli=1"

/** The steps on Google's page, in order, as the guide strip lists them. */
val TakeoutSetupSteps = listOf(
    "Tap Deselect all.",
    "Select only Google Photos, with All photo albums included.",
    "Tap Next step.",
    "Destination: Send download link via email.",
    "Frequency: Export every 2 months for 1 year.",
    "File type: .tgz. Size: 50 GB.",
    "Tap Create export.",
)

suspend fun Api.gphotosAdd() { client.call("gphotos.add") }

/** The guide for asking Takeout for a scheduled Google Photos export: what is read, Google's page, then done. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GPhotosSetupSheet(api: Api, onDismiss: () -> Unit) {
    var step by remember { mutableStateOf(1) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp).verticalScroll(rememberScrollState())) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                NetworkIcon(GPhotosNetwork, 24)
                Spacer(Modifier.width(10.dp))
                Text("Google Photos", style = MaterialTheme.typography.titleLarge)
            }
            Spacer(Modifier.width(8.dp))
            when (step) {
                1 -> {
                    Text("most reads your Google Photos from Takeout exports: the names you gave people, where and when each photo " +
                        "was taken. Never the photo files themselves, and nothing is uploaded.", style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(vertical = 8.dp))
                    Text("Next, Google's Takeout page opens. Pick the Google account that holds your photos.",
                        style = MaterialTheme.typography.bodyMedium)
                    Text("Then, on Google's page:", style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))
                    for ((i, s) in TakeoutSetupSteps.withIndex()) Text("${i + 1}. $s", style = MaterialTheme.typography.bodySmall)
                    Row(Modifier.padding(top = 12.dp)) {
                        TextButton(onClick = onDismiss) { Text("Cancel") }
                        Button(enabled = GPhotosHook.openSetup != null, onClick = {
                            scope.launch {
                                try {
                                    api.gphotosAdd()
                                    GPhotosHook.openSetup?.invoke()
                                    step = 3
                                } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                            }
                        }) { Text("Open Takeout") }
                    }
                }
                else -> {
                    Text("Done. Google will email you when the export is ready (it can take hours or days). most spots the email " +
                        "and shows Download in most in it and in Settings → People & contacts → Google Photos.",
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(vertical = 8.dp))
                    Button(onClick = onDismiss) { Text("Close") }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        }
    }
}
