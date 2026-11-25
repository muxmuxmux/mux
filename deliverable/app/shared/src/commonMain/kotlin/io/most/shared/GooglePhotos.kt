package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Google Photos (google-photos.md): Takeout exports read for their metadata only. The core
// downloads and reads the parts; the platform opens the in-app browser, the watched folder and the
// file picker, and reports the network.

@Serializable
data class GPhotosStats(val photos: Int = 0, val people: Int = 0, val withGeo: Int = 0, val places: Int = 0, val local: Int = 0, val lastTs: Long = 0)

@Serializable
data class GPhotosPart(
    val id: Long = 0,
    val name: String = "",
    val size: Long = 0,
    val origin: String = "",
    val exportId: String = "",
    val index: Int = -1,
    val state: String = "",
    val bytes: Long = 0,
    val sidecars: Int = 0,
    val photos: Int = 0,
    val error: String = "",
    val attempts: Int = 0,
    val updatedTs: Long = 0,
    val doneTs: Long = 0,
    /** The bytes the download fetched: only the sidecars in precision mode ("ranges"). */
    val fetched: Long = 0,
    /** How a download was read: "ranges" (only the sidecars) or "stream". */
    val mode: String = "",
)

@Serializable
data class GPhotosExport(
    val id: String = "",
    val itemId: Long = 0,
    val conversationId: Long = 0,
    val ts: Long = 0,
    val expires: Long = 0,
    val expired: Boolean = false,
    val links: List<String> = emptyList(),
    val manage: String = "",
    val parts: Int = 0,
    val done: Int = 0,
)

@Serializable
data class GPhotosSettings(val wifiOnly: Boolean = true, val deleteAfter: Boolean = false, val parallel: Int = 3)

/** Parts at once: the next choice, 1 → 2 → 3 → 1. */
fun nextParallel(n: Int): Int = if (n >= 3) 1 else n + 1

@Serializable
data class GPhotosDeviceStats(val total: Int = 0, val withPlace: Int = 0, val placeUnread: Int = 0)

/** Whether to ask for where photos were taken: phone photos are indexed, none has a place, and access is off. */
fun needsPhotoLocation(d: GPhotosDeviceStats, locationAccess: Boolean): Boolean = !locationAccess && d.total > 0 && d.withPlace == 0

const val PhotoLocationPrompt = "Allow most to read where your photos were taken"

@Serializable
data class GPhotosStatus(
    val device: GPhotosDeviceStats = GPhotosDeviceStats(),
    val stats: GPhotosStats = GPhotosStats(),
    val parts: List<GPhotosPart> = emptyList(),
    val exports: List<GPhotosExport> = emptyList(),
    val settings: GPhotosSettings = GPhotosSettings(),
    val metered: Boolean = false,
    val busy: Boolean = false,
    val waiting: Int = 0,
)

@Serializable
data class GPhotosLocalPhoto(val uri: String = "", val taken: Long = 0, val city: String = "", val tagged: Int = 1) {
    /** Whether others are tagged in the photo with the person. */
    val group get() = tagged > 1
}

@Serializable
private data class GPhotosAvatars(val photos: List<GPhotosLocalPhoto> = emptyList())

suspend fun Api.gphotosStatus(): GPhotosStatus = client.request("gphotos.status")

suspend fun Api.gphotosSetSettings(wifiOnly: Boolean? = null, deleteAfter: Boolean? = null, parallel: Int? = null) {
    client.call("gphotos.set_settings", buildJsonObject {
        wifiOnly?.let { put("wifi_only", it) }
        deleteAfter?.let { put("delete_after", it) }
        parallel?.let { put("parallel", it) }
    })
}

suspend fun Api.gphotosForget() { client.call("gphotos.forget") }

suspend fun Api.gphotosCancel() { client.call("gphotos.cancel") }

/** Every photo on the phone a person is tagged in, solo photos first, each newest first (google-photos.md "Avatars"). */
suspend fun Api.gphotosAvatars(personId: Long): List<GPhotosLocalPhoto> =
    client.request<GPhotosAvatars>("gphotos.avatars", buildJsonObject { put("person_id", personId) }).photos

/** Whether the platform can read Google Photos exports. */
enum class GPhotosAccess { Unavailable, Available }

/** The platform's side of Google Photos. Android sets it at start; elsewhere it stays unavailable. */
object GPhotosHook {
    val access = MutableStateFlow(GPhotosAccess.Unavailable)

    /** The watched folder's name, such as "Download/Takeout", or "" with none. */
    val folder = MutableStateFlow("")

