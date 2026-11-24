package io.most.shared

import kotlin.math.abs
import kotlin.math.sqrt
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.time.TimeSource

/** The Graph page (graph.md "Graph page"): Barnes–Hut, filters, selection and share branding. Data is made up. */
class GraphPageTest {
    private fun points(n: Int, seed: Int = 7): Pair<FloatArray, FloatArray> {
        val r = Random(seed)
        // Clumps, like circles, plus some loners.
        val x = FloatArray(n); val y = FloatArray(n)
        for (i in 0 until n) {
            val c = i % 9
            x[i] = (c % 3) * 400f + r.nextFloat() * 160f - 80f
            y[i] = (c / 3) * 400f + r.nextFloat() * 160f - 80f
        }
        return x to y
    }

    /** The quadtree push matches the exact all-pairs push within a few percent of its size. */
    @Test
    fun barnesHutMatchesBruteForce() {
        for (n in listOf(2, 7, 150, 900)) {
            val (x, y) = points(n)
            val bx = FloatArray(n); val by = FloatArray(n); val ex = FloatArray(n); val ey = FloatArray(n)
            repulsionBrute(x, y, 900f, ex, ey)
            repulsion(x, y, 900f, 0.9f, bx, by)
            var errSum = 0.0; var magSum = 0.0
            for (i in 0 until n) {
                errSum += sqrt(((bx[i] - ex[i]) * (bx[i] - ex[i]) + (by[i] - ey[i]) * (by[i] - ey[i])).toDouble())
                magSum += sqrt((ex[i] * ex[i] + ey[i] * ey[i]).toDouble())
            }
            assertTrue(errSum <= 0.08 * magSum + 1e-3, "n=$n: error $errSum vs size $magSum")
            // Theta 0 opens every cell: exact.
            repulsion(x, y, 900f, 0f, bx, by)
            for (i in 0 until n) assertTrue(abs(bx[i] - ex[i]) < 1e-2f && abs(by[i] - ey[i]) < 1e-2f, "exact at $i")
        }
    }

    /** People at one point still push apart (no division by zero, nothing NaN). */
    @Test
    fun coincidentPeople() {
        val x = FloatArray(5) { 10f }; val y = FloatArray(5) { 10f }
        val fx = FloatArray(5); val fy = FloatArray(5)
        repulsion(x, y, 900f, 0.9f, fx, fy)
        for (i in 0 until 5) assertTrue(fx[i].isFinite() && fy[i].isFinite())
    }

    /** People start next to their circle, so circles are apart before any tick. */
    @Test
    fun startsGroupedByCircle() {
        val nodes = (1L..60L).map { ForceNode(it, "P$it", group = it % 3) }
        val s = ForceSim(nodes, emptyList())
        fun centre(g: Long): Pair<Float, Float> {
            val ids = nodes.filter { it.group == g }.map { s.indexOf(it.id) }
            return ids.map { s.x[it] }.average().toFloat() to ids.map { s.y[it] }.average().toFloat()
        }
        fun spread(g: Long): Float {
            val (cx, cy) = centre(g)
            return nodes.filter { it.group == g }.map { s.indexOf(it.id) }.maxOf { sqrt((s.x[it] - cx) * (s.x[it] - cx) + (s.y[it] - cy) * (s.y[it] - cy)) }
        }
        val (ax, ay) = centre(0); val (bx, by) = centre(1)
        assertTrue(sqrt((ax - bx) * (ax - bx) + (ay - by) * (ay - by)) > spread(0), "circles start apart")
        // The warm-up leaves the last part of the settle to animate.
        s.warmUp()
        assertTrue(s.alpha > ForceSim.AlphaMin && s.alpha <= ForceSim.WarmUpStop + 0.05f, "alpha after warm-up ${s.alpha}")
    }

    /** A step for 2,000 people stays well under a frame budget's worth of work. */
    @Test
    fun tickAtTwoThousand() {
        val r = Random(3)
        val nodes = (1L..2000L).map { ForceNode(it, "P$it", group = it % 12) }
        val links = (1..6000).map { ForceLink(r.nextLong(1, 2001), r.nextLong(1, 2001), r.nextFloat() + 0.1f) }
        val s = ForceSim(nodes, links)
        repeat(3) { s.tick() } // warm the JIT
        val start = TimeSource.Monotonic.markNow()
        repeat(10) { s.tick() }
        val perTick = start.elapsedNow().inWholeMilliseconds / 10.0
        println("ForceSim tick at 2000 people: $perTick ms")
        assertTrue(perTick < 250.0, "tick $perTick ms")
        for (i in 0 until s.n) assertTrue(s.x[i].isFinite() && s.y[i].isFinite())
    }

