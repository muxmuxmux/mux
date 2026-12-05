package io.most.shared

import kotlinx.coroutines.flow.MutableStateFlow

/** Optional local sources registered by the platform host. */
object SystemSourcesHook {
    val states = MutableStateFlow<Map<String, String>>(emptyMap())
    var sync: ((String) -> Unit)? = null
    var stop: (suspend (String) -> Unit)? = null
    var openMessages: (() -> Unit)? = null
}

internal fun systemSourceSummary(state: String): String = when (state) {
    "ready" -> "Synced from this Mac"
    "limited", "limited_catching_up" -> "Allow full Photos access in System Settings to browse the library"
    "catching_up" -> "Importing history"
    "denied" -> "Allow access in System Settings → Privacy & Security, then retry"
    "restricted" -> "macOS restricts access to this source"
    "permission_error" -> "macOS could not complete the permission request. Select this source to retry"
    "core_unavailable" -> "Waiting for the local Core. Select this source to retry"
    "needs_access" -> "Select this source to request access"
    "waiting" -> "Waiting for system permission"
    "syncing" -> "Checking access and reading this Mac…"
    else -> "Could not read this source. Retry"
}

internal val nativeMacNetworks = setOf("maccontacts", "maccalendar", "imessage", "macphotos")

private const val SetupAccountPrefix = "mac-source:"

internal fun setupSourceFromAccountId(id: String): String? =
    id.takeIf { it.startsWith(SetupAccountPrefix) }?.removePrefix(SetupAccountPrefix)

internal fun accountsWithNativeSetup(accounts: List<Account>, states: Map<String, String>): List<Account> =
    accounts + states.keys.filter { network -> accounts.none { it.network == network && it.state != "UNCONFIGURED" } }
        .map { network ->
            Account(id = SetupAccountPrefix + network, network = network, remoteName = accountNetworkLabel(network))
        }

internal fun systemSourceBusy(state: String): Boolean = state == "waiting" || state == "syncing"
