package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// GitHub team mentions (github.md "Team mentions"): per organisation, notifications whose only
// reason is that one of the user's teams was @-mentioned can be ignored. They still arrive, silently.

/** One of the user's teams in an organisation, and whether its team-only mentions are ignored. */
@Serializable
data class GitHubTeamChoice(val slug: String = "", val name: String = "", val ignored: Boolean = false)

/** One organisation: [all] ignores every team's team-only mentions there. */
@Serializable
data class GitHubTeamOrg(val org: String = "", val all: Boolean = false, val teams: List<GitHubTeamChoice> = emptyList())

@Serializable
data class GitHubTeamMentions(val orgs: List<GitHubTeamOrg> = emptyList(), val teamsError: String = "")

suspend fun Api.githubTeamMentions(accountId: String, refresh: Boolean = false): GitHubTeamMentions =
    client.request("github.team_mentions", buildJsonObject { put("account_id", accountId); put("refresh", refresh) })

/** Sets an organisation's switch ([team] empty) or one team's checkbox. */
suspend fun Api.setGitHubTeamMention(accountId: String, org: String, team: String, ignored: Boolean): GitHubTeamMentions =
    client.request("github.set_team_mention", buildJsonObject {
        put("account_id", accountId); put("org", org); put("team", team); put("ignored", ignored)
    })

/** The line under an organisation's switch: what notifies there now. */
fun teamMentionSummary(o: GitHubTeamOrg): String {
    val ignored = o.teams.filter { it.ignored }.map { it.name.ifBlank { it.slug } }
    return when {
        o.all -> "Mentions of your teams arrive silently. Direct mentions, reviews and your threads still notify."
        ignored.isNotEmpty() -> "Mentions of ${ignored.joinToString(", ")} arrive silently"
        else -> "Mentions of your teams notify"
    }
}

/**
 * A GitHub account's Team mentions section (login-and-health.md "Account settings"): one block per
 * organisation with **Ignore team-only mentions** and, when GitHub lists them, a checkbox per team.
 */
@Composable
fun GitHubTeamMentionsSection(api: Api, accountId: String) {
    var state by remember { mutableStateOf<GitHubTeamMentions?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    fun load(refresh: Boolean) {
        scope.launch {
            try {
                state = api.githubTeamMentions(accountId, refresh)
                error = null
            } catch (e: Exception) {
                e.rethrowCancellation(); error = e.message
            }
        }
    }
    fun set(org: String, team: String, ignored: Boolean) {
        scope.launch {
            try {
                state = api.setGitHubTeamMention(accountId, org, team, ignored)
                error = null
            } catch (e: Exception) {
                e.rethrowCancellation(); error = e.message
            }
        }
    }
    LaunchedEffect(api, accountId) { load(false) }
    Column(Modifier.fillMaxWidth()) {
        Text("Silence notifications that come only from a team you are in being @-mentioned. The threads still arrive.",
            style = MaterialTheme.typography.bodySmall)
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        val s = state
        when {
            s == null && error == null -> Text("Loading…", style = MaterialTheme.typography.bodySmall)
            s != null && s.orgs.isEmpty() -> Text("No organisations yet.", style = MaterialTheme.typography.bodySmall)
        }
        if (s != null && s.teamsError.isNotBlank()) {
            Text(s.teamsError + " Each organisation has only its switch.", style = MaterialTheme.typography.bodySmall)
        }
        for (o in s?.orgs.orEmpty()) {
            Row(Modifier.fillMaxWidth().clickable { set(o.org, "", !o.all) }.padding(top = 8.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(o.org, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text("Ignore team-only mentions", style = MaterialTheme.typography.bodyMedium)
                    Text(teamMentionSummary(o), style = MaterialTheme.typography.bodySmall)
                }
                Switch(checked = o.all, onCheckedChange = { on -> set(o.org, "", on) })
            }
            for (t in o.teams) {
                // While the organisation's switch is on, every team is ignored.
                Row(Modifier.fillMaxWidth().padding(start = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = o.all || t.ignored, enabled = !o.all, onCheckedChange = { on -> set(o.org, t.slug, on) })
                    Text("Ignore @${o.org}/${t.slug}", maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                }
            }
        }
        TextButton(onClick = { load(true) }) { Text("Refresh teams") }
    }
}