    private val net = GraphNetwork("on",
        nodes = listOf(
            GraphNetworkNode(GraphPerson(1, "Alice"), circle = 1, strength = 5.0, networks = listOf("whatsapp"), tier = "engaged",
                starred = true, city = "Ottawa", country = "CA", profiles = listOf("work")),
            GraphNetworkNode(GraphPerson(2, "Bob"), circle = 1, strength = 3.0, networks = listOf("telegram", "whatsapp"), tier = "engaged"),
            GraphNetworkNode(GraphPerson(3, "Carol"), circle = 2, strength = 2.0, networks = listOf("email"), tier = "card", city = "Ottawa", country = "CA"),
            GraphNetworkNode(GraphPerson(4, "Dave"), circle = 2, strength = 1.0, networks = listOf("telegram"), tier = "engaged", cadenceDays = 30,
                profiles = listOf("work")),
        ),
        links = listOf(GraphNetworkLink(1, 2, 2.0), GraphNetworkLink(2, 3, 0.5), GraphNetworkLink(3, 4, 1.5)),
        total = 4,
        circles = listOf(GraphNetworkCircle(1, "Book club", 2), GraphNetworkCircle(2, "Work", 2)))

    private fun ids(n: GraphNetwork) = n.nodes.map { it.person.id }.toSet()

    @Test
    fun filters() {
        assertEquals(setOf(1L, 2L, 3L, 4L), ids(applyNetworkFilters(net, NetworkFilters())))
        assertEquals(setOf(2L, 4L), ids(applyNetworkFilters(net, NetworkFilters(networks = setOf("telegram")))))
        assertEquals(setOf(3L, 4L), ids(applyNetworkFilters(net, NetworkFilters(circles = setOf(2L)))))
        assertEquals(setOf(1L, 4L), ids(applyNetworkFilters(net, NetworkFilters(profile = "work"))))
        assertEquals(setOf(1L, 2L, 4L), ids(applyNetworkFilters(net, NetworkFilters(chatOnly = true))))
        assertEquals(setOf(1L, 4L), ids(applyNetworkFilters(net, NetworkFilters(keepInTouchOnly = true))))
        assertEquals(setOf(1L, 3L), ids(applyNetworkFilters(net, NetworkFilters(place = "city:Ottawa"))))
        assertEquals(setOf(1L, 2L), ids(applyNetworkFilters(net, NetworkFilters(maxPeople = 2))))
        // A minimum strength drops weak links, and people left with none.
        val strong = applyNetworkFilters(net, NetworkFilters(minStrength = 1.0))
        assertEquals(2, strong.links.size)
        assertEquals(setOf(1L, 2L, 3L, 4L), ids(strong))
        assertEquals(setOf(1L, 2L), ids(applyNetworkFilters(net, NetworkFilters(minStrength = 1.8))))
        // Hops from the selection.
        assertEquals(setOf(1L, 2L), ids(applyNetworkFilters(net, NetworkFilters(hops = 1), selectedId = 1)))
        assertEquals(setOf(1L, 2L, 3L), ids(applyNetworkFilters(net, NetworkFilters(hops = 2), selectedId = 1)))
        // Links only between people still shown.
        val work = applyNetworkFilters(net, NetworkFilters(profile = "work"))
        assertTrue(work.links.isEmpty())
        assertTrue(!NetworkFilters(spacing = 2f).narrowing)
        assertTrue(NetworkFilters(chatOnly = true).narrowing)
        val choices = filterChoices(net)
        assertEquals(listOf("email", "telegram", "whatsapp"), choices.networks)
        assertTrue(choices.places.any { it.first == "city:Ottawa" } && choices.places.any { it.first == "country:CA" })
        assertEquals(2.0, choices.maxStrength)
    }

    @Test
    fun searchAndSelection() {
        assertEquals(listOf("Bob"), searchNetwork(net.nodes, "bo").map { it.person.name })
        // Names that start with the query first, then the most connected.
        assertEquals(listOf("Alice", "Carol", "Dave"), searchNetwork(net.nodes, "a").map { it.person.name })
        assertTrue(searchNetwork(net.nodes, "  ").isEmpty())
        val links = forceDataOf(net).second
        assertEquals(setOf(2L, 1L, 3L), neighbourhood(links, 2))
        assertEquals(setOf(4L, 3L), neighbourhood(links, 4))
        assertTrue(neighbourhood(links, null).isEmpty())
        // Everyone is drawn at least the old picked size; a picked person larger.
        assertEquals(26f, forceRadius(0f, false))
        assertTrue(forceRadius(1f, false) > 26f && forceRadius(0f, true) > forceRadius(1f, false))
    }

    @Test
    fun shareBranding() {
        assertEquals("most", ShareBrand.Wordmark)
        assertTrue(ShareBrand.Footer.contains("most"))
        assertEquals(androidx.compose.ui.Alignment.TopStart, ShareBrand.WordmarkAlignment)
        assertEquals(androidx.compose.ui.Alignment.BottomCenter, ShareBrand.FooterAlignment)
    }
}
