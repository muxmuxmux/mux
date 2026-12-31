package io.most.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.most.shared.PanelPrimary
import io.most.shared.SetupPanelInput
import io.most.shared.SetupPhase
import io.most.shared.StepState
import io.most.shared.TakeoutPanelInput
import io.most.shared.TakeoutSetupSteps
import io.most.shared.partDetailLine
import io.most.shared.setupPanel
import io.most.shared.setupStepsLeft
import io.most.shared.takeoutCancelPrompt
import io.most.shared.takeoutPanel

/** What the browser knows about the selected Google export. */
internal class TakeoutBrowserState {
    var input by mutableStateOf(TakeoutPanelInput())
        private set
    var metered by mutableStateOf(false)
    var asking by mutableStateOf(false)
    var canContinueSignIn by mutableStateOf(false)
    var downloadWait by mutableStateOf<TakeoutDownloadWait?>(null)
    var setup by mutableStateOf(false)
    var setupInput by mutableStateOf(SetupPanelInput())

    fun update(change: (TakeoutPanelInput) -> TakeoutPanelInput) {
        input = change(input)
    }
}

internal class TakeoutPanelActions(
    val confirm: () -> Unit,
    val pickAnother: () -> Unit,
    val continueInBackground: () -> Unit,
    val stopAll: () -> Unit,
    val keepDownloading: () -> Unit,
    val doItMyself: () -> Unit,
    val continueSignIn: () -> Unit,
)

