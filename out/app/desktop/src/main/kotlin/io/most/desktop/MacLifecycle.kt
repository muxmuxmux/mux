package io.most.desktop

import java.awt.Desktop
import java.awt.desktop.QuitStrategy

/**
 * How mux and its host quit together (apps.md "macOS app"). The host never becomes an app of its
 * own, so every quit request for mux reaches this process: Cmd-Q, the Dock's Quit, a quit sent
 * to the bundle ID, logout, restart, shutdown and SIGTERM. Each one stops the host first, unless
 * the user turned on Launch at Login, which keeps it syncing on its own. A quit is never cancelled.
 * Closing the window only hides it.
 */
internal object MacLifecycle {
    /** Whether the host is registered to launch at login; read from the Sync menu's state. */
    @Volatile var launchAtLogin = false

    /** How long a quit waits for the host to acknowledge its stop. */
    const val STOP_WAIT_MS = 2_000L

    /** How often the window starts the host again while it cannot reach it. */
    const val RELAUNCH_INTERVAL_MS = 10_000L

    /** Whether quitting the window also stops the host. */
    fun stopsHostOnQuit(launchAtLogin: Boolean, synthetic: Boolean): Boolean = !synthetic && !launchAtLogin

    /**
     * Whether mux is on screen (views.md "Typing and read receipts"): its window is open, not
     * minimized, and the app is not hidden. A window behind another app still counts.
     */
    fun onScreen(shown: Boolean, minimized: Boolean, appHidden: Boolean): Boolean = shown && !minimized && !appHidden

    /** Set once mux starts quitting: from then on it never starts the host again. */
    @Volatile var quitting = false

    /** Whether the window should start the host now, after it last tried at [lastLaunchMs]; a clock set back ends the wait. */
    fun relaunchDue(lastLaunchMs: Long, nowMs: Long, paused: Boolean, quitting: Boolean = this.quitting): Boolean =
        !paused && !quitting && (lastLaunchMs == 0L || nowMs - lastLaunchMs !in 0 until RELAUNCH_INTERVAL_MS)

    /** The pause before the window looks for the host again, after [failures] tries in a row. */
    fun reconnectDelayMs(failures: Int): Long = if (failures <= 60) 1_000 else 5_000

    @Volatile private var stopped = false

    /** Asks the host to stop, waiting at most [STOP_WAIT_MS]; any failure is ignored. */
    fun stopHost(client: HostClient) {
        // A host that stops makes the window's connection fail; it must not start a new one.
        quitting = true
        stopped = true
        val worker = Thread { runCatching { kotlinx.coroutines.runBlocking { client.call("desktop.stop") } } }
        worker.isDaemon = true
        worker.start()
        worker.join(STOP_WAIT_MS)
    }

    /**
     * Routes every system quit request through [quit]. The handler always calls performQuit, so
     * logout, restart and shutdown go on; it never calls cancelQuit.
     */
    fun install(client: HostClient, synthetic: Boolean) {
        // SIGTERM to the window (the release scripts stop it by PID) runs shutdown hooks, not the
        // quit handler: the host stops then too.
        Runtime.getRuntime().addShutdownHook(Thread {
            quitting = true
            if (stopsHostOnQuit(launchAtLogin, synthetic) && !stopped) stopHost(client)
        })
        if (!Desktop.isDesktopSupported()) return
        val desktop = Desktop.getDesktop()
        if (desktop.isSupported(Desktop.Action.APP_QUIT_STRATEGY)) desktop.setQuitStrategy(QuitStrategy.NORMAL_EXIT)
        if (!desktop.isSupported(Desktop.Action.APP_QUIT_HANDLER)) return
        desktop.setQuitHandler { _, response ->
            quitting = true
            if (stopsHostOnQuit(launchAtLogin, synthetic)) stopHost(client)
            response.performQuit()
        }
    }

    /** Quits mux, and the host with it unless Launch at Login is on (the synthetic window's close). */
    fun quit(client: HostClient, synthetic: Boolean, exit: () -> Unit) {
        quitting = true
        if (stopsHostOnQuit(launchAtLogin, synthetic)) stopHost(client)
        exit()
    }
}
