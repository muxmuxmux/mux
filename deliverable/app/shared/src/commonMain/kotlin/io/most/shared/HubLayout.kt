package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.spring
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.roundToInt

/** How far a released panel must be dragged, as a fraction of its size, to complete the motion. */
private const val SnapFraction = 0.5f
/** A release faster than this completes the motion in the flick's direction whatever the distance. */
private val SnapVelocity = 400.dp
/** A horizontal swipe must be at least this many times wider than tall to move the rail. */
private const val HorizontalLock = 1.5f

/**
 * A panel that follows the finger between hidden (0) and shown (1) and springs to one of the two on
 * release (views.md "Channel rail", "Search and filters"). The search area and the rail each have one.
 */
class SnapReveal(initiallyOpen: Boolean = false) {
    /** 0 hidden … 1 shown, following the finger or the settling spring. */
    var fraction by mutableFloatStateOf(if (initiallyOpen) 1f else 0f)
        private set
    /** Where the panel is headed or has settled; what is persisted and what Back looks at. */
    var open by mutableStateOf(initiallyOpen)
        private set
    /** The panel's size in px along the drag axis, set by its layout. */
    var extent by mutableFloatStateOf(0f)
    /** Called after a user gesture or a toggle decides the panel's state. */
    var onSettle: ((Boolean) -> Unit)? = null
    private var job: Job? = null

    val isPartial: Boolean get() = fraction > 0f && fraction < 1f

    /** Moves by [deltaPx] (clamped); returns the px actually moved. */
    fun dragBy(deltaPx: Float): Float {
        if (extent <= 0f) return 0f
        job?.cancel(); job = null
        val before = fraction
        fraction = (fraction + deltaPx / extent).coerceIn(0f, 1f)
        return (fraction - before) * extent
    }

    /** Springs to the state the release implies: a fast flick wins, otherwise the nearer end. */
    fun settle(scope: CoroutineScope, velocityPx: Float, flickPx: Float) {
        val target = when {
            velocityPx > flickPx -> true
            velocityPx < -flickPx -> false
            else -> fraction >= SnapFraction
        }
        animateTo(scope, target, velocityPx)
    }

    fun animateTo(scope: CoroutineScope, show: Boolean, velocityPx: Float = 0f) {
        val changed = open != show
        open = show
        if (changed) onSettle?.invoke(show)
        val target = if (show) 1f else 0f
        if (fraction == target) return
        job?.cancel()
        val v = if (extent > 0f) velocityPx / extent else 0f
        job = scope.launch {
            animate(fraction, target, v, spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = Spring.StiffnessMediumLow)) { value, _ ->
                fraction = value.coerceIn(0f, 1f)
            }
        }
    }

    /** Jumps without animation, e.g. when the remembered state is restored. Does not call [onSettle]. */
    fun snapTo(show: Boolean) {
        job?.cancel(); job = null
        open = show
        fraction = if (show) 1f else 0f
    }
}

/**
 * The hub's state that the app itself acts on (views.md "Search and filters"): the query, filters,
 * channel, search area and rail, which a notification or Settings can change while another screen
 * is on top. The rail's open state and the channel are also global preferences (data-model.md
 * "Preferences"). The scroll position and everything else stay with the hub screen, which stays
 * alive under the other screens (views.md "Opening screens").
 */
class HubChrome(private val api: Api, private val scope: CoroutineScope) {
    val rail = SnapReveal()
    val search = SnapReveal()
    var filter by mutableStateOf(HubFilter())
    /** Search mode, the query and the type chip (views.md "Search and filters"). */
    val searchSession = SearchSession()
    var channel by mutableStateOf<RailChannel?>(null)
        private set
    /** The remembered channel's key until the accounts and labels it names are loaded. */
    var pendingChannel: String? = null
        private set
    /** The rail's order and hidden entries (views.md "Channel rail"), a global preference. */
    var railLayout by mutableStateOf(RailLayout())
        private set
    /** The rail's edit mode; not remembered. */
    var railEdit by mutableStateOf(RailEdit())
    /** The keys of the rail's expanded groups (views.md "Channel rail"), a global preference. */
    var railExpanded by mutableStateOf(emptySet<String>())
        private set
    /** True once the remembered preferences were read (or failed to). */
    var loaded by mutableStateOf(false)
        private set

