package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

// Sending and showing locations and calendar events (views.md "Attachments and emoji").

/**
 * The location picker: a map with a pin in its centre, address search, the address under the pin,
 * and Current location. Send sends the point under the pin with its address.
 */
@Composable
fun LocationPicker(services: DeviceServices, sending: Boolean, onSend: (Double, Double, String) -> Unit, onError: (String) -> Unit, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var camera by remember { mutableStateOf(MapCamera(30.0, 0.0, MinZoom)) }
    var moved by remember { mutableStateOf(false) }
    var address by remember { mutableStateOf<String?>(null) }
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<Place>>(emptyList()) }
    var searching by remember { mutableStateOf(false) }
    var locating by remember { mutableStateOf(false) }
    val locate = rememberLocationRequest(
        onLocation = { lat, lng -> locating = false; moved = true; camera = MapCamera(lat, lng, 16) },
        onError = { locating = false; onError(it) },
    )
    // The address of the point under the pin, once the map rests for a moment.
    LaunchedEffect(camera, moved) {
        if (!moved) return@LaunchedEffect
        address = null
        delay(1_200)
        address = services.addressOf(camera.lat, camera.lng).orEmpty()
    }
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.fillMaxSize().padding(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(query, { query = it }, singleLine = true, placeholder = { Text("Search for an address") },
                        modifier = Modifier.weight(1f))
                    TextButton(enabled = query.isNotBlank() && !searching, onClick = {
                        searching = true
                        scope.launch {
                            results = services.searchPlaces(query)
                            searching = false
                            if (results.isEmpty()) onError("No place found for \"$query\"")
                        }
                    }) { Text(if (searching) "…" else "Search") }
                }
                if (results.isNotEmpty()) {
                    LazyColumn(Modifier.heightIn(max = 200.dp)) {
                        items(results) { p ->
                            Text(p.label, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.fillMaxWidth()
                                .clickable { camera = MapCamera(p.lat, p.lng, 17); moved = true; results = emptyList() }.padding(vertical = 8.dp))
                        }
                    }
                }
                Box(Modifier.weight(1f).fillMaxWidth().padding(vertical = 8.dp).clip(RoundedCornerShape(12.dp))) {
                    MapView(camera, services, Modifier.fillMaxSize(), onMove = { camera = it; moved = true })
                    Column(Modifier.align(Alignment.TopEnd).padding(8.dp)) {
                        for ((label, delta) in listOf("+" to 1, "−" to -1)) {
                            Text(label, fontSize = 22.sp, modifier = Modifier.padding(bottom = 6.dp).width(40.dp).clip(RoundedCornerShape(8.dp))
                                .background(MaterialTheme.colorScheme.surface)
                                .clickable { camera = camera.copy(zoom = (camera.zoom + delta).coerceIn(MinZoom, MaxZoom)) }
                                .padding(vertical = 4.dp, horizontal = 13.dp))
                        }
                    }
                }
                Text(when {
                    !moved -> "Move the map so the pin is on the place, or search."
                    address == null -> "Finding the address…"
                    address!!.isBlank() -> "${camera.lat.toString().take(9)}, ${camera.lng.toString().take(9)}"
                    else -> address!!
                }, style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    TextButton(enabled = !locating, onClick = { locating = true; locate() }) { Text(if (locating) "Finding you…" else "📍 Current location") }
                    Spacer(Modifier.weight(1f))
                    TextButton(onClick = onDismiss) { Text("Cancel") }
                    Button(enabled = moved && !sending, onClick = { onSend(camera.lat, camera.lng, address.orEmpty()) }) {
                        Text(if (sending) "Sending…" else "Send")
                    }
                }
            }
        }
    }
}

