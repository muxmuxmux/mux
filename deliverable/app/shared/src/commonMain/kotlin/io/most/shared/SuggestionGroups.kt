package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * Suggestions grouped around one anchor (people.md "Suggestions"): the anchor with each candidate and
 * the suggestion that pairs them.
 */
data class Matching<A, S>(val anchor: A, val candidates: List<Pair<S, A>>)

/**
 * Groups pair suggestions into one matching card per anchor. The anchor of a suggestion is the member
 * of the higher tier ([rank], lower first), then the one in the most suggestions, then the more
 * recently active one; each anchor gets one card, and cards and candidates keep the core's order.
 */
fun <S, A> groupByAnchor(
    suggestions: List<S>,
    members: (S) -> Pair<A, A>,
    key: (A) -> Long,
    recency: (A) -> Long,
    rank: (A) -> Int = { 0 },
): List<Matching<A, S>> {
    val count = HashMap<Long, Int>()
    for (s in suggestions) {
        val (a, b) = members(s)
        count[key(a)] = (count[key(a)] ?: 0) + 1
        count[key(b)] = (count[key(b)] ?: 0) + 1
    }
    val byWeight = compareBy<A>({ -rank(it) }, { count[key(it)] ?: 0 }, { recency(it) })
    val assigned = HashSet<Int>()
    val anchors = HashSet<Long>()
    val out = mutableListOf<Matching<A, S>>()
    for ((i, s) in suggestions.withIndex()) {
        if (i in assigned) continue
        val (a, b) = members(s)
        val aFirst = byWeight.compare(a, b) >= 0
        var anchor = if (aFirst) a else b
        if (key(anchor) in anchors) anchor = if (aFirst) b else a
        anchors += key(anchor)
        val picks = mutableListOf<Pair<S, A>>()
        for ((j, t) in suggestions.withIndex()) {
            if (j in assigned) continue
            val (x, y) = members(t)
            val other = when (key(anchor)) {
                key(x) -> y
                key(y) -> x
                else -> continue
            }
            assigned += j
            picks += t to other
        }
        out += Matching(anchor, picks)
    }
    return out
}

/**
 * The matching card: "Is <anchor> the same as…", the candidates to check, and Merge, Dismiss all and
 * Skip. [candidate] draws one candidate's details.
 */
@Composable
fun <A, S> MatchingCard(
    title: String,
    m: Matching<A, S>,
    candidateKey: (A) -> Long,
    candidate: @Composable (S, A) -> Unit,
    onMerge: (chosen: List<Pair<S, A>>, rest: List<Pair<S, A>>) -> Unit,
    onDismissAll: () -> Unit,
    onSkip: () -> Unit,
) {
    val chosen = remember(m) { mutableStateListOf<Long>() }
    Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
        Column(Modifier.padding(vertical = 6.dp)) {
            Text(title, fontWeight = FontWeight.Medium, modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
            for ((s, c) in m.candidates) {
                val k = candidateKey(c)
                Row(Modifier.fillMaxWidth().clickable { if (k in chosen) chosen.remove(k) else chosen.add(k) }
                    .padding(end = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = k in chosen, onCheckedChange = { if (it) chosen.add(k) else chosen.remove(k) })
                    Column(Modifier.weight(1f)) { candidate(s, c) }
                }
            }
            Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Button(enabled = chosen.isNotEmpty(), onClick = {
                    val (yes, no) = m.candidates.partition { candidateKey(it.second) in chosen }
                    onMerge(yes, no)
                }) { Text(if (chosen.size > 1) "Merge ${chosen.size}" else "Merge") }
                TextButton(onClick = onDismissAll) { Text("Dismiss all") }
                Spacer(Modifier.weight(1f))
                TextButton(onClick = onSkip) { Text("Skip") }
            }
        }
    }
}

/** A person's tier for anchoring: engaged, then card, then directory (people.md "Tiers and directory identities"). */
fun tierRank(tier: String): Int = when (tier) {
    "card" -> 1
    "directory" -> 2
    else -> 0
}

/** One candidate person: picture, name, networks, how it is known and the reason. */
@Composable
fun PersonCandidate(api: Api, p: PersonSummary, reason: String) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
        Avatar(p.displayName, p.networks.firstOrNull { !it.endsWith("contacts") } ?: "", p.avatar, api, size = 40)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(verticalAlignment = Alignment.CenterVertically) { NetworkBadges(p.networks) }
            // How it is known: its identities, one per account.
            Text(identityRows(p.identities).joinToString(" · ") { "${networkLabel(it.network)} ${it.handles.firstOrNull() ?: it.name}" },
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2,
                overflow = TextOverflow.Ellipsis)
            // A directory person has no chat: say how it is known instead (directory.md "Provenance").
            if (p.tier == "directory") {
                val known = p.identities.mapNotNull { provenanceText(it.sources, it.network) }.distinct()
                if (known.isNotEmpty()) Text(known.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (reason.isNotBlank()) Text(reason, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
        }
    }
}
