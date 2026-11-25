package io.most.shared

// The Accounts page's layout (login-and-health.md "Accounts page"): one folding row per network that
// has accounts, its accounts under it. Pure logic; AccountsScreen.kt draws it.

/** The rail's network groups, used only to order the networks on the page. */
enum class AccountGroup { Phone, Chats, Social, Email, GitHub, Nearby, Photos, Tracking }

/** The phone's own sources: call history, contacts and calendars. */
private val phoneNetworks = setOf(PhoneNetwork, "androidcontacts", "maccontacts", "qrcontacts")

/** The group an account's network belongs to, matching the rail's network groups (views.md "Channel rail"). */
fun accountGroupOf(acc: Account): AccountGroup = when {
    acc.network == GPhotosNetwork -> AccountGroup.Photos
    acc.network == TrackingNetwork -> AccountGroup.Tracking
    acc.network in phoneNetworks || acc.kind == "contacts" || acc.kind == "calendar" -> AccountGroup.Phone
    else -> when (railGroupOf(RailChannel("net:${acc.network}", networkLabel(acc.network), acc.network))) {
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

/** One network's row: its accounts, the worst indicator among them, and whether it is open. */
data class NetworkSection(val network: String, val accounts: List<Account>, val indicator: HealthLevel?, val expanded: Boolean) {
    /** "Gmail · 3". */
    val title: String get() = "${networkLabel(network)} · ${accounts.size}"

    /** Whether one of its accounts is red or amber: it opens when the page loads. */
    val problem: Boolean get() = indicator != null
}

/** The search field shows once there are more accounts than this. */
const val AccountsSearchAfter = 8

/** Whether the account matches the search: its name, label, network or account ID. */
fun accountMatches(acc: Account, query: String): Boolean {
    val q = query.trim()
    if (q.isEmpty()) return true
    return listOf(accountDisplayName(acc), acc.remoteName, acc.prefs.label, networkLabel(acc.network), acc.network)
        .any { it.contains(q, ignoreCase = true) }
}

/**
 * Lays the page out: one section per network with accounts, in the rail's group order, then by name.
 * A network opens when the user opened it during this visit ([session]); otherwise a network with a
 * red or amber account is open, and any other keeps the user's saved choice ([saved]), closed by
 * default. While searching, every network with a match is open.
 */
fun accountsLayout(
    accounts: List<Account>,
    saved: Map<String, Boolean> = emptyMap(),
    query: String = "",
    session: Map<String, Boolean> = emptyMap(),
): List<NetworkSection> =
    accounts.filter { accountMatches(it, query) }
        .groupBy { it.network }
        .map { (network, list) ->
            val levels = list.mapNotNull(::accountIndicator)
            val worst = if (HealthLevel.Bad in levels) HealthLevel.Bad else levels.firstOrNull()
            val expanded = when {
                query.isNotBlank() -> true
                network in session -> session.getValue(network)
                worst != null -> true
                else -> saved[network] ?: false
            }
            NetworkSection(network, list.sortedBy { accountDisplayName(it).lowercase() }, worst, expanded)
        }
        .sortedWith(compareBy({ accountGroupOf(it.accounts.first()).ordinal }, { networkLabel(it.network).lowercase() }))

/** "+ Add another Gmail account". */
fun addAnotherLabel(network: String): String = "Add another ${networkLabel(network)} account"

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
