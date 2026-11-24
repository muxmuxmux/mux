package io.most.shared

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.SaveableStateHolder
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalFocusManager
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * One screen on the back stack (views.md "Opening screens"). The [id] is unique within its stack,
 * so two equal screens on the stack (the same person twice) still keep separate state.
 */
@Serializable
data class StackEntry(val id: Long, val screen: Screen)

/** The app's back stack: the hub at the bottom, the shown screen on top. */
class BackStack private constructor(initial: List<StackEntry>, private var nextId: Long) {
    constructor(vararg screens: Screen) : this(emptyList(), 0L) {
        screens.forEach { push(it) }
    }

    /** Bottom first; observable, so the host animates every change. */
    val entries = mutableStateListOf<StackEntry>().apply { addAll(initial) }
    val screens: List<Screen> get() = entries.map { it.screen }
    val top: StackEntry get() = entries.last()
    val size: Int get() = entries.size

    fun push(screen: Screen) {
        entries.add(StackEntry(nextId++, screen))
    }

    /** Closes the top screen; the bottom one stays. */
    fun pop(): Boolean {
        if (entries.size <= 1) return false
        entries.removeAt(entries.lastIndex)
        return true
    }

    /** Puts [screen] in the top screen's place. */
    fun replace(screen: Screen) {
        entries.removeAt(entries.lastIndex)
        push(screen)
    }

    fun popToRoot() {
        while (entries.size > 1) entries.removeAt(entries.lastIndex)
    }

    /** The stack as text, so it survives Android stopping the app (views.md "Opening screens"). */
    fun save(): String = json.encodeToString(SavedStack.serializer(), SavedStack(entries.toList(), nextId))

    @Serializable
    private class SavedStack(val entries: List<StackEntry>, val nextId: Long)

    companion object {
        private val json = Json { ignoreUnknownKeys = true }

        /** The stack [save] wrote, or null when the text does not read back as one. */
        fun restore(saved: String): BackStack? = try {
            val s = json.decodeFromString(SavedStack.serializer(), saved)
            if (s.entries.isEmpty() || s.entries.map { it.id }.toSet().size != s.entries.size) null
            else BackStack(s.entries, maxOf(s.nextId, s.entries.maxOf { it.id } + 1))
        } catch (e: Exception) {
            null
        }

        val Saver: Saver<BackStack, String> = Saver(save = { it.save() }, restore = { restore(it) })
    }
}

/** How the top of the stack changed. */
enum class NavDirection(
    /** How open the front screen is at the start (1 = covering the one below). */
    val from: Float,
    /** And at the end. */
    val to: Float,
) {
    /** A screen opened on top: it slides in from the right. */
    Push(0f, 1f),

    /** The top screen closed: it slides out to the right, uncovering the one below. */
    Pop(1f, 0f),

    /** A screen took the top one's place: it slides in like [Push]. */
    Replace(0f, 1f),
}

/** A change between two screens: [front] slides over [back]. */
data class NavTransition(val back: StackEntry, val front: StackEntry, val direction: NavDirection)

/** How the top changed from [before] to [after]; null when the same screen is on top. */
fun navDirection(before: List<StackEntry>, after: List<StackEntry>): NavDirection? {
    val was = before.lastOrNull() ?: return null
    val now = after.lastOrNull() ?: return null
    return when {
        was.id == now.id -> null
        before.any { it.id == now.id } -> NavDirection.Pop
        after.any { it.id == was.id } -> NavDirection.Push
        else -> NavDirection.Replace
    }
}

/** The transition between the shown stack [before] and the stack [after], or null with no change. */
fun navTransition(before: List<StackEntry>, after: List<StackEntry>): NavTransition? =
    when (val d = navDirection(before, after)) {
        null -> null
        NavDirection.Pop -> NavTransition(back = after.last(), front = before.last(), direction = d)
        else -> NavTransition(back = before.last(), front = after.last(), direction = d)
    }

/**
 * The entries composed right now: the hub at the bottom always (it stays alive underneath, views.md
 * "Opening screens"), then the two screens of a running transition, or else the top screen.
 * Bottom first, in drawing order.
 */
fun composedEntries(stack: List<StackEntry>, transition: NavTransition?): List<StackEntry> {
    val shown = if (transition != null) listOf(transition.back, transition.front) else listOfNotNull(stack.lastOrNull())
    return (listOfNotNull(stack.firstOrNull()) + shown).distinctBy { it.id }
}

/** How the two screens of a transition draw, at [open] (0 = front gone, 1 = front covering). */
data class NavLayers(
    /** The front screen's shift right, as a fraction of the width. */
    val frontShift: Float,
    val frontAlpha: Float,
    /** The back screen's shift (negative: left), as a fraction of the width. */
    val backShift: Float,
    /** The black veil over the back screen. */
    val backDim: Float,
)

/** How far the screen below moves left while covered. */
const val NavBackShift = 0.25f

/** How dark the screen below gets while covered. */
const val NavBackDim = 0.3f

/** The layers at [open]: a slide from the right, or with [reducedMotion] a cross-fade in place. */
fun navLayers(open: Float, reducedMotion: Boolean): NavLayers {
    val o = open.coerceIn(0f, 1f)
    return if (reducedMotion) NavLayers(frontShift = 0f, frontAlpha = o, backShift = 0f, backDim = 0f)
    else NavLayers(frontShift = 1f - o, frontAlpha = 1f, backShift = -NavBackShift * o, backDim = NavBackDim * o)
}

private val saverJson = Json { ignoreUnknownKeys = true }

