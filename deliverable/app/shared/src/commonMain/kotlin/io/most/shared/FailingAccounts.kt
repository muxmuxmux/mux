package io.most.shared

/**
 * Failing accounts (views.md "Failing accounts"): the accounts the user has to act on, which turn the
 * hub's "…" dot red and badge its Accounts entry. They follow the Accounts page's health badges
 * ([healthOf]); a short connecting or reconnecting spell is not failing.
 */

/** How long an amber badge may hold before its account counts as failing. */
const val StuckAmberMs = 30 * 60_000L

/** An account's state and the earliest moment the hub knows it held it. */
data class SeenState(val state: String, val since: Long)

/**
 * Records when each account's current state was first seen. A state the hub saw before keeps its
 * time; a new one starts now. Accounts that are gone are dropped.
 */
fun observeAccountStates(prev: Map<String, SeenState>, accounts: List<Account>, now: Long): Map<String, SeenState> =
    accounts.associate { a ->
        val seen = prev[a.id]
        a.id to if (seen != null && seen.state == a.state) seen else SeenState(a.state, now)
    }

/**
 * Whether [acc] is failing at [now]. An amber badge counts once the hub has watched it hold for
 * [StuckAmberMs] since [seenSince]. The stored [Account.updatedTs] is not used: a state left over
 * from before the core started looks old, and a connector repeating its state rewrites it.
 * [gphotosSignIn] says Google Photos waits for the user to sign in again ([gphotosNeedsSignIn]).
 */
fun accountFailing(acc: Account, seenSince: Long?, now: Long, gphotosSignIn: Boolean = false): Boolean {
    if (acc.network == GPhotosNetwork && gphotosSignIn) return true
    // Only an account the user added can fail: a bridge installed with no login reports
    // UNCONFIGURED, which is the network's state, not a broken account.
    if (acc.state == "UNCONFIGURED" || (acc.bridgeId.isNotEmpty() && acc.loginId.isEmpty())) return false
    return when (healthOf(acc.state).level) {
        HealthLevel.Bad -> true
        HealthLevel.Busy -> seenSince != null && now - seenSince > StuckAmberMs
        HealthLevel.Good, HealthLevel.Unknown -> false
    }
}

/** When the hub first saw each account's current state, kept for the whole process. */
object AccountStateWatch {
    var seen: Map<String, SeenState> = emptyMap()
        private set

    fun observe(accounts: List<Account>, now: Long): Map<String, SeenState> =
        observeAccountStates(seen, accounts, now).also { seen = it }
}

/** How many accounts are failing at [now]; [seen] is from [observeAccountStates]. */
fun failingAccountCount(accounts: List<Account>, seen: Map<String, SeenState>, now: Long, gphotosSignIn: Boolean = false): Int =
    accounts.count { a -> accountFailing(a, seen[a.id]?.takeIf { it.state == a.state }?.since, now, gphotosSignIn) }

/**
 * Whether a Google Photos part waits for the user to sign in again, in an export whose links still
 * work (google-photos.md "Surviving a restart"); the import notification asks for the same sign-in.
 */
fun gphotosNeedsSignIn(s: GPhotosStatus): Boolean = gphotosSignInPart(s) != null

/** The first part waiting for a new sign-in in an export that has not expired. */
fun gphotosSignInPart(s: GPhotosStatus): GPhotosPart? {
    val expired = s.exports.filter { it.expired }.map { it.id }.toSet()
    return s.parts.firstOrNull { it.state == "sign_in" && it.exportId.isNotBlank() && it.exportId !in expired }
}

/** The dot on the hub's "…" button (views.md "Top bar"). */
enum class OverflowDot { None, Suggestions, Failing }

/** Red for failing accounts wins over the accent dot of open merge suggestions. */
fun overflowDot(failingAccounts: Int, suggestionCount: Int): OverflowDot = when {
    failingAccounts > 0 -> OverflowDot.Failing
    suggestionCount > 0 -> OverflowDot.Suggestions
    else -> OverflowDot.None
}
