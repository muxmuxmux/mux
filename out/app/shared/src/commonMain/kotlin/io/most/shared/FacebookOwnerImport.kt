package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.onSubscription
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class FacebookOwnerPreview(
    val state: String = "not_present",
    val fields: List<String> = emptyList(),
    val people: Int = 0,
    @SerialName("owner_profile_digest") val digest: String = "",
) {
    val fieldLabels: List<String> get() = fields.mapNotNull(facebookOwnerFieldLabels::get).distinct()
    val canInclude: Boolean get() = state in setOf("verified", "archive_only") &&
        digest.isNotBlank() && fieldLabels.isNotEmpty()
    fun chosenDigest(included: Boolean): String? = digest.takeIf { included && canInclude }
}

private val facebookOwnerFieldLabels = mapOf(
    "name" to "Name",
    "email" to "Current email",
    "birthday" to "Birthday",
    "gender" to "Gender",
    "previous_names" to "Previous names",
    "registration_timestamp" to "Registration date",
    "profile_uri" to "Facebook profile link",
)

@Serializable
internal data class FacebookImportedOwner(
    val source: String = "",
    val verification: String = "",
    val name: String = "",
    val email: String = "",
    val birthday: FacebookOwnerBirthday? = null,
    val gender: String = "",
    @SerialName("previous_names") val previousNames: List<String> = emptyList(),
    @SerialName("registration_timestamp") val registrationTimestamp: Long = 0,
    @SerialName("profile_uri") val profileUri: String = "",
)

@Serializable
internal data class FacebookOwnerBirthday(val year: Int = 0, val month: Int = 0, val day: Int = 0) {
    fun label(): String = if (month !in 1..12 || day !in 1..31) "" else
        listOfNotNull(year.takeIf { it > 0 }?.toString(), month.toString().padStart(2, '0'), day.toString().padStart(2, '0'))
            .joinToString("-")
}

@Serializable
private data class FacebookOwnerReadback(val profile: FacebookImportedOwner? = null)

internal suspend fun Api.previewFacebookOwner(accountId: String, fd: Int): FacebookOwnerPreview =
    client.request("directory.facebook_profile_preview", buildJsonObject {
        put("account_id", accountId)
        put("fd", fd)
    })

internal fun JsonObjectBuilder.facebookOwnerConsent(digest: String?) {
    if (!digest.isNullOrBlank()) {
        put("include_owner_profile", true)
        put("owner_profile_digest", digest)
    }
}

internal suspend fun Api.facebookImportedOwner(accountId: String): FacebookImportedOwner? =
    client.request<FacebookOwnerReadback>("directory.facebook_profile", buildJsonObject {
        put("account_id", accountId)
    }).profile?.takeIf { it.source == "facebook_archive" }

@Composable
internal fun rememberFacebookImportedOwner(api: Api, accountId: String, enabled: Boolean): FacebookImportedOwner? {
    val scope = LocalProfiles.current?.active
    val active = enabled && LocalScreenActive.current
    val owner by key(api, accountId, scope, active) {
        produceState<FacebookImportedOwner?>(null) {
            if (!active) return@produceState
            suspend fun refresh() {
                value = try {
                    api.facebookImportedOwner(accountId)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    null
                }
            }
            // Listening starts before the first read, so a change during it is read too.
            api.client.events.onSubscription { refresh() }.collect { event ->
                val changed = (event["account_id"] as? JsonPrimitive)?.content
                if (changed != null && changed != accountId) return@collect
                when (event.type()) {
                    "directory.import_changed" -> refresh()
                    "account.changed", "account.removed", "profiles.changed" -> {
                        value = null
                        refresh()
                    }
                }
            }
        }
    }
    return owner
}

@Composable
internal fun FacebookOwnerImportChoice(preview: FacebookOwnerPreview, selected: Boolean, onSelect: (Boolean) -> Unit) {
    when {
        preview.state == "mismatch" -> Text("The archive profile belongs to a different Facebook account.")
        !preview.canInclude -> Unit
        else -> Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            val summary = if (preview.state == "verified") "The archive matches this linked account."
                else "Facebook account ownership could not be verified. Save these details as archive information only."
            Row(Modifier.fillMaxWidth().toggleable(selected, role = Role.Checkbox, onValueChange = onSelect)
                .padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Checkbox(selected, onCheckedChange = null)
                Column {
                    Text("Save account-holder profile")
                    Text(summary, style = MaterialTheme.typography.bodySmall)
                    Text(preview.fieldLabels.joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

@Composable
internal fun FacebookImportedOwnerDetails(owner: FacebookImportedOwner, accountName: String) {
    SettingsHeader("Imported Facebook profile")
    if (accountName.isNotBlank()) Text(accountName, style = MaterialTheme.typography.bodyMedium)
    Text(if (owner.verification == "linked_account") "Facebook archive · Verified linked account"
        else "Facebook archive · Ownership not verified", style = MaterialTheme.typography.bodySmall)
    val values = listOf(
        "name" to owner.name, "email" to owner.email, "birthday" to owner.birthday?.label().orEmpty(),
        "gender" to owner.gender, "previous_names" to owner.previousNames.joinToString(", "),
        "registration_timestamp" to if (owner.registrationTimestamp > 0) shortDate(owner.registrationTimestamp * 1_000) else "",
        "profile_uri" to owner.profileUri,
    )
    for ((field, value) in values) if (value.isNotBlank()) SettingsRow(facebookOwnerFieldLabels.getValue(field), value)
}