/** Saves a serializable value with a screen's state, as text. */
fun <T> jsonSaver(serializer: KSerializer<T>): Saver<T, String> = Saver(
    save = { saverJson.encodeToString(serializer, it) },
    restore = { try { saverJson.decodeFromString(serializer, it) } catch (e: Exception) { null } },
)

/** True for the screen on top of the stack, the one Back acts on; false under it. */
val LocalScreenActive = compositionLocalOf { true }

/** Each of [entries] in its own saved state, keyed by its id, so its state comes back with it. */
@Composable
fun NavEntries(entries: List<StackEntry>, holder: SaveableStateHolder, content: @Composable (StackEntry) -> Unit) {
    for (e in entries) key(e.id) {
        holder.SaveableStateProvider(e.id) { content(e) }
    }
}

/** A back stack starting with [start], saved with the app's state so it survives Android stopping the app. */
@Composable
fun rememberBackStack(vararg start: Screen): BackStack =
    rememberSaveable(saver = BackStack.Saver) { BackStack(*start) }

/**
 * Shows [stack] (views.md "Opening screens"): the top screen, and during a change the two screens
 * sliding. Each entry keeps its saved state while it is on the stack; the bottom entry (the hub)
 * stays composed underneath, measured but not drawn. Back, and on Android 14 the back gesture, pops.
 */
@Composable
fun NavHost(stack: BackStack, modifier: Modifier = Modifier, content: @Composable (Screen) -> Unit) {
    val holder = rememberSaveableStateHolder()
    val reducedMotion = rememberReducedMotion()
    val scope = rememberCoroutineScope()
    // The stack as last shown at rest; a difference from the live stack is a running transition.
    var settled by remember { mutableStateOf(stack.entries.toList()) }
    // The predictive back gesture's preview of a pop, before it commits.
    var gesture by remember { mutableStateOf<NavTransition?>(null) }
    // The transition [open] describes; another one starts from its own start.
    var animating by remember { mutableStateOf<NavTransition?>(null) }
    val open = remember { Animatable(1f) }
    val transition by remember { derivedStateOf { navTransition(settled, stack.entries.toList()) ?: gesture } }

    LaunchedEffect(stack) {
        snapshotFlow { navTransition(settled, stack.entries.toList()) }.collectLatest { t ->
            if (t == null) return@collectLatest
            val after = stack.entries.toList()
            if (animating != t) {
                open.snapTo(t.direction.from)
                animating = t
            }
            open.animateTo(t.direction.to, tween(if (t.direction == NavDirection.Pop) 250 else 300, easing = FastOutSlowInEasing))
            val gone = settled.map { it.id }.toSet() - after.map { it.id }.toSet()
            settled = after
            animating = null
            gesture = null
            gone.forEach { holder.removeState(it) }
        }
    }

    PlatformPredictiveBackHandler(
        enabled = stack.size > 1,
        onProgress = { p ->
            val current = transition
            if (current == null || current == gesture) {
                if (gesture == null) {
                    val back = stack.entries[stack.size - 2]
                    gesture = NavTransition(back, stack.top, NavDirection.Pop)
                    animating = gesture
                }
                scope.launch { open.snapTo(1f - p) }
            }
        },
        onCancel = {
            val g = gesture
            if (g != null) scope.launch {
                open.animateTo(1f, tween(150))
                if (gesture == g && navTransition(settled, stack.entries.toList()) == null) {
                    gesture = null
                    animating = null
                }
            }
        },
        onBack = { stack.pop() },
    )

    fun openNow(): Float {
        val t = transition ?: return 1f
        return if (t == animating) open.value else t.direction.from
    }

    val topId = stack.top.id
    Box(modifier.fillMaxSize()) {
        NavEntries(composedEntries(stack.entries, transition), holder) { e ->
            val background = MaterialTheme.colorScheme.background
            Box(
                Modifier.fillMaxSize()
                    // Measured always, placed (and so drawn and touchable) only while shown.
                    .layout { m, c ->
                        val p = m.measure(c)
                        layout(p.width, p.height) {
                            val t = transition
                            val shown = if (t != null) e.id == t.back.id || e.id == t.front.id else e.id == stack.top.id
                            if (shown) p.place(0, 0)
                        }
                    }
                    .graphicsLayer {
                        val t = transition
                        if (t == null) {
                            translationX = 0f; alpha = 1f
                        } else {
                            val l = navLayers(openNow(), reducedMotion)
                            if (e.id == t.front.id) {
                                translationX = l.frontShift * size.width; alpha = l.frontAlpha
                            } else {
                                translationX = l.backShift * size.width; alpha = 1f
                            }
                        }
                    }
                    .drawWithContent {
                        drawContent()
                        val t = transition
                        if (t != null && e.id == t.back.id) {
                            val dim = navLayers(openNow(), reducedMotion).backDim
                            if (dim > 0f) drawRect(Color.Black.copy(alpha = dim))
                        }
                    }
                    .background(background),
            ) {
                val active = e.id == topId
                val focusManager = LocalFocusManager.current
                // A screen covered while it stays on the stack (the hub) lets go of focus and the
                // keyboard. Composed before the screen, so a newly opened screen can take focus after.
                LaunchedEffect(active) {
                    if (!active && stack.entries.any { it.id == e.id }) focusManager.clearFocus(force = true)
                }
                CompositionLocalProvider(LocalScreenActive provides active) {
                    NavScreen(e.screen, content)
                }
            }
        }
    }
}

/** One screen; its own restart scope, so a push does not recompose the screens under it. */
@Composable
private fun NavScreen(screen: Screen, content: @Composable (Screen) -> Unit) {
    content(screen)
}