    init {
        rail.onSettle = { open -> save(RAIL_OPEN, if (open) "1" else "") }
    }

    internal suspend fun load() {
        try {
            val p = api.prefs()
            rail.snapTo(p[RAIL_OPEN] == "1")
            pendingChannel = p[CHANNEL]?.ifBlank { null }?.let(::migrateRailKey)
            railLayout = RailLayout.decode(p[RAIL_LAYOUT])
            railExpanded = decodeRailExpanded(p[RAIL_EXPANDED])
        } catch (e: Exception) {
            e.rethrowCancellation()
        } finally {
            loaded = true
        }
    }

    fun pick(c: RailChannel?) {
        pendingChannel = null
        channel = c
        save(CHANNEL, c?.key ?: "")
    }

    /** Saves the rail's new order or hidden entries. */
    fun saveRailLayout(l: RailLayout) {
        if (l == railLayout) return
        railLayout = l
        save(RAIL_LAYOUT, l.encode())
    }

    /** Saves which of the rail's groups are expanded. */
    fun saveRailExpanded(keys: Set<String>) {
        if (keys == railExpanded) return
        railExpanded = keys
        save(RAIL_EXPANDED, encodeRailExpanded(keys))
    }

    /**
     * Swaps the selected channel for its current version with the same key (a group whose members
     * changed), without saving: the key, which is what is remembered, is the same.
     */
    fun refreshSelected(current: List<RailChannel>) {
        val c = channel ?: return
        val now = current.firstOrNull { it.key == c.key } ?: return
        if (now != c) channel = now
    }

    /** Resolves the remembered channel against the current channels; true when the channel changed. */
    fun resolvePending(channels: List<RailChannel>): Boolean {
        val key = pendingChannel ?: return false
        pendingChannel = null
        val c = channels.firstOrNull { it.key == key } ?: return false
        channel = c
        return true
    }

    private fun save(key: String, value: String) {
        scope.launch { try { api.setPref(0, key, value) } catch (e: Exception) { e.rethrowCancellation() } }
    }

    companion object {
        const val RAIL_OPEN = "hub.rail_open"
        const val CHANNEL = "hub.channel"
        const val RAIL_LAYOUT = "hub.rail_layout"
        const val RAIL_EXPANDED = "hub.rail_expanded"
    }
}

/** The hub's state, held by the app so it survives navigating away from the hub. */
@Composable
fun rememberHubChrome(api: Api): HubChrome {
    val scope = rememberCoroutineScope()
    val chrome = remember(api) { HubChrome(api, scope) }
    LaunchedEffect(chrome) { chrome.load() }
    return chrome
}

/** How far a swipe left must pull the hub, past the closed rail, to switch profile. */
val ProfileSwipeDistance = 96.dp

/**
 * The hook for switching profile by swiping left with the rail closed (views.md "Channel rail").
 * [onSwitch] gets +1 for the next profile. [indicator] fills the strip the hub uncovers on the right
 * while the finger pulls, with the pull's progress from 0 to 1 (1 = released here switches).
 */
class ProfileSwipe(
    val onSwitch: (direction: Int) -> Unit,
    val indicator: @Composable (progress: Float) -> Unit = { DefaultProfileIndicator(it) },
)

/** A round arrow that grows and darkens as the pull approaches the switch point. */
@Composable
fun DefaultProfileIndicator(progress: Float) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        val done = progress >= 1f
        Box(
            Modifier.size(40.dp).graphicsLayer {
                val s = 0.6f + 0.4f * progress.coerceIn(0f, 1f)
                scaleX = s; scaleY = s; alpha = progress.coerceIn(0f, 1f)
            }.clip(CircleShape)
                .background(if (done) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Glyphs.Back, contentDescription = "Next profile",
                tint = if (done) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(20.dp).graphicsLayer { rotationZ = 180f })
        }
    }
}

