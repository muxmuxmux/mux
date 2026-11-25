package io.most.shared

// The Accounts page's layout (login-and-health.md "Accounts page"): one folding row per available
// network, its accounts and actions under it. AccountsScreen.kt draws it.

/** The rail's network groups, used only to order the networks on the page. */
enum class AccountGroup { Phone, Chats, Social, Email, GitHub, Nearby, Photos, Tracking }

/** The phone's own sources: call history, contacts and calendars. */
private val phoneNetworks = setOf(PhoneNetwork, "androidcontacts", "maccontacts", "qrcontacts", "androidcalendar", "maccalendar")

/** The group an account's network belongs to, matching the rail's network groups (views.md "Channel rail"). */
private fun accountGroupOf(network: String, kind: String?): AccountGroup = when {
    network == GPhotosNetwork -> AccountGroup.Photos
    network == TrackingNetwork -> AccountGroup.Tracking
    network in phoneNetworks || kind == "contacts" || kind == "calendar" -> AccountGroup.Phone
    else -> when (railGroupOf(RailChannel("net:$network", networkLabel(network), network))) {
        RailGroup.Phone -> AccountGroup.Phone
        RailGroup.Email -> AccountGroup.Email
        RailGroup.GitHub -> AccountGroup.GitHub
        RailGroup.Nearby -> AccountGroup.Nearby
        RailGroup.Social -> AccountGroup.Social
        RailGroup.Travel, RailGroup.Shopping -> AccountGroup.Tracking
        RailGroup.Chats -> AccountGroup.Chats
    }
}

/**
 * An account's indicator on the page: red while it needs attention, amber while it connects, and
 * none otherwise. A healthy account shows no dot.
 */
fun accountIndicator(acc: Account): HealthLevel? = when (accountHealth(acc).level) {
    HealthLevel.Bad -> HealthLevel.Bad
    HealthLevel.Busy -> HealthLevel.Busy
    HealthLevel.Good, HealthLevel.Unknown -> null
}

/** One network's row, with its account count and the accounts matching the current search. */
data class NetworkSection(
    val network: String,
    val accounts: List<Account>,
    val accountCount: Int,
    val indicator: HealthLevel?,
    val expanded: Boolean,
) {
    val title: String get() = "${accountNetworkLabel(network)} · $accountCount"
}

private fun accountNetworkLabel(network: String): String =
    if (network == ArrivalsNetwork) "Quick Share" else networkLabel(network)

/** The search field shows once there are more accounts than this. */
const val AccountsSearchAfter = 8

/** Whether the account matches the search: its name, label, network or account ID. */
fun accountMatches(acc: Account, query: String): Boolean {
    val q = query.trim()
    if (q.isEmpty()) return true
    return listOf(accountDisplayName(acc), acc.remoteName, acc.prefs.label, accountNetworkLabel(acc.network), acc.network)
        .any { it.contains(q, ignoreCase = true) }
}

/**
 * Lays out the available networks and networks with accounts, in the rail's group order.
 * A network opens when tapped this visit, when it needs attention or when saved open.
 * Search opens every matching network and filters its account rows.
 */
fun accountsLayout(
    accounts: List<Account>,
    saved: Map<String, Boolean> = emptyMap(),
    query: String = "",
    session: Map<String, Boolean> = emptyMap(),
    available: Set<String> = emptySet(),
): List<NetworkSection> {
    val byNetwork = accounts.groupBy { it.network }
    val q = query.trim()
    return (available + byNetwork.keys).mapNotNull { network ->
        val all = byNetwork[network].orEmpty().filterNot { it.state == "UNCONFIGURED" }
        val matching = all.filter { accountMatches(it, q) }
        val nameMatches = accountNetworkLabel(network).contains(q, ignoreCase = true) ||
            network.contains(q, ignoreCase = true)
        if (!nameMatches && matching.isEmpty()) return@mapNotNull null

        val levels = matching.mapNotNull(::accountIndicator)
        val worst = if (HealthLevel.Bad in levels) HealthLevel.Bad else levels.firstOrNull()
        val expanded = when {
            q.isNotEmpty() -> true
            network in session -> session.getValue(network)
            worst != null -> true
            else -> saved[network] ?: false
        }
        NetworkSection(network, matching.sortedBy { accountDisplayName(it).lowercase() }, all.size, worst, expanded)
    }.sortedWith(compareBy(
        { accountGroupOf(it.network, byNetwork[it.network]?.firstOrNull()?.kind).ordinal },
        { accountNetworkLabel(it.network).lowercase() },
    ))
}

/** The user's open and closed networks, as saved: "gmail=1,whatsapp=0". */
fun encodeAccountSections(choices: Map<String, Boolean>): String =
    choices.entries.sortedBy { it.key }.joinToString(",") { "${it.key}=${if (it.value) 1 else 0}" }

fun decodeAccountSections(s: String?): Map<String, Boolean> =
    s.orEmpty().split(',').mapNotNull { part ->
        val (k, v) = part.split('=').takeIf { it.size == 2 } ?: return@mapNotNull null
        if (k.isBlank() || v !in setOf("0", "1")) null else k to (v == "1")
    }.toMap()

/** The saved key of the Accounts page's open and closed networks. */
const val AccountSectionsPref = "accounts.networks"
