package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal fun EventPerson.calendarContactEmail(): String? =
    calendarGuestEmail(email)?.lowercase()?.takeUnless { role == "resource" }

internal fun calendarParticipantFaces(
    people: List<EventPerson>, contacts: Map<String, AvatarMember>,
): List<AvatarMember> = people.asSequence().filter { it.role != "resource" }.mapIndexed { index, guest ->
    val contact = guest.calendarContactEmail()?.let(contacts::get)
    val fallback = guest.name.ifBlank { guest.email }
    contact?.let { it.copy(name = it.name.ifBlank { fallback }) } ?: AvatarMember(-1L - index, fallback)
}.distinctBy { it.personId }.take(4).toList()

private suspend fun Api.calendarParticipantContacts(
    profile: String, emails: List<String>, refreshAvatars: Boolean = false,
): Map<String, AvatarMember> = client.request("calendar.participant_contacts", buildJsonObject {
    put("profile_id", profile)
    put("emails", JsonArray(emails.map(::JsonPrimitive)))
    put("refresh_avatars", refreshAvatars)
})

@Composable
internal fun rememberCalendarParticipantContacts(
    api: Api, eventKey: String, people: List<EventPerson>, occurrence: Item?,
): Map<String, AvatarMember> {
    val profiles = LocalProfiles.current
    val profile = profiles?.takeIf { it.loaded }?.activeProfile?.id
    val active = LocalScreenActive.current
    val foreground by FloatingMuxAIPage.foreground.collectAsState()
    val incognito = IncognitoState.on
    val emails = remember(people) { people.mapNotNull(EventPerson::calendarContactEmail).distinct() }
    var matches by remember(api, eventKey, profile, emails) { mutableStateOf(emptyMap<String, AvatarMember>()) }
    val savedEmails = remember(occurrence) {
        val event = occurrence?.eventPayload()?.takeUnless { it.cancelled }
        if (event == null) emptySet()
        else (listOfNotNull(event.organizer) + event.attendees).mapNotNull(EventPerson::calendarContactEmail).toSet()
    }
    val attempted = remember(api, eventKey, profile, emails, occurrence?.id) { mutableSetOf<String>() }
    val allowNative = savedEmails.isNotEmpty() && active && foreground && !incognito
    val nativeStillAllowed by rememberUpdatedState(allowNative)
    LaunchedEffect(api, eventKey, profile, emails, occurrence, active, allowNative) {
        if (profile == null || emails.isEmpty() || !active) return@LaunchedEffect
        val refresh = Channel<Unit>(Channel.CONFLATED)
        // Kept until a read takes it, so an ordinary change never replaces a wanted picture refresh.
        var wantPictures = true
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.client.events.collect { event ->
                when (event.type()) {
                    "people.changed", "directory.changed" -> { wantPictures = true; refresh.trySend(Unit) }
                    "person.avatars_changed", "profiles.changed", "account.changed", "account.removed" -> refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        for (ignored in refresh) {
            val prioritize = wantPictures
            wantPictures = false
            val resolved = mutableMapOf<String, AvatarMember>()
            val unresolved = mutableListOf<String>()
            for (batch in emails.chunked(100)) {
                try {
                    val contacts = api.calendarParticipantContacts(profile, batch, prioritize)
                    resolved.putAll(contacts)
                    unresolved.addAll(batch.filter { it in savedEmails && it !in contacts })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    // A failed read keeps the people already matched.
                    resolved.putAll(matches.filterKeys { it in batch })
                }
            }
            matches = resolved
            val lookup = PhoneContactsHook.calendarContactLookup ?: continue
            val grant = PhoneContactsHook.calendarContactAccess ?: continue
            val network = PhoneContactsHook.cardNetwork
            fun canLookup(): Boolean = nativeStillAllowed && FloatingMuxAIPage.foreground.value && !IncognitoState.on &&
                profiles?.activeProfile?.id == profile && grant()
            if (occurrence == null || !allowNative || !canLookup()) continue
            for (email in unresolved) {
                if (!canLookup()) break
                if (!attempted.add(email)) continue
                try {
                    val card = lookup(email) ?: continue
                    currentCoroutineContext().ensureActive()
                    if (!canLookup()) break
                    if (calendarGuestEmail(card.email)?.lowercase() != email) continue
                    api.client.call("calendar.participant_device_contact", buildJsonObject {
                        put("profile_id", profile)
                        put("conversation_id", occurrence.conversationId)
                        put("item_id", occurrence.id)
                        put("start", occurrence.ts)
                        put("network", network)
                        put("email", email)
                        put("contact_email", card.email)
                        put("key", card.key)
                        put("name", card.name)
                        card.photo?.let { put("photo", it) }
                    })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
            }
        }
    }
    return matches
}

@Composable
internal fun CalendarParticipantCards(api: Api, people: List<EventPerson>, contacts: Map<String, AvatarMember>) {
    val profiles = LocalProfiles.current
    val profile = profiles?.takeIf { it.loaded }?.activeProfile?.id
    val screenActive by rememberUpdatedState(LocalScreenActive.current)
    val currentPeople by rememberUpdatedState(people)
    val scope = rememberCoroutineScope()
    var opening by remember { mutableStateOf(false) }
    var openError by remember(profile, people) { mutableStateOf<String?>(null) }
    val clipboard = LocalClipboardManager.current
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text("People", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        openError?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error) }
        for (person in people) {
            val email = person.calendarContactEmail()
            val contact = contacts[email]?.takeIf { it.personId > 0 }
            val title = contact?.name.orEmpty().ifBlank { person.name.ifBlank { person.email } }
            val role = when (person.role) {
                "organizer" -> "Organizer"
                "optional" -> "Optional guest"
                "required" -> "Required guest"
                "resource" -> "Resource"
                else -> "Guest"
            }
            val response = when (person.status) {
                "accepted" -> "Going"
                "declined" -> "Declined"
                "tentative" -> "Maybe"
                "invited" -> "Invited"
                else -> ""
            }
            val action = if (profile != null && email != null && contact != null) {
                Modifier.clickable(enabled = !opening, onClickLabel = "Open contact", role = Role.Button) {
                    fun stillCurrent() = screenActive && profiles?.activeProfile?.id == profile &&
                        currentPeople.any { it.calendarContactEmail() == email }
                    if (!opening && stillCurrent()) {
                        opening = true
                        openError = null
                        scope.launch {
                            try {
                                val current = api.calendarParticipantContacts(profile, listOf(email))[email]
                                if (stillCurrent()) {
                                    if (current?.personId == contact.personId) AppNavigation.request(NavRequest.Profile(contact.personId))
                                    else openError = "This contact is no longer available for this event."
                                }
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                if (stillCurrent()) openError = "Couldn't open this contact. Try again."
                            } finally {
                                opening = false
                            }
                        }
                    }
                }
            } else Modifier
            Row(
                Modifier.fillMaxWidth().then(action).padding(vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Avatar(title, "", contact?.avatar.orEmpty(), api, size = 36)
                Column(Modifier.weight(1f)) {
                    Text(title, style = MaterialTheme.typography.bodyMedium)
                    Text(listOf(role, response).filter { it.isNotBlank() }.joinToString(" · "),
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (contact != null) {
                    Icon(Glyphs.Contact, contentDescription = null, modifier = Modifier.size(20.dp))
                } else if (email != null) {
                    TextButton(onClick = { clipboard.setText(AnnotatedString(person.email.trim())) }) { Text("Copy email") }
                }
            }
        }
    }
}
