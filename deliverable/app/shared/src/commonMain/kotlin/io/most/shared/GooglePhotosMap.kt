package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.math.floor
import kotlin.math.roundToInt

// The Map's Photos layer (google-photos.md "Photos on the Map"): photos with a place, clustered by
// where they fall on screen, each cluster a thumbnail with a count; tapping one lists its photos.

/** The photos with a place, newest first: everyone's, or [personId]'s, taken from [since] on. */
suspend fun Api.gphotosMapPhotos(personId: Long = 0, since: Long = 0): GPhotosPersonPhotos =
    client.request("gphotos.map_photos", buildJsonObject { put("person_id", personId); put("since", since) })

/**
 * Groups points by a square grid of [cell] pixels, so photos close on screen form one cluster. The
 * groups keep the points' order (newest first), and are ordered by their first point.
 */
fun clusterScreen(xs: DoubleArray, ys: DoubleArray, cell: Double): List<List<Int>> {
    val groups = LinkedHashMap<Pair<Int, Int>, MutableList<Int>>()
    for (i in xs.indices) {
        val key = floor(xs[i] / cell).toInt() to floor(ys[i] / cell).toInt()
        groups.getOrPut(key) { mutableListOf() }.add(i)
    }
    return groups.values.toList()
}

/** The time ranges the layer offers, with how far back each reaches in milliseconds (0: all). */
val PhotoRanges = listOf("All time" to 0L, "Last 12 months" to 365L * 86_400_000, "Last 5 years" to 5 * 365L * 86_400_000)

/** The layer over the map: one thumbnail per cluster, with its count; [onCluster] gets its photos. */
@Composable
fun PhotosMapLayer(api: Api, photos: List<GPhotosPersonPhoto>, camera: GeoCamera, modifier: Modifier = Modifier,
    onCluster: (List<GPhotosPersonPhoto>) -> Unit) {
    if (photos.isEmpty()) return
    val density = LocalDensity.current
    val tilePx = with(density) { 256.dp.toPx().toDouble() }
    val thumb = 48.dp
    val thumbPx = with(density) { thumb.toPx() }
    BoxWithConstraints(modifier.fillMaxSize()) {
        val w = with(density) { maxWidth.toPx().toDouble() }
        val h = with(density) { maxHeight.toPx().toDouble() }
        val proj = MapProjection(camera, tilePx, w, h)
        val pts = photos.map { proj.point(it.lat, it.lon) }
        val clusters = clusterScreen(pts.map { it.first }.toDoubleArray(), pts.map { it.second }.toDoubleArray(), thumbPx * 1.3)
        for (c in clusters) {
            val x = c.sumOf { pts[it].first } / c.size
            val y = c.sumOf { pts[it].second } / c.size
            if (x < -thumbPx || y < -thumbPx || x > w + thumbPx || y > h + thumbPx) continue
            val members = c.map { photos[it] }
            val cover = members.firstOrNull { it.uri.isNotBlank() }
            androidx.compose.runtime.key(members.first().uri + members.first().taken) {
                Box(Modifier.offset { IntOffset((x - thumbPx / 2).roundToInt(), (y - thumbPx / 2).roundToInt()) }.size(thumb)
                    .clip(RoundedCornerShape(8.dp)).border(2.dp, Color.White, RoundedCornerShape(8.dp))
                    .background(MaterialTheme.colorScheme.secondaryContainer).clickable { onCluster(members) }) {
                    if (cover != null) {
                        val img by produceState<ImageBitmap?>(null, cover.uri) { value = avatarBitmap(api, "mxc://most.local/" + cover.uri, 144) }
                        img?.let { Image(it, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize()) }
                    }
                    if (members.size > 1) {
                        Text("${members.size}", color = Color.White, fontSize = 10.sp, modifier = Modifier.align(Alignment.BottomEnd)
                            .background(Color.Black.copy(alpha = 0.6f), RoundedCornerShape(topStart = 6.dp)).padding(horizontal = 4.dp))
                    }
                }
            }
        }
    }
}

/** A cluster's or a place's photos as a grid: thumbnails open the in-app viewer; others are dated cards. */
@Composable
fun PhotoGrid(api: Api, photos: List<GPhotosPersonPhoto>, modifier: Modifier = Modifier) {
    val viewable = viewerPhotos(photos)
    LazyVerticalGrid(GridCells.Adaptive(96.dp), modifier.fillMaxWidth().heightIn(max = 480.dp).padding(horizontal = 12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        items(photos, key = { it.uri.ifBlank { "t" + it.taken } }) { p ->
            if (p.uri.isNotBlank()) {
                val img by produceState<ImageBitmap?>(null, p.uri) { value = avatarBitmap(api, "mxc://most.local/" + p.uri, 288) }
                Box(Modifier.size(96.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                    .clickable { MediaViewerState.openList(viewable, viewable.indexOfFirst { it.key == "gp:" + p.uri }) }) {
                    img?.let { Image(it, contentDescription = photoCaption(p), contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize()) }
                }
            } else {
                Box(Modifier.size(96.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant).padding(6.dp),
                    contentAlignment = Alignment.Center) {
                    Text(photoCaption(p) + if (p.people.isNotEmpty()) "\n" + p.people.joinToString(", ") { it.name.substringBefore(' ') } else "",
                        style = MaterialTheme.typography.labelSmall, textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}
