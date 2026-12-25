package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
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

/** Provisional unknown stays actionable while a local, scoped lookup runs. */
@Composable
fun rememberKnownDialContact(api: Api, number: String, profiles: ProfileState?): Boolean {
    val profileId = profiles?.scopeId ?: EverythingProfileId
    val ready = profiles?.loaded != false
    var known by remember(api, number, profileId, ready) { mutableStateOf(false) }
    LaunchedEffect(api, number, profileId, ready) {
        if (!ready || number.none(Char::isDigit)) return@LaunchedEffect
        delay(120)
        known = try {
            api.dialContactMatch(number, profileId).isKnown
        } catch (e: Exception) {
            e.rethrowCancellation()
            false
        }
    }
    return known
}

internal val DialContactMatch.isKnown: Boolean get() = personId > 0 && !ambiguous

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DialContactProfileScreen(api: Api, number: String, onBack: () -> Unit, onResolved: (Long) -> Unit) {
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId ?: EverythingProfileId
    val profileLoaded = profiles?.loaded != false
    var match by remember(number, profileId, profileLoaded) { mutableStateOf<Result<DialContactMatch>?>(null) }
    var attempt by remember(number, profileId) { mutableStateOf(0) }
    LaunchedEffect(number, profileId, profileLoaded, attempt) {
        if (!profileLoaded) return@LaunchedEffect
        match = null
        val result = try {
            Result.success(api.dialContactMatch(number, profileId))
        } catch (e: Exception) {
            e.rethrowCancellation()
            Result.failure(e)
        }
        val contact = result.getOrNull()
        if (contact?.isKnown == true) onResolved(contact.personId)
        else match = result
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Contact") }, navigationIcon = {
            IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back") }
        })
    }) { inset ->
        Column(Modifier.fillMaxSize().padding(inset).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(Glyphs.PersonAdd, contentDescription = null, modifier = Modifier.size(72.dp))
            Text(number, style = MaterialTheme.typography.headlineSmall)
            when {
                match == null -> Text("Finding contact…")
                match?.isFailure == true -> {
                    Text("Couldn’t look up this contact.")
                    TextButton(onClick = { attempt++ }) { Text("Retry") }
                }
                else -> {
                    Text(if (match?.getOrNull()?.ambiguous == true) "More than one contact uses this number" else "Unsaved contact")
                    if (canSavePhoneContacts) DialContactSaveForm(api, number, onSaved = onResolved)
                }
            }
        }
    }
}


@Composable
internal fun DialContactSaveForm(api: Api, number: String, onSaved: (Long) -> Unit) {
    var name by remember(number) { mutableStateOf("") }
    var busy by remember(number) { mutableStateOf(false) }
    var error by remember(number) { mutableStateOf<String?>(null) }
    val saved = remember(number) { SavedPhoneContact() }
    val scope = rememberCoroutineScope()
    OutlinedTextField(name, onValueChange = { name = it }, label = { Text("Name") },
        modifier = Modifier.fillMaxWidth(), singleLine = true, enabled = !busy)
    Button(enabled = !busy && name.isNotBlank(), onClick = {
        // The button only turns off on the next frame, so a second tap before it must not save another contact.
        if (busy) return@Button
        busy = true
        error = null
        val (given, family) = splitDisplayName(name)
        val draft = PhoneContactDraft(given, family, phones = listOf(number))
        scope.launch {
            try {
                onSaved(api.saveNewPhoneContact(draft, saved) {
                    val (accounts, default) = PhoneContactsHook.writableAccounts?.invoke() ?: (emptyList<PhoneContactAccount>() to null)
                    defaultPhoneContactAccount(accounts, PhoneContactsHook.lastAccount?.invoke(), default)
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "Couldn’t save the contact."
            } finally {
                busy = false
            }
        }
    }) { Text(if (busy) "Saving…" else "Save to Contacts") }
    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
}
