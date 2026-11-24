package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.sp
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.math.sqrt

// A live, draggable picture of people and their links (graph.md "Graph page" and "Connections"):
// people push each other apart, links pull them together like springs, and the picture settles.
// Dragging a person pulls their links along and wakes the picture up again.

/** One person on a force graph. [group] picks their colour (their circle); [weight] their size. */
data class ForceNode(val id: Long, val name: String, val avatar: String = "", val group: Long = 0, val weight: Float = 1f)

/** A link between two people, [weight] its strength (thicker and shorter when stronger). */
data class ForceLink(val a: Long, val b: Long, val weight: Float = 1f)

/**
 * The simulation: positions and speeds in world units, around (0, 0). [pinnedId] stays fixed at
 * the centre (a profile's person). Plain arrays, so a frame for a few hundred people stays cheap.
 */
class ForceSim(val nodes: List<ForceNode>, links: List<ForceLink>, val pinnedId: Long? = null) {
    val n = nodes.size
    val x = FloatArray(n)
    val y = FloatArray(n)
    private val vx = FloatArray(n)
    private val vy = FloatArray(n)
    private val index = HashMap<Long, Int>(n * 2).also { m -> nodes.forEachIndexed { i, node -> m[node.id] = i } }
    val linkA: IntArray
    val linkB: IntArray
    val linkW: FloatArray
    private val degree = IntArray(n)
    /** The person being dragged, held where the finger is. */
    var held: Int = -1
    var heldX = 0f
    var heldY = 0f
    /** How lively the picture is; it cools towards 0 and stops below [AlphaMin]. */
    var alpha = 1f

    init {
        val ls = links.mapNotNull { l -> val a = index[l.a]; val b = index[l.b]; if (a == null || b == null || a == b) null else Triple(a, b, l.weight) }
        linkA = IntArray(ls.size) { ls[it].first }
        linkB = IntArray(ls.size) { ls[it].second }
        val maxW = ls.maxOfOrNull { it.third }?.coerceAtLeast(0.01f) ?: 1f
        linkW = FloatArray(ls.size) { (ls[it].third / maxW).coerceIn(0.05f, 1f) }
        for (i in ls.indices) { degree[linkA[i]]++; degree[linkB[i]]++ }
        // Start on a spiral, so the first frames unfold instead of exploding from one point.
        for (i in 0 until n) {
            val r = 12f * sqrt(i + 0.5f)
            val a = i * 2.39996f
            x[i] = r * cos(a)
            y[i] = r * sin(a)
        }
        pinnedId?.let { id -> index[id]?.let { x[it] = 0f; y[it] = 0f } }
    }

    fun indexOf(id: Long): Int = index[id] ?: -1

    val active: Boolean get() = alpha > AlphaMin || held >= 0

    /** Wakes the picture up, as when a person is grabbed. */
    fun reheat(to: Float = 0.3f) { alpha = max(alpha, to) }

    /** One step of the simulation. */
    fun tick() {
        // Links pull towards their rest length; a stronger link is shorter and stiffer.
        for (k in linkA.indices) {
            val a = linkA[k]
            val b = linkB[k]
            val dx = x[b] + vx[b] - x[a] - vx[a]
            val dy = y[b] + vy[b] - y[a] - vy[a]
            val d = sqrt(dx * dx + dy * dy).coerceAtLeast(0.01f)
            val rest = LinkLength * (1.4f - 0.7f * linkW[k])
            val strength = (0.08f + 0.5f * linkW[k]) / min(degree[a], degree[b]).coerceAtLeast(1)
            val f = (d - rest) / d * alpha * strength
            val bias = degree[a].toFloat() / (degree[a] + degree[b])
            vx[b] -= dx * f * bias; vy[b] -= dy * f * bias
            vx[a] += dx * f * (1 - bias); vy[a] += dy * f * (1 - bias)
        }
        // Everyone pushes everyone apart, gently with distance.
        for (i in 0 until n) for (j in i + 1 until n) {
            var dx = x[j] - x[i]
            var dy = y[j] - y[i]
            var d2 = dx * dx + dy * dy
            if (d2 < 1f) { dx = (i - j) * 0.01f + 0.5f; dy = 0.5f; d2 = dx * dx + dy * dy }
            if (d2 > MaxReach * MaxReach) continue
            val f = Charge * alpha / d2
            vx[i] -= dx * f; vy[i] -= dy * f
            vx[j] += dx * f; vy[j] += dy * f
        }
        // A soft pull to the middle keeps separate circles on screen.
        for (i in 0 until n) {
            vx[i] -= x[i] * Gravity * alpha
            vy[i] -= y[i] * Gravity * alpha
        }
        for (i in 0 until n) {
            when {
                i == held -> { x[i] = heldX; y[i] = heldY; vx[i] = 0f; vy[i] = 0f }
                pinnedId != null && nodes[i].id == pinnedId -> { x[i] = 0f; y[i] = 0f; vx[i] = 0f; vy[i] = 0f }
                else -> {
                    vx[i] *= Friction; vy[i] *= Friction
                    x[i] += vx[i]; y[i] += vy[i]
                }
            }
        }
        alpha += (if (held >= 0) 0.3f - alpha else -alpha) * Cooling
    }

