package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

private val GuestAddress = Regex("^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$")

/** A single bare mail address. The typed spelling is preserved for the calendar provider. */
fun calendarGuestEmail(text: String): String? {
    val address = text.trim()
    val local = address.substringBefore('@')
    return address.takeIf {
        it.length <= 254 && local.length <= 64 && !local.startsWith('.') && !local.endsWith('.') &&
            ".." !in local && GuestAddress.matches(it)
    }
}

internal fun calendarContactAddresses(person: PersonSummary): List<CalendarGuest> = person.identities
    .flatMap { it.emails }
    .mapNotNull(::calendarGuestEmail)
    .distinctBy { it.lowercase() }
    .map { CalendarGuest(it, person.displayName) }

data class CalendarGuestDelta(val removed: Set<String>, val added: List<CalendarGuest>) {
    val changed get() = removed.isNotEmpty() || added.isNotEmpty()
}

fun calendarGuestDelta(
    current: List<CalendarGuest>, next: List<CalendarGuest>, protectedAddresses: Set<String>,
): CalendarGuestDelta {
    val previous = current.mapTo(mutableSetOf()) { it.email.lowercase() }
    val protected = protectedAddresses.mapTo(mutableSetOf()) { it.trim().lowercase() }
    val checked = next.map { guest ->
        val email = calendarGuestEmail(guest.email) ?: throw CalendarWriteProblem("Enter a valid email for each guest.")
        guest.copy(email = email)
    }
    val desired = checked.mapTo(mutableSetOf()) { it.email.lowercase() }
    if (desired.size != checked.size || desired.any { it in protected }) {
        throw CalendarWriteProblem("Each guest must have a distinct email address. The organizer is already on the event.")
    }
    return CalendarGuestDelta(previous - desired, checked.filterNot { it.email.lowercase() in previous })
}

@Composable
internal fun CalendarGuestList(
    guests: List<CalendarGuest>,
    onAdd: (() -> Unit)?,
    onRemove: ((CalendarGuest) -> Unit)?,
    unavailable: String? = null,
) {
    Column(Modifier.fillMaxWidth()) {
        Text("Guests", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        for (guest in guests) {
            Row(Modifier.fillMaxWidth().padding(vertical = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(guest.name.ifBlank { guest.email }, style = MaterialTheme.typography.bodyMedium)
                    if (guest.name.isNotBlank() && guest.name != guest.email) {
                        Text(guest.email, style = MaterialTheme.typography.bodySmall)
                    }
                }
                if (onRemove != null) IconButton(
                    onClick = { onRemove(guest) },
                    modifier = Modifier.semantics { contentDescription = "Remove ${guest.name.ifBlank { guest.email }}" },
                ) { Icon(Glyphs.Close, contentDescription = null) }
            }
        }
        if (onAdd != null) TextButton(onClick = onAdd) { Text("Add guests") }
        if (unavailable != null) Text(unavailable, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
internal fun CalendarGuestPicker(
    api: Api, profileId: String?, unavailable: Set<String>, onAdd: (CalendarGuest) -> Unit, onDismiss: () -> Unit,
) {
    var query by rememberSaveable { mutableStateOf("") }
    var chosen by remember { mutableStateOf<PersonSummary?>(null) }
    var failure by remember(api, query, profileId) { mutableStateOf(false) }
    val people by produceState<List<PersonSummary>?>(null, api, query, profileId) {
        value = null
        if (query.isNotBlank()) delay(170)
        value = try {
            api.searchPeople(query.trim(), limit = 100, contacts = true, profileId = profileId, forMerge = true)
        } catch (e: Exception) {
            e.rethrowCancellation()
            failure = true
            emptyList()
        }
    }
    fun add(guest: CalendarGuest) {
        if (guest.email.lowercase() !in unavailable) {
            onAdd(guest)
            chosen = null
            query = ""
        }
    }
    val person = chosen
    val address = calendarGuestEmail(query)
    val validTyped = address != null && address.lowercase() !in unavailable
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (person == null) "Add guests" else person.displayName.ifBlank { "Choose an email" }) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (person == null) {
                    OutlinedTextField(query, { query = it }, label = { Text("Find a contact or type an email") },
                        singleLine = true, modifier = Modifier.fillMaxWidth())
                    if (address != null) TextButton(enabled = validTyped, onClick = { add(CalendarGuest(address)) }) {
                        Text(if (validTyped) "Add $address" else "$address is already on the event")
                    } else if ('@' in query) {
                        Text("Enter one complete email address", style = MaterialTheme.typography.bodySmall)
                    }
                    when {
                        failure -> Text("Contacts could not be loaded", style = MaterialTheme.typography.bodySmall)
                        people == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                        people.orEmpty().isEmpty() -> Text("No matching contacts", style = MaterialTheme.typography.bodySmall)
                    }
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 296.dp)) {
                        items(people.orEmpty(), key = { it.id }) { result ->
                            val addresses = calendarContactAddresses(result)
                            val available = addresses.any { it.email.lowercase() !in unavailable }
                            Column(Modifier.fillMaxWidth().clickable(enabled = available) {
                                if (addresses.size == 1) add(addresses.single()) else chosen = result
                            }.padding(vertical = 9.dp)) {
                                Text(result.displayName.ifBlank { "Unknown contact" })
                                Text(when {
                                    addresses.isEmpty() -> "No email address"
                                    !available -> "Already on the event"
                                    addresses.size == 1 -> addresses.single().email
                                    else -> "${addresses.size} email addresses"
                                }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                } else {
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 296.dp)) {
                        items(calendarContactAddresses(person), key = { it.email }) { guest ->
                            TextButton(enabled = guest.email.lowercase() !in unavailable, onClick = { add(guest) }) {
                                Text(guest.email)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
        dismissButton = if (person == null) null else ({ TextButton(onClick = { chosen = null }) { Text("Back") } }),
    )
}