@Composable
internal fun ColumnScope.TakeoutBrowserPanel(state: TakeoutBrowserState, actions: TakeoutPanelActions) {
    val panel = takeoutPanel(state.input)
    if (panel.notice != null) {
        ProviderBrowserGuide("Google declined sign-in in this browser. Open More to use your browser or import a file you already downloaded.")
    } else if (state.setup) {
        TakeoutSetupFooter(state, actions)
    } else {
        val wait = state.downloadWait.takeUnless { panel.safeToClose }
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
            val step = panel.steps.lastOrNull { it.state == StepState.Active || it.state == StepState.Attention }
                ?: panel.steps.lastOrNull { it.state == StepState.Done }
            val guidance = when (wait) {
                TakeoutDownloadWait.Loading -> "Waiting for Takeout to open the selected export."
                TakeoutDownloadWait.GoogleVerification -> {
                    val part = state.input.passwordPart
                    val partLabel = if (part >= 0) " for part ${part + 1}" else ""
                    "Google verification is still open$partLabel. Finish it on Google’s page. If the page stays here, tap Continue to Takeout."
                }
                TakeoutDownloadWait.CheckingAccount -> "Takeout returned. Checking which Google account is open."
                TakeoutDownloadWait.AccountUnverified ->
                    "Mux couldn’t confirm the Google account on Takeout. Tap Continue to Takeout or open More for other import options."
                TakeoutDownloadWait.AccountChanged ->
                    "This link belongs to a different Google account. Pick another account or open More for other import options."
                TakeoutDownloadWait.AccountBeforeFile ->
                    "Google started a download before Mux could check the account. Continue to Takeout to confirm the account first."
                TakeoutDownloadWait.NoResponse, TakeoutDownloadWait.LoadFailed ->
                    "Takeout didn’t open the requested page. Tap Continue to Takeout to try again, or open More for other import options."
                null -> step?.let { listOf(it.title, it.detail).filter(String::isNotBlank).joinToString("\n") }
            }
            if (guidance != null) ProviderBrowserGuide(guidance)
            if (panel.handedFraction != null) {
                LinearProgressIndicator(progress = { panel.handedFraction!! }, Modifier.fillMaxWidth().padding(horizontal = 12.dp))
            }
            panel.progress?.let { progress ->
                HorizontalDivider(Modifier.padding(vertical = 6.dp))
                val fraction = progress.fraction
                val bar = Modifier.fillMaxWidth().padding(horizontal = 12.dp)
                if (fraction != null) LinearProgressIndicator(progress = { fraction }, bar)
                else LinearProgressIndicator(bar)
                var details by remember { mutableStateOf(false) }
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text((if (state.metered) "Waiting for Wi-Fi · " else "") + progress.label,
                        Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                    TextButton(onClick = { details = !details }) { Text(if (details) "Hide details" else "Details") }
                }
                if (details) for (part in state.input.parts) {
                    Text(partDetailLine(part), Modifier.padding(horizontal = 12.dp), style = MaterialTheme.typography.bodySmall)
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.End) {
            when (wait) {
                TakeoutDownloadWait.GoogleVerification, TakeoutDownloadWait.AccountUnverified,
                TakeoutDownloadWait.AccountBeforeFile, TakeoutDownloadWait.NoResponse, TakeoutDownloadWait.LoadFailed ->
                    TextButton(onClick = actions.continueSignIn) { Text("Continue to Takeout") }
                TakeoutDownloadWait.AccountChanged ->
                    TextButton(onClick = actions.pickAnother) { Text("Pick another") }
                null -> when (panel.primary) {
                    PanelPrimary.ConfirmAccount -> {
                        TextButton(onClick = actions.pickAnother) { Text("Pick another") }
                        TextButton(onClick = actions.confirm) { Text("Confirm account") }
                    }
                    PanelPrimary.ContinueInBackground ->
                        TextButton(onClick = actions.continueInBackground) { Text("Continue in background") }
                    PanelPrimary.None -> Unit
                }
                else -> Unit
            }
        }
    }
    if (state.asking) takeoutCancelPrompt(panel)?.let { prompt ->
        AlertDialog(onDismissRequest = { state.asking = false }, title = { Text(prompt.title) },
            text = { Text(prompt.message) }, confirmButton = {
                Column(horizontalAlignment = Alignment.End) {
                    TextButton(onClick = { state.asking = false; actions.stopAll() }) {
                        Text(prompt.choices[0], color = MaterialTheme.colorScheme.error)
                    }
                    TextButton(onClick = { state.asking = false; actions.keepDownloading() }) { Text(prompt.choices[1]) }
                    TextButton(onClick = { state.asking = false }) { Text(prompt.choices[2]) }
                }
            })
    }
}

@Composable
private fun ColumnScope.TakeoutSetupFooter(state: TakeoutBrowserState, actions: TakeoutPanelActions) {
    val input = state.setupInput
    val steps = setupPanel(input)
    val step = steps.lastOrNull { it.state == StepState.Active || it.state == StepState.Attention }
        ?: steps.lastOrNull { it.state == StepState.Done }
    Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
        val message = when (input.phase) {
            SetupPhase.SignIn -> if (state.canContinueSignIn)
                "Finish Google verification on the page. If Google doesn’t continue, tap Continue to Takeout."
            else "Sign in with the Google account that holds your photos."
            SetupPhase.Manual -> "Finish the export on Google’s page, then tap Done."
            SetupPhase.Created -> steps.last().detail
            else -> step?.let { listOf(it.title, it.detail).filter(String::isNotBlank).joinToString("\n") }.orEmpty()
        }
        ProviderBrowserGuide(message)
        if (input.phase == SetupPhase.Stuck || input.phase == SetupPhase.Manual) {
            val left = if (input.phase == SetupPhase.Stuck) setupStepsLeft(input.current) else TakeoutSetupSteps
            Column(Modifier.padding(horizontal = 12.dp, vertical = 4.dp)) {
                left.forEachIndexed { i, instruction ->
                    Text("${TakeoutSetupSteps.size - left.size + i + 1}. $instruction", style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.End) {
        when (input.phase) {
            SetupPhase.SignIn -> if (state.canContinueSignIn) {
                TextButton(onClick = actions.continueSignIn) { Text("Continue to Takeout") }
            }
            SetupPhase.Confirm -> {
                TextButton(onClick = actions.pickAnother) { Text("Pick another") }
                TextButton(onClick = actions.confirm) { Text("Confirm account") }
            }
            SetupPhase.Automating -> TextButton(onClick = actions.doItMyself) { Text("Do it myself") }
            SetupPhase.Created, SetupPhase.Manual, SetupPhase.Stuck ->
                TextButton(onClick = actions.keepDownloading) { Text("Done") }
        }
    }
}