    /** Whether most may read the phone's photos (Match photos on this phone). */
    val mediaAccess = MutableStateFlow(false)

    /** Whether most may read where the phone's photos were taken (ACCESS_MEDIA_LOCATION). */
    val locationAccess = MutableStateFlow(true)

    /** Asks for ACCESS_MEDIA_LOCATION, or opens the app's settings when Android no longer asks. */
    var requestLocation: (() -> Unit)? = null

    /** A note for the screen, such as a folder Android refused. */
    val note = MutableStateFlow("")

    /** Opens the in-app browser on an export's part links. Called only after the user's Continue. */
    var openExport: ((links: List<String>, exportId: String) -> Unit)? = null

    /** Opens the folder picker at Download/. */
    var chooseFolder: (() -> Unit)? = null

    /** Looks at the watched folder now (Import now). */
    var scanNow: (() -> Unit)? = null

    /** Picks one archive part with the system file picker. */
    var pickFile: (() -> Unit)? = null

    /** Releases the folder grant. */
    var stopFolder: (() -> Unit)? = null

    /** Asks for the photo permission and matches the phone's photos. */
    var matchPhotos: (() -> Unit)? = null

    /** Opens Google Photos at its People page (Name people), the app when installed, else the site. */
    var openGooglePhotosPeople: (() -> Unit)? = null

    /** Opens the Takeout browser on Takeout's start page with the setup guide (google-photos.md "Guided export setup"). */
    var openSetup: (() -> Unit)? = null

    /** Opens a photo on the phone full screen, in the phone's photo viewer. */
    var openPhoto: ((uri: String) -> Unit)? = null

    /** The viewer's Show on map: the Map with the Photos layer, centred on this photo (set by the Map, google-photos.md). */
    var showOnMap: ((photo: GPhotosPersonPhoto) -> Unit)? = null
}

/**
 * "Google Photos export ready · 6 parts · links expire 1 Dec" (google-photos.md step 2). An email
 * that links only the export's Manage page does not say how many parts there are.
 */
fun exportLine(e: GPhotosExport, now: Long): String = when {
    e.parts > 0 && e.done >= e.parts -> "Google Photos export read · ${plural(e.parts, "part")}"
    e.expired -> "Links expired on ${shortDate(e.expires)}; ask Takeout for a new export"
    else -> "Google Photos export ready" + (if (e.parts > 0) " · ${plural(e.parts, "part")}" else "") +
        (if (e.done > 0) " · ${plural(e.done, "part")} read" else "") + " · links expire ${shortDate(e.expires)}"
}

private val takeoutArchive = Regex("^https://takeout\\.google\\.com/manage/archive/([A-Za-z0-9_-]+)")
private val takeoutDownload = Regex("^https://takeout\\.google\\.com/[^?#]*download[^?#]*\\?(.*)$")

/**
 * A Takeout link from an export email (google-photos.md step 1): the export's Manage page, directly
 * or as the continue address of Google's account chooser, or a part's download link. Gives the
 * address the Takeout browser loads and the export's ID, the same ID the core gives the export.
 */
fun takeoutLink(url: String): Pair<String, String>? {
    val u = url.trim().replace("&amp;", "&")
    if (u.startsWith("https://accounts.google.com/")) {
        val c = Regex("[?&]continue=([^&#]+)").find(u)?.groupValues?.get(1) ?: return null
        return takeoutLink(urlDecode(c))
    }
    takeoutArchive.find(u)?.let { return it.value to it.groupValues[1] }
    takeoutDownload.find(u)?.let { m ->
        val j = Regex("(?:^|&)j=([^&#]+)").find(m.groupValues[1])?.groupValues?.get(1) ?: return null
        return u to urlDecode(j)
    }
    return null
}

private fun plural(n: Int, one: String) = if (n == 1) "1 $one" else "$n ${one}s"

private val monthsShort = listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")

/** "1 Dec" from Unix milliseconds, in the device's zone. */
fun shortDate(ms: Long): String {
    val d = localParts(ms)
    return "${d.day} ${monthsShort[d.month - 1]}"
}

/** One part's line: "takeout-…-001.zip · reading · 1,240 photos" or its error. */
fun partLine(p: GPhotosPart): String {
    val state = when (p.state) {
        "done" -> "read"
        "reading" -> if (p.size > 0 && p.bytes > 0) "reading ${(p.bytes * 100 / p.size).coerceIn(0, 100)}%" else "reading"
        "waiting" -> p.error.ifBlank { "waiting" }
        "sign_in" -> "sign in again"
        "failed" -> "failed: ${p.error}"
        "queued" -> if (p.error.isNotBlank()) p.error else "queued"
        else -> p.state
    }
    val photos = if (p.sidecars > 0) " · ${p.sidecars} photos" else ""
    return "${p.name} · $state$photos"
}

