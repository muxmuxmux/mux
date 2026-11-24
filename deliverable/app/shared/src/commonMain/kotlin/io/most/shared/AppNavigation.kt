package io.most.shared

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/**
 * Where a notification tap (or another app entry) sends the user (apps.md "Android notifications").
 * The platform posts a request; the running App applies it to its back stack, so a tap works the
 * same whether the app is open, in the background or starting.
 */
sealed interface NavRequest {
    /** Open a conversation on top of whatever is shown. */
    data class Conversation(val conversationId: Long, val title: String) : NavRequest

    /** Go back to the hub, in a profile. */
    data class Hub(val profileId: String) : NavRequest

    /** Open a person's view (a birthday notification's tap, graph.md "Notifications"). */
    data class Person(val personId: Long) : NavRequest

    /** Back to the hub on the Requests filter (a new request's notification, requests.md "Notifications"). */
    data object Requests : NavRequest

    /** A one-time code's source view: its notification's Why? or Not a code (views.md "One-time codes"). */
    data class CodeSource(val itemId: Long, val notACode: Boolean) : NavRequest

    /** A place in Settings by its route key ("codes", "battery"…), see SettingsRoutes.kt. */
    data class Settings(val route: String) : NavRequest
}

object AppNavigation {
    private val pending = MutableStateFlow<NavRequest?>(null)
    val requests: StateFlow<NavRequest?> = pending

    fun request(r: NavRequest) {
        pending.value = r
    }

    /** Clears [r] once applied, unless a newer request replaced it meanwhile. */
    fun consumed(r: NavRequest) {
        pending.compareAndSet(r, null)
    }
}

/** The request a notification's extras carry: a conversation wins over a profile. */
fun notificationRequest(conversationId: Long, title: String?, profileId: String?): NavRequest? = when {
    conversationId != 0L -> NavRequest.Conversation(conversationId, title.orEmpty())
    !profileId.isNullOrEmpty() -> NavRequest.Hub(profileId)
    else -> null
}

/**
 * Applies a request to the back stack: a conversation is pushed unless it is already on top; the
 * hub request clears the stack back to the hub.
 */
fun applyNavRequest(stack: MutableList<Screen>, r: NavRequest) {
    when (r) {
        is NavRequest.Conversation -> {
            val top = stack.lastOrNull()
            if (top is Screen.Channel && top.conversationId == r.conversationId) return
            stack.add(Screen.Channel(r.conversationId, r.title))
        }
        is NavRequest.Hub -> {
            while (stack.size > 1) stack.removeAt(stack.lastIndex)
            if (stack.isEmpty()) stack.add(Screen.Hub)
        }
        is NavRequest.Person -> if (stack.lastOrNull() != Screen.Person(r.personId)) stack.add(Screen.Person(r.personId))
        NavRequest.Requests -> while (stack.size > 1) stack.removeAt(stack.lastIndex)
        is NavRequest.CodeSource -> {
            val top = stack.lastOrNull()
            if (top is Screen.CodeSource && top.itemId == r.itemId) stack.removeAt(stack.lastIndex)
            stack.add(Screen.CodeSource(r.itemId, r.notACode))
        }
        is NavRequest.Settings -> {
            val screen = settingsRouteScreen(r.route)
            if (stack.lastOrNull() != screen) stack.add(screen)
        }
    }
}
