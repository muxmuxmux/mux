package io.most.desktop

import io.most.shared.ScreenShareKind
import io.most.shared.ScreenSharePlatform
import io.most.shared.ScreenSharePrivacy
import io.most.shared.ScreenShareSettings
import io.most.shared.macWindowsHidden
import java.awt.AWTEvent
import java.awt.Toolkit
import java.awt.event.WindowEvent
import java.nio.file.Path
import java.util.prefs.Preferences

/**
 * Hide mux from screen sharing on the Mac (safety.md "Screen sharing"). The switch is kept in this
 * Mac's user preferences, outside the core, and applied through MacWindowSharing.m in
 * libmux-email-webkit.dylib: every NSWindow of the app gets sharing type none while it is on.
 */
object MacWindowSharing {
    private val available by lazy {
        val launcher = System.getProperty("jpackage.app-path")
        launcher != null && runCatching {
            System.load(Path.of(launcher).resolveSibling("libmux-email-webkit.dylib").toString())
        }.isSuccess
    }

    @JvmStatic private external fun setHidden(hidden: Boolean)

    @Volatile private var hidden = false

    /** Reads the switch from [prefs] and applies it now and to every window AWT opens later. */
    fun install(prefs: Preferences) {
        if (!available) return
        ScreenSharePrivacy.install(object : ScreenSharePlatform {
            override val kind = ScreenShareKind.Mac
            override fun read(key: String, default: Boolean) = prefs.getBoolean(key, default)
            override fun write(key: String, value: Boolean) { prefs.putBoolean(key, value) }
            override fun apply(settings: ScreenShareSettings) {
                hidden = macWindowsHidden(settings)
                setHidden(hidden)
            }
        })
        // Compose dialogs and popups are their own windows here (compose.layers.type WINDOW).
        Toolkit.getDefaultToolkit().addAWTEventListener({ event ->
            if (event.id == WindowEvent.WINDOW_OPENED || event.id == WindowEvent.WINDOW_ACTIVATED) setHidden(hidden)
        }, AWTEvent.WINDOW_EVENT_MASK)
    }
}
