package io.most.desktop

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyShortcut
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.*
import io.most.shared.App
import io.most.shared.AppNavigation
import io.most.shared.NavRequest
import io.most.shared.DesktopBackActions
import io.most.shared.LocalMacEmailWindow
import io.most.shared.MostTheme
import io.most.shared.Screen
import io.most.shared.StorageBackupHook
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.Dispatchers
import java.nio.file.Files
import java.nio.file.Path
import java.util.prefs.Preferences
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

fun main(args: Array<String>) {
    // Compose popups and dialogs must paint above embedded AppKit email views.
    System.setProperty("compose.layers.type", "WINDOW")
    val synthetic = args.firstOrNull()?.takeIf { it.startsWith("/private/tmp/mux-test.") && it.endsWith("/core.sock") }
    require(args.isEmpty() || (synthetic != null && args.size in 1..3))
    val fixtureTarget = args.getOrNull(1)?.takeIf { synthetic != null }
    val fixtureArchive = fixtureTarget?.takeIf { it.startsWith("archive:") }?.substringAfter(':')?.toLong()
    val testWidth = fixtureTarget?.takeIf { fixtureArchive == null }?.toInt()
    val testHeight = args.getOrNull(2)?.toInt()
    val testScreen = when {
        fixtureArchive != null -> Screen.ImportedArchive(fixtureArchive, "Imported conversation")
        testWidth != null -> Screen.Channel(1L, "Alice")
        else -> null
    }
    val uid = ProcessBuilder("/usr/bin/id", "-u").start().inputReader().use { it.readText().trim() }
    val client = HostClient(Path.of(synthetic ?: "/private/tmp/io.most.desktop-$uid/core.sock"), synthetic != null)
    val prefs = if (synthetic == null) Preferences.userNodeForPackage(HostClient::class.java) else null
    val launcher = System.getProperty("jpackage.app-path")?.let(Path::of)
    val executable = System.getenv("MUX_HOST_EXECUTABLE")?.let(Path::of) ?: launcher?.resolveSibling("mux-host")

    application {
        val state = rememberWindowState(
            width = (testWidth ?: prefs?.getInt("width", 1160) ?: 1160).coerceIn(350, 2400).dp,
            height = (testHeight ?: prefs?.getInt("height", 760) ?: 760).coerceIn(320, 1800).dp,
        )
        Window(onCloseRequest = ::exitApplication, title = "mux", state = state) {
            window.minimumSize = if (synthetic == null) java.awt.Dimension(660, 480) else java.awt.Dimension(350, 320)
            LaunchedEffect(state.size) {
                delay(250)
                if (state.placement == WindowPlacement.Floating) {
                    prefs?.putInt("width", state.size.width.value.toInt())
                    prefs?.putInt("height", state.size.height.value.toInt())
                }
            }
            CompositionLocalProvider(LocalMacEmailWindow provides window) {
                CoreWindow(client, executable.takeIf { synthetic == null }, prefs, testScreen)
            }
        }
    }
}