/** Picks an upcoming event from the device calendar, or makes one with the quick form. */
@Composable
fun EventPicker(services: DeviceServices, onPicked: (CalEvent) -> Unit, onError: (String) -> Unit, onDismiss: () -> Unit) {
    var events by remember { mutableStateOf<List<CalEvent>?>(null) }
    var allowed by remember { mutableStateOf<Boolean?>(null) }
    var form by remember { mutableStateOf(false) }
    val ask = rememberCalendarPermission { allowed = it }
    LaunchedEffect(Unit) { ask() }
    LaunchedEffect(allowed) { if (allowed == true) events = services.upcomingEvents() }
    if (form) {
        NewEventForm(onSave = { form = false; onPicked(it) }, onDismiss = { form = false })
        return
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Send an event") },
        text = {
            Column {
                TextButton(onClick = { form = true }) { Text("＋ New event") }
                val list = events
                when {
                    allowed == false -> Text("most has no access to the calendar. Allow it in Android's settings, or make a new event.",
                        style = MaterialTheme.typography.bodySmall)
                    list == null -> Text("Loading your calendar…", style = MaterialTheme.typography.bodySmall)
                    list.isEmpty() -> Text("No upcoming events in the calendar.", style = MaterialTheme.typography.bodySmall)
                    else -> LazyColumn(Modifier.heightIn(max = 380.dp)) {
                        items(list) { e ->
                            Column(Modifier.fillMaxWidth().clickable { onPicked(e) }.padding(vertical = 8.dp)) { EventCardContent(e) }
                        }
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

@Composable
private fun NewEventForm(onSave: (CalEvent) -> Unit, onDismiss: () -> Unit) {
    val hour = 3_600_000L
    var title by remember { mutableStateOf("") }
    var location by remember { mutableStateOf("") }
    var start by remember { mutableStateOf((nowMillis() / hour + 1) * hour) }
    var end by remember { mutableStateOf(start + hour) }
    var picking by remember { mutableStateOf<String?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("New event") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                OutlinedTextField(title, { title = it }, singleLine = true, placeholder = { Text("Title") }, modifier = Modifier.fillMaxWidth())
                TextButton(onClick = { picking = "start" }) { Text("Starts: " + friendlyTime(start, MinuteClock.now)) }
                TextButton(onClick = { picking = "end" }) { Text("Ends: " + friendlyTime(end, MinuteClock.now)) }
                OutlinedTextField(location, { location = it }, singleLine = true, placeholder = { Text("Location (optional)") },
                    modifier = Modifier.fillMaxWidth())
            }
        },
        confirmButton = {
            TextButton(enabled = title.isNotBlank() && end >= start, onClick = { onSave(CalEvent(title.trim(), start, end, location = location.trim())) }) {
                Text("Next")
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
    when (picking) {
        "start" -> SendTimePicker(start, onDismiss = { picking = null }) { picked ->
            val length = (end - start).coerceAtLeast(0)
            start = picked; end = picked + length; picking = null
        }
        "end" -> SendTimePicker(end, onDismiss = { picking = null }) { picked -> end = maxOf(picked, start); picking = null }
    }
}

/** An event's title, when and where. */
@Composable
fun EventCardContent(e: CalEvent) {
    Column {
        Text("📅 " + e.title, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Text(eventWhen(e, MinuteClock.now), style = MaterialTheme.typography.bodySmall)
        if (e.location.isNotBlank()) Text(e.location, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** Whether a message is a location with a point. */
fun Item.geoPoint(): Pair<Double, Double>? =
    if (msgType() != "m.location") null
    else ((payload as? JsonObject)?.get("geo_uri") as? JsonPrimitive)?.content?.let { parseGeoUri(it) }

/** A location bubble's map with its pin and the place's name; tapping opens the phone's maps app. */
@Composable
fun LocationPreview(item: Item) {
    val (lat, lng) = item.geoPoint() ?: return
    val services = rememberDeviceServices()
    val open = rememberUrlOpener {}
    val label = item.summary.removePrefix("Location").removePrefix(":").trim()
        .ifBlank { ((item.payload as? JsonObject)?.get("body") as? JsonPrimitive)?.content.orEmpty().takeIf { it != "Location" }.orEmpty() }
    Column(Modifier.clickable { open(geoLink(lat, lng, label)) }) {
        MapView(MapCamera(lat, lng, 15), services, Modifier.fillMaxWidth().height(150.dp))
        Text(label.ifBlank { "📍 ${lat.toString().take(8)}, ${lng.toString().take(8)}" }, style = MaterialTheme.typography.bodyMedium,
            maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(start = 10.dp, end = 10.dp, top = 6.dp))
    }
}

/** Whether a message is a calendar event file stored here. */
fun Item.isEventFile(): Boolean = !redacted && blobRef.isNotBlank() && (mime().startsWith("text/calendar") || fileName().endsWith(".ics", ignoreCase = true))

/** An event file as an event card with Add to calendar. */
@Composable
fun EventFileCard(api: Api, item: Item) {
    val services = rememberDeviceServices()
    val event by produceState<CalEvent?>(null, item.blobRef) {
        value = api.mediaPath("mxc://most.local/${item.blobRef}")?.let { services.readText(it) }?.let { parseIcs(it) }
    }
    val e = event ?: return
    Column(Modifier.padding(start = 10.dp, end = 10.dp, top = 8.dp).fillMaxWidth().clip(RoundedCornerShape(10.dp))
        .background(MaterialTheme.colorScheme.surface.copy(alpha = 0.6f)).padding(10.dp)) {
        EventCardContent(e)
        Text("Add to calendar", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
            fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 6.dp).clickable { services.addToCalendar(e) })
    }
}
