package io.most.shared

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Text
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlin.time.TimeSource
import kotlinx.coroutines.withTimeoutOrNull

// The hub's floating buttons (views.md "Hub buttons") share the trailing edge.

/** One of the hub's floating buttons. */
internal enum class HubButton(val label: String) {
    Search("Search and add"), DialPad("Dial pad"),
}

/** The standard floating button size every hub button uses. */
internal val HubButtonSize = 56.dp

/** The space between two hub buttons. */
internal val HubButtonGap = 12.dp

/** The space between the stack and the window's edge (the Scaffold's floating button margin). */
internal val HubButtonMargin = 16.dp

/**
 * The hub's buttons from the bottom up: Search and add, then the dial pad where available.
 */
internal fun hubButtons(canDial: Boolean): List<HubButton> = buildList {
    add(HubButton.Search)
    if (canDial) add(HubButton.DialPad)
}

/**
 * Whether the stack shows (views.md "Hub buttons"): only where it belongs ([available]), never while
 * search or the dial pad a button opened is showing, and not while the list scrolls down.
 */
internal fun hubButtonsShown(available: Boolean, searching: Boolean, scrolledUp: Boolean): Boolean =
    available && !searching && scrolledUp

internal val LocalHubMuxAIDock = compositionLocalOf<HubMuxAIDock?> { null }

/** The active screen can supply the position of the one launcher drawn by AppFloatingMuxAI. */
internal class HubMuxAIDock {
    private var owner: Any? = null
    var browser by mutableStateOf(false)
        private set
    var bounds by mutableStateOf<Rect?>(null)
        private set
    var browserContentTop by mutableStateOf<Float?>(null)

    fun attach(slot: Any, browser: Boolean) {
        owner = slot
        bounds = null
        this.browser = browser
        browserContentTop = null
    }

    fun position(slot: Any, rect: Rect) {
        if (owner === slot) bounds = rect
    }

    fun detach(slot: Any) {
        if (owner !== slot) return
        owner = null
        bounds = null
        browser = false
        browserContentTop = null
    }
}

@Composable
internal fun MuxAILauncherSlot(dock: HubMuxAIDock, size: Dp = HubButtonSize, browser: Boolean = false) {
    val slot = remember(dock) { Any() }
    DisposableEffect(dock, slot) {
        dock.attach(slot, browser)
        onDispose { dock.detach(slot) }
    }
    Box(Modifier.size(size).onGloballyPositioned { dock.position(slot, it.boundsInWindow()) })
}

/** The room the list keeps below its last row so a stack of [count] buttons never covers it. */
internal fun hubButtonsClearance(count: Int): Dp =
    if (count == 0) 0.dp else HubButtonSize * count + HubButtonGap * (count - 1) + HubButtonMargin * 2

/**
 * The stack, bottom-up in [buttons] order. It slides away while [visible] is false.
 */
@Composable
internal fun HubButtonStack(
    buttons: List<HubButton>,
    visible: Boolean,
    onClick: (HubButton) -> Unit,
    modifier: Modifier = Modifier,
    onPlaced: ((HubButton, Rect) -> Unit)? = null,
    muxAIDock: HubMuxAIDock? = null,
) {
    Column(modifier, horizontalAlignment = Alignment.End) {
        AnimatedVisibility(visible, Modifier.clipToBounds(),
            enter = slideInVertically { it / 2 } + fadeIn(),
            exit = slideOutVertically { it / 2 } + fadeOut()) {
            Column(Modifier.padding(bottom = if (muxAIDock == null) 0.dp else HubButtonGap),
                verticalArrangement = Arrangement.spacedBy(HubButtonGap), horizontalAlignment = Alignment.End) {
                for (button in buttons.asReversed()) {
                    val placed = if (onPlaced == null) Modifier else Modifier.onGloballyPositioned { onPlaced(button, it.boundsInRoot()) }
                    if (button == HubButton.Search) {
                        ExtendedFloatingActionButton(
                            onClick = { onClick(button) }, modifier = placed, shape = CircleShape,
                            icon = { Icon(Glyphs.Search, contentDescription = null, modifier = Modifier.size(24.dp)) },
                            text = { Text(button.label) },
                        )
                    } else {
                        FloatingActionButton(onClick = { onClick(button) }, modifier = placed.size(HubButtonSize), shape = CircleShape) {
                            Icon(Glyphs.DialPad, contentDescription = button.label, modifier = Modifier.size(24.dp))
                        }
                    }
                }
            }
        }
        if (muxAIDock != null) MuxAILauncherSlot(muxAIDock)
    }
}