@Composable
private fun FrameWindowScope.CoreWindow(
    client: HostClient, executable: Path?, prefs: Preferences?, startScreen: Screen?,
) {
    val scope = rememberCoroutineScope()
    val exchange = remember(client, prefs, executable) {
        if (prefs != null && executable != null) MacSettingsExchange(client, executable, prefs, window, scope) else null
    }
    val systemSources = remember(client, prefs) {
        if (prefs != null) MacSystemSources(client, prefs, scope) else null
    }
    var archive by remember { mutableStateOf<MacArchive?>(null) }
    val archiveInbox = remember(executable, prefs, exchange) {
        if (executable != null && prefs != null) {
            MacArchiveInbox(executable, prefs, window, scope, disconnectImportPreferences = {
                exchange?.disconnectImport()
            }) { archive = it }
        }
        else null
    }
    DisposableEffect(exchange, executable, systemSources, archiveInbox) {
        systemSources?.bind()
        exchange?.bind()
        archiveInbox?.bind()
        if (executable != null) {
            StorageBackupHook.importData = {
                chooseMacPath(window, "Choose mux archive")?.let { archive = MacArchive(executable, it) }
            }
        }
        onDispose {
            exchange?.unbind()
            archiveInbox?.unbind()
            systemSources?.unbind()
            StorageBackupHook.importData = null
        }
    }
    var started by remember { mutableStateOf(false) }
    var connected by remember { mutableStateOf(false) }
    var paused by remember { mutableStateOf(false) }
    var retry by remember { mutableIntStateOf(0) }
    var message by remember { mutableStateOf("Connecting to the local Core…") }
    var background by remember { mutableStateOf(false) }
    // The helper waits for the user's decision about a missing Keychain item (data-model.md, "Secrets").
    var keychainMissing by remember { mutableStateOf(false) }
    var keyRecoveryBusy by remember { mutableStateOf(false) }
    var keyRecoveryNotice by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(exchange, connected) {
        if (connected && exchange != null) while (true) {
            exchange.sync()
            delay(60_000)
        }
    }

    LaunchedEffect(archiveInbox, connected) {
        if (connected && archiveInbox != null) while (true) {
            archiveInbox.refresh()
            delay(60_000)
        }
    }

    LaunchedEffect(systemSources, connected) {
        if (connected && systemSources != null) while (true) {
            systemSources.refresh()
            delay(if (systemSources.refreshing()) 2_000 else 60_000)
        }
    }

    fun keyRecovery(method: String, confirmed: Boolean = false) {
        if (keyRecoveryBusy) return
        keyRecoveryBusy = true
        keyRecoveryNotice = null
        scope.launch {
            try {
                client.call(method, buildJsonObject { if (confirmed) put("confirmed", true) })
                keychainMissing = false
                message = "Connecting to the local Core…"
            } catch (error: KeychainMissingError) {
                keyRecoveryNotice = "The Keychain item is still missing."
            } catch (error: Exception) {
                if (error is CancellationException) throw error
                keyRecoveryNotice = error.message
            } finally {
                keyRecoveryBusy = false
            }
        }
    }

    fun action(method: String, onSuccess: suspend () -> Unit = {}) {
        scope.launch {
            try {
                client.call(method)
                onSuccess()
            } catch (error: Exception) {
                if (error is CancellationException) throw error
                message = error.message.orEmpty()
                javax.swing.JOptionPane.showMessageDialog(window, message, "mux", javax.swing.JOptionPane.ERROR_MESSAGE)
            }
        }
    }

    LaunchedEffect(retry, paused) {
        if (paused) return@LaunchedEffect
        var launched = false
        while (true) {
            try {
                client.collectEvents {
                    keychainMissing = false
                    connected = true
                    started = true
                    scope.launch {
                        background = runCatching { client.call("desktop.background.status").toString() == "true" }
                            .getOrDefault(false)
                    }
                }
            } catch (error: Exception) {
                if (error is CancellationException) throw error
                connected = false
                if (error is KeychainMissingError) {
                    keychainMissing = true
                    message = error.message.orEmpty()
                    delay(1_000)
                    continue
                }
                keychainMissing = false
                if (!launched && executable != null && Files.isExecutable(executable)) {
                    launched = true
                    withContext(Dispatchers.IO) { runCatching { ProcessBuilder(executable.toString()).start() } }
                }
                message = "Waiting for the local Core. Check Login Items and unlock the login Keychain if needed."
                delay(1_000)
            }
        }
    }

    MenuBar {
        Menu("File") {
            Item("Close Window", shortcut = KeyShortcut(Key.W, meta = true)) {
                window.dispatchEvent(java.awt.event.WindowEvent(window, java.awt.event.WindowEvent.WINDOW_CLOSING))
            }
        }
        Menu("View") {
            Item("Back", shortcut = KeyShortcut(Key.DirectionLeft, meta = true)) { DesktopBackActions.back() }
        }
        Menu("Sync") {
            Item("Allow Notifications", enabled = connected) { action("desktop.notifications") }
            Item(if (background) "Disable Launch at Login" else "Enable Launch at Login", enabled = connected) {
                action(if (background) "desktop.background.disable" else "desktop.background.enable") {
                    background = client.call("desktop.background.status").toString() == "true"
                }
            }
            Item(if (paused) "Resume Sync" else "Pause Sync", enabled = paused || connected) {
                if (paused) paused = false else action("desktop.stop") { paused = true; connected = false }
            }
            Item("Retry Connection", enabled = !connected && !paused) { retry++ }
        }
    }

    archive?.let { session ->
        MostTheme {
            MacArchiveDialog(session, client, onClose = { archive = null }, onViewImported = {
                AppNavigation.request(NavRequest.ImportedArchive)
            })
        }
    }
    if (keychainMissing) MostTheme {
        KeychainMissingScreen(
            message, keyRecoveryNotice, keyRecoveryBusy,
            onRetry = { keyRecovery("desktop.secrets.retry") },
            onStartFresh = { keyRecovery("desktop.secrets.start_fresh", confirmed = true) },
        )
    }
    else if (started) App(client, startScreen = startScreen)
    else MostTheme {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Text(message) }
    }
}

/** Blocks the app until the user retries the Keychain lookup or confirms a fresh secret store. */
@Composable
private fun KeychainMissingScreen(
    message: String, notice: String?, busy: Boolean, onRetry: () -> Unit, onStartFresh: () -> Unit,
) {
    var confirm by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize().padding(32.dp), contentAlignment = Alignment.Center) {
        Column(Modifier.widthIn(max = 520.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            Text(message, style = MaterialTheme.typography.titleLarge)
            Text(
                "The login Keychain no longer has the key that protects mux's saved logins. " +
                    "If you restored or unlocked the Keychain, or switched back to the previous mux build, choose Retry.",
            )
            notice?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Button(onClick = onRetry, enabled = !busy) { Text("Retry") }
                OutlinedButton(onClick = { confirm = true }, enabled = !busy) { Text("Start fresh") }
            }
        }
    }
    if (confirm) AlertDialog(
        onDismissRequest = { confirm = false },
        title = { Text("Start fresh?") },
        text = {
            Text(
                "mux keeps the old saved logins file aside and never deletes it, then creates a new key. " +
                    "Your accounts and messages stay, but you need to sign in to them again.",
            )
        },
        confirmButton = {
            TextButton(onClick = { confirm = false; onStartFresh() }) { Text("Start fresh") }
        },
        dismissButton = { TextButton(onClick = { confirm = false }) { Text("Cancel") } },
    )
}
