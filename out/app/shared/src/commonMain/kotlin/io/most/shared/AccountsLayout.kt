package io.most.shared

internal fun accountNetworkLabel(network: String): String =
    if (network == ArrivalsNetwork) "Quick Share" else FinderProvider.fromNetwork(network)?.label ?: networkLabel(network)

internal val Account.isPeerOnly: Boolean get() = peerDeviceId.isNotBlank()

internal fun Account.peerSourceLabel(): String = peerDeviceName.takeIf { it.isNotBlank() }?.let { "From $it" } ?: "From a paired device"

internal fun Account.peerConnectionLabel(): String =
    if (state == "CONNECTED") "Device connected" else "Device disconnected"

internal fun configuredAccounts(accounts: List<Account>): List<Account> =
    accounts.filterNot { it.state == "UNCONFIGURED" }

internal fun accountsInDisplayOrder(accounts: List<Account>): List<Account> =
    configuredAccounts(accounts).sortedWith(compareBy(
        { accountNetworkLabel(fileImportNetwork(it.network) ?: it.network).lowercase() },
        { accountDisplayName(it).lowercase() },
        { it.id },
    ))

internal enum class AccountGroup(val title: String) {
    Chats("Chats"), Email("Email"), Contacts("Contacts"), Calendar("Calendar"), Photos("Photos"),
    Code("Code"), Nearby("Nearby"), Local("Local"), Devices("Devices"), Other("Other"), PairedHistory("Paired device history"),
}

private fun accountGroup(account: Account): AccountGroup {
    val network = networkSpec(account.network)?.kind
    if (network == NetworkKind.Nearby) return AccountGroup.Nearby
    return when (account.kind) {
        "email" -> AccountGroup.Email
        "contacts" -> AccountGroup.Contacts
        "calendar" -> AccountGroup.Calendar
        "photos" -> AccountGroup.Photos
        "code" -> AccountGroup.Code
        "finder" -> AccountGroup.Devices
        "phone", "calls", "tracking", "files" -> AccountGroup.Local
        "sms" -> AccountGroup.Chats
        else -> when (account.network) {
            "maccontacts", "androidcontacts" -> AccountGroup.Contacts
            "maccalendar", "androidcalendar" -> AccountGroup.Calendar
            else -> when (network) {
                NetworkKind.Chat -> AccountGroup.Chats
                NetworkKind.Email -> AccountGroup.Email
                NetworkKind.Photos -> AccountGroup.Photos
                NetworkKind.Code -> AccountGroup.Code
                NetworkKind.Phone -> AccountGroup.Local
                else -> if (account.kind == "chat") AccountGroup.Chats else AccountGroup.Other
            }
        }
    }
}

internal data class AccountImportRow(val owner: Account, val provider: String, val ownerLabel: String?)
internal data class AccountsLayout(
    val groups: Map<AccountGroup, List<Account>>,
    val imports: List<AccountImportRow>,
    val pairedHistoryByAccount: Map<String, List<Account>>,
)

internal fun accountsLayout(accounts: List<Account>): AccountsLayout {
    val ordered = accountsInDisplayOrder(accounts)
    val visible = ordered.filterNot { !it.isPeerOnly && isLegacyFileImport(it.network) }
    val setupById = visible.filterNot { it.isPeerOnly }.associateBy { it.id }
    val pairedHistory = visible.filter { it.isPeerOnly }.mapNotNull { peer ->
        val local = setupById[peer.sameProviderAccountId]?.takeIf { !it.importedPlaceholder && it.network == peer.network }
        val imported = setupById[peer.sameImportedAccountId]?.takeIf { it.importedPlaceholder && it.network == peer.network }
        (local ?: imported)?.let { it.id to peer }
    }
    val attachedIds = pairedHistory.mapTo(mutableSetOf()) { (_, peer) -> peer.id }
    val groups = visible.filterNot { it.id in attachedIds }.groupBy {
        if (it.isPeerOnly && networkSpec(it.network) == null) AccountGroup.PairedHistory else accountGroup(it)
    }
    val byProvider = ordered.filterNot { it.isPeerOnly }.mapNotNull { owner ->
        val provider = fileImportNetwork(owner.network) ?: owner.network.takeIf { it == GPhotosNetwork }
        provider?.let { it to owner }
    }.groupBy({ it.first }, { it.second })
    val imports = byProvider.flatMap { (provider, owners) ->
        val names = owners.groupBy { accountDisplayName(it).lowercase() }
        owners.map { owner ->
            val name = accountDisplayName(owner)
            val sameName = names.getValue(name.lowercase())
            val label = when {
                owners.size == 1 -> null
                sameName.size == 1 -> name
                owner.remoteName.isNotBlank() && !owner.remoteName.equals(name, ignoreCase = true) &&
                    sameName.count { it.remoteName.equals(owner.remoteName, ignoreCase = true) } == 1 ->
                    "$name · ${owner.remoteName}"
                else -> "$name · Account ${sameName.indexOf(owner) + 1}"
            }
            AccountImportRow(owner, provider, label)
        }
    }
    return AccountsLayout(groups, imports, pairedHistory.groupBy({ it.first }, { it.second }))
}

internal data class AccountSetupChoice(val network: String, val accountCount: Int, val unavailable: String? = null)

internal fun googleMessagesSetupNote(mac: Boolean, network: NetworkInfo?): String? =
    if (mac && network?.flows.isNullOrEmpty()) "Pairing is unavailable on Mac. Use Google Messages on your Android phone."
    else null

internal fun unavailableMacAccountSetup(mac: Boolean, messages: NetworkInfo?): Map<String, String> = buildMap {
    if (!mac) return@buildMap
    googleMessagesSetupNote(mac, messages)?.let { put("gmessages", it) }
    put(PhoneSmsNetwork, "Phone SMS reads texts from Android. Mac has no Phone SMS source.")
    put("steam", "To connect Steam Friends, use mux on Android. Steam sign-in is unavailable on Mac.")
    put("bonjour", "Bonjour chat discovery is unavailable in mux on Mac. Set it up in mux on Android.")
    put("bitchat", "Bitchat Bluetooth discovery is unavailable in mux on Mac. Set it up in mux on Android.")
    put("localsend", "LocalSend discovery is unavailable in mux on Mac. Set it up in mux on Android.")
    put("kdeconnect", "KDE Connect pairing is unavailable in mux on Mac. Set it up in mux on Android.")
    put(ArrivalsNetwork, "Quick Share history reads the arrivals folder on Android. Use mux on Android.")
}

internal fun accountSetupChoices(
    accounts: List<Account>,
    available: Set<String>,
    singleAccountSources: Set<String>,
    restoreAccess: Set<String>,
    unavailable: Map<String, String> = emptyMap(),
): List<AccountSetupChoice> {
    val counts = configuredAccounts(accounts).filterNot { it.isPeerOnly }.groupingBy { it.network }.eachCount()
    return (available + unavailable.keys).mapNotNull { network ->
        val count = counts[network] ?: 0
        if (network in singleAccountSources && count > 0 && network !in restoreAccess) null
        else AccountSetupChoice(network, count, unavailable[network])
    }.sortedWith(compareBy(
        { it.accountCount > 0 },
        { accountNetworkLabel(it.network).lowercase() },
        { it.network },
    ))
}
