package io.most.shared

import kotlinx.serialization.Serializable

// The cookie step's decisions that need no web view (login-and-health.md "Confirming the account"):
// when to ask, which account was found, and what picking one does. CookieLogin.android.kt drives them.

/**
 * How a network's cookie step finds and picks the signed-in account. [probe] is a JavaScript
 * expression whose promise resolves to `{accounts: [{index, name, email}], current}`; [usableIndex],
 * when set, is the only account index the connector can use; [switchUrl] followed by the URL-encoded
 * [switchContinue] (with `{email}` replaced) signs the login browser out and back in to one account.
 * [isolated] runs the step in its own web view profile, apart from every other sign-in.
 */
@Serializable
data class AccountPicker(
    val probe: String = "",
    val usableIndex: String = "",
    val switchUrl: String = "",
    val switchContinue: String = "",
    val isolated: Boolean = false,
)

/** One signed-in account the page reported; shown in the UI only, never logged. */
@Serializable
data class DetectedAccount(val index: String = "", val name: String = "", val email: String = "") {
    /** The account's line in the confirmation sheet. */
    val label: String get() = when {
        name.isNotBlank() && email.isNotBlank() -> "$name ($email)"
        email.isNotBlank() -> email
        name.isNotBlank() -> name
        else -> "Account ${index.ifBlank { "?" }}"
    }
}

/** What the probe reported: the signed-in accounts and the one the page shows. */
@Serializable
data class DetectedAccounts(val accounts: List<DetectedAccount> = emptyList(), val current: String = "")

/** What picking an account in the confirmation sheet does. */
sealed interface AccountChoice {
    /** Hand the collected values to the network. */
    data object Submit : AccountChoice

    /** The connector can't use this account as it is signed in: sign in to only it, at [url]. */
    data class SwitchTo(val url: String) : AccountChoice
}

/** Decides what confirming [chosen] does, given the network's [picker]. */
fun accountChoice(picker: AccountPicker?, chosen: DetectedAccount?): AccountChoice {
    if (picker == null || chosen == null || picker.usableIndex.isBlank() || chosen.index == picker.usableIndex) return AccountChoice.Submit
    if (picker.switchUrl.isBlank()) return AccountChoice.Submit
    val cont = picker.switchContinue.replace("{email}", urlEncode(chosen.email))
    return AccountChoice.SwitchTo(picker.switchUrl + urlEncode(cont))
}

/** The account the sheet preselects: the one the page shows, else the usable one, else the first. */
fun preselectedAccount(found: DetectedAccounts, picker: AccountPicker?): DetectedAccount? =
    found.accounts.firstOrNull { it.index == found.current }
        ?: found.accounts.firstOrNull { picker != null && it.index == picker.usableIndex }
        ?: found.accounts.firstOrNull()

/**
 * Whether a cookie step asks the user to confirm now: every required value is there, the page is
 * one the step waits for, nothing was confirmed yet, and the user did not already turn down these
 * very values. A cookie step never submits without this confirmation.
 */
class CookieConfirmGate {
    private var declined: Map<String, String>? = null
    var confirmed = false
        private set

    fun shouldAsk(values: Map<String, String>, complete: Boolean, urlOk: Boolean): Boolean =
        complete && urlOk && !confirmed && values != declined

    /** The user turned these values down ("Cancel"); ask again only once they change. */
    fun decline(values: Map<String, String>) { declined = values.toMap() }

    /** The user confirmed; the caller submits once. */
    fun confirm() { confirmed = true }

    /** A failed submit lets the user confirm again. */
    fun reopen() { confirmed = false }
}

private fun urlEncode(s: String): String = buildString {
    for (b in s.encodeToByteArray()) {
        val c = b.toInt() and 0xff
        val ch = c.toChar()
        if (ch in 'A'..'Z' || ch in 'a'..'z' || ch in '0'..'9' || ch in "-_.~") append(ch)
        else append('%').append("0123456789ABCDEF"[c shr 4]).append("0123456789ABCDEF"[c and 15])
    }
}
