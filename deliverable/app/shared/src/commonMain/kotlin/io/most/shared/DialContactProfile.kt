package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class DialContactMatch(val personId: Long = 0, val ambiguous: Boolean = false)

internal suspend fun Api.dialContactMatch(number: String, profileId: String): DialContactMatch =
    client.request("contacts.person_by_phone", buildJsonObject {
        put("number", number)
        put("profile_id", profileId)
    })

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DialContactProfileScreen(api: Api, number: String, onBack: () -> Unit, onResolved: (Long) -> Unit) {
    val access by PhoneContactsHook.access.collectAsState()
    val saveContact = LocalSaveContact.current
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId ?: EverythingProfileId
    val profileLoaded = profiles?.loaded != false
    var match by remember(number, profileId, profileLoaded) { mutableStateOf<Result<DialContactMatch>?>(null) }
    var attempt by remember(number, profileId) { mutableStateOf(0) }
    LaunchedEffect(number, profileId, profileLoaded, access, attempt) {
        if (!profileLoaded) return@LaunchedEffect
        match = null
        val result = try {
            Result.success(api.dialContactMatch(number, profileId))
        } catch (e: Exception) {
            e.rethrowCancellation()
            Result.failure(e)
        }
        val contact = result.getOrNull()
        if (contact != null && contact.personId > 0 && !contact.ambiguous) onResolved(contact.personId)
        else match = result
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Contact") }, navigationIcon = {
            IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back") }
        })
    }) { inset ->
        Column(Modifier.fillMaxSize().padding(inset).padding(horizontal = 16.dp, vertical = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(Glyphs.Contact, contentDescription = null, modifier = Modifier.size(72.dp))
            Text(number, style = MaterialTheme.typography.headlineSmall)
            when {
                match == null -> Text("Finding contact…")
                match?.isFailure == true -> {
                    Text("Couldn’t look up this contact.")
                    TextButton(onClick = { attempt++ }) { Text("Retry") }
                }
                else -> {
                    Text(if (match?.getOrNull()?.ambiguous == true) "More than one contact uses this number" else "Unsaved contact")
                    if (saveContact != null) {
                        Button(onClick = { saveContact(SaveContactRequest(phone = number)) }) { Text("Create contact") }
                        TextButton(onClick = { saveContact(SaveContactRequest(phone = number, existing = true)) }) {
                            Text("Add to existing contact")
                        }
                    }
                    if (access == ContactsAccess.NotGranted) {
                        TextButton(onClick = { PhoneContactsHook.request?.invoke() }) { Text("Use phone contacts") }
                    }
                }
            }
        }
    }
}
