package io.most.desktop

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Text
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
import io.most.shared.MostTheme
import io.most.shared.Screen
import io.most.shared.StorageBackupHook
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.Dispatchers
import java.nio.file.Files
import java.nio.file.Path
import java.util.prefs.Preferences

fun main(args: Array<String>) {
    val synthetic = args.firstOrNull()?.takeIf { it.startsWith("/private/tmp/mux-test.") && it.endsWith("/core.sock") }
    val library = args.getOrNull(1)?.takeIf {
        args.size == 2 && args[0] == "--library" && runCatching { UUID.fromString(it).toString() == it }.getOrDefault(false)
    }
    require(library != null || args.isEmpty() || (synthetic != null && args.size in 1..3))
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
    val suffix = library?.let { "-$it" }.orEmpty()
    val client = HostClient(Path.of(synthetic ?: "/private/tmp/io.most.desktop-$uid$suffix/core.sock"), synthetic != null)
    val prefs = if (synthetic == null) Preferences.userNodeForPackage(HostClient::class.java) else null
    val localPrefs = library?.let { prefs?.node("libraries/$it") } ?: prefs
    val launcher = System.getProperty("jpackage.app-path")?.let(Path::of)
    val executable = System.getenv("MUX_HOST_EXECUTABLE")?.let(Path::of) ?: launcher?.resolveSibling("mux-host")

    application {
        val state = rememberWindowState(
            width = (testWidth ?: prefs?.getInt("width", 1160) ?: 1160).coerceIn(350, 2400).dp,
            height = (testHeight ?: prefs?.getInt("height", 760) ?: 760).coerceIn(320, 1800).dp,
        )
        Window(onCloseRequest = ::exitApplication, title = if (library == null) "mux" else "mux · Restored library", state = state) {
            window.minimumSize = if (synthetic == null) java.awt.Dimension(660, 480) else java.awt.Dimension(350, 320)
            LaunchedEffect(state.size) {
                delay(250)
                if (state.placement == WindowPlacement.Floating) {
                    prefs?.putInt("width", state.size.width.value.toInt())
                    prefs?.putInt("height", state.size.height.value.toInt())
                }
            }
            CoreWindow(client, executable.takeIf { synthetic == null }, launcher, library, localPrefs, testScreen)
        }
    }
}

@Composable
private fun FrameWindowScope.CoreWindow(
    client: HostClient, executable: Path?, launcher: Path?, library: String?, prefs: Preferences?, startScreen: Screen?,
) {
    val scope = rememberCoroutineScope()
    val exchange = remember(client, prefs, executable) {
        if (prefs != null && executable != null) MacSettingsExchange(client, executable, prefs, window, scope) else null
    }
    val systemSources = remember(client, prefs, library) {
        if (prefs != null && library == null) MacSystemSources(client, prefs, scope) else null
    }
    var archive by remember { mutableStateOf<MacArchive?>(null) }
    val archiveInbox = remember(executable, prefs, library, exchange) {
        if (executable != null && prefs != null && library == null) {
            MacArchiveInbox(executable, prefs, window, scope, disconnectImportPreferences = {
                exchange?.disconnectImport()
            }) { archive = it }
        }
        else null
    }
    val bundle = launcher?.parent?.parent?.parent
    fun openLibrary(id: String) {
        if (bundle != null) ProcessBuilder("/usr/bin/open", "-n", "-a", bundle.toString(), "--args", "--library", id).start()
    }

    DisposableEffect(exchange, executable, systemSources, archiveInbox) {
        systemSources?.bind()
        exchange?.bind()
        archiveInbox?.bind()
        if (executable != null && library == null) {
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
                if (!launched && executable != null && Files.isExecutable(executable)) {
                    launched = true
                    withContext(Dispatchers.IO) { runCatching { ProcessBuilder(buildList {
                        add(executable.toString())
                        if (library != null) addAll(listOf("--library", library))
                    }).start() } }
                }
                message = "Waiting for the local Core. Check Login Items and unlock the login Keychain if needed."
                delay(1_000)
            }
        }
    }

    MenuBar {
        Menu("File") {
            Item("Open restored library…", enabled = bundle != null) {
                val root = Path.of(System.getProperty("user.home"), "Library", "Application Support", "mux-libraries")
                val options = runCatching {
                    Files.list(root).use { paths ->
                        paths.filter { Files.isRegularFile(it.resolve("most/.most-restore-generation")) }
                            .filter { runCatching { UUID.fromString(it.fileName.toString()).toString() == it.fileName.toString() }.getOrDefault(false) }
                            .map { it.fileName.toString() }.sorted().toList()
                    }
                }.getOrDefault(emptyList())
                if (options.isEmpty()) javax.swing.JOptionPane.showMessageDialog(window, "No restored libraries yet.")
                else {
                    val id = javax.swing.JOptionPane.showInputDialog(window, "Choose a library", "Restored libraries",
                        javax.swing.JOptionPane.PLAIN_MESSAGE, null, options.toTypedArray(), options.first()) as? String
                    if (id != null) openLibrary(id)
                }
            }
            Item("Close Window", shortcut = KeyShortcut(Key.W, meta = true)) {
                window.dispatchEvent(java.awt.event.WindowEvent(window, java.awt.event.WindowEvent.WINDOW_CLOSING))
            }
        }
        Menu("View") {
            Item("Back", shortcut = KeyShortcut(Key.DirectionLeft, meta = true)) { DesktopBackActions.back() }
        }
        Menu("Sync") {
            Item("Allow Notifications", enabled = connected) { action("desktop.notifications") }
            Item(if (background) "Disable Launch at Login" else "Enable Launch at Login", enabled = connected && library == null) {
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
    if (started) App(client, startScreen = startScreen)
    else MostTheme {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Text(message) }
    }
}
