package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The Google Photos people list (the rail's Google Photos entry) and a person's photo timeline
// (google-photos.md "Photos with a person"). Photos load lazily as MediaStore thumbnails; nothing
// is copied.

@Serializable
data class GPhotosPersonRow(val personId: Long = 0, val name: String = "", val avatar: String = "", val photos: Int = 0,
    val first: Long = 0, val last: Long = 0, val topPlace: String = "")

@Serializable
private data class GPhotosPeopleList(val people: List<GPhotosPersonRow> = emptyList())

suspend fun Api.gphotosPeople(sort: String = ""): List<GPhotosPersonRow> =
    client.request<GPhotosPeopleList>("gphotos.people", buildJsonObject { put("sort", sort) }).people

private val monthShort = listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")

private fun dayLabel(ms: Long): String = localParts(ms).let { "${it.day} ${monthShort[it.month - 1]} ${it.year}" }

private fun monthLabel(ms: Long): String = localParts(ms).let { "${monthShort[it.month - 1]} ${it.year}" }

/** One day of a person's photos: "Vienna · 3 Aug 2026", its photos, and the others tagged that day. */
data class PhotoDay(val key: String, val label: String, val photos: List<GPhotosPersonPhoto>, val others: List<GPhotosPhotoPerson>)

/**
 * Groups a person's photos (newest first) by day, newest day first: each day is headed with its
 * most frequent place and its date, and lists everyone else tagged that day once.
 */
fun groupByDay(photos: List<GPhotosPersonPhoto>, personId: Long): List<PhotoDay> {
    val days = LinkedHashMap<String, MutableList<GPhotosPersonPhoto>>()
    for (p in photos) {
        val d = localParts(p.taken)
        days.getOrPut("${d.year}-${d.month}-${d.day}") { mutableListOf() }.add(p)
    }
    return days.map { (key, list) ->
        val place = list.map { it.city }.filter { it.isNotBlank() }.groupingBy { it }.eachCount().maxByOrNull { it.value }?.key
        val others = list.flatMap { it.people }.filter { it.id != personId }.distinctBy { it.id }
        PhotoDay(key, listOfNotNull(place, dayLabel(list.first().taken)).joinToString(" · "), list, others)
    }
}

/** A row's line: "34 photos · Mar 2015 – Aug 2026 · Vienna". */
fun personRowLine(r: GPhotosPersonRow): String = listOfNotNull(
    if (r.photos == 1) "1 photo" else "${r.photos} photos",
    if (r.first > 0) listOf(monthLabel(r.first), monthLabel(r.last)).distinct().joinToString(" – ") else null,
    r.topPlace.ifBlank { null },
).joinToString(" · ")

/** The rail's Google Photos entry: every Google Photos person, by photos, most recent or name. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GPhotosPeopleScreen(api: Api, onBack: () -> Unit, onOpen: (Long, String) -> Unit) {
    var sort by rememberSaveable { mutableStateOf("") }
    val people by produceState<List<GPhotosPersonRow>?>(null, sort) { value = runCatching { api.gphotosPeople(sort) }.getOrDefault(emptyList()) }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Google Photos") }, navigationIcon = { IconButton(onClick = onBack) {
            Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp))
        } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            Row(Modifier.padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                for ((key, label) in listOf("" to "Most photos", "recent" to "Recent", "name" to "Name")) {
                    FilterChip(selected = sort == key, onClick = { sort = key }, label = { Text(label) })
                }
            }
            val list = people
            when {
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() -> Text("No Google Photos people yet. Name people in Google Photos, then import a Takeout export " +
                    "(Settings → People & contacts → Google Photos).", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    items(list, key = { it.personId }) { r ->
                        Row(Modifier.fillMaxWidth().clickable { onOpen(r.personId, r.name) }.padding(horizontal = 16.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Avatar(r.name, GPhotosNetwork, r.avatar, api, size = 44)
                            Spacer(Modifier.width(12.dp))
                            Column(Modifier.weight(1f)) {
                                Text(r.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(personRowLine(r), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * A person's photo timeline: their photos by day, newest first (photos are browsed back in time,
 * unlike a chat), each day headed with its place and date and the others tagged that day.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GPhotosTimelineScreen(api: Api, personId: Long, name: String, onBack: () -> Unit, onOpenProfile: (Long) -> Unit) {
    val data by produceState<GPhotosPersonPhotos?>(null, personId) { value = runCatching { api.gphotosPersonPhotos(personId, limit = 5000) }.getOrNull() }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Photos with ${name.substringBefore(' ')}") }, navigationIcon = { IconButton(onClick = onBack) {
            Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp))
        } }, actions = { androidx.compose.material3.TextButton(onClick = { onOpenProfile(personId) }) { Text("Profile") } })
    }) { padding ->
        val d = data
        if (d == null) {
            Text("Loading…", modifier = Modifier.padding(padding).padding(16.dp))
            return@Scaffold
        }
        val viewable = viewerPhotos(d.photos)
        val days = groupByDay(d.photos, personId)
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            items(days, key = { it.key }) { day ->
                Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(day.label, style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
                        for (o in day.others.take(6)) {
                            Box(Modifier.padding(start = 2.dp).clickable { onOpenProfile(o.id) }) { Avatar(o.name, "", o.avatar, api, size = 22) }
                        }
                    }
                    Row(Modifier.padding(top = 6.dp).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        for (p in day.photos) TimelineTile(api, p) {
                            MediaViewerState.openList(viewable, viewable.indexOfFirst { it.key == "gp:" + p.uri })
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TimelineTile(api: Api, p: GPhotosPersonPhoto, onOpen: () -> Unit) {
    val shape = RoundedCornerShape(6.dp)
    if (p.uri.isNotBlank()) {
        val img by produceState<ImageBitmap?>(null, p.uri) { value = avatarBitmap(api, "mxc://most.local/" + p.uri, 288) }
        Box(Modifier.size(104.dp).clip(shape).background(MaterialTheme.colorScheme.surfaceVariant).clickable(onClick = onOpen)) {
            img?.let { Image(it, contentDescription = photoCaption(p), contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize()) }
        }
    } else {
        // Not on this phone: a card with its date, place and people.
        Box(Modifier.size(104.dp).clip(shape).background(MaterialTheme.colorScheme.surfaceVariant).padding(6.dp), contentAlignment = Alignment.Center) {
            Text(photoCaption(p) + if (p.people.size > 1) "\n" + p.people.joinToString(", ") { it.name.substringBefore(' ') } else "",
                style = MaterialTheme.typography.labelSmall, textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
