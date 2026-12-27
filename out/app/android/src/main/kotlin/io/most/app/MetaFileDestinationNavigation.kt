package io.most.app

/** One foreground navigation from an already-verified file selection. */
internal class MetaFileDestinationNavigation {
    data class Match(val selection: Any, val source: String, val started: Long, val redirect: Boolean)

    private data class Armed(val match: Match, val navigation: Int, val appDriven: Boolean, val admittedUrl: String? = null)
    private var armed: Armed? = null

    fun arm(selection: Any, navigation: Int, source: String, now: Long, appDriven: Boolean = false) {
        armed = Armed(Match(selection, source, now, redirect = false), navigation, appDriven)
    }

    /** Only a redirect from an admitted GET may use the selection after its provisional start. */
    fun carry(match: Match, url: String) {
        armed = Armed(match.copy(redirect = true), -1, appDriven = true, admittedUrl = url)
    }

    fun clear() { armed = null }

    fun pageStarted(url: String, now: Long): Boolean {
        val admitted = armed
        if (admitted?.admittedUrl == url && now - admitted.match.started in 0L..REDIRECT_WINDOW_MS) return true
        clear()
        return false
    }

    fun pageCommitted(url: String): Boolean {
        if (armed?.admittedUrl != url) return false
        clear()
        return true
    }

    fun consume(navigation: Int, now: Long, hasGesture: Boolean, redirect: Boolean): Match? {
        val selected = armed ?: return null
        clear()
        val age = now - selected.match.started
        return if (selected.admittedUrl != null) {
            selected.match.takeIf { redirect && age in 0L..REDIRECT_WINDOW_MS }
        } else {
            selected.match.takeIf {
                selected.navigation == navigation && age in 0L..2_000L &&
                    (selected.appDriven || hasGesture) && !redirect
            }
        }
    }

    companion object {
        const val REDIRECT_WINDOW_MS = 10_000L
    }
}