/**
 * Hides the stack while the list scrolls down and shows it when it scrolls up, like a standard
 * floating button. Small movements are ignored.
 */
internal class HubButtonsScrollHide(private val acceptsScroll: Boolean = true, private val threshold: Float = 8f) : NestedScrollConnection {
    var visible by mutableStateOf(true)
        private set

    override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
        if (!acceptsScroll || source != NestedScrollSource.UserInput) return Offset.Zero
        val dy = consumed.y
        if (dy < -threshold) visible = false
        else if (dy > threshold) visible = true
        return Offset.Zero
    }
}

@Composable
internal fun rememberHubButtonsScrollHide(
    acceptsScroll: Boolean,
    profile: String?,
    channel: String?,
    workspaceDetail: Screen?,
): HubButtonsScrollHide = remember(acceptsScroll, profile, channel, workspaceDetail) {
    HubButtonsScrollHide(acceptsScroll = acceptsScroll)
}

/**
 * Refresh requests from outside the hub, such as View → Refresh (⌘R) on the Mac. A request while
 * the hub is not shown is dropped, so returning to the hub never replays one.
 */
object HubRefreshRequests {
    private val events = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val requests: SharedFlow<Unit> = events
    fun request() { events.tryEmit(Unit) }
}

/** How long the pull-to-refresh spinner waits for the core's check before it ends anyway. */
internal const val HubRefreshTimeoutMs = 15_000L

/** The shortest time the spinner shows, also for a pull the core ignored as too soon. */
internal const val HubRefreshMinimumMs = 600L

/**
 * One refresh at a time: [start] runs [refresh] unless one is running, and ends when it returns,
 * fails or takes longer than [timeoutMs], but not before [minimumMs]. [done] then gets its answer
 * (null after a failure or the timeout), the hub reloads, and [refreshing] clears.
 */
internal class HubRefresher(private val timeoutMs: Long = HubRefreshTimeoutMs, private val minimumMs: Long = HubRefreshMinimumMs) {
    var refreshing by mutableStateOf(false)
        private set

    fun <T> start(scope: CoroutineScope, refresh: suspend () -> T, done: (T?) -> Unit) {
        if (refreshing) return
        refreshing = true
        scope.launch {
            val started = TimeSource.Monotonic.markNow()
            var answer: T? = null
            try {
                try { answer = withTimeoutOrNull(timeoutMs) { refresh() } } catch (e: Exception) { e.rethrowCancellation() }
                val left = minimumMs - started.elapsedNow().inWholeMilliseconds
                if (left > 0) delay(left)
            } finally {
                done(answer)
                refreshing = false
            }
        }
    }
}

/** How one source's refresh ended: ok, failed, skipped (its interval has not passed) or running. */
@Serializable
data class RefreshResult(val network: String, val account: String = "", val status: String, val error: String = "")

/** The core's answer to a refresh: nothing ran when [debounced]; else one result per source. */
@Serializable
data class HubRefreshResult(val debounced: Boolean = false, val results: List<RefreshResult> = emptyList())

/** Pull-to-refresh: each source runs its cheap check (views.md "What refresh does"), then the hub reloads. */
suspend fun Api.hubRefresh(): HubRefreshResult = client.request("hub.refresh")

/** The short note after a refresh naming the networks that couldn't refresh, or null when all could. */
internal fun refreshFailureNote(result: HubRefreshResult?): String? {
    val names = result?.results.orEmpty().filter { it.status == "failed" }.map { networkLabel(it.network) }.distinct()
    return when (names.size) {
        0 -> null
        1 -> "${names[0]} couldn't refresh"
        else -> names.dropLast(1).joinToString(", ") + " and ${names.last()} couldn't refresh"
    }
}

/**
 * The app's own sources a pull re-reads: on Android the calendar, call log and SMS providers. The
 * app sets [refresh]; [run] calls it at most every 30 seconds.
 */
object DeviceRefreshHook {
    var refresh: (() -> Unit)? = null
    private var last = 0L

    fun run(now: Long) {
        if (last != 0L && now - last < 30_000) return
        last = now
        refresh?.invoke()
    }
}
