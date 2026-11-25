package io.most.shared

// The Accounts page's layout (login-and-health.md "Accounts page"): accounts that need attention
// pinned at the top, then every account as one row in its network group, each group a collapsible
// section. Pure logic; AccountsScreen.kt draws it.

/** The Accounts page's groups, in order: the rail's network groups, then Photos and Tracking. */
enum class AccountGroup(val key: String, val label: String) {
    Phone("phone", "Phone"),
    Chats("chats", "Chats"),
    Social("social", "Social"),
    Email("email", "Email"),
    GitHub("github", "GitHub"),
    Nearby("nearby", "Nearby"),
    Photos("photos", "Photos"),
    Tracking("tracking", "Tracking"),
}

/** The phone's own sources: call history, contacts and calendars. */
private val phoneNetworks = setOf(PhoneNetwork, "androidcontacts", "maccontacts", "qrcontacts")

/** The group an account is listed in, matching the rail's network groups (views.md "Channel rail"). */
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

/** One group's section: its accounts, how many need attention, and whether it is open. */
data class AccountSection(val group: AccountGroup, val accounts: List<Account>, val failing: Int, val expanded: Boolean) {
    /** "Chats · 7". */
    val title: String get() = "${group.label} · ${accounts.size}"
}

/** The page: the "Needs attention" accounts, then the groups. */
data class AccountsLayout(val attention: List<Account>, val sections: List<AccountSection>) {
    /** "Needs attention · 2", or null while nothing needs it. */
    val attentionTitle: String? get() = if (attention.isEmpty()) null else "Needs attention · ${attention.size}"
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
 * Lays the page out. A group the user opened or closed keeps that choice ([choices], by group key);
 * otherwise it starts open only while one of its accounts needs attention. While searching, every
 * group with a match is open.
 */
fun accountsLayout(accounts: List<Account>, choices: Map<String, Boolean> = emptyMap(), query: String = ""): AccountsLayout {
    val shown = accounts.filter { accountMatches(it, query) }
    val byGroup = shown.groupBy(::accountGroupOf)
    val sections = AccountGroup.entries.mapNotNull { g ->
        val list = byGroup[g] ?: return@mapNotNull null
        val failing = list.count(::accountFailing)
        val expanded = if (query.isNotBlank()) true else choices[g.key] ?: (failing > 0)
        AccountSection(g, list.sortedBy { accountDisplayName(it).lowercase() }, failing, expanded)
    }
    return AccountsLayout(shown.filter(::accountFailing), sections)
}

/** The user's open and closed groups, as saved: "chats=1,email=0". */
fun encodeAccountSections(choices: Map<String, Boolean>): String =
    choices.entries.sortedBy { it.key }.joinToString(",") { "${it.key}=${if (it.value) 1 else 0}" }

fun decodeAccountSections(s: String?): Map<String, Boolean> =
    s.orEmpty().split(',').mapNotNull { part ->
        val (k, v) = part.split('=').takeIf { it.size == 2 } ?: return@mapNotNull null
        if (k.isBlank() || v !in setOf("0", "1")) null else k to (v == "1")
    }.toMap()

/** The saved key of the Accounts page's open and closed groups. */
const val AccountSectionsPref = "accounts.sections"
