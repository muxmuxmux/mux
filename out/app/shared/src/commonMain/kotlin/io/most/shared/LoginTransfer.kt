package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * One row of the sign-in checklist: an account this device still needs to link or sign in to
 * (core-api.md `logins.checklist`). It never carries a secret value.
 */
@Serializable
data class LoginItem(
    val network: String,
    val account: String = "",
    val label: String = "",
    val treatment: String,
    val status: String,
)

object LoginTreatment {
    const val Link = "link"
    const val Reauth = "reauth"
    const val PhoneOnly = "phone_only"
}

/** Meta sessions are added one at a time, days apart (safety.md "Rules"). */
val MetaLoginNetworks = setOf("whatsapp", "messenger", "instagram")

/** How long a new Meta session is left alone before the next one is offered. */
const val MetaLinkSpacingMs = 3L * 24 * 60 * 60 * 1000

/** Networks that link by scanning a QR code with the phone's own app: the fastest rows. */
private val qrNetworks = listOf("telegram", "signal")

/** What a checklist row says under its title. */
fun loginChecklistSummary(item: LoginItem): String = when (item.treatment) {
    LoginTreatment.Link -> when (item.network) {
        "telegram", "signal" -> "Link this Mac as a new device by scanning a QR code with the phone's app. The phone stays signed in."
        "whatsapp" -> "Link this Mac as a new device by scanning a QR code with WhatsApp. Meta accounts are linked one at a time, days apart."
        in MetaLoginNetworks -> "Link this Mac as a new session. Meta accounts are linked one at a time, days apart."
        else -> "Sign in on this Mac as a new session. The phone stays signed in."
    }
    LoginTreatment.Reauth -> "Sign in again on this Mac. This sign-in can't be shared without signing one device out."
    LoginTreatment.PhoneOnly -> when (item.network) {
        "gmessages" -> "Stays on your phone: Google Messages allows one active web session."
        "line" -> "Stays on your phone: LINE allows one session of this kind."
        else -> "Stays on your phone."
    }
    else -> ""
}

/**
 * Rows still to act on, quickest first: QR links, other links, sign-ins, then Meta links (paced),
 * then accounts that stay on the phone.
 */
fun pendingLoginChecklist(items: List<LoginItem>): List<LoginItem> {
    fun rank(it: LoginItem): Int = when {
        it.treatment == LoginTreatment.PhoneOnly -> 5
        it.network in MetaLoginNetworks -> 4
        it.treatment == LoginTreatment.Link && it.network in qrNetworks -> 0
        it.treatment == LoginTreatment.Link -> 1
        it.treatment == LoginTreatment.Reauth -> 2
        else -> 3
    }
    return items.filter { it.status == "pending" }
        .sortedWith(compareBy<LoginItem>({ rank(it) }, { qrNetworks.indexOf(it.network) }, { listOf("whatsapp", "messenger", "instagram").indexOf(it.network) }, { it.network }, { it.label }))
}

/** One checklist row and whether its sign-in can start now. */
data class LoginChecklistStep(val item: LoginItem, val canSignIn: Boolean, val waitUntilMs: Long? = null)

/**
 * Applies the Meta pacing: only the first pending Meta row is offered, and only once the newest
 * Meta account on this device is [MetaLinkSpacingMs] old. [accounts] are this device's accounts.
 */
fun loginChecklistPlan(pending: List<LoginItem>, accounts: List<Account>, nowMs: Long): List<LoginChecklistStep> {
    val lastMeta = accounts.filter { it.network in MetaLoginNetworks }.maxOfOrNull { it.createdTs }
    val metaReadyAt = lastMeta?.let { it + MetaLinkSpacingMs }
    var metaOffered = false
    return pending.map { item ->
        when {
            !loginChecklistCanSignIn(item) -> LoginChecklistStep(item, false)
            item.network !in MetaLoginNetworks -> LoginChecklistStep(item, true)
            metaOffered -> LoginChecklistStep(item, false)
            else -> {
                metaOffered = true
                if (metaReadyAt != null && nowMs < metaReadyAt) LoginChecklistStep(item, false, metaReadyAt)
                else LoginChecklistStep(item, true)
            }
        }
    }
}

/** When a paced Meta row becomes available, as "in N days" or "tomorrow". */
fun metaWaitLabel(readyAtMs: Long, nowMs: Long): String {
    val day = 24L * 60 * 60 * 1000
    val days = ((readyAtMs - nowMs + day - 1) / day).coerceAtLeast(1)
    return if (days == 1L) "tomorrow" else "in $days days"
}

/** The sign-in a checklist row opens in one tap: the network's recommended flow, else its first. */
fun loginChecklistFlow(network: NetworkInfo?): LoginFlow? =
    network?.flows?.firstOrNull { it.recommended } ?: network?.flows?.firstOrNull()

/** Whether a row offers a sign-in action; accounts that stay on the phone only offer dismissal. */
fun loginChecklistCanSignIn(item: LoginItem): Boolean =
    item.treatment == LoginTreatment.Link || item.treatment == LoginTreatment.Reauth

suspend fun Api.loginsChecklist(): List<LoginItem> = client.request("logins.checklist")

suspend fun Api.loginsChecklistDismiss(item: LoginItem): List<LoginItem> =
    client.request("logins.checklist_dismiss", buildJsonObject {
        put("network", item.network)
        put("account", item.account)
    })
