package io.most.shared

import kotlin.math.PI
import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt

// A map cluster as a round blob of every member's face (graph.md "Clusters are blobs of faces"):
// plain geometry, so the packing is cheap to test.

/** The face size in dp for a blob of [n] people: 30 up to 8 people, a little smaller beyond, never under 16. */
fun blobFaceDp(n: Int): Float = if (n <= 8) 30f else (30f * (8f / n).pow(0.22f)).coerceAtLeast(16f)

/** The gap between neighbouring faces, as a share of the face size. */
const val BlobGap = 0.1f

/** A blob's faces: each face's centre offset from the blob's centre, and the blob's radius, in the face's units. */
class BlobLayout(val x: FloatArray, val y: FloatArray, val radius: Float) {
    val size: Int get() = x.size
}

/** How many faces ring [i] (1 and up) holds when ring radii step by [pitch]: neighbours at least a pitch apart. */
fun blobRingCapacity(i: Int): Int = floor(PI / asin(1.0 / (2 * i)) + 1e-9).toInt()

/**
 * Packs [n] faces of diameter [face] into a round blob: one in the middle, then concentric rings a
 * face and a gap apart, each as full as it can be without overlaps, the outermost spread evenly.
 * Two faces sit side by side and three in a triangle. The radius grows with √n.
 */
fun blobLayout(n: Int, face: Float): BlobLayout {
    val p = face * (1 + BlobGap)
    val x = FloatArray(n)
    val y = FloatArray(n)
    when (n) {
        0 -> return BlobLayout(x, y, 0f)
        1 -> return BlobLayout(x, y, face / 2)
        2 -> { x[0] = -p / 2; x[1] = p / 2; return BlobLayout(x, y, p / 2 + face / 2) }
        3 -> {
            val r = p / sqrt(3f)
            for (k in 0 until 3) {
                val a = -PI / 2 + k * 2 * PI / 3
                x[k] = (r * cos(a)).toFloat(); y[k] = (r * sin(a)).toFloat()
            }
            return BlobLayout(x, y, r + face / 2)
        }
    }
    var placed = 1 // the middle one stays at (0, 0)
    var ring = 0
    while (placed < n) {
        ring++
        val count = min(blobRingCapacity(ring), n - placed)
        val r = ring * p
        val turn = ring * 0.5
        for (k in 0 until count) {
            val a = turn + k * 2 * PI / count
            x[placed + k] = (r * cos(a)).toFloat()
            y[placed + k] = (r * sin(a)).toFloat()
        }
        placed += count
    }
    return BlobLayout(x, y, ring * p + face / 2)
}

/**
 * How much each blob is scaled so neighbours don't overlap: for each pair closer than their radii
 * and [gap], both shrink to fit, to no less than [minScale]. [cx], [cy] are centres, [radii] radii.
 */
fun fitBlobScales(cx: FloatArray, cy: FloatArray, radii: FloatArray, gap: Float, minScale: Float = 0.5f): FloatArray {
    val n = cx.size
    val s = FloatArray(n) { 1f }
    for (i in 0 until n) for (j in i + 1 until n) {
        val dx = cx[i] - cx[j]
        val dy = cy[i] - cy[j]
        val d = sqrt(dx * dx + dy * dy)
        val need = radii[i] + radii[j] + gap
        if (d >= need) continue
        val k = max(minScale, (d - gap).coerceAtLeast(0f) / (radii[i] + radii[j]))
        s[i] = min(s[i], k)
        s[j] = min(s[j], k)
    }
    return s
}

/** The face in a blob under a point ([dx], [dy] from the blob's centre, in the same units), or -1. */
fun blobFaceAt(layout: BlobLayout, face: Float, dx: Float, dy: Float): Int {
    var best = -1
    var bestD = Float.MAX_VALUE
    for (k in 0 until layout.size) {
        val ex = layout.x[k] - dx
        val ey = layout.y[k] - dy
        val d = ex * ex + ey * ey
        if (d < bestD) { bestD = d; best = k }
    }
    // Within the face, or within the gap around it.
    return if (best >= 0 && bestD <= (face * (0.5f + BlobGap)).let { it * it }) best else -1
}

/**
 * The person-zoom grouping as blobs: people who share a city (the same point) become one blob there
 * (graph.md "Clusters by zoom"). Other groupings are already one blob per cluster.
 */
fun personBlobs(clusters: List<GraphMapCluster>): List<GraphMapCluster> =
    clusters.groupBy { "${(it.lat * 1000).toLong()},${(it.lon * 1000).toLong()}" }.values.map { list ->
        if (list.size == 1) list[0]
        else GraphMapCluster("city:" + list.first().key, "", list.first().lat, list.first().lon, list.sumOf { it.count }, list.flatMap { it.people })
    }
