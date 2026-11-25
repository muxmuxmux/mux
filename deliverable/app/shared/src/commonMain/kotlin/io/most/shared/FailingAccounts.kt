package io.most.shared

import kotlinx.serialization.Serializable

/**
 * Accounts that need attention (login-and-health.md "Needs attention"). The core decides it, one
 * rule for the hub's "…" dot and the Accounts page alike, and sends it with each account; the app
 * only shows it.
 */
@Serializable
data class AccountAttention(
    /** logged_out, bad_credentials, error, contacts_off, access_off, stuck, gphotos_sign_in. */
    val reason: String = "",
    /** A few words for the account's row: "Logged out by the network", "Not connected for 2 h". */
    val text: String = "",
    /** The row's one-tap fix: relogin, reconnect, contacts, gphotos_sign_in, or empty. */
    val fix: String = "",
)

/** Whether the account needs the user. */
fun accountFailing(acc: Account): Boolean = acc.attention != null

/** How many accounts need the user: the hub's Accounts badge and the Accounts page's red rows. */
fun failingAccountCount(accounts: List<Account>): Int = accounts.count(::accountFailing)

/**
 * An account's badge on the Accounts page. Red exactly when the core says it needs attention, with
 * its words; a red state the core does not count (a network installed with no login) shows grey.
 */
fun accountHealth(acc: Account): Health {
    acc.attention?.let { return Health(HealthLevel.Bad, it.text.ifBlank { healthOf(acc.state).label }, relogin = it.fix == "relogin") }
    val h = healthOf(acc.state)
    return if (h.level == HealthLevel.Bad) h.copy(level = HealthLevel.Unknown, relogin = false) else h
}

/** The label of an attention's fix button, or null when it has none. */
fun attentionFixLabel(fix: String): String? = when (fix) {
    "relogin" -> "Log in again"
    "reconnect" -> "Reconnect"
    "contacts" -> "Use phone contacts"
    "gphotos_sign_in" -> "Sign in again"
    else -> null
}

/** The first part waiting for a new sign-in in an export that has not expired. */
fun gphotosSignInPart(s: GPhotosStatus): GPhotosPart? {
    val expired = s.exports.filter { it.expired }.map { it.id }.toSet()
    return s.parts.firstOrNull { it.state == "sign_in" && it.exportId.isNotBlank() && it.exportId !in expired }
}

/** Sign in again for Google Photos: opens the Takeout browser on the export that waits for it. */
suspend fun Api.gphotosSignInAgain() {
    val s = gphotosStatus()
    val part = gphotosSignInPart(s) ?: return
    val export = s.exports.firstOrNull { it.id == part.exportId } ?: return
    GPhotosHook.openExport?.invoke(export.links, export.id)
}

/** The dot on the hub's "…" button (views.md "Top bar"). */
enum class OverflowDot { None, Suggestions, Failing }

/** Red for failing accounts wins over the green dot of open merge suggestions. */
fun overflowDot(failingAccounts: Int, suggestionCount: Int): OverflowDot = when {
    failingAccounts > 0 -> OverflowDot.Failing
    suggestionCount > 0 -> OverflowDot.Suggestions
    else -> OverflowDot.None
}

/** Events after which the hub reads the accounts again, for their attention. */
val AccountListEvents = setOf("account.changed", "account.removed", "gphotos.changed", "core.ready")