/**
 * The hub page with the channel rail as a left column (views.md "Channel rail"). The rail slides in
 * with the finger and narrows [content] to the space beside it; [permanent] shows it always. With the
 * rail closed (or permanent), a swipe left pulls the hub aside for [profileSwipe] when there is one.
 */
@Composable
fun HubRailLayout(
    state: SnapReveal,
    permanent: Boolean,
    railWidth: Dp,
    rail: @Composable () -> Unit,
    profileSwipe: ProfileSwipe? = null,
    /** [PointerEventPass.Initial] claims horizontal swipes before children with their own (the timeline). */
    pass: PointerEventPass = PointerEventPass.Main,
    /** False keeps the rail from being swiped open (closing still works). */
    swipeEnabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val widthPx = with(density) { railWidth.toPx() }
    val flickPx = with(density) { SnapVelocity.toPx() }
    val peekPx = with(density) { ProfileSwipeDistance.toPx() }
    // The profile pull: 0 at rest, 1 when the hub is pulled the full switch distance to the left.
    val peek = remember { SnapReveal() }
    SideEffect { state.extent = widthPx; peek.extent = peekPx }
    val profile by rememberUpdatedState(profileSwipe)
    val gestures = Modifier.pointerInput(state, widthPx, permanent, pass, swipeEnabled) {
        val tracker = VelocityTracker()
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = pass)
            tracker.resetTracking()
            tracker.addPosition(down.uptimeMillis, down.position)
            var dx = 0f
            var dy = 0f
            // What the locked swipe moves: the rail, the profile pull, or nothing yet.
            var target: SnapReveal? = null
            while (true) {
                val event = awaitPointerEvent(pass)
                val change = event.changes.firstOrNull { it.id == down.id } ?: break
                if (!change.pressed) {
                    val t = target
                    if (t != null) {
                        tracker.addPosition(change.uptimeMillis, change.position)
                        val v = tracker.calculateVelocity().x
                        if (t === peek) {
                            // Released at the switch point or flicked left: switch, then the hub springs back.
                            if (peek.fraction >= 1f || (v < -flickPx && peek.fraction > 0.3f)) profile?.onSwitch?.invoke(1)
                            peek.animateTo(scope, false, -v)
                        } else {
                            t.settle(scope, v, flickPx)
                        }
                    }
                    break
                }
                if (target == null) {
                    // A child that claimed the gesture first (list scroll, chip row, long-press) owns it.
                    if (change.isConsumed) break
                    val d = change.positionChange()
                    dx += d.x; dy += d.y
                    tracker.addPosition(change.uptimeMillis, change.position)
                    if (abs(dx) <= viewConfiguration.touchSlop && abs(dy) <= viewConfiguration.touchSlop) continue
                    if (abs(dx) <= abs(dy) * HorizontalLock) break
                    target = when {
                        !permanent && swipeEnabled && dx > 0f && state.fraction < 1f -> state
                        !permanent && dx < 0f && state.fraction > 0f -> state
                        dx < 0f && (permanent || state.fraction == 0f) && profile != null -> peek
                        else -> null
                    }
                    if (target == null) break
                    change.consume()
                } else {
                    val d = change.positionChange().x
                    change.consume()
                    tracker.addPosition(change.uptimeMillis, change.position)
                    if (target === peek) peek.dragBy(-d) else state.dragBy(d)
                }
            }
        }
    }
    val indicator: @Composable () -> Unit = { profileSwipe?.indicator?.invoke(peek.fraction) }
    Layout(
        contents = listOf(rail, content, indicator),
        modifier = gestures.clipToBounds(),
    ) { (railMeasurables, contentMeasurables, indicatorMeasurables), constraints ->
        val w = constraints.maxWidth
        val h = constraints.maxHeight
        val railPx = widthPx.roundToInt().coerceAtMost(w)
        val offset = if (permanent) railPx else (state.fraction * railPx).roundToInt()
        val pull = (peek.fraction * peekPx).roundToInt()
        val fixedH = if (constraints.hasBoundedHeight) Constraints.fixedHeight(h) else Constraints()
        val railPlaceables = if (offset > 0) railMeasurables.map {
            it.measure(Constraints(railPx, railPx, fixedH.minHeight, fixedH.maxHeight))
        } else emptyList()
        val contentW = (w - offset).coerceAtLeast(0)
        val contentPlaceables = contentMeasurables.map {
            it.measure(Constraints(contentW, contentW, fixedH.minHeight, fixedH.maxHeight))
        }
        val indicatorPlaceables = if (pull > 0) indicatorMeasurables.map {
            it.measure(Constraints(pull, pull, fixedH.minHeight, fixedH.maxHeight))
        } else emptyList()
        layout(w, h) {
            railPlaceables.forEach { it.placeRelative(offset - railPx, 0) }
            // The profile pull slides the hub (not the rail) left without re-measuring it.
            contentPlaceables.forEach { it.placeRelative(offset - pull, 0) }
            indicatorPlaceables.forEach { it.placeRelative(w - pull, 0) }
        }
    }
}