/** The sign-in explanation shown before the in-app browser opens (google-photos.md step 3). */
const val GPhotosSignInText = "Takeout's links need you to be signed in to Google. most opens Google's own page in an in-app " +
    "browser; you sign in there. Until the export is downloaded, most keeps that browser's Google cookies encrypted on " +
    "this phone, so the import carries on after a restart. They are a full sign-in to your Google account: most never " +
    "logs them and deletes them when the import ends, when you stop it, or when the links expire. You may need to sign " +
    "in again for each monthly export."

/** Why unnamed faces don't come in, and what to do (google-photos.md "People without a name"). */
const val NamePeopleText = "Google Takeout exports only the people you have named in Google Photos: faces you haven't " +
    "named leave no trace in the export, and most doesn't recognise faces itself. Open Google Photos, go to People, tap a " +
    "face and add a name (you can pick one of your contacts). The next export brings every named person in, with their " +
    "photos, places and links, and most suggests merging them with your contacts."

const val GPhotosPrivacyText = "most reads only the photos' details (when, the city, the names you gave). It never copies " +
    "or uploads a photo, and downloads are read as they arrive, never saved."

/** Settings → People & contacts → Google Photos (google-photos.md "Settings"). */
@Composable
fun GooglePhotosPage(api: Api) {
    var status by remember { mutableStateOf<GPhotosStatus?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableStateOf(0) }
    var signIn by remember { mutableStateOf<GPhotosExport?>(null) }
    var confirmForget by remember { mutableStateOf(false) }
    var settingUp by remember { mutableStateOf(false) }
    var naming by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val access by GPhotosHook.access.collectAsState()
    val folder by GPhotosHook.folder.collectAsState()
    val media by GPhotosHook.mediaAccess.collectAsState()
    val note by GPhotosHook.note.collectAsState()
    LaunchedEffect(reload) {
        status = try { api.gphotosStatus().also { GPhotosState.status.value = it } } catch (e: Exception) { e.rethrowCancellation(); error = e.message; status }
    }
    LaunchedEffect(Unit) { api.client.events.collect { if (it.type() == "gphotos.changed") reload++ } }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; reload++ } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    val s = status ?: GPhotosStatus()
    val now = MinuteClock.now

    Text("Reads your Google Photos Takeout exports for the names you gave people, when and where, to suggest merges " +
        "and link people in Graph.", style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))

    for (e in s.exports) {
        Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
            Column(Modifier.padding(12.dp)) {
                Text(exportLine(e, now), style = MaterialTheme.typography.titleSmall)
                if (!e.expired && e.done < e.parts) {
                    if (access == GPhotosAccess.Available && GPhotosHook.openExport != null) {
                        Button(onClick = { signIn = e }, modifier = Modifier.padding(top = 8.dp)) { Text("Download in most") }
                    } else {
                        Text("Download it on the phone to read it.", style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }
    }

    if (GPhotosHook.openSetup != null) {
        SettingsRow("Set up export", "Ask Google Takeout for a scheduled Google Photos export, step by step",
            onClick = { settingUp = true })
    }
    if (settingUp) GPhotosSetupSheet(api, onDismiss = { settingUp = false })
    // Name people (google-photos.md "People without a name"): Takeout carries only named people.
    SettingsRow("Name people", "${s.stats.people} named so far. Faces you haven't named in Google Photos can't come in yet",
        onClick = { naming = true })
    if (naming) {
        AlertDialog(onDismissRequest = { naming = false }, title = { Text("Name people in Google Photos") },
            text = { Text(NamePeopleText) },
            confirmButton = {
                if (GPhotosHook.openGooglePhotosPeople != null) Button(onClick = { naming = false; GPhotosHook.openGooglePhotosPeople?.invoke() }) {
                    Text("Open Google Photos → People")
                }
            },
            dismissButton = { TextButton(onClick = { naming = false }) { Text("Close") } })
    }

    SettingsHeader("Status")
    val last = if (s.stats.lastTs > 0) "Last import " + friendlyTime(s.stats.lastTs, now) else "Nothing imported yet"
    SettingsRow(last, "${s.stats.photos} photos read · ${s.stats.people} people found · ${s.stats.withGeo} with a place")
    if (s.busy) LinearProgressIndicator(Modifier.fillMaxWidth().padding(horizontal = 16.dp))
    for (p in s.parts.sortedByDescending { it.updatedTs }.take(12)) {
        Text(partLine(p), style = MaterialTheme.typography.bodySmall,
            color = if (p.state == "failed" || p.state == "sign_in") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 2.dp))
    }
    if (s.busy) TextButton(onClick = { act { api.gphotosCancel() } }, modifier = Modifier.padding(horizontal = 8.dp)) { Text("Stop") }

    SettingsHeader("Downloads")
    SettingsSwitchRow("Wi-Fi only", if (s.metered && s.settings.wifiOnly) "Waiting for Wi-Fi" else "Download exports only on Wi-Fi",
        s.settings.wifiOnly) { want -> act { api.gphotosSetSettings(wifiOnly = want) } }
    SettingsRow("Parts at once", "Parts of an export download side by side; Google often limits each connection",
        onClick = { act { api.gphotosSetSettings(parallel = nextParallel(s.settings.parallel)) } }, value = "${s.settings.parallel}")

    if (access == GPhotosAccess.Available) {
        SettingsHeader("From a folder or a file")
        SettingsRow(if (folder.isBlank()) "Watch a folder for exports" else "Watched folder",
            if (folder.isBlank()) "Pick a folder inside Download, such as Download/Takeout; Android doesn't allow Download itself"
            else "$folder · takeout-*.zip and .tgz parts are read automatically",
            onClick = { GPhotosHook.chooseFolder?.invoke() }, value = if (folder.isBlank()) null else "Change")
        if (note.isNotBlank()) Text(note, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.padding(horizontal = 16.dp))
        Row(Modifier.padding(horizontal = 12.dp)) {
            if (folder.isNotBlank()) TextButton(onClick = { GPhotosHook.scanNow?.invoke() }) { Text("Import now") }
            TextButton(onClick = { GPhotosHook.pickFile?.invoke() }) { Text("Import an export file…") }
            if (folder.isNotBlank()) TextButton(onClick = { GPhotosHook.stopFolder?.invoke() }) { Text("Stop watching") }
        }
        SettingsSwitchRow("Delete after reading", "Delete a part from the watched folder once it is read", s.settings.deleteAfter) { want ->
            act { api.gphotosSetSettings(deleteAfter = want) }
        }
        SettingsHeader("Photos on this phone")
        val locAccess by GPhotosHook.locationAccess.collectAsState()
        if (s.device.total > 0) Text("${s.device.total} phone photos indexed · ${s.device.withPlace} with a place",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp))
        if (needsPhotoLocation(s.device, locAccess) && GPhotosHook.requestLocation != null) {
            SettingsRow(PhotoLocationPrompt, "Photos then show on the Map and in place suggestions; the place stays on this phone, rounded to about 1 km",
                onClick = { GPhotosHook.requestLocation?.invoke() })
        }
        SettingsRow("Match photos on this phone", if (media) "${s.stats.local} of your exported photos are on this phone"
            else "Lets most offer a person's photos as their picture; needs access to your photos",
            onClick = { GPhotosHook.matchPhotos?.invoke() })
        Text("A person's photos here show in their Choose photo, under From Google Photos.", style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp))
    }

    SettingsHeader("Your data")
    SettingsRow("Forget Google Photos data", "Deletes the photo index and the names found; people you merged keep their other identities",
        onClick = { confirmForget = true })
    Text(GPhotosPrivacyText, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp))
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(16.dp)) }

    signIn?.let { e ->
        AlertDialog(onDismissRequest = { signIn = null }, title = { Text("Sign in to Google") }, text = { Text(GPhotosSignInText) },
            confirmButton = { Button(onClick = { signIn = null; GPhotosHook.openExport?.invoke(e.links, e.id) }) { Text("Continue") } },
            dismissButton = { TextButton(onClick = { signIn = null }) { Text("Cancel") } })
    }
    if (confirmForget) {
        AlertDialog(onDismissRequest = { confirmForget = false }, title = { Text("Forget Google Photos data?") },
            text = { Text("The photo index, each part's progress and every name found are deleted. Your exports stay where they are.") },
            confirmButton = { Button(onClick = { confirmForget = false; act { api.gphotosForget() } }) { Text("Forget") } },
            dismissButton = { OutlinedButton(onClick = { confirmForget = false }) { Text("Cancel") } })
    }
}
