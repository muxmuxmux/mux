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
// where they fall on screen. WorldPeopleMap draws them under the people (graph.md "Layers").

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

/** One of the Photos layer's cells, counted by the core (gphotos.map_cells): its count, mean point and cover. */
@kotlinx.serialization.Serializable
data class GPhotosMapCell(val key: String = "", val lat: Double = 0.0, val lon: Double = 0.0, val count: Int = 0,
    val uri: String = "", val taken: Long = 0, val city: String = "")

@kotlinx.serialization.Serializable
private data class GPhotosMapCells(val cells: List<GPhotosMapCell> = emptyList())

/** The Photos layer's cells for [q]: counted in the core, only the viewport's (google-photos.md "Photos on the Map"). */
suspend fun Api.gphotosMapCells(q: PhotoCellQuery): List<GPhotosMapCell> =
    client.request<GPhotosMapCells>("gphotos.map_cells", buildJsonObject {
        put("person_id", q.personId); put("since", q.since); put("zoom", q.zoom)
        put("south", q.south); put("west", q.west); put("north", q.north); put("east", q.east)
    }).cells

/** The photos of [cells] (each listed once), newest first: what a tapped group of photos shows. */
suspend fun Api.gphotosCellPhotos(personId: Long, since: Long, cells: List<GPhotosMapCell>): List<GPhotosPersonPhoto> =
    cells.map { it.key.split('/').take(3).joinToString("/") }.distinct().flatMap { key ->
        client.request<GPhotosPersonPhotos>("gphotos.map_photos", buildJsonObject {
            put("person_id", personId); put("since", since); put("cell", key)
        }).photos
    }.distinctBy { it.uri.ifBlank { "t${it.taken}/${it.city}" } }.sortedByDescending { it.taken }

/** The time ranges the layer offers, with how far back each reaches in milliseconds (0: all). */
val PhotoRanges = listOf("All time" to 0L, "Last 12 months" to 365L * 86_400_000, "Last 5 years" to 5 * 365L * 86_400_000)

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
