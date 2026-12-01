package io.most.app

/** One foreground navigation from an already-verified file selection. */
internal class MetaFileDestinationNavigation {
    private data class Armed(val selection: Any, val navigation: Int, val started: Long, val appDriven: Boolean)
    private var armed: Armed? = null

    fun arm(selection: Any, navigation: Int, now: Long, appDriven: Boolean = false) {
        armed = Armed(selection, navigation, now, appDriven)
    }

    fun clear() { armed = null }

    /** Even an admitted navigation consumes the arm; later redirects are not a new file tap. */
    fun consume(navigation: Int, now: Long, hasGesture: Boolean, redirect: Boolean): Any? {
        val selected = armed ?: return null
        armed = null
        return selected.selection.takeIf {
            selected.navigation == navigation && now - selected.started in 0L..2_000L &&
                (selected.appDriven || hasGesture) && !redirect
        }
    }
}