/**
 * The search area above the list (views.md "Search and filters"): [header] is revealed by pulling the
 * list in [body] down from its top, and hidden by pushing up. It snaps on release; [pinned] keeps it
 * shown.
 */
@Composable
fun PullDownReveal(
    state: SnapReveal,
    pinned: Boolean,
    modifier: Modifier = Modifier,
    onHidden: () -> Unit = {},
    header: @Composable () -> Unit,
    body: @Composable () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val flickPx = with(LocalDensity.current) { SnapVelocity.toPx() }
    val isPinned by rememberUpdatedState(pinned)
    val hidden by rememberUpdatedState(onHidden)
    LaunchedEffect(pinned) { if (pinned && !state.open) state.animateTo(scope, true) }
    fun release(velocity: Float) {
        state.settle(scope, velocity, flickPx)
        if (!state.open) hidden()
    }
    val connection = remember(state) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                // Pushing up hides a shown area before the list scrolls.
                if (source != NestedScrollSource.UserInput || available.y >= 0f || isPinned || state.fraction <= 0f) return Offset.Zero
                return Offset(0f, state.dragBy(available.y))
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                // Pulling down past the list's top reveals the area, following the finger.
                if (source != NestedScrollSource.UserInput || available.y <= 0f || state.fraction >= 1f) return Offset.Zero
                return Offset(0f, state.dragBy(available.y))
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (!state.isPartial) return Velocity.Zero
                release(available.y)
                return available
            }
        }
    }
    val dragHeader = Modifier.draggable(
        rememberDraggableState { delta -> if (!(isPinned && delta < 0f)) state.dragBy(delta) },
        Orientation.Vertical,
        onDragStopped = { v -> if (state.isPartial) release(v) },
    )
    Layout(
        contents = listOf({ Box(dragHeader) { header() } }, body),
        modifier = modifier.clipToBounds().nestedScroll(connection),
    ) { (headerMeasurables, bodyMeasurables), constraints ->
        val w = constraints.maxWidth
        val h = constraints.maxHeight
        val loose = constraints.copy(minHeight = 0, maxHeight = Constraints.Infinity)
        val headerPlaceables = headerMeasurables.map { it.measure(loose) }
        val headerH = headerPlaceables.maxOfOrNull { it.height } ?: 0
        if (headerH > 0) state.extent = headerH.toFloat()
        val offset = (state.fraction * headerH).roundToInt()
        val bodyH = if (constraints.hasBoundedHeight) (h - offset).coerceAtLeast(0) else Constraints.Infinity
        val bodyPlaceables = bodyMeasurables.map {
            it.measure(constraints.copy(minHeight = if (bodyH == Constraints.Infinity) 0 else bodyH, maxHeight = bodyH))
        }
        layout(w, h) {
            if (offset > 0) headerPlaceables.forEach { it.placeRelative(0, offset - headerH) }
            bodyPlaceables.forEach { it.placeRelative(0, offset) }
        }
    }
}

