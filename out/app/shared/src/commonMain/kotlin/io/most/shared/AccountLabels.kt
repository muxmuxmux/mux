package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState

// Which account a conversation is on, shown only when the user has several accounts on one network
// (views.md "Network branding").

/** The logged-in accounts, provided at the app root so rows and headers can name accounts. */
val LocalAccounts = compositionLocalOf { emptyList<Account>() }

/**
 * What changes the app-wide account list: an account's row or its removal, a paired device's accounts, a
 * Core restart and the archive on show.
 */
internal val AppAccountListEvents =
    setOf("account.changed", "account.removed", "devicesync.changed", "core.ready", "archive.current.changed")

/**
 * Reads the accounts once subscribed and again on each of [AppAccountListEvents]; a read that fails
 * keeps the list already shown.
 */
internal suspend fun observeAppAccounts(api: Api, onAccounts: (List<Account>) -> Unit) =
    observeAccountReads(api.client.events, AppAccountListEvents, read = { api.accounts() }, onValue = onAccounts, onError = {})

/** Loads the accounts and keeps them current as accounts change. */
@Composable
fun rememberAccounts(api: Api): List<Account> {
    val accounts by produceState(emptyList<Account>(), api) {
        observeAppAccounts(api) { value = it }
    }
    return accounts
}

/** A short form of an account's name: "+1 613…", "nadja@…", or the first characters of a name. */
fun shortAccountName(a: Account): String {
    val name = a.remoteName.ifBlank { a.id.substringAfter(':') }
    return when {
        '@' in name -> name.substringBefore('@') + "@…"
        name.length > 9 -> name.take(7).trimEnd() + "…"
        else -> name
    }
}

/** The short label of an account, or null when it is the only account on its network. */
fun accountLabel(accounts: List<Account>, accountId: String): String? {
    val a = accounts.firstOrNull { it.id == accountId } ?: return null
    if (accounts.count { it.network == a.network } < 2) return null
    return shortAccountName(a)
}

/** "WhatsApp" or, with several WhatsApp accounts, "WhatsApp · +1 613…". */
fun networkWithAccount(accounts: List<Account>, network: String, accountId: String): String =
    networkLabel(network) + (accountLabel(accounts, accountId)?.let { " · $it" } ?: "")
