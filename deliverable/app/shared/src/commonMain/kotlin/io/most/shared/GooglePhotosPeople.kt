package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.foundation.Image
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Photos with a person (google-photos.md "Photos with a person"): the photos a person is tagged in,
// from the phone when matched, else a placeholder with the date and city.

@Serializable
data class GPhotosPersonPhoto(val uri: String = "", val taken: Long = 0, val city: String = "")

@Serializable
data class GPhotosPersonPhotos(val photos: List<GPhotosPersonPhoto> = emptyList(), val total: Int = 0)

/** A person's photos, or with [other] set the photos both are tagged in. */
suspend fun Api.gphotosPersonPhotos(personId: Long, other: Long = 0, limit: Int = 60): GPhotosPersonPhotos =
    client.request("gphotos.person_photos", buildJsonObject { put("person_id", personId); put("other", other); put("limit", limit) })

/** Accept (or Not right) on a person's city inferred from photos. */
suspend fun Api.graphPhotoHome(personId: Long, city: String, accept: Boolean) {
    client.call("graph.photo_home", buildJsonObject { put("person_id", personId); put("city", city); put("accept", accept) })
}

/** A placeholder's caption: "4 Jul 2019 · Vienna". */
fun photoCaption(p: GPhotosPersonPhoto): String {
    val d = localParts(p.taken)
    return listOf("${d.day} ${listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")[d.month - 1]} ${d.year}", p.city)
        .filter { it.isNotBlank() }.joinToString(" · ")
}

/** The title of the strip: "Photos with Alice" or, for a link, "12 photos together". */
fun photosTitle(firstName: String, total: Int, together: Boolean): String = when {
    together -> if (total == 1) "1 photo together" else "$total photos together"
    else -> "Photos with $firstName · $total"
}

/** "Photos with <name>" on the profile, or the photos two people share with [other]. Nothing when there are none. */
@Composable
fun GPhotosPersonStrip(api: Api, personId: Long, name: String, other: Long = 0) {
    var showAll by remember(personId, other) { mutableStateOf(false) }
    val data by produceState<GPhotosPersonPhotos?>(null, personId, other, showAll) {
        value = runCatching { api.gphotosPersonPhotos(personId, other, if (showAll) 1000 else 60) }.getOrNull()
    }
    val media by GPhotosHook.mediaAccess.collectAsState()
    val d = data ?: return
    if (d.total == 0) return
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
        if (other != 0L || LocalShowSectionTitle.current) {
            Text(photosTitle(name.substringBefore(' '), d.total, other != 0L), style = MaterialTheme.typography.titleSmall)
        }
        if (!media && GPhotosHook.matchPhotos != null && d.photos.none { it.uri.isNotBlank() }) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Allow photo access to see the photos on this phone.", style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.weight(1f))
                TextButton(onClick = { GPhotosHook.matchPhotos?.invoke() }) { Text("Allow photo access") }
            }
        }
        Row(Modifier.horizontalScroll(rememberScrollState()).padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (p in d.photos) PhotoTile(api, p)
        }
        if (!showAll && d.total > d.photos.size) TextButton(onClick = { showAll = true }) { Text("Show all ${d.total}") }
    }
}

@Composable
private fun PhotoTile(api: Api, p: GPhotosPersonPhoto) {
    val shape = RoundedCornerShape(8.dp)
    if (p.uri.isNotBlank()) {
        val image by produceState<ImageBitmap?>(null, p.uri) { value = avatarBitmap(api, "mxc://most.local/" + p.uri, 288) }
        Box(Modifier.size(96.dp).clip(shape).background(MaterialTheme.colorScheme.surfaceVariant)
            .clickable { GPhotosHook.openPhoto?.invoke(p.uri) }) {
            image?.let { Image(it, contentDescription = photoCaption(p), contentScale = ContentScale.Crop, modifier = Modifier.size(96.dp)) }
        }
    } else {
        // Not on this phone: the date and the city.
        Box(Modifier.size(96.dp).clip(shape).background(MaterialTheme.colorScheme.surfaceVariant).padding(6.dp),
            contentAlignment = Alignment.Center) {
            Text(photoCaption(p), style = MaterialTheme.typography.labelSmall, textAlign = TextAlign.Center,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
