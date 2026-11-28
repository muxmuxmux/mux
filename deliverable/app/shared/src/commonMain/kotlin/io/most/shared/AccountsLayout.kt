package io.most.shared

internal fun accountNetworkLabel(network: String): String =
    if (network == ArrivalsNetwork) "Quick Share" else networkLabel(network)

internal fun configuredAccounts(accounts: List<Account>): List<Account> =
    accounts.filterNot { it.state == "UNCONFIGURED" }

internal fun accountsInDisplayOrder(accounts: List<Account>): List<Account> =
    configuredAccounts(accounts).sortedWith(compareBy(
        { accountNetworkLabel(fileImportNetwork(it.network) ?: it.network).lowercase() },
        { accountDisplayName(it).lowercase() },
        { it.id },
    ))

internal data class AccountSetupChoice(val network: String, val accountCount: Int)

internal fun accountSetupChoices(
    accounts: List<Account>,
    available: Set<String>,
    singleAccountSources: Set<String>,
    restoreAccess: Set<String>,
): List<AccountSetupChoice> {
    val counts = configuredAccounts(accounts).groupingBy { it.network }.eachCount()
    return available.mapNotNull { network ->
        val count = counts[network] ?: 0
        if (network in singleAccountSources && count > 0 && network !in restoreAccess) null
        else AccountSetupChoice(network, count)
    }.sortedWith(compareBy(
        { it.accountCount > 0 },
        { accountNetworkLabel(it.network).lowercase() },
        { it.network },
    ))
}
