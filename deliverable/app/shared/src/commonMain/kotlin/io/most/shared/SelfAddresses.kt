package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The user's own identities (people.md "Marking yourself"): This is me, This address is mine, and
// Settings → People & contacts → My addresses with its "Is this you?" candidates.

/** One of the user's own identities, or an "Is this you?" candidate. */
@Serializable
data class SelfAddress(
    val identityId: Long = 0,
    val network: String = "",
    val nativeId: String = "",
    val name: String = "",
    /** An account's own identity: it cannot be removed. */
    val account: Boolean = false,
    /** Marked by the user: Remove undoes the mark. */
    val marked: Boolean = false,
    /** How many sent messages a candidate was seen on. */
    val messages: Int = 0,
)

@Serializable
data class SelfAddresses(
    val addresses: List<SelfAddress> = emptyList(),
    val candidates: List<SelfAddress> = emptyList(),
)

suspend fun Api.selfAddresses(): SelfAddresses = client.request("people.self_addresses", buildJsonObject {})

/** This is me (a whole person) or This address is mine (some of its identities). */
suspend fun Api.markSelf(personId: Long = 0, identityIds: List<Long> = emptyList()) {
    GraphNetworkPrefetch.clear()
    client.call("people.self_mark", buildJsonObject { put("person_id", personId); put("identity_ids", longs(identityIds)) })
}

/** Remove in My addresses: undoes the mark. */
suspend fun Api.unmarkSelf(identityIds: List<Long>) {
    GraphNetworkPrefetch.clear()
    client.call("people.self_unmark", buildJsonObject { put("identity_ids", longs(identityIds)) })
}

/** Answers an "Is this you?" candidate: [mine] is This is me, otherwise Not me. */
suspend fun Api.answerSelfCandidate(c: SelfAddress, mine: Boolean) {
    GraphNetworkPrefetch.clear()
    client.call("people.self_candidate", buildJsonObject {
        put("network", c.network); put("native_id", c.nativeId); put("state", if (mine) "mine" else "not_mine")
    })
}

/** What a profile ⋮ item does (people.md "Marking yourself"). */
sealed interface ProfileMenuAction {
    data class MarkSelf(val personId: Long) : ProfileMenuAction
    data class UnmarkSelf(val identityIds: List<Long>) : ProfileMenuAction
}

/** One item of the profile's ⋮ menu; an item with no [action] is a note, shown disabled. */
data class ProfileMenuItem(val label: String, val action: ProfileMenuAction?)

/**
 * The self items of a profile's ⋮ menu: This is me on someone else; This isn't me on the user's
 * own person, undoing the user's marks; marks from accounts cannot be undone, and the menu says so.
 */
fun profileSelfMenuItems(p: PersonDetail): List<ProfileMenuItem> = when {
    !p.isSelf -> listOf(ProfileMenuItem("This is me", ProfileMenuAction.MarkSelf(p.id)))
    p.selfMarked.isEmpty() -> listOf(ProfileMenuItem("You, from your accounts: this can't be undone", null))
    p.identities.any { it.id !in p.selfMarked } -> listOf(
        ProfileMenuItem("This isn't me", ProfileMenuAction.UnmarkSelf(p.selfMarked)),
        ProfileMenuItem("Addresses from your accounts stay yours", null),
    )
    else -> listOf(ProfileMenuItem("This isn't me", ProfileMenuAction.UnmarkSelf(p.selfMarked)))
}

/** Runs a profile ⋮ item's action. */
suspend fun Api.runProfileMenuAction(a: ProfileMenuAction) = when (a) {
    is ProfileMenuAction.MarkSelf -> markSelf(personId = a.personId)
    is ProfileMenuAction.UnmarkSelf -> unmarkSelf(a.identityIds)
}

/** The line under an address in My addresses. */
fun selfAddressNote(a: SelfAddress): String = when {
    a.marked -> "Marked by you"
    else -> "From your account"
}

/** The line under an "Is this you?" candidate. */
fun selfCandidateNote(c: SelfAddress): String =
    if (c.messages == 1) "On 1 message you sent" else "On ${c.messages} messages you sent"

/** Settings → People & contacts → My addresses. */
@Composable
fun MyAddressesPage(api: Api) {
    var data by remember { mutableStateOf<SelfAddresses?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() {
        data = try { api.selfAddresses() } catch (e: Exception) { e.rethrowCancellation(); error = e.message; data }
    }
    LaunchedEffect(api) {
        load()
        api.client.events.collect { if (it.isPeopleEvent()) load() }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; load() } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    Text("Your own addresses never show as someone else: not in the hub, suggestions, new conversations or Graph. " +
        "Mail sent from them counts as yours.",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) }
    val d = data
    if (d == null) {
        Text("Loading…", modifier = Modifier.padding(16.dp))
        return
    }
    SettingsHeader("Yours")
    if (d.addresses.isEmpty()) {
        Text("None yet. Mark one from a contact's ⋮ menu: This is me.", style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
    }
    for (a in d.addresses) {
        SelfAddressRow(a, selfAddressNote(a)) {
            if (a.marked) TextButton(onClick = { act { api.unmarkSelf(listOf(a.identityId)) } }) { Text("Remove") }
        }
    }
    if (d.candidates.isNotEmpty()) {
        SettingsHeader("Is this you?")
        for (c in d.candidates) {
            SelfAddressRow(c, selfCandidateNote(c)) {
                TextButton(onClick = { act { api.answerSelfCandidate(c, mine = false) } }) { Text("Not me") }
                TextButton(onClick = { act { api.answerSelfCandidate(c, mine = true) } }) { Text("This is me") }
            }
        }
    }
}

@Composable
private fun SelfAddressRow(a: SelfAddress, note: String, actions: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(a.network, 20)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(a.nativeId, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val sub = listOf(a.name.takeIf { it.isNotBlank() && it != a.nativeId }, networkLabel(a.network), note).filterNotNull()
            Text(sub.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        actions()
    }
}