    /** Runs the picture until it settles, for tests and a quick first layout. */
    fun settle(maxTicks: Int = 400) { var t = 0; while (alpha > AlphaMin && t++ < maxTicks) tick() }

    companion object {
        const val LinkLength = 70f
        const val Charge = 900f
        const val MaxReach = 600f
        const val Gravity = 0.03f
        const val Friction = 0.6f
        const val Cooling = 0.0228f
        const val AlphaMin = 0.004f
    }
}

/** The colours circles are drawn in; the same circle is always the same colour. */
private val GroupColours = listOf(
    Color(0xFF1E88E5), Color(0xFFE53935), Color(0xFF43A047), Color(0xFFFB8C00), Color(0xFF8E24AA),
    Color(0xFF00ACC1), Color(0xFFD81B60), Color(0xFF7CB342), Color(0xFF5E35B1), Color(0xFF6D4C41),
)

fun forceGroupColour(group: Long): Color = GroupColours[(((group % GroupColours.size) + GroupColours.size) % GroupColours.size).toInt()]

/**
 * A live force graph. Drag a person to pull them and their links around; drag the background to
 * pan, pinch to zoom; tap a person for [onTap]. Pictures load as they come; names show once people
 * are big enough on screen, and always for [highlightId].
 */
@Composable
fun ForceGraphView(api: Api, nodes: List<ForceNode>, links: List<ForceLink>, modifier: Modifier = Modifier, pinnedId: Long? = null,
    highlightId: Long? = null, onTap: (ForceNode) -> Unit) {
    val sim = remember(nodes, links, pinnedId) { ForceSim(nodes, links, pinnedId) }
    var frame by remember { mutableIntStateOf(0) }
    var scale by remember(sim) { mutableStateOf(1f) }
    var pan by remember(sim) { mutableStateOf(Offset.Zero) }
    val pictures = remember(nodes) { mutableStateMapOf<Long, ImageBitmap>() }
    val reducedMotion = rememberReducedMotion()
    val measurer = rememberTextMeasurer()
    val lineColour = androidx.compose.material3.MaterialTheme.colorScheme.onSurface
    val labelColour = androidx.compose.material3.MaterialTheme.colorScheme.onSurface
    val surface = androidx.compose.material3.MaterialTheme.colorScheme.surface
    LaunchedEffect(nodes) {
        // The most connected first, so the pictures people look at load first.
        for (node in nodes.sortedByDescending { it.weight }) {
            if (node.avatar.isBlank()) continue
            avatarBitmap(api, node.avatar, 96)?.let { pictures[node.id] = it }
        }
    }
    LaunchedEffect(sim) {
        // With reduced motion the picture is laid out at once and only moves when dragged.
        if (reducedMotion) { sim.settle(); frame++ }
        while (true) {
            withFrameNanos { }
            if (sim.active) { sim.tick(); frame++ }
        }
    }
    fun radius(node: ForceNode, big: Boolean): Float = (if (big) 26f else 12f + 10f * node.weight.coerceIn(0f, 1f))
    Canvas(modifier.pointerInput(sim) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            val centre = Offset(size.width / 2f, size.height / 2f)
            fun toWorld(p: Offset) = (p - centre - pan) / scale
            val w = toWorld(down.position)
            var hit = -1
            var best = Float.MAX_VALUE
            for (i in 0 until sim.n) {
                val dx = sim.x[i] - w.x
                val dy = sim.y[i] - w.y
                val d = sqrt(dx * dx + dy * dy)
                val r = radius(sim.nodes[i], sim.nodes[i].id == pinnedId) + 10f / scale
                if (d <= r && d < best) { best = d; hit = i }
            }
            var moved = 0f
            if (hit >= 0) {
                sim.held = hit; sim.heldX = sim.x[hit]; sim.heldY = sim.y[hit]; sim.reheat()
                while (true) {
                    val ev = awaitPointerEvent()
                    val ch = ev.changes.firstOrNull { it.id == down.id } ?: break
                    if (!ch.pressed) break
                    val d = ch.positionChange()
                    moved += d.getDistance()
                    val p = toWorld(ch.position)
                    sim.heldX = p.x; sim.heldY = p.y
                    ch.consume()
                }
                sim.held = -1
                if (moved < 12f) onTap(sim.nodes[hit])
            } else {
                while (true) {
                    val ev = awaitPointerEvent()
                    if (ev.changes.none { it.pressed }) break
                    val z = ev.calculateZoom()
                    val c = ev.calculateCentroid(useCurrent = true)
                    val p = ev.calculatePan()
                    moved += p.getDistance()
                    val ns = (scale * z).coerceIn(0.2f, 4f)
                    // Zoom around the fingers, then follow the pan.
                    if (c != Offset.Unspecified) pan = (pan + centre - c) * (ns / scale) - centre + c
                    scale = ns
                    pan += p
                    ev.changes.forEach { it.consume() }
                }
            }
        }
    }) {
        @Suppress("UNUSED_EXPRESSION") frame
        val centre = Offset(size.width / 2f, size.height / 2f) + pan
        fun at(i: Int) = Offset(centre.x + sim.x[i] * scale, centre.y + sim.y[i] * scale)
        for (k in sim.linkA.indices) {
            val a = sim.linkA[k]
            val b = sim.linkB[k]
            val same = sim.nodes[a].group == sim.nodes[b].group
            val c = if (same) forceGroupColour(sim.nodes[a].group).copy(alpha = 0.45f) else lineColour.copy(alpha = 0.18f)
            drawLine(c, at(a), at(b), strokeWidth = (1f + 3.5f * sim.linkW[k]) * scale.coerceIn(0.5f, 1.5f))
        }
        val showNames = scale >= 0.9f && sim.n <= 400
        for (i in 0 until sim.n) {
            val node = sim.nodes[i]
            val big = node.id == pinnedId || node.id == highlightId
            val r = radius(node, big) * scale
            val p = at(i)
            if (p.x < -r || p.y < -r || p.x > size.width + r || p.y > size.height + r) continue
            val ring = forceGroupColour(node.group)
            drawCircle(surface, r + 2.5f, p)
            drawCircle(ring, r + 1.5f, p)
            val pic = pictures[node.id]
            if (pic != null) {
                val clip = Path().apply { addOval(androidx.compose.ui.geometry.Rect(p, r)) }
                clipPath(clip) {
                    drawImage(pic, srcOffset = IntOffset.Zero, srcSize = IntSize(pic.width, pic.height),
                        dstOffset = IntOffset((p.x - r).roundToInt(), (p.y - r).roundToInt()), dstSize = IntSize((2 * r).roundToInt(), (2 * r).roundToInt()))
                }
            } else {
                drawCircle(ring.copy(alpha = 0.85f), r, p)
                if (r >= 7f) {
                    val t = measurer.measure(node.name.take(1).uppercase(), TextStyle(color = Color.White, fontSize = (r * 0.9f / density).sp))
                    drawText(t, topLeft = Offset(p.x - t.size.width / 2f, p.y - t.size.height / 2f))
                }
            }
            if (big) drawCircle(ring, r + 4f, p, style = Stroke(width = 2.5f))
            if (big || (showNames && r >= 14f)) {
                val label = measurer.measure(node.name.substringBefore(' ').take(14), TextStyle(color = labelColour, fontSize = 10.sp))
                drawText(label, topLeft = Offset(p.x - label.size.width / 2f, p.y + r + 3f))
            }
        }
    }
}
