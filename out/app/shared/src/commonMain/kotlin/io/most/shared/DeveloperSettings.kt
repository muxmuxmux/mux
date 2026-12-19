package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

@Composable
internal fun DeveloperSettingsRows(api: Api, nav: SettingsNav) {
    SettingsLinkRow("logs", nav, summary = SettingsSection.Logs.summary)
    SettingsLinkRow("app-health", nav, summary = SettingsSection.Performance.summary)
    val scope = rememberCoroutineScope()
    if (feedbackPlatform == "android") {
        SettingsSwitchRow("Shake to send feedback", "Shake the phone to open a feedback report you can email",
            checked = FeedbackSettings.shake, enabled = !FeedbackSettings.saving,
            onChange = { value -> scope.launch { FeedbackSettings.set(api, value) } })
        if (FeedbackSettings.shake) {
            Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                Text("Shake sensitivity", style = MaterialTheme.typography.bodyLarge)
                Text("How firm a back-and-forth shake opens feedback", style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (level in ShakeSensitivity.entries) {
                        FilterChip(selected = FeedbackSettings.sensitivity == level, enabled = !FeedbackSettings.saving,
                            onClick = { scope.launch { FeedbackSettings.setSensitivity(api, level) } },
                            label = { Text(level.label) })
                    }
                }
            }
        }
    }
}
